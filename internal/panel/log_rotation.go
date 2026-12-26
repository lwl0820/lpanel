package panel

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type webLogSettings struct {
	Days int `json:"days"`
}

func (a *App) webLogPath() string { return filepath.Join(a.Root, "logs", "access.log") }

func (a *App) webLogSettings(ctx context.Context) (webLogSettings, error) {
	var setting webLogSettings
	err := a.preference(ctx, "web_log", "rotation", &setting)
	if errors.Is(err, sql.ErrNoRows) {
		return webLogSettings{Days: 7}, nil
	}
	return setting, err
}

// 只有面板托管 Nginx 的服务器才需要系统规则。首次升级时补齐旧版没有的依赖。
func (a *App) setupWebLogRotation(ctx context.Context) error {
	config, err := readManagedNginxConfig(filepath.Join(a.currentConfig().NginxConfigDir, "lpanel.conf"))
	if err != nil || config == nil {
		return err
	}
	a.logrotateFile = "/etc/logrotate.d/lpanel"
	settings, err := a.webLogSettings(ctx)
	if err != nil {
		return err
	}
	_, err = os.Stat(a.logrotateFile)
	first := errors.Is(err, os.ErrNotExist)
	if err := a.writeWebLogRotation(settings); err != nil {
		return err
	}
	if first {
		missing, err := a.missingSystemTools(ctx, "statistics")
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			_, err = a.StartOperation("install_statistics_tools", func(ctx context.Context) (string, error) {
				out, err := a.installMissingTools(ctx, "statistics")
				if err != nil {
					log.Printf("启用网站日志轮换失败：%v", err)
				}
				return out, err
			})
			return err
		}
	}
	return nil
}

// 最新的归档保留到下一轮再压缩，允许统计任务根据 inode 补读轮换前的最后几行。
func (a *App) writeWebLogRotation(settings webLogSettings) error {
	if settings.Days < 1 {
		return errors.New("日志保留天数至少为 1 天")
	}
	if a.logrotateFile == "" {
		return nil
	}
	rule := fmt.Sprintf(`%s%q {
    daily
    rotate %d
    maxage %d
    missingok
    ifempty
    dateext
    dateformat -%%Y%%m%%d
    compress
    delaycompress
    create 0640
    postrotate
        if [ -s /run/nginx.pid ]; then /usr/sbin/nginx -s reopen; fi
    endscript
}
`, managedNginxHeader, a.webLogPath(), settings.Days, settings.Days)
	previous, err := os.ReadFile(a.logrotateFile)
	if err == nil {
		if string(previous) == rule {
			return nil
		}
		if !bytes.HasPrefix(previous, []byte(managedNginxHeader)) {
			return fmt.Errorf("已存在其他日志轮换配置，请检查 %s", a.logrotateFile)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.logrotateFile), 0755); err != nil {
		return err
	}
	return os.WriteFile(a.logrotateFile, []byte(rule), 0644)
}

func (a *App) saveWebLogSettings(w http.ResponseWriter, r *http.Request) {
	var settings webLogSettings
	if !ReadJSON(w, r, &settings) {
		return
	}
	operationTitle(w, fmt.Sprintf("网站访问日志保留 %d 天", settings.Days))
	if err := a.writeWebLogRotation(settings); err != nil {
		WriteError(w, 400, "log_rotation_error", err.Error())
		return
	}
	if err := a.savePreference(r.Context(), "web_log", "rotation", settings); err != nil {
		WriteError(w, 500, "log_rotation_error", "保存访问日志保留天数失败")
		return
	}
	WriteJSON(w, 200, settings)
}

func (a *App) enableLogrotateTimer(ctx context.Context) error {
	out, err := a.Command(ctx, "systemctl", "enable", "--now", "logrotate.timer")
	if err != nil {
		return fmt.Errorf("启用日志轮换定时器失败：%s %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}
