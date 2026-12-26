package panel

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestInventoryViewerAcrossNodes(t *testing.T) {
	hub, agent, admin, _, id := linkedPanels(t)
	agent.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "docker":
			return []byte("{\"ID\":\"demo1\",\"Names\":\"web-1\",\"State\":\"running\",\"Image\":\"demo:1\",\"Status\":\"Up (unhealthy)\",\"Command\":\"私密指令\"}\tlpanel-site1\n"), nil
		case "systemctl":
			return []byte("demo.service loaded failed failed 测试服务\n"), nil
		}
		return nil, nil
	}
	_, err := agent.DB.Exec(`INSERT INTO sites(id,name,directory,spa,note,updated_at) VALUES('s1','官网','/srv/secret',1,'保密备注','');
INSERT INTO bindings(id,domain,payload) VALUES('b1','demo.test','{"id":"b1","kind":"site","domain":"demo.test","resource_id":"s1","certificate_status":"enabled","expires_at":"2025-01-01T00:00:00Z","certificate_error":"机密错误"}');
INSERT INTO alert_state(key,message,since) VALUES('local/url/https://example.com/test?token=机密参数','机密详情',123);`)
	if err != nil {
		t.Fatal(err)
	}
	const body = `{"username":"观察员","password":"test-viewer","role":"viewer"}`
	if w := call(hub, "POST", "/api/v1/security/users", body, admin); w.Code != http.StatusOK {
		t.Fatal(w.Body)
	}
	viewer := call(hub, "POST", "/api/v1/auth/login", body, nil).Result().Cookies()[0]
	w := call(hub, "GET", "/api/v1/nodes/"+id+"/proxy/server/inventory", "", viewer)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	for _, part := range []string{"demo.test", "官网", "demo.service", "证书已过期", "web-1", "健康检查失败", "example.com"} {
		if !strings.Contains(w.Body.String(), part) {
			t.Errorf("缺少 %s，清单 %.1200s", part, w.Body.String())
		}
	}
	for _, part := range []string{"机密", "保密备注", "/srv/secret", "私密指令"} {
		if strings.Contains(w.Body.String(), part) {
			t.Errorf("只读清单泄露 %s", part)
		}
	}
	if err := hub.updateAlerts(t.Context(), map[string]string{
		id + "/url/https://demo.test/path?key=机密": "机密",
		id + "/memory": "机密",
	}, false); err != nil {
		t.Fatal(err)
	}
	report, err := hub.inventory(t.Context())
	if err != nil || len(report.RemoteAlerts[id]) != 2 {
		t.Fatalf("远端告警归属错误：%v %v", report.RemoteAlerts, err)
	}
	for _, item := range report.Items {
		if item.ID == "site/demo.test" {
			t.Fatal("远端网站异常被记成主面板异常")
		}
	}
	w = call(hub, "GET", "/api/v1/server/inventory", "", viewer)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "demo.test") || strings.Contains(w.Body.String(), "机密") {
		t.Fatalf("主面板告警未精简为域名和状态：%.600s", w.Body.String())
	}
}
