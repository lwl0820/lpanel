package panel

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"log"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const hubDNSHeader = "X-LPanel-Hub-DNS"

// 只有主面板发起的绑定、改名和重试会携带批次号。是否实际需要解析由保存绑定的节点决定。
func nodeBindingRequest(method, path string) bool {
	if method == "POST" && (path == "sites" || path == "bindings") {
		return true
	}
	parts := strings.Split(path, "/")
	if method == "PUT" {
		return len(parts) == 4 && parts[0] == "projects" && parts[2] == "bindings"
	}
	if method != "POST" || len(parts) != 3 {
		return false
	}
	if parts[0] == "bindings" {
		return parts[2] == "dns"
	}
	return (parts[0] == "sites" || parts[0] == "projects") && parts[2] == "bindings"
}

// 一条主从连接内的待解析绑定。主面板只取本次绑定的域名，节点保留自己的后台操作和证书流程。
type agentSession struct {
	closed  <-chan struct{}
	mu      sync.Mutex
	dnsJobs map[string]*nodeDNSJob
}

type nodeDNSJob struct {
	id       string
	bindings []Binding
	results  chan []bindingDNS
}

func (s *agentSession) newDNSJob(id string, bindings []Binding) *nodeDNSJob {
	job := &nodeDNSJob{id: id, bindings: bindings, results: make(chan []bindingDNS, 1)}
	s.mu.Lock()
	s.dnsJobs[id] = job
	s.mu.Unlock()
	return job
}

func (s *agentSession) removeDNSJob(id string) {
	s.mu.Lock()
	delete(s.dnsJobs, id)
	s.mu.Unlock()
}

func (s *agentSession) waitDNS(ctx context.Context, job *nodeDNSJob) []bindingDNS {
	defer s.removeDNSJob(job.id)
	var message string
	select {
	case results := <-job.results:
		return results
	case <-s.closed:
		message = "与主面板的连接已断开，请重新检查解析"
	case <-ctx.Done():
		message = "等待主面板解析超时，请重新检查解析"
	}
	results := make([]bindingDNS, len(job.bindings))
	for i := range results {
		results[i] = bindingDNS{Status: "failed", Message: message}
	}
	return results
}

// 以下请求只在主面板已经建立的内部连接上处理，沿用同一个批次的绑定顺序。
func (a *App) serveNodeDNS(w http.ResponseWriter, r *http.Request, session *agentSession) {
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/dns/"), "/")
	session.mu.Lock()
	job := session.dnsJobs[id]
	session.mu.Unlock()
	if job == nil {
		WriteError(w, 404, "not_found", "解析任务已结束")
		return
	}
	switch {
	case r.Method == "GET" && action == "":
		targets := make([]map[string]any, len(job.bindings))
		for i, b := range job.bindings {
			targets[i] = map[string]any{"id": b.ID, "domain": b.Domain, "listen_ipv6": b.ListenIPv6}
		}
		WriteJSON(w, 200, targets)
	case r.Method == "GET" && action == "ip":
		ip, err := a.serverPublicIP(r.Context())
		if err != nil {
			WriteError(w, 502, "public_ip_error", err.Error())
			return
		}
		WriteJSON(w, 200, ip)
	case r.Method == "POST" && strings.HasPrefix(action, "ipv6/"):
		bindingID := strings.TrimPrefix(action, "ipv6/")
		for _, b := range job.bindings {
			if b.ID != bindingID {
				continue
			}
			if err := a.enableBindingIPv6(r.Context(), b); err != nil {
				WriteError(w, 500, "binding_error", err.Error())
				return
			}
			w.WriteHeader(204)
			return
		}
		WriteError(w, 404, "not_found", "域名绑定不存在")
	case r.Method == "POST" && action == "results":
		var results []bindingDNS
		if err := json.UnmarshalRead(r.Body, &results); err != nil || len(results) != len(job.bindings) {
			WriteError(w, 400, "invalid_results", "解析结果与绑定数量不符")
			return
		}
		job.results <- results
		w.WriteHeader(204)
	default:
		WriteError(w, 404, "not_found", "节点不支持该接口")
	}
}

func (a *App) resolveNodeDNS(conn *http.ClientConn, id string, accounts []dnsAccount) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	path := "/dns/" + id
	var bindings []Binding
	if err := nodeRequest(ctx, conn, "GET", path, &bindings); err != nil {
		log.Printf("读取从节点待解析域名失败：%v", err)
		return
	}
	target := dnsTarget{
		publicIP: func(ctx context.Context) (netip.Addr, error) {
			var ip netip.Addr
			err := nodeRequest(ctx, conn, "GET", path+"/ip", &ip)
			return ip, err
		},
		enableIPv6: func(ctx context.Context, b Binding) error {
			return nodeRequest(ctx, conn, "POST", path+"/ipv6/"+b.ID, nil)
		},
	}
	results := a.resolveDNSBatch(ctx, accounts, bindings, target)
	data, err := json.Marshal(results)
	if err == nil {
		err = nodeRequestBody(ctx, conn, "POST", path+"/results", bytes.NewReader(data), nil)
	}
	if err != nil {
		log.Printf("返回从节点解析结果失败：%v", err)
	}
}
