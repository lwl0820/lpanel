import { computed, inject, provide, watchEffect } from 'vue'
import { nodeID } from './api'
import { activeNode, nodes, isRegisteredNode } from './nodes-api'
import { useMonitorPoll } from './useMonitorPoll'

const key = Symbol('nodeList')

// 侧栏与各页面共用一份节点清单，节点管理还需要显示未完成的接入命令。
export function provideNodeList() {
  const { data, error, loading, refresh } = useMonitorPoll(nodes.list, '读取节点失败')
  const agents = computed(() => data.value?.nodes.filter(isRegisteredNode) ?? [])
  const servers = computed(() => {
    const local = {
      id: '', name: '主面板', state: 'online', address: '', group: '', tags: '', note: '',
      hostname: data.value?.local.hostname ?? '', summary: data.value?.local.summary ?? null,
    }
    return [local, ...agents.value]
  })
  watchEffect(() => { activeNode.value = agents.value.find(n => n.id === nodeID) })
  const list = { data, error, loading, refresh, agents, servers }
  provide(key, list)
  return list
}

export function useNodeList() {
  return inject<ReturnType<typeof provideNodeList>>(key)!
}
