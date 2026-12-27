<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { ElDialog } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import type { IconName } from '../icons'
import AppIcon from './AppIcon.vue'
import ThemeButton from './ThemeButton.vue'
import { nodeID, canVisit, readOnly } from '../api'
import NodeSwitcher from './NodeSwitcher.vue'

defineProps<{ username: string }>()
defineEmits<{ logout: [] }>()
const route = useRoute()
const router = useRouter()
const groups: { name: string; links: { to: string; label: string; icon: IconName; keywords: string }[] }[] = [
  { name: '', links: [
    { to: '/', label: '概览', icon: 'overview', keywords: '首页 待办 服务器监控 资源历史 资源趋势 磁盘 cpu 内存 负载 monitor' },
    { to: '/fleet', label: '全局总览', icon: 'monitor', keywords: '大屏 资源清单 节点 证书到期 容器 查找域名 异常' },
    { to: '/nodes', label: '节点管理', icon: 'server', keywords: '主面板 从面板 服务器 安装 命令 批量 升级 hub agent' },
    { to: '/fleet/operations', label: '批量运维', icon: 'copy', keywords: '迁移 恢复 批量部署 上传文件 修改配置 下发脚本 分批升级' },
    { to: '/server/processes', label: '实时进程', icon: 'process', keywords: 'pid' },
    { to: '/server/traffic', label: '网络流量', icon: 'network', keywords: '网速 带宽 上下行 月度 限额' },
    { to: '/server/files', label: '文件管理', icon: 'folder', keywords: '目录 上传' },
    { to: '/terminal', label: '终端', icon: 'terminal', keywords: 'web shell bash 命令行 容器' },
  ] },
  { name: '应用与网站', links: [
    { to: '/databases', label: '数据库', icon: 'disk', keywords: 'mysql postgresql redis 导入 导出 用户 权限' },
    { to: '/projects', label: '编排项目', icon: 'projects', keywords: 'docker compose 容器管理' },
    { to: '/images', label: '镜像管理', icon: 'images', keywords: 'docker 容器 清理' },
    { to: '/programs', label: '程序管理', icon: 'play', keywords: 'supervisor 启动 开机自启' },
    { to: '/sites', label: '静态网站', icon: 'sites', keywords: 'spa 建站' },
    { to: '/statistics', label: '网站统计', icon: 'monitor', keywords: '流量 访问 IP 请求 热门路径 错误码' },
    { to: '/domains', label: '域名与证书', icon: 'domains', keywords: 'https ssl 反向代理 绑定' },
  ] },
  { name: '运维与安全', links: [
    { to: '/backups', label: '备份与恢复', icon: 'archive', keywords: '备份计划 恢复 S3 WebDAV Docker 卷 数据库 ZIP' },
    { to: '/tasks', label: '计划任务', icon: 'clock', keywords: '定时 脚本 cron 备份 访问 URL 重启 清理日志' },
    { to: '/alerts', label: '监控告警', icon: 'alert', keywords: '通知 规则 Telegram 邮件 Webhook 流量' },
    { to: '/logs', label: '日志中心', icon: 'log', keywords: '操作 审计 登录 系统 Nginx 容器' },
    { to: '/security', label: '安全中心', icon: 'lock', keywords: '两步验证 动态码 IP 白名单 登录 会话 账号 权限' },
  ] },
  { name: '主机配置', links: [
    { to: '/server/services', label: '系统服务', icon: 'settings', keywords: 'systemd systemctl 开机启动 日志' },
    { to: '/server/disks', label: '磁盘管理', icon: 'disk', keywords: '硬盘 分区 格式化 挂载 卸载 存储 disk ext4 xfs' },
    { to: '/server/firewall', label: '防火墙', icon: 'firewall', keywords: 'ufw 端口' },
    { to: '/server/swap', label: '交换空间', icon: 'memory', keywords: 'swap 虚拟内存' },
    { to: '/server/dns', label: 'DNS 设置', icon: 'network', keywords: '解析' },
    { to: '/server/time', label: '时区与时间同步', icon: 'clock', keywords: '校时 ntp' },
  ] },
]
const visibleGroups = computed(() => groups.map(g => ({ ...g, links: g.links.filter(l => canVisit(l.to)) })).filter(g => g.links.length))
const pages = [
  ...groups.flatMap(group => group.links),
  { to: '/domains/dns-accounts', label: 'DNS 账户管理', icon: 'network', keywords: '域名 自动解析 阿里云 腾讯云 DNSPod Cloudflare' },
  { to: '/domains/acme-accounts', label: 'ACME 账户管理', icon: 'cert', keywords: '证书 提供商' },
  { to: '/settings', label: '面板设置', icon: 'settings', keywords: '访问入口 登录' },
  { to: '/settings?tab=mcp', label: 'MCP 接入', icon: 'key', keywords: '令牌 token' },
  { to: '/settings?tab=upgrade', label: '面板升级', icon: 'up', keywords: '版本 更新' },
] as const
const windowPlatform = window.navigator.platform
const compact = ref(false)
const narrow = window.matchMedia('(max-width: 820px)')
const mobile = ref(narrow.matches)
const sidebar = useTemplateRef<globalThis.HTMLDialogElement>('sidebar')
function resize() {
  if (mobile.value) sidebar.value?.close()
  mobile.value = narrow.matches
}
function hideMenu() {
  if (mobile.value) sidebar.value?.close()
}
const content = useTemplateRef('content')
const searching = ref(false)
const input = useTemplateRef('search')
const keyword = ref('')
const cursor = ref(0)
const matches = computed(() => {
  const text = keyword.value.trim()
  const found: { to: string; label: string; icon: IconName }[] = pages.filter(page =>
    canVisit(page.to) && [page.label, page.keywords, page.to].join(' ').toLowerCase().includes(text.toLowerCase()),
  )
  if (text) found.push({ to: '/fleet?q=' + encodeURIComponent(text), label: '在所有节点查找「' + text + '」', icon: 'search' })
  return found
})
function showSearch() {
  hideMenu()
  keyword.value = ''
  cursor.value = 0
  searching.value = true
}
function moveCursor(direction: number) {
  const count = matches.value.length
  if (!count) return
  cursor.value = (cursor.value + direction + count) % count
  document.getElementById('jump-' + cursor.value)?.scrollIntoView({ block: 'nearest' })
}
function jump(index: number) {
  const page = matches.value[index]
  if (!page) return
  searching.value = false
  void router.push(page.to)
}
function shortcut(event: globalThis.KeyboardEvent) {
  if (event.key.toLowerCase() !== 'k' || !(event.ctrlKey || event.metaKey)) return
  const dialogs = document.querySelectorAll('dialog.panel[open], [role="dialog"], [role="alertdialog"]')
  if (Array.from(dialogs).some(dialog => dialog.getClientRects().length)) return
  event.preventDefault()
  showSearch()
}
onMounted(() => {
  window.addEventListener('keydown', shortcut)
  narrow.addEventListener('change', resize)
})
onUnmounted(() => {
  window.removeEventListener('keydown', shortcut)
  narrow.removeEventListener('change', resize)
})
watch(() => route.path, async () => {
  hideMenu()
  await nextTick()
  content.value?.focus({ preventScroll: true })
  window.scrollTo(0, 0)
})
</script>

<template>
  <div class="workspace" :class="{ compact }">
    <a class="skip" href="#workspace-main">跳到主要内容</a>
    <header class="mobile-head">
      <button class="icon-btn" aria-label="打开菜单" @click="sidebar?.showModal()"><AppIcon name="menu"/></button>
      <router-link class="brand" to="/"><AppIcon name="logo"/>LPanel</router-link>
      <button class="icon-btn" aria-label="查找页面" @click="showSearch"><AppIcon name="search"/></button>
    </header>
    <component :is="mobile ? 'dialog' : 'aside'" ref="sidebar" class="sidebar" aria-label="工作区导航" @click.self="hideMenu()">
      <div class="rail">
        <div class="rail-top">
          <router-link class="brand" to="/" aria-label="LPanel 概览" @click="hideMenu()"><AppIcon name="logo"/><span>LPanel</span></router-link>
          <button class="icon-btn fold" :title="compact ? '展开导航' : '收起导航'" :aria-label="compact ? '展开导航' : '收起导航'" @click="compact = !compact"><AppIcon name="sidebar"/></button>
          <button class="icon-btn close-mobile" aria-label="关闭菜单" @click="hideMenu()"><AppIcon name="x"/></button>
        </div>
        <button class="jump" aria-label="查找页面" title="查找页面 (Ctrl / ⌘ K)" @click="showSearch">
          <AppIcon name="search"/><span>查找页面</span><kbd>{{ /Mac/.test(windowPlatform) ? '⌘ K' : 'Ctrl K' }}</kbd>
        </button>
        <nav aria-label="主导航" class="nav-scroll">
          <div v-for="group in visibleGroups" :key="group.name" class="nav-group">
            <h2 v-if="group.name">{{ group.name }}</h2>
            <router-link v-for="item in group.links" :key="item.to" :to="item.to" :title="item.label"
              class="nav-link" :class="{ current: item.to === '/domains' && route.path.startsWith('/domains/') }" @click="hideMenu()">
              <AppIcon :name="item.icon"/><span>{{ item.label }}</span>
            </router-link>
          </div>
        </nav>
        <div class="rail-end">
          <router-link v-if="!readOnly" to="/settings" class="nav-link" title="面板设置" @click="hideMenu()">
            <AppIcon name="settings"/><span>面板设置</span>
          </router-link>
          <div class="profile">
            <div class="avatar" aria-hidden="true">{{ username.slice(0,1).toUpperCase() }}</div>
            <span :title="username">{{ username }}{{ readOnly ? ' · 只读' : '' }}</span>
            <ThemeButton/>
            <button title="退出登录" aria-label="退出登录" class="icon-btn" @click="$emit('logout')"><AppIcon name="logout"/></button>
          </div>
        </div>
      </div>
    </component>
    <main id="workspace-main" ref="content" class="content" :class="{ remote: nodeID }" tabindex="-1">
      <NodeSwitcher v-if="nodeID"/>
      <slot/>
    </main>
    <el-dialog v-model="searching" title="查找页面" class="jump-dialog" width="520px" top="12vh" destroy-on-close @opened="input?.focus()">
      <div class="query-field">
        <AppIcon name="search"/>
        <input ref="search" v-model="keyword" aria-label="页面或功能" placeholder="搜索页面或功能" role="combobox" aria-expanded="true"
          aria-controls="destinations" :aria-activedescendant="matches.length ? 'jump-' + cursor : undefined"
          @input="cursor = 0" @keydown.down.prevent="moveCursor(1)" @keydown.up.prevent="moveCursor(-1)" @keydown.enter.prevent="!$event.isComposing && jump(cursor)"/>
      </div>
      <div id="destinations" class="destinations" role="listbox" aria-label="可前往的页面">
        <div v-for="(page,i) in matches" :id="'jump-' + i" :key="page.to" role="option" :aria-selected="i === cursor" class="nav-link"
          @pointermove="cursor = i" @click="jump(i)">
          <AppIcon :name="page.icon"/>{{ page.label }}<AppIcon v-if="i === cursor" name="enter"/>
        </div>
        <p v-if="!matches.length" class="muted">未找到匹配的页面</p>
      </div>
    </el-dialog>
  </div>
</template>

<style scoped>
.workspace { --nav-width: 226px; }
.skip { position: fixed; z-index: 10; top: -100px; left: 8px; padding: 12px; background: var(--surface); }
.skip:focus { top: 8px; }
.mobile-head, .close-mobile { display: none; }
.sidebar {
  position: fixed; inset: 0 auto 0 0; z-index: 5; width: var(--nav-width); max-height: none;
  height: 100dvh; margin: 0; padding: 0; background: var(--surface); color: var(--ink);
  border: 0; border-right: 1px solid var(--line);
}
.rail { display: flex; flex-direction: column; height: 100%; padding: 0 14px; }
.rail-top, .profile, .jump, .nav-link { display: flex; align-items: center; }
.rail-top { height: 78px; flex: none; padding-left: 10px; justify-content: space-between; }
.jump {
  border-radius: 9px; background: var(--wash); border: 1px solid var(--line); padding: 0 10px;
  color: var(--muted); height: 38px; font-size: 13px; gap: 8px; flex: none; margin: 0 3px 16px;
}
.jump:hover { border-color: var(--accent); color: var(--accent); }
kbd { margin-left: auto; background: var(--surface); font: 12px/1.6 var(--font); border: 1px solid var(--line); padding: 0 5px; border-radius: 5px; }
.nav-scroll { flex: 1; overflow: auto; scrollbar-width: thin; scrollbar-color: var(--line) transparent; }
.nav-group { display: grid; gap: 2px; }
.nav-group + .nav-group { margin-top: 20px; }
.nav-group h2 { font-size: 12px; font-weight: 500; color: var(--muted); margin: 0 13px 6px; }
.nav-link { min-height: 40px; gap: 13px; border-radius: 9px; color: var(--text); padding: 0 13px; font-weight: 500; cursor: pointer; }
.nav-link .icon { width: 18px; height: 18px; }
.nav-link:hover { color: var(--ink); background: var(--wash); }
.nav-link:is(.router-link-exact-active, .current, [aria-selected=true]) { color: var(--accent); background: var(--tint); font-weight: 650; }
.nav-link:is(.router-link-exact-active, .current)::after { content: ''; width: 6px; height: 6px; border-radius: 100%; background: var(--accent); margin-left: auto; }
.rail-end { padding: 10px 0 max(16px, env(safe-area-inset-bottom)); }
.profile { margin-top: 12px; padding: 16px 0 0 9px; border-top: 1px solid var(--line); gap: 10px; font-weight: 600; }
.profile span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-right: auto; }
.profile button + button { margin-left: -6px; }
.avatar { border-radius: 50%; background: #153f3b; color: #dcfff4; font-size: 15px; width: 32px; height: 32px; display: grid; place-items: center; flex: none; }
.content { margin-left: var(--nav-width); padding: 32px clamp(24px,3vw,60px) 48px; outline: none; }
.content > :deep(*) { max-width: 1512px; margin-inline: auto; }
.remote { display: flex; flex-direction: column; gap: 14px; }
.remote > :deep(*) { width: 100%; }
.destinations { max-height: 46vh; overflow: auto; margin-top: 14px; }
.destinations .icon + .icon { margin-left: auto; }
.destinations p { padding: 16px 0; text-align: center; }
@media(min-width:821px) {
  .content { height: 100dvh; padding-block: clamp(14px, 3vh, 32px); }
  .content.remote > :deep(.page) { flex: 1; min-height: 0; height: auto; }
  .compact { --nav-width: 74px; }
  .compact .rail-top { height: auto; display: grid; padding: 18px 0 8px; justify-content: center; gap: 10px; }
  .compact :is(.rail span,kbd,.avatar,.nav-group h2,.nav-link::after) { display: none; }
  .compact :is(.brand,.nav-link,.jump,.profile) { justify-content: center; padding-inline: 0; }
  .compact .nav-group + .nav-group { margin-top: 8px; padding-top: 8px; border-top: 1px solid var(--line); }
  .compact .profile { flex-direction: column; gap: 4px; }
  .compact .profile button + button { margin: 0; }
}
@media(max-height:948px) and (min-width:821px) {
  .rail-top { height: 64px; }
  .jump { margin-bottom: 10px; }
  .nav-link { min-height: 35px; }
  .nav-group + .nav-group { margin-top: 12px; }
  .rail-end { padding: 6px 0 10px; }
  .profile { padding-top: 10px; margin-top: 7px; }
}
@media(max-width:820px) {
  .workspace { --nav-width: 0px; }
  .mobile-head {
    display: flex; position: sticky; top: 0; align-items: center; justify-content: space-between;
    padding: env(safe-area-inset-top) 12px 0; height: calc(58px + env(safe-area-inset-top)); z-index: 6;
    background: color-mix(in srgb,var(--surface) 94%,transparent); backdrop-filter: blur(16px); border-bottom: 1px solid var(--line);
  }
  .mobile-head .brand { font-size: 20px; }
  .mobile-head .logo { width: 24px; height: 24px; }
  .sidebar { width: min(85vw,300px); padding-top: env(safe-area-inset-top); }
  .sidebar::backdrop { background: #0e252966; }
  .fold, .jump { display: none; }
  .close-mobile { display: inline-flex; }
  .nav-link { min-height: 44px; }
  .rail-top { height: 60px; }
  .nav-group + .nav-group { margin-top: 8px; }
  .rail-end { padding-top: 4px; }
  .profile { margin-top: 6px; padding-top: 8px; }
  .content { padding: 20px 16px calc(32px + env(safe-area-inset-bottom)); }
}
</style>
