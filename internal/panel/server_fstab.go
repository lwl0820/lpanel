package panel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var decodeFstabPath = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
var encodeFstabPath = strings.NewReplacer(`\`, `\134`, " ", `\040`, "\t", `\011`, "\n", `\012`)

func (a *App) writeFstab(previous, updated string) error {
	if previous == updated {
		return nil
	}
	path, err := filepath.EvalSymlinks(a.fstabPath)
	if err != nil {
		return fmt.Errorf("无法定位开机挂载配置：%w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("无法读取开机挂载配置属性：%w", err)
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("无法打开开机挂载配置目录：%w", err)
	}
	defer dir.Close()
	f, err := os.CreateTemp(dir.Name(), ".lpanel-fstab-")
	if err != nil {
		return fmt.Errorf("无法创建开机挂载配置临时文件：%w", err)
	}
	defer os.Remove(f.Name())
	defer f.Close()

	owner := info.Sys().(*syscall.Stat_t)
	if err := f.Chown(int(owner.Uid), int(owner.Gid)); err != nil {
		return fmt.Errorf("无法保留开机挂载配置所有权：%w", err)
	}
	if err := f.Chmod(info.Mode()); err != nil {
		return fmt.Errorf("无法保留开机挂载配置权限：%w", err)
	}
	if _, err := f.WriteString(updated); err != nil {
		return fmt.Errorf("无法写入开机挂载配置：%w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("无法同步开机挂载配置：%w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("无法关闭开机挂载配置：%w", err)
	}

	current, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("无法读取开机挂载配置：%w", err)
	}
	if string(current) != previous {
		return errors.New("开机挂载配置已变更，请刷新后重试")
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("无法替换开机挂载配置：%w", err)
	}
	// 替换已生效，尽量同步目录项；同步失败时原有或新配置仍各自完整。
	_ = dir.Sync()
	return nil
}
