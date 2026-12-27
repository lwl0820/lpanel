package panel

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type Binding struct {
	ID                   string      `json:"id"`
	Kind                 string      `json:"kind"`
	ResourceID           string      `json:"resource_id"`
	Domain               string      `json:"domain"`
	Upstream             string      `json:"upstream"`
	Directory            string      `json:"directory"`
	SPA                  bool        `json:"spa"`
	Service              string      `json:"service"`
	ContainerPort        int         `json:"container_port"`
	HostPort             int         `json:"host_port,omitzero"`
	HTTP2                *bool       `json:"http2,omitempty"`
	DNS                  *bindingDNS `json:"dns,omitempty"`
	ListenIPv6           bool        `json:"listen_ipv6,omitzero"`
	AutoCertificate      bool        `json:"auto_certificate"`
	CertificateStatus    string      `json:"certificate_status"`
	CertificateAccountID string      `json:"certificate_account_id,omitempty"`
	CertificateError     string      `json:"certificate_error"`
	ExpiresAt            string      `json:"expires_at"`
}

var (
	ordinaryDomain         = regexp.MustCompile(`^([a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,62}$`)
	errWildcardCertificate = errors.New("通配符域名仅支持 HTTP 访问")
	nginxVersion           = regexp.MustCompile(`^nginx version: nginx/([0-9]+\.[0-9]+\.[0-9]+)(?:\s|$)`)
	nginxConfigMarker      = regexp.MustCompile(`^[0-9a-f]{32}$`)
	nginxReloadError       = regexp.MustCompile(`(?m)^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d \[emerg\] \d+#\d+: (.+)$`)
	nginxBusyPort          = regexp.MustCompile(`bind\(\) to \S+:(\d+) failed \(98: Address already in use\)`)
)

func normalizeBindingDomain(domain, kind string) (string, error) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if kind == "panel" {
		address := domain
		if strings.HasPrefix(address, "[") && strings.HasSuffix(address, "]") {
			address = address[1 : len(address)-1]
		}
		if ip, err := netip.ParseAddr(address); err == nil && ip.Zone() == "" {
			return ip.Unmap().String(), nil
		}
	}
	name := domain
	if kind == "site" {
		name = strings.TrimPrefix(domain, "*.")
	}
	if len(domain) > 253 || !ordinaryDomain.MatchString(name) {
		if kind == "site" {
			return "", errors.New("请输入有效的域名，通配符只能用于开头，例如 *.example.com")
		}
		if kind == "panel" {
			return "", errors.New("请输入有效的域名或 IP 地址")
		}
		return "", errors.New("请输入有效的普通域名")
	}
	return domain, nil
}

func (a *App) registerDomains() error {
	if _, err := a.DB.Exec(`CREATE TABLE IF NOT EXISTS bindings(id TEXT PRIMARY KEY,domain TEXT NOT NULL UNIQUE,payload TEXT NOT NULL)`); err != nil {
		return err
	}
	if err := a.registerACMEAccounts(); err != nil {
		return err
	}
	a.registerDNSAccounts()
	a.Mux.Handle("GET /api/v1/bindings", a.RequireAuth(http.HandlerFunc(a.listBindings)))
	a.Mux.Handle("GET /api/v1/bindings/http2", a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, mode := a.nginxCapabilities(r.Context())
		WriteJSON(w, 200, map[string]nginxHTTP2Mode{"mode": mode})
	})))
	a.Mux.Handle("POST /api/v1/bindings", a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Binding
			ACMEAccountID string `json:"acme_account_id"`
			SkipDNS       bool   `json:"skip_dns"`
		}
		if !ReadJSON(w, r, &input) {
			return
		}
		saved, changed, err := a.saveBinding(r.Context(), input.Binding, input.ACMEAccountID)
		if err != nil {
			WriteError(w, 400, "binding_error", err.Error())
			return
		}
		a.writeSavedBinding(w, r, 200, saved, input.ACMEAccountID, changed && !input.SkipDNS)
	})))
	a.Mux.Handle("DELETE /api/v1/bindings/{id}", a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := a.DeleteBinding(r.Context(), r.PathValue("id")); err != nil {
			WriteError(w, 400, "binding_error", err.Error())
			return
		}
		WriteJSON(w, 200, map[string]bool{"ok": true})
	})))
	a.Mux.Handle("POST /api/v1/bindings/{id}/certificate", a.RequireAuth(http.HandlerFunc(a.handleRequestCertificate)))
	a.Mux.Handle("GET /api/v1/system/access", a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { WriteJSON(w, 200, a.currentConfig()) })))
	a.Mux.Handle("PUT /api/v1/system/access/login-path", a.RequireAuth(http.HandlerFunc(a.saveLoginPath)))
	a.Mux.Handle("GET /api/v1/system/access/public-ip/detect", a.RequireAuth(http.HandlerFunc(a.handleDetectPublicIP)))
	a.Mux.Handle("PUT /api/v1/system/access/public-ip", a.RequireAuth(http.HandlerFunc(a.savePublicIP)))
	a.Mux.Handle("PUT /api/v1/system/access", a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ACMEEmail  string `json:"acme_email"`
			ACMEServer string `json:"acme_server"`
			AgreeTOS   bool   `json:"agree_tos"`
		}
		if !ReadJSON(w, r, &in) {
			return
		}
		config := a.currentConfig()
		config.ACMEEmail = in.ACMEEmail
		config.ACMEServer = in.ACMEServer
		config.AgreeTOS = in.AgreeTOS
		if err := a.saveLegacyAccessConfig(r.Context(), config); err != nil {
			WriteError(w, 400, "config_error", err.Error())
			return
		}
		WriteJSON(w, 200, a.currentConfig())
	})))
	return nil
}
func (a *App) ListBindings(ctx context.Context) ([]Binding, error) {
	rows, err := a.DB.QueryContext(ctx, "SELECT payload FROM bindings ORDER BY domain")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Binding{}
	for rows.Next() {
		var data string
		var b Binding
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(data), &b); err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	return items, rows.Err()
}
func (a *App) binding(ctx context.Context, id string) (Binding, error) {
	var data string
	var b Binding
	err := a.DB.QueryRowContext(ctx, "SELECT payload FROM bindings WHERE id=?", id).Scan(&data)
	if err != nil {
		return b, err
	}
	err = json.Unmarshal([]byte(data), &b)
	return b, err
}
func (a *App) storeBinding(ctx context.Context, b Binding) error {
	return writeBinding(ctx, a.DB, b)
}
func writeBinding(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, b Binding) error {
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO bindings(id,domain,payload) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET domain=excluded.domain,payload=excluded.payload", b.ID, b.Domain, string(data))
	return err
}
func isUniqueConstraint(err error) bool {
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	return ok && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
func newBindingID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
func (a *App) SaveBinding(ctx context.Context, b Binding) (Binding, error) {
	return a.SaveBindingWithAccount(ctx, b, "")
}

func (a *App) SaveBindingWithAccount(ctx context.Context, b Binding, accountID string) (Binding, error) {
	saved, _, err := a.saveBinding(ctx, b, accountID)
	return saved, err
}

func (a *App) saveBinding(ctx context.Context, b Binding, accountID string) (Binding, bool, error) {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	var old Binding
	if b.ID != "" {
		var err error
		old, err = a.binding(ctx, b.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return b, false, err
		}
	}
	saved, err := a.saveBindingLocked(ctx, b, old, accountID)
	return saved, saved.Domain != old.Domain, err
}

func (a *App) saveBindingLocked(ctx context.Context, b, old Binding, accountID string) (Binding, error) {
	domain, err := normalizeBindingDomain(b.Domain, b.Kind)
	if err != nil {
		return b, err
	}
	b.Domain = domain
	if b.AutoCertificate && strings.HasPrefix(b.Domain, "*.") {
		return b, errWildcardCertificate
	}
	if old.ID != "" && (old.Kind == "program" || b.Kind == "program") && (old.Kind != b.Kind || old.ResourceID != b.ResourceID) {
		return b, errors.New("不能修改该绑定指向的程序")
	}
	if old.ID != "" && b.HTTP2 == nil {
		b.HTTP2 = old.HTTP2
	}
	switch b.Kind {
	case "panel":
		b.ResourceID = "panel"
	case "site":
		if err := validateSiteDirectory(b.Directory); err != nil {
			return b, err
		}
	case "project":
		u, err := url.Parse(b.Upstream)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" || u.RawQuery != "" || u.User != nil || strings.ContainsAny(b.Upstream, "\n\r ;{}\"$") {
			return b, fmt.Errorf("应用上游须为有效的 HTTP/HTTPS 地址")
		}
	case "program":
		if err := a.validateProgramBinding(ctx, &b, old); err != nil {
			return b, err
		}
	default:
		return b, fmt.Errorf("网站类型无效")
	}
	if b.ID == "" {
		b.ID, err = newBindingID()
		if err != nil {
			return b, err
		}
	}
	b.CertificateStatus = "disabled"
	b.CertificateAccountID = ""
	b.CertificateError = ""
	b.ExpiresAt = ""
	b.DNS, b.ListenIPv6 = nil, false
	if old.Domain == b.Domain {
		b.DNS, b.ListenIPv6 = old.DNS, old.ListenIPv6
		b.CertificateStatus = old.CertificateStatus
		b.CertificateAccountID = old.CertificateAccountID
		b.ExpiresAt = old.ExpiresAt
	}
	if b.AutoCertificate && b.CertificateStatus != "enabled" {
		if _, err := a.certificateAccount(ctx, accountID, b.CertificateAccountID); err != nil {
			return b, err
		}
	}
	if b.Kind == "panel" {
		items, err := a.ListBindings(ctx)
		if err != nil {
			return b, err
		}
		for _, item := range items {
			if item.Kind == "panel" && item.ID != b.ID {
				return b, fmt.Errorf("面板已有绑定域名，请编辑原绑定")
			}
		}
	}
	if err := a.storeBinding(ctx, b); err != nil {
		if isUniqueConstraint(err) {
			return b, errors.New("该域名已被使用")
		}
		return b, fmt.Errorf("保存域名失败：%w", err)
	}
	if err := a.applyNginx(ctx); err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if old.ID != "" {
			_ = a.storeBinding(rollbackCtx, old)
		} else {
			_, _ = a.DB.ExecContext(rollbackCtx, "DELETE FROM bindings WHERE id=?", b.ID)
		}
		return b, err
	}
	return b, nil
}

func (a *App) validateProgramBinding(ctx context.Context, b *Binding, old Binding) error {
	u, err := url.Parse(b.Upstream)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return errors.New("程序上游须为有效的 HTTP/HTTPS 地址")
	}
	address, err := netip.ParseAddr(u.Hostname())
	port, portErr := strconv.Atoi(u.Port())
	if err != nil || address.Zone() != "" || portErr != nil || port < 1 || port > 65535 ||
		b.Upstream != u.Scheme+"://"+u.Host {
		return errors.New("程序上游须包含监听地址和端口")
	}
	address = address.Unmap()
	endpoint := net.JoinHostPort(address.String(), strconv.Itoa(port))
	b.Upstream = u.Scheme + "://" + endpoint
	if old.ID != "" && (old.Upstream == "http://"+endpoint || old.Upstream == "https://"+endpoint) {
		return nil
	}
	p, err := a.program(ctx, b.ResourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("程序不存在")
		}
		return err
	}
	runtime, err := a.programRuntime(ctx, p)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(runtime.Ports, func(listener ProgramPort) bool {
		return listener.Address == address.String() && listener.Port == port
	}) {
		return errors.New("程序当前未监听所选地址和端口，请重新选择")
	}
	return nil
}

// 调用方持有 domainsMu，直至程序记录删除。
func (a *App) deleteProgramBindingsLocked(ctx context.Context, id string) error {
	items, err := a.ListBindings(ctx)
	if err != nil {
		return err
	}
	remaining := slices.DeleteFunc(slices.Clone(items), func(b Binding) bool {
		return b.Kind == "program" && b.ResourceID == id
	})
	if len(remaining) == len(items) {
		return nil
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM bindings WHERE json_extract(payload, '$.kind') = 'program' AND json_extract(payload, '$.resource_id') = ?`, id); err != nil {
		return err
	}
	if err := a.applyNginxBindings(ctx, a.currentConfig(), remaining); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return errors.Join(err, a.applyNginxBindings(restoreCtx, a.currentConfig(), items))
	}
	return nil
}
func (a *App) DeleteBinding(ctx context.Context, id string) error {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	old, err := a.binding(ctx, id)
	if err != nil {
		return fmt.Errorf("域名绑定不存在")
	}
	return a.deleteBindingLocked(ctx, old)
}

func (a *App) deleteBindingLocked(ctx context.Context, old Binding) error {
	if _, err := a.DB.ExecContext(ctx, "DELETE FROM bindings WHERE id=?", old.ID); err != nil {
		return err
	}
	err := a.applyNginx(ctx)
	if err != nil {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.storeBinding(rollbackCtx, old)
	}
	return err
}
func (a *App) BindingURL(b Binding) string {
	return bindingURL(b, a.currentConfig().PanelPort)
}

func bindingURL(b Binding, panelPort int) string {
	if strings.HasPrefix(b.Domain, "*.") {
		return ""
	}
	scheme := "http"
	if b.CertificateStatus == "enabled" {
		scheme = "https"
	}
	if b.Kind == "panel" {
		return scheme + "://" + net.JoinHostPort(b.Domain, fmt.Sprint(panelPort))
	}
	return scheme + "://" + b.Domain
}
func (a *App) ApplyNginx(ctx context.Context) error {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	return a.applyNginx(ctx)
}

const programLogStreamLocation = "location ~ ^/api/v1/programs/[^/]+/logs/stream$ {"

type nginxHTTP2Mode string

const (
	nginxHTTP2Unavailable nginxHTTP2Mode = "unavailable"
	nginxHTTP2Shared      nginxHTTP2Mode = "shared"
	nginxHTTP2PerDomain   nginxHTTP2Mode = "per_domain"
)

func (a *App) nginxCapabilities(ctx context.Context) (clientAddr string, http2Mode nginxHTTP2Mode) {
	output, err := a.Command(ctx, "nginx", "-V")
	if err != nil {
		return "\"\"", nginxHTTP2Unavailable
	}
	versionInfo := string(output)
	options := strings.Fields(versionInfo)
	clientAddr = "$remote_addr"
	if slices.Contains(options, "--with-http_realip_module") {
		clientAddr = "$realip_remote_addr"
	}
	if !slices.Contains(options, "--with-http_v2_module") {
		return clientAddr, nginxHTTP2Unavailable
	}
	match := nginxVersion.FindStringSubmatch(versionInfo)
	if match == nil {
		return clientAddr, nginxHTTP2Unavailable
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(match[1], "%d.%d.%d", &major, &minor, &patch); err != nil {
		return clientAddr, nginxHTTP2Unavailable
	}
	// 从 1.25.1 起可以为每个虚拟主机单独设置 HTTP/2。
	if major > 1 || major == 1 && (minor > 25 || minor == 25 && patch >= 1) {
		return clientAddr, nginxHTTP2PerDomain
	}
	return clientAddr, nginxHTTP2Shared
}

const (
	managedNginxHeader    = "# 本文件由 LPanel 管理\n"
	nginxTemplateRevision = "# LPanel Nginx 配置模板修订号：7\n"
)

func readManagedNginxConfig(path string) ([]byte, error) {
	config, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(config, []byte(managedNginxHeader)) {
		return nil, nil
	}
	return config, nil
}

func (a *App) renderNginx(items []Binding, marker string, config Config, clientAddr string, http2Mode nginxHTTP2Mode) string {
	var out strings.Builder
	out.WriteString(managedNginxHeader + nginxTemplateRevision)
	out.WriteString(`map $http_upgrade $lpanel_connection_upgrade {
    default upgrade;
    "" close;
}
map $request_uri $lpanel_access_path {
    ~^([^?]+) $1;
    default $uri;
}
log_format lpanel_access escape=json '{"at":$msec,"host":"$host","ip":"$remote_addr","path":"$lpanel_access_path","status":$status,"bytes":$body_bytes_sent}';
`)
	acme := fmt.Sprintf("location ^~ /%s/ { root %q; default_type text/plain; }\n", http01Directory, filepath.Join(a.Root, "acme-webroot"))
	proxy := fmt.Sprintf("proxy_pass http://%s; proxy_set_header Host $host; proxy_set_header X-Forwarded-Proto $scheme; proxy_set_header X-LPanel-Proxy %s; proxy_set_header X-LPanel-Client-IP %s;", config.Listen, loginProxyVersion, clientAddr)
	panel := Binding{Kind: "panel", Domain: "_"}
	others := []Binding{}
	for _, b := range items {
		if b.Kind == "panel" {
			panel = b
		} else {
			others = append(others, b)
		}
	}
	all := append([]Binding{panel}, others...)
	for _, b := range all {
		port := 80
		listenPrefix, serverName := "", b.Domain
		ip, _ := netip.ParseAddr(b.Domain)
		if b.Kind == "panel" {
			port = config.PanelPort
			if ip.Is6() {
				listenPrefix, serverName = "[::]:", "["+b.Domain+"]"
			}
		}
		tls := b.CertificateStatus == "enabled"
		autoIPv6 := b.ListenIPv6 || b.Kind == "panel" && b.Domain == "_" && slices.ContainsFunc(serverIPs(), netip.Addr.Is6)
		if b.Kind != "panel" && tls || b.Kind == "panel" && !tls && port != 80 {
			destination := strings.ReplaceAll(bindingURL(b, config.PanelPort), "://_:", "://$host:")
			fmt.Fprintf(&out, "server { listen %s80; ", listenPrefix)
			if autoIPv6 {
				out.WriteString("listen [::]:80; ")
			}
			fmt.Fprintf(&out, "server_name %s; %s", serverName, acme)
			if b.Kind == "panel" && config.LoginPath != "" {
				fmt.Fprintf(&out, "location / { %s proxy_set_header X-LPanel-Redirect %s; } }\n", proxy, destination)
			} else {
				fmt.Fprintf(&out, "location / { return 301 %s$request_uri; } }\n", destination)
			}
		}
		if tls && b.Kind != "panel" {
			port = 443
		}
		proxyHTTP2 := tls && (b.Kind == "project" || b.Kind == "program")
		options := ""
		if tls {
			options = " ssl"
			if proxyHTTP2 && http2Mode == nginxHTTP2Shared {
				options += " http2"
			}
			if b.Kind == "panel" && ip.IsValid() {
				// 浏览器打开 IP 地址时不会发送域名 SNI。
				options += " default_server"
			}
		}
		fmt.Fprintf(&out, "server { listen %s%d%s; ", listenPrefix, port, options)
		if autoIPv6 {
			fmt.Fprintf(&out, "listen [::]:%d%s; ", port, options)
		}
		fmt.Fprintf(&out, "server_name %s;\n", serverName)
		if proxyHTTP2 && http2Mode == nginxHTTP2PerDomain {
			if b.HTTP2 == nil || *b.HTTP2 {
				out.WriteString("http2 on;\n")
			} else {
				out.WriteString("http2 off;\n")
			}
		}
		if tls {
			dir := a.certificateDir(b.CertificateAccountID, b.Domain)
			fmt.Fprintf(&out, "ssl_certificate %q; ssl_certificate_key %q;\n", filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem"))
		}
		out.WriteString(acme)
		if b.Kind != "panel" {
			fmt.Fprintf(&out, "access_log %q lpanel_access;\n", a.webLogPath())
		}
		switch b.Kind {
		case "panel":
			fmt.Fprintf(&out, "location = %s { proxy_http_version 1.1; proxy_set_header Upgrade $http_upgrade; proxy_set_header Connection $lpanel_connection_upgrade; proxy_read_timeout 1h; %s proxy_set_header X-LPanel-Redirect \"\"; }\n", agentConnectPath, proxy)
			fmt.Fprintf(&out, "location = /api/v1/terminal { proxy_http_version 1.1; proxy_set_header Upgrade $http_upgrade; proxy_set_header Connection $lpanel_connection_upgrade; proxy_read_timeout 1h; %s proxy_set_header X-LPanel-Redirect \"\"; }\n", strings.Replace(proxy, "Host $host;", "Host $http_host;", 1))
			fmt.Fprintf(&out, "location ~ ^/api/v1/(server/(databases|backups)/|fleet/) { client_max_body_size 0; proxy_request_buffering off; proxy_buffering off; proxy_http_version 1.1; proxy_read_timeout 1h; %s proxy_set_header X-LPanel-Redirect \"\"; }\n", proxy)
			// 节点代理同时承载分片上传、项目压缩包和实时日志。
			fmt.Fprintf(&out, "location ~ ^/api/v1/nodes/[^/]+/proxy/ { client_max_body_size 0; proxy_request_buffering off; proxy_buffering off; proxy_http_version 1.1; proxy_read_timeout 1h; %s proxy_set_header X-LPanel-Redirect \"\"; }\n", proxy)
			// 同源校验需要外部端口；正文上限与文本文件管理一致。
			fmt.Fprintf(&out, "location = %s { client_max_body_size 7m; proxy_pass http://%s; proxy_set_header Host $http_host; proxy_set_header X-Forwarded-Proto $scheme; proxy_set_header X-LPanel-Proxy 1; proxy_set_header X-LPanel-Client-IP %s; proxy_set_header X-LPanel-Redirect \"\"; }\n", mcpPath, config.Listen, clientAddr)
			// 只有启用操作消费实际入口地址。老代理一律覆盖 Host 为不带端口的 $host。
			fmt.Fprintf(&out, "location = %s/enable { proxy_pass http://%s; proxy_set_header Host $host:$server_port; proxy_set_header X-Forwarded-Proto $scheme; proxy_set_header X-LPanel-Proxy 2; proxy_set_header X-LPanel-Client-IP %s; proxy_set_header X-LPanel-Server-IP $server_addr; proxy_set_header X-LPanel-Redirect \"\"; }\n", firewallAPI, config.Listen, clientAddr)
			// 上传交给已鉴权的后端流式读取，避免代理先把整个文件写入临时目录。
			for _, upload := range []string{"/api/v1/server/files/upload", "/api/v1/projects/import"} {
				timeout := ""
				if upload == "/api/v1/projects/import" {
					timeout = "proxy_read_timeout 1h; "
				}
				fmt.Fprintf(&out, "location = %s { client_max_body_size 0; proxy_request_buffering off; proxy_http_version 1.1; %s%s proxy_set_header X-LPanel-Redirect \"\"; }\n", upload, timeout, proxy)
			}
			fmt.Fprintf(&out, "location ~ ^/api/v1/projects/[^/]+/export$ { proxy_buffering off; proxy_read_timeout 1h; %s proxy_set_header X-LPanel-Redirect \"\"; }\n", proxy)
			fmt.Fprintf(&out, "%s proxy_buffering off; proxy_read_timeout 1h; %s proxy_set_header X-LPanel-Redirect \"\"; }\n", programLogStreamLocation, proxy)
			// 文本按解码后的字节数限制；JSON 转义后的请求可能更大。
			fmt.Fprintf(&out, "location = /api/v1/server/files/text { client_max_body_size 7m; %s proxy_set_header X-LPanel-Redirect \"\"; }\n", proxy)
			out.WriteString("location = /.lpanel/config { default_type text/plain; ")
			if config.LoginPath != "" {
				fmt.Fprintf(&out, "if ($remote_addr != %s) { return 404; } ", panelLoopback(b.Domain))
			}
			fmt.Fprintf(&out, "return 200 %q; }\n", marker)
			if config.LoginPath != "" {
				fmt.Fprintf(&out, "location / { %s proxy_set_header X-LPanel-Redirect \"\"; }\n", proxy)
			} else {
				fmt.Fprintf(&out, "root %q; index index.html; location / { try_files $uri $uri/ /index.html; }\n", filepath.Join(a.Root, "current/web"))
				out.WriteString("location = /index.html { add_header Cache-Control no-cache; }\n")
				fmt.Fprintf(&out, "location /api/ { %s proxy_set_header X-LPanel-Redirect \"\"; }\n", proxy)
			}
		case "site":
			fallback := "=404"
			if b.SPA {
				fallback = "/index.html"
			}
			fmt.Fprintf(&out, "root %q; index index.html; location / { try_files $uri $uri/ %s; }\n", b.Directory, fallback)
		case "project", "program":
			fmt.Fprintf(&out, `location / {
    proxy_pass %s;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $lpanel_connection_upgrade;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $remote_addr;
}
`, b.Upstream)
		}
		out.WriteString("}\n")
	}
	return out.String()
}
func (a *App) applyNginx(ctx context.Context) error {
	return a.applyNginxConfig(ctx, a.currentConfig())
}

func (a *App) applyNginxConfig(ctx context.Context, config Config) error {
	items, err := a.ListBindings(ctx)
	if err != nil {
		return err
	}
	return a.applyNginxBindings(ctx, config, items)
}

func (a *App) applyNginxBindings(ctx context.Context, config Config, items []Binding) error {
	if err := os.MkdirAll(filepath.Join(a.Root, "acme-webroot/.well-known/acme-challenge"), 0755); err != nil {
		return err
	}
	if err := os.MkdirAll(config.NginxConfigDir, 0755); err != nil {
		return err
	}
	path := filepath.Join(config.NginxConfigDir, "lpanel.conf")
	old, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	marker := hex.EncodeToString(raw)
	config.PanelDomain = ""
	config.HTTPS = false
	for _, b := range items {
		if b.Kind == "panel" {
			config.PanelDomain = b.Domain
			config.HTTPS = b.CertificateStatus == "enabled"
		}
	}
	clientAddr, http2Mode := a.nginxCapabilities(ctx)
	if err := os.WriteFile(path, []byte(a.renderNginx(items, marker, config, clientAddr, http2Mode)), 0644); err != nil {
		return err
	}
	restore := func() error {
		if readErr == nil {
			return os.WriteFile(path, old, 0644)
		}
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	rollback := func() error {
		if err := restore(); err != nil {
			return err
		}
		// 恢复不能继承已经超时的原请求，否则旧配置无法重新加载。
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		output, err := a.Command(rollbackCtx, "systemctl", "reload", "nginx")
		if err != nil {
			return fmt.Errorf("恢复 Nginx 配置失败：%s：%w", output, err)
		}
		return nil
	}
	check, err := a.Command(ctx, "nginx", "-t")
	if err != nil {
		return errors.Join(nginxConfigFailure("Nginx 配置检查失败", string(check), err), restore())
	}
	// 重载命令可能先返回成功，主进程稍后才把监听失败等原因写入错误日志。
	before, _ := os.Stat(a.nginxErrorLog)
	if output, err := a.Command(ctx, "systemctl", "reload", "nginx"); err != nil {
		return errors.Join(nginxConfigFailure("Nginx 重载失败", string(output), err), rollback())
	}
	address, host := localPanelEndpoint(config, "/.lpanel/config")
	if err := a.NginxProbe(ctx, address, host, marker); err != nil {
		detail := a.nginxReloadDetail(before)
		if detail == "" {
			for line := range strings.Lines(string(check)) {
				if strings.Contains(line, "[warn] conflicting server name") {
					detail = "检测到重复的站点名称：" + strings.TrimSpace(line)
					break
				}
			}
		}
		return errors.Join(nginxConfigFailure("Nginx 配置未确认生效", detail, err), rollback())
	}
	if err := SaveConfig(a.Root, config); err != nil {
		return errors.Join(fmt.Errorf("保存面板配置失败：%w", err), rollback())
	}
	a.setConfig(config)
	return nil
}

func (a *App) nginxReloadDetail(before os.FileInfo) string {
	if before == nil || !before.Mode().IsRegular() {
		return ""
	}
	file, err := os.Open(a.nginxErrorLog)
	if err != nil {
		return ""
	}
	defer file.Close()
	// 只取本次重载后新增的第一条严重错误，后续的 still could not bind() 不含端口。
	data, _ := io.ReadAll(io.NewSectionReader(file, before.Size(), 64<<10))
	match := nginxReloadError.FindSubmatch(data)
	if match == nil {
		return ""
	}
	return string(match[1])
}

// 提示中说明如何处理，原始监听错误和本机检查结果保留在操作日志中。
type nginxPortConflict struct {
	port   string
	detail error
}

func (e *nginxPortConflict) Error() string {
	return fmt.Sprintf("%s 端口已被占用，Nginx 无法加载新配置。请释放该端口后重试。", e.port)
}

func (e *nginxPortConflict) Unwrap() error { return e.detail }

func nginxConfigFailure(step, output string, err error) error {
	if match := nginxBusyPort.FindStringSubmatch(output); match != nil {
		return &nginxPortConflict{port: match[1], detail: fmt.Errorf("%s\n%w", match[0], err)}
	}
	if detail := strings.TrimSpace(output); detail != "" {
		err = fmt.Errorf("%s：%w", detail, err)
	}
	return fmt.Errorf("%s：%w", step, err)
}

func (a *App) RequestCertificate(ctx context.Context, id string) error {
	return a.RequestCertificateWithAccount(ctx, id, "")
}

func (a *App) RequestCertificateWithAccount(ctx context.Context, id, accountID string) error {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	b, err := a.binding(ctx, id)
	if err != nil {
		return err
	}
	if strings.HasPrefix(b.Domain, "*.") {
		return errWildcardCertificate
	}
	if b.Kind == "panel" && a.currentConfig().PanelPort == 80 {
		return fmt.Errorf("面板使用 HTTPS 时不能占用证书验证端口 80")
	}
	if ip, _ := netip.ParseAddr(b.Domain); b.Kind == "panel" && ip.IsValid() {
		previous := b
		if accountID != "" {
			account, err := a.certificateAccount(ctx, accountID, "")
			if err != nil {
				return err
			}
			if account.Provider != "letsencrypt" || account.server != letsEncryptServer {
				return errors.New("IP 证书请选择 Let’s Encrypt 账户")
			}
			b.CertificateAccountID = account.ID
		}
		b, err = a.issuePanelIPCertificate(ctx, b, false)
		if err != nil {
			return err
		}
		if err = a.storeBinding(ctx, b); err != nil {
			return err
		}
		if err = a.applyNginx(ctx); err != nil {
			restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			return errors.Join(err, a.storeBinding(restoreCtx, previous))
		}
		return nil
	}
	account, err := a.certificateAccount(ctx, accountID, b.CertificateAccountID)
	if err != nil {
		return err
	}
	previous := b
	b.AutoCertificate = true
	if b.CertificateStatus != "enabled" {
		b.CertificateStatus = "requesting"
	}
	if err = a.storeBinding(ctx, b); err != nil {
		return err
	}
	b.ExpiresAt, err = a.issueDomainCertificate(ctx, b, account)
	if err != nil {
		err = fmt.Errorf("申请证书失败：%w", err)
	} else {
		b.CertificateStatus = "enabled"
		b.CertificateAccountID = account.ID
		b.CertificateError = ""
		if err = a.storeBinding(ctx, b); err != nil {
			err = fmt.Errorf("证书已取得，保存证书状态失败：%w", err)
		} else if err = a.applyNginx(ctx); err != nil {
			err = fmt.Errorf("证书已取得，但 %w", err)
		}
	}
	if err != nil {
		b.CertificateStatus = "failed"
		b.CertificateAccountID = ""
		b.ExpiresAt = ""
		if previous.CertificateStatus == "enabled" {
			b.CertificateStatus = "enabled"
			b.CertificateAccountID = previous.CertificateAccountID
			b.ExpiresAt = previous.ExpiresAt
		}
		b.CertificateError = err.Error()
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = a.storeBinding(rollbackCtx, b)
	}
	return err
}

func (a *App) issueDomainCertificate(ctx context.Context, b Binding, account ACMEAccount) (string, error) {
	domain := b.Domain
	auth := []string{"--webroot", "-w", filepath.Join(a.Root, "acme-webroot")}
	if b.Kind == "panel" {
		var err error
		auth, err = a.panelCertbotHTTP01Args(ctx, domain)
		if err != nil {
			return "", err
		}
	}
	args := []string{"certonly", "--non-interactive", "--agree-tos", "--cert-name", domain, "-d", domain}
	args = append(args, auth...)
	args = append(args, a.certbotDirs(account.ID)...)
	args = append(args, "--logs-dir", filepath.Join(a.Root, "data/logs/acme", account.ID), "--server", account.server)
	args = append(args, certbotContact(account.Email)...)
	if err := a.runDomainCertbot(ctx, args); err != nil {
		return "", err
	}
	return a.certificateExpiry(account.ID, domain)
}

func (a *App) certificateExpiry(accountID, domain string) (string, error) {
	data, err := os.ReadFile(filepath.Join(a.certificateDir(accountID, domain), "fullchain.pem"))
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return "", fmt.Errorf("证书格式无效")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", err
	}
	return cert.NotAfter.UTC().Format(time.RFC3339), nil
}

func (a *App) RenewCertificates(ctx context.Context) error {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	items, err := a.ListBindings(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, b := range items {
		if b.CertificateStatus != "enabled" {
			continue
		}
		if ip, _ := netip.ParseAddr(b.Domain); b.Kind == "panel" && ip.IsValid() {
			if err := a.renewPanelIPCertificate(ctx, b); err != nil {
				failures = append(failures, fmt.Errorf("%s 证书续期失败：%w", b.Domain, err))
			}
			continue
		}
		args := []string{"renew", "--non-interactive", "--cert-name", b.Domain}
		args = append(args, a.certbotDirs(b.CertificateAccountID)...)
		args = append(args, "--logs-dir", filepath.Join(a.Root, "data/logs/acme", b.CertificateAccountID),
			"--deploy-hook", "nginx -t && systemctl reload nginx")
		if b.Kind == "panel" {
			auth, err := a.panelCertbotHTTP01Args(ctx, b.Domain)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s 证书续期失败：%w", b.Domain, err))
				continue
			}
			args = append(args, auth...)
		} else {
			// 域名和账户曾用于面板时，旧签发记录可能保存了 standalone。
			args = append(args, "--webroot", "-w", filepath.Join(a.Root, "acme-webroot"))
		}
		if err := a.runDomainCertbot(ctx, args); err != nil {
			failures = append(failures, fmt.Errorf("%s 证书续期失败：%w", b.Domain, err))
			continue
		}
		expiresAt, err := a.certificateExpiry(b.CertificateAccountID, b.Domain)
		if err == nil {
			err = a.updateCertificateExpiry(ctx, b, expiresAt)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s 证书到期时间更新失败：%w", b.Domain, err))
		}
	}
	return errors.Join(failures...)
}

func (a *App) updateCertificateExpiry(ctx context.Context, b Binding, expiresAt string) error {
	// 定时器独立运行，只更新仍使用该证书的绑定。
	_, err := a.DB.ExecContext(ctx, `UPDATE bindings SET payload=json_set(payload,'$.expires_at',?)
		WHERE id=? AND domain=? AND json_extract(payload,'$.certificate_status')='enabled'
		AND COALESCE(json_extract(payload,'$.certificate_account_id'),'')=?`, expiresAt, b.ID, b.Domain, b.CertificateAccountID)
	return err
}

func panelLoopback(host string) string {
	if ip, _ := netip.ParseAddr(host); ip.Is6() {
		return "::1"
	}
	return "127.0.0.1"
}

func localPanelEndpoint(config Config, path string) (address, host string) {
	host = config.PanelDomain
	if host == "" {
		host = "localhost"
	}
	scheme := "http"
	if config.HTTPS {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(panelLoopback(host), fmt.Sprint(config.PanelPort)) + path, host
}

type nginxProbeFailure struct {
	cause, lastErr error
}

func (e *nginxProbeFailure) Error() string {
	reason := "检查超时"
	if errors.Is(e.cause, context.Canceled) {
		reason = "检查已取消"
	}
	if errors.Is(e.lastErr, e.cause) {
		return reason
	}
	return reason + "，" + e.lastErr.Error()
}

func (e *nginxProbeFailure) Unwrap() []error { return []error{e.cause, e.lastErr} }

// probeNginx 在本机回读配置标识。标识留空时检查登录页面和证书覆盖的地址。
func probeNginx(ctx context.Context, address, host, marker string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// 此客户端仅用于 127.0.0.1 的生效确认：允许 ACME staging 或测试证书。
	// 面向用户或外部服务的 HTTP 客户端不能使用此 TLS 设置。
	transport := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: host}, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 500 * time.Millisecond, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var lastErr error
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return err
		}
		req.Host = host
		if ip, _ := netip.ParseAddr(host); ip.Is6() {
			req.Host = "[" + host + "]"
		}
		response, err := client.Do(req)
		if err == nil {
			if marker == "" {
				response.Body.Close()
				if response.StatusCode != http.StatusOK || !strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") {
					return fmt.Errorf("登录页返回 HTTP %d，请检查面板入口", response.StatusCode)
				}
				if response.TLS != nil {
					certificate := response.TLS.PeerCertificates[0]
					if err := certificate.VerifyHostname(host); err != nil {
						return err
					}
					if now := time.Now(); now.Before(certificate.NotBefore) || !now.Before(certificate.NotAfter) {
						return errors.New("面板证书已过期或尚未生效")
					}
				}
				return nil
			}
			body, readErr := io.ReadAll(io.LimitReader(response.Body, 128))
			_ = response.Body.Close()
			switch {
			case readErr != nil:
				err = fmt.Errorf("HTTP %d，读取响应失败：%w", response.StatusCode, readErr)
			case response.StatusCode >= 300 && response.StatusCode < 400:
				err = fmt.Errorf("HTTP %d，检查请求被重定向", response.StatusCode)
			case response.StatusCode != http.StatusOK:
				err = fmt.Errorf("返回 HTTP %d，预期 HTTP 200", response.StatusCode)
			case string(body) == marker:
				return nil
			case len(body) == 0:
				err = errors.New("HTTP 200，响应内容为空")
			case nginxConfigMarker.Match(body):
				err = fmt.Errorf("HTTP 200，配置标识不匹配（预期 %.8s…，收到 %.8s…）", marker, body)
			default:
				contentType, _, _ := strings.Cut(response.Header.Get("Content-Type"), ";")
				if contentType == "" {
					contentType = http.DetectContentType(body)
				}
				err = fmt.Errorf("HTTP 200，返回的 %s 内容不含有效的配置标识", contentType)
			}
		} else if requestErr, ok := errors.AsType[*url.Error](err); ok {
			err = requestErr.Err
		}
		// 总时限恰好在请求中到达时，保留上一次实际收到的结果。
		if lastErr == nil || !errors.Is(err, ctx.Err()) {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("本机访问 %s（Host %s）%w", address, req.Host, &nginxProbeFailure{ctx.Err(), lastErr})
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (a *App) listBindings(w http.ResponseWriter, r *http.Request) {
	items, err := a.ListBindings(r.Context())
	if err != nil {
		WriteError(w, 500, "bindings_error", err.Error())
		return
	}
	WriteJSON(w, 200, items)
}

func (a *App) handleRequestCertificate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	b, err := a.binding(r.Context(), id)
	if err != nil {
		WriteError(w, 404, "not_found", "域名绑定不存在")
		return
	}
	if strings.HasPrefix(b.Domain, "*.") {
		WriteError(w, 400, "binding_error", errWildcardCertificate.Error())
		return
	}
	var input struct {
		ACMEAccountID string `json:"acme_account_id"`
	}
	if r.ContentLength != 0 && !ReadJSON(w, r, &input) {
		return
	}
	op, err := a.StartOperation("certificate", func(ctx context.Context) (string, error) {
		err := a.RequestCertificateWithAccount(ctx, id, input.ACMEAccountID)
		if conflict, ok := errors.AsType[*nginxPortConflict](err); ok {
			return conflict.detail.Error(), err
		}
		if err != nil {
			return "", err
		}
		return "证书已启用", nil
	})
	if err != nil {
		WriteError(w, 500, "operation_error", err.Error())
		return
	}
	WriteJSON(w, 202, op)
}

func (a *App) writeSavedBinding(w http.ResponseWriter, r *http.Request, status int, saved Binding, accountID string, autoDNS bool) {
	op, err := a.startBindingOperation(w, r, []Binding{saved}, accountID, autoDNS && !isIPBinding(saved))
	if err != nil {
		WriteError(w, 500, "operation_error", "域名已绑定，后台任务未启动，请在域名与证书中重试")
		return
	}
	WriteJSON(w, status, map[string]any{"binding": saved, "operation": op, "access_url": a.BindingURL(saved)})
}
