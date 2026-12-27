// SPDX-License-Identifier: AGPL-3.0-only
import { ref, watch, onMounted, onUnmounted } from 'vue'
import { preferences } from './preferences'

export const status = ref(null)
export const error = ref('')
export const loaded = ref(false)
export const checking = ref(false)
export const lastChecked = ref(0)
let timer
let startupTimer
let attempts = 0
export async function refreshStatus() {
  if (checking.value) return
  checking.value = true
  try {
    const res = await window.ocm.getStatus()
    if (res?.ok && res.data) { status.value = res.data; error.value = '' }
    else { status.value = null; error.value = res?.error || '无法连接核心服务' }
  } catch (e) { status.value = null; error.value = String(e?.message || e || '无法连接核心服务') }
  finally {
    loaded.value = true
    lastChecked.value = Date.now()
    checking.value = false
    clearTimeout(startupTimer)
    if (!status.value?.abilityAlive && attempts++ < 12) startupTimer = setTimeout(refreshStatus, 2000)
  }
}
function scheduleRefresh() {
  clearInterval(timer)
  if (preferences.value.refreshInterval > 0) timer = setInterval(refreshStatus, preferences.value.refreshInterval * 1000)
}
export function useRuntime() {
  onMounted(() => { refreshStatus(); scheduleRefresh() })
  watch(() => preferences.value.refreshInterval, scheduleRefresh)
  onUnmounted(() => { clearInterval(timer); clearTimeout(startupTimer) })
}

const requirements = {
  antivirus: 'AV_STATUS', cleanup: 'CLEAN_SCAN', software: 'SOFTWARE_LIST',
  popup: 'POPUP_STATUS', tools: 'DEVICE_INFO', freeze: 'SYSTEM_RESTORE',
}
export function unavailable(page) {
  if (!requirements[page]) return ''
  if (!loaded.value) return '正在读取功能'
  if (!status.value?.abilityAlive) return '能力服务未就绪'
  const command = requirements[page]
  if (command && !status.value.capabilities?.includes(command)) return '本机未启用此功能'
  return ''
}
