package panel

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const http01Directory = ".well-known/acme-challenge"

func (a *App) panelHTTP01UsesWebroot(ctx context.Context, host, loopback string) (bool, error) {
	marker := rand.Text()
	dir := filepath.Join(a.Root, "acme-webroot", http01Directory)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	path := filepath.Join(dir, marker)
	if err := os.WriteFile(path, []byte(marker), 0644); err != nil {
		return false, err
	}
	defer os.Remove(path)

	// 只在 80 端口已经能提供本面板的验证文件时，复用该入口。
	probeCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	address := "http://" + net.JoinHostPort(loopback, "80") + "/" + http01Directory + "/" + marker
	return a.NginxProbe(probeCtx, address, host, marker) == nil, ctx.Err()
}

func (a *App) panelCertbotHTTP01Args(ctx context.Context, host string) ([]string, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, time.Second)
	addresses, _ := net.DefaultResolver.LookupNetIP(lookupCtx, "ip", host)
	cancel()
	return a.panelCertbotHTTP01ArgsForAddresses(ctx, host, addresses)
}

func (a *App) panelCertbotHTTP01ArgsForAddresses(ctx context.Context, host string, addresses []netip.Addr) ([]string, error) {
	ipv4 := len(addresses) == 0
	ipv6 := false
	for _, address := range addresses {
		ipv4 = ipv4 || address.Unmap().Is4()
		ipv6 = ipv6 || address.Unmap().Is6()
	}
	var loopbacks []string
	if ipv6 {
		loopbacks = append(loopbacks, "::1")
	}
	if ipv4 {
		loopbacks = append(loopbacks, "127.0.0.1")
	}
	for _, loopback := range loopbacks {
		reuse, err := a.panelHTTP01UsesWebroot(ctx, host, loopback)
		if err != nil {
			return nil, err
		}
		if reuse {
			return []string{"--webroot", "-w", filepath.Join(a.Root, "acme-webroot")}, nil
		}
	}
	// Certbot 仅在实际签发或续期时开启 standalone 监听，并在操作结束时关闭。
	listen := ""
	if len(addresses) > 0 && ipv4 && !ipv6 {
		listen = "0.0.0.0"
	}
	if ipv6 && !ipv4 {
		// 绑定本机 AAAA 地址，以便继续使用其他服务占用的 IPv4 端口。
		listen = "::"
		for _, local := range serverIPs() {
			if local.Is6() && slices.Contains(addresses, local) {
				listen = local.String()
				break
			}
		}
	}
	return []string{"--standalone", "--http-01-address", listen}, nil
}

func (a *App) runDomainCertbot(ctx context.Context, args []string) error {
	output, err := a.Command(ctx, "certbot", args...)
	if err == nil {
		return nil
	}
	err = fmt.Errorf("%s：%w", strings.TrimSpace(string(output)), err)
	if slices.Contains(args, "--standalone") {
		return fmt.Errorf("HTTP-01 验证需要可从公网访问的 80 端口，请检查端口是否被其他服务占用：%w", err)
	}
	return err
}

func (a *App) servePanelIPHTTP01(ctx context.Context, ip netip.Addr, challengePath, response string, validate func() error) error {
	webroot, err := a.panelHTTP01UsesWebroot(ctx, ip.String(), panelLoopback(ip.String()))
	if err != nil {
		return err
	}
	if webroot {
		return validate()
	}

	network := "tcp4"
	if ip.Is6() {
		network = "tcp6"
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, network, ":80")
	if err != nil {
		return fmt.Errorf("开启 80 端口用于证书验证失败，请检查是否被其他服务占用：%w", err)
	}
	return servePanelIPHTTP01Challenge(listener, challengePath, response, validate)
}

func servePanelIPHTTP01Challenge(listener net.Listener, challengePath, response string, validate func() error) error {
	defer listener.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+challengePath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = fmt.Fprint(w, response)
	})
	server := &http.Server{Handler: mux}
	defer server.Close()
	go server.Serve(listener)
	return validate()
}
