package panel

import (
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitFleetJob(t *testing.T, hub *App, response []byte) []map[string]any {
	t.Helper()
	var payload struct {
		Job string `json:"job"`
	}
	if err := json.Unmarshal(response, &payload); err != nil || payload.Job == "" {
		t.Fatalf("未收到操作编号：%.300s", response)
	}
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		results, err := hub.records(t.Context(), `SELECT * FROM fleet_steps WHERE job=? ORDER BY rowid`, payload.Job)
		if err != nil {
			t.Fatal(err)
		}
		pending := len(results) == 0
		for _, row := range results {
			if row["status"] == "queued" || row["status"] == "running" {
				pending = true
			}
		}
		if !pending {
			return results
		}
	}
	t.Fatal("等待批量操作超时")
	return nil
}

func TestFleetTransferConfirmationAndProgress(t *testing.T) {
	hub, source, cookie, origin, id := linkedPanels(t)
	other, _ := testApp(t)
	target := linkTestAgent(t, hub, other, cookie, origin, "目标机")
	from, to := filepath.Join(source.Root, "源"), filepath.Join(other.Root, "目标")
	if err := os.WriteFile(from, []byte("新内容"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("旧内容"), 0600); err != nil {
		t.Fatal(err)
	}
	input := fleetRequest{Action: "transfer", Source: id, Targets: []string{target}, BatchSize: 1, Item: archiveSource{Kind: "file", Resource: from}, Options: restoreOptions{Path: to}}
	send := func(mode string) []byte {
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return call(hub, "POST", "/api/v1/fleet/"+mode, string(raw), cookie).Body.Bytes()
	}
	if p := string(send("preview")); !strings.Contains(p, "已有路径") || !strings.Contains(p, "目标机") {
		t.Fatalf("缺少目标文件冲突：%.500s", p)
	}
	if !strings.Contains(string(send("run")), "confirmation_required") {
		t.Fatal("没有确认服务器即可执行")
	}
	input.Confirmed = true
	if rows := waitFleetJob(t, hub, send("run")); rows[0]["status"] != "failed" || !strings.Contains(rows[0]["error"].(string), "确认覆盖") {
		t.Fatal(rows)
	}
	if got, _ := os.ReadFile(to); string(got) != "旧内容" {
		t.Fatal("未经覆盖确认改动了目标文件")
	}
	input.Options.Overwrite = true
	if rows := waitFleetJob(t, hub, send("run")); rows[0]["status"] != "success" {
		t.Fatal(rows)
	}
	for _, name := range []string{from, to} {
		if got, _ := os.ReadFile(name); string(got) != "新内容" {
			t.Fatal("迁移后源或目标数据不正确")
		}
	}
	input.Action, input.Content = "config", "配置内容"
	if rows := waitFleetJob(t, hub, send("run")); rows[0]["status"] != "success" {
		t.Fatal(rows)
	}
	if info, err := os.Stat(to); err != nil || info.Mode().Perm() != 0640 {
		t.Fatal("覆盖配置更改了旧权限")
	}
	if got, _ := os.ReadFile(to); string(got) != "配置内容" {
		t.Fatal("目标配置不正确")
	}
	if err := os.WriteFile(filepath.Join(source.Root, "失败标记"), []byte{}, 0600); err != nil {
		t.Fatal(err)
	}
	input = fleetRequest{Action: "task", Targets: []string{id, target, ""}, BatchSize: 2, Confirmed: true, Task: taskAction{Kind: "script", Target: "echo 已执行; test ! -f 失败标记"}}
	results := waitFleetJob(t, hub, send("run"))
	if len(results) == 0 || results[0]["actor"] == "" {
		t.Fatal("执行记录缺少发起账号")
	}
	audit := call(hub, "GET", "/api/v1/server/logs?source=operation&q=目标机", "", cookie)
	if audit.Code != 200 || !strings.Contains(audit.Body.String(), "批量运维 · 执行脚本") || strings.Contains(audit.Body.String(), "失败标记") {
		t.Fatalf("日志应能按目标检索且不含脚本正文：%.640s", audit.Body.String())
	}
	if len(results) != 3 || results[0]["status"] != "failed" || results[1]["status"] != "success" || results[2]["batch"] != int64(2) || results[2]["status"] != "success" {
		t.Fatal(results)
	}
	for _, row := range results {
		if row["log"] != "已执行\n" {
			t.Fatal("节点输出不完整", row)
		}
	}
}

func TestFleetUpgradeWaitsForPreviousBatch(t *testing.T) {
	hub, first, cookie, origin, id := linkedPanels(t)
	second, _ := testApp(t)
	next := linkTestAgent(t, hub, second, cookie, origin, "第二批")
	var finished atomic.Bool
	first.Mux.HandleFunc("POST agent/api/v1/system/updates/check", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, UpgradeState{Available: true, Latest: "v2"})
	})
	first.Mux.HandleFunc("POST agent/api/v1/system/updates/upgrade", func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 202, Operation{ID: "test", Status: "running"})
	})
	first.Mux.HandleFunc("GET agent/api/v1/operations/test", func(w http.ResponseWriter, r *http.Request) {
		finished.Store(true)
		WriteJSON(w, 200, Operation{ID: "test", Status: "success"})
	})
	second.Mux.HandleFunc("POST agent/api/v1/system/updates/check", func(w http.ResponseWriter, r *http.Request) {
		if !finished.Load() {
			WriteError(w, 400, "early", "第一批尚未完成")
			return
		}
		WriteJSON(w, 200, UpgradeState{Available: false})
	})
	input := fleetRequest{Action: "upgrade", BatchSize: 1, Confirmed: true, Targets: []string{id, next}}
	body, _ := json.Marshal(input)
	rows := waitFleetJob(t, hub, call(hub, "POST", "/api/v1/fleet/run", string(body), cookie).Body.Bytes())
	if !finished.Load() || len(rows) != 2 || rows[0]["status"] != "success" || rows[1]["status"] != "success" {
		t.Fatal(rows)
	}
}
