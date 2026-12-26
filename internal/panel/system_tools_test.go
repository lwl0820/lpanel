package panel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSystemToolInstallDisks(t *testing.T) {
	a, root := testApp(t)
	const route = "/api/v1/server/tools/disks/install"
	if w := call(a, "POST", route, "", nil); w.Code != 401 {
		t.Fatalf("未登录安装返回 %d", w.Code)
	}
	login := call(a, "POST", "/api/v1/auth/login", `{"username":"管理员","password":"test-password"}`, nil)
	cookie := login.Result().Cookies()[0]
	if w := call(a, "POST", "/api/v1/server/tools/other/install", "", cookie); w.Code != 404 {
		t.Fatalf("未登记的功能返回 %d", w.Code)
	}
	t.Setenv("PATH", root)
	provide := func(names ...string) error {
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(root, name), nil, 0755); err != nil {
				return err
			}
		}
		return nil
	}
	if err := provide("wipefs", "mkfs.ext4", "mount", "umount"); err != nil {
		t.Fatal(err)
	}
	w := call(a, "GET", "/api/v1/server/disks", "", cookie)
	var state diskState
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || w.Code != 200 || state.Disks == nil ||
		!slices.Equal(state.MissingTools, []string{"lsblk", "blkid", "parted", "mkfs.xfs"}) {
		t.Fatalf("缺少 lsblk 时仍应提供安装入口：%s", w.Body.String())
	}
	// 页面打开后已补装 parted，同属 util-linux 的命令只需安装一次。
	if err := provide("parted"); err != nil {
		t.Fatal(err)
	}
	calls := make(chan string, 4)
	a.Command = func(_ context.Context, name string, args ...string) ([]byte, error) {
		cmd := name + " " + strings.Join(args, " ")
		calls <- cmd
		switch cmd {
		case "apt-get update":
			return nil, nil
		case "apt-get install -y --no-install-recommends --no-remove --reinstall util-linux xfsprogs":
			return []byte("安装完成"), provide("lsblk", "blkid", "mkfs.xfs")
		}
		return nil, fmt.Errorf("意外执行 %s", cmd)
	}
	w = call(a, "POST", route, `{"packages":["other"]}`, cookie)
	var op Operation
	if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil || w.Code != 202 {
		t.Fatal(w.Body.String())
	}
	waitProjectOperationStatus(t, a, op.ID, "success")
	if _, err := a.installMissingTools(t.Context(), "disks"); err != nil || len(calls) != 2 {
		t.Fatalf("工具齐全后不应再次安装：%v，命令次数 %d", err, len(calls))
	}
}

func TestSystemToolLogRotation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	if err := os.WriteFile(filepath.Join(root, "gzip"), nil, 0755); err != nil {
		t.Fatal(err)
	}
	active, installs := false, 0
	a := App{Command: func(_ context.Context, name string, args ...string) ([]byte, error) {
		cmd := name + " " + strings.Join(args, " ")
		switch cmd {
		case "apt-get update":
		case "apt-get install -y --no-install-recommends --no-remove --reinstall logrotate":
			installs++
			return nil, os.WriteFile(filepath.Join(root, "logrotate"), nil, 0755)
		case "systemctl is-active --quiet logrotate.timer":
			if !active {
				return nil, errors.New("未运行")
			}
		case "systemctl enable --now logrotate.timer":
			active = true
		default:
			return nil, fmt.Errorf("意外执行 %s", cmd)
		}
		return nil, nil
	}}
	// 首次补装工具。之后只有定时器被停用时，不需要再次安装软件。
	for range 2 {
		active = false
		if _, err := a.installMissingTools(t.Context(), "statistics"); err != nil || !active || installs != 1 {
			t.Fatalf("启用日志轮换失败：%v，定时器运行 %t，安装 %d 次", err, active, installs)
		}
	}
}

func TestSystemToolInstallConflict(t *testing.T) {
	const conflict = "The following packages will be REMOVED:\n  chrony\nE: Packages need to be removed but remove is disabled."
	a := App{Command: func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name + " " + strings.Join(args, " ") {
		case "apt-get update":
			return nil, nil
		case "apt-get install -y --no-install-recommends --no-remove --reinstall systemd-timesyncd":
			return []byte(conflict), errors.New("exit status 100")
		default:
			t.Fatalf("意外命令 %s %v", name, args)
			return nil, nil
		}
	}}
	log, err := a.installToolPackages(t.Context(), "systemd-timesyncd")
	if err == nil || !strings.Contains(err.Error(), "需要卸载") || log != conflict {
		t.Fatalf("应说明已停止安装并保留软件包清单：%v %q", err, log)
	}
}

func TestSystemToolRecheckFirewall(t *testing.T) {
	a := App{Command: func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name + " " + strings.Join(args, " ") {
		case "ufw status":
			return nil, exec.ErrNotFound
		case "apt-get update", "apt-get install -y --no-install-recommends --no-remove --reinstall ufw":
			return []byte("软件包已是最新版本"), nil
		default:
			t.Fatalf("不应启用防火墙或修改规则：%s %v", name, args)
			return nil, nil
		}
	}}
	log, err := a.installMissingTools(t.Context(), "firewall")
	if err == nil || !strings.Contains(err.Error(), "仍缺少 ufw") || log == "" {
		t.Fatalf("命令仍缺失时不应报告安装成功：%v %q", err, log)
	}
}

func TestSystemToolTimeServiceMasked(t *testing.T) {
	a := App{Command: func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name {
		case "timedatectl":
			return []byte("Timezone=UTC\nNTP=no\n"), nil
		case "systemctl":
			return []byte("LoadState=masked\n"), nil
		default:
			t.Fatalf("服务被屏蔽时不应尝试安装：%s %v", name, args)
			return nil, nil
		}
	}}
	state, err := a.readServerTime(t.Context())
	if err != nil || len(state.MissingTools) != 0 || state.CanSyncNow || state.Message == "" {
		t.Fatalf("服务被屏蔽时应保留状态说明：%+v %v", state, err)
	}
	if _, err := a.installMissingTools(t.Context(), "time"); err == nil {
		t.Fatal("无法确认服务可用时不应报告成功")
	}
}

func TestSystemToolTimeRefresh(t *testing.T) {
	installed, refreshed := false, false
	a := App{Command: func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch name + " " + args[0] {
		case "systemctl show":
			if !installed {
				return []byte("LoadState=not-found\n"), nil
			}
			return []byte("LoadState=loaded\n"), nil
		case "apt-get update":
			return nil, nil
		case "apt-get install":
			installed = true
			return nil, nil
		case "systemctl try-restart":
			refreshed = installed && slices.Equal(args, []string{"try-restart", "systemd-timedated.service"})
			return nil, nil
		default:
			t.Fatalf("意外命令 %s %v", name, args)
			return nil, nil
		}
	}}
	if _, err := a.installMissingTools(t.Context(), "time"); err != nil || !refreshed {
		t.Fatalf("安装后没有刷新系统时间管理服务：%v", err)
	}
}

func TestSystemToolDockerPackages(t *testing.T) {
	const official = "docker-ce:\n  Candidate: 5:29.0\ndocker-compose-plugin:\n  Candidate: 5.0\n"
	const distribution = "docker.io:\n  Installed: (none)\n  Candidate: 26.1\n"
	all := []string{"docker-ce", "docker-compose-plugin"}
	compose := []string{"docker-compose-plugin"}
	for _, tc := range []struct {
		name, policy    string
		requested, want []string
	}{
		{"官方源", official + distribution, all, []string{"docker-ce", "docker-ce-cli", "docker-compose-plugin"}},
		{"Ubuntu 已有 Docker", official + "docker.io:\n  Installed: 24.0\n  Candidate: 24.0\ndocker-compose-v2:\n  Candidate: 2.24\n", compose, []string{"docker-compose-v2"}},
		{"Debian 独立客户端", distribution + "docker-cli:\n  Candidate: 26.1\ndocker-compose:\n  Candidate: 2.26\n", all, []string{"docker.io", "docker-cli", "docker-compose"}},
		{"旧的独立 Compose 命令不能作为插件", distribution + "docker-compose:\n  Candidate: 1.29\n", compose, nil},
	} {
		got, err := dockerToolPackages(tc.policy, tc.requested)
		if (err != nil) != (tc.want == nil) || !slices.Equal(got, tc.want) {
			t.Errorf("%s 选择了 %v，期望 %v：%v", tc.name, got, tc.want, err)
		}
	}
}
