# 前端 API 与页面契约

## 1. 范围与触发
适用于 web/src/api.ts、App.vue 及后续业务页面。规范仅描述已有 Vue 3、TypeScript、Element Plus 基础，不承诺尚未完成的模块。

## 2. 签名

「节点管理」使用主面板的 `/nodes` 路由和 [Hub 接口](../backend/nodes.md)。`/node/{id}/` 下的页面使用该前缀作为路由基址，切换服务器时整页打开。`request`、`apiURL` 根据当前标签页的地址选择本机接口或 `/api/v1/nodes/{id}/proxy`。附件、日志流等直接构造的 URL 也使用 `apiURL`。登录、退出及节点管理始终访问主面板。目标节点断开时保留选择，页面提示离线，不能把操作转给本机。

列表和切换栏每 5 秒刷新。批量操作按返回顺序匹配所选节点，升级只接受相同 `operation_id` 的终态。安装命令只在签发弹窗显示，关闭后可为未接入的节点重新生成。

[按需安装工具](../backend/system-tools.md)使用 `system-tools-api.ts` 和 `ToolInstallNotice.vue`。已有缺失信息的页面传入命令列表，其他页面按功能读取。安装成功后只刷新页面数据，失败时提供说明、任务日志和重试入口。

程序列表返回 `programs` 与 `dependency_error`。详情按当前程序 ID 请求 `/runtime`，CPU、内存与连接数不可读时为 `null`。日志页订阅该程序的 `/logs/stream`，用 `snapshot` 替换历史内容，用 `append` 追加输出，切换程序或离开日志页时关闭订阅。「打开目录」将详情中的 `directory` 作为 `/server/files` 的 `path` 查询参数。

`request<T>(path, options?)` 默认调用 `/api/v1`。`auth.me`、`auth.login` 与 `auth.logout` 对应后端账号接口。启用入口时，`auth.login` 用登录页提供的同源路径提交。登录页通过 `GET /api/v1/auth/captcha` 读取当前 IP 的验证要求，定制入口使用入口地址加 `?captcha=1`。接口返回 `required`，需验证时另带 PNG 数据 URL 字段 `image`。换图带 `refresh=1`，登录时将用户输入放入 `captcha`。`APIError` 保存 `status`、`code` 和 `message`，页面显示中文 `message`。

访问设置返回 `login_path`。`PUT /api/v1/system/access/login-path` 提交 `{"login_path":"/abcdef"}`，并用返回的配置刷新完整登录地址。空值表示根地址。

`sites.create` 提交网站字段、`hostnames` 数组和可选的解析与证书选项，返回网站、`bindings` 数组与可选的后台操作。`sites.update` 提交 `identifier`、`note`、`directory` 和 `spa`。

「面板设置 → 访问设置」统一维护服务器公网 IP。自动模式通过 `/system/access/public-ip/detect` 获取当前地址，手动模式可直接编辑。向 `/system/access/public-ip` 提交 `public_ip`，空字符串表示自动获取。切换模式或重新检测后点击保存才改变配置。

「域名与证书 → DNS 账户」位于 `/domains/dns-accounts`。切换节点后保留当前节点和返回路径，账户页显示「主面板 DNS 账户」。统一通过 `hubRequest` 访问登录面板的 `/dns/accounts`，读取账户、验证保存、暂停、启用及删除，通过 `/{id}/domains` 查看托管域名。服务商切换时清空凭据，编辑时无需回填已有密钥。

本机绑定直接使用账户列表中的 `public_ip`。切换到从节点后，绑定弹窗通过节点的 `/system/access` 读取解析目标，空值显示「自动获取」。保存绑定、重试解析、申请证书和查询操作结果继续使用当前节点的接口。

绑定新域名或改名时可取消「自动添加 DNS 解析」并提交 `skip_dns: true`。IP 地址及同名编辑不显示这个选项。根据 `operation.kind` 分别跟踪 `dns`、`certificate`、`dns_certificate`，仅申请过证书的面板操作才提示新的 HTTPS 入口。按 `binding.dns` 展示每个域名上一次处理结果，解析失败可从「待处理」进入更多操作重试。

`projects.create` 和 `projects.update` 都返回顶层项目字段及部署的 `operation`。项目保存成功但未能启动部署时返回 `deployment_error`。

编排编辑器将自定义宿主机端口随项目的 `custom_ports` 保存。扫描结果单独展示，重复扫描保留当前草稿。两个域名绑定入口共用弹窗，按运行状态区分 Docker 实际发布映射与 host 网络监听，并同时提供项目已保存的自定义端口。已发布映射提交服务与容器端口，host 监听提交 `listen_target`，自定义端口提交 `host_port`。运行端口读取失败时，已保存的自定义端口仍可提交。

从「域名与证书」编辑编排项目绑定时，根据已保存的 `upstream` 回显当前地址与协议，默认保留目标。保留当前目标时可在候选未加载或扫描失败时保存域名、协议、HTTP/2 和证书设置。更换端口时提交同一项目的候选，并沿用创建绑定的三类目标语义。

编排项目和宿主机程序的共用绑定弹窗通过 `GET /api/v1/bindings/http2` 检查开关能力。`per_domain` 时允许编辑并提交可选布尔字段 `http2`，新建及旧绑定缺少该值时回显开启，显式关闭值在重新编辑时保留。`shared` 时显示已开启但禁用，提示升级到 Nginx 1.25.1。`unavailable` 或探测失败时禁用开关并提示原因。开关禁用时保存请求省略该字段，允许继续保存其他绑定设置。

侧栏「容器管理」下的「编排项目」和「镜像管理」分别使用 /projects 和 /images。/projects?new=1 仍直达新建表单。导出使用同源附件下载；导入直接发送 ZIP 文件，收到项目保存结果后跟踪后台部署。

容器项目信息包含服务端提供的 `directory`。「更多操作 → 项目目录」将这个实际路径作为 `/server/files` 的 `path` 查询参数传给文件管理，兼容目录仍以 ID 命名的项目。首次读取失败时重试同一路径，省略参数时从根目录打开。用 `projects.status` 读取容器状态并用同一结果渲染项目状态和展开内容。单容器日志用 `projects.containerLogs` 请求容器 `ID` 对应的记录，项目汇总日志使用 `projects.logs`。

编排项目行的「更多 → 升级镜像」调用当前项目的 `projects.action(id, "upgrade-images")`。沿用后台操作进度与错误提示，收到终态后刷新当前项目的容器状态。

单容器启停通过 `projects.containerAction` 使用当前行的容器 ID，操作结束后重新读取项目状态。镜像页按完整镜像 ID 展示每组标签。删除和清理均需确认，对话框默认聚焦「取消」。成功或失败后刷新列表，失败时展示接口返回的原因。

证书账户由 `GET /api/v1/acme/accounts` 提供，返回账户列表、提供商信息和默认账户 ID。绑定域名、新建静态站和手动签发均用 `acme_account_id` 提交本次选择。绑定返回的 `certificate_account_id` 用于展示实际签发账户。

## 3. 数据与状态
成功直接返回后端 JSON，无 data 包装；错误读取 error.code 和 error.message。fetch 发送 same-origin Cookie。User 只有 username；Operation 包含 id/kind/status/log/error/created_at/updated_at。局部状态使用 ref/computed，不引入没有共享需求的状态框架。

新建表单使用多行输入，每行一个主机名，至少填写一个。未手动修改的网站标识取第一个主机名。目录留空时，列表显示由服务端生成的路径。存在普通域名时可选自动申请 HTTPS，通配符绑定以文本和 HTTP 状态显示。证书操作期间使用创建响应中的绑定，操作完成后刷新各域名的实际状态。

共用账户选择优先预选当前证书的签发账户，新申请预选默认账户。没有默认账户时提示前往「ACME 账户管理」添加账户。账户绑定密钥在表单中以密码输入处理，列表、编辑初始值和账户响应中均不回显。

添加证书账户时，提供商下拉项来自接口的 `providers`。切换时清除凭据和条款勾选，保留已填联系邮箱。ZeroSSL 未完成配置时默认使用邮箱注册，可切换为手动填写绑定凭据。Google Cloud Public CA 未完成配置时显示两项绑定凭据与获取说明。

## 4. 校验与错误矩阵
常规模式下，未登录返回 401 后显示登录页。定制登录页由服务端注入 `lpanel-login-path` 元数据，只有存在该标记的页面才将 `/auth/me` 的 404 当作待登录，普通匿名访问在 Nginx 和 Go 侧直接返回 404。网络或其他服务错误显示中文错误，不能当成已登录或操作成功。网络连接失败使用 `APIError(0, network_error)`，Nginx 返回 HTML 等非 JSON 内容使用 `invalid_response` 并保留 HTTP 状态。表单提交期间显示 loading，成功后清理密码。长操作需等待操作结果再显示成功，不能把请求提交成功当成完成。

建站时主机名为空，提交时定位到主机名输入。绑定校验或生效失败，在弹窗保留填写项。返回 `201` 且带 `certificate_error` 时，显示已创建的 HTTP 网站和重试说明。后台操作有失败时通过 `OperationBanner` 显示原因，并提供域名与证书入口。

新建项目时，填写项目名称并将 Compose 配置留空可以读取同名目录中的配置。只扫描已填写的 Compose 配置时可以暂不命名。点击「创建」或「保存配置」后，配置校验失败时保留表单。保存成功后关闭抽屉并刷新项目列表，通过 `OperationBanner` 显示部署进度和执行失败原因。收到 `deployment_error` 时提示点击「编辑」并重新保存。

项目状态单独加载，状态读取失败可从展开内容看到原因。列表刷新和项目操作结束时重新读取状态。删除确认框默认清理根目录配置并保留业务数据。提示说明两种清理范围，用户勾选删除整个目录并确认后才提交 `remove_files=true`。

账户删除返回 `409` 时显示接口原因，并保留列表中的默认标记。申请失败时继续显示原证书和原账户，切换成功并刷新后显示新账户。

新增账户收到 `needs_eab: true` 时保留对话框并切换为编辑该账户，提示管理员重试。ZeroSSL 邮箱注册失败时可切换为手动填写。只有保存成功且无需补充注册时才显示完成。

## 5. 正常、基础与失败案例
正常：登录后显示真实管理员与版本。定制入口登录成功后访问 `/`，站内路由直接使用原路径。退出时重新请求 `/`，由服务端决定显示常规登录页或返回 404。
基础：列表为空使用空状态，不能填充虚构项目或统计值。
失败：APIError 中文消息可见；不在产品页面显示内部需求、任务阶段或实现说明。

## 6. 必需测试
web/src/api.test.ts 验证请求、结构化错误、Nginx HTML 错误页和网络中断。Element Plus 在 main.ts 设置 zhCn locale，包含内建按钮和辅助文字。业务页接入时对关键错误/操作状态做有意义测试；运行 npm --prefix web run typecheck、lint、test -- --run、build。测试缓存和其他临时产物放仓库 .tmp；构建 dist 为忽略的正式构建产物。

登录相关测试覆盖旧登录接口、定制入口提交地址及首屏路由保持。浏览器验收同时核对更新后的完整登录地址与普通页面访问。

建站交互核对多行主机名、自动标识和手动覆盖、备注保存与清空、冲突反馈，以及混合普通域名和通配符时的证书结果。

## 7. 错误与正确用法
错误：在每个页面重复 fetch 和错误解析，或者显示假数据让空页面看起来已完成。
正确：共用 request 与 API 类型，业务组件按真实接口状态渲染。仅复用实际存在的共享逻辑，避免提前抽象单次表单或工具函数。

更新页面从版本状态的 `auto_update` 读取开关。管理员通过 `PUT /api/v1/system/updates/auto-update` 提交布尔字段 `auto_update`，成功时用返回的完整版本状态回显，保存失败时保留原状态并显示错误。

## MCP 接入设置

使用后端设置响应的 `path` 与当前面板来源构造连接地址，保留面板端口。签发响应中的明文只保留在当前组件内，关闭展示后从状态中清除。令牌列表以独立 ID 撤销，名称只用于展示；撤销成功重新读取设置，以服务端返回值回显最后一枚令牌撤销后的关闭状态。公网用户使用 HTTPS 地址和 Bearer 请求头。
