# 宿主机磁盘管理

管理员通过 `GET /api/v1/server/disks` 读取 `disks`。每块磁盘返回设备路径、型号、序列号、容量、分区表类型、分区表锁定原因 `table_lock`、分区或整盘文件系统 `volumes`、可分区的连续空间 `free` 和本次状态的 `version`。容量与分区起点按字节返回，未分配空间按对齐后的整数 MiB 返回。前端按起点排列，按 `protection` 显示只读原因，按 `actions` 提供操作。

缺少工具时，列表响应同时返回 `missing_tools`。缺少 `lsblk` 时磁盘列表为空，页面提供[安装工具](./system-tools.md)入口。分区工具和两种格式化工具分别判断，安装成功后重新获取磁盘列表和版本标识。

写请求使用 `POST /api/v1/server/disks/{操作}`，都要带上本次读取的 `disk` 和 `version`。除新建外，还需传入目标的设备路径 `path`。

| 操作 | 其他参数与行为 |
| --- | --- |
| `create` | 选中区间的 `start_mib` 和分区容量 `size_mib`。在空白盘上创建 GPT，已有 GPT 或 MBR 时只在所选区间建分区。 |
| `format` | `filesystem` 取 `ext4` 或 `xfs`，需 `confirmed: true`。只格式化未挂载且没有开机挂载配置的普通数据分区。 |
| `delete` | 需 `confirmed: true`。从当前设备信息获取分区编号。仅删除分区表条目，不擦除文件内容。 |
| `mount` | `mount_point` 为系统目录以外的空目录，可按需创建。已有开机配置时沿用原位置和选项，否则可传 `auto_mount: true` 以文件系统 UUID 设置开机挂载。 |
| `unmount` | 卸载成功后，移除面板为该分区写入的自动挂载行。已卸载时也能单独取消该项。保留其他来源的设置。 |

请求通过参数校验后以 HTTP 202 返回操作记录，最终结果从 `GET /api/v1/operations/{id}` 读取。磁盘与交换空间通过同一把锁串行读写，使用同一套路径转义和 `/etc/fstab` 原子替换逻辑。执行时重新读取磁盘，核对设备序列号、WWN、内核可用的 `diskseq`、磁盘与分区签名、容量和挂载状态等。设备缺失或版本变化时终止，请用户重新确认。只允许使用重新计算出的操作和连续区间。命令结束后回读结果，实际挂载状态变化但开机配置写入失败时单独说明。

## 保护范围

- 从 [lsblk 设备树](https://manpages.debian.org/bookworm/util-linux/lsblk.8.en.html) 追踪下层挂载关系，结合 [blkid 直接探测](https://manpages.debian.org/bookworm/util-linux/blkid.8.en.html)、[分区类型](https://uapi-group.org/specifications/specs/discoverable_partitions_specification/) 和 [开机挂载配置](https://manpages.debian.org/bookworm/mount/fstab.5.en.html) 识别系统、引导和交换分区。未挂载的 EFI、BIOS、扩展引导分区和带引导标志的分区同样只读。
- 含受保护分区时锁定整张分区表。同盘普通数据分区仍可按各自状态操作。LVM、RAID、加密容器、扩展分区等专用结构只展示。直接建在整盘上的文件系统不提供格式化或重建分区表。
- 旧版 parted 可能在修改 MBR 时重写磁盘标识。如果开机挂载配置引用了该盘的 `PARTUUID` 或 `/dev/disk/by-partuuid/` 路径，只锁定分区表。使用文件系统 UUID 的普通数据盘不受此限制。

定向检查用 `go test ./internal/panel -run '^TestServer(Disk|Swap)'`。真实写入、换盘和重启挂载在独立虚拟机的测试盘上验证，记录见[磁盘管理验收](../../validation.md#磁盘管理2026-12-16)。
