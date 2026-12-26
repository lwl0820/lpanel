package panel

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/http"
	"net/netip"

	"github.com/dchest/captcha"
)

// 旧版代理不会覆写登录请求的客户端地址头。
const loginProxyVersion = "3"

const (
	loginCaptchaRequiredSQL = "SELECT EXISTS(SELECT 1 FROM login_captcha_required WHERE ip=?)"
	recordLoginFailureSQL   = "INSERT OR IGNORE INTO login_captcha_required(ip) VALUES(?)"
)

func loginClientIP(r *http.Request) netip.Addr {
	remote, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip := remote.Addr().WithZone("").Unmap()
	proxy := r.Header.Get("X-LPanel-Proxy")
	if ip.IsLoopback() && (proxy == loginProxyVersion || r.URL.Path == firewallAPI+"/enable" && proxy == "2" || r.URL.Path == mcpPath && proxy == "1") {
		if forwarded, err := netip.ParseAddr(r.Header.Get("X-LPanel-Client-IP")); err == nil {
			return forwarded.WithZone("").Unmap()
		}
	}
	return ip
}

func (a *App) loginCaptcha(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var response struct {
		Required bool   `json:"required"`
		Image    string `json:"image,omitempty"`
	}
	ip := loginClientIP(r)
	refresh := r.URL.Query().Get("refresh") == "1"
	err := a.DB.QueryRowContext(r.Context(), loginCaptchaRequiredSQL, ip.String()).Scan(&response.Required)
	if err != nil {
		WriteError(w, 500, "database_error", "读取验证码状态失败")
		return
	}
	if response.Required {
		image, err := a.loginCaptchaImage(ip, refresh)
		if err != nil {
			WriteError(w, 500, "captcha_error", "生成验证码失败")
			return
		}
		response.Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	}
	WriteJSON(w, 200, response)
}

func (a *App) loginCaptchaImage(ip netip.Addr, refresh bool) ([]byte, error) {
	a.loginCaptchaMu.Lock()
	defer a.loginCaptchaMu.Unlock()

	id := a.loginChallenges[ip]
	var image bytes.Buffer
	err := captcha.ErrNotFound
	if id != "" && !refresh {
		err = captcha.WriteImage(&image, id, captcha.StdWidth, captcha.StdHeight)
	}
	if errors.Is(err, captcha.ErrNotFound) {
		id = captcha.New()
		a.loginChallenges[ip] = id
		err = captcha.WriteImage(&image, id, captcha.StdWidth, captcha.StdHeight)
	}
	return image.Bytes(), err
}
