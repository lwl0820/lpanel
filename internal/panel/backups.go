package panel

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type archiveSource struct {
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
	Database string `json:"database"`
	Pause    bool   `json:"pause"`
}
type backupPlan struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Source  string `json:"source"`
	Storage string `json:"storage"`
	Keep    int    `json:"keep"`
	archiveSource
}
type backupRecord struct {
	ID         string `json:"id"`
	Plan       string `json:"plan"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Source     string `json:"source"`
	Storage    string `json:"storage"`
	Created    int64  `json:"created"`
	Size       int64  `json:"size"`
	Engine     string `json:"engine,omitempty"`
	Database   string `json:"database,omitempty"`
	Connection string `json:"connection,omitempty"`
}

func (a *App) registerBackups() {
	for route, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/server/backups":                 a.listBackups,
		"GET /api/v1/server/backups/options":         a.backupOptions,
		"POST /api/v1/server/backups/storage":        a.saveStorage,
		"PUT /api/v1/server/backups/storage/{id}":    a.saveStorage,
		"DELETE /api/v1/server/backups/storage/{id}": a.deletePreference("storage"),
		"POST /api/v1/server/backups/plans":          a.saveBackupPlan,
		"PUT /api/v1/server/backups/plans/{id}":      a.saveBackupPlan,
		"DELETE /api/v1/server/backups/plans/{id}":   a.deletePreference("plan"),
		"POST /api/v1/server/backups/plans/{id}/run": a.startBackup,
		"GET /api/v1/server/backups/archive/{id}":    a.downloadBackup,
		"DELETE /api/v1/server/backups/archive/{id}": a.deleteBackup,
		"POST /api/v1/server/backups/import":         a.uploadBackup,
		"GET /api/v1/server/backups/store/{id}":      a.nodeStorage,
		"PUT /api/v1/server/backups/store/{id}":      a.nodeStorage,
		"DELETE /api/v1/server/backups/store/{id}":   a.nodeStorage,
		"POST /api/v1/server/backups/describe":       a.describeSource,
		"POST /api/v1/server/backups/export":         a.sendSource,
		"POST /api/v1/server/backups/preview":        a.previewArchive,
		"POST /api/v1/server/backups/apply":          a.applyArchive,
	} {
		a.Mux.Handle(route, a.RequireAuth(fn))
	}
}
func (a *App) listBackups(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	plans, e1 := preferences[backupPlan](a, ctx, "plan")
	storage, e2 := preferences[backupStorage](a, ctx, "storage")
	records, e3 := preferences[backupRecord](a, ctx, "archive")
	recent, e4 := a.records(ctx, `SELECT id,kind,status,created_at,updated_at,log,error FROM operations WHERE kind LIKE 'backup:%' ORDER BY rowid DESC LIMIT 30`)
	if err := errors.Join(e1, e2, e3, e4); err != nil {
		WriteError(w, 500, "backup_error", err.Error())
		return
	}
	for i := range storage {
		storage[i].Secret = ""
	}
	WriteJSON(w, 200, map[string]any{"plans": plans, "storage": storage, "records": records, "recent": recent})
}

func (a *App) backupOptions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	options := map[string]any{}
	for _, table := range []string{"sites", "projects", "programs"} {
		items, err := a.records(ctx, "SELECT id,name FROM "+table+" ORDER BY name")
		if err != nil {
			WriteError(w, 500, "backup_error", "读取资源列表失败")
			return
		}
		options[table] = items
	}
	servers, err := preferences[databaseServer](a, ctx, "database")
	if err != nil {
		WriteError(w, 500, "backup_error", "读取数据库失败")
		return
	}
	for i := range servers {
		servers[i].Password = ""
	}
	options["databases"] = servers
	volumes, err := a.Command(ctx, "docker", "volume", "ls", "--format", "{{.Name}}")
	options["volumes"] = []string{}
	if err == nil {
		options["volumes"] = strings.Fields(string(volumes))
	} else {
		options["volume_error"] = err.Error()
	}
	archives, err := preferences[backupRecord](a, ctx, "archive")
	if err != nil {
		WriteError(w, 500, "backup_error", "读取备份失败")
		return
	}
	options["archives"] = archives
	WriteJSON(w, 200, options)
}

func (a *App) saveBackupPlan(w http.ResponseWriter, r *http.Request) {
	var p backupPlan
	if !ReadJSON(w, r, &p) {
		return
	}
	p.ID = cmp.Or(r.PathValue("id"), rand.Text())
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || p.Keep < 0 || !slices.Contains([]string{"site", "project", "program", "volume", "database", "panel", "file"}, p.Kind) || p.Kind != "panel" && p.Resource == "" || p.Kind == "database" && p.Database == "" {
		WriteError(w, 400, "invalid_plan", "请检查计划名称、备份对象和保留份数")
		return
	}
	if err := a.savePreference(r.Context(), "plan", p.ID, p); err != nil {
		WriteError(w, 500, "backup_error", "保存备份计划失败")
		return
	}
	WriteJSON(w, 200, p)
}

func (a *App) startBackup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	op, err := a.StartOperation("backup:"+id, func(ctx context.Context) (string, error) { return a.runBackupPlan(ctx, id) })
	if err != nil {
		WriteError(w, 500, "backup_error", "无法启动备份")
		return
	}
	WriteJSON(w, 202, op)
}

func (a *App) withArchive(ctx context.Context, source string, spec archiveSource, consume func(string, archiveManifest) error) error {
	dir, err := os.MkdirTemp(filepath.Join(a.Root, ".tmp"), "backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "data.zip")
	switch {
	case source != "":
		raw, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		resp, err := a.agentHTTP(ctx, source, "POST", "/server/backups/export", strings.NewReader(string(raw)))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if err := copyArchive(file, resp.Body); err != nil {
			return err
		}
	case spec.Kind == "backup":
		var record backupRecord
		if err := a.preference(ctx, "archive", spec.Resource, &record); err != nil {
			return errors.New("备份记录不存在")
		}
		if err := a.storageTransfer(ctx, "GET", record.Storage, record.ID, file); err != nil {
			return err
		}
	default:
		if err := a.buildArchive(ctx, spec, file); err != nil {
			return err
		}
	}
	m, err := readManifest(file)
	if err != nil {
		return err
	}
	return consume(file, m)
}
func copyArchive(path string, src io.Reader) error {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, src)
	return errors.Join(err, out.Close())
}

func (a *App) keepArchive(ctx context.Context, id, file string, m archiveManifest, plan backupPlan) error {
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	record := backupRecord{ID: id, Plan: plan.ID, Name: cmp.Or(plan.Name, m.Name), Kind: m.Kind, Source: plan.Source, Storage: plan.Storage, Created: time.Now().Unix(), Size: info.Size(), Engine: m.Engine, Database: m.Database, Connection: m.Connection}
	if err := a.storageTransfer(ctx, "PUT", record.Storage, id, file); err != nil {
		return err
	}
	return a.savePreference(ctx, "archive", id, record)
}
func (a *App) runBackupPlan(ctx context.Context, id string) (string, error) {
	var plan backupPlan
	if err := a.preference(ctx, "plan", id, &plan); err != nil {
		return "", errors.New("找不到备份计划")
	}
	err := a.withArchive(ctx, plan.Source, plan.archiveSource, func(file string, m archiveManifest) error {
		return a.keepArchive(ctx, rand.Text(), file, m, plan)
	})
	if err != nil {
		return plan.Name, err
	}
	message := plan.Name + " 备份完成"
	if plan.Keep > 0 {
		records, err := preferences[backupRecord](a, ctx, "archive")
		if err != nil {
			return message, err
		}
		var count int
		for _, record := range records {
			if record.Plan != id {
				continue
			}
			count++
			if count > plan.Keep {
				if err := a.removeArchive(ctx, record.ID); err != nil {
					return message, fmt.Errorf("移除旧备份失败：%w", err)
				}
			}
		}
	}
	return message, nil
}

func (a *App) receiveArchive(ctx context.Context, id string, src io.Reader) error {
	dir, err := os.MkdirTemp(filepath.Join(a.Root, ".tmp"), "receive-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "data.zip")
	if err := copyArchive(file, src); err != nil {
		return err
	}
	m, err := readManifest(file)
	if err != nil {
		return err
	}
	return a.keepArchive(ctx, id, file, m, backupPlan{})
}
func (a *App) uploadBackup(w http.ResponseWriter, r *http.Request) {
	id := rand.Text()
	if err := a.receiveArchive(r.Context(), id, r.Body); err != nil {
		WriteError(w, 400, "invalid_backup", err.Error())
		return
	}
	WriteJSON(w, 201, map[string]string{"id": id})
}

func (a *App) removeArchive(ctx context.Context, id string) error {
	var record backupRecord
	if err := a.preference(ctx, "archive", id, &record); err != nil {
		return errors.New("备份不存在")
	}
	if err := a.storageTransfer(ctx, "DELETE", record.Storage, id, ""); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, err := a.DB.ExecContext(ctx, "DELETE FROM preferences WHERE kind='archive' AND id=?", id)
	return err
}
func (a *App) deleteBackup(w http.ResponseWriter, r *http.Request) {
	if err := a.removeArchive(r.Context(), r.PathValue("id")); err != nil {
		WriteError(w, 500, "backup_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]bool{"ok": true})
}
func (a *App) downloadBackup(w http.ResponseWriter, r *http.Request) {
	a.serveArchive(w, r, archiveSource{Kind: "backup", Resource: r.PathValue("id")})
}
func (a *App) sendSource(w http.ResponseWriter, r *http.Request) {
	var spec archiveSource
	if !ReadJSON(w, r, &spec) {
		return
	}
	a.serveArchive(w, r, spec)
}
func (a *App) serveArchive(w http.ResponseWriter, r *http.Request, spec archiveSource) {
	err := a.withArchive(r.Context(), "", spec, func(file string, m archiveManifest) error {
		name := strings.ReplaceAll(m.Name, "/", "_") + "-" + time.Unix(m.Created, 0).Format("20060102-150405") + ".zip"
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		http.ServeFile(w, r, file)
		return nil
	})
	if err != nil {
		WriteError(w, 400, "backup_error", err.Error())
	}
}
func (a *App) sourceManifest(ctx context.Context, source string, spec archiveSource) (archiveManifest, error) {
	var m archiveManifest
	if source != "" {
		err := a.agentJSON(ctx, source, "/server/backups/describe", spec, &m)
		return m, err
	}
	if spec.Kind == "backup" {
		err := a.withArchive(ctx, "", spec, func(_ string, manifest archiveManifest) error { m = manifest; return nil })
		return m, err
	}
	return a.describeArchive(ctx, spec)
}
func (a *App) describeSource(w http.ResponseWriter, r *http.Request) {
	var spec archiveSource
	if !ReadJSON(w, r, &spec) {
		return
	}
	m, err := a.sourceManifest(r.Context(), "", spec)
	if err != nil {
		WriteError(w, 400, "backup_error", err.Error())
		return
	}
	WriteJSON(w, 200, m.preview())
}
