package panel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDNSBindingAddresses(t *testing.T) {
	a := &App{dnsLookup: func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("::ffff:192.0.2.50")}, nil
	}}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := a.waitBindingDNS(ctx, "example.com", "192.0.2.50"); err != nil {
		t.Fatal("解析结果应兼容映射为 IPv6 的 IPv4 地址")
	}
	if err := a.waitBindingDNS(ctx, "example.com", "192.0.2.51"); err == nil {
		t.Fatal("查到其他 IP 时不应发起证书验证")
	}
}

func TestDNSAccountCredentialsAndNodeScope(t *testing.T) {
	hub, node, cookie, _, id := linkedPanels(t)
	base := "/api/v1/nodes/" + id + "/proxy"
	path := "/api/v1/dns/accounts"
	settings := base + "/system/access/public-ip"
	node.detectPublicIP = func(context.Context) (netip.Addr, error) {
		return netip.MustParseAddr("8.8.8.8"), nil
	}
	if w := call(hub, "GET", settings+"/detect", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), "8.8.8.8") {
		t.Fatalf("应在从节点获取公网 IP：%s", w.Body)
	}
	if w := call(hub, "PUT", settings, `{"public_ip":"1.1.1.1"}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := call(hub, "PUT", settings, `{"public_ip":"192.168.1.5"}`, cookie); w.Code != 400 {
		t.Fatal("不应将公网 IP 改为私网地址")
	}
	config, err := LoadConfig(node.Root)
	if err != nil || config.PublicIP != "1.1.1.1" || hub.currentConfig().PublicIP != "" {
		t.Fatalf("公网 IP 应只保存到目标节点：%s，%v", config.PublicIP, err)
	}
	const input = `{"name":"测试","provider":"dnspod","key_id":"12345678","secret":"secret-token","email":"admin@example.com"}`
	if call(hub, "POST", path, input, nil).Code != 401 {
		t.Fatal("匿名请求可以管理 DNS 账户")
	}
	if w := call(hub, "POST", base+"/dns/accounts", input, cookie); w.Code != 404 {
		t.Fatal("主面板不应把 DNS 账户凭据转发到节点")
	}
	hub.dnsClient.Transport = dnsTestTransport(func(r *http.Request) string {
		if r.FormValue("login_token") != "12345678,secret-token" {
			return `{"status":{"code":"-1","message":"secret-token"}}`
		}
		return `{"status":{"code":"1"},"info":{"domain_total":1},"domains":[{"name":"example.com"}]}`
	})
	var info dnsAccountInfo
	w := call(hub, "POST", path, input, cookie)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &info) != nil || info.ID == "" ||
		strings.Contains(w.Body.String(), "12345678") || strings.Contains(w.Body.String(), "secret-token") {
		t.Fatalf("保存 DNS 账户失败或回显了凭据：%d %s", w.Code, w.Body)
	}
	if accounts, err := node.enabledDNSAccounts(t.Context()); err != nil || len(accounts) != 0 {
		t.Fatal("主面板账户不应保存到从节点")
	}
	if list := call(hub, "GET", path, "", cookie); list.Code != 200 || strings.Contains(list.Body.String(), "secret") ||
		strings.Contains(list.Body.String(), "key_id") || !strings.Contains(list.Body.String(), info.ID) ||
		strings.Contains(list.Body.String(), `"address"`) || !strings.Contains(list.Body.String(), `"public_ip":""`) {
		t.Fatalf("账户列表错误或泄露了凭据：%s", list.Body)
	}
	path += "/" + info.ID
	if w := call(hub, "PUT", path, strings.Replace(input, "12345678", "wrong", 1), cookie); w.Code != 502 || strings.Contains(w.Body.String(), "secret-token") {
		t.Fatalf("不应保存无效令牌或回显服务商原始错误：%d %s", w.Code, w.Body)
	}
	info.Name = "保留凭据"
	edited, _ := json.Marshal(info)
	if w := call(hub, "PUT", path, string(edited), cookie); w.Code != 200 {
		t.Fatalf("编辑时未沿用原凭据：%d %s", w.Code, w.Body)
	}
	if w := call(hub, "GET", path+"/domains", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), "example.com") {
		t.Fatalf("读取托管域名失败：%d %s", w.Code, w.Body)
	}
	hub.dnsClient.Transport = dnsTestTransport(func(*http.Request) string {
		t.Error("暂停账户不应访问服务商")
		return "{}"
	})
	info.Disabled = true
	edited, _ = json.Marshal(info)
	if w := call(hub, "PUT", path, string(edited), cookie); w.Code != 200 {
		t.Fatalf("暂停账户失败：%s", w.Body)
	}
	if accounts, err := hub.enabledDNSAccounts(t.Context()); err != nil || len(accounts) != 0 {
		t.Fatal("已暂停账户仍参与自动解析")
	}
	if w := call(hub, "DELETE", path, "", cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if accounts, err := preferences[dnsAccountInfo](hub, t.Context(), dnsPreference); err != nil || len(accounts) != 0 {
		t.Fatal("主面板账户未移除")
	}
}

func TestDNSBatchMatchesClosestZoneAndPreservesRecords(t *testing.T) {
	a := domainApp(t)
	ctx := t.Context()
	account := dnsAccount{ID: "one", Name: "主账户", Provider: "cloudflare", Secret: "test-secret"}
	if err := a.savePreference(ctx, dnsPreference, account.ID, account); err != nil {
		t.Fatal(err)
	}
	var pages, writes, detections int
	a.detectPublicIP = func(context.Context) (netip.Addr, error) {
		detections++
		return netip.MustParseAddr("192.0.2.5"), nil
	}
	a.dnsClient.Transport = dnsTestTransport(func(req *http.Request) string {
		if req.URL.Path == "/client/v4/zones" {
			pages++
			if req.URL.Query().Get("page") == "1" {
				return `{"success":true,"result":[{"id":"root","name":"example.com"}],"result_info":{"total_pages":2}}`
			}
			return `{"success":true,"result":[{"id":"child","name":"dev.example.com"}],"result_info":{"total_pages":2}}`
		}
		if req.Method == "POST" {
			writes++
			var item cloudflareItem
			if err := json.UnmarshalRead(req.Body, &item); err != nil || item.Name != "*.dev.example.com" || item.Content != "192.0.2.5" || req.URL.Path != "/client/v4/zones/child/dns_records" {
				t.Errorf("解析写入了错误的域名或账户：%+v，%s", item, req.URL)
			}
			return `{"success":true,"result":{"id":"123"}}`
		}
		switch req.URL.Query().Get("name") {
		case "example.com":
			return `{"success":true,"result":[{"name":"example.com","type":"A","content":"192.0.2.5"}]}`
		case "api.example.com":
			return `{"success":true,"result":[{"name":"api.example.com","type":"CNAME","content":"other.example.org"}]}`
		case "old.example.com":
			return `{"success":true,"result":[{"name":"old.example.com","type":"A","content":"192.0.2.9"}]}`
		case "*.dev.example.com":
			return `{"success":true,"result":[]}`
		}
		t.Errorf("不应读取未匹配域名的解析：%s", req.URL)
		return `{"success":false}`
	})
	body := callMCPTestTool(t, a, "sites_create", map[string]any{
		"hostnames": []string{"Example.COM.", "api.example.com", "old.example.com", "*.dev.example.com", "notexample.com"},
	}, false)
	var site siteSaveResult
	if err := json.Unmarshal(body, &site); err != nil || site.Operation == nil || site.Operation.Kind != "dns" {
		t.Fatalf("创建网站后未启动解析：%s，%v", body, err)
	}
	waitProjectOperationStatus(t, a, site.Operation.ID, "failed")
	op := callMCPTestTool(t, a, "certificates_operation", map[string]any{"operation_id": site.Operation.ID}, false)
	if detections != 1 || pages != 2 || writes != 1 || !strings.Contains(string(op), "CNAME") || strings.Contains(string(op), account.Secret) {
		t.Fatalf("获取公网 IP、分页、批量写入或冲突处理错误：%d %d %d %s", detections, pages, writes, op)
	}
	for i, status := range []string{"existing", "failed", "failed", "created", "unmatched"} {
		saved, err := a.binding(ctx, site.Bindings[i].ID)
		if err != nil || saved.DNS == nil || saved.DNS.Status != status {
			t.Errorf("解析结果未正确保存：%+v，%v", saved, err)
		}
	}
	if err := a.DeleteSite(ctx, site.ID); err != nil || writes != 1 || pages != 2 {
		t.Fatalf("删除网站不应操作 DNS：%v", err)
	}
}

func TestDNSBindingRetryIPv6AndCertificateOrder(t *testing.T) {
	a := domainApp(t)
	ctx := t.Context()
	cookie := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	const address = "2001:4860:4860::8888"
	if w := call(a, "PUT", "/api/v1/system/access/public-ip", `{"public_ip":"2001:4860:4860:0::8888"}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	account := dnsAccount{ID: "one", Name: "测试", Provider: "tencent", Secret: "dns-secret"}
	if err := a.savePreference(ctx, dnsPreference, account.ID, account); err != nil {
		t.Fatal(err)
	}
	var events []string
	a.dnsClient.Transport = dnsTestTransport(func(req *http.Request) string {
		switch req.Header.Get("X-TC-Action") {
		case "DescribeDomainList":
			events = append(events, "查域名")
			return `{"Response":{"DomainList":[{"Name":"example.com"}]}}`
		case "DescribeRecordList":
			if slices.Contains(events, "写入") {
				return `{"Response":{"RecordList":[{"Name":"@","Type":"AAAA","Value":"2001:4860:4860:0::8888","Status":"ENABLE"}]}}`
			}
			return `{"Response":{"RecordList":[]}}`
		case "CreateRecord":
			conf, _ := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
			var params map[string]any
			if !strings.Contains(string(conf), "listen [::]:80; server_name example.com;") ||
				json.UnmarshalRead(req.Body, &params) != nil || params["SubDomain"] != "@" || params["RecordType"] != "AAAA" || params["Value"] != address {
				t.Error("写入根域 AAAA 记录前应启用 IPv6 监听并使用 @ 主机记录")
			}
			events = append(events, "写入")
			return `{"Response":{"RecordId":456}}`
		}
		t.Errorf("未知请求：%s", req.URL)
		return "{}"
	})
	a.dnsLookup = func(_ context.Context, _, domain string) ([]netip.Addr, error) {
		events = append(events, "查解析")
		return []netip.Addr{netip.MustParseAddr(address)}, nil
	}
	cert := acmeTestCertificate(t, "example.com")
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "certbot" {
			events = append(events, "签发")
			dir := a.certificateDir(legacyACMEID, "example.com")
			if err := os.MkdirAll(dir, 0700); err != nil {
				return nil, err
			}
			return nil, os.WriteFile(filepath.Join(dir, "fullchain.pem"), cert, 0600)
		}
		return nil, nil
	}
	w := call(a, "POST", "/api/v1/sites", `{"hostnames":["example.com"],"auto_certificate":true}`, cookie)
	var result siteSaveResult
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Operation == nil || result.Operation.Kind != "dns_certificate" {
		t.Fatal(w.Body)
	}
	waitProjectOperation(t, a, result.Operation.ID)
	if !slices.Equal(events, []string{"查域名", "写入", "查解析", "签发"}) {
		t.Fatalf("申请证书的顺序错误：%v", events)
	}
	id := result.Bindings[0].ID
	conf, _ := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
	if !strings.Contains(string(conf), "listen [::]:443 ssl; server_name example.com;") {
		t.Fatal("启用证书后未保留 IPv6 监听")
	}
	retry := call(a, "POST", "/api/v1/bindings/"+id+"/dns", "", cookie)
	var op Operation
	if retry.Code != 202 || json.Unmarshal(retry.Body.Bytes(), &op) != nil || op.Kind != "dns" {
		t.Fatal(retry.Body)
	}
	waitProjectOperation(t, a, op.ID)
	b, err := a.binding(ctx, id)
	if err != nil || b.DNS == nil || b.DNS.Status != "existing" || b.CertificateStatus != "enabled" || len(events) != 5 {
		t.Fatalf("已生效的 IPv6 记录不应重复写入或签发：%+v，%v，%v", b, events, err)
	}
}

func TestDNSOnlyRunsForSuccessfulNewDomain(t *testing.T) {
	a := domainApp(t)
	ctx := t.Context()
	cookie := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	account := dnsAccount{ID: "one", Name: "测试", Provider: "aliyun", Secret: "hidden-secret"}
	if err := a.savePreference(ctx, dnsPreference, account.ID, account); err != nil {
		t.Fatal(err)
	}
	requests := 0
	a.dnsClient.Transport = dnsTestTransport(func(req *http.Request) string {
		requests++
		return `{"Code":"InvalidAccessKeyId","Message":"hidden-secret"}`
	})
	const path = "/api/v1/bindings"
	bind := func(body string) (Binding, *Operation) {
		t.Helper()
		w := call(a, "POST", path, body, cookie)
		var out struct {
			Binding   Binding    `json:"binding"`
			Operation *Operation `json:"operation"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Body)
		}
		return out.Binding, out.Operation
	}
	b, op := bind(`{"kind":"panel","domain":"192.0.2.1"}`)
	if op != nil {
		t.Fatal("绑定 IP 地址不应启动解析")
	}
	if _, op = bind(fmt.Sprintf(`{"kind":"panel","id":%q,"domain":"before.example.com","skip_dns":true}`, b.ID)); op != nil {
		t.Fatal("要求跳过 DNS 时仍然启动了解析")
	}
	if _, op = bind(fmt.Sprintf(`{"kind":"panel","id":%q,"domain":"Before.Example.Com."}`, b.ID)); op != nil {
		t.Fatal("同域名编辑不应触发解析")
	}
	original := a.NginxProbe
	a.NginxProbe = func(context.Context, string, string, string) error { return errors.New("未生效") }
	body := fmt.Sprintf(`{"kind":"panel","id":%q,"domain":"after.example.com"}`, b.ID)
	if w := call(a, "POST", path, body, cookie); w.Code == 200 || requests != 0 {
		t.Fatal("本地绑定失败后不应发送 DNS 请求")
	}
	a.NginxProbe = original
	if _, op = bind(body); op == nil {
		t.Fatal("改名后没有启动解析")
	}
	waitProjectOperationStatus(t, a, op.ID, "failed")
	saved, err := a.binding(ctx, b.ID)
	if err != nil || saved.Domain != "after.example.com" || saved.DNS == nil || saved.DNS.Status != "failed" ||
		strings.Contains(saved.DNS.Message, account.Secret) || requests != 1 {
		t.Fatalf("服务商出错后应保留绑定，且不应回显凭据：%+v，%v", saved, err)
	}
}
