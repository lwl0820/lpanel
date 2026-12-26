package panel

import (
	"archive/zip"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func (a *App) applyArchive(w http.ResponseWriter, r *http.Request) {
	var options restoreOptions
	if err := json.Unmarshal([]byte(r.URL.Query().Get("options")), &options); err != nil {
		WriteError(w, 400, "invalid_restore", "请指定恢复选项")
		return
	}
	dir, err := os.MkdirTemp(filepath.Join(a.Root, ".tmp"), "restore-")
	if err != nil {
		WriteError(w, 500, "restore_error", err.Error())
		return
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "data.zip")
	if err := copyArchive(file, r.Body); err != nil {
		WriteError(w, 400, "restore_error", err.Error())
		return
	}
	msg, err := a.restoreArchive(r.Context(), file, options)
	if err != nil {
		WriteError(w, 400, "restore_error", err.Error())
		return
	}
	WriteJSON(w, 200, map[string]string{"message": msg})
}

func (a *App) restoreArchive(ctx context.Context, file string, options restoreOptions) (string, error) {
	m, err := readManifest(file)
	if err != nil {
		return "", err
	}
	plan, err := a.planRestore(ctx, m, options)
	if err != nil {
		return "", err
	}
	if len(plan.Conflicts) > 0 && !options.Overwrite {
		return "", fmt.Errorf("目标存在冲突，需确认覆盖：%s", strings.Join(plan.Conflicts, "，"))
	}
	if m.Kind == "panel" {
		if err := a.restorePanelSettings(ctx, m.data, m.Root, plan.settings); err != nil {
			return "", err
		}
		return "业务配置已恢复，登录和接入设置已保留", nil
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()
	if m.Kind == "database" {
		reader, err := z.Open(partPrefix(0) + "file")
		if err != nil {
			return "", err
		}
		defer reader.Close()
		if plan.createDB {
			if _, err := plan.connection.perform(ctx, databaseAction{Operation: "create", Database: plan.database}); err != nil {
				return "", err
			}
		}
		if err := plan.connection.transfer(ctx, a.Root, plan.database, reader, nil); err != nil {
			return "", err
		}
		return "已恢复数据库 " + plan.database, nil
	}
	for i, part := range plan.parts {
		if part.Kind == "volume" && part.Path == "" {
			args := []string{"volume", "create"}
			if m.Project != nil && part.VolumeKey != "" {
				args = append(args, "--label", "com.docker.compose.project=lpanel-"+plan.resourceID, "--label", "com.docker.compose.volume="+part.VolumeKey)
			}
			if _, err := a.Command(ctx, "docker", append(args, "--", part.Name)...); err != nil {
				return "", fmt.Errorf("创建卷 %s 失败：%w", part.Name, err)
			}
			part.Path, err = a.volumePath(ctx, part.Name)
			if err != nil {
				return "", err
			}
		}
		if err := restorePart(ctx, z.File, i, part, options); err != nil {
			return "", fmt.Errorf("写入 %s 失败：%w", part.Path, err)
		}
	}
	base := plan.parts[0].Path
	switch m.Kind {
	case "site":
		s := *m.Site
		s.ID, s.Directory, s.UpdatedAt = plan.resourceID, base, time.Now().UTC().Format(time.RFC3339)
		if err := validateSiteIdentifier(s.Identifier); err != nil {
			return "", err
		}
		if err := validateSiteDirectory(base); err != nil {
			return "", err
		}
		_, err = a.DB.ExecContext(ctx, `INSERT INTO sites(`+siteColumns+`) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,directory=excluded.directory,spa=excluded.spa,note=excluded.note,updated_at=excluded.updated_at`, s.ID, s.Identifier, s.Directory, s.SPA, s.Note, s.UpdatedAt)
		if err != nil {
			return "", err
		}
	case "project":
		project := *m.Project
		project.ID, project.Directory = plan.resourceID, base
		if err := loadProjectConfig(&project); err != nil {
			return "", err
		}
		if err := a.storeProject(ctx, &project); err != nil {
			return "", err
		}
	case "program":
		p := *m.Program
		p.ID, p.Directory = plan.resourceID, base
		if p.Entry != "" || p.Autostart {
			if err := prepareProgramEntry(p); err != nil {
				return "", err
			}
		}
		if err := a.syncProgramConfig(p); err != nil {
			return "", err
		}
		_, err = a.DB.ExecContext(ctx, `INSERT INTO programs(`+programColumns+`) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,entry=excluded.entry,args=excluded.args,run_user=excluded.run_user,autostart=excluded.autostart,autorestart=excluded.autorestart`, p.ID, p.Name, p.Entry, p.Args, p.RunUser, p.Autostart, p.Autorestart)
		if err != nil {
			return "", err
		}
	}
	if len(plan.bindings) > 0 {
		if err := a.restoreBindings(ctx, plan.bindings); err != nil {
			return "", err
		}
	}
	if options.Deploy && m.Kind == "project" {
		if _, err := a.runProjectAction(ctx, plan.resourceID, "deploy", false); err != nil {
			return "", fmt.Errorf("已写入项目，部署失败：%w", err)
		}
		return "已复制并部署 " + m.Name, nil
	}
	return "已写入 " + m.Name, nil
}

func (a *App) restoreBindings(ctx context.Context, bindings []Binding) error {
	a.domainsMu.Lock()
	defer a.domainsMu.Unlock()
	previous, err := a.ListBindings(ctx)
	if err != nil {
		return err
	}
	next := slices.Clone(previous)
	for _, b := range bindings {
		if b.Kind == "project" || b.Kind == "program" {
			u, err := url.Parse(b.Upstream)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || strings.ContainsAny(b.Upstream, "\n\r ;{}\"$") {
				return errors.New("恢复的上游地址无效")
			}
		}
		if i := slices.IndexFunc(next, func(item Binding) bool { return item.Domain == b.Domain }); i >= 0 {
			next[i] = b
		} else {
			next = append(next, b)
		}
	}
	if err := a.applyNginxBindings(ctx, a.currentConfig(), next); err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		for _, b := range bindings {
			if err = writeBinding(ctx, tx, b); err != nil {
				break
			}
		}
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
	}
	if err != nil {
		return errors.Join(err, a.applyNginxBindings(ctx, a.currentConfig(), previous))
	}
	return nil
}

func restorePart(ctx context.Context, entries []*zip.File, index int, part archivePart, options restoreOptions) error {
	base := part.Path
	if !part.Directory {
		base = filepath.Dir(base)
	}
	if err := os.MkdirAll(base, 0755); err != nil {
		return err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	prefix := partPrefix(index)
	dirs := []*zip.File{}
	count := 0
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rest, ok := strings.CutPrefix(entry.Name, prefix)
		if !ok {
			continue
		}
		count++
		name := strings.TrimSuffix(rest, "/")
		if rest == "" && entry.Mode().IsDir() {
			name = "."
		} else if !validArchivePath(name) {
			return errors.New("无效的备份路径")
		}
		if !part.Directory {
			if rest != "file" || !entry.Mode().IsRegular() {
				return errors.New("备份中的文件类型不符")
			}
			name = filepath.Base(part.Path)
		}
		if entry.Mode().IsDir() {
			if err := root.MkdirAll(name, 0755); err != nil {
				return err
			}
			dirs = append(dirs, entry)
			continue
		}
		if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return err
		}
		if err := writeArchiveEntry(root, name, entry, options.Overwrite, options.KeepMode && part.Kind == "file"); err != nil {
			return err
		}
	}
	if count == 0 {
		return errors.New("备份中缺少文件")
	}
	for _, entry := range slices.Backward(dirs) {
		name := strings.TrimSuffix(strings.TrimPrefix(entry.Name, prefix), "/")
		if name == "" {
			name = "."
		}
		if err := restoreProjectArchivePermissions(root, name, entry); err != nil {
			return err
		}
	}
	return nil
}
func writeArchiveEntry(root *os.Root, name string, entry *zip.File, overwrite, keepMode bool) error {
	reader, err := entry.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	if entry.Mode()&os.ModeSymlink != 0 {
		target, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if overwrite {
			if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return root.Symlink(string(target), name)
	}
	if !entry.Mode().IsRegular() {
		return errors.New("无法恢复特殊文件 " + name)
	}
	flags := os.O_WRONLY | os.O_CREATE | unix.O_NOFOLLOW
	if overwrite {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	out, err := root.OpenFile(name, flags, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, reader)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if !keepMode {
		if err := restoreProjectArchivePermissions(root, name, entry); err != nil {
			return err
		}
	}
	return root.Chtimes(name, entry.Modified, entry.Modified)
}
