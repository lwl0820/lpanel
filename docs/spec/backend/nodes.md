# 节点管理

同一个 LPanel 程序提供主面板（Hub）和从节点（Agent）功能。各服务器保留自己的账号、配置、数据库和升级任务。安装与日常操作见[管理多台服务器](../../install.md#管理多台服务器)。

## 接入

| 入口 | 行为 |
| --- | --- |
| `POST /api/v1/nodes` | 主面板登录后提交 `name` 和 `hub_url`。创建待接入节点，返回 `id`、`command` 和以秒计的 `expires_at`。 |
| `POST /api/v1/nodes/{id}/command` | 为待接入或已过期的节点重新签发，使用本次提交的 `hub_url`。原命令失效。 |
| `GET /api/v1/agent/install.sh` | 用接入码读取嵌入当前主面板的 `deploy/install.sh`。 |
| `POST /api/v1/agent/join` | 原子消费一次性接入码，返回从节点连接凭据。 |
| `GET /api/v1/agent/connect` | 用连接凭据建立 WebSocket，凭据已撤销返回 401。 |

`hub_url` 仅含协议、主机和可选端口。跨服务器要求 HTTPS，HTTP 仅支持回环地址和 `localhost`。三个 `agent` 入口均用 `Authorization: Bearer` 验证，不依赖浏览器会话或专用登录路径。接入码 1 小时有效，脚本和 `lpanel agent join --hub <地址>` 从标准输入读取。主面板的 `nodes` 表只存凭据摘要，从节点的 `agent_connection` 表保存唯一的主面板地址和重连凭据。`lpanel agent leave` 清除后者。修改后重启从服务器的 `lpanel.service` 生效。

## 状态与转发

只有配置了主面板的服务才主动连接，断网后每 5 秒重试，收到 401 停止。主面板通过这条连接使用 HTTP/2 并发读取状态和转发管理请求。首次成功读取状态后算在线，随后每 10 秒采样，单次状态读取超时为 15 秒。连接断开后保留主机信息、版本和最近在线时间。

`GET /api/v1/nodes` 返回 `local` 和 `nodes`。状态为 `pending`、`expired`、`online` 或 `offline`。`summary` 复用概览的 CPU、内存和根目录磁盘采样。`upgrade` 是该服务器最近一次升级的操作编号、状态和错误。

登录后的 `/api/v1/nodes/{id}/proxy/{path...}` 对应目标服务器的 `/api/v1/{path...}`。主面板只转发业务接口，登录、节点管理和接入接口不转发。内部连接在从节点设置请求身份，外部请求仍需登录。主面板不发送浏览器 Cookie。分片上传使用主面板会话摘要区分任务，实时日志在主面板检查浏览器会话。离线返回 503，转发中断返回 502。

托管 Nginx 为 `/api/v1/agent/connect` 启用 WebSocket，为节点转发路径关闭请求及响应缓冲。模板修订号为 5，已有托管配置随启动更新。

## 批量操作

`POST /api/v1/nodes/batch` 提交 `action` 和非空、不重复的 `ids`，按原顺序返回 `results`。每项有 `id`、`status` 和 `message`。

- `upgrade` 并行调用各节点已有的检查和升级接口。`current` 表示已是最新，`running` 携带 `operation_id`，需通过节点状态核对最终结果。每台服务器独立使用原有的发行校验、后台服务、健康检查和回退流程。
- `delete` 删除主面板记录并中断连接。返回 `deleted` 时原接入码或连接凭据均不可再用。保留远端服务及数据。
- `failed` 表示该节点的操作未成功，其他节点继续处理。
