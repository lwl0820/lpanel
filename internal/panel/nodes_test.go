package panel

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func issueTestNode(t *testing.T, hub *App, cookie *http.Cookie, origin, name, id string) (string, string) {
	t.Helper()
	path := "/api/v1/nodes"
	if id != "" {
		path += "/" + id + "/command"
	}
	w := call(hub, "POST", path, fmt.Sprintf(`{"name":%q,"hub_url":%q}`, name, origin), cookie)
	var cmd nodeCommand
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &cmd) != nil || !strings.Contains(cmd.Command, "--hub '"+origin+"'") {
		t.Fatalf("生成接入命令失败：%d %s", w.Code, w.Body)
	}
	_, tail, _ := strings.Cut(cmd.Command, "code='")
	key, _, _ := strings.Cut(tail, "'")
	if key == "" || cmd.ID == "" {
		t.Fatal("命令缺少接入码或节点编号")
	}
	return cmd.ID, key
}

func TestNodeEnrollment(t *testing.T) {
	hub, _ := testApp(t)
	if w := call(hub, "POST", "/api/v1/nodes", "{}", nil); w.Code != 401 {
		t.Fatal("匿名请求可以创建节点")
	}
	cookie := call(hub, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	for _, invalid := range []string{"http://panel.example:8443", "https://panel.example/entry", "https://user@panel.example", "https://host.example';echo", "http://192.168.1.1"} {
		if _, err := hubOrigin(invalid); err == nil {
			t.Errorf("接受无效主面板地址 %s", invalid)
		}
	}
	hub.Config.LoginPath = "/private"
	origin := "https://[2001:db8::1]:8443"
	id, old := issueTestNode(t, hub, cookie, origin, "上海", "")
	if w := call(hub, "PUT", "/api/v1/nodes/"+id, `{"name":"上海一","group":"华东","tags":"生产，云 主机","note":"测试备注"}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if items, err := hub.panelNodes(t.Context()); err != nil || len(items) != 1 || items[0].Name != "上海一" || items[0].Group != "华东" || items[0].Tags != "生产, 云, 主机" || items[0].Note != "测试备注" {
		t.Fatalf("编辑节点没有保留资料：%v %v", items, err)
	}
	_, key := issueTestNode(t, hub, cookie, origin, "", id)
	script := func(code string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", agentInstallPath, nil)
		req.Header.Set("Authorization", "Bearer "+code)
		req.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		hub.Handler().ServeHTTP(w, req)
		return w
	}
	if w := script(old); w.Code != 401 {
		t.Fatal("已替换的命令仍能使用")
	}
	if w := script(key); w.Code != 200 || !strings.Contains(w.Body.String(), "agent join --root") || strings.Contains(w.Body.String(), key) {
		t.Fatal("自定义入口不能使用接入码获取安装脚本，或脚本中包含凭据")
	}
	if _, err := hub.DB.Exec("UPDATE nodes SET expires_at=1"); err != nil {
		t.Fatal(err)
	}
	list := call(hub, "GET", "/api/v1/nodes", "", cookie).Body.String()
	if script(key).Code != 401 || !strings.Contains(list, `"state":"expired"`) || strings.Contains(list, key) {
		t.Fatalf("过期节点状态错误：%s", list)
	}
}

func TestNodeProxyAndBatch(t *testing.T) {
	hub, _ := testApp(t)
	agent, root := testApp(t)
	cookie := call(hub, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	hub.Config.LoginPath = "/hub-entry"
	server := httptest.NewServer(hub.Handler())
	defer server.Close()
	id, key := issueTestNode(t, hub, cookie, server.URL, "北京", "")
	otherID, _ := issueTestNode(t, hub, cookie, server.URL, "广州", "")
	if err := agent.JoinHub(t.Context(), server.URL, key); err != nil {
		t.Fatal(err)
	}
	if err := agent.JoinHub(t.Context(), server.URL, key); err == nil {
		t.Fatal("接入码可重复使用")
	}
	// 重开从面板后保留接入关系，独立登录入口仍然有效。
	reopened, err := Open(root, "v2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.Config.LoginPath = "/agent-entry"
	reopened.Mux.HandleFunc("POST agent/api/v1/system/updates/check", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, UpgradeState{Latest: "v2.1.0", Available: true})
	})
	reopened.Mux.HandleFunc("POST agent/api/v1/system/updates/upgrade", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 202, Operation{ID: "upgrade-id", Status: "running"})
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		reopened.runNodeAgent(ctx)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("节点连接没有随服务退出")
		}
	}()
	deadline := time.Now().Add(3 * time.Second)
	for hub.nodes.client(id) == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	list := call(hub, "GET", "/api/v1/nodes", "", cookie).Body.String()
	if !strings.Contains(list, `"state":"online"`) || !strings.Contains(list, "v2.0.0") || strings.Contains(list, "lpa_") {
		t.Fatalf("节点未上线或泄露凭据：%s", list)
	}
	prefix := "/api/v1/nodes/" + id + "/proxy"
	if w := call(hub, "GET", prefix+"/system/version", "", nil); w.Code == 200 {
		t.Fatal("匿名请求能访问节点")
	}
	for _, path := range []string{"/nodes", "/auth/me", "/agent/connect"} {
		if w := call(hub, "GET", prefix+path, "", cookie); w.Code != 404 {
			t.Fatalf("越过节点范围：%s %d", path, w.Code)
		}
	}
	if w := call(hub, "GET", prefix+"/system/access", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), "/agent-entry") || strings.Contains(w.Body.String(), "lpa_") {
		t.Fatalf("未读取到从面板访问配置：%d %s", w.Code, w.Body)
	}
	if w := call(hub, "PUT", prefix+"/server/statistics/retention", `{"days":18}`, cookie); w.Code != 200 || w.Header().Get("X-LPanel-Operation") != "" {
		t.Fatalf("保存节点的日志设置失败或返回了内部响应头：%d %s", w.Code, w.Body)
	}
	var action string
	if err := hub.DB.QueryRow("SELECT action FROM audit_log ORDER BY id DESC LIMIT 1").Scan(&action); err != nil || !strings.Contains(action, "北京 · 网站访问日志保留 18 天") {
		t.Fatalf("主面板操作记录缺少目标或节点操作名称：%q，%v", action, err)
	}
	file := filepath.Join(root, "文件 & 备份.txt")
	if err := os.WriteFile(file, []byte("测试文件"), 0600); err != nil {
		t.Fatal(err)
	}
	w := call(hub, "GET", prefix+"/server/files/download?path="+url.QueryEscape(file), "", cookie)
	if w.Code != 200 || w.Body.String() != "测试文件" || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("附件代理失败：%d %s", w.Code, w.Body)
	}
	t.Run("分片上传归属主面板的原登录会话", func(t *testing.T) {
		route := prefix + "/server/files/uploads"
		path := filepath.Join(root, "节点分片上传")
		req := httptest.NewRequest("POST", route, strings.NewReader(fmt.Sprintf(`{"path":%q,"size":6}`, path)))
		req.AddCookie(cookie)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		hub.Handler().ServeHTTP(response, req)
		var upload struct {
			ID string `json:"id"`
		}
		if response.Code != 201 || json.Unmarshal(response.Body.Bytes(), &upload) != nil || upload.ID == "" {
			t.Fatalf("创建上传失败：%d %s", response.Code, response.Body)
		}
		route += "/" + upload.ID
		other := call(hub, "POST", "/hub-entry", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
		if w := call(hub, "DELETE", route, "", other); w.Code != 404 {
			t.Fatal("另一会话可取消原会话的上传")
		}
		if w := call(hub, "PUT", route+"?offset=0", "分片", cookie); w.Code != 200 {
			t.Fatalf("上传分片失败：%s", w.Body)
		}
		if w := call(hub, "POST", route+"/complete", "", cookie); w.Code != 200 {
			t.Fatalf("完成上传失败：%s", w.Body)
		}
		if content, err := os.ReadFile(path); err != nil || string(content) != "分片" {
			t.Fatalf("分片内容错误：%s，%v", content, err)
		}
	})

	batch := func(action string) string {
		w := call(hub, "POST", "/api/v1/nodes/batch", fmt.Sprintf(`{"action":%q,"ids":[%q,%q]}`, action, id, otherID), cookie)
		if w.Code != 200 {
			t.Fatalf("批量操作失败：%s", w.Body)
		}
		return w.Body.String()
	}
	if result := batch("upgrade"); !strings.Contains(result, `"operation_id":"upgrade-id"`) || !strings.Contains(result, `"status":"failed"`) {
		t.Fatalf("未分别报告升级进度与失败：%s", result)
	}
	var token string
	if err := reopened.DB.QueryRow("SELECT token FROM agent_connection").Scan(&token); err != nil {
		t.Fatal(err)
	}
	if result := batch("delete"); strings.Count(result, `"status":"deleted"`) != 2 {
		t.Fatalf("批量删除失败：%s", result)
	}
	if w := call(hub, "GET", prefix+"/system/version", "", cookie); w.Code != 503 {
		t.Fatal("已删除的节点仍可访问或请求落到了主面板")
	}
	req := httptest.NewRequest("GET", agentConnectPath, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "127.0.0.1:56789"
	retry := httptest.NewRecorder()
	hub.Handler().ServeHTTP(retry, req)
	if retry.Code != 401 {
		t.Fatal("已撤销的节点凭据仍可重连")
	}
}
