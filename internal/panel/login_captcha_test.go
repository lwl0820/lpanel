package panel

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/dchest/captcha"
)

var testCaptchaStore = captcha.NewMemoryStore(captcha.CollectNum, captcha.Expiration)

func captchaAnswerForIP(t *testing.T, a *App, ip netip.Addr) string {
	t.Helper()
	digits := bytes.Clone(testCaptchaStore.Get(a.loginChallenges[ip], false))
	if len(digits) == 0 {
		t.Fatal("没有找到当前 IP 的验证码")
	}
	for i := range digits {
		digits[i] += '0'
	}
	return string(digits)
}

func testLoginCaptchaAnswer(t *testing.T, a *App, path string) string {
	t.Helper()
	if w := call(a, http.MethodGet, path, "", nil); w.Code != 200 {
		t.Fatalf("加载验证码失败：%s", w.Body)
	}
	return captchaAnswerForIP(t, a, netip.MustParseAddr("192.0.2.1"))
}

func TestLoginCaptchaLifecycle(t *testing.T) {
	for _, entry := range []string{"", "/private-login"} {
		t.Run("入口"+entry, func(t *testing.T) {
			a, root := testApp(t)
			loginPath, captchaPath, refreshPath := "/api/v1/auth/login", "/api/v1/auth/captcha", "/api/v1/auth/captcha?refresh=1"
			if entry != "" {
				config := a.currentConfig()
				config.LoginPath = entry
				if err := SaveConfig(root, config); err != nil {
					t.Fatal(err)
				}
				a.setConfig(config)
				loginPath, captchaPath, refreshPath = entry, entry+"?captcha=1", entry+"?captcha=1&refresh=1"
				if w := call(a, "GET", "/api/v1/auth/captcha", "", nil); w.Code != 404 {
					t.Fatalf("自定义入口可从旧接口读取验证码：%d", w.Code)
				}
			}
			ipv4, ipv6 := "198.51.100.1", "2001:db8::1"
			request := func(method, path, ip, body string, status int, code string, cookie *http.Cookie) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, path, strings.NewReader(body))
				r.RemoteAddr = "[::1]:43210"
				r.Header.Set("X-LPanel-Proxy", loginProxyVersion)
				r.Header.Set("X-LPanel-Client-IP", ip)
				if cookie != nil {
					r.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				a.Handler().ServeHTTP(w, r)
				if w.Code != status || code != "" && !strings.Contains(w.Body.String(), `"code":"`+code+`"`) {
					t.Fatalf("%s %s (%s) 返回 %d：%s", method, path, ip, w.Code, w.Body)
				}
				return w
			}
			status := func(path, ip string, required bool) string {
				t.Helper()
				w := request("GET", path, ip, "", 200, "", nil)
				var result struct {
					Required bool
					Image    string
				}
				if err := json.NewDecoder(w.Body).Decode(&result); err != nil || result.Required != required || w.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("验证码状态不符合预期：%+v，%v", result, err)
				}
				if !required {
					if result.Image != "" {
						t.Fatal("免验证码时仍有图片")
					}
					return ""
				}
				encoded, found := strings.CutPrefix(result.Image, "data:image/png;base64,")
				if !found {
					t.Fatal("未返回 PNG 图片")
				}
				if _, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded))); err != nil {
					t.Fatalf("验证码图片无效：%v", err)
				}
				return result.Image
			}
			creds := func(username, password, captcha string) string {
				body, _ := json.Marshal(map[string]string{"username": username, "password": password, "captcha": captcha})
				return string(body)
			}
			valid := creds("管理员", "test-password", "")
			wrong := creds("管理员", "wrong", "")
			status(captchaPath, ipv4, false)
			request("POST", loginPath, ipv4, wrong, 401, "invalid_credentials", nil)
			status(captchaPath, ipv4, true)
			status(captchaPath, ipv6, false)
			request("POST", loginPath, ipv6, valid, 200, "", nil)
			request("POST", loginPath, ipv4, creds("其他账号", "wrong", ""), 401, "captcha_required", nil)
			request("POST", loginPath, ipv4, valid, 401, "captcha_required", nil)
			request("POST", loginPath, ipv4, creds("管理员", "test-password", "错误"), 401, "invalid_captcha", nil)

			first := status(captchaPath, ipv4, true)
			if refreshed := status(refreshPath, ipv4, true); refreshed == first {
				t.Fatal("换图仍返回旧图片")
			}
			v4 := netip.MustParseAddr(ipv4)
			answer := captchaAnswerForIP(t, a, v4)
			request("POST", loginPath, ipv4, creds("管理员", "wrong", answer), 401, "invalid_credentials", nil)
			status(captchaPath, ipv4, true)
			request("POST", loginPath, ipv6, wrong, 401, "invalid_credentials", nil)
			// 另一 IP 尚未领取自己的图片，不能使用第一处的答案。
			request("POST", loginPath, ipv6, creds("管理员", "test-password", captchaAnswerForIP(t, a, v4)), 401, "captcha_required", nil)
			status(captchaPath, ipv6, true)
			v6 := netip.MustParseAddr(ipv6)
			for captchaAnswerForIP(t, a, v6) == captchaAnswerForIP(t, a, v4) {
				status(refreshPath, ipv6, true)
			}
			request("POST", loginPath, ipv6, creds("管理员", "test-password", captchaAnswerForIP(t, a, v4)), 401, "invalid_captcha", nil)
			if _, err := a.DB.Exec(`CREATE TRIGGER fail_login_session BEFORE INSERT ON sessions
				BEGIN SELECT RAISE(ABORT, '会话写入失败'); END`); err != nil {
				t.Fatal(err)
			}
			request("POST", loginPath, ipv4, creds("管理员", "test-password", captchaAnswerForIP(t, a, v4)), 500, "session_error", nil)
			status(captchaPath, ipv4, true)
			if _, err := a.DB.Exec("DROP TRIGGER fail_login_session"); err != nil {
				t.Fatal(err)
			}
			if err := a.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := Open(root, "dev")
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			a = reopened
			status(captchaPath, ipv4, true)
			status(captchaPath, ipv6, true)
			w := request("POST", loginPath, ipv4, creds("管理员", "test-password", captchaAnswerForIP(t, a, v4)), 200, "", nil)
			request("POST", "/api/v1/auth/logout", ipv4, "", 200, "", w.Result().Cookies()[0])
			status(captchaPath, ipv4, false)
			status(captchaPath, ipv6, true)
			request("POST", loginPath, ipv4, valid, 200, "", nil)
		})
	}
}

func TestLoginCaptchaRequiredBeforeSessionCommit(t *testing.T) {
	a, _ := testApp(t)
	ctx := t.Context()
	ip := netip.MustParseAddr("198.51.100.1")
	var hash string
	if err := a.DB.QueryRowContext(ctx, "SELECT password_hash FROM administrators WHERE id=1").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	// 模拟凭据校验期间同一 IP 的另一请求写入失败记录。
	if _, err := a.DB.ExecContext(ctx, recordLoginFailureSQL, ip.String()); err != nil {
		t.Fatal(err)
	}
	status, failure := a.saveLoginSession(ctx, ip, false, "管理员", hash, "测试会话", time.Now().Add(time.Hour), "", "")
	if status != http.StatusUnauthorized || failure.Code != "captcha_required" {
		t.Fatalf("免验证码的请求仍可创建会话：%d %+v", status, failure)
	}
	var sessions, failures int
	if err := a.DB.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM sessions), (SELECT COUNT(*) FROM login_captcha_required)").Scan(&sessions, &failures); err != nil || sessions != 0 || failures != 1 {
		t.Fatalf("会话数 %d，失败标记数 %d，错误 %v", sessions, failures, err)
	}
}

func TestLoginCaptchaIgnoresCredentialReadFailure(t *testing.T) {
	a, _ := testApp(t)
	if _, err := a.DB.Exec("DROP TABLE administrators"); err != nil {
		t.Fatal(err)
	}
	w := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil)
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"code":"database_error"`) {
		t.Fatalf("读取账号失败返回 %d：%s", w.Code, w.Body)
	}
	w = call(a, "GET", "/api/v1/auth/captcha", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"required":false`) {
		t.Fatalf("读取账号失败启用了验证码：%d %s", w.Code, w.Body)
	}
}

func TestLoginClientIP(t *testing.T) {
	for _, test := range []struct{ peer, proxy, claimed, want string }{
		{"[::ffff:198.51.100.1]:443", loginProxyVersion, "203.0.113.1", "198.51.100.1"},
		{"127.0.0.1:443", "1", "203.0.113.1", "127.0.0.1"},
		{"[::1]:443", loginProxyVersion, "2001:0db8:0000::1", "2001:db8::1"},
		{"127.0.0.1:443", loginProxyVersion, "198.51.100.1, 203.0.113.1", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = test.peer
		r.Header.Set("X-LPanel-Proxy", test.proxy)
		r.Header.Set("X-LPanel-Client-IP", test.claimed)
		r.Header.Set("X-Forwarded-For", "203.0.113.2")
		if got := loginClientIP(r).String(); got != test.want {
			t.Errorf("对端 %s 的地址为 %s，期望 %s", test.peer, got, test.want)
		}
	}
}
