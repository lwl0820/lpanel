<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch, watchEffect } from 'vue'
import { ElDialog } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import type { IconName } from '../icons'
import { nodeID, canVisit, readOnly } from '../api'
import { activeNode, nodes } from '../nodes-api'
import { serverURL } from '../inventory'
import { useMonitorPoll } from '../useMonitorPoll'
import { groups, pages, type NavItem } from '../navigation'
import { layout } from '../theme'
import AppIcon from './AppIcon.vue'
import AppearancePanel from './AppearancePanel.vue'
import ThemeButton from './ThemeButton.vue'
import NodeSwitcher from './NodeSwitcher.vue'
import WorkbenchDock from './WorkbenchDock.vue'

defineProps<{ username: string }>()
defineEmits<{ logout: [] }>()
const route = useRoute()
const router = useRouter()
const visibleGroups = computed(() => groups.map(g => ({ ...g, links: g.links.filter(l => canVisit(l.to)) })).filter(g => g.links.length))
const current = computed(() => visibleGroups.value.find(g => g.links.some(l => l.to === route.path)))
const globalPage = computed(() => current.value?.id === 'global')
const quickLinks = computed(() => ['/', '/programs', '/server/files', '/fleet'].filter(canVisit).map(path => pages.find(l => l.to === path)!))
const treeLinks = computed(() => ['/', '/programs', '/projects', '/server/files', '/terminal'].filter(canVisit).map(path => pages.find(l => l.to === path)!))
const switching = ref(false)
const pauseNodes = computed(() => !nodeID && layout.value !== 'tree' && !switching.value)
const { data, loading, error } = useMonitorPoll(nodes.list, '读取节点失败', 5000, pauseNodes)
watchEffect(() => { activeNode.value = data.value?.nodes.find(n => n.id === nodeID) })
const servers = computed(() => [{ id: '', name: '主面板', state: 'online' }, ...data.value?.nodes ?? []])
// 只沿用工具路径，文件目录、容器等参数属于原服务器。
const nodePath = computed(() => layout.value === 'tree' && !globalPage.value ? route.path : '/')
const menuOpen = ref(false)
const menuGroup = ref('')
const appearance = ref(false)
const compact = ref(false)
const expanded = ref('')
const section = ref('')
const topGroup = computed(() => visibleGroups.value.find(g => g.id === section.value) ?? current.value)
const windowPlatform = window.navigator.platform
const tabs = ref<(NavItem & { destination?: string })[]>([...quickLinks.value])
const keepTerminal = computed(() => layout.value === 'workbench' && tabs.value.some(item => item.to === '/terminal'))
const tabBar = useTemplateRef('tabBar')
function showMenu(group = '') {
  menuGroup.value = group
  menuOpen.value = true
}
function closeTab(index: number) {
  const [removed] = tabs.value.splice(index, 1)
  if (removed.to === route.path) {
    const next = tabs.value[Math.max(0, index - 1)]
    void router.push(next.destination ?? next.to)
  }
}
watch(layout, () => { compact.value = false })
watch([() => route.fullPath, layout], async () => {
  section.value = ''
  expanded.value = route.path === '/programs' ? '' : current.value?.id ?? ''
  menuOpen.value = false
  if (layout.value !== 'workbench') return
  const item = current.value?.links.find(l => l.to === route.path)
  if (!item) return
  const tab = tabs.value.find(l => l.to === item.to)
  if (tab) tab.destination = route.fullPath
  else tabs.value.push({ ...item, destination: route.fullPath })
  await nextTick()
  tabBar.value?.querySelector('.router-link-exact-active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}, { immediate: true })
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
  <div class="workspace" :class="[layout, { compact }]">
    <a class="skip" href="#workspace-main">跳到主要内容</a>
    <aside v-if="layout === 'sidebar' || layout === 'tree' || layout === 'workbench'" class="rail" aria-label="工作区导航">
      <div class="brand-row">
        <router-link class="brand" to="/" aria-label="LPanel 概览"><AppIcon name="logo"/><span>LPanel</span></router-link>
        <button v-if="layout !== 'workbench'" class="icon-btn" :aria-label="compact ? '展开导航' : '收起导航'" :title="compact ? '展开导航' : '收起导航'" @click="compact = !compact"><AppIcon name="sidebar"/></button>
      </div>
      <nav v-if="layout === 'workbench' || compact" class="nav-scroll mini" aria-label="工具分类">
        <button v-for="group in visibleGroups" :key="group.id" class="nav-link" :class="{ current: group.id === current?.id }" :title="group.name" @click="showMenu(group.id)">
          <AppIcon :name="group.icon"/>{{ group.name }}
        </button>
      </nav>
      <nav v-else-if="layout === 'sidebar'" class="nav-scroll" aria-label="主导航">
        <div v-for="group in visibleGroups" :key="group.id" class="nav-group">
          <h2 v-if="['global','host'].includes(group.id)">{{ group.name }}</h2>
          <router-link v-else-if="group.id === 'apps'" class="nav-link" to="/programs"><AppIcon name="play"/>程序管理</router-link>
          <button v-if="!['global','host'].includes(group.id)" class="nav-link" :aria-expanded="expanded === group.id" :class="{ current: current?.id === group.id && expanded !== group.id && route.path !== '/programs' }" @click="expanded = expanded === group.id ? '' : group.id">
            <AppIcon :name="group.icon"/>{{ group.name }}<AppIcon :name="expanded === group.id ? 'down' : 'chevron'"/>
          </button>
          <template v-for="item in group.links" :key="item.to">
            <router-link v-if="['global','host'].includes(group.id) || (expanded === group.id && item.to !== '/programs')" :to="item.to" class="nav-link" :class="{ child: !['global','host'].includes(group.id) }">
              <AppIcon :name="item.icon"/>{{ item.label }}
            </router-link>
          </template>
        </div>
      </nav>
      <nav v-else class="nav-scroll" aria-label="节点导航">
        <router-link v-for="item in visibleGroups.find(g => g.id === 'global')?.links" :key="item.to" class="nav-link" :to="item.to"><AppIcon :name="item.icon"/>{{ item.label }}</router-link>
        <h2>服务器 · {{ servers.length }}</h2>
        <p v-if="error" class="danger" role="alert">{{ error }}</p>
        <template v-for="server in servers" :key="server.id">
          <a class="nav-link" :class="{ selected: server.id === nodeID && !globalPage }" :href="server.state === 'online' ? serverURL(server.id, nodePath) : undefined" :title="server.name">
            <AppIcon :name="server.id === nodeID && !globalPage ? 'down' : 'chevron'"/>
            <i :class="{ online: server.state === 'online' }"/><span>{{ server.name }}</span>
          </a>
          <div v-if="server.id === nodeID && !globalPage" class="branch">
            <router-link v-for="item in treeLinks" :key="item.to" class="nav-link" :to="item.to"><AppIcon :name="item.icon"/>{{ item.label }}</router-link>
            <button class="nav-link" @click="showMenu()"><AppIcon name="more"/>更多工具</button>
          </div>
        </template>
      </nav>
      <button class="nav-link all" title="全部功能" aria-label="全部功能" @click="showMenu()"><AppIcon name="menu"/><span>全部功能</span></button>
    </aside>
    <div class="stage">
      <header class="toolbar">
        <button class="icon-btn mobile" title="打开菜单" aria-label="打开菜单" @click="showMenu()"><AppIcon name="menu"/></button>
        <router-link v-if="layout === 'top' || layout === 'tasks'" class="brand" to="/"><AppIcon name="logo"/>LPanel</router-link>
        <nav v-if="layout === 'top'" class="categories" aria-label="主导航">
          <button v-for="group in visibleGroups" :key="group.id" :aria-pressed="topGroup?.id === group.id" @click="section = group.id">{{ group.name }}</button>
        </nav>
        <nav v-if="layout === 'tasks'" class="categories" aria-label="常用页面">
          <button @click="showMenu()"><AppIcon name="menu"/>全部功能</button>
          <router-link v-for="item in quickLinks" :key="item.to" :to="item.to">{{ item.label }}</router-link>
        </nav>
        <NodeSwitcher @visible-change="switching = $event" :nodes="data?.nodes ?? []" :loading="loading" :error="error" :path="nodePath"/>
        <span v-if="nodeID && activeNode" class="address" :title="activeNode.address">{{ activeNode.address }}</span>
        <span v-if="layout !== 'top' && layout !== 'tasks' && current" class="crumb">{{ current.name }} <AppIcon name="chevron"/> <b>{{ route.meta.title }}</b></span>
        <button class="jump" aria-label="查找页面" title="查找页面 (Ctrl / ⌘ K)" @click="showSearch"><AppIcon name="search"/><span>搜索页面与资源</span><kbd>{{ /Mac/.test(windowPlatform) ? '⌘ K' : 'Ctrl K' }}</kbd></button>
        <router-link v-if="!readOnly" class="icon-btn" to="/settings" title="面板设置" aria-label="面板设置"><AppIcon name="settings"/></router-link>
        <button v-else class="icon-btn" title="界面风格" aria-label="界面风格" @click="appearance = true"><AppIcon name="overview"/></button>
        <ThemeButton/>
        <span class="avatar" :title="username + (readOnly ? ' · 只读' : '')">{{ username.slice(0,1).toUpperCase() }}</span>
        <button title="退出登录" aria-label="退出登录" class="icon-btn" @click="$emit('logout')"><AppIcon name="logout"/></button>
      </header>
      <nav v-if="layout === 'top'" class="subnav" aria-label="分类页面">
        <router-link v-for="item in topGroup?.links" :key="item.to" :to="item.to"><AppIcon :name="item.icon"/>{{ item.label }}</router-link>
        <button class="all" @click="showMenu()"><AppIcon name="menu"/>全部功能</button>
      </nav>
      <nav v-if="layout === 'workbench'" ref="tabBar" class="subnav tabs" aria-label="已打开的页面">
        <div v-for="(item,i) in tabs" :key="item.to">
          <router-link :to="item.destination ?? item.to"><AppIcon :name="item.icon"/>{{ item.label }}</router-link>
          <button v-if="tabs.length > 1" class="icon-btn" :aria-label="'关闭' + item.label" :title="'关闭' + item.label" @click="closeTab(i)"><AppIcon name="x"/></button>
        </div>
        <button aria-label="打开页面" title="打开页面" @click="showMenu()"><AppIcon name="plus"/></button>
      </nav>
      <main id="workspace-main" ref="content" class="content" tabindex="-1"><slot :keep-terminal="keepTerminal"/></main>
      <WorkbenchDock v-if="layout === 'workbench' && !readOnly"/>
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
    <el-dialog v-model="appearance" title="外观设置" width="min(980px,94vw)" top="6vh"><AppearancePanel/></el-dialog>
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
.tree .rail { width: 226px; }
.brand-row, .nav-link, .toolbar, .categories, .crumb, .jump, .subnav, .tabs div, .subnav a, .subnav button, .categories button { display: flex; align-items: center; }
.brand-row { height: 60px; padding-left: 9px; justify-content: space-between; flex: none; }
.brand { font-size: 21px; }
.nav-scroll { flex: 1; overflow: auto; padding-block: 5px; }
.nav-group + .nav-group { margin-top: 4px; }
h2 { font-size: 12px; font-weight: 550; color: var(--muted); margin: 12px 11px 5px; }
.nav-link { width: 100%; min-height: 37px; gap: 10px; border-radius: min(8px,var(--radius)); color: var(--text); padding: 6px 11px; font-weight: 500; cursor: pointer; text-align: left; }
.nav-link .icon + .icon, .destinations .icon:last-child { margin-left: auto; }
.nav-link:hover, .jump:hover { color: var(--accent); background: var(--wash); }
.nav-link:is(.router-link-exact-active,.current,[aria-selected=true]), .categories :is([aria-pressed=true],.router-link-exact-active) { color: var(--accent); background: var(--tint); font-weight: 650; }
.nav-link.child { padding-left: 26px; font-size: 13px; }
.nav-link span,.address { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.nav-link i { width: 7px; height: 7px; border-radius: 50%; background: var(--muted); flex: none; }
.nav-link .online { background: var(--el-color-success); }
.nav-link.selected { color: var(--accent); font-weight: 650; }
.nav-link:not([href]):is(a) { color: var(--muted); cursor: default; }
.branch { margin: 0 0 6px 18px; border-left: 1px solid var(--line); padding-left: 8px; }
.branch .nav-link { font-size: 13px; min-height: 33px; }
.rail .all { margin-block: 8px; flex: none; }
:is(.compact,.workbench) .rail { width: 76px; padding: 0 6px; }
:is(.compact,.workbench) .rail :is(.brand span,.all span) { display: none; }
:is(.compact,.workbench) .rail :is(.all,.brand-row) { justify-content: center; padding: 0; }
.compact:not(.workbench) .brand-row { flex-direction: column; height: auto; padding-block: 10px; gap: 6px; }
.mini .nav-link { flex-direction: column; gap: 4px; font-size: 11px; padding: 11px 0; }
.mini .icon { width: 21px; height: 21px; }
.toolbar, .subnav { flex: none; background: var(--surface); border-bottom: 1px solid var(--line); padding-inline: var(--pad); white-space: nowrap; }
.toolbar { height: 56px; gap: 6px; }
.toolbar > :deep(.el-dropdown) { min-width: 0; }
.address { font-size: 12px; color: var(--muted); max-width: 15vw; }
.crumb { margin-left: 10px; gap: 8px; padding-left: 16px; border-left: 1px solid var(--line); color: var(--muted); font-size: 13px; }
.crumb .icon { width: 14px; }
.jump { margin-left: auto; padding: 0 10px; border-radius: 7px; color: var(--muted); height: 34px; gap: 8px; font-size: 13px; }
.jump:has(span) { background: var(--wash); }
kbd { margin-left: 30px; background: var(--surface); font: 11px/1.6 var(--font); border: 1px solid var(--line); padding: 0 5px; border-radius: 5px; }
.avatar { border-radius: 50%; background: var(--tint); color: var(--accent); font-weight: 650; width: 30px; height: 30px; display: grid; place-items: center; flex: none; margin-left: 4px; }
.categories { gap: 4px; margin: 0 auto 0 18px; overflow-x: auto; }
.categories :is(a,button) { color: var(--text); padding: 8px 12px; border-radius: 7px; gap: 7px; }
.categories :is(a,button):hover { background: var(--wash); }
.top .toolbar { --header-ink: #fff; background: #103d36; border: none; }
.top .toolbar :is(.brand,button,.address), .top .toolbar :deep(.icon-btn) { color: #d8eae6; }
.top .toolbar .brand { color: white; }
.top .toolbar :deep(.logo path) { fill: #63e5bf; }
.top .toolbar :is(button:hover,[aria-pressed=true]), .top .toolbar :deep(.icon-btn:hover) { background: #ffffff1a; color: white; }
:is(.top,.tasks) .jump { margin: 0; background: none; }
:is(.top,.tasks) .jump :is(span,kbd), .mobile { display: none; }
.subnav { height: 43px; gap: 6px; overflow-x: auto; }
.subnav :is(a,button) { gap: 7px; height: 100%; padding: 0 12px; color: var(--secondary); border-bottom: 2px solid transparent; }
.subnav :is(a:hover,button:hover,.router-link-exact-active) { color: var(--accent); border-color: var(--accent); }
.subnav .all { margin-left: auto; }
.workbench .toolbar { height: 46px; }
.tabs { height: 37px; padding: 0; background: var(--canvas); gap: 0; }
.tabs div { height: 100%; border-right: 1px solid var(--line); border-top: 2px solid transparent; font-size: 13px; }
.tabs div:has(.router-link-exact-active) { background: var(--surface); border-top-color: var(--accent); }
.tabs .icon-btn { width: 27px; padding: 0; }
.tabs .icon-btn .icon { width: 14px; }
.tabs a.router-link-exact-active { border-color: transparent; }
.catalog { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,195px),1fr)); gap: 10px; }
.catalog.single section { display: grid; grid-template-columns: repeat(auto-fit,minmax(min(100%,195px),1fr)); }
.catalog.single h2 { grid-column: 1/-1; }
.catalog h2 { color: var(--accent); }
.destinations { max-height: 46vh; overflow: auto; margin-top: 14px; }
@media(max-width:820px), (max-height:600px) {
  .workspace:has(.dock.open) :is(.rail,.toolbar,.subnav,.content) { display: none; }
  .workspace .dock.open { min-height: 0; flex: 1; }
}
@media(max-width:1320px) {
  .categories { gap: 0; margin-left: 10px; }
  .categories :is(a,button) { padding-inline: 8px; }
  .address { display: none; }
  .toolbar { gap: 3px; }
}
@media(max-width:1100px) {
  .rail, .tree .rail { width: 180px; padding: 0 6px; }
  .jump :is(span,kbd),.avatar { display: none; }
  .categories { font-size: 13px; }
  .categories :is(a,button) { padding-inline: 6px; }
  .mobile { display: inline-flex; }
  .workspace .rail + .stage .mobile { display: none; }
}
@media(max-width:900px) {
  .categories { display: none; }
  .toolbar .brand { margin-right: auto; }
}
@media(max-width:820px) {
  .rail,.crumb { display: none; }
  .workspace .rail + .stage .mobile { display: inline-flex; }
  .workspace .toolbar { height: calc(48px + env(safe-area-inset-top)); padding: env(safe-area-inset-top) 6px 0; }
  .toolbar .brand { font-size: 17px; }
  .toolbar .brand .logo { width: 23px; height: 23px; }
  .toolbar :deep(.icon-btn), .toolbar .jump { width: 32px; justify-content: center; padding: 0; }
  .subnav { height: 37px; font-size: 13px; padding-inline: 3px; }
  .subnav :is(a,button) { padding-inline: 8px; }
  .content { padding: 10px 10px max(10px,env(safe-area-inset-bottom)); }
  .catalog { grid-template-columns: repeat(2,minmax(0,1fr)); gap: 6px; }
  .catalog .nav-link { font-size: 13px; padding-inline: 5px; gap: 5px; }
}
@media(max-width:520px) {
  .toolbar .brand { display: none; }
  .workspace .jump { margin-left: auto; }
  .catalog .nav-link { overflow-wrap: anywhere; }
}
@media(max-height:500px) {
  .workspace .toolbar { height: calc(38px + env(safe-area-inset-top)); }
  .toolbar :deep(.icon-btn) { height: 36px; }
  .workspace .subnav { height: 33px; }
  .stage .content { padding-block: 6px; }
  .workspace .rail, .crumb { display: none; }
  .workspace .rail + .stage .mobile { display: inline-flex; }
}
</style>
