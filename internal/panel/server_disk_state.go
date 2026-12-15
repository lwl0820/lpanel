package panel

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const diskMiB int64 = 1 << 20

type diskState struct {
	MissingTools []string     `json:"missing_tools,omitempty"`
	Disks        []serverDisk `json:"disks"`
	fstab        string
}

type serverDisk struct {
	Path      string       `json:"path"`
	Model     string       `json:"model"`
	Serial    string       `json:"serial"`
	Size      int64        `json:"size_bytes"`
	Table     string       `json:"table"`
	TableLock string       `json:"table_lock"`
	Volumes   []diskVolume `json:"volumes"`
	Free      []diskExtent `json:"free"`
	Version   string       `json:"version"`

	sector int64
}

type diskExtent struct {
	Start int64 `json:"start_mib"`
	Size  int64 `json:"size_mib"`
}

type diskVolume struct {
	Path       string   `json:"path"`
	Start      int64    `json:"start_bytes"`
	Size       int64    `json:"size_bytes"`
	Filesystem string   `json:"filesystem"`
	Label      string   `json:"label"`
	UUID       string   `json:"uuid"`
	PartUUID   string   `json:"part_uuid"`
	Mounts     []string `json:"mounts"`
	Configured string   `json:"configured"`
	Managed    bool     `json:"managed"`
	Protection string   `json:"protection"`
	Actions    []string `json:"actions"`

	number     int
	byPartUUID bool
}

// lsblk 提供内核设备树和挂载关系，blkid 直接读取盘上的分区类型和文件系统签名。
type diskBlock struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Type     string      `json:"type"`
	Size     int64       `json:"size"`
	RO       bool        `json:"ro"`
	Model    string      `json:"model"`
	Serial   string      `json:"serial"`
	WWN      string      `json:"wwn"`
	Sector   int64       `json:"log-sec"`
	Mounts   []string    `json:"mountpoints"`
	Children []diskBlock `json:"children"`
}

func (a *App) probeDiskBlock(ctx context.Context, path string) (map[string]string, error) {
	out, err := a.Command(ctx, "blkid", "--probe", "--output", "export", path)
	if err != nil {
		// 没有识别到签名时 blkid 返回 2。只有整盘无分区且 wipefs 也确认没有签名时才能建表。
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 2 && len(out) == 0 {
			return nil, nil
		}
		return nil, err
	}
	tags := make(map[string]string)
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		// export 会转义空格、中文等字符。只对有转义的名称单独读取原值。
		if (key == "LABEL" || key == "PART_ENTRY_NAME") && (strings.Contains(value, "M-") || strings.ContainsAny(value, "\\^")) {
			raw, err := a.Command(ctx, "blkid", "--probe", "--output", "value", "--no-encoding", "--match-tag", key, path)
			if err != nil {
				return nil, err
			}
			value = strings.TrimSuffix(string(raw), "\n")
		}
		tags[key] = strings.ToValidUTF8(value, "\uFFFD")
	}
	return tags, nil
}

func (a *App) readServerDisks(ctx context.Context, only string) (diskState, error) {
	var tree struct {
		Blocks []diskBlock `json:"blockdevices"`
	}
	out, err := a.Command(ctx, "lsblk", "--json", "--bytes", "--tree", "--output",
		"NAME,PATH,TYPE,SIZE,RO,MODEL,SERIAL,WWN,LOG-SEC,MOUNTPOINTS")
	if err != nil {
		return diskState{}, fmt.Errorf("无法读取磁盘列表，请检查 util-linux：%w", err)
	}
	if err := json.Unmarshal(out, &tree); err != nil {
		return diskState{}, fmt.Errorf("无法识别磁盘列表：%w", err)
	}
	raw, err := os.ReadFile(a.fstabPath)
	if err != nil {
		return diskState{}, fmt.Errorf("无法读取开机挂载配置：%w", err)
	}
	state := diskState{Disks: []serverDisk{}, fstab: string(raw)}
	for _, block := range tree.Blocks {
		if block.Type != "disk" || block.Size <= 0 || strings.HasPrefix(block.Name, "zram") ||
			strings.HasPrefix(block.Name, "ram") || (only != "" && block.Path != only) {
			continue
		}
		state.Disks = append(state.Disks, a.inspectDisk(ctx, block, state.fstab))
	}
	return state, nil
}

func (a *App) inspectDisk(ctx context.Context, block diskBlock, fstab string) serverDisk {
	d := serverDisk{
		Path: block.Path, Model: strings.TrimSpace(block.Model), Serial: strings.TrimSpace(block.Serial),
		Size: block.Size, sector: block.Sector, Volumes: []diskVolume{}, Free: []diskExtent{},
	}
	tags, err := a.probeDiskBlock(ctx, block.Path)
	// diskseq 随内核重新登记设备而变化，可区分没有序列号的同容量空白盘。
	seq, _ := os.ReadFile(filepath.Join("/sys/class/block", block.Name, "diskseq"))
	digest := sha256.New()
	fmt.Fprintf(digest, "%q\n%q\n%q\n%d\n", block.WWN, seq, tags, block.Sector)
	d.Table = tags["PTTYPE"]
	whole := tags["TYPE"] != "" || slices.ContainsFunc(block.Mounts, func(path string) bool { return path != "" })
	switch {
	case strings.HasPrefix(block.Name, "mmcblk") && strings.Contains(block.Name, "boot"):
		d.TableLock = "引导设备"
	case block.RO:
		d.TableLock = "只读磁盘"
	case err != nil:
		d.TableLock = "无法读取磁盘签名"
	case d.Table != "" && d.Table != "gpt" && d.Table != "dos":
		d.TableLock = "暂不支持此分区表"
	case d.Table == "" && len(block.Children) != 0:
		d.TableLock = "无法识别分区表"
	}
	deviceLock := d.TableLock
	if len(block.Children) == 0 {
		v := a.inspectVolume(block, tags, fstab)
		if whole || v.Configured != "" || v.Protection != "" {
			v.Protection = cmp.Or(v.Protection, deviceLock)
			d.Volumes = append(d.Volumes, v)
			d.TableLock = cmp.Or(v.Protection, "整盘已使用")
		}
	} else if whole {
		deviceLock = "整盘已使用"
	}
	for _, child := range block.Children {
		if child.Type != "part" {
			d.TableLock = "由其他存储设备使用"
			continue
		}
		part, probeErr := a.probeDiskBlock(ctx, child.Path)
		fmt.Fprintf(digest, "%q\n", part)
		v := a.inspectVolume(child, part, fstab)
		v.Protection = cmp.Or(v.Protection, deviceLock)
		if probeErr != nil || v.number <= 0 || v.Start <= 0 || part["PART_ENTRY_TYPE"] == "" || part["PART_ENTRY_SCHEME"] != d.Table {
			v.Protection = cmp.Or(v.Protection, "无法核对分区信息")
		}
		if v.Protection != "" {
			d.TableLock = "含受保护分区"
		} else if d.Table == "dos" && v.byPartUUID && d.TableLock == "" {
			// 旧版 parted 可能重写 MBR 磁盘标识，导致其他分区的 PARTUUID 也随之改变。
			d.TableLock = "开机挂载依赖 MBR 分区标识"
		}
		d.Volumes = append(d.Volumes, v)
	}
	if d.TableLock == "" {
		if err := a.readDiskFree(ctx, &d); err != nil {
			d.TableLock = err.Error()
		}
	}
	for i := range d.Volumes {
		v := &d.Volumes[i]
		if v.Protection != "" {
			continue
		}
		if len(v.Mounts) != 0 {
			v.Actions = append(v.Actions, "unmount")
			continue
		}
		if v.Filesystem != "" {
			v.Actions = append(v.Actions, "mount")
		}
		if v.Managed {
			v.Actions = append(v.Actions, "unmount")
		}
		if v.Configured == "" && v.number > 0 {
			v.Actions = append(v.Actions, "format")
			if d.TableLock == "" {
				v.Actions = append(v.Actions, "delete")
			}
		}
	}

	layout, _ := json.Marshal(d)
	digest.Write(layout)
	d.Version = hex.EncodeToString(digest.Sum(nil))
	return d
}

func (b diskBlock) mountPoints() []string {
	points := []string{}
	for _, path := range b.Mounts {
		if path != "" {
			points = append(points, path)
		}
	}
	for _, child := range b.Children {
		points = append(points, child.mountPoints()...)
	}
	return points
}

func (a *App) inspectVolume(b diskBlock, tags map[string]string, fstab string) diskVolume {
	// Ubuntu 22.04 的 lsblk 没有 START 列。blkid 的分区偏移量以 512 字节为单位。
	offset, _ := strconv.ParseInt(tags["PART_ENTRY_OFFSET"], 10, 64)
	v := diskVolume{
		Path: b.Path, Start: offset * 512, Size: b.Size, Mounts: b.mountPoints(), Actions: []string{},
		Filesystem: tags["TYPE"], Label: tags["LABEL"], UUID: tags["UUID"], PartUUID: tags["PART_ENTRY_UUID"],
	}
	v.number, _ = strconv.Atoi(tags["PART_ENTRY_NUMBER"])
	v.Protection = diskPartitionRole(tags)
	for line := range strings.SplitSeq(fstab, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		source := decodeFstabPath.Replace(fields[0])
		if !v.matchesSource(source, tags["PART_ENTRY_NAME"]) {
			continue
		}
		v.byPartUUID = strings.HasPrefix(source, "PARTUUID=") || strings.HasPrefix(source, "/dev/disk/by-partuuid/")
		if fields[2] == "swap" {
			v.Protection = "交换分区"
			continue
		}
		if v.Configured != "" {
			v.Protection = "有多条挂载配置"
		}
		v.Configured = decodeFstabPath.Replace(fields[1])
		v.Managed = v.UUID != "" && line == v.fstabLine(v.Configured)
	}
	for _, point := range append(slices.Clone(v.Mounts), v.Configured) {
		if point == "" {
			continue
		}
		if point == "[SWAP]" {
			v.Protection = "交换分区"
		} else if role := a.diskSystemPath(point); role != "" {
			v.Protection = cmp.Or(v.Protection, role)
		}
	}
	if v.Protection == "" {
		switch {
		case b.RO:
			v.Protection = "只读设备"
		case len(b.Children) > 0 || b.Type == "part" && tags["PTTYPE"] != "":
			v.Protection = "由其他存储设备使用"
		case len(v.Mounts) > 1:
			v.Protection = "挂载在多个位置"
		case v.Configured != "" && len(v.Mounts) == 1 && v.Mounts[0] != v.Configured:
			v.Protection = "挂载位置与开机配置不同"
		case b.Type == "part" && !isDataPartition(tags["PART_ENTRY_TYPE"]):
			v.Protection = "专用分区"
		case v.Filesystem != "" && !slices.Contains([]string{"ext2", "ext3", "ext4", "xfs", "vfat", "exfat", "ntfs"}, v.Filesystem):
			v.Protection = "特殊文件系统"
		}
	}
	return v
}

func diskPartitionRole(tags map[string]string) string {
	flags, _ := strconv.ParseUint(tags["PART_ENTRY_FLAGS"], 0, 64)
	kind := strings.ToLower(tags["PART_ENTRY_TYPE"])
	switch kind {
	case "c12a7328-f81f-11d2-ba4b-00a0c93ec93b", "0xef":
		return "EFI 引导分区"
	case "21686148-6449-6e6f-744e-656564454649":
		return "BIOS 引导分区"
	case "bc13c2ff-59e6-4262-a352-b275fd6f7172", "0xea":
		return "引导分区"
	case "4f68bce3-e8cd-4db1-96e7-fbcaf984b709", "b921b045-1df0-41c3-af44-4c6f280d3fae":
		return "系统分区"
	case "0657fd6d-a4ab-43c4-84e5-0933c84b4f4f", "0x82":
		return "交换分区"
	}
	if tags["TYPE"] == "swap" {
		return "交换分区"
	}
	if tags["PART_ENTRY_SCHEME"] == "dos" && flags&0x80 != 0 || tags["PART_ENTRY_SCHEME"] == "gpt" && flags&4 != 0 {
		return "引导分区"
	}
	for _, name := range []string{tags["LABEL"], tags["PART_ENTRY_NAME"]} {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "efi", "efi system partition", "esp", "boot", "bios_grub", "bios boot", "grub", "/boot", "/boot/efi":
			return "引导分区"
		case "root", "rootfs", "cloudimg-rootfs", "/":
			return "系统分区"
		}
	}
	return ""
}

// 仅普通 Linux 和通用数据分区允许单独管理，保留 LVM、RAID、扩展分区及其他专用类型。
func isDataPartition(kind string) bool {
	switch strings.ToLower(kind) {
	case "0fc63daf-8483-4772-8e79-3d69d8477de4", "ebd0a0a2-b9e5-4433-87c0-68b6b72699c7", "0x83", "0x7", "0xb", "0xc", "0xe":
		return true
	default:
		return false
	}
}

func (a *App) diskSystemPath(path string) string {
	path = filepath.Clean(path)
	if path == "/" || path == "/home" || path == "/opt" ||
		(a.Root != "" && (path == a.Root || strings.HasPrefix(a.Root, path+"/") || strings.HasPrefix(path, a.Root+"/"))) {
		return "系统分区"
	}
	top, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	switch top {
	case "boot", "efi":
		return "引导分区"
	case "etc", "usr", "var", "lib", "lib32", "lib64", "bin", "sbin", "root", "dev", "proc", "sys", "run", "tmp":
		return "系统分区"
	}
	return ""
}

func (v diskVolume) matchesSource(source, partLabel string) bool {
	if strings.HasPrefix(source, "/dev/") {
		if source == v.Path {
			return true
		}
		real, err := filepath.EvalSymlinks(source)
		if err == nil && real == v.Path {
			return true
		}
		if suffix, ok := strings.CutPrefix(source, "/dev/disk/by-"); ok {
			key, value, _ := strings.Cut(suffix, "/")
			source = strings.ToUpper(key) + "=" + value
		}
	}
	key, value, _ := strings.Cut(source, "=")
	value = strings.Trim(value, `"'`)
	if value == "" {
		return false
	}
	switch key {
	case "UUID":
		return strings.EqualFold(value, v.UUID)
	case "PARTUUID":
		return strings.EqualFold(value, v.PartUUID)
	case "LABEL":
		return value == v.Label
	case "PARTLABEL":
		return value == partLabel
	}
	return false
}

// 只使用完整且按 MiB 对齐的空闲区间，不能把两段空闲空间合并成一个分区。
func (a *App) readDiskFree(ctx context.Context, d *serverDisk) error {
	if d.sector <= 0 || diskMiB%d.sector != 0 {
		return errors.New("无法识别磁盘扇区大小")
	}
	if d.Table == "" {
		out, err := a.Command(ctx, "wipefs", "--noheadings", "--output", "TYPE", d.Path)
		if err != nil || len(strings.TrimSpace(string(out))) != 0 {
			return errors.New("无法确认磁盘为空")
		}
		// 新建 GPT 时为首尾的分区表各留出 1 MiB。
		if size := d.Size/diskMiB - 2; size > 0 {
			d.Free = append(d.Free, diskExtent{Start: 1, Size: size})
		}
		return nil
	}
	out, err := a.Command(ctx, "parted", "--machine", "--script", d.Path, "unit", "B", "print", "free")
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("缺少 parted，暂时无法分区")
	}
	if err != nil {
		return errors.New("无法读取未分配空间")
	}
	var free []diskExtent
	count := 0
	mismatch := errors.New("分区表和设备信息不一致")
	for line := range strings.SplitSeq(string(out), "\n") {
		if line == "" || line == "BYT;" || strings.HasPrefix(line, d.Path+":") {
			continue
		}
		fields := strings.SplitN(strings.TrimSuffix(line, ";"), ":", 5)
		if len(fields) != 5 {
			return mismatch
		}
		start, e1 := strconv.ParseInt(strings.TrimSuffix(fields[1], "B"), 10, 64)
		size, e2 := strconv.ParseInt(strings.TrimSuffix(fields[3], "B"), 10, 64)
		if e1 != nil || e2 != nil || start < 0 || size <= 0 || size > d.Size-start {
			return mismatch
		}
		if fields[4] == "free" {
			first, end := (start+diskMiB-1)/diskMiB, (start+size)/diskMiB
			if first < end && (d.Table != "dos" || len(d.Volumes) < 4) {
				free = append(free, diskExtent{Start: first, Size: end - first})
			}
			continue
		}
		number, err := strconv.Atoi(fields[0])
		if err != nil || !slices.ContainsFunc(d.Volumes, func(v diskVolume) bool {
			return v.number == number && v.Start == start && v.Size == size
		}) {
			return mismatch
		}
		count++
	}
	if count != len(d.Volumes) {
		return mismatch
	}
	d.Free = append(d.Free, free...)
	return nil
}
