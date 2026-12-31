<script setup lang="ts">
import { ElDropdown, ElDropdownItem, ElDropdownMenu } from 'element-plus'
import { nodeID } from '../api'
import { activeNode, type PanelNode } from '../nodes-api'
import { serverURL } from '../inventory'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ nodes: PanelNode[]; error: string; loading: boolean; path: string }>()
function switchTo(id: string) { window.location.assign(serverURL(id, props.path)) }
</script>

<template>
  <el-dropdown trigger="click" placement="bottom-start" :max-height="350" @command="switchTo">
    <button class="target" title="切换节点" aria-label="切换节点">
      <AppIcon name="server"/>
      <strong>{{ !nodeID ? '主面板' : activeNode?.name || (loading ? '正在连接…' : '从节点') }}</strong>
      <span v-if="nodeID && !loading && activeNode?.state !== 'online'" class="pill warn">{{ error ? '状态未知' : activeNode ? '离线' : '已删除' }}</span>
      <AppIcon name="down"/>
    </button>
    <template #dropdown>
      <el-dropdown-menu>
        <el-dropdown-item command="" :disabled="!nodeID"><AppIcon :name="nodeID ? 'overview' : 'check'"/>主面板</el-dropdown-item>
        <el-dropdown-item v-for="item in nodes" :key="item.id" :command="item.id" :disabled="item.id === nodeID || item.state !== 'online'">
          <AppIcon :name="item.id === nodeID ? 'check' : 'server'"/>{{ item.name }}{{ item.state === 'online' ? '' : ' · 未连接' }}
        </el-dropdown-item>
        <el-dropdown-item v-if="error" disabled>{{ error }}</el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
</template>

<style scoped>
.target { display: flex; align-items: center; min-width: 0; gap: 7px; color: var(--header-ink,var(--ink)); min-height: 36px; }
.target strong { color: inherit; max-width: min(18vw,230px); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
@media(max-width:580px) { .target strong { max-width: 28vw; } .target .icon:first-child { display: none; } }
</style>
