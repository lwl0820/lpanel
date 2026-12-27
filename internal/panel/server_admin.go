package panel

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (a *App) registerAdministration() {
	for route, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/server/services":           a.listServices,
		"POST /api/v1/server/services/{action}": a.serviceAction,
		"GET /api/v1/server/containers":         a.listContainers,
		"GET /api/v1/server/inventory":          a.serverInventory,
		"GET /api/v1/server/logs":               a.logCenter,
		"GET /api/v1/terminal":                  a.terminal,
	} {
		a.Mux.Handle(route, a.RequireAuth(fn))
	}
}

type systemService struct {
	Name        string `json:"name"`
	Active      string `json:"active"`
	Sub         string `json:"sub"`
	Enabled     string `json:"enabled"`
	Description string `json:"description"`
}

func (a *App) services(ctx context.Context, failed bool) ([]systemService, error) {
	args := []string{"list-units", "--type=service", "--no-legend", "--no-pager", "--full", "--plain", "--all"}
	if failed {
		args = append(args, "--state=failed")
	}
	out, err := a.Command(ctx, "systemctl", args...)
	if err != nil {
		return nil, fmt.Errorf("读取系统服务失败：%s", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	units := map[string]systemService{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 4 || !strings.HasSuffix(f[0], ".service") {
			continue
		}
		units[f[0]] = systemService{Name: f[0], Active: f[2], Sub: f[3], Description: strings.Join(f[4:], " ")}
	}
	if !failed {
		out, err = a.Command(ctx, "systemctl", "list-unit-files", "--type=service", "--no-legend", "--no-pager", "--full", "--plain")
		if err != nil {
			return nil, fmt.Errorf("读取开机启动状态失败：%w", err)
		}
		for line := range strings.Lines(string(out)) {
			f := strings.Fields(line)
			if len(f) < 2 || !strings.HasSuffix(f[0], ".service") {
				continue
			}
			service := units[f[0]]
			service.Name, service.Enabled = f[0], f[1]
			if service.Active == "" {
				service.Active = "inactive"
			}
			units[f[0]] = service
		}
	}
	items := make([]systemService, 0, len(units))
	for _, v := range units {
		items = append(items, v)
	}
	slices.SortFunc(items, func(a, b systemService) int { return strings.Compare(a.Name, b.Name) })
	return items, nil
}

func (a *App) listServices(w http.ResponseWriter, r *http.Request) {
	items, err := a.services(r.Context(), false)
	if err != nil {
		WriteError(w, 502, "systemd_error", err.Error())
		return
	}
	WriteJSON(w, 200, items)
}

func validateService(name string) error {
	if !strings.HasSuffix(name, ".service") || strings.ContainsAny(name, " /?*[]\r\n\x00") {
		return errors.New("请选择完整的 systemd 服务名")
	}
	return nil
}
func (a *App) changeService(ctx context.Context, name, action string) (string, error) {
	if err := validateService(name); err != nil {
		return "", err
	}
	switch action {
	case "start", "stop", "restart", "enable", "disable":
	default:
		return "", errors.New("不支持的服务操作")
	}
	out, err := a.Command(ctx, "systemctl", action, "--", name)
	log := strings.TrimSpace(string(out))
	if err != nil {
		return log, errors.New(cmp.Or(log, err.Error()))
	}
	return log, nil
}
func (a *App) serviceAction(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if !ReadJSON(w, r, &input) {
		return
	}
	action := r.PathValue("action")
	if label := map[string]string{"start": "启动", "stop": "停止", "restart": "重启", "enable": "启用开机自启", "disable": "关闭开机自启"}[action]; label != "" {
		operationTitle(w, "系统服务 · "+label+" "+input.Name)
	}
	log, err := a.changeService(r.Context(), input.Name, action)
	if err != nil {
		WriteError(w, 502, "systemd_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]string{"log": log})
}

type dockerContainer struct {
	ID      string `json:"ID"`
	Name    string `json:"Names"`
	Image   string `json:"Image"`
	State   string `json:"State"`
	Status  string `json:"Status"`
	Project string `json:"Project"`
}

func (a *App) containers(ctx context.Context) ([]dockerContainer, error) {
	out, err := a.Command(ctx, "docker", "ps", "--all", "--no-trunc", "--format", `{{json .}}`+"\t"+`{{.Label "com.docker.compose.project"}}`)
	if err != nil {
		if text := strings.TrimSpace(string(out)); text != "" {
			return nil, fmt.Errorf("读取容器失败：%s", text)
		}
		return nil, fmt.Errorf("读取容器失败：%w", err)
	}
	items := []dockerContainer{}
	for line := range strings.Lines(string(out)) {
		raw, project, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if raw == "" {
			continue
		}
		var c dockerContainer
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, fmt.Errorf("解析容器状态失败：%w", err)
		}
		c.Project = project
		items = append(items, c)
	}
	return items, nil
}
func (a *App) listContainers(w http.ResponseWriter, r *http.Request) {
	items, err := a.containers(r.Context())
	if err != nil {
		WriteError(w, 502, "docker_error", err.Error())
		return
	}
	WriteJSON(w, 200, items)
}

func (a *App) logCenter(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source, target, keyword := q.Get("source"), q.Get("target"), strings.TrimSpace(q.Get("q"))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	var out []byte
	var err error
	switch source {
	case "login", "operation":
		before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
		items, err := a.records(ctx, `SELECT id,created_at,username,ip,action,success FROM audit_log WHERE kind=? AND (?=0 OR id<?)
		AND instr(lower(username||' '||ip||' '||action),lower(?))>0 ORDER BY id DESC LIMIT 100`, source, before, before, keyword)
		if err != nil {
			WriteError(w, 500, "audit_error", "读取面板记录失败")
			return
		}
		WriteJSON(w, 200, map[string]any{"items": items})
		return
	case "system", "service":
		args := []string{"--no-pager", "-n", "500", "-o", "short-iso"}
		if source == "service" {
			if err := validateService(target); err != nil {
				WriteError(w, 400, "invalid_service", err.Error())
				return
			}
			args = append(args, "-u", target)
		}
		out, err = a.Command(ctx, "journalctl", args...)
	case "nginx", "access", "error":
		path := a.webLogPath()
		if source == "access" {
			path = "/var/log/nginx/access.log"
		} else if source == "error" {
			path = a.nginxErrorLog
		}
		out, err = a.Command(ctx, "tail", "-n", "500", "--", path)
	case "container":
		if target == "" {
			WriteError(w, 400, "invalid_container", "请选择容器")
			return
		}
		out, err = a.Command(ctx, "docker", "logs", "--timestamps", "--tail", "500", "--", target)
	default:
		WriteError(w, 400, "invalid_source", "请选择日志来源")
		return
	}
	if err != nil {
		WriteError(w, 502, "log_error", cmp.Or(strings.TrimSpace(string(out)), err.Error()))
		return
	}
	if keyword != "" {
		var matched strings.Builder
		for line := range strings.Lines(string(out)) {
			if strings.Contains(strings.ToLower(line), strings.ToLower(keyword)) {
				matched.WriteString(line)
			}
		}
		out = []byte(matched.String())
	}
	WriteJSON(w, 200, map[string]string{"text": string(out)})
}
