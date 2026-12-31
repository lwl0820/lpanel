<script setup lang="ts">
import { ElDropdown, ElDropdownItem, ElDropdownMenu } from 'element-plus'
import { activeNode } from '../nodes-api'
import { useNodeList } from '../useNodeList'
import { serverURL } from '../inventory'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ current?: string; path: string }>()
const { servers, error, loading } = useNodeList()
function switchTo(id: string) { window.location.assign(serverURL(id, props.path)) }
</script>

<template>
  <el-dropdown trigger="click" placement="bottom-start" max-height="min(350px, 100dvh - 76px)" @command="switchTo">
    <button class="target" title="切换节点" aria-label="切换节点">
      <AppIcon name="server"/>
      <strong v-if="current === undefined">全部服务器</strong>
      <strong v-else>{{ current ? activeNode?.name || (loading ? '正在连接…' : '从节点') : '主面板' }}</strong>
      <span v-if="current && !loading && activeNode?.state !== 'online'" class="pill warn">{{ error ? '状态未知' : activeNode ? '离线' : '已删除' }}</span>
      <AppIcon name="down"/>
    </button>
    <template #dropdown>
      <el-dropdown-menu class="server-options">
        <el-dropdown-item v-for="item in servers" :key="item.id" :command="item.id" :disabled="item.id === current || item.state !== 'online'">
          <AppIcon :name="item.id === current ? 'check' : item.id ? 'server' : 'overview'"/>
          <span>{{ item.name }}{{ item.state === 'online' ? '' : ' · 离线' }}</span>
        </el-dropdown-item>
        <el-dropdown-item v-if="error" disabled>{{ error }}</el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
</template>

<style scoped>
.target { display: flex; align-items: center; min-width: 0; gap: 7px; color: var(--ink); min-height: 36px; }
.target strong { color: inherit; max-width: min(18vw,230px); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.server-options { max-width: min(420px, 100vw - 56px); }
.server-options :deep(.el-dropdown-menu__item) { white-space: normal; overflow-wrap: anywhere; }
@media(max-width:580px) { .target strong { max-width: 28vw; } .target .icon:first-child { display: none; } }
</style>
