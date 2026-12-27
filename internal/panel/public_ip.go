package panel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// 网卡可能使用共享地址、虚拟网卡的基准测试地址或文档示例地址。
var nonPublicNetworks = []netip.Prefix{
	sharedIPv4Space, netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("2001:2::/48"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("3fff::/20"),
}

func isPublicIP(ip netip.Addr) bool {
	return ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.IsPrivate() &&
		!slices.ContainsFunc(nonPublicNetworks, func(prefix netip.Prefix) bool { return prefix.Contains(ip) })
}

func detectPublicIP(ctx context.Context, ips []netip.Addr, client *http.Client) (netip.Addr, error) {
	var ipv6 netip.Addr
	for _, ip := range ips {
		ip = ip.Unmap()
		if !isPublicIP(ip) {
			continue
		}
		if ip.Is4() {
			return ip, nil
		}
		if !ipv6.IsValid() {
			ipv6 = ip
		}
	}
	if ipv6.IsValid() {
		return ipv6, nil
	}

	// 仅有内网地址的云主机需要从服务器端查询出口 IP。
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api64.ipify.org", nil)
	if err != nil {
		return netip.Addr{}, err
	}
	resp, err := client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
			ip, parseErr := netip.ParseAddr(strings.TrimSpace(string(body)))
			if err == nil && parseErr == nil && isPublicIP(ip.Unmap()) {
				return ip.Unmap(), nil
			}
		}
	}
	return netip.Addr{}, errors.New("无法自动获取公网 IP，请在面板设置中手动指定")
}

func (a *App) serverPublicIP(ctx context.Context) (netip.Addr, error) {
	address := a.currentConfig().PublicIP
	if address == "" {
		return a.detectPublicIP(ctx)
	}
	ip, err := netip.ParseAddr(address)
	if err != nil || !isPublicIP(ip.Unmap()) {
		return netip.Addr{}, errors.New("请在面板设置中填写有效的公网 IP")
	}
	return ip.Unmap(), nil
}

func (a *App) handleDetectPublicIP(w http.ResponseWriter, r *http.Request) {
	ip, err := a.detectPublicIP(r.Context())
	if err != nil {
		WriteError(w, 502, "public_ip_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]string{"public_ip": ip.String()})
}

func (a *App) savePublicIP(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PublicIP *string `json:"public_ip"`
	}
	if !ReadJSON(w, r, &input) {
		return
	}
	if input.PublicIP == nil {
		WriteError(w, 400, "invalid_public_ip", "请指定公网 IP，自动获取时留空")
		return
	}
	address := strings.TrimSpace(*input.PublicIP)
	if address != "" {
		ip, err := netip.ParseAddr(address)
		if err != nil || !isPublicIP(ip.Unmap()) {
			WriteError(w, 400, "invalid_public_ip", "请填写有效的公网 IPv4 或 IPv6 地址")
			return
		}
		address = ip.Unmap().String()
	}
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	config := a.currentConfig()
	config.PublicIP = address
	if err := SaveConfig(a.Root, config); err != nil {
		WriteError(w, 500, "config_error", "保存公网 IP 失败")
		return
	}
	a.setConfig(config)
	WriteJSON(w, 200, config)
}
