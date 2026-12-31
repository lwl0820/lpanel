<script setup lang="ts">
import { defineAsyncComponent, ref } from 'vue'
import { nodeID } from '../api'
import { activeNode } from '../nodes-api'
import AppIcon from './AppIcon.vue'

const TerminalPane = defineAsyncComponent(() => import('./TerminalPane.vue'))
const LogsView = defineAsyncComponent(() => import('../views/LogsView.vue'))
const tool = ref<'terminal' | 'logs'>()
const terminalOpen = ref(false)
const status = ref('')
function closeTerminal() {
  terminalOpen.value = false
  tool.value = undefined
  status.value = ''
}
</script>

<template>
  <section class="dock" :class="{ open: tool }" aria-label="工作台工具">
    <div class="dock-head">
      <button :aria-pressed="tool === 'terminal'" @click="terminalOpen = true; tool = tool === 'terminal' ? undefined : 'terminal'"><AppIcon name="terminal"/>终端</button>
      <button :aria-pressed="tool === 'logs'" @click="tool = tool === 'logs' ? undefined : 'logs'"><AppIcon name="log"/>日志中心</button>
      <span v-if="terminalOpen">{{ nodeID ? activeNode?.name || '从节点' : '主面板' }} · {{ status }}</span>
      <button v-if="tool" title="收起" aria-label="收起" @click="tool = undefined"><AppIcon name="down"/><b>收起</b></button>
      <button v-if="terminalOpen" title="关闭终端" aria-label="关闭终端" @click="closeTerminal"><AppIcon name="x"/></button>
    </div>
    <TerminalPane v-if="terminalOpen" v-show="tool === 'terminal'" :visible="tool === 'terminal'" :node="nodeID" shell="bash" container="" @status="status = $event"/>
    <LogsView v-if="tool === 'logs'" docked/>
  </section>
</template>

<style scoped>
.dock { flex: none; border-top: 1px solid var(--line); background: var(--surface); display: flex; flex-direction: column; }
.open { height: min(44dvh, max(260px,32dvh)); }
.dock-head { flex: none; display: flex; align-items: center; height: 36px; padding-inline: 6px; gap: 4px; font-size: 13px; }
button { display: flex; align-items: center; gap: 6px; padding: 6px 9px; white-space: nowrap; }
button:hover, button[aria-pressed=true] { color: var(--accent); background: var(--tint); }
button:nth-child(2) { margin-right: auto; }
span { white-space: nowrap; text-overflow: ellipsis; overflow: hidden; color: var(--muted); }
.dock > :deep(.console), .dock > :deep(.page) { flex: 1; min-height: 0; border-radius: 0; }
.dock > :deep(.page) { display: flex; flex-direction: column; overflow: auto; padding: var(--gap); }
.dock :deep(.list-panel) { flex: 1; min-height: 0; overflow: auto; }
b { display: none; }
@media(max-width:820px), (max-height:600px) {
  .open { padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom); }
  .open .dock-head { height: 46px; }
  b { display: inline; }
  button { padding-inline: 6px; }
}
</style>
