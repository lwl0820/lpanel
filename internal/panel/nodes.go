package panel

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"lpanel/deploy"
)

const (
	agentInstallPath = "/api/v1/agent/install.sh"
	agentJoinPath    = "/api/v1/agent/join"
	agentConnectPath = "/api/v1/agent/connect"
)

type nodeInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	Tags      string `json:"tags"`
	Note      string `json:"note"`
	State     string `json:"state"`
	Address   string `json:"address"`
	LastSeen  string `json:"last_seen"`
	ExpiresAt int64  `json:"expires_at,omitzero"`
	nodeStatus
}

type nodeCommand struct {
	ID        string `json:"id"`
	Command   string `json:"command"`
	ExpiresAt int64  `json:"expires_at"`
}

func (a *App) registerNodes() error {
	_, err := a.DB.Exec(`
CREATE TABLE IF NOT EXISTS nodes (
  id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE,
  join_digest BLOB UNIQUE, expires_at INTEGER NOT NULL, agent_digest BLOB UNIQUE,
  address TEXT NOT NULL DEFAULT '', last_seen TEXT NOT NULL DEFAULT '',
  hostname TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS agent_connection (
  id INTEGER PRIMARY KEY CHECK(id=1), hub_url TEXT NOT NULL, token TEXT NOT NULL
);`)
	if err != nil {
		return err
	}
	for _, column := range []string{"group_name", "tags", "note"} {
		if err := a.ensureColumn("nodes", column, "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	a.nodes.online = make(map[string]*nodeLink)
	a.Mux.Handle("GET /api/v1/nodes", a.RequireAuth(http.HandlerFunc(a.listNodes)))
	a.Mux.Handle("POST /api/v1/nodes", a.RequireAuth(http.HandlerFunc(a.issueNodeCommand)))
	a.Mux.Handle("PUT /api/v1/nodes/{id}", a.RequireAuth(http.HandlerFunc(a.editNode)))
	a.Mux.Handle("POST /api/v1/nodes/{id}/command", a.RequireAuth(http.HandlerFunc(a.issueNodeCommand)))
	a.Mux.Handle("POST /api/v1/nodes/batch", a.RequireAuth(http.HandlerFunc(a.batchNodes)))
	a.Mux.Handle("/api/v1/nodes/{id}/proxy/{path...}", a.RequireAuth(http.HandlerFunc(a.proxyNode)))
	return nil
}

func (a *App) editNode(w http.ResponseWriter, r *http.Request) {
	var input nodeInfo
	if !ReadJSON(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" {
		WriteError(w, 400, "invalid_node_name", "请填写节点名称")
		return
	}
	tags := strings.Fields(strings.NewReplacer("，", " ", ",", " ").Replace(input.Tags))
	err := a.DB.QueryRowContext(r.Context(), `UPDATE nodes SET name=?,group_name=?,tags=?,note=? WHERE id=? RETURNING id`,
		input.Name, strings.TrimSpace(input.Group), strings.Join(tags, ", "), strings.TrimSpace(input.Note), r.PathValue("id")).Scan(&input.ID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		WriteError(w, 404, "not_found", "节点不存在")
	case isUniqueConstraint(err):
		WriteError(w, 409, "node_exists", "节点名称已使用，请换一个名称")
	case err != nil:
		WriteError(w, 500, "nodes_error", "保存节点失败")
	default:
		WriteJSON(w, 200, map[string]string{"id": input.ID})
	}
}

func (a *App) listNodes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := a.panelNodes(r.Context())
	if err != nil {
		WriteError(w, 500, "nodes_error", "读取节点失败")
		return
	}
	WriteJSON(w, 200, map[string]any{"nodes": items, "local": a.nodeStatus(r.Context())})
}

func (a *App) panelNodes(ctx context.Context) ([]nodeInfo, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT id,name,expires_at,address,last_seen,hostname,arch,version,group_name,tags,note
FROM nodes ORDER BY rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []nodeInfo{}
	for rows.Next() {
		var n nodeInfo
		if err := rows.Scan(&n.ID, &n.Name, &n.ExpiresAt, &n.Address, &n.LastSeen, &n.Hostname, &n.Arch, &n.Version, &n.Group, &n.Tags, &n.Note); err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	a.nodes.mu.Lock()
	for i := range items {
		n := &items[i]
		switch link := a.nodes.online[n.ID]; {
		case n.ExpiresAt > now:
			n.State = "pending"
		case n.ExpiresAt != 0:
			n.State = "expired"
		case link != nil:
			n.State = "online"
			n.nodeStatus, n.LastSeen = link.status, link.lastSeen
		default:
			n.State = "offline"
		}
	}
	a.nodes.mu.Unlock()
	return items, nil
}

func hubOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("请填写主面板地址，包含协议和端口，不含登录路径")
	}
	host := strings.ToLower(u.Hostname())
	if _, err := normalizeBindingDomain(host, "panel"); err != nil && host != "localhost" {
		return "", err
	}
	ip, _ := netip.ParseAddr(host)
	if u.Scheme != "https" && !(u.Scheme == "http" && (ip.IsLoopback() || host == "localhost")) {
		return "", errors.New("请使用 HTTPS 主面板地址，只有本机调试可使用 HTTP")
	}
	if u.Port() != "" {
		if port, err := strconv.Atoi(u.Port()); err != nil || port < 1 || port > 65535 {
			return "", errors.New("主面板端口无效")
		}
	}
	return u.Scheme + "://" + u.Host, nil
}

func (a *App) issueNodeCommand(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		Name   string `json:"name"`
		HubURL string `json:"hub_url"`
	}
	if !ReadJSON(w, r, &input) {
		return
	}
	origin, err := hubOrigin(input.HubURL)
	if err != nil {
		WriteError(w, 400, "invalid_hub_url", err.Error())
		return
	}
	name := strings.TrimSpace(input.Name)
	id := r.PathValue("id")
	if id == "" && name == "" {
		WriteError(w, 400, "invalid_node_name", "请填写节点名称")
		return
	}
	settings, err := a.UpgradeStatus()
	if err != nil {
		WriteError(w, 500, "update_state_error", "读取发布仓库失败")
		return
	}
	repository := cmp.Or(settings.Repository, "lwl0820/lpanel")
	if !releaseRepository.MatchString(repository) {
		WriteError(w, 400, "invalid_repository", "请先在面板设置中检查发布仓库")
		return
	}

	key := "lpj_" + rand.Text()
	digest := sha256.Sum256([]byte(key))
	expires := time.Now().Add(time.Hour).Unix()
	if id == "" {
		id = rand.Text()
		_, err = a.DB.ExecContext(r.Context(), "INSERT INTO nodes(id,name,join_digest,expires_at) VALUES(?,?,?,?)", id, name, digest[:], expires)
		if isUniqueConstraint(err) {
			WriteError(w, 409, "node_exists", "节点名称已使用，请换一个名称")
			return
		}
	} else {
		err = a.DB.QueryRowContext(r.Context(), `UPDATE nodes SET join_digest=?,expires_at=?
WHERE id=? AND agent_digest IS NULL RETURNING id`, digest[:], expires, id).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			WriteError(w, 409, "node_unavailable", "节点已接入或已删除，请刷新列表")
			return
		}
	}
	if err != nil {
		WriteError(w, 500, "node_command_error", "生成安装命令失败")
		return
	}
	// 接入码仅通过标准输入传给 curl 和安装脚本。
	command := fmt.Sprintf(`( code='%s'; printf 'Authorization: Bearer %%s\n' "$code" | curl -fsS -H @- '%s%s' -o lpanel-install.sh && printf '%%s\n' "$code" | bash lpanel-install.sh --hub '%s' --repository '%s' )`, key, origin, agentInstallPath, origin, repository)
	WriteJSON(w, 201, nodeCommand{ID: id, Command: command, ExpiresAt: expires})
}

// 从节点的独立入口使用接入码或节点凭据，不使用浏览器登录会话。
func (a *App) serveAgent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || key == "" || r.Header.Get("X-LPanel-Redirect") != "" {
		WriteError(w, 404, "not_found", "页面不存在")
		return
	}
	if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") != "https" && !loginClientIP(r).IsLoopback() {
		WriteError(w, 400, "https_required", "节点接入需要 HTTPS")
		return
	}
	digest := sha256.Sum256([]byte(key))
	var id string
	var err error
	switch {
	case r.URL.Path == agentInstallPath && r.Method == http.MethodGet:
		err = a.DB.QueryRowContext(r.Context(), "SELECT id FROM nodes WHERE join_digest=? AND expires_at>?", digest[:], time.Now().Unix()).Scan(&id)
		if err == nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write(deploy.InstallScript)
			return
		}
	case r.URL.Path == agentJoinPath && r.Method == http.MethodPost:
		token := "lpa_" + rand.Text()
		agentDigest := sha256.Sum256([]byte(token))
		err = a.DB.QueryRowContext(r.Context(), `UPDATE nodes SET join_digest=NULL,expires_at=0,agent_digest=?
WHERE join_digest=? AND expires_at>? RETURNING id`, agentDigest[:], digest[:], time.Now().Unix()).Scan(&id)
		if err == nil {
			WriteJSON(w, 200, map[string]string{"token": token})
			return
		}
	case r.URL.Path == agentConnectPath && r.Method == http.MethodGet:
		err = a.DB.QueryRowContext(r.Context(), "SELECT id FROM nodes WHERE agent_digest=?", digest[:]).Scan(&id)
		if err == nil {
			a.connectNode(w, r, id)
			return
		}
	default:
		WriteError(w, 404, "not_found", "页面不存在")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		WriteError(w, 401, "invalid_node_key", "接入码已用过、已过期或节点已删除")
		return
	}
	WriteError(w, 500, "node_auth_error", "验证节点凭据失败")
}

type nodeResult struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Message     string `json:"message"`
	OperationID string `json:"operation_id,omitempty"`
}

func (a *App) batchNodes(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
	}
	if !ReadJSON(w, r, &input) {
		return
	}
	if input.Action != "upgrade" && input.Action != "delete" || len(input.IDs) == 0 {
		WriteError(w, 400, "invalid_node_action", "请选择节点和操作")
		return
	}
	seen := make(map[string]bool)
	for _, id := range input.IDs {
		if id == "" || seen[id] {
			WriteError(w, 400, "invalid_node_ids", "节点编号不能为空或重复")
			return
		}
		seen[id] = true
	}
	names := make([]string, len(input.IDs))
	for i, id := range input.IDs {
		names[i] = a.nodeName(id)
	}
	operationTitle(w, map[string]string{"delete": "删除节点", "upgrade": "升级节点"}[input.Action]+" · "+strings.Join(names, "、"))
	results := make([]nodeResult, len(input.IDs))
	var wg sync.WaitGroup
	for i, id := range input.IDs {
		result := &results[i]
		result.ID = id
		if input.Action == "delete" {
			err := a.DB.QueryRowContext(r.Context(), "DELETE FROM nodes WHERE id=? RETURNING id", id).Scan(&result.ID)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				result.Status, result.Message = "failed", "节点不存在"
			case err != nil:
				result.Status, result.Message = "failed", "删除节点失败"
			default:
				a.nodes.disconnect(id)
				result.Status, result.Message = "deleted", "已删除"
			}
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(r.Context(), 55*time.Second)
			defer cancel()
			*result = a.startNodeUpgrade(ctx, id)
		})
	}
	wg.Wait()
	WriteJSON(w, 200, map[string]any{"results": results})
}

func (a *App) startNodeUpgrade(ctx context.Context, id string) (result nodeResult) {
	result.ID = id
	conn := a.nodes.client(id)
	if conn == nil {
		result.Status, result.Message = "failed", "节点未连接，无法升级"
		return
	}
	var state UpgradeState
	if err := nodeRequest(ctx, conn, "POST", "/api/v1/system/updates/check", &state); err != nil {
		result.Status, result.Message = "failed", err.Error()
		return
	}
	if !state.Available {
		result.Status, result.Message = "current", "已是最新版本"
		return
	}
	var op Operation
	if err := nodeRequest(ctx, conn, "POST", "/api/v1/system/updates/upgrade", &op); err != nil {
		result.Status, result.Message = "failed", err.Error()
		return
	}
	result.Status, result.Message, result.OperationID = "running", "正在升级到 "+state.Latest, op.ID
	return result
}
