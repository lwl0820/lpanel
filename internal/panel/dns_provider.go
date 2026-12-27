package panel

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 服务商可能在错误正文中回显请求参数，只返回状态码和业务错误码。
func (a *App) doDNSRequest(req *http.Request, out any) error {
	resp, err := a.dnsClient.Do(req)
	if err != nil {
		return errors.New("无法连接 DNS 服务商，请检查网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errors.New("DNS 服务商拒绝访问，请检查 API 凭据和权限")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("DNS 服务商返回 HTTP %d，请检查账户权限和解析参数", resp.StatusCode)
	}
	if err := json.UnmarshalRead(resp.Body, out); err != nil {
		return errors.New("无法读取 DNS 服务商的返回结果")
	}
	return nil
}

func dnsHMAC(key []byte, text string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(text))
	return mac.Sum(nil)
}

type aliyunDNSResponse struct {
	Code       string
	TotalCount int
	Domains    struct {
		Domain []struct{ DomainName, PunyCode string }
	}
	DomainRecords struct {
		Record []struct{ RR, Type, Value, Status string }
	}
	RecordId string
}

func (a *App) aliyunDNS(ctx context.Context, account dnsAccount, action string, params url.Values) (aliyunDNSResponse, error) {
	var result aliyunDNSResponse
	// 阿里云 RPC 使用 ACS3，参数按名称排序并按 RFC 3986 编码。
	query := strings.ReplaceAll(params.Encode(), "+", "%20")
	req, err := http.NewRequestWithContext(ctx, "POST", "https://alidns.aliyuncs.com/?"+query, nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Acs-Action", action)
	req.Header.Set("X-Acs-Version", "2015-01-09")
	req.Header.Set("X-Acs-Date", time.Now().UTC().Format(time.RFC3339))
	req.Header.Set("X-Acs-Signature-Nonce", rand.Text())
	hash := fmt.Sprintf("%x", sha256.Sum256(nil))
	req.Header.Set("X-Acs-Content-Sha256", hash)
	const signed = "host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version"
	headers := "host:" + req.Host + "\n"
	for name := range strings.SplitSeq(strings.TrimPrefix(signed, "host;"), ";") {
		headers += name + ":" + req.Header.Get(name) + "\n"
	}
	canonical := "POST\n/\n" + query + "\n" + headers + "\n" + signed + "\n" + hash
	toSign := fmt.Sprintf("ACS3-HMAC-SHA256\n%x", sha256.Sum256([]byte(canonical)))
	req.Header.Set("Authorization", fmt.Sprintf("ACS3-HMAC-SHA256 Credential=%s,SignedHeaders=%s,Signature=%x",
		account.KeyID, signed, dnsHMAC([]byte(account.Secret), toSign)))
	if err := a.doDNSRequest(req, &result); err != nil {
		return result, err
	}
	if result.Code != "" {
		return result, fmt.Errorf("阿里云请求失败（%s），请检查凭据和解析权限", result.Code)
	}
	return result, nil
}

type tencentDNSResponse struct {
	Error           struct{ Code string }
	DomainCountInfo struct{ DomainTotal int }
	DomainList      []struct{ Name, Punycode string }
	RecordCountInfo struct{ TotalCount int }
	RecordList      []struct{ Name, Type, Value, Status string }
	RecordId        uint64
}

func (a *App) tencentDNS(ctx context.Context, account dnsAccount, action string, params map[string]any) (tencentDNSResponse, error) {
	var out struct{ Response tencentDNSResponse }
	body, err := json.Marshal(params)
	if err != nil {
		return out.Response, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://dnspod.tencentcloudapi.com/", bytes.NewReader(body))
	if err != nil {
		return out.Response, err
	}
	now := time.Now().UTC()
	date := now.Format(time.DateOnly)
	timestamp := fmt.Sprint(now.Unix())
	const contentType = "application/json; charset=utf-8"
	const signed = "content-type;host;x-tc-action"
	headers := "content-type:" + contentType + "\nhost:" + req.Host + "\nx-tc-action:" + strings.ToLower(action) + "\n"
	canonical := fmt.Sprintf("POST\n/\n\n%s\n%s\n%x", headers, signed, sha256.Sum256(body))
	scope := date + "/dnspod/tc3_request"
	toSign := fmt.Sprintf("TC3-HMAC-SHA256\n%s\n%s\n%x", timestamp, scope, sha256.Sum256([]byte(canonical)))
	dateKey := dnsHMAC([]byte("TC3"+account.Secret), date)
	signingKey := dnsHMAC(dnsHMAC(dateKey, "dnspod"), "tc3_request")
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", "2021-03-23")
	req.Header.Set("X-TC-Timestamp", timestamp)
	req.Header.Set("Authorization", fmt.Sprintf("TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%x",
		account.KeyID, scope, signed, dnsHMAC(signingKey, toSign)))
	if err := a.doDNSRequest(req, &out); err != nil {
		return out.Response, err
	}
	if code := out.Response.Error.Code; code != "" {
		return out.Response, fmt.Errorf("腾讯云请求失败（%s），请检查凭据和解析权限", code)
	}
	return out.Response, nil
}

type dnsPodResponse struct {
	Status struct {
		Code string `json:"code"`
	} `json:"status"`
	Info struct {
		DomainTotal int `json:"domain_total"`
		RecordTotal int `json:"record_total,string"`
	} `json:"info"`
	Domains []struct {
		Name     string `json:"name"`
		Punycode string `json:"punycode"`
	} `json:"domains"`
	Records []struct {
		Name    string `json:"name"`
		Type    string `json:"type"`
		Value   string `json:"value"`
		Enabled string `json:"enabled"`
	} `json:"records"`
	Record struct {
		ID string `json:"id"`
	} `json:"record"`
}

func (a *App) dnsPod(ctx context.Context, account dnsAccount, action string, params url.Values) (dnsPodResponse, error) {
	var result dnsPodResponse
	params.Set("login_token", account.KeyID+","+account.Secret)
	params.Set("format", "json")
	req, err := http.NewRequestWithContext(ctx, "POST", "https://dnsapi.cn/"+action, strings.NewReader(params.Encode()))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", fmt.Sprintf("LPanel/%s (%s)", a.Version, account.Email))
	if err := a.doDNSRequest(req, &result); err != nil {
		return result, err
	}
	code := result.Status.Code
	if action == "Domain.List" && code == "9" || action == "Record.List" && code == "10" {
		return result, nil
	}
	if code != "1" {
		return result, fmt.Errorf("DNSPod 请求失败（%s），请检查令牌和解析权限", code)
	}
	return result, nil
}

type cloudflareItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
}

func (a *App) cloudflare[T any](ctx context.Context, account dnsAccount, path string, payload []byte) (T, int, error) {
	var out struct {
		Success bool `json:"success"`
		Result  T    `json:"result"`
		Info    struct {
			Pages int `json:"total_pages"`
		} `json:"result_info"`
		Errors []struct {
			Code int `json:"code"`
		} `json:"errors"`
	}
	method := "GET"
	if payload != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.cloudflare.com/client/v4/zones"+path, bytes.NewReader(payload))
	if err != nil {
		return out.Result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+account.Secret)
	req.Header.Set("Content-Type", "application/json")
	if err := a.doDNSRequest(req, &out); err != nil {
		return out.Result, 0, err
	}
	if !out.Success {
		if len(out.Errors) != 0 {
			return out.Result, 0, fmt.Errorf("Cloudflare 请求失败（%d），请检查令牌和解析权限", out.Errors[0].Code)
		}
		return out.Result, 0, errors.New("Cloudflare 未确认请求成功")
	}
	return out.Result, out.Info.Pages, nil
}
