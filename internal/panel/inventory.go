package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// 只返回定位、筛选和判断状态所需的字段。连接凭据、启动命令、日志与环境变量留在管理页面。
type inventoryItem struct {
	Kind      string   `json:"kind"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Domains   []string `json:"domains,omitempty"`
	State     string   `json:"state"`
	Problem   bool     `json:"problem"`
	Detail    string   `json:"detail,omitempty"`
	Parent    string   `json:"parent,omitempty"`
	ExpiresAt string   `json:"expires_at,omitempty"`
}

type inventory struct {
	Items        []inventoryItem            `json:"items"`
	Today        int64                      `json:"today"`
	Warnings     []string                   `json:"warnings"`
	RemoteAlerts map[string][]inventoryItem `json:"remote_alerts,omitempty"`
}

func (a *App) serverInventory(w http.ResponseWriter, r *http.Request) {
	result, err := a.inventory(r.Context())
	if err != nil {
		WriteError(w, 500, "inventory_error", "未能读取服务器资源清单")
		return
	}
	WriteJSON(w, 200, result)
}

func (a *App) inventory(ctx context.Context) (inventory, error) {
	var result = inventory{Items: []inventoryItem{}, Warnings: []string{}}
	now := serverNow()
	traffic, err := a.trafficUsage(ctx, now, "")
	if err != nil {
		return result, err
	}
	result.Today = traffic.Today
	policy, err := a.alertRules(ctx)
	if err != nil {
		return result, err
	}
	bindings, err := a.ListBindings(ctx)
	if err != nil {
		return result, err
	}
	domains := map[string][]string{}
	for _, b := range bindings {
		key := b.Kind + "/" + b.ResourceID
		domains[key] = append(domains[key], b.Domain)
		status := map[string]string{"enabled": "已启用", "failed": "未能启用 HTTPS", "requesting": "申请中"}[b.CertificateStatus]
		problem := b.CertificateStatus == "failed" || b.CertificateError != ""
		if status == "" {
			status = "未启用 HTTPS"
		}
		if b.CertificateStatus == "enabled" {
			if expiry, e := time.Parse(time.RFC3339, b.ExpiresAt); e == nil {
				if !expiry.After(now) {
					status, problem = "证书已过期", true
				} else if policy.Expiry > 0 && !expiry.After(now.AddDate(0, 0, policy.Expiry)) {
					status, problem = "证书即将到期", true
				}
			}
			if b.CertificateError != "" && status == "已启用" {
				status = "续期失败"
			}
		}
		result.Items = append(result.Items, inventoryItem{Kind: "domain", ID: b.ID, Name: b.Domain, State: status, Problem: problem, ExpiresAt: b.ExpiresAt, Parent: key})
	}
	apps, err := a.records(ctx, `SELECT 'site' AS kind,id,name FROM sites UNION ALL SELECT 'project',id,name FROM projects ORDER BY name`)
	if err != nil {
		return result, err
	}
	containers, dockerErr := a.containers(ctx)
	if dockerErr != nil && !errors.Is(dockerErr, exec.ErrNotFound) {
		result.Warnings = append(result.Warnings, "无法读取 Docker 容器")
	}
	counts := map[string]int{}
	running := map[string]int{}
	for _, c := range containers {
		parent := strings.TrimPrefix(c.Project, "lpanel-")
		counts[parent]++
		if c.State == "running" {
			running[parent]++
		}
		problem := c.State == "dead" || c.State == "restarting" || strings.Contains(c.Status, "(unhealthy)") || c.State == "exited" && !strings.Contains(c.Status, "(0)")
		state := map[string]string{"running": "运行中", "exited": "已停止", "created": "已创建", "paused": "已暂停", "dead": "异常退出", "restarting": "重启中", "removing": "删除中"}[c.State]
		if state == "" {
			state = c.State
		}
		if strings.Contains(c.Status, "(unhealthy)") {
			state = "健康检查失败"
		}
		result.Items = append(result.Items, inventoryItem{Kind: "container", ID: c.ID, Name: c.Name, State: state, Problem: problem, Detail: c.Image, Parent: parent})
	}
	for _, row := range apps {
		item := inventoryItem{Kind: row["kind"].(string), ID: row["id"].(string), Name: row["name"].(string)}
		item.Domains = domains[item.Kind+"/"+item.ID]
		if item.Kind == "site" {
			item.State = fmt.Sprintf("已绑定 %d 个域名", len(item.Domains))
		} else {
			total, up := counts[item.ID], running[item.ID]
			switch {
			case dockerErr != nil:
				item.State, item.Problem = "无法读取容器", true
			case total == 0:
				item.State = "未部署"
			default:
				item.State = fmt.Sprintf("%d / %d 运行中", up, total)
			}
		}
		result.Items = append(result.Items, item)
	}
	programs, err := a.programs(ctx)
	if err != nil {
		return result, err
	}
	if len(programs) != 0 {
		a.populateProgramStatus(ctx, programs)
		statuses := map[string]string{"running": "运行中", "stopped": "已停止", "failed": "启动失败", "starting": "启动中", "stopping": "停止中", "unknown": "状态未知"}
		for _, p := range programs {
			problem := p.Status == "failed" || p.Status == "unknown" || p.Status == "stopped" && (p.Autostart || policy.Programs)
			result.Items = append(result.Items, inventoryItem{Kind: "program", ID: p.ID, Name: p.Name, State: statuses[p.Status], Problem: problem, Domains: domains["program/"+p.ID]})
		}
	}
	services, err := a.services(ctx, true)
	if err != nil {
		result.Warnings = append(result.Warnings, "无法读取异常系统服务")
	}
	for _, s := range services {
		if s.Active == "failed" {
			result.Items = append(result.Items, inventoryItem{Kind: "service", ID: s.Name, Name: s.Name, State: "运行失败", Problem: true, Detail: s.Description})
		}
	}
	if err := a.inventoryIssues(ctx, policy, traffic, now, &result); err != nil {
		return result, err
	}
	servers, err := preferences[databaseServer](a, ctx, "database")
	if err != nil {
		return result, err
	}
	// 连接可以位于不同主机，单个数据库离线时仍返回其他资源。
	dbItems := make([][]inventoryItem, len(servers))
	var group sync.WaitGroup
	for i, s := range servers {
		group.Go(func() {
			child, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			catalog, err := s.readCatalog(child, false)
			detail := map[string]string{"mysql": "MySQL", "postgres": "PostgreSQL", "redis": "Redis"}[s.Engine] + " · " + s.Name
			if err != nil || len(catalog.Databases) == 0 {
				state := "暂无数据库"
				if err != nil {
					state = "无法读取"
				}
				dbItems[i] = []inventoryItem{{Kind: "database", ID: s.ID, Name: s.Name, State: state, Problem: err != nil, Detail: detail}}
				return
			}
			for _, db := range catalog.Databases {
				state := "可用"
				if s.Engine == "redis" {
					state = fmt.Sprintf("%d 个键", db.Size)
				}
				dbItems[i] = append(dbItems[i], inventoryItem{Kind: "database", ID: s.ID, Name: db.Name, State: state, Detail: detail, Parent: db.Name})
			}
		})
	}
	group.Wait()
	for _, items := range dbItems {
		result.Items = append(result.Items, items...)
	}
	return result, nil
}

func (a *App) inventoryIssues(ctx context.Context, policy alertPolicy, traffic trafficTotals, now time.Time, result *inventory) error {
	summary, _ := a.monitorLive.summary()
	issues := map[string]string{}
	policy.evaluate(issues, "local", "本机", alertFacts{Summary: summary, Month: traffic.Month}, now)
	rows, err := a.records(ctx, `SELECT key FROM alert_state ORDER BY key`)
	if err != nil {
		return err
	}
	// 主面板的检查结果归到被检查的节点。网站只显示主机名，避免把查询参数带入只读清单。
	result.RemoteAlerts = map[string][]inventoryItem{}
	seen := map[string]bool{}
	for _, r := range rows {
		node, key, _ := strings.Cut(r["key"].(string), "/")
		kind, value, _ := strings.Cut(key, "/")
		var name string
		switch kind {
		case "url":
			u, err := url.Parse(value)
			if err != nil || u.Hostname() == "" {
				continue
			}
			key, name = "site/"+u.Hostname(), "网站访问异常 · "+u.Hostname()
		case "program":
			name = "程序停止或状态异常 · " + value
		case "cert":
			name = "证书到期提醒 · " + value
		default:
			name = map[string]string{"cpu": "CPU 使用率超限", "memory": "内存使用率超限", "disk": "系统盘使用率超限", "traffic": "本月流量超限", "collect": "无法读取监控数据"}[kind]
		}
		if node == "local" {
			if kind == "url" {
				issues[key] = name
			}
			continue
		}
		if name == "" || seen[node+"/"+key] {
			continue
		}
		seen[node+"/"+key] = true
		result.RemoteAlerts[node] = append(result.RemoteAlerts[node], inventoryItem{Kind: "alert", ID: key, Name: name, State: "主面板告警", Problem: true})
	}
	var keys []string
	for key := range issues {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		result.Items = append(result.Items, inventoryItem{Kind: "alert", ID: strings.TrimPrefix(key, "local/"), Name: strings.TrimPrefix(issues[key], "本机 · "), State: "异常", Problem: true})
	}
	return nil
}
