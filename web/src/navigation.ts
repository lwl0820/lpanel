import type { IconName } from './icons'

export interface NavItem { to: string; label: string; icon: IconName; keywords: string }
export interface NavGroup { id: string; name: string; icon: IconName; links: NavItem[] }

export const groups: NavGroup[] = [
  { id: 'global', name: '跨节点', icon: 'network', links: [
    { to: '/fleet', label: '全局总览', icon: 'monitor', keywords: '大屏 资源清单 节点 证书到期 容器 查找域名 异常' },
    { to: '/nodes', label: '节点管理', icon: 'server', keywords: '主面板 从面板 服务器 安装 命令 批量 升级 hub agent' },
    { to: '/fleet/operations', label: '批量运维', icon: 'copy', keywords: '迁移 恢复 批量部署 上传文件 修改配置 下发脚本 分批升级' },
  ] },
  { id: 'host', name: '主机工具', icon: 'server', links: [
    { to: '/', label: '单机概览', icon: 'overview', keywords: '首页 待办 服务器监控 资源历史 资源趋势 磁盘 cpu 内存 负载 monitor' },
    { to: '/server/processes', label: '实时进程', icon: 'process', keywords: 'pid' },
    { to: '/server/traffic', label: '网络流量', icon: 'network', keywords: '网速 带宽 上下行 月度 限额' },
    { to: '/server/files', label: '文件管理', icon: 'folder', keywords: '目录 上传' },
    { to: '/terminal', label: '终端', icon: 'terminal', keywords: 'web shell bash 命令行 容器' },
  ] },
  { id: 'apps', name: '应用与数据', icon: 'projects', links: [
    { to: '/programs', label: '程序管理', icon: 'play', keywords: 'supervisor 启动 开机自启' },
    { to: '/projects', label: '编排项目', icon: 'projects', keywords: 'docker compose 容器管理' },
    { to: '/images', label: '镜像管理', icon: 'images', keywords: 'docker 容器 清理' },
    { to: '/databases', label: '数据库', icon: 'disk', keywords: 'mysql postgresql redis 导入 导出 用户 权限' },
  ] },
  { id: 'sites', name: '网站与域名', icon: 'domains', links: [
    { to: '/sites', label: '静态网站', icon: 'sites', keywords: 'spa 建站' },
    { to: '/domains', label: '域名与证书', icon: 'domains', keywords: 'https ssl 反向代理 绑定' },
    { to: '/statistics', label: '网站统计', icon: 'monitor', keywords: '流量 访问 IP 请求 热门路径 错误码' },
    { to: '/domains/dns-accounts', label: 'DNS 账户管理', icon: 'network', keywords: '域名 自动解析 阿里云 腾讯云 DNSPod Cloudflare' },
    { to: '/domains/acme-accounts', label: 'ACME 账户管理', icon: 'cert', keywords: '证书 提供商' },
  ] },
  { id: 'ops', name: '运维', icon: 'clock', links: [
    { to: '/backups', label: '备份与恢复', icon: 'archive', keywords: '备份计划 恢复 S3 WebDAV Docker 卷 数据库 ZIP' },
    { to: '/tasks', label: '计划任务', icon: 'clock', keywords: '定时 脚本 cron 备份 访问 URL 重启 清理日志' },
    { to: '/alerts', label: '监控告警', icon: 'alert', keywords: '通知 规则 Telegram 邮件 Webhook 流量' },
    { to: '/logs', label: '日志中心', icon: 'log', keywords: '操作 审计 登录 系统 Nginx 容器' },
  ] },
  { id: 'system', name: '主机配置', icon: 'settings', links: [
    { to: '/server/services', label: '系统服务', icon: 'settings', keywords: 'systemd systemctl 开机启动 日志' },
    { to: '/server/disks', label: '磁盘管理', icon: 'disk', keywords: '硬盘 分区 格式化 挂载 卸载 存储 disk ext4 xfs' },
    { to: '/server/firewall', label: '防火墙', icon: 'firewall', keywords: 'ufw 端口' },
    { to: '/server/swap', label: '交换空间', icon: 'memory', keywords: 'swap 虚拟内存' },
    { to: '/server/time', label: '时区与时间同步', icon: 'clock', keywords: '校时 ntp' },
    { to: '/server/dns', label: 'DNS 设置', icon: 'network', keywords: '解析' },
  ] },
  { id: 'panel', name: '面板', icon: 'lock', links: [
    { to: '/security', label: '安全中心', icon: 'lock', keywords: '两步验证 动态码 IP 白名单 登录 会话 账号 权限' },
    { to: '/settings', label: '面板设置', icon: 'settings', keywords: '访问入口 登录' },
  ] },
]
export const pages: NavItem[] = [
  ...groups.flatMap(group => group.links),
  { to: '/settings?tab=appearance', label: '界面风格', icon: 'overview', keywords: '外观 布局 主题 深色 浅色' },
  { to: '/settings?tab=mcp', label: 'MCP 接入', icon: 'key', keywords: '令牌 token' },
  { to: '/settings?tab=upgrade', label: '面板升级', icon: 'up', keywords: '版本 更新' },
]
