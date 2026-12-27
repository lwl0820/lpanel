package panel

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/mail"
	"slices"
	"strings"
)

const dnsPreference = "dns_account"

// 列表和保存响应只使用账户信息，凭据仅用于调用服务商接口。
type dnsAccountInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Email    string `json:"email,omitempty"`
	Disabled bool   `json:"disabled"`
}

type dnsAccount struct {
	dnsAccountInfo
	KeyID  string `json:"key_id"`
	Secret string `json:"secret"`
}

func (a *App) registerDNSAccounts() {
	for route, handler := range map[string]http.HandlerFunc{
		"GET /api/v1/dns/accounts":              a.listDNSAccounts,
		"POST /api/v1/dns/accounts":             a.saveDNSAccount,
		"PUT /api/v1/dns/accounts/{id}":         a.saveDNSAccount,
		"DELETE /api/v1/dns/accounts/{id}":      a.deletePreference(dnsPreference),
		"GET /api/v1/dns/accounts/{id}/domains": a.listDNSDomains,
		"POST /api/v1/bindings/{id}/dns":        a.handleBindingDNS,
	} {
		a.Mux.Handle(route, a.RequireAuth(handler))
	}
}

func (a *App) listDNSAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := preferences[dnsAccountInfo](a, r.Context(), dnsPreference)
	if err != nil {
		WriteError(w, 500, "dns_error", "读取 DNS 账户失败")
		return
	}
	WriteJSON(w, 200, map[string]any{"accounts": accounts, "public_ip": a.currentConfig().PublicIP})
}

func (a *App) saveDNSAccount(w http.ResponseWriter, r *http.Request) {
	var account dnsAccount
	if !ReadJSON(w, r, &account) {
		return
	}
	ctx := r.Context()
	account.Name = strings.TrimSpace(account.Name)
	account.KeyID = strings.TrimSpace(account.KeyID)
	account.Secret = strings.TrimSpace(account.Secret)
	account.Email = strings.TrimSpace(account.Email)
	account.ID = r.PathValue("id")
	if account.ID == "" {
		account.ID = rand.Text()
	} else {
		var previous dnsAccount
		if err := a.preference(ctx, dnsPreference, account.ID, &previous); err != nil {
			WriteError(w, 404, "not_found", "DNS 账户不存在")
			return
		}
		if account.Provider != previous.Provider {
			WriteError(w, 400, "invalid_provider", "更换 DNS 服务商请添加新账户")
			return
		}
		if account.KeyID == "" && account.Secret == "" {
			account.KeyID, account.Secret = previous.KeyID, previous.Secret
		}
	}
	if !slices.Contains([]string{"aliyun", "tencent", "dnspod", "cloudflare"}, account.Provider) {
		WriteError(w, 400, "invalid_provider", "请选择 DNS 服务商")
		return
	}
	if account.Name == "" || account.Secret == "" || account.Provider != "cloudflare" && account.KeyID == "" {
		WriteError(w, 400, "invalid_account", "请填写账户名称和完整的 API 凭据")
		return
	}
	if account.Provider == "dnspod" {
		email, err := mail.ParseAddress(account.Email)
		if err != nil || email.Address != account.Email {
			WriteError(w, 400, "invalid_email", "请填写 DNSPod 要求的联系邮箱")
			return
		}
	} else {
		account.Email = ""
	}
	// 凭据失效时仍可停用账户。
	if !account.Disabled {
		if _, err := a.dnsZones(ctx, account); err != nil {
			WriteError(w, 502, "dns_error", "无法读取托管域名："+err.Error())
			return
		}
	}
	if err := a.savePreference(ctx, dnsPreference, account.ID, account); err != nil {
		WriteError(w, 500, "dns_error", "保存 DNS 账户失败")
		return
	}
	WriteJSON(w, 200, account.dnsAccountInfo)
}

func (a *App) listDNSDomains(w http.ResponseWriter, r *http.Request) {
	var account dnsAccount
	if err := a.preference(r.Context(), dnsPreference, r.PathValue("id"), &account); err != nil {
		WriteError(w, 404, "not_found", "DNS 账户不存在")
		return
	}
	zones, err := a.dnsZones(r.Context(), account)
	if err != nil {
		WriteError(w, 502, "dns_error", "无法读取托管域名："+err.Error())
		return
	}
	names := make([]string, 0, len(zones))
	for _, zone := range zones {
		names = append(names, zone.name)
	}
	slices.Sort(names)
	WriteJSON(w, 200, names)
}

func (a *App) enabledDNSAccounts(ctx context.Context) ([]dnsAccount, error) {
	accounts, err := preferences[dnsAccount](a, ctx, dnsPreference)
	return slices.DeleteFunc(accounts, func(account dnsAccount) bool { return account.Disabled }), err
}
