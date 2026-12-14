import { effectScope, nextTick } from 'vue'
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
