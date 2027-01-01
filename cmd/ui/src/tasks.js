// SPDX-License-Identifier: AGPL-3.0-only
import { reactive, watch } from 'vue'
import { status, refreshStatus } from './runtime'
import { duringWindowRequest, windowActive } from './windowLifecycle'

// Shared across page navigation. No fake successful fallback outside Tauri.
export const taskState = reactive({ tasks: [], error: '', loading: false })
let timer = null
let inFlight = null
let fallback = () => true
let visibilityEpoch = 0
watch(windowActive, () => { visibilityEpoch++ }, { flush: 'sync' })
export const finished = (task) => ['SUCCESS', 'FAILED', 'CANCELLED', 'INTERRUPTED'].includes(task.status)
export const taskLabel = (task) => task.status === 'EXECUTING' && task.cancelRequested ? '正在停止' : ({ EXECUTING: '执行中', RECOVERING: '待确认', INTERRUPTED: '已中断，结果未确认', SUCCESS: '已完成', FAILED: '失败', CANCELLED: '已取消' }[task.status] || task.status)

function bridge() {
  if (!window.ocm?.startTask || !window.ocm?.listTasks) throw Error('请在已对接核心服务的桌面程序中使用此功能')
  return window.ocm
}

export function refreshTasks() {
  if (status.value?.readOnly) {
    taskState.tasks = []
    taskState.error = status.value.unavailable?.EXECUTION || '本机任务尚未接入'
    return Promise.resolve()
  }
  if (inFlight) return inFlight
  const epoch = visibilityEpoch
  inFlight = Promise.resolve().then(async () => {
    clearTimeout(timer)
    try {
      const data = await bridge().listTasks()
      if (!Array.isArray(data.tasks)) throw Error('Core 返回的任务列表格式错误')
      if (epoch !== visibilityEpoch) return
      taskState.tasks = data.tasks
      taskState.error = data.storageError || ''
    } catch (error) {
      if (epoch === visibilityEpoch) taskState.error = String(error?.message || error)
      throw error
    } finally {
      inFlight = null
      if (windowActive.value && fallback() && taskState.tasks.some(task => !finished(task))) {
        timer = setTimeout(() => refreshTasks().catch(() => {}), 1500)
      }
    }
  })
  return inFlight
}

export async function refreshTasksAfterChange(isCurrent) {
  // An earlier snapshot may have been captured before the reported revision.
  if (inFlight) await inFlight.catch(() => {})
  if (windowActive.value && isCurrent()) return refreshTasks()
}

export function useTaskSync(enabled = () => true) {
  fallback = enabled
  watch([windowActive, enabled], ([active, polling], _, onCleanup) => {
    if (!active || !polling) return
    onCleanup(() => clearTimeout(timer))
    if (window.ocm?.listTasks) refreshTasksAfterChange(() => windowActive.value && enabled()).catch(() => {})
  }, { immediate: true, flush: 'sync' })
}

export function startTask(action, payload = {}, confirmed = false) {
  return duringWindowRequest(() => submitTask(action, payload, confirmed))
}

async function submitTask(action, payload, confirmed) {
  taskState.loading = true
  try {
    if (!status.value?.capabilities?.includes(action)) {
      await refreshStatus()
      if (!status.value?.capabilities?.includes(action)) throw Error(status.value?.unavailable?.[action] || '此功能暂不可用，请在首页重新体检')
    }
    const task = await bridge().startTask(action, payload, confirmed)
    taskState.tasks = [task, ...taskState.tasks.filter(item => item.id !== task.id)]
    taskState.error = ''
    // Await submission only; scans continue independently of the UI page.
    if (windowActive.value) refreshTasks().catch(() => {})
    return task
  } catch (error) { taskState.error = String(error?.message || error); throw error }
  finally { taskState.loading = false }
}

export async function cancelTask(id) {
  await duringWindowRequest(() => bridge().cancelTask(id))
  if (windowActive.value) await refreshTasks()
}
