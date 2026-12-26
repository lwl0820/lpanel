package panel

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 空节点编号代表主面板所在服务器。数据库连接编号属于各自的目标节点。
type fleetRequest struct {
	Action      string            `json:"action"`
	Targets     []string          `json:"targets"`
	BatchSize   int               `json:"batch_size"`
	Confirmed   bool              `json:"confirmed"`
	Source      string            `json:"source"`
	Item        archiveSource     `json:"item"`
	Options     restoreOptions    `json:"options"`
	Connections map[string]string `json:"connections"`
	Task        taskAction        `json:"task"`
	Project     Project           `json:"project"`
	Content     string            `json:"content"`
}

type fleetTarget struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Batch int    `json:"batch"`
	Error string `json:"error"`
	restorePreview
}

func (a *App) registerFleet() error {
	_, err := a.DB.Exec(`CREATE TABLE IF NOT EXISTS fleet_steps(
		job TEXT NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL, label TEXT NOT NULL, node TEXT NOT NULL, name TEXT NOT NULL,
		batch INTEGER NOT NULL, status TEXT NOT NULL, progress INTEGER NOT NULL DEFAULT 0, message TEXT NOT NULL,
		log TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL, updated INTEGER NOT NULL,
		PRIMARY KEY(job,node))`)
	if err != nil {
		return err
	}
	for route, fn := range map[string]http.HandlerFunc{
		"POST /api/v1/fleet/preview":        a.fleetOperation,
		"POST /api/v1/fleet/run":            a.fleetOperation,
		"GET /api/v1/fleet/jobs":            a.fleetJobs,
		"POST /api/v1/server/tasks/execute": a.executeFleetTask,
	} {
		a.Mux.Handle(route, a.RequireAuth(fn))
	}
	return nil
}

func (a *App) fleetJobs(w http.ResponseWriter, r *http.Request) {
	items, err := a.records(r.Context(), `SELECT * FROM fleet_steps WHERE job IN (
		SELECT job FROM fleet_steps GROUP BY job ORDER BY max(rowid) DESC LIMIT 30
	) OR job IN (SELECT job FROM fleet_steps WHERE status IN ('running','queued')) ORDER BY rowid`)
	if err != nil {
		WriteError(w, 500, "fleet_error", "读取批量操作记录失败")
		return
	}
	WriteJSON(w, 200, items)
}

func (a *App) executeFleetTask(w http.ResponseWriter, r *http.Request) {
	var action taskAction
	if !ReadJSON(w, r, &action) {
		return
	}
	out, err := a.runTaskAction(r.Context(), action)
	message := ""
	if err != nil {
		message = err.Error()
	}
	WriteJSON(w, 200, map[string]string{"log": out, "error": message})
}

func (input *fleetRequest) targetOptions(id string) restoreOptions {
	opts := input.Options
	if value := input.Connections[id]; value != "" {
		opts.Connection = value
	}
	return opts
}

func (input *fleetRequest) validate() (string, error) {
	if len(input.Targets) == 0 || input.BatchSize < 1 {
		return "", errors.New("请选择目标服务器和每批台数")
	}
	seen := make(map[string]bool)
	for _, id := range input.Targets {
		if seen[id] {
			return "", errors.New("请勿重复选择同一服务器")
		}
		seen[id] = true
		switch input.Action {
		case "upgrade":
			if id == "" {
				return "", errors.New("请在面板设置中单独升级主面板")
			}
		case "transfer":
			if input.Source == id && input.Item.Kind != "backup" && !(input.Item.Kind == "file" && input.Options.Path != "" && filepath.Clean(input.Item.Resource) != filepath.Clean(input.Options.Path)) {
				return "", errors.New("请选择与来源不同的目标服务器或文件路径")
			}
		}
	}
	input.Options.KeepMode = false
	switch input.Action {
	case "transfer":
		if input.Item.Kind == "backup" {
			return "恢复备份", nil
		}
		return "复制资源", nil
	case "deploy":
		name := strings.TrimSpace(input.Project.Name)
		if !validProjectDirectoryName(name) || len(name) > 100 || strings.TrimSpace(input.Project.Compose) == "" {
			return "", errors.New("请检查项目名称和 Compose 配置")
		}
		input.Project = Project{ID: newProjectID(), Name: name, Directory: name, Compose: input.Project.Compose, Environment: input.Project.Environment}
		input.Options.Deploy = true
		return "部署 " + name, nil
	case "upload", "config":
		input.Options.KeepMode = true
		dest := input.Options.Path
		if !filepath.IsAbs(dest) || filepath.Base(dest) == "." || filepath.Clean(dest) == "/" || strings.HasSuffix(dest, "/") {
			return "", errors.New("请填写包含文件名的目标绝对路径")
		}
		if input.Action == "config" {
			return "写入配置 " + filepath.Base(dest), nil
		}
		return "上传 " + filepath.Base(dest), nil
	case "task":
		if err := input.Task.validate(); err != nil {
			return "", err
		}
		return map[string]string{"script": "执行脚本", "service": "重启服务", "cleanup": "清理日志", "url": "访问网址", "backup": "执行备份"}[input.Task.Kind], nil
	case "upgrade":
		return "升级节点面板", nil
	}
	return "", errors.New("请选择操作")
}

func (input *fleetRequest) newManifest() archiveManifest {
	m := archiveManifest{Version: 1, Created: time.Now().Unix(), Kind: "file", Name: filepath.Base(input.Options.Path)}
	if input.Action == "deploy" {
		m.Kind, m.Name, m.Project = "project", input.Project.Name, &input.Project
	}
	m.Parts = []archivePart{{Kind: m.Kind, Name: m.Name, Directory: m.Kind == "project"}}
	return m
}

func (a *App) fleetTargets(ctx context.Context, input *fleetRequest) ([]fleetTarget, error) {
	nodes, err := a.panelNodes(ctx)
	if err != nil {
		return nil, err
	}
	available := map[string]nodeInfo{"": {Name: "主面板", State: "online"}}
	for _, n := range nodes {
		available[n.ID] = n
	}
	targets := make([]fleetTarget, len(input.Targets))
	for i, id := range input.Targets {
		node, ok := available[id]
		if !ok {
			return nil, errors.New("目标节点不存在，请重新选择")
		}
		targets[i] = fleetTarget{ID: id, Name: node.Name, Batch: i/input.BatchSize + 1}
		if node.State != "online" {
			targets[i].Error = "节点未连接"
		}
	}
	return targets, nil
}

func (a *App) previewFleet(ctx context.Context, input *fleetRequest, targets []fleetTarget, label string) error {
	var manifest archiveManifest
	var err error
	switch input.Action {
	case "task", "upgrade":
		if input.Action == "task" && input.Task.Kind == "service" {
			label += " " + input.Task.Target
		}
		if input.Action == "task" && input.Task.Kind == "cleanup" {
			label += fmt.Sprintf("，保留 %d 天", input.Task.Days)
		}
		for i := range targets {
			targets[i].Impact = []string{label}
			targets[i].Conflicts = []string{}
		}
		return nil
	case "transfer":
		manifest, err = a.sourceManifest(ctx, input.Source, input.Item)
		if err != nil {
			return err
		}
	default:
		manifest = input.newManifest()
	}
	manifest = manifest.preview()
	var group sync.WaitGroup
	for i := range targets {
		t := &targets[i]
		if t.Error != "" {
			continue
		}
		group.Go(func() {
			check := archiveCheck{Manifest: manifest, Options: input.targetOptions(t.ID)}
			var e error
			if t.ID == "" {
				t.restorePreview, e = a.planRestore(ctx, manifest, check.Options)
			} else {
				e = a.agentJSON(ctx, t.ID, "/server/backups/preview", check, &t.restorePreview)
			}
			if e != nil {
				t.Error = e.Error()
			}
		})
	}
	group.Wait()
	return nil
}

func (a *App) fleetOperation(w http.ResponseWriter, r *http.Request) {
	var input fleetRequest
	var file io.Reader
	run := r.URL.Path == "/api/v1/fleet/run"
	if run && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		multi, err := r.MultipartReader()
		if err != nil {
			WriteError(w, 400, "invalid_upload", "上传表单无效")
			return
		}
		meta, err := multi.NextPart()
		if err != nil || meta.FormName() != "details" || json.UnmarshalRead(io.LimitReader(meta, 2<<20), &input) != nil || input.Action != "upload" {
			WriteError(w, 400, "invalid_upload", "请填写上传信息")
			return
		}
		part, err := multi.NextPart()
		if err != nil || part.FormName() != "file" {
			WriteError(w, 400, "invalid_upload", "请选择文件")
			return
		}
		file = part
	} else if !ReadJSON(w, r, &input) {
		return
	}
	label, err := input.validate()
	if err != nil {
		WriteError(w, 400, "invalid_batch", err.Error())
		return
	}
	targets, err := a.fleetTargets(r.Context(), &input)
	if err != nil {
		WriteError(w, 400, "invalid_batch", err.Error())
		return
	}
	if !run {
		if err := a.previewFleet(r.Context(), &input, targets, label); err != nil {
			WriteError(w, 400, "preview_error", err.Error())
			return
		}
		WriteJSON(w, 200, map[string]any{"label": label, "targets": targets})
		return
	}
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Name
	}
	operationTitle(w, "批量运维 · "+label+" · "+strings.Join(names, "、"))
	if !input.Confirmed {
		WriteError(w, 400, "confirmation_required", "请核对操作及目标服务器后确认")
		return
	}
	job := rand.Text()
	var temp string
	switch input.Action {
	case "config", "upload", "deploy":
		if input.Action == "upload" && file == nil {
			WriteError(w, 400, "invalid_upload", "请选择文件")
			return
		}
		if input.Action == "config" {
			file = strings.NewReader(input.Content)
		}
		temp, err = os.MkdirTemp(filepath.Join(a.Root, ".tmp"), "fleet-")
		if err == nil {
			if input.Action == "deploy" {
				err = a.writeProjectFiles(input.Project, filepath.Join(temp, "source"))
			} else {
				err = copyArchive(filepath.Join(temp, "source"), file)
			}
		}
		if err != nil {
			if temp != "" {
				_ = os.RemoveAll(temp)
			}
			WriteError(w, 400, "upload_failed", err.Error())
			return
		}
	}
	if err := a.createFleetJob(r.Context(), job, currentAccount(r).Username, label, input.Action, targets); err != nil {
		if temp != "" {
			_ = os.RemoveAll(temp)
		}
		WriteError(w, 500, "fleet_error", "无法创建批量操作")
		return
	}
	go a.runFleetJob(job, input, targets, temp)
	WriteJSON(w, 202, map[string]string{"job": job})
}

func (a *App) createFleetJob(ctx context.Context, job, actor, label, action string, targets []fleetTarget) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range targets {
		_, err = tx.ExecContext(ctx, `INSERT INTO fleet_steps(job,actor,action,label,node,name,batch,status,message,created,updated)
			VALUES(?,?,?,?,?,?,?,'queued','等待执行',unixepoch(),unixepoch())`, job, actor, action, label, t.ID, t.Name, t.Batch)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
