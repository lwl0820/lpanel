# LPanel

使用 Go、Vue 3 和 Element Plus 编写的中文服务器管理面板。Nginx 提供前端和网站访问入口，面板通过 Docker Compose 部署应用，通过 Let’s Encrypt 管理 HTTPS 证书。

## 主要功能

- 安装时设置初始管理员、密码和访问端口。在「安全中心」添加管理员或只读成员、绑定验证器、管理登录会话和访问 IP。账号或密码输错后，同一 IP 需要填写图片验证码，成功登录后恢复免图片验证码。
- 「[节点管理](docs/install.md#管理多台服务器)」由主面板（Hub）生成一键安装命令。接入从节点（Agent）后，可对比服务器用量、切换服务器管理业务、批量升级或解除接入。
- 「全局总览」汇总主面板和各节点的在线状态、资源、今日流量和异常项，支持监控大屏。按 Ctrl + K（Mac 上按 ⌘ + K）可查找页面，也可以输入域名、应用名，在所有节点查找对应资源。
- 「[批量运维](docs/operations.md#批量运维)」按分组和标签选择目标，支持跨机迁移、部署应用、上传文件、修改配置、执行任务和分批升级。执行前核对目标，执行后逐台查看结果。
- 「[备份与恢复](docs/operations.md#备份与恢复)」支持网站、编排项目、程序、Docker 数据卷、数据库、文件和面板业务配置。可保存到本机、S3、WebDAV 或其他节点，按计划备份，也可跨机恢复。
- 「计划任务」支持定时运行脚本、重启服务、清理日志、访问网址和执行备份。通过「监控告警」配置资源、网站、证书、程序和节点离线提醒，使用邮件、Telegram 或 Webhook 接收通知。
- 「数据库」连接已有 MySQL、PostgreSQL、Redis 实例，管理库、用户和权限，支持导入、导出及备份。
- 「网络流量」按网卡查看上下行速率、日用量和月用量。「网站统计」按域名查看请求、流量、访客 IP、热门路径和状态码。原始访问日志每天轮换，默认保留 7 天，可在每台服务器的「访问日志设置」中修改。
- 「终端」可在多个标签页中同时操作主面板、从节点和运行中的容器。「系统服务」管理 systemd 服务和开机启动。「日志中心」查看登录、操作、系统、服务、Nginx 和容器日志。
- 缺少工具时，可在对应页面[一键安装](docs/install.md#安装缺少的工具)。面板会核对安装结果，如果需要卸载已有软件，安装会停止并显示原因。
- 「文件管理」从宿主机根目录浏览文件，支持搜索当前目录、全选匹配项、新建目录、下载、编辑文本、重命名，以及批量删除、复制、剪切和修改权限。删除文件夹会一并删除其中的内容。权限和所有者可在同一弹窗中修改，并可选择应用到子文件和子文件夹。支持在目录间粘贴服务器文件，也可选取、拖入或粘贴本机文件上传到当前目录。上传按分片传输，逐个文件显示进度。可将多个文件或文件夹压缩为 ZIP，压缩包名称可改；解压时可使用当前目录或指定其他目录。
- 「主机配置 → [磁盘管理](docs/install.md#管理磁盘)」按磁盘查看分区和未分配空间，支持创建、删除分区，格式化为 Ext4 或 XFS，挂载、卸载及设置开机自动挂载。系统和引导分区只读，操作前会重新核对设备和分区信息。
- 「主机配置 → 防火墙」查看本机 UFW 状态、启停防火墙并维护入站端口规则。启用前自动检查当前面板端口，不自动开放 SSH。
- 「主机配置 → 交换空间」逐项查看交换文件和只读交换分区，可新建独立文件、调整或停用面板创建的文件，也可删除选中的系统交换文件。
- 「主机配置 → 时区与时间同步」显示服务器当地时间，支持更换时区、开关自动校时，以及通过 systemd-timesyncd 立即同步一次。
- 「主机配置 → DNS 设置」可查看和修改整台服务器默认使用的一组 DNS 地址，并恢复首次修改前的设置。
- 「概览」集中显示 CPU、内存和磁盘用量、处理器信息与系统平均负载，可查看最近 30 天的资源趋势。「实时进程」支持按名称、PID 或可执行文件路径搜索，点击进程名可查看工作目录和命令行参数。列表可按资源用量排序，也可暂停自动刷新。
- 「程序管理」通过 Supervisor 托管宿主机上的二进制和可执行脚本。左侧选择程序，右侧查看主进程资源、实时日志或修改启动设置。「打开目录」进入现有文件管理，点击监听端口可在现有域名弹窗绑定域名及申请证书。
- Compose 配置与环境变量输入、端口扫描、部署、启停、重启、状态及日志。
- 在「应用与网站 → 编排项目」展开项目，可单独启动、停止容器或查看日志。选择项目行的「更多操作 → 升级镜像」会按当前配置强制拉取镜像，并重建镜像有变化的运行中服务。已停止的服务保持停止。切换到「镜像管理」可查看、删除本地镜像，或清理未被任何容器使用的镜像。
- 在「编排项目」导出项目后，可在另一台面板导入 ZIP 压缩包。压缩包包含自定义端口列表，以及项目目录里的配置、隐藏文件（包括 `.env`）和数据。目标面板恢复文件后立即部署。Docker 命名卷、镜像、目录外的挂载数据和面板域名绑定需另行迁移。若目录中有符号链接、实际挂载点或特殊文件，导出会提示处理。
- 为 HTTP/HTTPS 应用绑定域名，支持 WebSocket。在「应用与网站 → 编排项目」打开项目行的「更多操作 → 绑定域名」，或从「域名与证书」选择项目。弹窗会列出运行中服务的实际端口映射，以及该项目 host 网络服务正在监听的 TCP 端口。选择端口和上游协议即可绑定。需要手动指定端口时，可在项目编辑页的「服务端口」中添加并保存。已有绑定可在「域名与证书 → 对应域名的更多操作 → 编辑」中更换端口或切换上游协议。同一域名继续使用现有证书。
- 静态网站支持一次绑定多个主机名、设置网站备注、为普通域名自动申请 HTTPS 证书，以及单页应用路由回退。
- 在「域名与证书 → [DNS 账户](#自动添加域名解析)」接入阿里云、腾讯云、DNSPod 或 Cloudflare，绑定域名时自动添加解析。
- 域名旁勾选自动申请证书，签发成功后启用 HTTPS，并自动续期。
- 检查 GitHub Releases 正式版本，支持手动升级和自动更新。升级会应用新版的托管 Nginx 配置，失败时恢复上一版程序。
- 一键安装，支持安装时绑定域名并签发面板证书。

## 切换界面风格

打开右上角的「面板设置 → 界面风格」，或按 Ctrl + K（Mac 上按 ⌘ + K）搜索「界面风格」。选择后立即生效，刷新页面、切换节点时沿用当前浏览器中的选择。只读成员可通过顶部的「界面风格」按钮切换。

| 风格 | 使用方式 |
| --- | --- |
| A · 分组侧栏（默认） | 常用工具直接显示在左侧，点击分组展开其他功能。 |
| B · 横向导航 | 在顶部选择分类，在第二行打开页面。适合查看宽表格。 |
| C · 多标签工作台 | 在标签间切换程序、文件等页面。底部可打开终端或日志中心。收起终端会保留连接，点击关闭按钮结束会话。 |
| D · 节点树 | 点击服务器切换到同一工具。文件路径、程序等选择只在原服务器上有效。 |
| E · 待办优先 | 在概览集中处理证书和更新事项，并从常用操作进入管理页面。 |

工作台首次使用深色，单独记住明暗选择。其余风格沿用原来的明暗偏好。窄屏下可从左上角菜单进入全部功能，工作台底部工具会展开至全屏，点击「收起」即可回到原页面。

工作台会记住标签中选中的程序和文件夹。切换标签前请保存正在编辑的内容。刷新页面、切换服务器或切换到其他风格会结束工作台中的终端连接。

## 运行方式

面板以 Go 二进制运行，由 systemd 管理。Nginx、Docker 和 Compose v2 运行在宿主机，数据使用本地 SQLite 保存。安装根目录为 `/opt/lpanel`，程序和前端按版本放在 `releases/` 中，`current` 指向运行版本，持久化数据放在 `data/`。

新建静态网站时，至少填写一个主机名，每行填写一个。网站标识默认取第一个主机名，可改成其他未使用的标识。网页目录留空时，面板会按标识在 `/opt/lpanel/sites/` 下创建目录，并将不适合用作文件名的字符替换为下划线。例如标识 `*.example.com` 会生成 `_.example.com`。也可以指定已有目录。创建后可在网站列表查看完整路径。

目标系统为 Debian 12/13、Ubuntu 22.04/24.04/26.04 LTS，目标架构为 amd64 和 arm64。实际验证结果以交付记录为准。

面板默认访问端口为 `8443`。未申请证书时使用 `http://服务器地址:端口`；面板域名签发证书成功后使用 `https://面板域名:端口`。业务网站使用标准的 80/443 端口。

## 管理多台服务器

给主面板启用 HTTPS，在「节点管理 → 添加节点」填写名称和从服务器能访问的主面板地址。复制安装命令，以 root 身份在从服务器上执行。新服务器会自动安装面板，已有兼容版本会保留账号和数据。每台服务器使用一条独立的命令。

节点上线后，点击「进入管理」操作对应服务器。顶部显示当前节点，可以切换服务器或返回主面板。勾选多台节点可批量升级或删除。删除只解除主面板对它们的管理，远端面板和业务数据都会保留。[安装条件、接入和故障处理](docs/install.md#管理多台服务器)

使用跨机恢复、终端和资源清单前，请将主面板和从节点都升级到包含这些功能的版本。操作步骤和备份范围见[多机运维指南](docs/operations.md)。

## 通过 MCP 连接 Agent

1. 登录「面板设置」，在「MCP 接入」中填写 Agent 名称，签发令牌。复制并保存令牌，明文仅在签发时显示一次。
2. 开启「启用 MCP」，复制连接地址。公网部署请先为面板启用 HTTPS，使用带实际面板端口的 HTTPS 地址。
3. 在支持自定义请求头的 MCP 客户端选择 Streamable HTTP，填入连接地址，并设置请求头 `Authorization: Bearer <令牌>`。连接后刷新工具列表即可使用。

每枚令牌都能管理宿主机文件、程序、Compose 项目、容器、静态网站、域名和证书。文件访问范围与面板管理员相同。可以单独撤销某个 Agent 的令牌，也可以关闭 MCP，阻止所有 Agent 的后续请求。已提交的后台操作继续按面板原有流程执行。各版本支持的工具、部署结果的查询方法及尚未覆盖的操作见 [MCP 功能清单](docs/mcp-capabilities.md)。

## 宿主机程序

首次打开「程序管理」时，如果提示 Supervisor 未就绪，点击「安装并启动 Supervisor」。面板会按需从 Debian 或 Ubuntu 的软件源安装软件包，启动服务并设置开机自启。连接成功后提示自动消失，失败时可查看日志并重试。

新建程序后点击「打开目录」上传文件，回到「启动设置」填写入口相对路径、参数及已有系统用户，再点击「启动」。建议为业务程序使用非特权账户。运行指标和监听端口来自 Supervisor 报告的主进程。浏览器断开后，Supervisor 仍会托管程序。

每个程序可分别设置「开机自启」和「退出后自动重启」。默认关闭开机自启，开启退出后自动重启，升级已有程序时沿用这两个默认值。开机自启随 Supervisor 启动生效。自动重启适用于程序自行退出或崩溃，手动停止后保持关闭。保存设置不会打断当前进程，重启程序后应用新设置。复制出的程序默认停止并关闭开机自启。

## 自动添加域名解析

管理多台服务器时，在主面板接入一次 DNS 账户即可。通过主面板切换到任一从节点后，仍使用主面板的账户。域名指向所选节点的公网 IP，网站和证书也保存在该节点。DNS 密钥只保存在主面板。

1. 切换到提供网站服务的服务器，在「面板设置 → 访问设置 → 服务器公网 IP」核对地址。默认自动获取，优先使用网卡的公网 IPv4，其次是公网 IPv6。网卡没有公网地址时，由服务器通过 [ipify](https://www.ipify.org/) 查询出口 IP。若使用弹性公网 IP 或端口映射，出口地址与访问地址不一致，请选择「手动指定」并保存实际访问地址。
2. 在「域名与证书 → DNS 账户」添加服务商凭据，点击「验证并保存」，再用「查看域名」确认要绑定的域名在列表中。保存账户时只查询托管域名，写入解析还需要添加记录的权限。
3. 绑定面板、编排项目、程序或静态网站时保留「自动添加 DNS 解析」。使用 IPv4 地址时添加 A 记录，使用 IPv6 时添加 AAAA 记录。需要手动管理解析时，可以取消本次勾选。

| 服务商 | 账户凭据与所需权限 |
| --- | --- |
| 阿里云 | AccessKey ID 和 AccessKey Secret。授权[查询域名](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-describedomains)、[查询解析](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-describedomainrecords)和[添加记录](https://help.aliyun.com/zh/dns/api-alidns-2015-01-09-adddomainrecord)。 |
| 腾讯云 | SecretId 和 SecretKey。授权 DNSPod [查询域名](https://cloud.tencent.com/document/api/1427/56172)、[查询解析](https://cloud.tencent.com/document/api/1427/56166)和[添加记录](https://cloud.tencent.com/document/api/1427/56180)。 |
| DNSPod | [传统 API 令牌](https://docs.dnspod.cn/account/dnspod-token/)的 ID、Token 和[联系邮箱](https://docs.dnspod.cn/api/api-development-specification/)。使用腾讯云 API 密钥时请选择「腾讯云」。 |
| Cloudflare | API Token 需有目标域名的[区域读取](https://developers.cloudflare.com/api/zones/methods/list/)和 [DNS 编辑](https://developers.cloudflare.com/api/dns/records/methods/create/)权限。新记录默认关闭代理。 |

面板优先匹配最具体的托管域名。例如 `example.com` 和 `dev.example.com` 分开托管时，`api.dev.example.com` 会在后者下添加 `api`。多个账户同时托管同一个域名时，可先暂停多余账户。未匹配到域名时保留本地绑定，请自行确认解析。

同名同类型的记录已指向目标地址时直接复用。已有不同指向、停用记录或 CNAME 冲突时，请在服务商处核对。可在「域名与证书」查看每个域名的处理结果，通过「更多操作」重试或为已有绑定补加解析。每批新绑定和重试都会读取当前公网 IP 设置。修改服务器公网 IP、改名、解绑和删除账户均保留原有记录。

直接登录从节点或使用独立面板时，只使用本机的 DNS 账户。当前登录的面板没有启用账户时，域名仍可绑定，请自行添加解析。凭据保存在该面板的本机数据库中，编辑时留空可保留原值。面板业务配置备份不包含 DNS 账户。

## 域名与证书前提

使用自动解析或自行将域名指向服务器，并在防火墙及云安全组开放公网 80 和实际访问端口。同时勾选自动申请证书时，面板会等待新添加的记录生效，最长等待两分钟。超时后可以等解析生效再单独申请证书。

普通域名的证书通过 80 端口进行 HTTP-01 验证，面板使用自定义端口时也一样。启用 HTTPS 后，请直接访问面板的 HTTPS 地址。面板仅在证书签发或续期需要验证时临时使用 80 端口，托管网站仍可按各自配置使用该端口。静态网站的通配符绑定（如 `*.example.com`）提供 HTTP 访问。

首次签发失败时保留 HTTP 入口，并显示原因；修正解析或端口条件后可重试。已有证书续期失败时，保留当前 HTTPS 配置。

如果提示「443 端口已被占用」，说明 Nginx 无法在该端口启用 HTTPS。可在出错服务器的「终端」运行 `ss -ltnp 'sport = :443'` 查看监听进程，确认用途并处理端口冲突后，到「域名与证书」重试。点击域名下的「查看 Nginx 错误日志」可以查看原始记录。

## 数据保留

新建 Compose 项目时，项目名称也是 `data/projects/` 下的文件夹名称。已有同名文件夹且未被其他项目使用时，可以复用其中的文件。升级前创建的项目继续使用原目录。

删除 Compose 项目时会移除容器、网络、面板绑定以及项目目录根部的 `compose.yaml` 和 `.env`。默认保留目录及其中的其他文件；同名重建时，重新填写配置即可复用保留的业务数据。选择同时删除整个目录时，其中的相对挂载数据也会删除。Docker 命名卷和项目目录外的文件保留。删除静态网站时保留服务器上的内容目录。升级切换程序与前端版本，保留管理员、项目、网站和证书数据。

优先在干净服务器安装。已有可用 Docker 可以复用；发现非本面板管理的 Nginx 或端口冲突时，安装程序提示并停止相关步骤，不覆盖旧配置，不自动迁移其他面板。

## 开发运行

[后端开发规范](docs/spec/backend/index.md) · [前端开发规范](docs/spec/frontend/index.md) · [需求与设计记录](docs/tasks/README.md)

需要 Go 1.27 或更新版本、Node.js 24/26 与 npm。首次准备依赖和工作目录：

```bash
mkdir -p .tmp/go-cache .tmp/go-mod .tmp/build .tmp/npm-cache
export TMPDIR="$PWD/.tmp/build"
export GOTMPDIR="$TMPDIR"
export GOCACHE="$PWD/.tmp/go-cache"
export GOMODCACHE="$PWD/.tmp/go-mod"
export npm_config_cache="$PWD/.tmp/npm-cache"
go mod download
npm --prefix web ci
go build -o .tmp/lpanel ./cmd/lpanel
```

初始化本地账号，密码通过标准输入读取：

```bash
read -r -s -p '管理员密码：' panel_password
printf '\n'
printf '%s\n' "$panel_password" | .tmp/lpanel init --root "$PWD/.tmp/dev-panel" --username admin
unset panel_password
.tmp/lpanel serve --root "$PWD/.tmp/dev-panel"
```

另开终端运行 `npm --prefix web run dev`，通过 Vite 输出的地址访问。开发代理将 API 转发到本机 `127.0.0.1:18080`。开发模式没有安装宿主机 Nginx、Docker 或 Certbot；涉及系统服务的操作需在隔离的完整环境验证。

## 在线一键安装

在 Debian 12/13 或 Ubuntu 22.04/24.04/26.04 LTS 服务器（amd64 或 arm64）上，以 root 用户运行下方命令。服务器需要使用 systemd，能访问 GitHub，并已安装 `curl`。

```bash
curl -fsSL https://raw.githubusercontent.com/lwl0820/lpanel/main/deploy/install.sh -o lpanel-install.sh && bash lpanel-install.sh --repository lwl0820/lpanel
```

脚本会下载并校验适合服务器架构的最新正式发行包。在终端执行时，可以只传已确定的选项；省略选项或只写选项名不填值，脚本会按需提示补全。

**使用参数安装（域名 + HTTPS）**：先将自己的域名解析到服务器，开放公网 80 端口和面板端口。阅读 [Let’s Encrypt 服务条款](https://letsencrypt.org/repository/) 后，将示例域名和联系邮箱换成自己的，再运行：

```bash
curl -fsSL https://raw.githubusercontent.com/lwl0820/lpanel/main/deploy/install.sh -o lpanel-install.sh &&
  bash lpanel-install.sh \
    --repository lwl0820/lpanel \
    --username admin \
    --password \
    --port 8443 \
    --login-path /my-entry \
    --domain panel.example.com \
    --auto-cert y \
    --acme-provider letsencrypt \
    --agree-tos \
    --email acme@example.com
```

上面的命令会提示你输入并确认管理员密码，输入时不会显示。需要无人值守安装时，可将 `--password` 改为 `--password="$LPANEL_PASSWORD"`，并提前设置该变量（8 至 72 字节）。通过参数传入的密码可能出现在进程列表中。

- 使用服务器地址访问：改为 `--domain '' --auto-cert n`，去掉 `--acme-provider`、`--agree-tos` 和 `--email`。
- 使用 ZeroSSL 签发证书：阅读 [ZeroSSL 服务条款](https://zerossl.com/legal/terms)，将提供商改为 `--acme-provider zerossl`，并加上 `--acme-eab-file /路径/zerossl-eab`。文件两行依次填写 Key ID 和 HMAC 密钥，仅允许管理员读取。
- 使用本地发行包：添加 `--archive /路径/lpanel_v0.1.2_linux_amd64.tar.gz`（替换为实际路径和服务器架构对应的发行包），并在旁边放置对应的 `.tar.gz.sha256` 校验文件。指定后不会从 GitHub 下载发行包，`--repository` 可省略。
- 查看脚本帮助：`bash lpanel-install.sh --help`。

安装完成后可用 `lpanel manage --help` 查看终端管理命令。 [安装参数和示例](docs/install.md#命令行参数) · [终端管理说明](docs/install.md#在服务器终端管理面板)

## 在线卸载

在安装了 LPanel 的服务器上，以 root 用户运行以下命令。

```bash
curl -fsSL https://raw.githubusercontent.com/lwl0820/lpanel/main/deploy/uninstall.sh -o lpanel-uninstall.sh && bash lpanel-uninstall.sh
```

默认仅卸载面板，Compose 项目继续运行。也可选择同时删除面板登记的项目、容器和项目目录，包括目录内的相对路径挂载数据。卸载后，由面板配置的域名访问入口会停用。删除和保留的内容见[卸载说明](docs/install.md#卸载)。

## 发布版本

在与远端 `main` 同步的待发布提交上创建 `vX.Y.Z` 标签并推送。以 `v0.1.2` 为例：

```bash
git tag -a v0.1.2 -m "LPanel v0.1.2"
git push origin v0.1.2
```

[发布版本工作流](https://github.com/lwl0820/lpanel/actions/workflows/release.yml)会从标签构建 Linux amd64 和 arm64 发行包，校验后将发行包和对应的 SHA-256 校验文件发布到 GitHub Releases。

如果标签已经推送但还没有对应的 Release，可以从 GitHub Actions 手动运行「发布版本」，选择 `main` 并填写已有标签。也可以用 GitHub CLI 运行：

```bash
gh workflow run release.yml --ref main -f tag=v0.1.1
```

手动运行时，工作流仍使用该标签指向的提交来构建发行包。

## 检查与验证

```bash
go test ./cmd/... ./internal/...
go vet ./cmd/... ./internal/...
npm --prefix web run typecheck
npm --prefix web run lint
npm --prefix web run test -- --run
npm --prefix web run build
bash -n deploy/install.sh
bash -n deploy/uninstall.sh
bash -n scripts/build-release.sh
bash tests/uninstall-smoke.sh
```

Go 检查显式限定项目目录，避免扫描前端依赖附带的 Go 示例。沿用开发准备步骤中的工作目录缓存变量。

需要可用 Docker 的实际集成验证：

```bash
LPANEL_DOCKER_INTEGRATION=1 go test ./internal/panel -run TestProjectDockerIntegration -v
bash tests/install-smoke.sh
```

安装脚本测试使用隔离容器中的包管理和系统服务命令替身，不代表真实 apt、systemd 或公网证书签发已通过。当前已有自动化测试、真实 Docker 项目部署和 Nginx 访问联调，详细结果与外部待验收项见[验证记录](docs/validation.md)。
