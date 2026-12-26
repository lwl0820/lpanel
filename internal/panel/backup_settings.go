package panel

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 只迁移业务配置。账号、会话、节点凭据、面板访问入口和目标机的运行历史均留在原机。
var businessTables = []struct {
	name, columns, where, label string
}{
	{"preferences", "kind,id,payload", "kind IN ('database','storage','channel','alerts','plan','web_log')", "数据库连接、备份计划、存储、日志及通知"},
	{"tasks", "id,name,schedule,enabled,next_at,kind,target,days", "1", "计划任务"},
	{"programs", programColumns, "1", "托管程序设置"},
	{"sites", siteColumns, "1", "网站设置"},
	{"projects", "id,name,compose,environment,updated_at,directory,legacy_directory,custom_ports", "1", "编排配置及环境变量"},
	{"bindings", "id,domain,payload", "json_extract(payload,'$.kind')!='panel'", "业务域名"},
}

type settingsData map[string][]map[string]any

type settingKey struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind,omitempty"`
	Directory string `json:"directory,omitempty"`
	Entry     string `json:"entry,omitempty"`
	RunUser   string `json:"run_user,omitempty"`
	Autostart bool   `json:"autostart,omitempty"`
}

func (a *App) panelSettings(ctx context.Context) (settingsData, error) {
	data := settingsData{}
	for _, table := range businessTables {
		rows, err := a.records(ctx, "SELECT "+table.columns+" FROM "+table.name+" WHERE "+table.where)
		if err != nil {
			return nil, err
		}
		data[table.name] = rows
	}
	return data, nil
}

// 跨机预检只需要名称、编号和路径，不传脚本、通知密钥或连接口令。
func (data settingsData) index() map[string][]settingKey {
	index := map[string][]settingKey{}
	for table, rows := range data {
		for _, row := range rows {
			text := func(column string) string { v, _ := row[column].(string); return v }
			k := settingKey{ID: text("id"), Name: cmp.Or(text("name"), text("domain")), Directory: text("directory")}
			if table == "programs" {
				k.Entry, k.RunUser = text("entry"), text("run_user")
				k.Autostart = fmt.Sprint(row["autostart"]) == "1"
			}
			if table == "preferences" {
				k.Kind = text("kind")
				var item struct {
					Name string `json:"name"`
				}
				_ = json.Unmarshal([]byte(text("payload")), &item)
				k.Name = cmp.Or(item.Name, "告警规则")
				if k.Kind == "web_log" {
					k.Name = "访问日志保留天数"
				}
			}
			index[table] = append(index[table], k)
		}
	}
	return index
}

func (a *App) previewSettings(ctx context.Context, m archiveManifest, p *restorePreview) error {
	settings, err := a.panelSettings(ctx)
	if err != nil {
		return err
	}
	target := settings.index()
	bindings, err := a.ListBindings(ctx)
	if err != nil {
		return err
	}
	p.settings = map[string]settingKey{}
	for _, table := range businessTables {
		keys := m.Settings[table.name]
		if len(keys) == 0 {
			continue
		}
		p.Impact = append(p.Impact, fmt.Sprintf("%s %d 条", table.label, len(keys)))
		for _, src := range keys {
			if table.name == "bindings" {
				for _, b := range bindings {
					if b.Kind == "panel" && (src.Name == b.Domain || src.ID == b.ID) {
						return fmt.Errorf("业务域名 %s 与目标面板入口冲突", src.Name)
					}
				}
			}
			dest := src
			if table.name == "sites" {
				dest.Directory = a.relocatePath(m.Root, src.Directory)
			}
			matched := false
			for _, existing := range target[table.name] {
				same := existing.ID == src.ID
				switch table.name {
				case "preferences":
					same = same && existing.Kind == src.Kind
				case "sites", "programs", "projects", "bindings":
					same = same || existing.Name == src.Name
				}
				if !same {
					continue
				}
				if matched {
					return fmt.Errorf("来源「%s」的编号和名称分别对应目标机的两项配置，请先解决重名", src.Name)
				}
				matched = true
				p.Conflicts = append(p.Conflicts, "替换配置「"+existing.Name+"」")
				dest = existing
			}
			switch table.name {
			case "projects":
				if !validProjectDirectoryName(dest.Directory) {
					return errors.New("编排目录名称无效")
				}
				dir := a.projectDirectory(dest.Directory)
				if err := a.checkProjectDirectory(dir, true); err != nil {
					return err
				}
				occupied, err := a.projectNameOrDirectoryInUse(ctx, Project{ID: dest.ID, Name: src.Name, Directory: dir})
				if err != nil {
					return err
				}
				if occupied {
					return fmt.Errorf("编排目录 %s 或项目名称已被其他项目占用", dir)
				}
				p.Impact = append(p.Impact, "写入编排配置 "+dir)
				for _, name := range projectConfigNames {
					file := filepath.Join(dir, name)
					if info, err := os.Lstat(file); err == nil {
						if !info.Mode().IsRegular() {
							return fmt.Errorf("项目配置必须是普通文件：%s", file)
						}
						p.Conflicts = append(p.Conflicts, "覆盖文件 "+file)
					} else if !errors.Is(err, os.ErrNotExist) {
						return err
					}
				}
			case "programs":
				if !validArchivePath(dest.ID) || strings.Contains(dest.ID, "/") {
					return errors.New("托管程序编号无效")
				}
				dest.Entry = src.Entry
				if src.Entry != "" {
					if !filepath.IsLocal(src.Entry) {
						return errors.New("托管程序入口必须在工作目录内")
					}
					if info, err := os.Lstat(filepath.Join(a.programDirectory(dest.ID), src.Entry)); err != nil || !info.Mode().IsRegular() {
						dest.Entry = ""
						p.Impact = append(p.Impact, "程序「"+src.Name+"」缺少入口文件，需另行迁移程序后才能启动")
					} else {
						if _, _, err := programUser(src.RunUser); err != nil {
							return err
						}
						if src.Autostart {
							if _, err := os.Stat(a.programSupervisorDir); err != nil {
								return errors.New("请先在目标机安装 Supervisor 以启用开机自启")
							}
							p.Impact = append(p.Impact, "启用程序「"+src.Name+"」开机自启")
						}
					}
				}
			case "sites":
			default:
				continue
			}
			p.settings[strings.TrimSuffix(table.name, "s")+"/"+src.ID] = dest
		}
	}
	p.Impact = append(p.Impact, m.Notes...)
	return nil
}
func (a *App) relocatePath(sourceRoot, dir string) string {
	if sourceRoot != "" && insideDirectory(sourceRoot, dir) {
		rel, _ := filepath.Rel(sourceRoot, dir)
		return filepath.Join(a.Root, rel)
	}
	return dir
}

func (a *App) restorePanelSettings(ctx context.Context, data settingsData, sourceRoot string, targets map[string]settingKey) error {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range businessTables {
		columns := strings.Split(table.columns, ",")
		query := "INSERT OR REPLACE INTO " + table.name + "(" + table.columns + ") VALUES(" + strings.TrimSuffix(strings.Repeat("?,", len(columns)), ",") + ")"
		for _, row := range data[table.name] {
			text := func(name string) string { v, _ := row[name].(string); return v }
			resource := strings.TrimSuffix(table.name, "s") + "/" + text("id")
			switch table.name {
			case "preferences":
				switch text("kind") {
				case "plan":
					var plan backupPlan
					if err := json.Unmarshal([]byte(text("payload")), &plan); err != nil {
						return err
					}
					if dest, ok := targets[plan.Kind+"/"+plan.Resource]; ok && plan.Source == "" {
						plan.Resource = dest.ID
						raw, err := json.Marshal(plan)
						if err != nil {
							return err
						}
						row["payload"] = string(raw)
					}
				case "web_log":
					var settings webLogSettings
					if err := json.Unmarshal([]byte(text("payload")), &settings); err != nil {
						return err
					}
					if err := a.writeWebLogRotation(settings); err != nil {
						return err
					}
				case "database", "storage", "channel", "alerts":
				default:
					return errors.New("备份中存在不支持的面板配置")
				}
			case "sites":
				dest := targets[resource]
				row["id"], row["directory"] = dest.ID, dest.Directory
			case "programs":
				row["id"] = targets[resource].ID
			case "projects":
				dest := targets[resource]
				row["id"], row["directory"] = dest.ID, dest.Directory
				if !validProjectDirectoryName(text("directory")) {
					return errors.New("编排目录名称无效")
				}
				dir := a.projectDirectory(text("directory"))
				if err := os.MkdirAll(dir, 0750); err != nil {
					return err
				}
				if err := a.writeProjectFiles(Project{Compose: text("compose"), Environment: text("environment")}, dir); err != nil {
					return err
				}
			case "tasks":
				if fmt.Sprint(row["enabled"]) == "0" {
					row["next_at"] = 0
					break
				}
				next, err := nextSchedule(text("schedule"), serverNow())
				if err != nil {
					return err
				}
				row["next_at"] = next
			case "bindings":
				var b Binding
				if err := json.Unmarshal([]byte(text("payload")), &b); err != nil {
					return err
				}
				var panel bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM bindings WHERE (id=? OR domain=?) AND json_extract(payload,'$.kind')='panel')", text("id"), text("domain")).Scan(&panel); err != nil {
					return err
				}
				if panel || b.Kind == "panel" {
					return errors.New("业务域名与目标面板访问入口冲突")
				}
				b.Directory = a.relocatePath(sourceRoot, b.Directory)
				if dest, ok := targets[b.Kind+"/"+b.ResourceID]; ok {
					b.ResourceID = dest.ID
					if b.Kind == "site" {
						b.Directory = dest.Directory
					}
				}
				if b.CertificateStatus == "enabled" {
					if _, err := os.Stat(filepath.Join(a.certificateDir(b.CertificateAccountID, b.Domain), "privkey.pem")); err != nil {
						b.CertificateStatus, b.CertificateAccountID, b.ExpiresAt, b.AutoCertificate = "disabled", "", "", false
					}
				}
				raw, err := json.Marshal(b)
				if err != nil {
					return err
				}
				row["payload"] = string(raw)
			}
			values := make([]any, len(columns))
			for i, column := range columns {
				values[i] = row[column]
			}
			if _, err := tx.ExecContext(ctx, query, values...); err != nil {
				return fmt.Errorf("恢复%s失败：%w", table.label, err)
			}
			if table.name == "programs" {
				p, err := a.scanProgram(tx.QueryRowContext(ctx, "SELECT "+programColumns+" FROM programs WHERE id=?", text("id")))
				if err != nil {
					return err
				}
				if err := os.MkdirAll(p.Directory, 0750); err != nil {
					return err
				}
				// 面板备份不含程序文件。先同步能启动的程序，其余保留设置等待迁移。
				if targets[resource].Entry != "" {
					if err := prepareProgramEntry(p); err != nil {
						return err
					}
				} else {
					p.Autostart = false
				}
				if err := a.syncProgramConfig(p); err != nil {
					return err
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(data["bindings"]) > 0 {
		return a.applyNginx(ctx)
	}
	return nil
}
