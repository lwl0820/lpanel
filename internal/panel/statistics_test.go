package panel

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrafficCountersAtMonthAndBoot(t *testing.T) {
	a, _ := testApp(t)
	now := time.Date(2026, 12, 31, 23, 59, 50, 0, time.UTC)
	add := func(boot string, rx, tx int) {
		t.Helper()
		raw := fmt.Sprintf(" eth0: %d 0 0 0 0 0 0 0 %d 0\n veth123: 99 0 0 0 0 0 0 0 99\n", rx, tx)
		if err := a.recordTraffic(t.Context(), now, boot, raw); err != nil {
			t.Fatal(err)
		}
		now = now.Add(5 * time.Second)
	}
	add("a", 1000, 900)
	add("a", 1050, 920)
	add("a", 1100, 5)
	v, err := a.trafficUsage(t.Context(), now, "")
	if err != nil || v.Month != 55 || v.TotalRx != 100 || v.TotalTx != 25 || v.Down != 10 || v.Up != 1 {
		t.Fatalf("跨月或重置时统计错误 %+v %v", v, err)
	}
	add("b", 100, 100)
	v, err = a.trafficUsage(t.Context(), now, "eth0")
	if err != nil || v.Month != 255 || v.Down != 0 || v.Up != 0 {
		t.Fatalf("重启统计错误 %+v %v", v, err)
	}
}

func TestWebStatisticsCursorAndRotation(t *testing.T) {
	a, _ := testApp(t)
	now := serverNow()
	entry := fmt.Sprintf(`{"at":%d,"host":"a.test","ip":"192.0.2.1","path":"/文章","status":404,"bytes":1024}`, now.Unix())
	record := func() {
		t.Helper()
		if err := a.recordWebStats(t.Context(), now.Location()); err != nil {
			t.Fatal(err)
		}
	}
	path := a.webLogPath()
	if err := os.WriteFile(path, []byte(entry+"\n"+entry[:12]), 0600); err != nil {
		t.Fatal(err)
	}
	record()
	record()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteString(entry[12:] + "\n"); err != nil {
		t.Fatal(err)
	}
	record()
	if _, err := file.WriteString(entry + "\n"); err != nil {
		t.Fatal(err)
	}
	file.Close()
	if err := os.Rename(path, path+"-20261226"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(entry, "404", "200", 1)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	record()
	record()
	cookie := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	w := call(a, "GET", "/api/v1/server/statistics?host=a.test&days=7", "", cookie)
	var stats struct {
		Hits     int `json:"hits"`
		Visitors int `json:"visitors"`
		Errors   int `json:"errors"`
		Bytes    int `json:"bytes"`
	}
	if json.Unmarshal(w.Body.Bytes(), &stats) != nil || stats.Hits != 4 || stats.Errors != 3 || stats.Bytes != 4096 || stats.Visitors != 1 {
		t.Fatal(w.Body)
	}
}

func TestWebStatisticsRetention(t *testing.T) {
	a, _ := testApp(t)
	// 工作进程收到重新打开信号后需要能进入日志目录，不能为此放开 data。
	for path, mode := range map[string]os.FileMode{
		filepath.Join(a.Root, "data"): 0700,
		filepath.Dir(a.webLogPath()):  0711,
		a.webLogPath():                0640,
	} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Fatalf("%s 权限应为 %o：%v，%v", path, mode, info, err)
		}
	}
	a.logrotateFile = filepath.Join(a.Root, "logrotate.d", "lpanel")
	cookie := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil).Result().Cookies()[0]
	const path = "/api/v1/server/statistics"
	if w := call(a, "GET", path, "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"retention_days":7`) {
		t.Fatal(w.Body)
	}
	if w := call(a, "PUT", path+"/retention", `{"days":21}`, cookie); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := call(a, "PUT", path+"/retention", `{"days":0}`, cookie); w.Code != 400 {
		t.Fatalf("不能设置为 0 天：%d", w.Code)
	}
	if w := call(a, "GET", path, "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"retention_days":21`) {
		t.Fatal(w.Body)
	}
	rule, err := os.ReadFile(a.logrotateFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{managedNginxHeader, a.webLogPath(), "daily", "rotate 21\n", "maxage 21\n", "delaycompress", "nginx -s reopen"} {
		if !strings.Contains(string(rule), part) {
			t.Fatalf("轮换规则缺少 %q：%s", part, rule)
		}
	}
}
