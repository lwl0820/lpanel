# 文件管理改进执行计划

## 执行顺序

- [x] 方案经用户确认、任务进入实施阶段后，在 `internal/panel/server_files.go` 增加单目录大小接口。用 `server_files_test.go` 验证嵌套文件、空目录、链接目标不计入、非目录错误和登录要求。
- [x] 在 `web/src/server-files-api.ts` 接入接口，在 `ServerFilesView.vue` 复用批量流程，接入单项计算、跨页多选计算、逐项进度、失败反馈及结果清理。单项重算只更新目标文件夹。
- [x] 共用原始大小值做单位换算、精确字节展示和跨页选择汇总，在分页前排序。`web/src/server-files.test.ts` 聚焦零值与未知的合计、升降序未知始终置后、换算后同值但字节不同的排序和跨页顺序。
- [x] 接入路径编辑、待粘贴清单的展开、移除和清空，用 `web/src/style.css` 适配窄屏。复核原有剪贴板事件、目录加载与移动结果。

## 验证

从仓库根目录运行，只测试文件管理相关行为。排序模块纳入定向 lint。

```bash
mkdir -p .tmp/build
export TMPDIR="$PWD/.tmp/build" GOTMPDIR="$PWD/.tmp/build"
export GOCACHE="$PWD/.tmp/go-cache" GOMODCACHE="$PWD/.tmp/go-mod"
go test ./internal/panel -run '^TestServerFiles'
go vet ./internal/panel
npm --prefix web run typecheck
(cd web && ./node_modules/.bin/eslint src/views/ServerFilesView.vue src/server-files-api.ts src/server-files.ts src/server-files.test.ts)
npm --prefix web run test -- --run src/server-files.test.ts
npm --prefix web run build
git diff --check
```

- [x] 在仓库 `.tmp/` 下准备独立样本目录。浏览器用桌面及窄屏验证中文、空格和 `#` 路径、无效路径修正、面包屑、输入框原生粘贴和原有目录直达（需求 1）。
- [x] 混合超过 50 项，核对默认分组、跨页勾选、混选计算、失败后继续、单项重算和刷新。按需求 3 核对进度、精确字节和合计更新，按需求 4 核对升降序未知始终置后及恢复默认。浏览、勾选和排序不请求计算（需求 2–4）。
- [x] 通过行菜单、批量按钮及快捷键复制或剪切，跳转到空目录后展开清单。移除一项后分别用按钮和快捷键验证仅粘贴剩余项；清空后核对源文件不变、旧清单不再生效。复测重复复制粘贴、剪切部分成功、全部成功和本机文件粘贴上传（需求 5）。
- [x] 复核前后端契约、更新文件管理规范和验收记录。未覆盖的环境单独标注；如需回退，按设计先撤前端再撤只读接口。
