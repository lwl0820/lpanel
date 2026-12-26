package panel

import (
	"archive/zip"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const manifestFile = "lpanel-backup.json"

type archivePart struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	VolumeKey string `json:"volume_key,omitempty"`
}
type archiveManifest struct {
	Version    int                     `json:"version"`
	Created    int64                   `json:"created"`
	Kind       string                  `json:"kind"`
	Name       string                  `json:"name"`
	Root       string                  `json:"root"`
	Site       *Site                   `json:"site,omitempty"`
	Project    *Project                `json:"project,omitempty"`
	Program    *Program                `json:"program,omitempty"`
	Bindings   []Binding               `json:"bindings"`
	Parts      []archivePart           `json:"parts"`
	Engine     string                  `json:"engine,omitempty"`
	Database   string                  `json:"database,omitempty"`
	Connection string                  `json:"connection,omitempty"`
	Notes      []string                `json:"notes"`
	Settings   map[string][]settingKey `json:"settings,omitempty"`
	data       settingsData
}

func partPrefix(i int) string { return "data/" + strconv.Itoa(i) + "/" }

// 预检只传递定位资源和判断冲突所需的字段。实际配置随确认后的备份包传输。
func (m archiveManifest) preview() archiveManifest {
	if p := m.Project; p != nil {
		m.Project = &Project{ID: p.ID, Directory: p.Directory, Name: p.Name}
	}
	if p := m.Program; p != nil {
		m.Program = &Program{ID: p.ID, RunUser: p.RunUser, Autostart: p.Autostart}
	}
	if s := m.Site; s != nil {
		m.Site = &Site{ID: s.ID, Directory: s.Directory, Identifier: s.Identifier}
	}
	m.data = nil
	return m
}

func readManifest(file string) (archiveManifest, error) {
	var m archiveManifest
	z, err := zip.OpenReader(file)
	if err != nil {
		return m, fmt.Errorf("无法读取备份压缩包：%w", err)
	}
	defer z.Close()
	entry, err := z.Open(manifestFile)
	if err != nil {
		return m, errors.New("没有找到 LPanel 备份清单")
	}
	defer entry.Close()
	if err := json.UnmarshalRead(entry, &m); err != nil || m.Version != 1 || m.Kind == "" || len(m.Parts) == 0 {
		return m, errors.New("备份清单无效或版本不支持")
	}
	if m.Kind == "panel" {
		settings, err := z.Open(partPrefix(0) + "file")
		if err != nil {
			return m, errors.New("找不到业务配置文件")
		}
		defer settings.Close()
		if err := json.UnmarshalRead(settings, &m.data); err != nil {
			return m, fmt.Errorf("无法读取业务配置：%w", err)
		}
		m.Settings = m.data.index()
	}
	return m, nil
}

func (a *App) volumePath(ctx context.Context, name string) (string, error) {
	out, err := a.Command(ctx, "docker", "volume", "inspect", "--format", "{{.Mountpoint}}", "--", name)
	if err != nil {
		return "", fmt.Errorf("读取卷 %s 失败：%s %w", name, strings.TrimSpace(string(out)), err)
	}
	dir := strings.TrimSpace(string(out))
	if !filepath.IsAbs(dir) || dir == "/" {
		return "", fmt.Errorf("无法读取卷 %s 的挂载目录", name)
	}
	return dir, nil
}

func (a *App) describeArchive(ctx context.Context, spec archiveSource) (archiveManifest, error) {
	m := archiveManifest{Kind: spec.Kind, Root: a.Root, Version: 1, Created: time.Now().Unix(), Notes: []string{}, Bindings: []Binding{}}
	add := func(kind, name, path string, dir bool) {
		m.Parts = append(m.Parts, archivePart{Kind: kind, Name: name, Path: path, Directory: dir})
	}
	switch spec.Kind {
	case "site":
		s, err := a.site(ctx, spec.Resource)
		if err != nil {
			return m, errors.New("网站不存在")
		}
		m.Site, m.Name = &s, s.Identifier
		add("site", s.Identifier, s.Directory, true)
	case "program":
		p, err := a.program(ctx, spec.Resource)
		if err != nil {
			return m, errors.New("托管程序不存在")
		}
		m.Program, m.Name = &p, p.Name
		add("program", p.Name, p.Directory, true)
	case "project":
		p, err := a.project(ctx, spec.Resource)
		if err != nil {
			return m, errors.New("编排项目不存在")
		}
		if err := loadProjectConfig(&p); err != nil {
			return m, err
		}
		m.Project, m.Name = &p, p.Name
		add("project", p.Name, p.Directory, true)
		if err := a.projectParts(ctx, p, &m); err != nil {
			return m, err
		}
	case "volume":
		dir, err := a.volumePath(ctx, spec.Resource)
		if err != nil {
			return m, err
		}
		m.Name = spec.Resource
		add("volume", spec.Resource, dir, true)
	case "file":
		src := filepath.Clean(spec.Resource)
		if !filepath.IsAbs(src) || src == "/" {
			return m, errors.New("请使用服务器上的绝对文件或目录路径")
		}
		stat, err := os.Stat(src)
		if err != nil {
			return m, err
		}
		if !stat.IsDir() && !stat.Mode().IsRegular() {
			return m, errors.New("请选择普通文件或目录")
		}
		m.Name = filepath.Base(src)
		add("file", m.Name, src, stat.IsDir())
	case "database":
		var s databaseServer
		if err := a.preference(ctx, "database", spec.Resource, &s); err != nil {
			return m, errors.New("数据库连接不存在")
		}
		if spec.Database == "" {
			return m, errors.New("请选择数据库")
		}
		m.Engine, m.Database, m.Connection = s.Engine, spec.Database, s.ID
		m.Name = s.Name + "-" + spec.Database
		add("database", m.Name, "", false)
	case "panel":
		m.Name = "面板业务配置"
		add("panel", m.Name, "", false)
		m.Notes = append(m.Notes, "不包含网站和程序文件、数据卷、数据库内容及证书私钥。保留目标机的登录、访问、证书账户和节点身份。")
		var err error
		m.data, err = a.panelSettings(ctx)
		if err != nil {
			return m, err
		}
		// 文件管理器中编辑过的编排配置可能比数据库中保存的副本更新。
		for _, row := range m.data["projects"] {
			dir := a.projectDirectory(row["directory"].(string))
			if err := a.checkProjectDirectory(dir, true); err != nil {
				return m, err
			}
			files, err := readProjectFiles(dir)
			if err != nil {
				return m, err
			}
			if files[0] != nil {
				row["compose"], row["environment"] = string(files[0]), string(files[1])
			}
		}
		m.Settings = m.data.index()
		return m, nil
	default:
		return m, errors.New("请选择备份对象")
	}
	if spec.Kind == "project" || spec.Kind == "site" || spec.Kind == "program" {
		bindings, err := a.ListBindings(ctx)
		if err != nil {
			return m, err
		}
		for _, b := range bindings {
			if b.Kind != spec.Kind || b.ResourceID != spec.Resource {
				continue
			}
			m.Bindings = append(m.Bindings, b)
			if b.CertificateStatus == "enabled" {
				for _, name := range []string{"fullchain.pem", "privkey.pem"} {
					file := filepath.Join(a.certificateDir(b.CertificateAccountID, b.Domain), name)
					add("certificate", b.Domain, file, false)
				}
				m.Notes = append(m.Notes, b.Domain+" 将复制证书和私钥。跨机后请在目标机重新配置自动续期。")
			}
		}
	}
	return m, nil
}

// Compose 规范化配置包含变量展开后的宿主机路径和卷名，项目目录内的挂载已随目录归档。
func (a *App) projectParts(ctx context.Context, p Project, m *archiveManifest) error {
	if !strings.Contains(p.Compose, "volumes") && !strings.Contains(p.Compose, "include:") && !strings.Contains(p.Compose, "extends:") {
		return nil
	}
	out, err := a.projectCommand(ctx, p, "config", "--format", "json")
	if err != nil {
		return err
	}
	var config struct {
		Services map[string]struct {
			Volumes []struct {
				Type   string `json:"type"`
				Source string `json:"source"`
			} `json:"volumes"`
		} `json:"services"`
		Volumes map[string]struct {
			Name string `json:"name"`
		} `json:"volumes"`
	}
	if err := json.Unmarshal(projectJSON(out), &config); err != nil {
		return fmt.Errorf("无法读取 Compose 挂载：%w", err)
	}
	seen := map[string]bool{}
	for _, service := range config.Services {
		for _, mount := range service.Volumes {
			key := mount.Type + ":" + mount.Source
			if seen[key] || mount.Source == "" {
				continue
			}
			seen[key] = true
			part := archivePart{Kind: mount.Type, Name: mount.Source}
			switch mount.Type {
			case "bind":
				part.Path = filepath.Clean(mount.Source)
				if insideDirectory(p.Directory, part.Path) {
					continue
				}
				info, err := os.Stat(part.Path)
				if err != nil {
					return fmt.Errorf("无法访问挂载 %s：%w", part.Path, err)
				}
				if !info.IsDir() && !info.Mode().IsRegular() {
					m.Notes = append(m.Notes, "套接字或设备需由目标机提供，已跳过 "+part.Path)
					continue
				}
				part.Directory = info.IsDir()
			case "volume":
				part.VolumeKey = mount.Source
				if name := config.Volumes[mount.Source].Name; name != "" {
					part.Name = name
				}
				part.Path, err = a.volumePath(ctx, part.Name)
				if err != nil {
					return err
				}
				part.Directory = true
			default:
				continue
			}
			m.Parts = append(m.Parts, part)
		}
	}
	slices.SortFunc(m.Parts[1:], func(a, b archivePart) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

func insideDirectory(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}

func (a *App) pauseProject(ctx context.Context, p Project) ([]string, error) {
	containers, err := a.ProjectStatus(ctx, p)
	if err != nil {
		return nil, err
	}
	var paused []string
	for _, c := range containers {
		if c.State != "running" {
			continue
		}
		if _, err := a.Command(ctx, "docker", "pause", "--", c.ID); err != nil {
			return paused, fmt.Errorf("暂停容器 %s 失败：%w", c.Name, err)
		}
		paused = append(paused, c.ID)
	}
	return paused, nil
}
func (a *App) resumeContainers(ids []string) error {
	var failures []error
	for _, id := range ids {
		if _, err := a.Command(context.Background(), "docker", "unpause", "--", id); err != nil {
			failures = append(failures, fmt.Errorf("恢复容器 %s 失败：%w", id, err))
		}
	}
	return errors.Join(failures...)
}

func (a *App) buildArchive(ctx context.Context, spec archiveSource, file string) (result error) {
	m, err := a.describeArchive(ctx, spec)
	if err != nil {
		return err
	}
	if spec.Pause && m.Project != nil {
		ids, err := a.pauseProject(ctx, *m.Project)
		defer func() { result = errors.Join(result, a.resumeContainers(ids)) }()
		if err != nil {
			return err
		}
	}
	return a.writeArchive(ctx, m, file)
}

func (a *App) writeArchive(ctx context.Context, m archiveManifest, file string) (result error) {
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	defer func() { result = errors.Join(result, zw.Close(), out.Close()) }()
	for i, part := range m.Parts {
		prefix := partPrefix(i)
		if part.Kind == "database" || part.Kind == "panel" {
			entry, err := zw.Create(prefix + "file")
			if err != nil {
				return err
			}
			if part.Kind == "panel" {
				if err := json.MarshalWrite(entry, m.data); err != nil {
					return err
				}
				m.Settings = nil
			} else {
				var s databaseServer
				if err := a.preference(ctx, "database", m.Connection, &s); err != nil {
					return err
				}
				if err := s.transfer(ctx, a.Root, m.Database, nil, entry); err != nil {
					return err
				}
			}
			continue
		}
		if err := a.archiveFiles(ctx, zw, part, prefix, file); err != nil {
			return err
		}
	}
	manifest, err := zw.Create(manifestFile)
	if err != nil {
		return err
	}
	return json.MarshalWrite(manifest, m)
}

func (a *App) archiveFiles(ctx context.Context, zw *zip.Writer, part archivePart, prefix, out string) error {
	base, err := filepath.EvalSymlinks(part.Path)
	if err != nil {
		return err
	}
	return filepath.WalkDir(base, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if file == out {
			return nil
		}
		if file != base && (file == filepath.Join(a.Root, ".tmp") || file == filepath.Join(a.Root, "data", "backups")) {
			return filepath.SkipDir
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(base, file)
		if err != nil {
			return err
		}
		if name == "." {
			name = ""
		}
		if !part.Directory {
			name = "file"
		}
		if !info.IsDir() && !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return nil
		}
		header, err := backupFileHeader(info)
		if err != nil {
			return err
		}
		header.Name = prefix + name
		if info.IsDir() {
			if name != "" {
				header.Name += "/"
			}
		} else {
			header.Method = zip.Deflate
		}
		writer, err := zw.CreateHeader(header)
		if err != nil || info.IsDir() {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(file)
			if err != nil {
				return err
			}
			_, err = io.WriteString(writer, link)
			return err
		}
		src, err := os.Open(file)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(writer, src)
		return err
	})
}
