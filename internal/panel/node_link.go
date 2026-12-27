package panel

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

type nodeHub struct {
	mu     sync.Mutex
	online map[string]*nodeLink
}

type nodeLink struct {
	client   *http.ClientConn
	cancel   context.CancelFunc
	status   nodeStatus
	lastSeen string
}

func (h *nodeHub) client(id string) *http.ClientConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	if link := h.online[id]; link != nil {
		return link.client
	}
	return nil
}

func (h *nodeHub) disconnect(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if link := h.online[id]; link != nil {
		delete(h.online, id)
		link.cancel()
	}
}

// 调用方持有 nodes.mu。断开连接或主面板停机时，记录最后一次成功采样的时间。
func (a *App) markNodeOffline(id string) {
	link := a.nodes.online[id]
	delete(a.nodes.online, id)
	_, _ = a.DB.Exec("UPDATE nodes SET last_seen=? WHERE id=?", link.lastSeen, id)
}

// 从节点主动建立 WebSocket。主面板在同一连接中发起 HTTP/2 请求，
// 文件传输、实时日志和普通接口可同时使用，外层连接负责 TLS。
func (a *App) connectNode(w http.ResponseWriter, r *http.Request, id string) {
	address := loginClientIP(r).String()
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	transport := &http.Transport{
		Protocols: new(http.Protocols),
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return websocket.NetConn(ctx, ws, websocket.MessageBinary), nil
		},
	}
	transport.Protocols.SetUnencryptedHTTP2(true)
	client, err := transport.NewClientConn(ctx, "http", "agent:80")
	if err != nil {
		return
	}
	defer client.Close()
	client.SetStateHook(func(c *http.ClientConn) {
		if c.Err() != nil {
			cancel()
		}
	})

	link := &nodeLink{client: client, cancel: cancel}
	defer func() {
		a.nodes.mu.Lock()
		defer a.nodes.mu.Unlock()
		if a.nodes.online[id] == link {
			a.markNodeOffline(id)
		}
	}()
	tick := time.Tick(10 * time.Second)
	for {
		var status nodeStatus
		check, done := context.WithTimeout(ctx, 15*time.Second)
		err = nodeRequest(check, client, "GET", "/status", &status)
		done()
		if err != nil || status.Version == "" {
			return
		}
		now := time.Now().UTC().Format(time.RFC3339)
		a.nodes.mu.Lock()
		if link.lastSeen == "" {
			// 首次收到状态才算上线，后续采样保存在内存中。
			err = a.DB.QueryRowContext(ctx, `UPDATE nodes SET address=?,hostname=?,version=?,arch=?,last_seen=?
WHERE id=? RETURNING id`, address, status.Hostname, status.Version, status.Arch, now, id).Scan(&id)
			if err != nil {
				a.nodes.mu.Unlock()
				return
			}
			if previous := a.nodes.online[id]; previous != nil {
				previous.cancel()
			}
			a.nodes.online[id] = link
		}
		link.status, link.lastSeen = status, now
		a.nodes.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
	}
}

func nodeRequest(ctx context.Context, conn *http.ClientConn, method, path string, dst any) error {
	return nodeRequestBody(ctx, conn, method, path, nil, dst)
}

func nodeRequestBody(ctx context.Context, conn *http.ClientConn, method, path string, body io.Reader, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, "http://agent"+path, body)
	if err != nil {
		return err
	}
	resp, err := conn.RoundTrip(req)
	if err != nil {
		return errors.New("节点连接中断，请刷新后查看结果")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Error APIError `json:"error"`
		}
		if json.UnmarshalRead(resp.Body, &failure) == nil && failure.Error.Message != "" {
			return errors.New(failure.Error.Message)
		}
		return fmt.Errorf("节点请求失败（HTTP %d）", resp.StatusCode)
	}
	if dst == nil {
		return nil
	}
	if err := json.UnmarshalRead(resp.Body, dst); err != nil {
		return errors.New("节点返回的数据格式错误")
	}
	return nil
}

func nodeManagementPath(path string) bool {
	rest, ok := strings.CutPrefix(path, "/api/v1/")
	if !ok {
		return false
	}
	module, _, _ := strings.Cut(rest, "/")
	switch module {
	case "server", "system", "projects", "images", "programs", "sites", "bindings", "acme", "operations", "mcp":
		return true
	}
	return false
}

func (a *App) proxyNode(w http.ResponseWriter, r *http.Request) {
	path := "/api/v1/" + r.PathValue("path")
	if !nodeManagementPath(path) {
		WriteError(w, 404, "not_found", "节点不支持该接口")
		return
	}
	conn := a.nodes.client(r.PathValue("id"))
	if conn == nil {
		WriteError(w, 503, "node_offline", "节点未连接，请返回节点管理查看状态")
		return
	}
	var dnsID string
	var accounts []dnsAccount
	if nodeBindingRequest(r.Method, r.PathValue("path")) {
		var err error
		accounts, err = a.enabledDNSAccounts(r.Context())
		if err != nil {
			WriteError(w, 500, "dns_error", "读取主面板 DNS 账户失败")
			return
		}
		if len(accounts) > 0 {
			dnsID = rand.Text()
		}
	}
	// 实时日志在主面板续查登录状态，从节点没有浏览器会话。
	if strings.HasSuffix(path, "/logs/stream") {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		r = r.WithContext(ctx)
		go func() {
			tick := time.Tick(15 * time.Second)
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick:
					if a.sessionError(r) != "" {
						cancel()
						return
					}
				}
			}
		}()
	}
	proxy := httputil.ReverseProxy{
		Transport: conn,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host, p.Out.Host = "http", "agent", "agent"
			p.Out.URL.Path, p.Out.URL.RawPath = path, ""
			// 主面板的登录 Cookie 和代理入口信息仅在本机使用。
			p.Out.Header = make(http.Header)
			p.Out.Header.Set("X-LPanel-Role", currentAccount(p.In).Role)
			if dnsID != "" {
				p.Out.Header.Set(hubDNSHeader, dnsID)
			}
			if contentType := p.In.Header.Get("Content-Type"); contentType != "" {
				p.Out.Header.Set("Content-Type", contentType)
			}
			if strings.HasPrefix(path, "/api/v1/server/files/uploads") {
				// 分片上传按登录会话归属，只传给目标节点一个用于匹配的摘要。
				cookie, _ := p.In.Cookie("lpanel_session")
				p.Out.Header.Set("X-LPanel-Upload-Session", fmt.Sprintf("%x", sha256.Sum256([]byte(cookie.Value))))
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if dnsID != "" && resp.StatusCode/100 == 2 && resp.Header.Get(hubDNSHeader) == dnsID {
				go a.resolveNodeDNS(conn, dnsID, accounts)
			}
			if label := resp.Header.Get("X-LPanel-Operation"); label != "" {
				if title, err := base64.RawURLEncoding.DecodeString(label); err == nil {
					operationTitle(w, string(title))
				}
			}
			header := make(http.Header)
			header.Set("Cache-Control", "no-store")
			header.Set("X-Content-Type-Options", "nosniff")
			mediaType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
			switch mediaType {
			case "application/octet-stream", "application/zip":
				header.Set("Content-Disposition", resp.Header.Get("Content-Disposition"))
			case "text/event-stream", "application/json":
			default:
				mediaType = "text/plain"
			}
			header.Set("Content-Type", mediaType)
			resp.Header = header
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			WriteError(w, 502, "node_disconnected", "节点连接中断，请刷新后查看结果")
		},
	}
	proxy.ServeHTTP(w, r)
}
