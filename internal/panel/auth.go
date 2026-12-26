package panel

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/dchest/captcha"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

func (a *App) InitializeAdministrator(username, password string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return errors.New("管理员用户名不能为空")
	}
	hash, err := administratorPasswordHash([]byte(password))
	if err != nil {
		return err
	}
	_, err = a.DB.Exec("INSERT INTO administrators(id,username,password_hash) VALUES(1,?,?)", username, hash)
	if err != nil {
		return fmt.Errorf("管理员初始化失败，已有账号不会被覆盖：%w", err)
	}
	return nil
}

func administratorPasswordHash(password []byte) (string, error) {
	if len(password) < 8 || len(password) > 72 {
		return "", errors.New("密码长度须为 8 至 72 字节")
	}
	hash, err := bcrypt.GenerateFromPassword(password, bcrypt.DefaultCost)
	return string(hash), err
}

func (a *App) ChangeAdministratorUsername(ctx context.Context, username string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return errors.New("管理员用户名不能为空")
	}
	var id int
	err := a.DB.QueryRowContext(ctx, "UPDATE administrators SET username=? WHERE id=1 AND NOT EXISTS(SELECT 1 FROM members WHERE username=?) RETURNING id", username, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("账号名已使用或尚未初始化管理员账号")
	}
	if err != nil {
		return fmt.Errorf("修改管理员用户名失败：%w", err)
	}
	return nil
}

func (a *App) ResetAdministratorPassword(ctx context.Context, password []byte) error {
	hash, err := administratorPasswordHash(password)
	if err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开始重置密码失败：%w", err)
	}
	defer tx.Rollback()

	var id int
	err = tx.QueryRowContext(ctx, "UPDATE administrators SET password_hash=? WHERE id=1 RETURNING id", hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("面板尚未初始化管理员账号")
	}
	if err != nil {
		return fmt.Errorf("更新管理员密码失败：%w", err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM sessions"); err != nil {
		return fmt.Errorf("清除已有会话失败：%w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("保存新密码失败：%w", err)
	}
	return nil
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Captcha  string `json:"captcha"`
		Code     string `json:"code"`
	}
	if !ReadJSON(w, r, &input) {
		return
	}
	ip := loginClientIP(r)
	loginStatus := "登录失败"
	defer func() {
		a.audit(r, input.Username, "login", loginStatus, loginStatus == "登录成功")
	}()
	if !a.allowedIP(r) {
		loginStatus = "来源 IP 未获准访问"
		WriteError(w, 403, "access_denied", loginStatus)
		return
	}
	a.loginCaptchaMu.Lock()
	var required bool
	err := a.DB.QueryRowContext(r.Context(), loginCaptchaRequiredSQL, ip.String()).Scan(&required)
	id := a.loginChallenges[ip]
	var validCaptcha bool
	if err == nil && required && id != "" && input.Captcha != "" {
		validCaptcha = captcha.VerifyString(id, input.Captcha)
		delete(a.loginChallenges, ip)
	}
	a.loginCaptchaMu.Unlock()
	if err != nil {
		WriteError(w, 500, "database_error", "读取验证码状态失败")
		return
	}
	if required {
		if id == "" || input.Captcha == "" {
			WriteError(w, 401, "captcha_required", "请输入验证码")
			return
		}
		if !validCaptcha {
			WriteError(w, 401, "invalid_captcha", "验证码错误")
			return
		}
	}
	var hash, secret, role string
	err = a.DB.QueryRowContext(r.Context(), "SELECT password_hash,totp,role FROM panel_accounts WHERE username=?", input.Username).Scan(&hash, &secret, &role)
	if err == nil {
		err = bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password))
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		if _, err := a.DB.ExecContext(r.Context(), recordLoginFailureSQL, ip.String()); err != nil {
			WriteError(w, 500, "database_error", "保存验证码状态失败")
			return
		}
		WriteError(w, 401, "invalid_credentials", "账号或密码错误")
		return
	}
	if err != nil {
		WriteError(w, 500, "database_error", "读取账号失败")
		return
	}
	if secret != "" && !totp.Validate(input.Code, secret) {
		if input.Code == "" {
			loginStatus = "等待两步验证"
			WriteError(w, 401, "totp_required", "请输入验证器中的 6 位动态码")
		} else {
			loginStatus = "动态码错误"
			_, _ = a.DB.ExecContext(r.Context(), recordLoginFailureSQL, ip.String())
			WriteError(w, 401, "invalid_totp", loginStatus)
		}
		return
	}
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		WriteError(w, 500, "session_error", "创建会话失败")
		return
	}
	token := hex.EncodeToString(raw)
	expires := time.Now().Add(24 * time.Hour)
	status, failure := a.saveLoginSession(r.Context(), ip, validCaptcha, input.Username, hash, token, expires, secret, r.UserAgent())
	if status != http.StatusOK {
		WriteError(w, status, failure.Code, failure.Message)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "lpanel_session", Value: token, Path: "/", HttpOnly: true, Secure: a.currentConfig().HTTPS, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: 86400})
	loginStatus = "登录成功"
	WriteJSON(w, 200, map[string]string{"username": input.Username, "role": role})
}

func (a *App) saveLoginSession(ctx context.Context, ip netip.Addr, validCaptcha bool, username, hash, token string, expires time.Time, secret, agent string) (int, APIError) {
	a.loginCaptchaMu.Lock()
	defer a.loginCaptchaMu.Unlock()

	sessionError := APIError{"session_error", "保存会话失败"}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return 500, sessionError
	}
	defer tx.Rollback()
	if !validCaptcha {
		// 密码校验期间，同一地址的另一个请求可能刚提交错误凭据。
		var required bool
		if err := tx.QueryRowContext(ctx, loginCaptchaRequiredSQL, ip.String()).Scan(&required); err != nil {
			return 500, APIError{"database_error", "读取验证码状态失败"}
		}
		if required {
			return 401, APIError{"captcha_required", "请输入验证码"}
		}
	}
	// 账号凭据可能在密码校验期间更新，创建会话时确认凭据仍有效。
	result, err := tx.ExecContext(ctx, `INSERT INTO sessions(token,expires_at,account_id,session_id,ip,agent,created_at)
		SELECT ?,?,id,?,?,?,? FROM panel_accounts WHERE username=? AND password_hash=? AND totp=?`,
		token, expires.Unix(), rand.Text(), ip.String(), agent, time.Now().Unix(), username, hash, secret)
	if err != nil {
		return 500, sessionError
	}
	count, err := result.RowsAffected()
	if err != nil {
		return 500, sessionError
	}
	if count == 0 {
		if _, err := tx.ExecContext(ctx, recordLoginFailureSQL, ip.String()); err != nil {
			return 500, APIError{"database_error", "保存验证码状态失败"}
		}
	} else if _, err := tx.ExecContext(ctx, "DELETE FROM login_captcha_required WHERE ip=?", ip.String()); err != nil {
		return 500, APIError{"database_error", "清除验证码状态失败"}
	}
	if err := tx.Commit(); err != nil {
		return 500, sessionError
	}
	if count == 0 {
		return 401, APIError{"invalid_credentials", "账号或密码错误"}
	}
	delete(a.loginChallenges, ip)
	return 200, APIError{}
}
func (a *App) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, message := a.sessionUser(r)
		if message != "" {
			WriteError(w, 401, "unauthorized", message)
			return
		}
		if user.Role == "viewer" && !viewerAccess(r) {
			WriteError(w, 403, "forbidden", "只读账号无权执行此操作")
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), accountKey{}, user))
		download := strings.Contains(r.URL.Path, "/server/backups/archive/") || strings.HasSuffix(r.URL.Path, "/export")
		if r.Method == http.MethodGet && !download || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		result := &auditWriter{ResponseWriter: w, status: 200, fromHub: r.Context().Value(agentRequestKey{}) != nil}
		next.ServeHTTP(result, r)
		a.audit(r, user.Username, "operation", a.operationSummary(r, result.title), result.status < 400)
	})
}
func (a *App) sessionError(r *http.Request) string {
	_, message := a.sessionUser(r)
	return message
}
func (a *App) sessionUser(r *http.Request) (account, string) {
	if r.Context().Value(agentRequestKey{}) != nil {
		if r.Header.Get("X-LPanel-Role") == "viewer" {
			return account{Username: "主面板", Role: "viewer"}, ""
		}
		return account{Username: "主面板", Role: "admin"}, ""
	}
	var user account
	cookie, err := r.Cookie("lpanel_session")
	if err != nil {
		return user, "请先登录"
	}
	if !a.allowedIP(r) {
		return user, "来源 IP 未获准访问"
	}
	err = a.DB.QueryRowContext(r.Context(), `SELECT a.id,a.username,a.role,s.session_id FROM sessions s
		JOIN panel_accounts a ON a.id=s.account_id WHERE s.token=? AND s.expires_at>?`, cookie.Value, time.Now().Unix()).Scan(&user.ID, &user.Username, &user.Role, &user.Session)
	if err != nil {
		return user, "登录已过期，请重新登录"
	}
	return user, ""
}
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	cookie, _ := r.Cookie("lpanel_session")
	if _, err := a.DB.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=?", cookie.Value); err != nil {
		WriteError(w, 500, "session_error", "退出登录失败")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "lpanel_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.currentConfig().HTTPS, SameSite: http.SameSiteLaxMode})
	WriteJSON(w, 200, map[string]bool{"ok": true})
}
func (a *App) me(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, 200, currentAccount(r))
}
