<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ node: string; container: string; shell: string; visible: boolean }>()
const emit = defineEmits<{ status: [state: string] }>()
const box = useTemplateRef('box')
const term = new Terminal({
  cursorBlink: true, fontSize: 14, lineHeight: 1.25, fontFamily: 'ui-monospace, "Cascadia Code", Consolas, monospace',
  theme: { background: '#101b22', foreground: '#deefed', cursor: '#62d7bb', selectionBackground: '#325564' },
})
const fit = new FitAddon()
const keys = [['Esc', '\x1b'], ['Tab', '\t'], ['Ctrl C', '\x03'], ['↑', '\x1b[A'], ['↓', '\x1b[B'], ['←', '\x1b[D'], ['→', '\x1b[C']]
const ended = ref(false)
let ws: globalThis.WebSocket | undefined
let observer: globalThis.ResizeObserver | undefined
function send(message: object) {
  if (ws?.readyState === window.WebSocket.OPEN) ws.send(JSON.stringify(message))
}
function fitPane() {
  if (props.visible && box.value?.clientWidth) fit.fit()
}
function connect() {
  ended.value = false
  emit('status', '连接中')
  const url = new window.URL('/api/v1/terminal', window.location.href)
  url.protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  url.search = new window.URLSearchParams({ node: props.node, container: props.container, shell: props.shell, cols: String(term.cols), rows: String(term.rows) }).toString()
  ws = new window.WebSocket(url)
  ws.binaryType = 'arraybuffer'
  ws.onopen = () => {
    emit('status', '已连接')
    send({ cols: term.cols, rows: term.rows })
    if (props.visible) term.focus()
  }
  ws.onmessage = event => term.write(new Uint8Array(event.data))
  ws.onclose = e => {
    ended.value = true
    emit('status', '已断开')
    term.writeln(e.wasClean ? '\r\n会话已结束。' : '\r\n连接中断，请检查登录状态和节点连接。')
  }
}
watch(() => props.visible, async show => {
  if (!show) return
  await nextTick()
  fitPane()
  term.focus()
})
onMounted(() => {
  term.loadAddon(fit)
  term.open(box.value!)
  fitPane()
  term.onData(data => send({ data }))
  term.onResize(size => send(size))
  observer = new window.ResizeObserver(fitPane)
  observer.observe(box.value!)
  connect()
})
onUnmounted(() => {
  observer?.disconnect()
  if (ws) {
    ws.onclose = null
    ws.onmessage = null
    ws.close()
  }
  term.dispose()
})
</script>

<template>
  <section class="console">
    <div ref="box" class="screen"/>
    <div class="controls">
      <button v-if="ended" class="reconnect" @click="connect"><AppIcon name="restart"/>重新连接</button>
      <button v-for="[name,data] in keys" v-else :key="name" @click="send({ data }); term.focus()">{{ name }}</button>
      <button class="clear" @click="term.clear(); term.focus()">清屏</button>
    </div>
  </section>
</template>

<style scoped>
.console { min-height: 340px; display: grid; grid-template-rows: 1fr auto; color: #deefed; background: #101b22; border-radius: var(--radius); overflow: hidden; }
.screen { overflow: hidden; margin: 15px 6px 8px 15px; min-width: 0; min-height: 0; position: relative; }
.screen :deep(.xterm) { position: absolute; inset: 0; }
.controls { padding: 8px 12px; border-top: 1px solid #ffffff22; display: flex; align-items: center; gap: 5px; flex-wrap: wrap; }
.controls button { border-radius: 5px; background: #ffffff12; font-size: 12px; padding: 6px 10px; }
.controls button:hover { background: #ffffff25; }
.clear { margin-left: auto; }
.reconnect { display: flex; gap: 6px; align-items: center; color: #71ebc6; }
@media(max-width:580px) { .controls { gap: 3px; padding: 6px; } .controls button { padding: 7px; } .screen { margin: 10px 2px 6px 8px; } }
</style>
