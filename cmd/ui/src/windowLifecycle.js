// SPDX-License-Identifier: AGPL-3.0-only
import { computed, onUnmounted, ref, watch } from 'vue'

const nativeActive = ref(!window.__TAURI__?.core?.invoke)
const documentVisible = ref(!document.hidden)
export const windowActive = computed(() => nativeActive.value && documentVisible.value)
document.addEventListener('visibilitychange', () => { documentVisible.value = !document.hidden })

const releaseBlocks = new Set()
let composing = false
document.addEventListener('compositionstart', () => { composing = true })
document.addEventListener('compositionend', () => { composing = false })
export function useReleaseBlock(blocked) {
  releaseBlocks.add(blocked)
  onUnmounted(() => releaseBlocks.delete(blocked))
}

let pendingRequests = 0
export async function duringWindowRequest(request) {
  pendingRequests++
  try { return await request() }
  finally { pendingRequests-- }
}

export async function connectWindowLifecycle(snapshot) {
  if (!window.ocm?.windowReady) return
  let revision = 0
  await window.ocm.onWindowEvent('main-window-active', ({ payload }) => {
    revision++
    nativeActive.value = payload
  })
  await window.ocm.onWindowEvent('main-window-release', ({ payload: generation }) => {
    const ready = !composing && !pendingRequests && ![...releaseBlocks].some(blocked => blocked())
    void window.ocm.releaseWindow(generation, ready ? snapshot() : null).catch(console.error)
  })
  const before = revision
  const active = await window.ocm.windowReady()
  if (revision === before) nativeActive.value = active
}

export function useVisiblePolling(refresh, delay, { onResume, intervalSetting, enabled = () => true } = {}) {
  let inFlight
  watch([windowActive, enabled, intervalSetting || (() => 0)], ([active, polling], _, onCleanup) => {
    if (!active || !polling) return
    let timer
    let stopped = false
    function schedule() {
      const ms = typeof delay === 'function' ? delay() : delay
      if (ms > 0) timer = setTimeout(tick, ms)
    }
    async function tick() {
      const request = inFlight || (inFlight = Promise.resolve().then(() => {
        if (windowActive.value && enabled()) return refresh()
      }))
      try { await request }
      catch (error) { console.error(error) }
      finally {
        if (inFlight === request) inFlight = null
        if (!stopped) schedule()
      }
    }
    onCleanup(() => {
      stopped = true
      clearTimeout(timer)
    })
    onResume?.()
    void tick()
  }, { immediate: true, flush: 'sync' })
}
