import { effectScope, nextTick, ref } from 'vue'
import { expect, test, vi } from 'vitest'
import { useMonitorPoll } from './useMonitorPoll'

test('暂停保留当前采样，恢复立即刷新，退出页面后停止请求', async () => {
  vi.useFakeTimers()
  const scope = effectScope()
  try {
    const read = vi.fn().mockResolvedValueOnce(1).mockResolvedValue(2)
    const poll = scope.run(() => useMonitorPoll(read, '读取失败'))!
    await nextTick()
    poll.paused.value = true
    await nextTick()
    await vi.advanceTimersByTimeAsync(10_000)
    expect(read).toHaveBeenCalledTimes(1)
    expect(poll.data.value).toBe(1)

    poll.paused.value = false
    await nextTick()
    expect(read).toHaveBeenCalledTimes(2)
    expect(poll.data.value).toBe(2)
    await vi.advanceTimersByTimeAsync(5000)
    expect(read).toHaveBeenCalledTimes(3)

    scope.stop()
    await vi.advanceTimersByTimeAsync(10_000)
    expect(read).toHaveBeenCalledTimes(3)
  } finally {
    scope.stop()
    vi.useRealTimers()
  }
})

test('节点切换后，旧清单的返回值不会覆盖新清单', async () => {
  const scope = effectScope()
  try {
    let finish!: (data: string) => void
    const oldList = new Promise<string>(resolve => { finish = resolve })
    const read = vi.fn().mockReturnValueOnce(oldList).mockResolvedValue('新清单')
    const poll = scope.run(() => useMonitorPoll(read, '读取失败'))!
    poll.refresh()
    await nextTick()
    await nextTick()
    finish('旧清单')
    await nextTick()
    expect(poll.data.value).toBe('新清单')
  } finally {
    scope.stop()
  }
})

test('按需加载节点列表时，首次打开菜单前不请求', async () => {
  const scope = effectScope()
  try {
    const read = vi.fn().mockResolvedValue([])
    const paused = ref(true)
    scope.run(() => useMonitorPoll(read, '读取失败', 5000, paused))
    expect(read).not.toHaveBeenCalled()
    paused.value = false
    await nextTick()
    expect(read).toHaveBeenCalledTimes(1)
  } finally {
    scope.stop()
  }
})
