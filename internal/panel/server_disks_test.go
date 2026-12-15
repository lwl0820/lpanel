package panel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const diskTestDataType = "0fc63daf-8483-4772-8e79-3d69d8477de4"

func TestServerDisksProtectedAPI(t *testing.T) {
	a, root := testApp(t)
	a.fstabPath = filepath.Join(root, "fstab")
	if err := os.WriteFile(a.fstabPath, []byte("PARTUUID=boot-id /boot ext4 defaults 0 2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	const route = "/api/v1/server/disks"
	for _, action := range []string{"", "/format", "/delete", "/create", "/mount", "/unmount"} {
		method := "POST"
		if action == "" {
			method = "GET"
		}
		if w := call(a, method, route+action, "{}", nil); w.Code != 401 {
			t.Fatalf("未登录 %s 返回 %d", action, w.Code)
		}
	}
	login := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil)
	cookie := login.Result().Cookies()[0]
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "lsblk":
			return []byte(`{"blockdevices":[{"name":"disk-test","path":"/dev/vda","type":"disk","size":1073741824,"log-sec":512,"children":[
				{"path":"/dev/vda1","type":"part","mountpoints":[null]},
				{"path":"/dev/vda2","type":"part"},
				{"path":"/dev/vda3","type":"part","children":[{"type":"crypt","children":[{"type":"lvm","mountpoints":["/"]}]}]},
				{"path":"/dev/vda4","type":"part"},
				{"path":"/dev/vda5","type":"part","mountpoints":["/data"]},
				{"path":"/dev/vda6","type":"part"}
			]}]}`), nil
		case "blkid":
			path := args[len(args)-1]
			if path == "/dev/vda" {
				return []byte("PTTYPE=gpt\n"), nil
			}
			n := strings.TrimPrefix(path, "/dev/vda")
			kind := diskTestDataType
			switch n {
			case "1":
				kind = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"
			case "2":
				kind = "21686148-6449-6e6f-744e-656564454649"
			}
			out := fmt.Sprintf("PART_ENTRY_SCHEME=gpt\nPART_ENTRY_NUMBER=%s\nPART_ENTRY_OFFSET=2048\nPART_ENTRY_TYPE=%s\nTYPE=ext4\n", n, kind)
			if n == "4" {
				out += "PART_ENTRY_UUID=boot-id\n"
			}
			return []byte(out), nil
		}
		t.Errorf("受保护的目标触发了命令 %s %v", name, args)
		return nil, errors.New("禁止写入")
	}
	w := call(a, "GET", route, "", cookie)
	var state diskState
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || len(state.Disks) != 1 {
		t.Fatalf("读取磁盘：%v %s", err, w.Body)
	}
	disk := state.Disks[0]
	if disk.TableLock == "" || len(disk.Free) != 0 || len(disk.Volumes) != 6 {
		t.Fatalf("未保护分区表：%+v", disk)
	}
	for i, role := range []string{"EFI 引导分区", "BIOS 引导分区", "系统分区", "引导分区"} {
		if v := disk.Volumes[i]; v.Protection != role || len(v.Actions) > 0 {
			t.Fatalf("受保护分区识别错误：%+v", v)
		}
	}
	if !slices.Equal(disk.Volumes[4].Actions, []string{"unmount"}) ||
		!slices.Equal(disk.Volumes[5].Actions, []string{"mount", "format"}) {
		t.Fatalf("同盘数据分区操作错误：%+v", disk.Volumes[4:])
	}
	for _, tc := range []struct{ action, path string }{
		{"format", "/dev/vda1"}, {"delete", "/dev/vda2"}, {"unmount", "/dev/vda3"},
		{"mount", "/dev/vda4"}, {"format", "/dev/vda5"}, {"delete", "/dev/vda6"},
		{"create", ""}, {"format", "/dev/vda"}, {"delete", "/dev/other"},
	} {
		body, _ := json.Marshal(diskRequest{Disk: disk.Path, Version: disk.Version, Path: tc.path, Confirmed: true, Filesystem: "ext4", Start: 1, Size: 10, MountPoint: "/mnt/data"})
		w := call(a, "POST", route+"/"+tc.action, string(body), cookie)
		var op Operation
		if err := json.Unmarshal(w.Body.Bytes(), &op); w.Code != 202 || err != nil || op.ID == "" {
			t.Fatalf("提交失败：%s", w.Body)
		}
		waitProjectOperationStatus(t, a, op.ID, "failed")
	}
	for _, tc := range []struct{ action, extra string }{
		{"mount", `"mount_point":"/boot/efi"`}, {"mount", `"mount_point":"/mnt/../usr"`},
		{"format", `"filesystem":"ext4"`}, {"format", `"confirmed":true,"filesystem":"custom"`}, {"delete", `"confirmed":false`},
	} {
		body := fmt.Sprintf(`{"disk":"/dev/vda","version":%q,"path":"/dev/vda6",%s}`, disk.Version, tc.extra)
		if w := call(a, "POST", route+"/"+tc.action, body, cookie); w.Code != 400 {
			t.Fatalf("无效请求 %s 返回 %d", body, w.Code)
		}
	}
}

func TestServerDiskDeviceChangeAndFreeSpace(t *testing.T) {
	a := &App{Root: "/opt/lpanel", fstabPath: filepath.Join(t.TempDir(), "fstab")}
	if err := os.WriteFile(a.fstabPath, nil, 0644); err != nil {
		t.Fatal(err)
	}
	serial, partID := "old", "one"
	var writes [][]string
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "lsblk":
			return fmt.Appendf(nil, `{"blockdevices":[{"name":"disk-test","path":"/dev/nvme1n1","serial":%q,"type":"disk","size":134217728,"log-sec":4096,
			"children":[{"type":"part","path":"/dev/nvme1n1p7","size":33554432}]}]}`, serial), nil
		case "blkid":
			if args[len(args)-1] == "/dev/nvme1n1" {
				return []byte("PTTYPE=gpt\n"), nil
			}
			return []byte("PART_ENTRY_SCHEME=gpt\nPART_ENTRY_NUMBER=7\nPART_ENTRY_OFFSET=65536\nPART_ENTRY_TYPE=" + diskTestDataType + "\nPART_ENTRY_UUID=" + partID), nil
		case "parted":
			if args[0] == "--machine" {
				return []byte("BYT;\n/dev/nvme1n1:134217728B:nvme:4096:4096:gpt::;\n" +
					"1:24576B:33554431B:33529856B:free;\n7:33554432B:67108863B:33554432B::data:;\n1:67108864B:134197247B:67088384B:free;\n"), nil
			}
		}
		writes = append(writes, append([]string{name}, args...))
		return nil, nil
	}
	state, err := a.readServerDisks(t.Context(), "")
	if err != nil || len(state.Disks) != 1 {
		t.Fatalf("读取磁盘失败：%v", err)
	}
	d := state.Disks[0]
	if !slices.Equal(d.Free, []diskExtent{{Start: 1, Size: 31}, {Start: 64, Size: 63}}) {
		t.Fatalf("未按连续空间分段或未对齐：%+v", d.Free)
	}
	input := diskRequest{Disk: d.Path, Version: d.Version, Path: "/dev/nvme1n1p7", Filesystem: "ext4", Confirmed: true}
	serial = "new"
	if _, err := a.changeServerDisk(t.Context(), "format", input); err == nil {
		t.Fatal("同名磁盘换盘后仍可格式化")
	}
	serial, partID = "old", "two"
	if _, err := a.changeServerDisk(t.Context(), "delete", input); err == nil {
		t.Fatal("同名分区更换后仍可删除")
	}
	partID = "one"
	input.Filesystem = "xfs"
	if _, err := a.changeServerDisk(t.Context(), "format", input); err == nil || len(writes) != 0 {
		t.Fatalf("小分区不应调用 XFS 格式化命令：%v %v", writes, err)
	}
	input.Start, input.Size = 1, 32
	if _, err := a.changeServerDisk(t.Context(), "create", input); err == nil || len(writes) != 0 {
		t.Fatalf("越过空闲区间或命中旧设备：%v %v", writes, err)
	}
	input.Start, input.Size = 64, 63
	_, err = a.changeServerDisk(t.Context(), "create", input)
	if err == nil || len(writes) != 1 || !slices.Equal(writes[0], []string{"parted", "--script", d.Path, "mkpart", "primary", "16384s", "32511s"}) {
		t.Fatalf("4K 扇区参数或回读不符时的结果错误：%v %v", writes, err)
	}
}

func TestServerDiskMountConfiguration(t *testing.T) {
	root := t.TempDir()
	a := &App{Root: "/opt/lpanel", fstabPath: filepath.Join(root, "fstab")}
	const initial = "# 系统配置\nUUID=root / ext4 defaults 0 1\n/swapfile none swap sw 0 0\n"
	if err := os.WriteFile(a.fstabPath, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}
	point := filepath.Join(root, "数据 文件")
	var mounted string
	busy := false
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "lsblk":
			return fmt.Appendf(nil, `{"blockdevices":[{"name":"disk-test","path":"/dev/vdb","size":1073741824,"type":"disk","mountpoints":[%q]}]}`, mounted), nil
		case "blkid":
			return []byte("TYPE=ext4\nUUID=project-data\n"), nil
		case "mount":
			if !slices.Equal(args, []string{"--target", point, "--source", "/dev/vdb"}) {
				t.Fatalf("挂载参数错误：%v", args)
			}
			mounted = point
		case "umount":
			if busy {
				return []byte("busy"), errors.New("无法卸载")
			}
			mounted = ""
		default:
			t.Fatalf("已有文件系统的整盘不应执行 %s %v", name, args)
		}
		return nil, nil
	}
	read := func() serverDisk {
		t.Helper()
		state, err := a.readServerDisks(t.Context(), "")
		if err != nil || len(state.Disks) != 1 {
			t.Fatalf("读取失败：%v", err)
		}
		return state.Disks[0]
	}
	d := read()
	if len(d.Free) != 0 || !slices.Equal(d.Volumes[0].Actions, []string{"mount"}) {
		t.Fatalf("整盘文件系统被当作空盘：%+v", d)
	}
	input := diskRequest{Disk: d.Path, Path: d.Path, Version: d.Version, MountPoint: root, AutoMount: true}
	if _, err := a.changeServerDisk(t.Context(), "mount", input); err == nil {
		t.Fatal("允许覆盖非空目录")
	}
	link := filepath.Join(root, "引导区")
	if err := os.Symlink("/boot", link); err != nil {
		t.Fatal(err)
	}
	input.MountPoint = link
	if _, err := a.changeServerDisk(t.Context(), "mount", input); err == nil {
		t.Fatal("允许挂载到指向引导目录的符号链接")
	}
	input.MountPoint = point
	if _, err := a.changeServerDisk(t.Context(), "mount", input); err != nil {
		t.Fatal(err)
	}
	d = read()
	if !d.Volumes[0].Managed || d.Volumes[0].Configured != point {
		t.Fatalf("未识别带空格的配置：%+v", d)
	}
	input.Version = d.Version
	busy = true
	if _, err := a.changeServerDisk(t.Context(), "unmount", input); err == nil || !read().Volumes[0].Managed {
		t.Fatal("卸载失败时应保留自动挂载")
	}
	busy = false
	if _, err := a.changeServerDisk(t.Context(), "unmount", input); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(a.fstabPath); err != nil || string(raw) != initial {
		t.Fatalf("改动了无关开机配置：%s %v", raw, err)
	}
}

func TestServerDiskBootAndReservedTypes(t *testing.T) {
	a := &App{Root: "/opt/lpanel"}
	for _, tc := range []struct{ kind, scheme, flags, fs, role string }{
		{"0x83", "dos", "0x80", "ext4", "引导分区"},
		{diskTestDataType, "gpt", "0x4", "ext4", "引导分区"},
		{"bc13c2ff-59e6-4262-a352-b275fd6f7172", "gpt", "", "ext4", "引导分区"},
		{"b921b045-1df0-41c3-af44-4c6f280d3fae", "gpt", "", "ext4", "系统分区"},
		{diskTestDataType, "gpt", "", "swap", "交换分区"},
		{diskTestDataType, "gpt", "", "crypto_LUKS", "特殊文件系统"},
		{"0xf", "dos", "", "", "专用分区"},
	} {
		tags := map[string]string{"PART_ENTRY_TYPE": tc.kind, "PART_ENTRY_SCHEME": tc.scheme, "PART_ENTRY_FLAGS": tc.flags, "TYPE": tc.fs}
		v := a.inspectVolume(diskBlock{Type: "part"}, tags, "")
		if v.Protection != tc.role {
			t.Errorf("分区 %v 未按预期保护：%s", tc, v.Protection)
		}
	}
}

func TestServerDiskMBRPartUUID(t *testing.T) {
	disk := diskBlock{Name: "disk-test", Path: "/dev/vdc", Type: "disk", Sector: 512, Size: 256 * diskMiB,
		Children: []diskBlock{
			{Type: "part", Path: "/dev/vdc1", Size: 63 * diskMiB},
			{Type: "part", Path: "/dev/vdc2", Size: 64 * diskMiB},
		}}
	a := &App{Root: "/opt/lpanel"}
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "parted" && args[0] == "--machine" {
			return []byte("BYT;\n1:1048576B:67108863B:66060288B:::;\n2:67108864B:134217727B:67108864B:::;\n1:134217728B:268435455B:134217728B:free;\n"), nil
		}
		if name != "blkid" {
			t.Fatalf("意外的命令 %s %v", name, args)
		}
		switch args[len(args)-1] {
		case "/dev/vdc":
			return []byte("PTTYPE=dos\n"), nil
		case "/dev/vdc1":
			if slices.Contains(args, "--no-encoding") {
				return []byte("照片 01\n"), nil
			}
			return []byte("PART_ENTRY_SCHEME=dos\nPART_ENTRY_TYPE=0x83\nPART_ENTRY_NUMBER=1\nPART_ENTRY_OFFSET=2048\n" +
				"TYPE=ext4\nLABEL=M-gM-^EM-\\'M-gM-^IM-^G\\ 01\nUUID=album\nPART_ENTRY_UUID=c92ea18b-01\n"), nil
		default:
			return []byte("PART_ENTRY_SCHEME=dos\nPART_ENTRY_TYPE=0x83\nPART_ENTRY_NUMBER=2\nPART_ENTRY_OFFSET=131072\n"), nil
		}
	}
	for _, source := range []string{"PARTUUID=c92ea18b-01", "/dev/disk/by-partuuid/c92ea18b-01"} {
		d := a.inspectDisk(t.Context(), disk, source+" /mnt/album ext4 defaults 0 2\n")
		if d.TableLock == "" || len(d.Free) != 0 || !slices.Equal(d.Volumes[0].Actions, []string{"mount"}) ||
			!slices.Equal(d.Volumes[1].Actions, []string{"format"}) {
			t.Fatalf("%s 应锁定整张分区表并保留现有分区的独立操作：%+v", source, d)
		}
	}
	d := a.inspectDisk(t.Context(), disk, "UUID=album /mnt/album ext4 defaults 0 2\n")
	if d.TableLock != "" || len(d.Free) != 1 || !slices.Contains(d.Volumes[1].Actions, "delete") {
		t.Fatalf("按文件系统 UUID 挂载不应锁定 MBR：%+v", d)
	}
	d = a.inspectDisk(t.Context(), disk, "LABEL=照片\\04001 /boot ext4 defaults 0 2\n")
	if v := d.Volumes[0]; v.Label != "照片 01" || v.Protection != "引导分区" || len(v.Actions) > 0 {
		t.Fatalf("未识别按中文卷标挂载的引导分区：%+v", v)
	}
}
