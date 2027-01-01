// SPDX-License-Identifier: AGPL-3.0-only
import { ref } from 'vue'
import { preferences } from './preferences'
import { useVisiblePolling } from './windowLifecycle'

export const status = ref(null)
export const error = ref('')
export const loaded = ref(false)
export const checking = ref(false)
export const lastChecked = ref(0)
let inFlight
let attempts = 0
let streamUpdate = 0
export function applyCoreStatus(data) {
  streamUpdate++
  status.value = data
  error.value = ''
  loaded.value = true
  lastChecked.value = Date.now()
}
export function refreshStatus() {
  if (inFlight) return inFlight
  checking.value = true
  inFlight = Promise.resolve().then(async () => {
    const before = streamUpdate
    try {
      const res = await window.ocm.getStatus()
      if (before !== streamUpdate) return
      if (res?.ok && res.data) { status.value = res.data; error.value = '' }
      else { status.value = null; error.value = res?.error || '无法连接核心服务' }
    } catch (e) {
      if (before === streamUpdate) { status.value = null; error.value = String(e?.message || e || '无法连接核心服务') }
    }
    finally {
      loaded.value = true
      lastChecked.value = Date.now()
      checking.value = false
      inFlight = null
    }
  })
  return inFlight
}
export function useRuntime(enabled) {
  useVisiblePolling(async () => {
    await refreshStatus()
    if (status.value?.abilityAlive) attempts = 12
    else attempts++
  }, () => !status.value?.abilityAlive && attempts < 12 ? 2000 : preferences.value.refreshInterval * 1000,
  { intervalSetting: () => preferences.value.refreshInterval, enabled })
}

const requirements = {
  antivirus: 'AV_STATUS', cleanup: 'CLEAN_SCAN', software: 'SOFTWARE_LIST',
  popup: 'POPUP_STATUS', tools: 'DEVICE_INFO', freeze: 'SYSTEM_RESTORE',
}
export function unavailable(page) {
  if (!requirements[page]) return ''
  if (!loaded.value) return '正在读取功能'
  if (status.value?.readOnly) return status.value.unavailable?.EXECUTION || '本机任务尚未接入'
  if (!status.value?.abilityAlive) return '能力服务未就绪'
  const command = requirements[page]
  if (command && !status.value.capabilities?.includes(command)) return '本机未启用此功能'
  return ''
}
