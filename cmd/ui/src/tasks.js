// SPDX-License-Identifier: AGPL-3.0-only
import { reactive } from 'vue'
import { status, refreshStatus } from './runtime'

// Shared across page navigation. No fake successful fallback outside Tauri.
export const taskState = reactive({ tasks: [], error: '', loading: false })
let timer = null
let inFlight = null
export const finished = (task) => ['SUCCESS', 'FAILED', 'CANCELLED'].includes(task.status)
export const taskLabel = (task) => task.cancelRequested && !finished(task) ? '正在停止' : ({ EXECUTING: '执行中', SUCCESS: '已完成', FAILED: '失败', CANCELLED: '已取消' }[task.status] || task.status)

function bridge() {
  if (!window.ocm?.startTask || !window.ocm?.listTasks) throw Error('请在已对接核心服务的桌面程序中使用此功能')
  return window.ocm
}

export function refreshTasks() {
  if (inFlight) return inFlight
  inFlight = (async () => {
    clearTimeout(timer)
    try {
      const data = await bridge().listTasks()
      if (!Array.isArray(data.tasks)) throw Error('Core 返回的任务列表格式错误')
      taskState.tasks = data.tasks
      taskState.error = ''
    } catch (error) {
      taskState.error = String(error?.message || error)
      throw error
    } finally {
      inFlight = null
      if (taskState.tasks.some(task => !finished(task))) timer = setTimeout(() => refreshTasks().catch(() => {}), 1500)
    }
  })()
  return inFlight
}

export async function startTask(action, payload = {}, confirmed = false) {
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
    refreshTasks().catch(() => {})
    return task
  } catch (error) { taskState.error = String(error?.message || error); throw error }
  finally { taskState.loading = false }
}

export async function cancelTask(id) {
  await bridge().cancelTask(id)
  await refreshTasks()
}
