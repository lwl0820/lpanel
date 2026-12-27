package panel

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestSecurityMembersAndNodeAccess(t *testing.T) {
	a, _ := testApp(t)
	admin := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	const viewer = `{"username":"访客","password":"viewer-pass","role":"viewer"}`
	if w := call(a, "POST", "/api/v1/security/users", viewer, admin); w.Code != 200 {
		t.Fatal(w.Body)
	}
	user := call(a, "POST", "/api/v1/auth/login", viewer, nil).Result().Cookies()[0]
	for method, paths := range map[string][]string{
		"GET":  {"/api/v1/server/files/download?path=/", "/api/v1/nodes/X/proxy/server/files", "/api/v1/nodes/X/proxy/programs", "/api/v1/mcp/tokens", "/api/v1/fleet/jobs", "/api/v1/server/backups", "/api/v1/server/databases", "/api/v1/terminal", "/api/v1/server/logs", "/api/v1/dns/accounts", "/api/v1/nodes/X/proxy/dns/accounts"},
		"POST": {"/api/v1/security/users", "/api/v1/nodes/X/proxy/server/monitor/summary", "/api/v1/nodes/batch", "/api/v1/programs", "/api/v1/fleet/run", "/api/v1/nodes/X/proxy/server/tasks/execute", "/api/v1/nodes/X/proxy/server/backups/apply"},
		"PUT":  {"/api/v1/security/access", "/api/v1/server/statistics/retention", "/api/v1/nodes/X/proxy/server/statistics/retention", "/api/v1/system/access/public-ip", "/api/v1/nodes/X/proxy/system/access/public-ip"},
	} {
		for _, path := range paths {
			w := call(a, method, path, "{}", user)
			if w.Code != 403 && w.Code != 404 {
				t.Errorf("只读账户能执行 %s %s，状态 %d", method, path, w.Code)
			}
		}
	}
	if w := call(a, "GET", "/api/v1/nodes/X/proxy/server/monitor/summary", "", user); w.Code != 503 {
		t.Fatalf("只读账号监控应返回节点离线：%d", w.Code)
	}
	info := call(a, "GET", "/api/v1/security/me", "", user)
	if info.Code != 200 || strings.Contains(info.Body.String(), "管理员") || strings.Contains(info.Body.String(), user.Value) {
		t.Fatal("只读会话返回了其他用户或令牌")
	}
	var sessions struct {
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(info.Body.Bytes(), &sessions); err != nil || len(sessions.Sessions) != 1 {
		t.Fatal(info.Body)
	}
	if w := call(a, "DELETE", "/api/v1/security/sessions/"+sessions.Sessions[0].ID, "", admin); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := call(a, "GET", "/api/v1/auth/me", "", user); w.Code != http.StatusUnauthorized {
		t.Fatal("撤销会话未生效")
	}
	if w := call(a, "GET", "/api/v1/auth/me", "", admin); w.Code != 200 {
		t.Fatal("误撤销其他会话")
	}
}

func TestSecurityTOTPAndRecovery(t *testing.T) {
	a, _ := testApp(t)
	const body = `{"username":"管理员","password":"test-password"`
	login := func(extra string) *http.Response {
		return call(a, "POST", "/api/v1/auth/login", body+extra+"}", nil).Result()
	}
	admin := login("").Cookies()[0]
	var setup struct {
		Secret string `json:"secret"`
	}
	res := call(a, "POST", "/api/v1/security/totp/setup", "{}", admin)
	if err := json.Unmarshal(res.Body.Bytes(), &setup); err != nil || setup.Secret == "" {
		t.Fatal("创建验证密钥失败")
	}
	code, err := totp.GenerateCode(setup.Secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	w := call(a, "PUT", "/api/v1/security/totp", `{"secret":"`+setup.Secret+`","code":"`+code+`"}`, admin)
	if w.Code != 200 || login("").StatusCode != 401 || login(`,"code":"`+code+`"`).StatusCode != 200 {
		t.Fatalf("两步验证登录失败 %s", w.Body)
	}
	w = call(a, "PUT", "/api/v1/security/access", `{"allowlist":"2001:db8::/48\n10.0.0.0/8"}`, admin)
	if w.Code != 200 || login("").StatusCode != 403 || call(a, "GET", "/api/v1/auth/me", "", admin).Code == 200 {
		t.Fatal("IP 限制未生效")
	}
	if err := a.UnlockAdministrator(t.Context()); err != nil || login("").StatusCode != 200 {
		t.Fatalf("本机恢复访问失败 %v", err)
	}
	var leaked int
	if err := a.DB.QueryRow("SELECT count(*) FROM audit_log WHERE instr(action,?) OR instr(action,'test-password')", setup.Secret).Scan(&leaked); err != nil || leaked > 0 {
		t.Fatal("审计记录包含密码或验证密钥")
	}
}
