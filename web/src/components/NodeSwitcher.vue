<script setup lang="ts">
import { watchEffect } from 'vue'
import { ElDropdown, ElDropdownItem, ElDropdownMenu } from 'element-plus'
import { nodeID, readOnly } from '../api'
import { activeNode, nodeHome, nodes } from '../nodes-api'
import { useMonitorPoll } from '../useMonitorPoll'
import AppIcon from './AppIcon.vue'

const { data, loading, error } = useMonitorPoll(nodes.list, '读取节点状态失败')
watchEffect(() => { activeNode.value = data.value?.nodes.find(node => node.id === nodeID) })
function switchTo(id: string) {
  window.location.assign(id ? nodeHome(id) : '/')
}
</script>

<template>
  <div class="node-bar">
    <AppIcon name="server"/>
    <el-dropdown trigger="click" placement="bottom-start" :max-height="350" @command="switchTo">
      <button class="target" title="切换节点" aria-label="切换节点">
        <strong>{{ activeNode?.name || (loading ? '正在连接…' : '从节点') }}</strong><AppIcon name="down"/>
      </button>
      <template #dropdown>
        <el-dropdown-menu>
          <el-dropdown-item command=""><AppIcon name="overview"/>主面板</el-dropdown-item>
          <el-dropdown-item v-for="item in data?.nodes" :key="item.id" :command="item.id" :disabled="item.id === nodeID || item.state !== 'online'">
            <AppIcon :name="item.id === nodeID ? 'check' : 'server'"/>{{ item.name }}
          </el-dropdown-item>
        </el-dropdown-menu>
      </template>
    </el-dropdown>
    <span v-if="error" class="danger" role="alert">{{ error }}</span>
    <span v-else-if="!loading && activeNode?.state !== 'online'" class="pill warn">{{ activeNode ? '离线' : '已删除' }}</span>
    <span v-else class="address">{{ activeNode?.address }}</span>
    <a class="link" :href="readOnly ? '/fleet' : '/nodes'">{{ readOnly ? '全局概览' : '返回节点管理' }}<AppIcon name="arrow"/></a>
  </div>
</template>

<style scoped>
.node-bar { flex: none; display: flex; align-items: center; gap: 10px; padding: 10px 16px; border: 1px solid var(--el-color-primary-light-7); border-radius: 12px; background: var(--tint); color: var(--accent); }
.node-bar > :deep(.el-dropdown) { min-width: 0; }
.target { display: flex; align-items: center; min-width: 0; gap: 8px; color: var(--accent); }
.target strong { color: inherit; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.address { font-size: 13px; color: var(--secondary); }
.link { margin-left: auto; flex: none; }
@media(max-width:820px) {
  .node-bar { position: sticky; top: calc(58px + env(safe-area-inset-top)); z-index: 4; gap: 7px; padding: 10px; }
  .address { display: none; }
  .link { font-size: 13px; }
}
</style>
