package panel

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
)

// 页面只选择功能，命令和对应的 Debian / Ubuntu 软件包由面板确定。
type systemTool struct {
	name, pkg string
}

var systemTools = map[string][]systemTool{
	"disks": {{"lsblk", "util-linux"}, {"blkid", "util-linux"}, {"wipefs", "util-linux"}, {"parted", "parted"},
		{"mkfs.ext4", "e2fsprogs"}, {"mkfs.xfs", "xfsprogs"}, {"mount", "mount"}, {"umount", "mount"}},
	"swap":         {{"dd", "coreutils"}, {"mkswap", "util-linux"}, {"swapon", "mount"}, {"swapoff", "mount"}},
	"firewall":     {{"ufw", "ufw"}},
	"time":         {{"systemd-timesyncd", "systemd-timesyncd"}},
	"dns":          {{"resolvectl", "systemd-resolved"}},
	"files":        {{"cp", "coreutils"}},
	"overview":     {{"lscpu", "util-linux"}},
	"sites":        {{"nginx", "nginx"}, {"certbot", "certbot"}},
	"statistics":   {{"logrotate", "logrotate"}, {"gzip", "gzip"}},
	"certificates": {{"certbot", "certbot"}},
	"mysql":        {{"mysql", "default-mysql-client"}, {"mysqldump", "default-mysql-client"}},
	"postgres":     {{"psql", "postgresql-client"}, {"pg_dump", "postgresql-client"}},
	"images":       {{"docker", "docker-ce"}},
	"projects":     {{"docker", "docker-ce"}, {"docker compose", "docker-compose-plugin"}},
}

func (a *App) registerSystemTools() {
	for feature := range systemTools {
		route := "/api/v1/server/tools/" + feature
		a.Mux.Handle("GET "+route, a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			missing, err := a.missingSystemTools(r.Context(), feature)
			if err != nil {
				WriteError(w, 503, "tool_check_failed", err.Error())
				return
			}
			if missing == nil {
				missing = []string{}
			}
			WriteJSON(w, 200, map[string][]string{"missing_tools": missing})
		})))
		a.Mux.Handle("POST "+route+"/install", a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a.startToolInstallation(w, r, "install_"+feature+"_tools", func(ctx context.Context) (string, error) {
				return a.installMissingTools(ctx, feature)
			})
		})))
	}
}

func (a *App) missingSystemTools(ctx context.Context, feature string) ([]string, error) {
	var missing []string
	switch feature {
	case "time":
		_, err := a.readTimeSyncUnit(ctx)
		if errors.Is(err, errTimeSyncMissing) {
			return []string{"systemd-timesyncd"}, nil
		}
		return nil, err
	case "dns":
		return a.readServerDNS(ctx, "").MissingTools, nil
	case "firewall":
		available, _, err := a.firewallStatus(ctx)
		if !available {
			return []string{"ufw"}, nil
		}
		return nil, err
	}
	for _, tool := range systemTools[feature] {
		if tool.name == "docker compose" {
			if _, err := a.Command(ctx, "docker", "compose", "version"); err != nil {
				missing = append(missing, tool.name)
			}
		} else if _, err := exec.LookPath(tool.name); errors.Is(err, exec.ErrNotFound) {
			missing = append(missing, tool.name)
		}
	}
	if feature == "statistics" && len(missing) == 0 {
		if _, err := a.Command(ctx, "systemctl", "is-active", "--quiet", "logrotate.timer"); err != nil {
			missing = append(missing, "logrotate.timer")
		}
	}
	return missing, nil
}

// 刷新页面后再次提交时，继续跟踪同一个安装操作。
func (a *App) startToolInstallation(w http.ResponseWriter, r *http.Request, kind string, run func(context.Context) (string, error)) {
	a.installMu.Lock()
	defer a.installMu.Unlock()
	op := Operation{Kind: kind, Status: "running"}
	err := a.DB.QueryRowContext(r.Context(),
		"SELECT id,created_at,updated_at FROM operations WHERE kind=? AND status='running' LIMIT 1", kind,
	).Scan(&op.ID, &op.CreatedAt, &op.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		op, err = a.StartOperation(kind, run)
	}
	if err != nil {
		WriteError(w, 500, "operation_error", "无法提交安装操作")
		return
	}
	WriteJSON(w, http.StatusAccepted, op)
}

func (a *App) installMissingTools(ctx context.Context, feature string) (string, error) {
	missing, err := a.missingSystemTools(ctx, feature)
	if err != nil {
		return "", err
	}
	if len(missing) == 0 {
		return "所需工具已就绪", nil
	}
	var packages []string
	for _, tool := range systemTools[feature] {
		if slices.Contains(missing, tool.name) && !slices.Contains(packages, tool.pkg) {
			packages = append(packages, tool.pkg)
		}
	}
	var log string
	if len(packages) > 0 {
		log, err = a.installToolPackages(ctx, packages...)
		if err != nil {
			return log, err
		}
	}
	if feature == "statistics" {
		if err := a.enableLogrotateTimer(ctx); err != nil {
			return log, err
		}
		log += "\n网站访问日志轮换已启用"
	}
	if feature == "time" {
		// 安装前启动的 timedated 仍使用旧的校时服务列表，刷新后才能操作自动校时开关。
		out, err := a.Command(ctx, "systemctl", "try-restart", "systemd-timedated.service")
		if err != nil {
			return log + "\n" + string(out), fmt.Errorf("已安装校时服务，刷新自动校时状态失败：%w", err)
		}
	}
	remaining, err := a.missingSystemTools(ctx, feature)
	if err != nil {
		return log, fmt.Errorf("安装后无法确认工具状态：%w", err)
	}
	if len(remaining) != 0 {
		return log, fmt.Errorf("安装后仍缺少 %s，请查看日志", strings.Join(remaining, "、"))
	}
	if feature == "overview" {
		// 处理器型号平时只在 CPU 列表变化时读取，补装 lscpu 后更新缓存。
		model := readMonitorCPUModel()
		a.monitorLive.sampleMu.Lock()
		a.monitorLive.sample.cpuModel = model
		a.monitorLive.sampleMu.Unlock()
	}
	return log, nil
}

func (a *App) installToolPackages(ctx context.Context, packages ...string) (string, error) {
	out, err := a.Command(ctx, "apt-get", "update")
	if err != nil {
		return string(out), fmt.Errorf("更新系统软件包索引失败：%w", err)
	}
	if slices.Contains(packages, "docker-ce") || slices.Contains(packages, "docker-compose-plugin") {
		out, err = a.Command(ctx, "apt-cache", "policy", "docker-ce", "docker.io", "docker-cli", "docker-compose-plugin", "docker-compose-v2", "docker-compose")
		if err != nil {
			return string(out), fmt.Errorf("无法查询 Docker 软件包：%w", err)
		}
		packages, err = dockerToolPackages(string(out), packages)
		if err != nil {
			return string(out), err
		}
	}
	// 包管理器可能仍将丢失命令文件的软件包标记为已安装。
	args := append([]string{"install", "-y", "--no-install-recommends", "--no-remove", "--reinstall"}, packages...)
	out, err = a.Command(ctx, "apt-get", args...)
	if err != nil {
		if bytes.Contains(out, []byte("Packages need to be removed but remove is disabled")) {
			return string(out), errors.New("安装需要卸载已有软件，已停止。请查看日志确认冲突的软件包")
		}
		return string(out), fmt.Errorf("安装 %s 失败，请查看日志：%w", strings.Join(packages, "、"), err)
	}
	return string(out), nil
}

// 复用服务器已有的 Docker 软件源。Ubuntu 和 Debian 的 Compose 插件包名不同。
func dockerToolPackages(policy string, requested []string) ([]string, error) {
	versions := make(map[string]string)
	installed := make(map[string]bool)
	var name string
	for line := range strings.SplitSeq(policy, "\n") {
		if !strings.HasPrefix(line, " ") {
			name = strings.TrimSuffix(line, ":")
			continue
		}
		field, version, _ := strings.Cut(strings.TrimSpace(line), ": ")
		if version == "(none)" {
			continue
		}
		switch field {
		case "Installed":
			installed[name] = true
		case "Candidate":
			versions[name] = version
		}
	}

	engine, client, plugin := "docker-ce", "docker-ce-cli", "docker-compose-plugin"
	if installed["docker.io"] || installed["docker-cli"] || versions[engine] == "" {
		engine, client = "docker.io", "docker-cli"
		if versions[client] == "" {
			client = "" // 部分发行版的 docker.io 已包含客户端。
		}
		if versions["docker-compose-v2"] != "" {
			plugin = "docker-compose-v2"
		} else if strings.HasPrefix(versions["docker-compose"], "2.") {
			plugin = "docker-compose"
		}
	}

	var packages []string
	if slices.Contains(requested, "docker-ce") {
		if versions[engine] == "" {
			return nil, errors.New("当前软件源没有可用的 Docker 软件包")
		}
		if client == "" || !installed[engine] {
			packages = append(packages, engine)
		}
		if client != "" {
			packages = append(packages, client)
		}
	}
	if slices.Contains(requested, "docker-compose-plugin") {
		if versions[plugin] == "" {
			return nil, errors.New("当前软件源没有可用的 Docker Compose 插件")
		}
		packages = append(packages, plugin)
	}
	return packages, nil
}
