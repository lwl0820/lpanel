package panel

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func domainApp(t *testing.T) *App {
	t.Helper()
	a, _ := testApp(t)
	a.Config.NginxConfigDir = filepath.Join(a.Root, "nginx")
	a.nginxErrorLog = filepath.Join(a.Root, "error.log")
	a.Config.AgreeTOS = true
	if err := a.saveLegacyAccessConfig(t.Context(), a.Config); err != nil {
		t.Fatal(err)
	}
	a.Command = func(context.Context, string, ...string) ([]byte, error) { return nil, nil }
	a.NginxProbe = func(context.Context, string, string, string) error { return nil }
	return a
}

func TestProgramBindingRetainsEndpointAndRollsBackRemoval(t *testing.T) {
	a := domainApp(t)
	ctx := t.Context()
	const id = "program-one"
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO programs (id, name, entry, args, run_user) VALUES (?, '测试程序', '', '', '')`, id); err != nil {
		t.Fatal(err)
	}
	b := Binding{
		ID: "first", Kind: "program", ResourceID: id, Domain: "app.example.com",
		Upstream: "http://[::1]:8080", CertificateStatus: "enabled", ExpiresAt: "2027-01-01",
	}
	for _, item := range []Binding{
		b,
		{ID: "second", Kind: "program", ResourceID: id, Domain: "second.example.com", Upstream: "http://127.0.0.1:8080"},
		{ID: "other", Kind: "project", ResourceID: id, Domain: "other.example.com", Upstream: "http://127.0.0.1:8081"},
		{ID: "other-program", Kind: "program", ResourceID: "program-two", Domain: "other-app.example.com", Upstream: "http://127.0.0.1:8082"},
	} {
		if err := a.storeBinding(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	b.Upstream = "https://[::1]:8080"
	b.AutoCertificate = true
	saved, err := a.SaveBinding(ctx, b)
	if err != nil || saved.Upstream != b.Upstream || saved.CertificateStatus != "enabled" || saved.ExpiresAt != b.ExpiresAt {
		t.Fatalf("编辑已停止程序的绑定时，应保留监听目标与证书，结果为 %+v，错误为 %v", saved, err)
	}
	b.Upstream = "http://[::1]:8081"
	if _, err := a.SaveBinding(ctx, b); err == nil || !strings.Contains(err.Error(), "程序当前未监听") {
		t.Fatalf("停止的程序不能换到新端口，错误为 %v", err)
	}
	path := filepath.Join(a.Config.NginxConfigDir, "lpanel.conf")
	previous, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, proxy, found := strings.Cut(string(previous), "proxy_pass https://[::1]:8080;")
	proxy, _, _ = strings.Cut(proxy, "}")
	if !found || !strings.Contains(proxy, "proxy_set_header Upgrade $http_upgrade;") {
		t.Fatal("程序的 IPv6 上游应支持 WebSocket")
	}
	a.NginxProbe = func(context.Context, string, string, string) error { return errors.New("新配置未生效") }
	if err := a.deleteProgramBindingsLocked(ctx, id); err == nil {
		t.Fatal("代理应用失败时应返回错误")
	}
	items, err := a.ListBindings(ctx)
	if err != nil || len(items) != 4 {
		t.Fatalf("代理应用失败后应保留所有原绑定，得到 %+v，错误为 %v", items, err)
	}
	if current, err := os.ReadFile(path); err != nil || string(current) != string(previous) {
		t.Fatalf("代理应用失败后应恢复原配置，错误为 %v", err)
	}
	a.NginxProbe = func(context.Context, string, string, string) error { return nil }
	if err := a.deleteProgramBindingsLocked(ctx, id); err != nil {
		t.Fatal(err)
	}
	items, err = a.ListBindings(ctx)
	if err != nil || len(items) != 2 || items[0].ID != "other-program" || items[1].ID != "other" {
		t.Fatalf("删除程序应只移除该程序的绑定，得到 %+v，错误为 %v", items, err)
	}
}

func TestBindingConfigAndRollback(t *testing.T) {
	a := domainApp(t)
	ctx := context.Background()
	b, err := a.SaveBinding(ctx, Binding{Kind: "project", Domain: "app.example.com", Upstream: "http://127.0.0.1:8080"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveBinding(ctx, Binding{Kind: "project", Domain: "other.example.com", Upstream: "http://127.0.0.1:8081"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.Config.NginxConfigDir, "lpanel.conf")
	old, _ := os.ReadFile(path)
	for _, part := range []string{"/.well-known/acme-challenge/", "listen 8443", "current/web"} {
		if !strings.Contains(string(old), part) {
			t.Fatalf("缺少配置 %s", part)
		}
	}
	const upgradeMap = "map $http_upgrade $lpanel_connection_upgrade"
	const header = managedNginxHeader + nginxTemplateRevision + upgradeMap + " {\n    default upgrade;\n    \"\" close;\n}\n"
	if !strings.HasPrefix(string(old), header) || strings.Count(string(old), upgradeMap) != 1 {
		t.Fatal("配置开头应包含管理标记及唯一的连接升级映射")
	}
	for _, upstream := range []string{b.Upstream, "http://127.0.0.1:8081"} {
		_, projectLocation, found := strings.Cut(string(old), "proxy_pass "+upstream+";")
		if !found {
			t.Fatalf("缺少上游 %s 的项目反代配置", upstream)
		}
		projectLocation, _, _ = strings.Cut(projectLocation, "}")
		for _, part := range []string{
			"proxy_http_version 1.1;",
			"proxy_set_header Upgrade $http_upgrade;",
			"proxy_set_header Connection $lpanel_connection_upgrade;",
			"proxy_set_header X-Real-IP $remote_addr;",
			"proxy_set_header X-Forwarded-For $remote_addr;",
		} {
			if !strings.Contains(projectLocation, part) {
				t.Fatalf("上游 %s 的项目反代缺少配置 %s", upstream, part)
			}
		}
	}
	a.Command = func(context.Context, string, ...string) ([]byte, error) {
		return []byte("无效配置"), fmt.Errorf("检查失败")
	}
	b.Upstream = "http://127.0.0.1:9090"
	if _, err = a.SaveBinding(ctx, b); err == nil {
		t.Fatal("检查失败却保存成功")
	}
	current, _ := os.ReadFile(path)
	if string(current) != string(old) {
		t.Fatal("旧配置未恢复")
	}
	saved, _ := a.binding(ctx, b.ID)
	if saved.Upstream != "http://127.0.0.1:8080" {
		t.Fatal("绑定未恢复")
	}
}
func TestNginxHTTP2Config(t *testing.T) {
	const module = "configure arguments: --with-http_realip_module --with-http_v2_module\n"
	bindings := []Binding{
		{Kind: "project", Domain: "app.example.com", Upstream: "http://127.0.0.1:8080", CertificateStatus: "enabled"},
		{Kind: "program", Domain: "program.example.com", Upstream: "http://127.0.0.1:8081", CertificateStatus: "enabled"},
		{Kind: "project", Domain: "disabled.example.com", Upstream: "http://127.0.0.1:8082", CertificateStatus: "enabled", HTTP2: new(false)},
		{Kind: "project", Domain: "plain.example.com", Upstream: "http://127.0.0.1:8083"},
		{Kind: "site", Domain: "site.example.com", CertificateStatus: "enabled"},
		{Kind: "panel", Domain: "panel.example.com", CertificateStatus: "enabled"},
	}
	for _, tc := range []struct {
		name   string
		output string
		mode   string
	}{
		{"旧版监听选项", "nginx version: nginx/1.25.0\n" + module, "shared"},
		{"新版虚拟主机指令", "nginx version: nginx/1.25.1\n" + module, "per_domain"},
		{"缺少模块", "nginx version: nginx/1.26.3\nconfigure arguments: --with-http_realip_module\n", "unavailable"},
		{"未识别版本", module, "unavailable"},
		{"查询失败", "", "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := domainApp(t)
			a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
				if name == "nginx" && len(args) == 1 && args[0] == "-V" {
					if tc.output == "" {
						return nil, errors.New("无法查询 Nginx 版本")
					}
					return []byte(tc.output), nil
				}
				return nil, nil
			}
			if err := a.applyNginxBindings(t.Context(), a.currentConfig(), bindings); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range bindings {
				listen, body, ok := strings.Cut(string(data), "server_name "+b.Domain+";\n")
				if !ok {
					t.Fatalf("缺少域名 %s 的服务配置", b.Domain)
				}
				_, listen, _ = strings.CutLast(listen, "server {")
				firstLine, _, _ := strings.Cut(body, "\n")
				directive, found := strings.CutPrefix(firstLine, "http2 ")
				if !found {
					directive = ""
				}
				proxyTLS := b.CertificateStatus == "enabled" && (b.Kind == "project" || b.Kind == "program")
				wantDirective := ""
				if proxyTLS && tc.mode == "per_domain" {
					wantDirective = "on;"
					if b.Domain == "disabled.example.com" {
						wantDirective = "off;"
					}
				}
				if directive != wantDirective || strings.Contains(listen, "ssl http2;") != (proxyTLS && tc.mode == "shared") {
					t.Errorf("%s 的 HTTP/2 配置不正确：%q，%q", b.Domain, listen, firstLine)
				}
			}
			login := call(a, http.MethodPost, "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil)
			response := call(a, http.MethodGet, "/api/v1/bindings/http2", "", login.Result().Cookies()[0])
			if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != fmt.Sprintf(`{"mode":%q}`, tc.mode) {
				t.Errorf("能力查询返回 %d %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestCertificateFailureKeepsHTTP(t *testing.T) {
	a := domainApp(t)
	ctx := context.Background()
	b, err := a.SaveBinding(ctx, Binding{Kind: "panel", Domain: "panel.example.com", AutoCertificate: true})
	if err != nil {
		t.Fatal(err)
	}
	a.Command = func(_ context.Context, name string, _ ...string) ([]byte, error) {
		if name == "certbot" {
			return []byte("域名验证失败"), fmt.Errorf("验证失败")
		}
		return nil, nil
	}
	if err = a.RequestCertificate(ctx, b.ID); err == nil {
		t.Fatal("错误签发成功")
	}
	saved, _ := a.binding(ctx, b.ID)
	if saved.CertificateStatus != "failed" || !strings.Contains(saved.CertificateError, "域名验证失败") {
		t.Fatalf("失败状态错误：%+v", saved)
	}
	if a.Config.HTTPS {
		t.Fatal("失败却启用HTTPS")
	}
	data, _ := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
	if strings.Contains(string(data), "ssl_certificate") {
		t.Fatal("失败却写入HTTPS配置")
	}
}
func TestCertificateEnablesOnlyAfterReload(t *testing.T) {
	a := domainApp(t)
	ctx := context.Background()
	b, err := a.SaveBinding(ctx, Binding{Kind: "panel", Domain: "panel.example.com", AutoCertificate: true})
	if err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: b.Domain}, DNSNames: []string{b.Domain}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "certbot" {
			joined := strings.Join(args, " ")
			for _, flag := range []string{"--webroot", "--cert-name panel.example.com", "--config-dir", "--work-dir", "--logs-dir"} {
				if !strings.Contains(joined, flag) {
					t.Errorf("缺少证书参数 %s", flag)
				}
			}
			dir := filepath.Join(a.Root, "data/acme/live", b.Domain)
			if err = os.MkdirAll(dir, 0700); err != nil {
				return nil, err
			}
			return nil, os.WriteFile(filepath.Join(dir, "fullchain.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600)
		}
		return nil, nil
	}
	if err = a.RequestCertificate(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	saved, _ := a.binding(ctx, b.ID)
	if saved.CertificateStatus != "enabled" || saved.ExpiresAt == "" || !a.Config.HTTPS {
		t.Fatal("证书未生效")
	}
	data, _ := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
	if !strings.Contains(string(data), "listen 8443 ssl") || strings.Contains(string(data), "listen 80") {
		t.Fatal("启用 HTTPS 后应仅监听面板端口")
	}
	a.Command = func(context.Context, string, ...string) ([]byte, error) {
		return []byte("续期失败"), fmt.Errorf("失败")
	}
	if err = a.RequestCertificate(ctx, b.ID); err == nil {
		t.Fatal("失败未上报")
	}
	saved, _ = a.binding(ctx, b.ID)
	if saved.CertificateStatus != "enabled" || !a.Config.HTTPS {
		t.Fatal("失败关闭了已有HTTPS")
	}
}
func TestBindingValidationAndDeletion(t *testing.T) {
	a := domainApp(t)
	ctx := context.Background()
	if _, err := a.SaveBinding(ctx, Binding{Kind: "project", Domain: "*.example.com", Upstream: "http://127.0.0.1:80"}); err == nil {
		t.Fatal("允许泛域名")
	}
	a.Config.AgreeTOS = false
	if err := a.saveLegacyAccessConfig(t.Context(), a.Config); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveBinding(ctx, Binding{Kind: "panel", Domain: "panel.example.com", AutoCertificate: true}); err == nil {
		t.Fatal("未接受条款允许申请")
	}
	dir := filepath.Join(a.Root, "website")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	b, err := a.SaveBinding(ctx, Binding{Kind: "site", Domain: "site.example.com", Directory: dir, SPA: true})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
	if !strings.Contains(string(data), "try_files $uri $uri/ /index.html") {
		t.Fatal("SPA回退未写入")
	}
	if err = a.DeleteBinding(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir); err != nil {
		t.Fatal("删除绑定移除了目录")
	}
	if call(a, "GET", "/api/v1/bindings", "", nil).Code != 401 {
		t.Fatal("未登录可查询绑定")
	}
}

func TestCLIOpenDoesNotInterruptServiceOperations(t *testing.T) {
	a := domainApp(t)
	for _, value := range []struct{ id, kind string }{{"active-deploy", "deploy"}, {"active-upgrade", "upgrade"}} {
		if _, err := a.DB.Exec("INSERT INTO operations(id,kind,status,created_at,updated_at) VALUES(?,?,'running','','')", value.id, value.kind); err != nil {
			t.Fatal(err)
		}
	}
	// 续期等 CLI 复用 Open，不应改变仍在主服务执行的操作。
	second, err := Open(a.Root, "v0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	var status string
	if err = second.DB.QueryRow("SELECT status FROM operations WHERE id='active-deploy'").Scan(&status); err != nil || status != "running" {
		t.Fatal("CLI误标记主服务操作中断")
	}
	second.Config.Listen = "无效监听地址"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err = second.Serve(ctx); err == nil {
		t.Fatal("应拒绝无效监听地址")
	}
	if err = second.DB.QueryRow("SELECT status FROM operations WHERE id='active-deploy'").Scan(&status); err != nil || status != "failed" {
		t.Fatal("主服务启动未标记中断操作")
	}
	if err = second.DB.QueryRow("SELECT status FROM operations WHERE id='active-upgrade'").Scan(&status); err != nil || status != "running" {
		t.Fatal("独立升级工作被误标中断")
	}
}

func TestReloadSignalWithoutActivationDoesNotCommit(t *testing.T) {
	for _, failure := range []string{"标识不匹配", "入口不可达", "请求超时"} {
		t.Run(failure, func(t *testing.T) {
			a := domainApp(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			b, err := a.SaveBinding(ctx, Binding{Kind: "panel", Domain: "panel.example.com"})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(a.Config.NginxConfigDir, "lpanel.conf")
			old, _ := os.ReadFile(path)
			previous := a.Config
			restored := false
			a.Command = func(commandCtx context.Context, name string, args ...string) ([]byte, error) {
				if name == "systemctl" {
					data, _ := os.ReadFile(path)
					if string(data) == string(old) {
						if commandCtx.Err() != nil {
							t.Error("恢复继承了已取消context")
						}
						restored = true
					}
				}
				return nil, nil
			}
			b.Domain = "new.example.com"
			// 确认探针使用候选域名，而不是尚未提交的 Config.PanelDomain。
			a.NginxProbe = func(_ context.Context, address, host, marker string) error {
				if host != b.Domain || address != "http://127.0.0.1:8443/.lpanel/config" || marker == "" {
					t.Error("未使用候选域名、协议、端口或配置标识")
				}
				if failure == "请求超时" {
					cancel()
				}
				return fmt.Errorf("%s", failure)
			}
			if _, err = a.SaveBinding(ctx, b); err == nil {
				t.Fatal("reload返回0被误判为生效")
			}
			data, _ := os.ReadFile(path)
			if string(data) != string(old) || !restored {
				t.Fatal("旧配置未恢复并重载")
			}
			saved, err := a.binding(context.Background(), b.ID)
			if err != nil || saved.Domain != previous.PanelDomain {
				t.Fatal("旧绑定未恢复")
			}
			persisted, err := LoadConfig(a.Root)
			if err != nil || persisted != previous || a.Config != previous {
				t.Fatal("候选配置被提交")
			}
		})
	}
}

func TestCertificateActivationProbeFailurePreservesPreviousAccess(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			a := domainApp(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b, err := a.SaveBinding(ctx, Binding{Kind: "panel", Domain: "panel.example.com", AutoCertificate: true})
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(a.Root, "data/acme/live", b.Domain)
			if err = os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, "fullchain.pem"), acmeTestCertificate(t, b.Domain), 0600); err != nil {
				t.Fatal(err)
			}
			if enabled {
				if err = a.RequestCertificate(ctx, b.ID); err != nil {
					t.Fatal(err)
				}
			}
			old, _ := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
			previous := a.Config
			const past = "2026/12/27 12:00:00 [emerg] 11#11: bind() to 0.0.0.0:80 failed (98: Address already in use)\n"
			if err := os.WriteFile(a.nginxErrorLog, []byte(past), 0600); err != nil {
				t.Fatal(err)
			}
			a.NginxProbe = func(_ context.Context, address, host, marker string) error {
				if strings.Contains(address, "/"+http01Directory+"/") {
					return nil
				}
				if !strings.HasPrefix(address, "https://127.0.0.1:8443/") {
					t.Errorf("未探测候选HTTPS：%s", address)
				}
				// 重载命令已经成功，主进程稍后才记录监听失败。
				const current = "2026/12/27 12:01:00 [emerg] 11#11: bind() to 0.0.0.0:443 failed (98: Address already in use)\n" +
					"2026/12/27 12:01:00 [emerg] 11#11: still could not bind()\n"
				if err := os.WriteFile(a.nginxErrorLog, []byte(past+current), 0600); err != nil {
					t.Fatal(err)
				}
				cancel()
				return fmt.Errorf("候选配置标识未生效")
			}
			if err = a.RequestCertificate(ctx, b.ID); err == nil {
				t.Fatal("未生效却报告证书成功")
			}
			message := err.Error()
			if !strings.Contains(message, "证书已取得") || !strings.Contains(message, "443 端口已被占用") ||
				!strings.Contains(message, "重试") || strings.Contains(message, "配置标识") {
				t.Fatalf("应直接提示本次冲突的端口和处理办法：%s", message)
			}
			conflict, ok := errors.AsType[*nginxPortConflict](err)
			if !ok || !strings.Contains(conflict.detail.Error(), "0.0.0.0:443") || !strings.Contains(conflict.detail.Error(), "候选配置标识未生效") {
				t.Fatalf("检查详情应保留实际监听地址和检查结果：%v", err)
			}
			data, _ := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
			if string(data) != string(old) {
				t.Fatal("旧入口配置被覆盖")
			}
			if a.Config != previous {
				t.Fatal("配置HTTPS状态被错误提交")
			}
			saved, err := a.binding(t.Context(), b.ID)
			if err != nil {
				t.Fatal(err)
			}
			expected := "failed"
			if enabled {
				expected = "enabled"
			}
			if saved.CertificateStatus != expected || saved.CertificateError != message {
				t.Fatalf("旧证书状态未保留：%+v", saved)
			}
		})
	}
}

func TestLocalNginxProbeRequiresMatchingMarker(t *testing.T) {
	const marker = "0123456789abcdef0123456789abcdef"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "panel.example.com" || r.URL.Path != "/.lpanel/config" {
			t.Error("探针主机或路径错误")
		}
		if r.TLS == nil || r.TLS.ServerName != "panel.example.com" {
			t.Error("探针未使用候选域名作为 TLS SNI")
		}
		_, _ = io.WriteString(w, marker)
	}))
	defer server.Close()
	if err := probeNginx(t.Context(), server.URL+"/.lpanel/config", "panel.example.com", marker); err != nil {
		t.Fatalf("本机测试证书应可确认标识：%v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	err := probeNginx(ctx, server.URL+"/.lpanel/config", "panel.example.com", "abcdef0123456789abcdef0123456789")
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "超时") || strings.Contains(err.Error(), "context deadline exceeded") ||
		!strings.Contains(err.Error(), "01234567") || !strings.Contains(err.Error(), "abcdef01") || !strings.Contains(err.Error(), "HTTP 200") {
		t.Fatalf("应区分本次标识和实际返回的标识：%v", err)
	}
}

func TestLocalNginxProbeReportsUnexpectedResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{"页面不存在", 404, "HTTP 404"},
		{"重定向", 301, "重定向"},
		{"返回网页", 200, "text/html"},
		{"响应中断", 200, "unexpected EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				if tc.status == 301 {
					w.Header().Set("Location", "/private-login")
				}
				if tc.name == "响应中断" {
					w.Header().Set("Content-Length", "120")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, "<html>private-page</html>")
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
			defer cancel()
			address := server.URL + "/.lpanel/config"
			err := probeNginx(ctx, address, "panel.example.com", "本次配置标识")
			if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), tc.want) ||
				!strings.Contains(err.Error(), address) || !strings.Contains(err.Error(), "panel.example.com") || strings.Contains(err.Error(), "private-") {
				t.Fatalf("应说明检查入口和响应异常，不输出网页正文或登录路径：%v", err)
			}
		})
	}
}

func TestNginxCommitUsesCandidateMarker(t *testing.T) {
	a := domainApp(t)
	previousMarker := ""
	a.NginxProbe = func(_ context.Context, address, host, marker string) error {
		if address != "http://127.0.0.1:8443/.lpanel/config" || host != "panel.example.com" {
			t.Error("探针未使用候选入口")
		}
		if marker == "" || marker == previousMarker {
			t.Error("候选配置缺少独立标识")
		}
		data, err := os.ReadFile(filepath.Join(a.Config.NginxConfigDir, "lpanel.conf"))
		if err != nil {
			return err
		}
		if !strings.Contains(string(data), fmt.Sprintf("location = /.lpanel/config { default_type text/plain; return 200 %q; }", marker)) {
			t.Error("确认标识未写入面板配置")
		}
		if previousMarker == "" && a.Config.PanelDomain != "" {
			t.Error("确认前提交了配置")
		}
		previousMarker = marker
		return nil
	}
	b, err := a.SaveBinding(context.Background(), Binding{Kind: "panel", Domain: "panel.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Config.PanelDomain != b.Domain {
		t.Fatal("确认成功后未提交配置")
	}
	if _, err = a.SaveBinding(context.Background(), b); err != nil {
		t.Fatal(err)
	}
}
