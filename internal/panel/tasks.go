package panel

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

type taskAction struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Days   int    `json:"days"`
}
type scheduledTask struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	Enabled  bool   `json:"enabled"`
	Next     int64  `json:"next"`
	taskAction
}

func (a *App) registerTasks() error {
	_, err := a.DB.Exec(`
CREATE TABLE IF NOT EXISTS tasks(id TEXT PRIMARY KEY,name TEXT NOT NULL,schedule TEXT NOT NULL,enabled INTEGER NOT NULL,next_at INTEGER NOT NULL,kind TEXT NOT NULL,target TEXT NOT NULL,days INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS task_runs(id TEXT PRIMARY KEY,task_id TEXT NOT NULL,name TEXT NOT NULL,kind TEXT NOT NULL,manual INTEGER NOT NULL,started INTEGER NOT NULL,finished INTEGER NOT NULL DEFAULT 0,status TEXT NOT NULL,log TEXT NOT NULL DEFAULT '',error TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS task_history ON task_runs(task_id,started DESC);`)
	if err != nil {
		return err
	}
	for route, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/server/tasks":           a.listTasks,
		"POST /api/v1/server/tasks":          a.saveTask,
		"PUT /api/v1/server/tasks/{id}":      a.saveTask,
		"DELETE /api/v1/server/tasks/{id}":   a.deleteTask,
		"POST /api/v1/server/tasks/{id}/run": a.runTaskNow,
		"GET /api/v1/server/tasks/history":   a.taskHistory,
	} {
		a.Mux.Handle(route, a.RequireAuth(fn))
	}
	return nil
}

func (a *App) listTasks(w http.ResponseWriter, r *http.Request) {
	items, err := a.records(r.Context(), `SELECT t.id,t.name,t.kind,t.target,t.days,t.schedule,t.enabled,t.next_at AS next,r.status,r.started
	FROM tasks t LEFT JOIN task_runs r ON r.id=(SELECT id FROM task_runs WHERE task_id=t.id ORDER BY started DESC,rowid DESC LIMIT 1) ORDER BY t.rowid DESC`)
	if err != nil {
		WriteError(w, 500, "task_error", "读取计划任务失败")
		return
	}
	now := serverNow()
	zone, _ := now.Zone()
	WriteJSON(w, 200, map[string]any{"tasks": items, "zone": zone, "time": now.Format(time.DateTime)})
}
func (a *App) taskHistory(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("task")
	runs, err := a.records(r.Context(), `SELECT * FROM task_runs WHERE ?='' OR task_id=? ORDER BY started DESC,rowid DESC LIMIT 100`, id, id)
	if err != nil {
		WriteError(w, 500, "task_error", "读取执行记录失败")
		return
	}
	WriteJSON(w, 200, runs)
}

func (action taskAction) validate() error {
	if strings.TrimSpace(action.Target) == "" {
		return errors.New("请填写操作内容")
	}
	switch action.Kind {
	case "script", "backup":
	case "service":
		return validateService(action.Target)
	case "url":
		u, err := url.Parse(action.Target)
		if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
			return errors.New("请输入完整的 HTTP 或 HTTPS 地址")
		}
	case "cleanup":
		if action.Days < 1 {
			return errors.New("请填写保留天数")
		}
		switch action.Target {
		case "journal", "audit", "history", "statistics":
		default:
			return errors.New("请选择日志类型")
		}
	default:
		return errors.New("请选择任务类型")
	}
	return nil
}

func nextSchedule(expr string, from time.Time) (int64, error) {
	s, err := cron.ParseStandard(expr)
	if err != nil {
		return 0, fmt.Errorf("定时规则无效：%w", err)
	}
	next := s.Next(from)
	if next.IsZero() {
		return 0, errors.New("定时规则没有下一次执行时间")
	}
	return next.Unix(), nil
}
func (a *App) saveTask(w http.ResponseWriter, r *http.Request) {
	var t scheduledTask
	if !ReadJSON(w, r, &t) {
		return
	}
	t.ID = r.PathValue("id")
	t.Name = strings.TrimSpace(t.Name)
	t.Schedule = strings.TrimSpace(t.Schedule)
	if t.Name == "" {
		WriteError(w, 400, "invalid_task", "请填写任务名称")
		return
	}
	if err := t.validate(); err != nil {
		WriteError(w, 400, "invalid_task", err.Error())
		return
	}
	next, err := nextSchedule(t.Schedule, serverNow())
	if err != nil {
		WriteError(w, 400, "invalid_schedule", err.Error())
		return
	}
	if t.Enabled {
		t.Next = next
	} else {
		t.Next = 0
	}
	if t.ID == "" {
		operationTitle(w, "添加计划任务 "+t.Name)
		t.ID = rand.Text()
		_, err = a.DB.ExecContext(r.Context(), `INSERT INTO tasks(id,name,schedule,enabled,next_at,kind,target,days) VALUES(?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Schedule, t.Enabled, t.Next, t.Kind, t.Target, t.Days)
	} else {
		operationTitle(w, "修改计划任务 "+t.Name)
		err = a.DB.QueryRowContext(r.Context(), `UPDATE tasks SET name=?,schedule=?,enabled=?,next_at=?,kind=?,target=?,days=? WHERE id=? RETURNING id`, t.Name, t.Schedule, t.Enabled, t.Next, t.Kind, t.Target, t.Days, t.ID).Scan(&t.ID)
	}
	if err != nil {
		WriteError(w, 500, "task_error", "保存计划任务失败")
		return
	}
	WriteJSON(w, 200, t)
}
func (a *App) deleteTask(w http.ResponseWriter, r *http.Request) {
	if _, err := a.DB.ExecContext(r.Context(), "DELETE FROM tasks WHERE id=?", r.PathValue("id")); err != nil {
		WriteError(w, 500, "task_error", "删除任务失败")
		return
	}
	WriteJSON(w, 200, map[string]bool{"ok": true})
}

func (a *App) runTaskAction(ctx context.Context, action taskAction) (string, error) {
	if err := action.validate(); err != nil {
		return "", err
	}
	switch action.Kind {
	case "backup":
		return a.runBackupPlan(ctx, action.Target)
	case "script":
		cmd := exec.CommandContext(ctx, "/bin/bash", "-s")
		cmd.Dir = a.Root
		cmd.Env = append(os.Environ(), "TMPDIR="+filepath.Join(a.Root, ".tmp"))
		cmd.Stdin = strings.NewReader(action.Target)
		out, err := cmd.CombinedOutput()
		return string(out), err
	case "service":
		return a.changeService(ctx, action.Target, "restart")
	case "url":
		req, err := http.NewRequestWithContext(ctx, "GET", action.Target, nil)
		if err != nil {
			return "", err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if resp.StatusCode >= 400 {
			err = errors.New(resp.Status)
		}
		return resp.Status + "\n" + string(out), err
	case "cleanup":
		before := serverNow().AddDate(0, 0, -action.Days)
		var result sql.Result
		var err error
		switch action.Target {
		case "journal":
			out, err := a.Command(ctx, "journalctl", "--rotate", fmt.Sprintf("--vacuum-time=%dd", action.Days))
			return string(out), err
		case "audit":
			result, err = a.DB.ExecContext(ctx, "DELETE FROM audit_log WHERE created_at<?", before.Unix())
		case "history":
			result, err = a.DB.ExecContext(ctx, "DELETE FROM task_runs WHERE finished>0 AND finished<?", before.Unix())
		case "statistics":
			result, err = a.DB.ExecContext(ctx, "DELETE FROM web_statistics WHERE day<?", before.Format(time.DateOnly))
		}
		if err != nil {
			return "", err
		}
		n, err := result.RowsAffected()
		return fmt.Sprintf("已清理 %d 条记录", n), err
	}
	return "", errors.New("任务类型不可用")
}

func (a *App) startTask(ctx context.Context, id string, manual bool, now time.Time) (string, func(context.Context), error) {
	var t scheduledTask
	err := a.DB.QueryRowContext(ctx, "SELECT id,name,schedule,enabled,next_at,kind,target,days FROM tasks WHERE id=?", id).Scan(&t.ID, &t.Name, &t.Schedule, &t.Enabled, &t.Next, &t.Kind, &t.Target, &t.Days)
	if err != nil {
		return "", nil, errors.New("任务不存在")
	}
	if !manual {
		next, err := nextSchedule(t.Schedule, now)
		if err != nil {
			return "", nil, err
		}
		err = a.DB.QueryRowContext(ctx, "UPDATE tasks SET next_at=? WHERE id=? AND enabled AND next_at<=? RETURNING id", next, id, now.Unix()).Scan(&id)
		if err != nil {
			return "", nil, err
		}
	}
	runID := rand.Text()
	_, err = a.DB.ExecContext(ctx, "INSERT INTO task_runs(id,task_id,name,kind,manual,started,status) VALUES(?,?,?,?,?,?,'running')", runID, id, t.Name, t.Kind, manual, now.Unix())
	if err != nil {
		return "", nil, err
	}
	return runID, func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, time.Hour)
		defer cancel()
		out, err := a.runTaskAction(ctx, t.taskAction)
		status, message := "success", ""
		if err != nil {
			status, message = "failed", err.Error()
		}
		_, _ = a.DB.Exec("UPDATE task_runs SET finished=?,status=?,log=?,error=? WHERE id=?", time.Now().Unix(), status, out, message, runID)
	}, nil
}
func (a *App) runTaskNow(w http.ResponseWriter, r *http.Request) {
	id, run, err := a.startTask(r.Context(), r.PathValue("id"), true, serverNow())
	if err != nil {
		WriteError(w, 400, "task_error", err.Error())
		return
	}
	go run(context.Background())
	WriteJSON(w, 202, map[string]string{"id": id})
}

func (a *App) runScheduler(ctx context.Context) {
	var active sync.WaitGroup
	defer active.Wait()
	tick := time.Tick(5 * time.Second)
	for {
		now := serverNow()
		tasks, err := a.records(ctx, "SELECT id FROM tasks WHERE enabled AND next_at<=?", now.Unix())
		if err != nil && ctx.Err() == nil {
			log.Printf("读取到期任务失败：%v", err)
		}
		for _, job := range tasks {
			_, run, err := a.startTask(ctx, job["id"].(string), false, now)
			if err != nil {
				log.Printf("启动计划任务失败：%v", err)
				continue
			}
			active.Go(func() { run(ctx) })
		}
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
	}
}
