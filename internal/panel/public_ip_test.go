package panel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestPublicIPDetection(t *testing.T) {
	requests := 0
	response := "93.184.216.34\n"
	client := &http.Client{Transport: dnsTestTransport(func(r *http.Request) string {
		requests++
		if r.Method != "GET" || r.URL.String() != "https://api64.ipify.org" {
			t.Fatalf("公网地址查询请求错误：%s", r.URL)
		}
		return response
	})}
	ips := []netip.Addr{netip.MustParseAddr("10.0.0.8"), netip.MustParseAddr("100.64.1.1"), netip.MustParseAddr("198.18.0.1")}
	ipv6 := netip.MustParseAddr("2606:4700:4700::1111")
	ipv4 := netip.MustParseAddr("1.1.1.1")
	if ip, err := detectPublicIP(t.Context(), append(ips, ipv6, ipv4), client); err != nil || ip != ipv4 || requests != 0 {
		t.Fatalf("应优先使用网卡公网 IPv4：%s，%v", ip, err)
	}
	if ip, err := detectPublicIP(t.Context(), append(ips, ipv6), client); err != nil || ip != ipv6 || requests != 0 {
		t.Fatalf("只有公网 IPv6 时不应查询外部服务：%s，%v", ip, err)
	}
	if ip, err := detectPublicIP(t.Context(), ips, client); err != nil || ip.String() != "93.184.216.34" || requests != 1 {
		t.Fatalf("应跳过内网、共享和虚拟网卡地址，使用出口 IP：%s，%v", ip, err)
	}
	response = "192.168.1.10"
	if _, err := detectPublicIP(t.Context(), ips, client); err == nil {
		t.Fatal("不能把内网 IP 当作公网查询结果")
	}
}

func TestPublicIPChangesApplyToAllDNSAccounts(t *testing.T) {
	a := domainApp(t)
	cookie := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	for _, provider := range []string{"aliyun", "cloudflare"} {
		if err := a.savePreference(t.Context(), dnsPreference, provider, map[string]string{
			"id": provider, "name": provider, "provider": provider, "address": "192.0.2.3",
		}); err != nil {
			t.Fatal(err)
		}
	}
	detections := 0
	a.detectPublicIP = func(context.Context) (netip.Addr, error) {
		detections++
		return netip.Addr{}, errors.New("无法自动获取公网 IP")
	}
	var writes []string
	a.dnsClient.Transport = dnsTestTransport(func(req *http.Request) string {
		if req.Host == "alidns.aliyuncs.com" {
			if req.Header.Get("X-Acs-Action") == "AddDomainRecord" {
				writes = append(writes, req.URL.Query().Get("Value"))
			}
			return `{"Domains":{"Domain":[{"DomainName":"example.com"}]},"RecordId":"1234"}`
		}
		if req.Method == "POST" {
			var record cloudflareItem
			if err := json.UnmarshalRead(req.Body, &record); err != nil {
				t.Error(err)
			}
			writes = append(writes, record.Content)
			return `{"success":true,"result":{"id":"1234"}}`
		}
		if req.URL.Path == "/client/v4/zones" {
			return `{"success":true,"result":[{"name":"example.org","id":"one"}]}`
		}
		return `{"success":true,"result":[]}`
	})
	const settings = "/api/v1/system/access/public-ip"
	if w := call(a, "PUT", settings, `{"public_ip":"1.1.1.1"}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	w := call(a, "POST", "/api/v1/sites", `{"hostnames":["blog.example.com","shop.example.org"]}`, cookie)
	var site siteSaveResult
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &site) != nil || site.Operation == nil {
		t.Fatal(w.Body)
	}
	waitProjectOperation(t, a, site.Operation.ID)
	if detections != 0 || !slices.Equal(writes, []string{"1.1.1.1", "1.1.1.1"}) {
		t.Fatalf("两个账户均应使用统一配置，忽略旧账户地址：%v，检测 %d 次", writes, detections)
	}
	id := site.Bindings[0].ID
	retry := func(status string) {
		t.Helper()
		result := call(a, "POST", "/api/v1/bindings/"+id+"/dns", "", cookie)
		var op Operation
		if result.Code != 202 || json.Unmarshal(result.Body.Bytes(), &op) != nil {
			t.Fatal(result.Body)
		}
		waitProjectOperationStatus(t, a, op.ID, status)
	}
	if w := call(a, "PUT", settings, `{"public_ip":""}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	retry("failed")
	b, err := a.binding(t.Context(), id)
	if err != nil || b.DNS == nil || !strings.Contains(b.DNS.Message, "无法自动获取") || len(writes) != 2 || detections != 1 {
		t.Fatalf("自动获取失败时应保留绑定并提示原因：%+v，%v", b, err)
	}
	if w := call(a, "PUT", settings, `{"public_ip":"8.8.8.8"}`, cookie); w.Code != 200 || len(writes) != 2 {
		t.Fatal("修改公网 IP 时不应主动写入 DNS")
	}
	retry("success")
	if detections != 1 || len(writes) != 3 || writes[2] != "8.8.8.8" {
		t.Fatalf("重试时未使用最新公网地址：%v", writes)
	}
}
