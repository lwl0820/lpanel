package panel

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

type dnsTestTransport func(*http.Request) string

func (reply dnsTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply(r)))}, nil
}

func TestDNSDuplicateZonesAndDisabledRecord(t *testing.T) {
	zones := []dnsZone{
		{name: "example.com", account: &dnsAccount{Provider: "tencent"}},
		{name: "example.com", account: &dnsAccount{Provider: "dnspod"}},
		{name: "dev.example.com", account: &dnsAccount{Provider: "dnspod"}},
	}
	if _, err := matchDNSZone("www.example.com", zones); err == nil {
		t.Fatal("两个账户托管同一域名时不应任意选取")
	}
	b := Binding{Domain: "www.dev.example.com"}
	zone, err := matchDNSZone(b.Domain, zones)
	if err != nil || zone != zones[2] {
		t.Fatal("有独立托管的子域名时应优先使用它")
	}
	transport := dnsTestTransport(func(r *http.Request) string {
		if r.URL.Path != "/Record.List" || r.FormValue("sub_domain") != "www" {
			t.Fatalf("不应修改已有解析：%s", r.URL.Path)
		}
		if r.FormValue("offset") == "0" {
			return `{"status":{"code":"1"},"info":{"record_total":"2"},"records":[{"name":"www","type":"TXT","value":"demo"}]}`
		}
		return `{"status":{"code":"1"},"info":{"record_total":"2"},"records":[{"name":"www","type":"A","value":"192.0.2.7","enabled":"0"}]}`
	})
	a := &App{dnsClient: &http.Client{Transport: transport}}
	if _, err := a.ensureDNSRecord(t.Context(), b, zone, netip.MustParseAddr("192.0.2.7"), a.enableBindingIPv6); err == nil || !strings.Contains(err.Error(), "停用") {
		t.Fatalf("没有识别下一页的停用记录：%v", err)
	}
}

func TestDNSProviderRequests(t *testing.T) {
	const ip = "192.0.2.15"
	for _, provider := range []string{"aliyun", "tencent", "dnspod", "cloudflare"} {
		t.Run(provider, func(t *testing.T) {
			account := dnsAccount{Provider: provider, Email: "admin@example.com", KeyID: "key-id", Secret: "test-token"}
			added := 0
			transport := dnsTestTransport(func(req *http.Request) string {
				if req.URL.Scheme != "https" || strings.Contains(req.URL.String(), account.Secret) {
					t.Fatal("服务商请求须通过 HTTPS 发送，密钥不能出现在 URL 中")
				}
				query := req.URL.Query()
				auth := req.Header.Get("Authorization")
				switch provider {
				case "aliyun":
					if req.Host != "alidns.aliyuncs.com" || req.Header.Get("X-Acs-Version") != "2015-01-09" ||
						!strings.HasPrefix(auth, "ACS3-HMAC-SHA256 Credential=key-id,") || req.Header.Get("X-Acs-Signature-Nonce") == "" {
						t.Fatal("阿里云鉴权头错误")
					}
					switch req.Header.Get("X-Acs-Action") {
					case "DescribeDomains":
						if query.Get("PageNumber") == "1" {
							return `{"TotalCount":2,"Domains":{"Domain":[{"DomainName":"other.example.org"}]}}`
						}
						return `{"TotalCount":2,"Domains":{"Domain":[{"DomainName":"Example.COM."}]}}`
					case "DescribeDomainRecords":
						if query.Get("RRKeyWord") != "*.dev" || query.Get("SearchMode") != "COMBINATION" {
							t.Fatal("阿里云未按完整主机记录查找通配符")
						}
						return `{"TotalCount":1,"DomainRecords":{"Record":[{"RR":"dev","Type":"A","Value":"192.0.2.1","Status":"Enable"}]}}`
					case "AddDomainRecord":
						if query.Get("DomainName") != "example.com" || query.Get("RR") != "*.dev" ||
							query.Get("Type") != "A" || query.Get("Value") != ip || !strings.Contains(req.URL.RawQuery, "%2A.dev") {
							t.Fatalf("阿里云新增参数错误：%s", req.URL)
						}
						added++
						return `{"RecordId":"1234"}`
					}
				case "tencent":
					if req.Host != "dnspod.tencentcloudapi.com" || req.Header.Get("X-TC-Version") != "2021-03-23" ||
						!strings.HasPrefix(auth, "TC3-HMAC-SHA256 Credential=key-id/") || !strings.Contains(auth, "/dnspod/tc3_request,") {
						t.Fatal("腾讯云鉴权头错误")
					}
					var params map[string]any
					if err := json.UnmarshalRead(req.Body, &params); err != nil {
						t.Fatal(err)
					}
					switch req.Header.Get("X-TC-Action") {
					case "DescribeDomainList":
						return `{"Response":{"DomainCountInfo":{"DomainTotal":1},"DomainList":[{"Name":"example.com"}]}}`
					case "DescribeRecordList":
						if params["SubDomain"] != "*.dev" || params["ErrorOnEmpty"] != "no" {
							t.Fatalf("腾讯云主机记录筛选错误：%v", params)
						}
						return `{"Response":{"RecordCountInfo":{"TotalCount":0},"RecordList":[]}}`
					case "CreateRecord":
						if params["Domain"] != "example.com" || params["SubDomain"] != "*.dev" ||
							params["RecordLine"] != "默认" || params["RecordType"] != "A" || params["Value"] != ip {
							t.Fatalf("腾讯云新增参数错误：%v", params)
						}
						added++
						return `{"Response":{"RecordId":1234}}`
					}
				case "dnspod":
					if req.Host != "dnsapi.cn" || req.Method != "POST" || req.ParseForm() != nil ||
						req.PostForm.Get("login_token") != "key-id,test-token" || !strings.Contains(req.UserAgent(), "(admin@example.com)") {
						t.Fatal("DNSPod 未使用传统令牌和联系邮箱")
					}
					switch req.URL.Path {
					case "/Domain.List":
						return `{"status":{"code":"1"},"info":{"domain_total":1},"domains":[{"name":"example.com"}]}`
					case "/Record.List":
						if req.PostForm.Get("sub_domain") != "*.dev" {
							t.Fatal("DNSPod 主机记录筛选错误")
						}
						return `{"status":{"code":"10"}}`
					case "/Record.Create":
						if req.PostForm.Get("domain") != "example.com" || req.PostForm.Get("sub_domain") != "*.dev" ||
							req.PostForm.Get("record_line") != "默认" || req.PostForm.Get("record_type") != "A" || req.PostForm.Get("value") != ip {
							t.Fatal("DNSPod 新增参数错误")
						}
						added++
						return `{"status":{"code":"1"},"record":{"id":"1234"}}`
					}
				case "cloudflare":
					if req.Host != "api.cloudflare.com" || auth != "Bearer test-token" {
						t.Fatal("Cloudflare 未使用 API 令牌")
					}
					switch req.Method + " " + req.URL.Path {
					case "GET /client/v4/zones":
						return `{"success":true,"result":[{"name":"example.com","id":"zone-id"}]}`
					case "GET /client/v4/zones/zone-id/dns_records":
						if query.Get("name") != "*.dev.example.com" {
							t.Fatal("Cloudflare 应使用完整域名")
						}
						return `{"success":true,"result":[]}`
					case "POST /client/v4/zones/zone-id/dns_records":
						var params map[string]any
						if err := json.UnmarshalRead(req.Body, &params); err != nil {
							t.Fatal(err)
						}
						if params["name"] != "*.dev.example.com" || params["type"] != "A" ||
							params["content"] != ip || params["proxied"] != false || params["ttl"] != float64(1) {
							t.Fatalf("Cloudflare 新增参数错误：%v", params)
						}
						added++
						return `{"success":true,"result":{"id":"1234"}}`
					}
				}
				t.Fatalf("意外的请求：%s", req.URL)
				return ""
			})
			a := &App{dnsClient: &http.Client{Transport: transport}, Version: "v1.0"}
			zones, err := a.dnsZones(t.Context(), account)
			if err != nil {
				t.Fatal(err)
			}
			b := Binding{Domain: "*.dev.example.com"}
			zone, err := matchDNSZone(b.Domain, zones)
			if err != nil || zone.name != "example.com" {
				t.Fatalf("未匹配到托管域名：%v，%v", zones, err)
			}
			result, err := a.ensureDNSRecord(t.Context(), b, zone, netip.MustParseAddr(ip), a.enableBindingIPv6)
			if err != nil || added != 1 || result.Status != "created" {
				t.Fatalf("应只添加一条解析：%+v，%v", result, err)
			}
		})
	}
}
