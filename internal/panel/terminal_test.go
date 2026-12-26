package panel

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func linkedPanels(t *testing.T) (hub, agent *App, cookie *http.Cookie, origin, id string) {
	t.Helper()
	hub, _ = testApp(t)
	agent, _ = testApp(t)
	cookie = call(hub, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	server := httptest.NewServer(hub.Handler())
	t.Cleanup(server.Close)
	id = linkTestAgent(t, hub, agent, cookie, server.URL, "远程测试")
	return hub, agent, cookie, server.URL, id
}

func linkTestAgent(t *testing.T, hub, agent *App, cookie *http.Cookie, origin, name string) string {
	t.Helper()
	id, key := issueTestNode(t, hub, cookie, origin, name, "")
	if err := agent.JoinHub(t.Context(), origin, key); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		agent.runNodeAgent(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(5 * time.Second)
	for hub.nodes.client(id) == nil {
		if time.Now().After(deadline) {
			t.Fatal("等待节点连接超时")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return id
}

func TestTerminalPTYOnHubAndNode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	hub, _, cookie, origin, id := linkedPanels(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	uri := origin + "/api/v1/terminal?shell=sh&node="
	if _, response, err := websocket.Dial(ctx, uri, nil); err == nil || response == nil || response.StatusCode != 401 {
		t.Fatal("未登录可打开终端")
	}
	for _, target := range []string{"", id} {
		ws, _, err := websocket.Dial(ctx, uri+target, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie.String()}, "Origin": {origin}}})
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		for _, frame := range []string{`{"rows":37,"cols":111}`, `{"data":"stty size; echo $((235 * 11)); exit\n"}`} {
			if err := ws.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
				t.Fatal(err)
			}
		}
		var output strings.Builder
		for {
			_, part, err := ws.Read(ctx)
			if err != nil {
				break
			}
			output.Write(part)
		}
		if !strings.Contains(output.String(), "37 111") || !strings.Contains(output.String(), "2585") {
			t.Fatalf("终端 %s 没有返回预期窗口尺寸和交互内容：%s", target, output.String())
		}
	}
	if w := call(hub, "GET", "/api/v1/auth/me", "", cookie); w.Code != 200 {
		t.Fatal("退出终端影响面板会话")
	}
}
