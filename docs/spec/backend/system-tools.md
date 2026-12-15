# 按需安装工具

管理员访问 `GET /api/v1/server/tools/{功能}` 查看 `missing_tools`，用 `POST /api/v1/server/tools/{功能}/install` 发起安装。提交时无需请求体。每个功能的命令和软件包由[后端清单](../../../internal/panel/system_tools.go)确定，客户端不能指定软件包或命令参数。

| 功能 | 判定依据 |
| --- | --- |
| `disks`、`swap` | 检查磁盘和交换空间命令，相应状态接口也返回缺失项。 |
| `firewall` | 仅当找不到 `ufw` 时提示安装。原状态接口的 `available` 表示是否可用。安装不触发启用或放行端口。 |
| `time` | 仅当 systemd 报告 `systemd-timesyncd.service` 为 `not-found` 时提示安装。安装后使用 [try-restart](https://manpages.debian.org/bookworm/systemd/systemctl.1.en.html) 刷新正在运行的 `systemd-timedated` 对校时服务的识别。 |
| `dns` | 仅在使用 systemd-resolved 本地代理且找不到 `resolvectl` 时提示安装。 |
| `files`、`overview` | 分别检查 `cp` 和处理器型号读取需要的 `lscpu`。已有处理器型号时概览不显示提示。 |
| `sites`、`certificates` | 网站、域名和访问设置检查 Nginx 和 Certbot，ACME 账户页只检查 Certbot。 |
| `images`、`projects` | 检查 Docker，编排页另查 Compose 插件。镜像列表缺少 Docker 命令时返回 `docker_missing`。安装时根据现有软件源和已安装软件包选择 Docker 官方包或发行版包。 |

接口返回 HTTP 202 和后台操作记录。重复提交同一功能的安装时复用正在执行的任务，最终结果通过 `GET /api/v1/operations/{id}` 获取。执行时重新检测缺失项，合并重复软件包。工具齐全时直接返回，不调用 APT。

Docker 通过 [apt-cache policy](https://manpages.debian.org/bookworm/apt/apt-cache.8.en.html) 获取候选版本。已有发行版 Docker 时沿用该来源。支持 [Docker 官方包](https://docs.docker.com/engine/install/ubuntu/)、Ubuntu 的 `docker-compose-v2` 和 [Debian 13 的 Compose 插件](https://packages.debian.org/trixie/amd64/docker-compose/filelist)。旧版独立的 `docker-compose` 1.x 无法执行 `docker compose`，不会将其作为插件安装。面板不会添加或改写软件源。

[APT 安装选项](https://manpages.debian.org/bookworm/apt/apt-get.8.en.html)包括 `--no-install-recommends`、`--no-remove` 和 `--reinstall`。最后一项用于恢复仍登记为已安装但命令文件丢失的软件包。需要卸载现有软件时终止安装，操作日志保留 APT 的软件包清单。安装后重新检查命令或服务，检查失败时操作标为失败。Supervisor 沿用原安装接口、启动流程和 PID 检查，共用同一套 APT 安装选项。

相关验证见[安装工具验收](../../validation.md#按需安装工具2026-12-16)。
