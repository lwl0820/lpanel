package panel

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTaskDueAndRunHistory(t *testing.T) {
	a, _ := testApp(t)
	cookie := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	w := call(a, "POST", "/api/v1/server/tasks", `{"name":"脚本","schedule":"5 3 * * *","enabled":true,"kind":"script","target":"echo 测试; exit 7"}`, cookie)
	var task scheduledTask
	if err := json.Unmarshal(w.Body.Bytes(), &task); err != nil || task.Next == 0 || task.Target == "" {
		t.Fatalf("创建任务失败：%v %s", err, w.Body)
	}
	now := time.Unix(task.Next, 0).In(serverNow().Location())
	if now.Hour() != 3 || now.Minute() != 5 {
		t.Fatal("未按服务器时区安排任务")
	}
	ctx := t.Context()
	id, run, err := a.startTask(ctx, task.ID, false, now)
	if err != nil {
		t.Fatal(err)
	}
	run(ctx)
	if _, _, err := a.startTask(ctx, task.ID, false, now); err == nil {
		t.Fatal("相同时间重复调度")
	}
	var status, output, detail string
	if err := a.DB.QueryRow("SELECT status,log,error FROM task_runs WHERE id=?", id).Scan(&status, &output, &detail); err != nil || status != "failed" || !strings.Contains(output, "测试") || !strings.Contains(detail, "7") {
		t.Fatalf("任务失败记录错误 %v %s %s %s", err, status, output, detail)
	}
	if w := call(a, "GET", "/api/v1/server/tasks", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"failed"`) {
		t.Fatal(w.Body)
	}
}

func TestAlertTransitionsAndServiceData(t *testing.T) {
	a, _ := testApp(t)
	ctx := t.Context()
	var deliveries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			data, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(data), "LPanel") {
				t.Errorf("通知缺少标题")
			}
			deliveries.Add(1)
			w.WriteHeader(204)
			return
		}
		w.WriteHeader(503)
	}))
	defer server.Close()
	if err := a.savePreference(ctx, "channel", "test", notifyChannel{ID: "test", Name: "测试", Kind: "webhook", URL: server.URL, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	p := alertPolicy{Enabled: true, URLs: server.URL}
	if n, err := a.checkAlerts(ctx, p, false); err != nil || n != 1 || deliveries.Load() != 0 {
		t.Fatalf("手动检查应只记录结果 %d %v", n, err)
	}
	for range 2 {
		if n, err := a.checkAlerts(ctx, p, true); err != nil || n != 1 {
			t.Fatalf("网站异常未发现 %d %v", n, err)
		}
	}
	if deliveries.Load() != 1 {
		t.Fatal("持续异常重复通知")
	}
	if err := a.updateAlerts(ctx, map[string]string{}, true); err != nil || deliveries.Load() != 2 {
		t.Fatal("恢复通知未发送")
	}
	if rows, err := a.records(ctx, "SELECT * FROM alert_events ORDER BY id"); err != nil || len(rows) != 3 || rows[0]["delivery"] != "仅记录" || rows[2]["phase"] != "恢复" {
		t.Fatal("告警事件丢失")
	}
	a.Command = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if args[0] == "list-units" {
			return []byte("a.service loaded failed failed 示例 服务\n"), nil
		}
		return []byte("a.service enabled enabled\nb.service disabled enabled\n"), nil
	}
	items, err := a.services(ctx, false)
	if err != nil || len(items) != 2 || items[0].Active != "failed" || items[0].Enabled != "enabled" || items[1].Active != "inactive" {
		t.Fatalf("服务状态合并错误 %v %v", items, err)
	}
}

func TestAlertThresholds(t *testing.T) {
	p := alertPolicy{Programs: true, CPU: 75, Memory: 90, Disk: 80, Traffic: 1, Expiry: 10}
	now := time.Now()
	facts := alertFacts{
		Summary: &monitorSummary{CPUPercent: new(75.0), MemoryUsedBytes: 9, MemoryTotalBytes: 10, RootDisk: &monitorDisk{UsedBytes: 4, TotalBytes: 5}},
		Month:   1 << 30, Programs: map[string]string{"主程序": "failed", "其他": "running"},
		Certificates: map[string]string{"a.test": now.AddDate(0, 0, 5).Format(time.RFC3339), "b.test": now.AddDate(0, 0, 15).Format(time.RFC3339)},
	}
	issues := map[string]string{}
	p.evaluate(issues, "local", "主机", facts, now)
	if len(issues) != 6 || issues["local/cert/a.test"] == "" || issues["local/program/主程序"] == "" {
		t.Fatalf("阈值判断不正确：%v", issues)
	}
}

// 在内存中验证 Telegram 请求，不连接外部机器人。
type notificationMock func(*http.Request) (*http.Response, error)

func (m notificationMock) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func TestAlertTelegramDelivery(t *testing.T) {
	c := notifyChannel{Kind: "telegram", Secret: "test:sample", Recipient: "123"}
	reply := `{"ok":true,"result":{"message_id":123}}`
	client := &http.Client{Transport: notificationMock(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.String() != "https://api.telegram.org/bottest:sample/sendMessage" {
			t.Fatal("机器人请求地址异常")
		}
		var content map[string]string
		if err := json.UnmarshalRead(r.Body, &content); err != nil || content["chat_id"] != "123" || content["text"] != "LPanel · 告警\n节点离线" {
			t.Fatal("消息字段不正确", content, err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})}
	if err := c.sendHTTP(t.Context(), client, "LPanel · 告警", "节点离线"); err != nil {
		t.Fatal(err)
	}
	reply = `{"ok":false,"description":"未找到收件人"}`
	if err := c.sendHTTP(t.Context(), client, "LPanel · 告警", "节点离线"); err == nil || err.Error() != "未找到收件人" {
		t.Fatal("未记录失败原因", err)
	}
}
