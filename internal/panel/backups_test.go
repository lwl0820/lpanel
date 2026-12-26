package panel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestWebsiteBackupConflictAndRestore(t *testing.T) {
	src, dst := domainApp(t), domainApp(t)
	ctx := t.Context()
	created, err := src.createSite(ctx, siteCreateInput{Identifier: "官网", SPA: true, Hostnames: []string{"site.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	from := filepath.Join(created.Directory, "首页.html")
	if err := os.WriteFile(from, []byte("源站内容"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("首页.html", filepath.Join(created.Directory, "index.html")); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(t.TempDir(), "site.zip")
	if err := src.buildArchive(ctx, archiveSource{Kind: "site", Resource: created.ID}, snapshot); err != nil {
		t.Fatal(err)
	}
	m, err := readManifest(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := dst.planRestore(ctx, m, restoreOptions{})
	if err != nil || len(preview.Conflicts) > 0 || len(preview.Impact) < 2 {
		t.Fatalf("空目标的预检失败 %+v %v", preview, err)
	}
	to := filepath.Join(dst.Root, "sites", "官网", "首页.html")
	if _, err := os.Stat(to); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("预检时写入了文件")
	}
	if _, err := dst.restoreArchive(ctx, snapshot, restoreOptions{}); err != nil {
		t.Fatal(err)
	}
	bindings, err := dst.ListBindings(ctx)
	if err != nil || len(bindings) != 1 || bindings[0].Directory != filepath.Dir(to) || bindings[0].Domain != "site.example.com" {
		t.Fatal("目标绑定未更新", bindings, err)
	}
	if stat, err := os.Stat(to); err != nil || stat.Mode().Perm() != 0640 {
		t.Fatal("文件权限与源站不符")
	}
	if err := os.WriteFile(to, []byte("目标新内容"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.restoreArchive(ctx, snapshot, restoreOptions{}); err == nil {
		t.Fatal("未确认即可覆盖")
	}
	if v, _ := os.ReadFile(to); string(v) != "目标新内容" {
		t.Fatal("冲突检查改动了现有文件")
	}
	if _, err := dst.restoreArchive(ctx, snapshot, restoreOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{from, to, filepath.Join(filepath.Dir(to), "index.html")} {
		if v, _ := os.ReadFile(path); string(v) != "源站内容" {
			t.Fatal("迁移后文件不正确", path)
		}
	}
}

func TestSettingsBackupKeepsDestinationIdentity(t *testing.T) {
	src, _ := testApp(t)
	dst, _ := testApp(t)
	ctx := t.Context()
	if err := dst.ChangeAdministratorUsername(ctx, "保留此人"); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.DB.Exec(`INSERT INTO agent_connection VALUES(1,'https://hub.example','目标凭据'); UPDATE security SET allowlist='192.0.2.1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := src.DB.Exec(`INSERT INTO tasks VALUES('task1','读取时间','0 1 * * *',1,0,'script','date',7);INSERT INTO agent_connection VALUES(1,'https://other.example','来源凭据')`); err != nil {
		t.Fatal(err)
	}
	if err := src.savePreference(ctx, "database", "one", databaseServer{ID: "one", Name: "测试数据库", Password: "测试口令"}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "panel.zip")
	if err := src.buildArchive(ctx, archiveSource{Kind: "panel"}, file); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.restoreArchive(ctx, file, restoreOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	var username, token, list, task string
	if err := dst.DB.QueryRow("SELECT username,token,allowlist,name FROM administrators,agent_connection,security,tasks").Scan(&username, &token, &list, &task); err != nil {
		t.Fatal(err)
	}
	if username != "保留此人" || token != "目标凭据" || list != "192.0.2.1" || task != "读取时间" {
		t.Fatal("面板恢复影响了目标身份或缺少任务")
	}
	var server databaseServer
	if dst.preference(ctx, "database", "one", &server) != nil || server.Password != "测试口令" {
		t.Fatal("业务配置未恢复")
	}
}

func TestBackupThroughAgentAndRetention(t *testing.T) {
	hub, agent, _, _, id := linkedPanels(t)
	ctx := t.Context()
	from := filepath.Join(agent.Root, "源文件")
	if err := os.WriteFile(from, []byte("跨机内容"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := hub.savePreference(ctx, "storage", "dest", backupStorage{ID: "dest", Kind: "node", Node: id}); err != nil {
		t.Fatal(err)
	}
	p := backupPlan{ID: "plan", Name: "文件", Source: id, Storage: "dest", Keep: 1, archiveSource: archiveSource{Kind: "file", Resource: from}}
	if err := hub.savePreference(ctx, "plan", p.ID, p); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := hub.runTaskAction(ctx, taskAction{Kind: "backup", Target: p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	records, err := preferences[backupRecord](hub, ctx, "archive")
	if err != nil || len(records) != 1 || records[0].Size == 0 {
		t.Fatal("保留份数或大小不正确", records, err)
	}
	remote, err := preferences[backupRecord](agent, ctx, "archive")
	if err != nil || len(remote) != 1 || remote[0].ID != records[0].ID {
		t.Fatal("远端备份未登记或轮换", remote, err)
	}
	to := filepath.Join(hub.Root, "恢复文件")
	err = hub.withArchive(ctx, "", archiveSource{Kind: "backup", Resource: records[0].ID}, func(file string, m archiveManifest) error {
		_, err := hub.restoreArchive(ctx, file, restoreOptions{Path: to})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(to); string(got) != "跨机内容" {
		t.Fatal("远程恢复文件不一致")
	}
}

func TestBackupWebDAV(t *testing.T) {
	a, _ := testApp(t)
	var mu sync.Mutex
	var content []byte
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		user, password, _ := r.BasicAuth()
		if user != "qa" || password != "pass" || r.URL.Path != "/存储/2026/key.zip" {
			w.WriteHeader(401)
			return
		}
		switch r.Method {
		case "PUT":
			content, _ = io.ReadAll(r.Body)
			w.WriteHeader(201)
		case "GET":
			_, _ = w.Write(content)
		case "DELETE":
			content = nil
			w.WriteHeader(204)
		}
	}))
	defer endpoint.Close()
	ctx := t.Context()
	if err := a.savePreference(ctx, "storage", "webdav", backupStorage{Kind: "webdav", Endpoint: endpoint.URL + "/存储", Prefix: "2026", User: "qa", Secret: "pass"}); err != nil {
		t.Fatal(err)
	}
	from, to := filepath.Join(t.TempDir(), "from"), filepath.Join(t.TempDir(), "to")
	if err := os.WriteFile(from, []byte("内容"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ method, path string }{{"PUT", from}, {"GET", to}, {"DELETE", ""}} {
		if err := a.storageTransfer(ctx, step.method, "webdav", "key", step.path); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(to); string(got) != "内容" {
		t.Fatal("WebDAV 取回内容不一致")
	}
}

func TestProjectBackupResumesOnlyPausedContainers(t *testing.T) {
	a, _ := testApp(t)
	ctx := t.Context()
	p := Project{ID: "fixture", Name: "demo", Directory: a.projectDirectory("demo"), Compose: "services:\n  web:\n    image: demo\n"}
	if err := a.storeProject(ctx, &p); err != nil {
		t.Fatal(err)
	}
	if err := a.writeProjectFiles(p, p.Directory); err != nil {
		t.Fatal(err)
	}
	var actions []string
	a.Command = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "compose" {
			return []byte(`[{"ID":"first","State":"running"},{"ID":"off","State":"exited"},{"ID":"next","State":"running"}]`), nil
		}
		actions = append(actions, args[0]+":"+args[len(args)-1])
		if args[0] == "pause" && args[len(args)-1] == "next" {
			return nil, errors.New("不能暂停")
		}
		return nil, nil
	}
	if err := a.buildArchive(ctx, archiveSource{Kind: "project", Resource: p.ID, Pause: true}, filepath.Join(t.TempDir(), "p.zip")); err == nil {
		t.Fatal("未报告暂停失败")
	}
	if strings.Join(actions, ",") != "pause:first,pause:next,unpause:first" {
		t.Fatalf("容器恢复错误：%v", actions)
	}
}

func TestSettingsPreviewMatchesFilesAndDestinationIDs(t *testing.T) {
	src, dst := domainApp(t), domainApp(t)
	ctx := t.Context()
	site, err := src.createSite(ctx, siteCreateInput{Identifier: "同名", Hostnames: []string{"settings.test"}})
	if err != nil {
		t.Fatal(err)
	}
	target, err := dst.createSite(ctx, siteCreateInput{Identifier: "同名", Hostnames: []string{"settings.test"}})
	if err != nil {
		t.Fatal(err)
	}
	p := Project{ID: "source-project", Name: "服务", Directory: src.projectDirectory("服务"), Compose: "services:\n  demo:\n    image: demo", Environment: "API_KEY=仅供测试"}
	if err := src.storeProject(ctx, &p); err != nil {
		t.Fatal(err)
	}
	p.Environment = "API_KEY=在文件管理器更新"
	if err := src.writeProjectFiles(p, p.Directory); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dst.projectDirectory("服务"), ".env")
	if err := os.MkdirAll(filepath.Dir(existing), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("写入前"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := src.savePreference(ctx, "plan", "website", backupPlan{ID: "website", Name: "日备份", archiveSource: archiveSource{Kind: "site", Resource: site.ID}}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "settings.zip")
	if err := src.buildArchive(ctx, archiveSource{Kind: "panel"}, file); err != nil {
		t.Fatal(err)
	}
	m, err := readManifest(file)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(m)
	if err != nil || strings.Contains(string(wire), "API_KEY") {
		t.Fatal("预检传递了完整环境变量", err)
	}
	preview, err := dst.planRestore(ctx, m, restoreOptions{})
	if err != nil || !strings.Contains(strings.Join(preview.Conflicts, "|"), existing) {
		t.Fatal("遗漏已存在的文件", preview, err)
	}
	if _, err := dst.restoreArchive(ctx, file, restoreOptions{}); err == nil {
		t.Fatal("未确认即允许覆盖")
	}
	if before, _ := os.ReadFile(existing); string(before) != "写入前" {
		t.Fatal("预检改写了配置")
	}
	if _, err := dst.restoreArchive(ctx, file, restoreOptions{Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(existing); string(after) != p.Environment {
		t.Fatal("确认后未恢复环境变量")
	}
	bindings, err := dst.ListBindings(ctx)
	if err != nil || len(bindings) != 1 || bindings[0].ResourceID != target.ID || bindings[0].Directory != target.Directory {
		t.Fatalf("目标网站与绑定不对应：%v %v", bindings, err)
	}
	var saved backupPlan
	if err := dst.preference(ctx, "plan", "website", &saved); err != nil || saved.Resource != target.ID {
		t.Fatal("备份计划未指向目标网站", err)
	}
}

func TestProgramBackupUpdatesSupervisorFlags(t *testing.T) {
	src, _ := testApp(t)
	dst, root := testApp(t)
	ctx := t.Context()
	dst.programSupervisorDir = filepath.Join(root, "supervisor")
	if err := os.Mkdir(dst.programSupervisorDir, 0700); err != nil {
		t.Fatal(err)
	}
	user, err := defaultProgramUser()
	if err != nil {
		t.Fatal(err)
	}
	source := Program{Name: "程序", Entry: "run", RunUser: user, Autorestart: true}
	target := Program{Name: "程序", Entry: "run", RunUser: user, Autostart: true}
	for app, program := range map[*App]*Program{src: &source, dst: &target} {
		if _, err := app.addProgram(ctx, program, ""); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(program.Directory, program.Entry), []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"program", "panel"} {
		if _, err := dst.writeProgramConfig(target); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), kind+".zip")
		if err := src.buildArchive(ctx, archiveSource{Kind: kind, Resource: source.ID}, file); err != nil {
			t.Fatal(err)
		}
		if _, err := dst.restoreArchive(ctx, file, restoreOptions{Overwrite: true}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(dst.programSupervisorPath(target.ID))
		if err != nil || !strings.Contains(string(data), "autostart=false\nautorestart=true") {
			t.Fatalf("%s 恢复后开机策略没有同步到目标程序：%s %v", kind, data, err)
		}
	}
}
