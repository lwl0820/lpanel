package panel

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func linkedDNSPanels(t *testing.T) (hub, node *App, cookie *http.Cookie, base string) {
	t.Helper()
	hub, _ = testApp(t)
	node = domainApp(t)
	cookie = call(hub, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	server := httptest.NewServer(hub.Handler())
	t.Cleanup(server.Close)
	id := linkTestAgent(t, hub, node, cookie, server.URL, "网站节点")
	hub.detectPublicIP = func(context.Context) (netip.Addr, error) {
		t.Error("不应使用主面板公网地址")
		return netip.Addr{}, nil
	}
	return hub, node, cookie, "/api/v1/nodes/" + id + "/proxy"
}

func TestDNSHubBindingUsesNodeIPAndLocalCertificate(t *testing.T) {
	hub, node, cookie, base := linkedDNSPanels(t)
	account := dnsAccount{ID: "hub", Provider: "cloudflare", Name: "全局", Secret: "hub-token"}
	if err := hub.savePreference(t.Context(), dnsPreference, account.ID, account); err != nil {
		t.Fatal(err)
	}
	const address = "2606:4700:4700::1111"
	const domain = "site.example.com"
	var events []string
	node.detectPublicIP = func(context.Context) (netip.Addr, error) {
		events = append(events, "节点 IP")
		return netip.MustParseAddr(address), nil
	}
	node.dnsClient.Transport = dnsTestTransport(func(*http.Request) string {
		t.Error("从节点不能调用 DNS 服务商")
		return "{}"
	})
	hub.dnsClient.Transport = dnsTestTransport(func(req *http.Request) string {
		if req.Header.Get("Authorization") != "Bearer hub-token" {
			t.Error("没有使用主面板账户")
		}
		if req.URL.Path == "/client/v4/zones" {
			events = append(events, "主面板查域名")
			return `{"success":true,"result":[{"name":"example.com","id":"zone"}]}`
		}
		if req.Method == "POST" {
			conf, _ := os.ReadFile(filepath.Join(node.Config.NginxConfigDir, "lpanel.conf"))
			var record cloudflareItem
			if !strings.Contains(string(conf), "listen [::]:80; server_name "+domain+";") ||
				json.UnmarshalRead(req.Body, &record) != nil || record.Name != domain || record.Type != "AAAA" || record.Content != address {
				t.Errorf("应在节点启用 IPv6 后添加正确的 AAAA 记录：%+v", record)
			}
			events = append(events, "主面板写入")
			return `{"success":true,"result":{"id":"new"}}`
		}
		if req.URL.Query().Get("name") == "old.example.com" {
			return `{"success":true,"result":[{"name":"old.example.com","type":"CNAME","content":"elsewhere.example.org"}]}`
		}
		return `{"success":true,"result":[]}`
	})
	node.dnsLookup = func(_ context.Context, _, name string) ([]netip.Addr, error) {
		events = append(events, "节点查解析 "+name)
		return []netip.Addr{netip.MustParseAddr(address)}, nil
	}
	cert := acmeTestCertificate(t, domain)
	node.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "certbot" {
			return nil, nil
		}
		events = append(events, "节点签发")
		dir := node.certificateDir(legacyACMEID, domain)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(filepath.Join(dir, "fullchain.pem"), cert, 0600)
	}
	w := call(hub, "POST", base+"/sites", `{"hostnames":["Site.Example.COM.","old.example.com"],"auto_certificate":true}`, cookie)
	var out siteSaveResult
	if w.Code != 201 || w.Header().Get(hubDNSHeader) != "" || json.Unmarshal(w.Body.Bytes(), &out) != nil ||
		out.Operation == nil || out.Operation.Kind != "dns_certificate" || len(out.Bindings) != 2 {
		t.Fatalf("建站失败或响应泄露内部批次号：%d %s", w.Code, w.Body)
	}
	waitProjectOperationStatus(t, node, out.Operation.ID, "failed")
	if !slices.Equal(events, []string{"主面板查域名", "节点 IP", "主面板写入", "节点查解析 " + domain, "节点签发"}) {
		t.Fatalf("主从分工、批量 IP 获取次数或证书顺序错误：%v", events)
	}
	op := call(hub, "GET", base+"/operations/"+out.Operation.ID, "", cookie)
	if op.Code != 200 || !strings.Contains(op.Body.String(), "CNAME") || strings.Contains(op.Body.String(), account.Secret) {
		t.Fatalf("从节点任务未记录冲突或泄露凭据：%s", op.Body)
	}
	b, err := node.binding(t.Context(), out.Bindings[0].ID)
	if err != nil || !b.ListenIPv6 || b.DNS == nil || b.DNS.Address != address || b.DNS.Status != "created" || b.CertificateStatus != "enabled" {
		t.Fatalf("从节点未保存解析和证书：%+v，%v", b, err)
	}
	if items, err := hub.ListBindings(t.Context()); err != nil || len(items) != 0 {
		t.Fatal("主面板不应保存从节点绑定")
	}
}

func TestDNSHubAndDirectLoginSelectDifferentAccounts(t *testing.T) {
	hub, node, cookie, base := linkedDNSPanels(t)
	localCookie := call(node, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	account := dnsAccount{ID: "one", Provider: "cloudflare", Name: "从节点", Secret: "local-token"}
	if err := node.savePreference(t.Context(), dnsPreference, account.ID, account); err != nil {
		t.Fatal(err)
	}
	var writes []string
	for app, token := range map[*App]string{hub: "hub-token", node: "local-token"} {
		app.dnsClient.Transport = dnsTestTransport(func(req *http.Request) string {
			if req.Header.Get("Authorization") != "Bearer "+token {
				t.Error("使用了其他面板的凭据")
			}
			if req.URL.Path == "/client/v4/zones" {
				return `{"success":true,"result":[{"name":"example.com","id":"zone"}]}`
			}
			if req.Method == "POST" {
				var record cloudflareItem
				if err := json.UnmarshalRead(req.Body, &record); err != nil {
					t.Error(err)
				}
				writes = append(writes, token+" "+record.Name+" "+record.Content)
				return `{"success":true,"result":{"id":"record"}}`
			}
			return `{"success":true,"result":[]}`
		})
	}
	if w := call(hub, "PUT", base+"/system/access/public-ip", `{"public_ip":"1.1.1.1"}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	w := call(hub, "POST", base+"/bindings", `{"kind":"panel","domain":"panel.example.com"}`, cookie)
	var out struct {
		Binding   Binding    `json:"binding"`
		Operation *Operation `json:"operation"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Operation != nil || out.Binding.ID == "" {
		t.Fatalf("主面板未配置账户时不应使用从节点的账户：%s", w.Body)
	}
	retry := "/bindings/" + out.Binding.ID + "/dns"
	if w := call(hub, "POST", base+retry, "", cookie); w.Code != 400 || !strings.Contains(w.Body.String(), "主面板") {
		t.Fatalf("主面板未配置账户时重试应提示添加账户：%s", w.Body)
	}
	account.Name, account.Secret = "主面板", "hub-token"
	if err := hub.savePreference(t.Context(), dnsPreference, account.ID, account); err != nil {
		t.Fatal(err)
	}
	run := func(app *App, path string, auth *http.Cookie) {
		t.Helper()
		resp := call(app, "POST", path, "", auth)
		var op Operation
		if resp.Code != 202 || json.Unmarshal(resp.Body.Bytes(), &op) != nil || op.Kind != "dns" {
			t.Fatal(resp.Body)
		}
		waitProjectOperation(t, node, op.ID)
	}
	run(hub, base+retry, cookie)
	if w := call(hub, "PUT", base+"/system/access/public-ip", `{"public_ip":"8.8.8.8"}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	run(hub, base+retry, cookie)
	run(node, "/api/v1"+retry, localCookie)
	if !slices.Equal(writes, []string{"hub-token panel.example.com 1.1.1.1", "hub-token panel.example.com 8.8.8.8", "local-token panel.example.com 8.8.8.8"}) {
		t.Fatalf("应按访问入口选择账户，重试时使用节点最新 IP：%v", writes)
	}
}
