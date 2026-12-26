package panel

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type restoreOptions struct {
	Path       string `json:"path"`
	Connection string `json:"connection"`
	Database   string `json:"database"`
	Deploy     bool   `json:"deploy"`
	Overwrite  bool   `json:"overwrite"`
	KeepMode   bool   `json:"keep_mode"`
}
type restorePreview struct {
	Impact     []string `json:"impact"`
	Conflicts  []string `json:"conflicts"`
	resourceID string
	parts      []archivePart
	bindings   []Binding
	connection databaseServer
	database   string
	createDB   bool
	settings   map[string]settingKey
}
type archiveCheck struct {
	Manifest archiveManifest `json:"manifest"`
	Options  restoreOptions  `json:"options"`
}

func (a *App) previewArchive(w http.ResponseWriter, r *http.Request) {
	var check archiveCheck
	if !ReadJSON(w, r, &check) {
		return
	}
	result, err := a.planRestore(r.Context(), check.Manifest, check.Options)
	if err != nil {
		WriteError(w, 400, "preview_error", err.Error())
		return
	}
	WriteJSON(w, 200, result)
}

func (a *App) planRestore(ctx context.Context, m archiveManifest, options restoreOptions) (restorePreview, error) {
	p := restorePreview{Impact: []string{}, Conflicts: []string{}, parts: slices.Clone(m.Parts), bindings: slices.Clone(m.Bindings)}
	if len(p.parts) == 0 || p.parts[0].Kind != m.Kind {
		return p, errors.New("备份内容与类型不符")
	}
	var base, oldID, table string
	switch m.Kind {
	case "database":
		if err := a.preference(ctx, "database", cmp.Or(options.Connection, m.Connection), &p.connection); err != nil {
			return p, errors.New("请为目标机选择数据库连接")
		}
		if p.connection.Engine != m.Engine {
			return p, errors.New("目标数据库类型和备份不匹配")
		}
		p.database = cmp.Or(options.Database, m.Database)
		if p.database == "" {
			return p, errors.New("请指定数据库名")
		}
		catalog, err := p.connection.catalog(ctx)
		if err != nil {
			return p, err
		}
		p.createDB = !slices.ContainsFunc(catalog.Databases, func(d databaseItem) bool { return d.Name == p.database })
		if p.createDB && m.Engine == "redis" {
			return p, errors.New("目标 Redis 逻辑库不存在")
		}
		label := p.connection.Name + " / " + p.database
		if p.createDB {
			p.Impact = append(p.Impact, "新建并导入数据库 "+label)
		} else {
			count, err := p.connection.inspect(ctx, p.database)
			if err != nil {
				return p, err
			}
			unit := "张表或视图"
			if m.Engine == "redis" {
				unit = "个键"
			}
			p.Impact = append(p.Impact, "导入数据库 "+label)
			p.Conflicts = append(p.Conflicts, fmt.Sprintf("目标库 %s 已存在，含 %d %s", label, count, unit))
		}
		return p, nil
	case "panel":
		err := a.previewSettings(ctx, m, &p)
		return p, err
	case "site":
		if m.Site == nil {
			return p, errors.New("缺少网站设置")
		}
		table, oldID = "sites", m.Site.ID
		base = a.relocatePath(m.Root, m.Site.Directory)
	case "project":
		if m.Project == nil || !validProjectDirectoryName(filepath.Base(m.Project.Directory)) {
			return p, errors.New("缺少有效的项目设置")
		}
		table, oldID = "projects", m.Project.ID
		base = a.projectDirectory(filepath.Base(m.Project.Directory))
	case "program":
		if m.Program == nil {
			return p, errors.New("缺少程序设置")
		}
		table, oldID = "programs", m.Program.ID
		if _, _, err := programUser(m.Program.RunUser); err != nil {
			return p, err
		}
	case "file":
		base = cmp.Or(options.Path, m.Parts[0].Path)
	case "volume":
	default:
		return p, errors.New("不支持的备份类型")
	}
	if table != "" {
		if !validArchivePath(oldID) || strings.Contains(oldID, "/") {
			return p, errors.New("备份资源编号无效")
		}
		p.resourceID = oldID
		var id, name string
		err := a.DB.QueryRowContext(ctx, "SELECT id,name FROM "+table+" WHERE name=? OR id=? ORDER BY name=? DESC LIMIT 1", m.Name, oldID, m.Name).Scan(&id, &name)
		if err == nil {
			p.resourceID = id
			p.Conflicts = append(p.Conflicts, "目标已有资源「"+name+"」，将替换配置")
			if table == "sites" {
				s, err := a.site(ctx, id)
				if err != nil {
					return p, err
				}
				base = s.Directory
			} else if table == "projects" {
				project, err := a.project(ctx, id)
				if err != nil {
					return p, err
				}
				base = project.Directory
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return p, err
		}
		if table == "sites" && options.Path != "" {
			base = options.Path
		}
		if table == "sites" {
			if err := validateSiteIdentifier(m.Site.Identifier); err != nil {
				return p, err
			}
			if err := validateSitePath(base); err != nil {
				return p, err
			}
		}
		if table == "projects" {
			if err := a.checkProjectDirectory(base, true); err != nil {
				return p, err
			}
			occupied, err := a.projectNameOrDirectoryInUse(ctx, Project{ID: p.resourceID, Name: m.Name, Directory: base})
			if err != nil {
				return p, err
			}
			if occupied {
				return p, fmt.Errorf("编排目录 %s 或项目名称已被其他项目占用", base)
			}
		}
		if table == "programs" {
			base = a.programDirectory(p.resourceID)
			if m.Program.Autostart {
				if _, err := os.Stat(a.programSupervisorDir); err != nil {
					return p, errors.New("请先在目标机安装 Supervisor 以启用开机自启")
				}
				p.Impact = append(p.Impact, "启用程序开机自启")
			}
		}
	}
	for i := range p.bindings {
		b := &p.bindings[i]
		if b.Kind != m.Kind || b.Kind == "panel" {
			return p, errors.New("备份中的域名类型不匹配")
		}
		domain, err := normalizeBindingDomain(b.Domain, b.Kind)
		if err != nil {
			return p, err
		}
		b.Domain = domain
		var id, kind string
		err = a.DB.QueryRowContext(ctx, "SELECT id,json_extract(payload,'$.kind') FROM bindings WHERE domain=?", b.Domain).Scan(&id, &kind)
		if err == nil {
			if kind == "panel" {
				return p, errors.New("域名 " + b.Domain + " 已用于目标面板入口")
			}
			p.Conflicts = append(p.Conflicts, "重新绑定域名 "+b.Domain)
			b.ID = id
		} else if errors.Is(err, sql.ErrNoRows) {
			b.ID, err = newBindingID()
			if err != nil {
				return p, err
			}
		} else {
			return p, err
		}
		b.ResourceID = p.resourceID
		if b.Kind == "site" {
			b.Directory = base
		}
		if b.CertificateStatus == "enabled" {
			b.CertificateAccountID = "imported"
			b.AutoCertificate = false
		}
		p.Impact = append(p.Impact, "绑定域名 "+b.Domain)
	}
	for i := range p.parts {
		part := &p.parts[i]
		label := "写入"
		switch part.Kind {
		case "volume":
			if m.Kind != "volume" && m.Kind != "project" {
				return p, errors.New("卷与备份类型不匹配")
			}
			if m.Project != nil && p.resourceID != oldID {
				if suffix, ok := strings.CutPrefix(part.Name, "lpanel-"+oldID+"_"); ok {
					part.Name = "lpanel-" + p.resourceID + "_" + suffix
				}
			}
			if m.Kind == "volume" && options.Path != "" {
				part.Name = options.Path
			}
			if !projectServiceName.MatchString(part.Name) {
				return p, errors.New("Docker 卷名称无效")
			}
			names, err := a.Command(ctx, "docker", "volume", "ls", "--format", "{{.Name}}")
			if err != nil {
				return p, fmt.Errorf("读取目标数据卷失败：%w", err)
			}
			part.Path = ""
			if slices.Contains(strings.Fields(string(names)), part.Name) {
				part.Path, err = a.volumePath(ctx, part.Name)
				if err != nil {
					return p, err
				}
				p.Conflicts = append(p.Conflicts, "已有数据卷 "+part.Name)
			}
			p.Impact = append(p.Impact, "Docker 数据卷 "+part.Name)
			continue
		case "bind":
			if m.Kind != "project" {
				return p, errors.New("挂载与备份类型不匹配")
			}
			label = "项目外挂载"
		case "certificate":
			name := filepath.Base(part.Path)
			if !slices.ContainsFunc(p.bindings, func(b Binding) bool { return b.Domain == part.Name && b.CertificateStatus == "enabled" }) || name != "fullchain.pem" && name != "privkey.pem" {
				return p, errors.New("证书与域名不匹配")
			}
			part.Path = filepath.Join(a.certificateDir("imported", part.Name), name)
			label = "证书文件"
		default:
			if i != 0 {
				return p, errors.New("备份包含未知文件组")
			}
			part.Path = base
		}
		part.Path = filepath.Clean(part.Path)
		if !filepath.IsAbs(part.Path) || part.Path == "/" {
			return p, errors.New("目标需要完整的绝对路径，不能是根目录")
		}
		if info, err := os.Lstat(part.Path); err == nil {
			if info.IsDir() != part.Directory || info.Mode()&os.ModeSymlink != 0 {
				return p, fmt.Errorf("目标类型不一致：%s", part.Path)
			}
			p.Conflicts = append(p.Conflicts, "已有路径 "+part.Path+"，同名文件将被覆盖")
		} else if !errors.Is(err, os.ErrNotExist) {
			return p, err
		}
		p.Impact = append(p.Impact, label+" "+part.Path)
	}
	if options.Deploy && m.Kind == "project" {
		p.Impact = append(p.Impact, "在目标机部署并启动编排项目")
	}
	p.Impact = append(p.Impact, m.Notes...)
	return p, nil
}
