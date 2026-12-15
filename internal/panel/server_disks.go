package panel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type diskRequest struct {
	Disk       string `json:"disk"`
	Version    string `json:"version"`
	Path       string `json:"path"`
	Start      int64  `json:"start_mib"`
	Size       int64  `json:"size_mib"`
	Filesystem string `json:"filesystem"`
	MountPoint string `json:"mount_point"`
	AutoMount  bool   `json:"auto_mount"`
	Confirmed  bool   `json:"confirmed"`
}

func (a *App) registerServerDisks() {
	const route = "/api/v1/server/disks"
	a.Mux.Handle("GET "+route, a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.storageMu.Lock()
		defer a.storageMu.Unlock()
		missing, _ := a.missingSystemTools(r.Context(), "disks")
		if slices.Contains(missing, "lsblk") {
			WriteJSON(w, 200, diskState{Disks: []serverDisk{}, MissingTools: missing})
			return
		}
		state, err := a.readServerDisks(r.Context(), "")
		state.MissingTools = missing
		if err != nil {
			WriteError(w, 500, "disk_read_error", err.Error())
			return
		}
		WriteJSON(w, 200, state)
	})))
	for _, action := range []string{"create", "delete", "format", "mount", "unmount"} {
		a.Mux.Handle("POST "+route+"/"+action, a.RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var input diskRequest
			if !ReadJSON(w, r, &input) {
				return
			}
			if input.Disk == "" || input.Version == "" || (action != "create" && input.Path == "") {
				WriteError(w, 400, "invalid_disk", "请刷新后重新选择磁盘或分区")
				return
			}
			if action == "create" && (input.Start <= 0 || input.Size <= 0) {
				WriteError(w, 400, "invalid_partition", "请选择未分配空间并填写分区容量")
				return
			}
			if action == "format" && input.Filesystem != "ext4" && input.Filesystem != "xfs" {
				WriteError(w, 400, "invalid_filesystem", "请选择 Ext4 或 XFS 文件系统")
				return
			}
			if (action == "format" || action == "delete") && !input.Confirmed {
				WriteError(w, 400, "confirmation_required", "请确认已备份分区中的重要数据")
				return
			}
			if action == "mount" && (!filepath.IsAbs(input.MountPoint) || filepath.Clean(input.MountPoint) != input.MountPoint ||
				strings.ContainsAny(input.MountPoint, "\x00\n\r\t") || a.diskSystemPath(input.MountPoint) != "") {
				WriteError(w, 400, "invalid_mount_point", "请填写系统目录以外的绝对路径，例如 /mnt/data")
				return
			}
			op, err := a.StartOperation("server_disk_"+action, func(ctx context.Context) (string, error) {
				a.storageMu.Lock()
				defer a.storageMu.Unlock()
				return a.changeServerDisk(ctx, action, input)
			})
			if err != nil {
				WriteError(w, 500, "operation_error", "无法启动磁盘操作")
				return
			}
			WriteJSON(w, http.StatusAccepted, op)
		})))
	}
}

func (d serverDisk) volume(path string) *diskVolume {
	for i := range d.Volumes {
		if d.Volumes[i].Path == path {
			return &d.Volumes[i]
		}
	}
	return nil
}

func (a *App) changeServerDisk(ctx context.Context, action string, input diskRequest) (string, error) {
	state, err := a.readServerDisks(ctx, input.Disk)
	if err != nil {
		return "", err
	}
	if len(state.Disks) != 1 || state.Disks[0].Version != input.Version {
		return "", errors.New("设备或分区信息已变化，请刷新后重新确认")
	}
	d := state.Disks[0]
	if (action == "create" || action == "delete") && d.TableLock != "" {
		return "", fmt.Errorf("%s，不能新建或删除分区", d.TableLock)
	}
	v := d.volume(input.Path)
	if action != "create" && (v == nil || !slices.Contains(v.Actions, action)) {
		return "", errors.New("分区受保护、正在使用或不支持此操作，请刷新后查看")
	}

	var command string
	var args []string
	switch action {
	case "create":
		if !slices.ContainsFunc(d.Free, func(area diskExtent) bool {
			return area.Start == input.Start && input.Size <= area.Size
		}) {
			return "", errors.New("请选择可用的连续未分配空间，分区容量不能超过该区域")
		}
		command, args = "parted", []string{"--script", d.Path}
		if d.Table == "" {
			args = append(args, "mklabel", "gpt")
		}
		sectors := diskMiB / d.sector
		args = append(args, "mkpart", "primary", fmt.Sprintf("%ds", input.Start*sectors), fmt.Sprintf("%ds", (input.Start+input.Size)*sectors-1))
	case "delete":
		command, args = "parted", []string{"--script", d.Path, "rm", strconv.Itoa(v.number)}
	case "format":
		if input.Filesystem == "xfs" {
			if v.Size < 300*diskMiB {
				return "", errors.New("XFS 至少需要 300 MiB，请选择 Ext4 或更大的分区")
			}
			command, args = "mkfs.xfs", []string{"-f", v.Path}
		} else {
			command, args = "mkfs.ext4", []string{"-F", v.Path}
		}
	case "mount":
		if err := prepareDiskMount(v, input, state.fstab); err != nil {
			return "", err
		}
		command, args = "mount", []string{"--target", input.MountPoint}
		if v.Configured == "" {
			args = append(args, "--source", v.Path)
		}
	case "unmount":
		if len(v.Mounts) != 0 {
			command, args = "umount", []string{"--", v.Path}
		}
	}

	var output []byte
	if command != "" {
		output, err = a.Command(ctx, command, args...)
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("缺少 %s，请安装工具后重试", command)
		}
		if err != nil {
			if action == "unmount" {
				return string(output), errors.New("无法卸载，请确认没有程序正在使用该分区")
			}
			return string(output), fmt.Errorf("操作未完成，请查看日志并刷新磁盘状态：%w", err)
		}
	}
	// 命令成功只表示工具执行完毕，仍须以系统回读的分区、签名和挂载关系为准。
	updated, err := a.readServerDisks(ctx, input.Disk)
	if err != nil || len(updated.Disks) != 1 {
		return string(output), errors.New("命令已执行，无法核对磁盘状态，请刷新后检查")
	}
	current := updated.Disks[0]
	after := current.volume(input.Path)
	var applied bool
	switch action {
	case "create":
		applied = slices.ContainsFunc(current.Volumes, func(item diskVolume) bool {
			return item.Start == input.Start*diskMiB && item.Size == input.Size*diskMiB
		})
	case "delete":
		applied = after == nil
	case "format":
		applied = after != nil && after.Filesystem == input.Filesystem && after.UUID != "" && after.UUID != v.UUID
	case "mount":
		applied = after != nil && slices.Contains(after.Mounts, input.MountPoint)
		if applied && input.AutoMount && v.Configured == "" {
			line := v.fstabLine(input.MountPoint)
			fstab := state.fstab
			if fstab != "" && !strings.HasSuffix(fstab, "\n") {
				fstab += "\n"
			}
			if err := a.writeFstab(state.fstab, fstab+line+"\n"); err != nil {
				return "", fmt.Errorf("分区已挂载，但未能设置开机自动挂载：%w", err)
			}
		}
	case "unmount":
		applied = after != nil && len(after.Mounts) == 0
		if applied && v.Managed {
			lines := strings.Split(state.fstab, "\n")
			lines = slices.DeleteFunc(lines, func(line string) bool { return line == v.fstabLine(v.Configured) })
			if err := a.writeFstab(state.fstab, strings.Join(lines, "\n")); err != nil {
				return "", fmt.Errorf("分区已卸载，但未能取消开机自动挂载：%w", err)
			}
		}
	}
	if !applied {
		return string(output), errors.New("命令已执行，但未检测到预期变化，请刷新并核对分区状态")
	}
	return "已核对磁盘状态", nil
}

func (v diskVolume) fstabLine(path string) string {
	return fmt.Sprintf("UUID=%s %s %s defaults,nofail 0 0 # LPanel", v.UUID, encodeFstabPath.Replace(path), v.Filesystem)
}

func prepareDiskMount(v *diskVolume, input diskRequest, fstab string) error {
	path := input.MountPoint
	if v.Configured != "" && v.Configured != path {
		return fmt.Errorf("请使用已有配置中的挂载目录 %s", v.Configured)
	}
	if input.AutoMount && v.UUID == "" {
		return errors.New("没有文件系统 UUID，无法设置开机自动挂载")
	}
	for line := range strings.SplitSeq(fstab, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && !strings.HasPrefix(fields[0], "#") && decodeFstabPath.Replace(fields[1]) == path && v.Configured != path {
			return errors.New("该目录已有挂载配置，请选择其他目录")
		}
	}
	dir := "/"
	for name := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		dir = filepath.Join(dir, name)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(path, 0755); err != nil {
				return fmt.Errorf("无法创建挂载目录：%w", err)
			}
			break
		}
		if err != nil || !info.IsDir() {
			return errors.New("挂载路径只能包含普通目录，不能包含文件或符号链接")
		}
	}
	mount, err := serverFileMount(path, 0)
	parent, parentErr := serverFileMount(filepath.Dir(path), 0)
	if err != nil || parentErr != nil {
		return errors.New("无法核对目录挂载状态")
	}
	if mount != parent {
		return errors.New("该目录已被挂载，请选择其他目录")
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("无法读取挂载目录：%w", err)
	}
	defer f.Close()
	if _, err := f.ReadDir(1); !errors.Is(err, io.EOF) {
		return errors.New("请选择空目录，以免遮住已有文件")
	}
	return nil
}
