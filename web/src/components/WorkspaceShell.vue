<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { ElDialog } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import type { IconName } from '../icons'
import { nodeID, canVisit, readOnly } from '../api'
import { activeNode } from '../nodes-api'
import { serverURL } from '../inventory'
import { provideNodeList } from '../useNodeList'
import { groups, pages } from '../navigation'
import AppIcon from './AppIcon.vue'
import ThemeButton from './ThemeButton.vue'
import NodeSwitcher from './NodeSwitcher.vue'

defineProps<{ username: string }>()
defineEmits<{ logout: [] }>()
const route = useRoute()
const router = useRouter()
const visibleGroups = computed(() => groups.map(g => ({ ...g, links: g.links.filter(l => canVisit(l.to)) })).filter(g => g.links.length))
const current = computed(() => visibleGroups.value.find(g => g.links.some(l => l.to === route.path)))
const globalGroup = computed(() => visibleGroups.value.find(g => g.id === 'global'))
const toolGroups = computed(() => visibleGroups.value.filter(g => g.id !== 'global'))
const { servers } = provideNodeList()
const multiNode = computed(() => servers.value.length > 1)
const currentServer = computed(() => current.value?.id === 'global' ? undefined : nodeID)
// 跨节点页面从概览进入服务器。其他页面沿用工具路径，文件、容器等参数留在原服务器。
const nodePath = computed(() => currentServer.value === undefined ? '/' : route.path)
const menuOpen = ref(false)
const menuGroup = ref('')
const compact = ref(false)
const folded = ref(false)
const expanded = ref('')
const tools = useTemplateRef('tools')
const windowPlatform = window.navigator.platform
function showMenu(group = '') {
  menuGroup.value = group
  menuOpen.value = true
}
async function toggleGroup(id: string) {
  expanded.value = expanded.value === id ? '' : id
  await nextTick()
  tools.value?.querySelector('.nav-group button[aria-expanded=true]')?.parentElement?.scrollIntoView({ block: 'nearest' })
}
watch(() => route.path, () => {
  expanded.value = route.path === '/programs' ? '' : current.value?.id ?? ''
  menuOpen.value = false
}, { immediate: true })
watch([() => route.path, multiNode], () => { folded.value = false })
watch([tools, () => route.path, multiNode, folded], () => {
  // 先展示当前服务器的工具。高度不足时，优先让选中的页面可见。
  tools.value?.querySelector('.current-server')?.parentElement?.scrollIntoView({ block: 'nearest' })
  tools.value?.querySelector('.router-link-exact-active')?.scrollIntoView({ block: 'nearest' })
}, { flush: 'post' })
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
  menuOpen.value = false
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
onMounted(() => window.addEventListener('keydown', shortcut))
onUnmounted(() => window.removeEventListener('keydown', shortcut))
watch(() => route.path, async () => {
  await nextTick()
  content.value?.focus({ preventScroll: true })
})
</script>

<template>
  <div class="workspace" :class="{ compact }">
    <a class="skip" href="#workspace-main">跳到主要内容</a>
    <aside class="rail" aria-label="工作区导航">
      <div class="brand-row">
        <router-link class="brand" to="/" aria-label="LPanel 概览"><AppIcon name="logo"/><span>LPanel</span></router-link>
        <button class="icon-btn" :aria-label="compact ? '展开导航' : '收起导航'" :title="compact ? '展开导航' : '收起导航'" @click="compact = !compact"><AppIcon name="sidebar"/></button>
      </div>
      <nav v-if="compact" class="nav-scroll mini" aria-label="工具分类">
        <button v-for="group in visibleGroups" :key="group.id" class="nav-link" :class="{ current: group.id === current?.id }" :title="group.name" @click="showMenu(group.id)">
          <AppIcon :name="group.icon"/>{{ group.name }}
        </button>
      </nav>
      <nav v-else class="main-nav" aria-label="主导航">
        <div v-if="globalGroup" class="global">
          <h2>{{ globalGroup.name }}</h2>
          <router-link v-for="item in globalGroup.links" :key="item.to" class="nav-link" :to="item.to">
            <AppIcon :name="item.icon"/>{{ item.label }}
          </router-link>
        </div>
        <h2 v-if="multiNode">服务器 <span class="count">{{ servers.length }}</span></h2>
        <h2 v-else>主机工具</h2>
        <div ref="tools" class="nav-scroll">
          <div v-for="server in servers" :key="server.id">
            <template v-if="multiNode">
              <button v-if="server.id === currentServer" class="nav-link server current-server" :title="server.name" :aria-expanded="!folded" @click="folded = !folded">
                <AppIcon :name="folded ? 'chevron' : 'down'"/>
                <i :class="{ online: server.state === 'online' }"/><span>{{ server.name }}</span>
                <small v-if="server.state === 'offline'">离线</small>
              </button>
              <a v-else class="nav-link server" :href="server.state === 'online' ? serverURL(server.id, nodePath) : undefined" :aria-disabled="server.state !== 'online'" :title="server.name">
                <AppIcon name="chevron"/>
                <i :class="{ online: server.state === 'online' }"/><span>{{ server.name }}</span>
                <small v-if="server.state === 'offline'">离线</small>
              </a>
            </template>
            <div v-if="!multiNode || (server.id === currentServer && !folded)" :class="{ branch: multiNode }">
              <div v-for="group in toolGroups" :key="group.id" class="nav-group">
                <router-link v-if="group.id === 'apps'" class="nav-link" to="/programs"><AppIcon name="play"/>程序管理</router-link>
                <button v-if="group.id !== 'host'" class="nav-link" :aria-expanded="expanded === group.id" :class="{ current: current?.id === group.id && expanded !== group.id && route.path !== '/programs' }" @click="toggleGroup(group.id)">
                  <AppIcon :name="group.icon"/>{{ group.name }}<AppIcon :name="expanded === group.id ? 'down' : 'chevron'"/>
                </button>
                <template v-for="item in group.links" :key="item.to">
                  <router-link v-if="group.id === 'host' || (expanded === group.id && item.to !== '/programs')" :to="item.to" class="nav-link" :class="{ child: group.id !== 'host' }">
                    <AppIcon :name="item.icon"/>{{ item.label }}
                  </router-link>
                </template>
              </div>
            </div>
          </div>
        </div>
      </nav>
      <button class="nav-link all" title="全部功能" aria-label="全部功能" @click="showMenu()"><AppIcon name="menu"/><span>全部功能</span></button>
    </aside>
    <div class="stage">
      <header class="toolbar">
        <button class="icon-btn mobile" title="打开菜单" aria-label="打开菜单" @click="showMenu()"><AppIcon name="menu"/></button>
        <NodeSwitcher v-if="multiNode || nodeID" :current="currentServer" :path="nodePath"/>
        <span v-else class="local"><AppIcon name="server"/>主面板</span>
        <span v-if="nodeID && activeNode" class="address" :title="activeNode.address">{{ activeNode.address }}</span>
        <span v-if="current" class="crumb">{{ current.name }} <AppIcon name="chevron"/> <b>{{ route.meta.title }}</b></span>
        <button class="jump" aria-label="查找页面" title="查找页面 (Ctrl / ⌘ K)" @click="showSearch"><AppIcon name="search"/><span>搜索页面与资源</span><kbd>{{ /Mac/.test(windowPlatform) ? '⌘ K' : 'Ctrl K' }}</kbd></button>
        <router-link v-if="!readOnly" class="icon-btn" to="/settings" title="面板设置" aria-label="面板设置"><AppIcon name="settings"/></router-link>
        <ThemeButton/>
        <span class="avatar" :title="username + (readOnly ? ' · 只读' : '')">{{ username.slice(0,1).toUpperCase() }}</span>
        <button title="退出登录" aria-label="退出登录" class="icon-btn" @click="$emit('logout')"><AppIcon name="logout"/></button>
      </header>
      <main id="workspace-main" ref="content" class="content" tabindex="-1"><slot/></main>
    </div>
    <el-dialog v-model="menuOpen" :title="menuGroup ? '选择工具' : '全部功能'" width="min(820px,94vw)" top="6vh" destroy-on-close>
      <button v-if="menuGroup" class="link" @click="menuGroup = ''">显示全部分类</button>
      <nav class="catalog" :class="{ single: menuGroup }" aria-label="全部功能">
        <section v-for="group in visibleGroups.filter(g => !menuGroup || g.id === menuGroup)" :key="group.id">
          <h2>{{ group.name }}</h2>
          <router-link v-for="item in group.links" :key="item.to" class="nav-link" :to="item.to" @click="menuOpen = false">
            <AppIcon :name="item.icon"/>{{ item.label }}
          </router-link>
        </section>
      </nav>
    </el-dialog>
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
.workspace { display: flex; height: 100dvh; overflow: hidden; }
.skip { position: fixed; z-index: 10; top: -100px; left: 8px; padding: 12px; background: var(--surface); }
.skip:focus { top: 8px; }
.stage, .rail { display: flex; flex-direction: column; min-width: 0; }
.stage { flex: 1; }
.content { min-height: 0; flex: 1; padding: var(--gap) var(--pad) var(--pad); outline: none; overflow: clip; }
.rail { flex: none; width: 208px; padding: 0 11px; border-right: 1px solid var(--line); background: var(--surface); }
.brand-row, .nav-link, .toolbar, .local, .crumb, .jump { display: flex; align-items: center; }
.brand-row { height: 56px; padding-left: 9px; justify-content: space-between; flex: none; }
.brand { font-size: 21px; }
.main-nav { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.global { padding-bottom: 10px; border-bottom: 1px solid var(--line); }
.nav-scroll { flex: 1; min-height: 0; overflow: auto; overscroll-behavior: contain; }
.nav-group + .nav-group { margin-top: 3px; }
.main-nav h2, .catalog h2 { display: flex; align-items: center; gap: 6px; font-size: 12px; font-weight: 550; color: var(--muted); margin: 12px 11px 5px; }
.count { font-variant-numeric: tabular-nums; min-width: 20px; text-align: center; padding-inline: 5px; border-radius: 5px; background: var(--soft); }
.nav-link { width: 100%; min-height: 37px; gap: 10px; border-radius: 7px; color: var(--text); padding: 6px 11px; font-weight: 500; cursor: pointer; text-align: left; }
.nav-link .icon + .icon, .destinations .icon:last-child { margin-left: auto; }
.nav-link:hover, .jump:hover { color: var(--accent); background: var(--wash); }
.nav-link:is(.router-link-exact-active,.current,[aria-selected=true]) { color: var(--accent); background: var(--tint); font-weight: 650; }
.nav-link.child { padding-left: 26px; font-size: 13px; }
.server { gap: 6px; padding-inline: 6px; }
.server span,.address { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.server i { width: 7px; height: 7px; border-radius: 50%; background: var(--muted); flex: none; }
.server .online { background: var(--el-color-success); }
.server small { margin-left: auto; font-size: 12px; white-space: nowrap; color: var(--muted); }
.server .icon { width: 15px; }
.current-server { position: sticky; top: 0; z-index: 1; background: var(--surface); color: var(--accent); font-weight: 650; }
.server[aria-disabled=true] { color: var(--muted); cursor: default; background: none; }
.server[aria-disabled=true] .icon { visibility: hidden; }
.branch { margin: 0 0 6px 15px; border-left: 1px solid var(--line); padding-left: 7px; }
.branch .nav-link { font-size: 13px; min-height: 32px; gap: 8px; padding: 5px 8px; }
.branch :is(.nav-link,.nav-group) { scroll-margin-top: 37px; }
.branch .nav-link.child { padding-left: 19px; }
.branch .nav-link .icon { width: 16px; }
.rail .all { margin-top: 5px; margin-bottom: 8px; flex: none; }
.compact .rail { width: 76px; padding: 0 6px; }
.compact .rail :is(.brand span,.all span) { display: none; }
.compact .rail :is(.all,.brand-row) { justify-content: center; padding: 0; }
.compact .brand-row { flex-direction: column; height: auto; padding-block: 10px; gap: 6px; }
.mini .nav-link { flex-direction: column; gap: 4px; font-size: 11px; padding: 11px 0; }
.mini .icon { width: 21px; height: 21px; }
.toolbar { flex: none; background: var(--surface); border-bottom: 1px solid var(--line); padding-inline: var(--pad); white-space: nowrap; height: 56px; gap: 6px; }
.local { gap: 7px; color: var(--ink); font-weight: 600; }
.toolbar > :deep(.el-dropdown) { min-width: 0; }
.address { font-size: 12px; color: var(--muted); max-width: 15vw; }
.crumb { margin-left: 10px; gap: 8px; padding-left: 16px; border-left: 1px solid var(--line); color: var(--muted); font-size: 13px; }
.crumb .icon { width: 14px; }
.jump { margin-left: auto; padding: 0 10px; border-radius: 7px; color: var(--muted); height: 34px; gap: 8px; font-size: 13px; }
.jump { background: var(--wash); }
kbd { margin-left: 30px; background: var(--surface); font: 11px/1.6 var(--font); border: 1px solid var(--line); padding: 0 5px; border-radius: 5px; }
.avatar { border-radius: 50%; background: var(--tint); color: var(--accent); font-weight: 650; width: 30px; height: 30px; display: grid; place-items: center; flex: none; margin-left: 4px; }
.mobile { display: none; }
.catalog { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,195px),1fr)); gap: 10px; }
.catalog.single section { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,195px),1fr)); }
.catalog.single h2 { grid-column: 1/-1; }
.catalog h2 { color: var(--accent); }
.destinations { max-height: 46vh; overflow: auto; margin-top: 14px; }
@media(max-width:1320px) {
  .address { display: none; }
  .toolbar { gap: 3px; }
}
@media(max-width:1100px) {
  .rail { width: 180px; padding: 0 6px; }
  .jump :is(span,kbd),.avatar { display: none; }
}
@media(max-height:760px) {
  .main-nav h2 { margin-block: 8px 4px; }
  .main-nav .nav-link { min-height: 32px; padding-block: 5px; }
  .global { padding-bottom: 6px; }
}
@media(max-width:820px), (max-height:500px) {
  .rail,.crumb { display: none; }
  .mobile { display: inline-flex; }
  .workspace .toolbar { height: calc(48px + env(safe-area-inset-top)); padding: env(safe-area-inset-top) 6px 0; }
  .toolbar :deep(.icon-btn), .toolbar .jump { width: 32px; justify-content: center; padding: 0; }
  .jump :is(span,kbd),.avatar { display: none; }
  .content { padding: 10px 10px max(10px,env(safe-area-inset-bottom)); }
  .catalog { grid-template-columns: repeat(2,minmax(0,1fr)); gap: 6px; }
  .catalog .nav-link { font-size: 13px; padding-inline: 5px; gap: 5px; overflow-wrap: anywhere; }
}
@media(max-height:500px) {
  .workspace .toolbar { height: calc(38px + env(safe-area-inset-top)); }
  .toolbar :deep(.icon-btn) { height: 36px; }
  .stage .content { padding-block: 6px; }
}
</style>
