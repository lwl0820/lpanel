package panel

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPanelDomainCertificateSelectsHTTP01Authenticator(t *testing.T) {
	a := domainApp(t)
	ctx := t.Context()
	panel, err := a.SaveBinding(ctx, Binding{Kind: "panel", Domain: "panel.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	certificate := acmeTestCertificate(t, panel.Domain)
	existingHTTP := true
	a.NginxProbe = func(_ context.Context, address, host, marker string) error {
		if !strings.Contains(address, "/"+http01Directory+"/") {
			return nil
		}
		if host != panel.Domain || !strings.HasSuffix(address, ":80/"+http01Directory+"/"+marker) {
			t.Fatalf("验证入口使用了错误的地址：%s %s", address, host)
		}
		data, err := os.ReadFile(filepath.Join(a.Root, "acme-webroot", http01Directory, marker))
		if err != nil || string(data) != marker {
			t.Fatalf("读取 HTTP-01 探测文件失败：%v", err)
		}
		if !existingHTTP {
			return errors.New("其他服务占用 80 端口")
		}
		return nil
	}
	var methods []string
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "certbot" {
			return nil, nil
		}
		want := "--standalone"
		if existingHTTP {
			want = "--webroot"
		}
		if !slices.Contains(args, want) || slices.Contains(args, "--pre-hook") {
			t.Fatalf("Certbot 应带 %s 并自行管理监听：%v", want, args)
		}
		matches, err := filepath.Glob(filepath.Join(a.Root, "acme-webroot", http01Directory, "*"))
		if err != nil || len(matches) != 0 {
			t.Fatalf("HTTP-01 探测文件未清理：%v %v", matches, err)
		}
		methods = append(methods, args[0])
		if args[0] == "renew" {
			return []byte("Could not bind TCP port 80 because it is already in use"), errors.New("续期失败")
		}
		dir := a.certificateDir(legacyACMEID, panel.Domain)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		return nil, os.WriteFile(filepath.Join(dir, "fullchain.pem"), certificate, 0600)
	}
	if err := a.RequestCertificate(ctx, panel.ID); err != nil {
		t.Fatal(err)
	}
	existingHTTP = false
	if err := a.RenewCertificates(ctx); err == nil || !strings.Contains(err.Error(), "TCP port 80") || !strings.Contains(err.Error(), "请检查端口是否被其他服务占用") {
		t.Fatalf("续期未报告端口占用：%v", err)
	}
	stored, err := a.binding(ctx, panel.ID)
	if err != nil || stored.CertificateStatus != "enabled" || !slices.Equal(methods, []string{"certonly", "renew"}) {
		t.Fatalf("续期失败后未保留 HTTPS：%+v %v %v", stored, methods, err)
	}
}

func TestPanelDomainCertificateProbesDNSAddressFamilies(t *testing.T) {
	a := domainApp(t)
	ctx := t.Context()
	ipv4 := netip.MustParseAddr("192.0.2.1")
	ipv6 := netip.MustParseAddr("2001:db8::1")
	var probed []string
	a.NginxProbe = func(_ context.Context, address, _, _ string) error {
		probed = append(probed, strings.SplitN(address, "/"+http01Directory, 2)[0])
		if strings.HasPrefix(address, "http://[::1]:80/") {
			return errors.New("IPv6 没有 HTTP 入口")
		}
		return nil
	}
	args, err := a.panelCertbotHTTP01ArgsForAddresses(ctx, "panel.example.com", []netip.Addr{ipv6})
	if err != nil || !slices.Equal(args, []string{"--standalone", "--http-01-address", "::"}) ||
		!slices.Equal(probed, []string{"http://[::1]:80"}) {
		t.Fatalf("仅 AAAA 的域名应通过 IPv6 验证：%v %v %v", args, probed, err)
	}
	probed = nil
	args, err = a.panelCertbotHTTP01ArgsForAddresses(ctx, "panel.example.com", []netip.Addr{ipv4, ipv6})
	if err != nil || !slices.Contains(args, "--webroot") || !slices.Equal(probed, []string{"http://[::1]:80", "http://127.0.0.1:80"}) {
		t.Fatalf("双栈域名应复用可读的 IPv4 入口：%v %v %v", args, probed, err)
	}
}

func TestRenewBusinessBindingOverridesPanelStandalone(t *testing.T) {
	a := domainApp(t)
	ctx := t.Context()
	binding := Binding{
		ID: "site-binding", Kind: "site", Domain: "former-panel.example.com",
		CertificateStatus: "enabled", CertificateAccountID: legacyACMEID,
	}
	if err := a.storeBinding(ctx, binding); err != nil {
		t.Fatal(err)
	}
	dir := a.certificateDir(legacyACMEID, binding.Domain)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fullchain.pem"), acmeTestCertificate(t, binding.Domain), 0600); err != nil {
		t.Fatal(err)
	}
	a.NginxProbe = func(context.Context, string, string, string) error {
		t.Fatal("网站证书续期应直接使用已有的 HTTP 入口")
		return nil
	}
	called := false
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "certbot" || !slices.Contains(args, "--webroot") || slices.Contains(args, "--standalone") {
			t.Fatalf("原先用于面板的证书现在应使用 webroot 续期：%s %v", name, args)
		}
		called = true
		return nil, nil
	}
	if err := a.RenewCertificates(ctx); err != nil || !called {
		t.Fatalf("网站证书未续期：%v", err)
	}
}

func TestPanelIPHTTP01ChallengeReleasesListener(t *testing.T) {
	const path = "/" + http01Directory + "/token"
	const content = "token.key-authorization"
	validationError := errors.New("验证失败")
	for _, test := range []struct {
		name string
		err  error
	}{
		{"验证成功", nil},
		{"验证失败", validationError},
		{"取消验证", context.Canceled},
	} {
		t.Run(test.name, func(t *testing.T) {
			listener, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			host := listener.Addr().String()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			err = servePanelIPHTTP01Challenge(listener, path, content, func() error {
				request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
				response, err := client.Do(request)
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(response.Body)
				response.Body.Close()
				if err != nil || response.StatusCode != http.StatusOK || string(got) != content {
					t.Fatalf("HTTP-01 返回内容不正确：%d %q %v", response.StatusCode, got, err)
				}
				if test.err == context.Canceled {
					cancel()
					return ctx.Err()
				}
				return test.err
			})
			if !errors.Is(err, test.err) {
				t.Fatalf("验证结果不正确：%v", err)
			}
			rebound, err := net.Listen("tcp4", host)
			if err != nil {
				t.Fatalf("验证结束后无法重新绑定 HTTP-01 端口：%v", err)
			}
			rebound.Close()
		})
	}
}
