package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

type bindingDNS struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Address string `json:"address,omitempty"`
}

// 子域可能单独托管。只按完整标签匹配，优先选择层级最深的域名。
func matchDNSZone(domain string, zones []dnsZone) (dnsZone, error) {
	var best dnsZone
	var duplicate bool
	for _, zone := range zones {
		if domain != zone.name && !strings.HasSuffix(domain, "."+zone.name) {
			continue
		}
		if len(zone.name) > len(best.name) {
			best, duplicate = zone, false
		} else if zone.name == best.name {
			duplicate = true
		}
	}
	if duplicate {
		return dnsZone{}, fmt.Errorf("多个 DNS 账户托管 %s，请只启用一个后重试", best.name)
	}
	return best, nil
}

func (a *App) ensureDNSRecord(ctx context.Context, b Binding, zone dnsZone, address netip.Addr) (bindingDNS, error) {
	kind := "A"
	if address.Is6() {
		kind = "AAAA"
	}
	records, err := a.dnsRecords(ctx, zone, b.Domain)
	if err != nil {
		return bindingDNS{}, fmt.Errorf("查询解析失败：%w", err)
	}
	exists := false
	var conflict error
	for _, record := range records {
		switch record.kind {
		case kind:
			ip, _ := netip.ParseAddr(record.value)
			if ip == address && !record.disabled {
				exists = true
			} else if ip == address {
				conflict = fmt.Errorf("已有停用的 %s 记录，请到服务商启用", kind)
			} else {
				conflict = fmt.Errorf("已有指向其他地址的 %s 记录，已保留原解析", kind)
			}
		case "CNAME":
			conflict = errors.New("已有 CNAME 记录，已保留原解析")
		}
	}
	if !exists && conflict != nil {
		return bindingDNS{}, conflict
	}
	if address.Is6() && !b.ListenIPv6 {
		if err := a.enableBindingIPv6(ctx, b); err != nil {
			return bindingDNS{}, fmt.Errorf("启用 IPv6 访问失败：%w", err)
		}
	}
	result := bindingDNS{Status: "existing", Address: address.String()}
	if !exists {
		if err := a.addDNSRecord(ctx, zone, b.Domain, kind, result.Address); err != nil {
			return bindingDNS{}, fmt.Errorf("添加解析失败：%w", err)
		}
		result.Status = "created"
	}
	action := "已添加"
	if exists {
		action = "已有"
	}
	result.Message = fmt.Sprintf("%s %s 记录 → %s", action, kind, address)
	return result, nil
}

// 仅为需要 AAAA 记录的域名增加 IPv6 监听，先让 Nginx 生效再写入解析。
func (a *App) enableBindingIPv6(ctx context.Context, b Binding) error {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	current, err := a.binding(ctx, b.ID)
	if err != nil || current.Domain != b.Domain {
		return errors.New("域名绑定已变化")
	}
	previous := current
	current.ListenIPv6 = true
	if err := a.storeBinding(ctx, current); err != nil {
		return err
	}
	if err := a.applyNginx(ctx); err != nil {
		return errors.Join(err, a.storeBinding(context.WithoutCancel(ctx), previous))
	}
	return nil
}

func (a *App) resolveBinding(ctx context.Context, b Binding, zones []dnsZone, lookupErr error, publicIP func() (netip.Addr, error)) bindingDNS {
	zone, err := matchDNSZone(b.Domain, zones)
	result := bindingDNS{Status: "unmatched", Message: "未匹配到 DNS 账户，请自行确认解析"}
	if zone.account != nil {
		var address netip.Addr
		address, err = publicIP()
		if err == nil {
			result, err = a.ensureDNSRecord(ctx, b, zone, address)
		}
	} else if err == nil {
		err = lookupErr
	}
	if err != nil {
		result = bindingDNS{Status: "failed", Message: err.Error()}
	}
	if zone.account != nil {
		result.Message = zone.account.Name + " · " + result.Message
	}

	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	current, err := a.binding(ctx, b.ID)
	if err != nil || current.Domain != b.Domain {
		return bindingDNS{Status: "failed", Message: "域名绑定已变化，请刷新后核对解析"}
	}
	current.DNS = &result
	if err := a.storeBinding(ctx, current); err != nil {
		return bindingDNS{Status: "failed", Message: result.Message + "，保存解析结果失败"}
	}
	return result
}

// 服务商接受新记录后，等本机可以查到目标地址，再发起 HTTP-01 验证。
func (a *App) waitBindingDNS(ctx context.Context, domain, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	target := netip.MustParseAddr(address)
	for {
		addresses, _ := a.dnsLookup(ctx, "ip", domain)
		if slices.ContainsFunc(addresses, func(ip netip.Addr) bool { return ip.Unmap() == target }) {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("解析已添加，暂未查到目标 IP。请在解析生效后重新申请证书")
		case <-time.After(5 * time.Second):
		}
	}
}

func (a *App) startBindingOperation(ctx context.Context, bindings []Binding, accountID string, autoDNS bool) (*Operation, error) {
	var accounts []dnsAccount
	if autoDNS {
		var err error
		accounts, err = a.enabledDNSAccounts(ctx)
		if err != nil {
			return nil, err
		}
	}
	requestsCertificate := func(b Binding) bool { return b.AutoCertificate && b.CertificateStatus != "enabled" }
	cert := slices.ContainsFunc(bindings, requestsCertificate)
	kind := "certificate"
	if len(accounts) > 0 {
		kind = "dns"
		if cert {
			kind = "dns_certificate"
		}
	} else if !cert {
		return nil, nil
	}
	op, err := a.StartOperation(kind, func(ctx context.Context) (string, error) {
		var logs []string
		var failures []error
		var zones []dnsZone
		var lookupErrors []error
		for _, account := range accounts {
			list, err := a.dnsZones(ctx, account)
			if err != nil {
				lookupErrors = append(lookupErrors, fmt.Errorf("%s 读取托管域名失败：%w", account.Name, err))
				continue
			}
			zones = append(zones, list...)
		}
		// 同一批网站只查一次账户列表，先添加所有解析，再逐个申请证书。
		results := make([]bindingDNS, len(bindings))
		if len(accounts) > 0 {
			lookupErr := errors.Join(lookupErrors...)
			// 匹配到首个托管域名时才读取公网 IP，同一批域名共享结果。
			publicIP := sync.OnceValues(func() (netip.Addr, error) { return a.serverPublicIP(ctx) })
			for i, b := range bindings {
				result := a.resolveBinding(ctx, b, zones, lookupErr, publicIP)
				results[i] = result
				logs = append(logs, b.Domain+"："+result.Message)
				if result.Status == "failed" {
					failures = append(failures, fmt.Errorf("%s：%s", b.Domain, result.Message))
				}
			}
		}
		for i, b := range bindings {
			if !requestsCertificate(b) || results[i].Status == "failed" {
				continue
			}
			if results[i].Status == "created" {
				if err := a.waitBindingDNS(ctx, b.Domain, results[i].Address); err != nil {
					failures = append(failures, fmt.Errorf("%s：%w", b.Domain, err))
					continue
				}
			}
			if err := a.RequestCertificateWithAccount(ctx, b.ID, accountID); err != nil {
				failures = append(failures, fmt.Errorf("%s：%w", b.Domain, err))
			} else {
				logs = append(logs, b.Domain+"：已启用 HTTPS")
			}
		}
		return strings.Join(logs, "\n"), errors.Join(failures...)
	})
	if err != nil {
		return nil, err
	}
	return &op, nil
}

func isIPBinding(b Binding) bool {
	_, err := netip.ParseAddr(b.Domain)
	return err == nil
}

func (a *App) handleBindingDNS(w http.ResponseWriter, r *http.Request) {
	b, err := a.binding(r.Context(), r.PathValue("id"))
	if err != nil {
		WriteError(w, 404, "not_found", "域名绑定不存在")
		return
	}
	if isIPBinding(b) {
		WriteError(w, 400, "invalid_domain", "IP 地址无需添加解析")
		return
	}
	b.AutoCertificate = false
	op, err := a.startBindingOperation(r.Context(), []Binding{b}, "", true)
	if err != nil {
		WriteError(w, 500, "operation_error", "启动 DNS 解析失败")
		return
	}
	if op == nil {
		WriteError(w, 400, "dns_disabled", "请先添加并启用 DNS 账户")
		return
	}
	WriteJSON(w, 202, op)
}
