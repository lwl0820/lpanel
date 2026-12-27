package panel

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"
)

type nodeUpgrade struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  string `json:"error"`
}

type nodeStatus struct {
	Hostname string          `json:"hostname"`
	Arch     string          `json:"arch"`
	Version  string          `json:"version"`
	Summary  *monitorSummary `json:"summary"`
	Upgrade  *nodeUpgrade    `json:"upgrade,omitempty"`
}

func (a *App) nodeStatus(ctx context.Context) nodeStatus {
	host, _ := os.Hostname()
	summary, _ := a.monitorLive.summary()
	status := nodeStatus{Hostname: host, Arch: runtime.GOARCH, Version: a.Version, Summary: summary}
	var op nodeUpgrade
	if err := a.DB.QueryRowContext(ctx, `SELECT id,status,error FROM operations
WHERE kind='upgrade' ORDER BY rowid DESC LIMIT 1`).Scan(&op.ID, &op.Status, &op.Error); err == nil {
		status.Upgrade = &op
	}
	return status
}

var hubClient = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// JoinHub 用安装命令中的一次性接入码换取当前节点的连接凭据。
func (a *App) JoinHub(ctx context.Context, hub, key string) error {
	origin, err := hubOrigin(hub)
	if err != nil {
		return err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("请通过标准输入提供接入码")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", origin+agentJoinPath, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := hubClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接主面板失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return errors.New("接入码已失效，请从主面板重新生成安装命令")
	}
	var answer struct {
		Token string `json:"token"`
	}
	if resp.StatusCode != 200 || json.UnmarshalRead(resp.Body, &answer) != nil || answer.Token == "" {
		return fmt.Errorf("无法接入主面板，请检查地址与版本（HTTP %d）", resp.StatusCode)
	}
	_, err = a.DB.ExecContext(ctx, `INSERT INTO agent_connection(id,hub_url,token) VALUES(1,?,?)
ON CONFLICT(id) DO UPDATE SET hub_url=excluded.hub_url,token=excluded.token`, origin, answer.Token)
	return err
}

func (a *App) LeaveHub(ctx context.Context) error {
	_, err := a.DB.ExecContext(ctx, "DELETE FROM agent_connection")
	return err
}

func (a *App) runNodeAgent(ctx context.Context) {
	var origin, token string
	err := a.DB.QueryRowContext(ctx, "SELECT hub_url,token FROM agent_connection WHERE id=1").Scan(&origin, &token)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		log.Printf("读取主面板连接信息失败：%v", err)
		return
	}
	for ctx.Err() == nil {
		ws, resp, err := websocket.Dial(ctx, origin+agentConnectPath, &websocket.DialOptions{
			HTTPClient: hubClient,
			HTTPHeader: http.Header{"Authorization": {"Bearer " + token}},
		})
		switch {
		case err == nil:
			a.serveHubConnection(ctx, ws)
		case resp != nil && resp.StatusCode == 401:
			log.Print("主面板已撤销节点凭据，如需重新接入请生成新命令")
			return
		case ctx.Err() == nil:
			log.Printf("连接主面板失败，稍后重试：%v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// 只向这条由从节点建立的连接提供管理接口，不在宿主机上新增监听端口。
type agentListener struct {
	net.Conn
	accepted bool
	closed   chan struct{}
}

func (l *agentListener) Addr() net.Addr { return l.LocalAddr() }
func (l *agentListener) Accept() (net.Conn, error) {
	if l.accepted {
		<-l.closed
		return nil, net.ErrClosed
	}
	l.accepted = true
	return l.Conn, nil
}

// 仅由已经连接主面板的内部 HTTP 服务设置，外部请求头不会产生此身份。
type agentRequestKey struct{}

func (a *App) serveHubConnection(ctx context.Context, ws *websocket.Conn) {
	defer ws.CloseNow()
	listener := &agentListener{Conn: websocket.NetConn(ctx, ws, websocket.MessageBinary), closed: make(chan struct{})}
	session := &agentSession{closed: listener.closed, dnsJobs: make(map[string]*nodeDNSJob)}
	server := http.Server{
		Protocols:   new(http.Protocols),
		HTTP2:       &http.HTTP2Config{SendPingTimeout: 30 * time.Second, PingTimeout: 10 * time.Second},
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnState: func(c net.Conn, state http.ConnState) {
			if state == http.StateClosed {
				close(listener.closed)
			}
		},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/status" {
				WriteJSON(w, 200, a.nodeStatus(r.Context()))
				return
			}
			if strings.HasPrefix(r.URL.Path, "/dns/") {
				a.serveNodeDNS(w, r, session)
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), agentRequestKey{}, session))
			if r.Method == http.MethodPost && r.URL.Path == "/terminal" {
				a.agentTerminal(w, r)
				return
			}
			if !nodeManagementPath(r.URL.Path) {
				WriteError(w, 404, "not_found", "节点不支持该接口")
				return
			}
			a.Mux.ServeHTTP(w, r)
		}),
	}
	server.Protocols.SetUnencryptedHTTP2(true)
	_ = server.Serve(listener)
}
