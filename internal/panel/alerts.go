package panel

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

type alertPolicy struct {
	Enabled  bool    `json:"enabled"`
	Remote   bool    `json:"remote"`
	Offline  bool    `json:"offline"`
	Programs bool    `json:"programs"`
	CPU      float64 `json:"cpu"`
	Memory   float64 `json:"memory"`
	Disk     float64 `json:"disk"`
	Traffic  float64 `json:"traffic"`
	Expiry   int     `json:"expiry"`
	URLs     string  `json:"urls"`
	Sites    bool    `json:"sites"`
}
type alertFacts struct {
	Summary      *monitorSummary   `json:"summary"`
	Month        int64             `json:"month"`
	Programs     map[string]string `json:"programs"`
	Certificates map[string]string `json:"certificates"`
	Sites        []string          `json:"sites"`
}

func (a *App) registerAlerts() error {
	_, err := a.DB.Exec(`
CREATE TABLE IF NOT EXISTS alert_state(key TEXT PRIMARY KEY,message TEXT NOT NULL,since INTEGER NOT NULL,notified INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS alert_events(id INTEGER PRIMARY KEY,at INTEGER NOT NULL,key TEXT NOT NULL,phase TEXT NOT NULL,message TEXT NOT NULL,delivery TEXT NOT NULL);`)
	if err != nil {
		return err
	}
	for route, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/server/alerts":              a.alertSettings,
		"PUT /api/v1/server/alerts":              a.saveAlertPolicy,
		"POST /api/v1/server/alerts/check":       a.checkAlertsNow,
		"GET /api/v1/server/alerts/facts":        a.getAlertFacts,
		"POST /api/v1/server/channels":           a.saveChannel,
		"PUT /api/v1/server/channels/{id}":       a.saveChannel,
		"POST /api/v1/server/channels/{id}/test": a.testChannel,
		"DELETE /api/v1/server/channels/{id}":    a.deletePreference("channel"),
	} {
		a.Mux.Handle(route, a.RequireAuth(fn))
	}
	return nil
}
func (a *App) alertRules(ctx context.Context) (alertPolicy, error) {
	var policy alertPolicy
	err := a.preference(ctx, "alerts", "policy", &policy)
	if errors.Is(err, sql.ErrNoRows) {
		return alertPolicy{Remote: true, Offline: true, CPU: 90, Memory: 90, Disk: 90, Expiry: 14}, nil
	}
	return policy, err
}
func (a *App) alertSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	policy, err := a.alertRules(ctx)
	if err != nil {
		WriteError(w, 500, "alert_error", "读取告警配置失败")
		return
	}
	channels, err := preferences[notifyChannel](a, ctx, "channel")
	if err != nil {
		WriteError(w, 500, "alert_error", "读取通知渠道失败")
		return
	}
	for i := range channels {
		channels[i].Secret = ""
	}
	state, err := a.records(ctx, "SELECT key,message,since FROM alert_state ORDER BY since DESC")
	if err != nil {
		WriteError(w, 500, "alert_error", "读取告警状态失败")
		return
	}
	events, err := a.records(ctx, "SELECT * FROM alert_events ORDER BY id DESC LIMIT 100")
	if err != nil {
		WriteError(w, 500, "alert_error", "读取告警记录失败")
		return
	}
	WriteJSON(w, 200, map[string]any{"policy": policy, "channels": channels, "active": state, "events": events})
}
func (a *App) saveAlertPolicy(w http.ResponseWriter, r *http.Request) {
	var p alertPolicy
	if !ReadJSON(w, r, &p) {
		return
	}
	if min(p.CPU, p.Memory, p.Disk, p.Traffic) < 0 || max(p.CPU, p.Memory, p.Disk) > 100 || p.Expiry < 0 {
		WriteError(w, 400, "invalid_alert", "资源阈值范围为 0 至 100，流量和天数不能为负")
		return
	}
	for target := range strings.FieldsSeq(p.URLs) {
		if err := (taskAction{Kind: "url", Target: target}).validate(); err != nil {
			WriteError(w, 400, "invalid_alert", err.Error())
			return
		}
	}
	if err := a.savePreference(r.Context(), "alerts", "policy", p); err != nil {
		WriteError(w, 500, "save_error", "保存告警配置失败")
		return
	}
	WriteJSON(w, 200, p)
}

func (a *App) collectFacts(ctx context.Context) (alertFacts, error) {
	var facts alertFacts
	facts.Summary, _ = a.monitorLive.summary()
	t, err := a.trafficUsage(ctx, serverNow(), "")
	if err != nil {
		return facts, err
	}
	facts.Month = t.Month
	programs, err := a.programs(ctx)
	if err != nil {
		return facts, err
	}
	facts.Programs = map[string]string{}
	if len(programs) > 0 {
		a.populateProgramStatus(ctx, programs)
		for _, p := range programs {
			if p.Entry != "" {
				facts.Programs[p.Name] = p.Status
			}
		}
	}
	bindings, err := a.ListBindings(ctx)
	if err != nil {
		return facts, err
	}
	facts.Certificates = map[string]string{}
	for _, b := range bindings {
		if b.ExpiresAt != "" {
			facts.Certificates[b.Domain] = b.ExpiresAt
		}
		if b.Kind != "panel" && !strings.HasPrefix(b.Domain, "*.") {
			facts.Sites = append(facts.Sites, a.BindingURL(b))
		}
	}
	return facts, nil
}
func (a *App) getAlertFacts(w http.ResponseWriter, r *http.Request) {
	facts, err := a.collectFacts(r.Context())
	if err != nil {
		WriteError(w, 500, "alert_error", "读取监控数据失败")
		return
	}
	WriteJSON(w, 200, facts)
}

func (policy alertPolicy) evaluate(issues map[string]string, id, name string, facts alertFacts, now time.Time) {
	issue := func(key, text string) { issues[id+"/"+key] = name + " · " + text }
	percent := func(key, label string, value, limit float64) {
		if limit > 0 && value >= limit {
			issue(key, fmt.Sprintf("%s使用率 %.1f%%，阈值 %.1f%%", label, value, limit))
		}
	}
	if s := facts.Summary; s != nil {
		if s.CPUPercent != nil {
			percent("cpu", "CPU ", *s.CPUPercent, policy.CPU)
		}
		if s.MemoryTotalBytes > 0 {
			percent("memory", "内存", 100*float64(s.MemoryUsedBytes)/float64(s.MemoryTotalBytes), policy.Memory)
		}
		if d := s.RootDisk; d != nil && d.TotalBytes > 0 {
			percent("disk", "系统盘", 100*float64(d.UsedBytes)/float64(d.TotalBytes), policy.Disk)
		}
	}
	if used := float64(facts.Month) / (1 << 30); policy.Traffic > 0 && used >= policy.Traffic {
		issue("traffic", fmt.Sprintf("本月流量 %.2f GiB，限额 %.2f GiB", used, policy.Traffic))
	}
	if policy.Programs {
		for program, status := range facts.Programs {
			if status == "failed" || status == "stopped" || status == "unknown" {
				state := map[string]string{"failed": "运行失败", "stopped": "已停止", "unknown": "状态未知"}[status]
				issue("program/"+program, "程序「"+program+"」"+state)
			}
		}
	}
	if policy.Expiry > 0 {
		for domain, expiry := range facts.Certificates {
			at, err := time.Parse(time.RFC3339, expiry)
			if err == nil && !at.After(now.AddDate(0, 0, policy.Expiry)) {
				issue("cert/"+domain, domain+" 证书到期时间 "+at.In(now.Location()).Format(time.DateTime))
			}
		}
	}
}

func (a *App) checkAlerts(ctx context.Context, p alertPolicy, notify bool) (int, error) {
	a.alertsMu.Lock()
	defer a.alertsMu.Unlock()
	issues := map[string]string{}
	now := serverNow()
	facts, err := a.collectFacts(ctx)
	if err != nil {
		return 0, err
	}
	host, _ := os.Hostname()
	p.evaluate(issues, "local", cmp.Or(host, "本机"), facts, now)
	sites := map[string]map[string]string{}
	addSites := func(id, name string, urls []string) {
		for _, target := range urls {
			if sites[target] == nil {
				sites[target] = map[string]string{}
			}
			sites[target][id] = name
		}
	}
	addSites("local", cmp.Or(host, "本机"), strings.Fields(p.URLs))
	if p.Sites {
		addSites("local", cmp.Or(host, "本机"), facts.Sites)
	}
	if p.Remote || p.Offline {
		nodes, err := a.panelNodes(ctx)
		if err != nil {
			return 0, err
		}
		for _, node := range nodes {
			if p.Offline && node.State == "offline" {
				issues[node.ID+"/offline"] = node.Name + " · 节点离线"
			}
			if !p.Remote || node.State != "online" {
				continue
			}
			var remote alertFacts
			conn := a.nodes.client(node.ID)
			child, cancel := context.WithTimeout(ctx, 12*time.Second)
			if conn == nil || nodeRequest(child, conn, "GET", "/api/v1/server/alerts/facts", &remote) != nil {
				issues[node.ID+"/collect"] = node.Name + " · 无法读取监控数据"
			} else {
				p.evaluate(issues, node.ID, node.Name, remote, now)
				if p.Sites {
					addSites(node.ID, node.Name, remote.Sites)
				}
			}
			cancel()
		}
	}
	for target, hosts := range sites {
		child, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := a.runTaskAction(child, taskAction{Kind: "url", Target: target})
		cancel()
		if err != nil {
			for id, name := range hosts {
				issues[id+"/url/"+target] = name + " · " + target + " · 访问异常，" + err.Error()
			}
		}
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err := a.updateAlerts(ctx, issues, notify); err != nil {
		return 0, err
	}
	return len(issues), nil
}

func (a *App) updateAlerts(ctx context.Context, issues map[string]string, notify bool) error {
	state, err := a.records(ctx, "SELECT key,message,notified FROM alert_state")
	if err != nil {
		return err
	}
	channels, err := preferences[notifyChannel](a, ctx, "channel")
	if err != nil {
		return err
	}
	previous := map[string]string{}
	notified := map[string]bool{}
	for _, item := range state {
		key := item["key"].(string)
		previous[key] = item["message"].(string)
		notified[key] = item["notified"] == int64(1)
	}
	canNotify := notify && slices.ContainsFunc(channels, func(c notifyChannel) bool { return c.Enabled })
	save := func(key, phase, message string, send bool) error {
		var results []string
		for _, c := range channels {
			if !send || !c.Enabled {
				continue
			}
			result := "已发送"
			if err := c.send(ctx, "LPanel · "+phase, message); err != nil {
				result = "发送失败，" + err.Error()
			}
			results = append(results, c.Name+" · "+result)
		}
		_, err := a.DB.ExecContext(ctx, `INSERT INTO alert_events(at,key,phase,message,delivery) VALUES(unixepoch(),?,?,?,?)`, key, phase, message, cmp.Or(strings.Join(results, "\n"), "仅记录"))
		return err
	}
	for key, message := range issues {
		// 关闭定时检查时，手动检查只记录状态。启用通知后仍应发送第一次告警。
		firstNotification := canNotify && !notified[key]
		if _, err := a.DB.ExecContext(ctx, `INSERT INTO alert_state(key,message,since,notified) VALUES(?,?,unixepoch(),?)
			ON CONFLICT(key) DO UPDATE SET message=excluded.message,notified=excluded.notified`, key, message, notified[key] || firstNotification); err != nil {
			return err
		}
		if previous[key] == "" || firstNotification {
			if err := save(key, "告警", message, firstNotification); err != nil {
				return err
			}
		}
	}
	for key, message := range previous {
		if _, ok := issues[key]; ok {
			continue
		}
		id, kind, _ := strings.Cut(key, "/")
		if kind != "offline" && kind != "collect" && (issues[id+"/offline"] != "" || issues[id+"/collect"] != "") {
			continue
		}
		if _, err := a.DB.ExecContext(ctx, "DELETE FROM alert_state WHERE key=?", key); err != nil {
			return err
		}
		if err := save(key, "恢复", "已恢复。原告警为 "+message, canNotify && notified[key]); err != nil {
			return err
		}
	}
	return nil
}
func (a *App) checkAlertsNow(w http.ResponseWriter, r *http.Request) {
	p, err := a.alertRules(r.Context())
	if err != nil {
		WriteError(w, 500, "alert_error", "读取告警设置失败")
		return
	}
	count, err := a.checkAlerts(r.Context(), p, p.Enabled)
	if err != nil {
		WriteError(w, 500, "alert_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]int{"count": count})
}
func (a *App) runAlerts(ctx context.Context) {
	tick := time.Tick(time.Minute)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
		p, err := a.alertRules(ctx)
		if err == nil && p.Enabled {
			_, err = a.checkAlerts(ctx, p, true)
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("检查告警失败：%v", err)
		}
	}
}
