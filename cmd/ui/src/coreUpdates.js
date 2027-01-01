// SPDX-License-Identifier: AGPL-3.0-only
import { ref, watch } from 'vue'
import { applyCoreStatus, useRuntime } from './runtime'
import { refreshTasksAfterChange, useTaskSync } from './tasks'
import { windowActive } from './windowLifecycle'

export function useCoreUpdates() {
  const bridge = window.ocm
  const canWatch = typeof bridge?.waitCoreChange === 'function'
  // Older Core versions or temporary transport failure use the existing timers.
  const usePolling = ref(!canWatch)
  useRuntime(() => usePolling.value)
  useTaskSync(() => usePolling.value)
  if (!canWatch) return

  let subscription
  let timer
  let pending = false

  function schedule(delay = 0) {
    if (!subscription || pending) return
    clearTimeout(timer)
    timer = setTimeout(wait, delay)
  }

  async function wait() {
    const current = subscription
    if (!current || pending) return
    pending = true
    let delay = 0
    try {
      const update = await bridge.waitCoreChange(current.key, current.cursor)
      if (subscription !== current) return
      if (!update?.cursor || !update.tasksVersion) throw Error('Core 返回的状态同步格式错误')
      if (update.status) applyCoreStatus(update.status)
      usePolling.value = false
      if (current.tasksVersion !== update.tasksVersion) {
        if (!update.status?.readOnly) await refreshTasksAfterChange(() => subscription === current)
        if (subscription !== current) return
        current.tasksVersion = update.tasksVersion
      }
      current.cursor = update.cursor
      current.backoff = 1000
    } catch {
      if (subscription === current) {
        usePolling.value = true
        current.cursor = ''
        current.tasksVersion = ''
        delay = current.backoff
        current.backoff = Math.min(delay * 2, 15000)
      }
    } finally {
      pending = false
      schedule(subscription === current ? delay : 0)
    }
  }

  watch(windowActive, (active, _, onCleanup) => {
    if (!active) return
    const current = { key: randomKey(), cursor: '', tasksVersion: '', backoff: 1000 }
    subscription = current
    schedule()
    onCleanup(() => {
      subscription = undefined
      clearTimeout(timer)
      void bridge.stopCoreWatch?.(current.key)?.catch(() => {})
    })
  }, { immediate: true, flush: 'sync' })
}

export function randomKey() {
  return Array.from(globalThis.crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('')
}
