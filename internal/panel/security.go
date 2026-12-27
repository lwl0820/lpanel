package panel

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"image/png"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/pquerna/otp/totp"
)

type accountKey struct{}
type account struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Session  string `json:"-"`
}

func currentAccount(r *http.Request) account {
	user, _ := r.Context().Value(accountKey{}).(account)
	return user
}

// 只读账号可查看脱敏的资源清单和统计，不能读取文件、日志正文或密钥。
// 经过主面板代理的请求也按实际转发路径检查。
func viewerAccess(r *http.Request) bool {
	path := r.URL.Path
	if path == "/api/v1/auth/logout" && r.Method == "POST" {
		return true
	}
	if strings.HasPrefix(path, "/api/v1/security/") {
		switch path {
		case "/api/v1/security/me", "/api/v1/security/totp", "/api/v1/security/totp/setup":
			return true
		}
		return r.Method == "DELETE" && strings.HasPrefix(path, "/api/v1/security/sessions/")
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	if path == "/api/v1/nodes" || path == "/api/v1/auth/me" {
		return true
	}
	if target := r.PathValue("path"); target != "" && strings.HasPrefix(path, "/api/v1/nodes/") {
		path = "/api/v1/" + target
	}
	switch path {
	case "/api/v1/server/monitor/summary", "/api/v1/server/monitor/history", "/api/v1/server/monitor/disks",
		"/api/v1/server/inventory", "/api/v1/server/traffic", "/api/v1/server/statistics":
		return true
	}
	return false
}

func (a *App) registerSecurity() error {
	if err := a.ensureColumn("administrators", "totp", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	for name, def := range map[string]string{
		"account_id": "INTEGER NOT NULL DEFAULT 0", "ip": "TEXT NOT NULL DEFAULT ''",
		"session_id": "TEXT NOT NULL DEFAULT ''", "agent": "TEXT NOT NULL DEFAULT ''", "created_at": "INTEGER NOT NULL DEFAULT 0",
	} {
		if err := a.ensureColumn("sessions", name, def); err != nil {
			return err
		}
	}
	_, err := a.DB.Exec(`
CREATE TABLE IF NOT EXISTS members(id INTEGER PRIMARY KEY AUTOINCREMENT,username TEXT UNIQUE NOT NULL,password_hash TEXT NOT NULL,role TEXT NOT NULL,totp TEXT NOT NULL DEFAULT '');
CREATE VIEW IF NOT EXISTS panel_accounts AS
 SELECT 0 AS id,username,password_hash,'admin' AS role,totp FROM administrators
 UNION ALL SELECT id,username,password_hash,role,totp FROM members;
UPDATE sessions SET session_id=hex(randomblob(16)) WHERE session_id='';
CREATE TABLE IF NOT EXISTS security(id INTEGER PRIMARY KEY CHECK(id=1),allowlist TEXT NOT NULL DEFAULT '');
INSERT OR IGNORE INTO security(id) VALUES(1);
CREATE TABLE IF NOT EXISTS audit_log(id INTEGER PRIMARY KEY,created_at INTEGER NOT NULL,username TEXT NOT NULL,ip TEXT NOT NULL,kind TEXT NOT NULL,action TEXT NOT NULL,success INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS audit_time ON audit_log(kind,id);`)
	if err != nil {
		return err
	}
	for route, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/security/me":               a.securityInfo,
		"POST /api/v1/security/totp/setup":      a.setupTOTP,
		"PUT /api/v1/security/totp":             a.saveTOTP,
		"PUT /api/v1/security/access":           a.saveIPAccess,
		"POST /api/v1/security/users":           a.saveMember,
		"PUT /api/v1/security/users/{id}":       a.saveMember,
		"DELETE /api/v1/security/users/{id}":    a.saveMember,
		"DELETE /api/v1/security/sessions/{id}": a.revokeSession,
	} {
		a.Mux.Handle(route, a.RequireAuth(fn))
	}
	return nil
}

type auditWriter struct {
	http.ResponseWriter
	status  int
	title   string
	fromHub bool
}

func (w *auditWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *auditWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *auditWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

func operationTitle(w http.ResponseWriter, title string) {
	if result, ok := w.(*auditWriter); ok {
		result.title = strings.Join(strings.Fields(title), " ")
		if result.fromHub {
			// 只将操作名称交给主面板记账，避免把脚本和连接口令等请求内容记入日志。
			w.Header().Set("X-LPanel-Operation", base64.RawURLEncoding.EncodeToString([]byte(result.title)))
		}
	}
}

func (a *App) nodeName(id string) string {
	if id == "" {
		return "本机"
	}
	var name string
	if err := a.DB.QueryRow("SELECT name FROM nodes WHERE id=?", id).Scan(&name); err != nil {
		return id
	}
	return name
}

// 操作名称用于中文检索。保留请求方法和路径，不保存请求体或查询参数。
func (a *App) operationSummary(r *http.Request, title string) string {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	var target string
	if strings.HasPrefix(path, "nodes/") && r.PathValue("path") != "" {
		target = a.nodeName(r.PathValue("id")) + " · "
		path = r.PathValue("path")
	}
	if title == "" {
		path = strings.TrimPrefix(path, "server/")
		group, sub, _ := strings.Cut(path, "/")
		resource := map[string]string{
			"nodes": "节点", "sites": "静态网站", "bindings": "域名与证书", "acme": "证书账户", "projects": "编排项目",
			"images": "镜像", "programs": "托管程序", "system": "面板设置", "mcp": "MCP", "security": "安全设置",
			"alerts": "告警规则", "channels": "通知渠道", "tasks": "计划任务", "backups": "备份", "databases": "数据库",
			"fleet": "批量运维", "services": "系统服务", "files": "文件", "firewall": "防火墙", "disks": "磁盘",
			"swap": "交换空间", "time": "系统时间", "dns": "DNS", "processes": "进程", "tools": "系统工具",
		}[group]
		switch {
		case path == "auth/logout":
			title = "退出登录"
		case path == "system/access/public-ip":
			title = "修改服务器公网 IP"
		case strings.HasPrefix(path, "dns/accounts"):
			title = map[string]string{"POST": "添加", "PUT": "修改", "DELETE": "删除", "GET": "查看"}[r.Method] + "DNS 账户"
		case group == "bindings" && strings.HasSuffix(path, "/dns"):
			title = "检查并添加域名解析"
		case path == "alerts/check":
			title = "检查告警"
		case path == "statistics/retention":
			title = "调整网站访问日志保留天数"
		case path == "fleet/preview" || path == "backups/preview":
			title = "预检" + resource
		case path == "backups/apply":
			title = "恢复备份"
		case path == "security/totp" || path == "security/totp/setup":
			title = "设置两步验证"
		case path == "security/access":
			title = "修改访问 IP 限制"
		case strings.HasPrefix(path, "security/sessions/"):
			title = "注销会话"
		case strings.HasPrefix(path, "security/users"):
			title = map[string]string{"POST": "创建", "PUT": "修改", "DELETE": "删除"}[r.Method] + "成员账号"
		case strings.HasSuffix(path, "/run"):
			title = "执行" + resource
		case strings.HasSuffix(path, "/import"):
			title = "导入" + resource
		case r.Method == "POST" && sub == "":
			title = "添加" + resource
		case resource != "":
			title = map[string]string{"POST": "管理", "PUT": "修改", "DELETE": "删除", "PATCH": "更新", "GET": "下载"}[r.Method] + resource
		default:
			title = "面板操作"
		}
	}
	return target + title + "\n" + r.Method + " " + r.URL.Path
}

func (a *App) audit(r *http.Request, username, kind, action string, success bool) {
	ip := loginClientIP(r).String()
	if r.Context().Value(agentRequestKey{}) != nil {
		ip = "主面板"
	}
	_, _ = a.DB.Exec(`INSERT INTO audit_log(created_at,username,ip,kind,action,success) VALUES(?,?,?,?,?,?)`, time.Now().Unix(), username, ip, kind, action, success)
}

// 面板只返回查询中明确选择的列，适用于历史记录和小型列表。
func (a *App) records(ctx context.Context, query string, args ...any) ([]map[string]any, error) {
	rows, err := a.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range dest {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, name := range cols {
			row[name] = values[i]
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func (a *App) securityInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	user := currentAccount(r)
	ctx := r.Context()
	var enabled bool
	var allow string
	err := a.DB.QueryRowContext(ctx, `SELECT totp!='',allowlist FROM panel_accounts,security WHERE panel_accounts.id=?`, user.ID).Scan(&enabled, &allow)
	if err != nil {
		WriteError(w, 500, "security_error", "读取安全设置失败")
		return
	}
	admin := user.Role == "admin"
	sessions, err := a.records(ctx, `SELECT s.session_id AS id,a.username,s.ip,s.agent,s.created_at,s.expires_at,s.session_id=? AS current
		FROM sessions s JOIN panel_accounts a ON s.account_id=a.id WHERE expires_at>? AND (? OR a.id=?) ORDER BY current DESC, s.created_at DESC`, user.Session, time.Now().Unix(), admin, user.ID)
	if err != nil {
		WriteError(w, 500, "security_error", "读取会话失败")
		return
	}
	logins, err := a.records(ctx, `SELECT created_at,username,ip,action,success FROM audit_log WHERE kind='login' AND (? OR username=?) ORDER BY id DESC LIMIT 30`, admin, user.Username)
	if err != nil {
		WriteError(w, 500, "security_error", "读取登录记录失败")
		return
	}
	result := map[string]any{"user": user, "totp": enabled, "sessions": sessions, "ip": loginClientIP(r).String(), "logins": logins}
	if admin {
		users, err := a.records(ctx, `SELECT id,username,role,totp!='' AS totp FROM panel_accounts ORDER BY id`)
		if err != nil {
			WriteError(w, 500, "security_error", "读取账号失败")
			return
		}
		result["users"], result["allowlist"] = users, allow
	}
	WriteJSON(w, 200, result)
}

func (a *App) saveMember(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	id := r.PathValue("id")
	var hash string
	var err error
	if r.Method != "DELETE" {
		if !ReadJSON(w, r, &input) {
			return
		}
		input.Username = strings.TrimSpace(input.Username)
		if input.Username == "" || (input.Role != "admin" && input.Role != "viewer") {
			WriteError(w, 400, "invalid_user", "请填写账号并选择权限")
			return
		}
		if input.Password != "" || id == "" {
			hash, err = administratorPasswordHash([]byte(input.Password))
			if err != nil {
				WriteError(w, 400, "invalid_password", err.Error())
				return
			}
		}
	}
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		WriteError(w, 500, "security_error", "读取账号失败")
		return
	}
	defer tx.Rollback()
	if id != "" {
		var accountID int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM members WHERE id=?", id).Scan(&accountID)
		if err != nil || currentAccount(r).ID == accountID {
			WriteError(w, 400, "invalid_user", "请选择其他成员账号")
			return
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id=?", accountID); err != nil {
			WriteError(w, 500, "security_error", "注销会话失败")
			return
		}
	}
	if r.Method == "DELETE" {
		_, err = tx.ExecContext(ctx, "DELETE FROM members WHERE id=?", id)
	} else {
		var inUse bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM panel_accounts WHERE username=? AND CAST(id AS TEXT)<>?)", input.Username, id).Scan(&inUse)
		if inUse {
			WriteError(w, 409, "duplicate_user", "该账号名已使用")
			return
		}
		if err == nil && id == "" {
			_, err = tx.ExecContext(ctx, "INSERT INTO members(username,password_hash,role) VALUES(?,?,?)", input.Username, hash, input.Role)
		} else if err == nil {
			_, err = tx.ExecContext(ctx, `UPDATE members SET username=?,password_hash=coalesce(nullif(?,''),password_hash),role=? WHERE id=?`, input.Username, hash, input.Role, id)
		}
	}
	if err != nil || tx.Commit() != nil {
		WriteError(w, 500, "security_error", "保存账号失败")
		return
	}
	WriteJSON(w, 200, map[string]bool{"ok": true})
}

func (a *App) revokeSession(w http.ResponseWriter, r *http.Request) {
	user := currentAccount(r)
	var id string
	err := a.DB.QueryRowContext(r.Context(), `DELETE FROM sessions WHERE session_id=? AND (? OR account_id=?) RETURNING session_id`,
		r.PathValue("id"), user.Role == "admin", user.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		WriteError(w, 404, "not_found", "会话不存在")
		return
	}
	if err != nil {
		WriteError(w, 500, "security_error", "注销会话失败")
		return
	}
	WriteJSON(w, 200, map[string]bool{"ok": true})
}

func (a *App) setupTOTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "LPanel", AccountName: currentAccount(r).Username + "@" + r.Host})
	if err != nil {
		WriteError(w, 500, "totp_error", "创建验证密钥失败")
		return
	}
	img, err := key.Image(240, 240)
	var data bytes.Buffer
	if err != nil || png.Encode(&data, img) != nil {
		WriteError(w, 500, "totp_error", "创建二维码失败")
		return
	}
	WriteJSON(w, 200, map[string]string{"secret": key.Secret(), "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())})
}

func (a *App) saveTOTP(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Secret string `json:"secret"`
		Code   string `json:"code"`
	}
	if !ReadJSON(w, r, &input) {
		return
	}
	user := currentAccount(r)
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		WriteError(w, 500, "totp_error", "读取两步验证设置失败")
		return
	}
	defer tx.Rollback()
	var previous string
	if err := tx.QueryRowContext(ctx, "SELECT totp FROM panel_accounts WHERE id=?", user.ID).Scan(&previous); err != nil {
		WriteError(w, 500, "totp_error", "读取两步验证设置失败")
		return
	}
	key := previous
	if previous == "" {
		key = input.Secret
	}
	if key == "" || (previous != "" && input.Secret != "") || !totp.Validate(input.Code, key) {
		WriteError(w, 400, "invalid_code", "请输入当前验证器中正确的 6 位动态码")
		return
	}
	if user.ID == 0 {
		_, err = tx.ExecContext(ctx, "UPDATE administrators SET totp=? WHERE id=1", input.Secret)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE members SET totp=? WHERE id=?", input.Secret, user.ID)
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id=? AND session_id<>?", user.ID, user.Session)
	}
	if err != nil || tx.Commit() != nil {
		WriteError(w, 500, "totp_error", "保存两步验证失败")
		return
	}
	WriteJSON(w, 200, map[string]bool{"enabled": input.Secret != ""})
}

func matchesIP(ip netip.Addr, list string) bool {
	if list == "" {
		return true
	}
	for entry := range strings.FieldsSeq(list) {
		if prefix, err := netip.ParsePrefix(entry); err == nil && prefix.Contains(ip) {
			return true
		}
		if addr, err := netip.ParseAddr(entry); err == nil && addr.Unmap() == ip {
			return true
		}
	}
	return false
}

func (a *App) allowedIP(r *http.Request) bool {
	var list string
	err := a.DB.QueryRowContext(r.Context(), "SELECT allowlist FROM security WHERE id=1").Scan(&list)
	return err == nil && matchesIP(loginClientIP(r), list)
}

func (a *App) saveIPAccess(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Allowlist string `json:"allowlist"`
	}
	if !ReadJSON(w, r, &input) {
		return
	}
	ipList := strings.Fields(strings.NewReplacer(",", " ", "，", " ").Replace(input.Allowlist))
	for _, entry := range ipList {
		if _, err := netip.ParsePrefix(entry); err != nil {
			if _, err := netip.ParseAddr(entry); err != nil {
				WriteError(w, 400, "invalid_ip", "请输入 IP 地址或网段，无法识别 "+entry)
				return
			}
		}
	}
	list := strings.Join(ipList, "\n")
	if _, err := a.DB.ExecContext(r.Context(), "UPDATE security SET allowlist=? WHERE id=1", list); err != nil {
		WriteError(w, 500, "security_error", "保存访问限制失败")
		return
	}
	WriteJSON(w, 200, map[string]bool{"allowed": matchesIP(loginClientIP(r), list)})
}

// UnlockAdministrator 由本机管理命令调用，供丢失验证器或网络变更后恢复访问。
func (a *App) UnlockAdministrator(ctx context.Context) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE administrators SET totp=''; UPDATE security SET allowlist=''; DELETE FROM sessions;`); err != nil {
		return err
	}
	return tx.Commit()
}
