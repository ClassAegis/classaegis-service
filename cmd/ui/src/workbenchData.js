// SPDX-License-Identifier: AGPL-3.0-only
export const number = value => typeof value === 'number' && Number.isFinite(value) ? value : null
export function bytes(value) {
  if (number(value) === null) return '—'
  const n = Math.max(0, value)
  if (n < 1024) return `${n} B`
  const unit = Math.min(3, Math.floor(Math.log(n) / Math.log(1024)))
  return `${(n / 1024 ** unit).toFixed(unit === 3 ? 2 : 1)} ${['B','KB','MB','GB'][unit]}`
}
export const count = value => number(value) === null ? '—' : value.toLocaleString('zh-CN')
export const percent = value => number(value) === null ? null : Math.max(0, Math.min(100, value))
export const array = value => Array.isArray(value) ? value : []
export function duration(value) {
  if (number(value) === null) return '—'
  if (value < 1000) return `${Math.round(value)} ms`
  if (value < 60000) return `${Math.round(value / 1000)} 秒`
  return `${Math.floor(value / 60000)} 分 ${Math.floor(value / 1000) % 60} 秒`
}
export function scanView(task) {
  const result = task?.result || {}; const progress = task?.progress || {}
  const cancelled = task?.status === 'CANCELLED' || result.cancelled === true
  const complete = task?.status === 'SUCCESS' && !cancelled
  const failed = task?.status === 'FAILED'
  const interrupted = task?.status === 'INTERRUPTED'
  const recovering = task?.status === 'RECOVERING'
  const running = !!task && !['SUCCESS','FAILED','CANCELLED','INTERRUPTED'].includes(task.status)
  return { running, complete, cancelled, failed, percent: complete ? 100 : percent(progress.percent),
    files: result.scannedFiles ?? progress.processed, threats: result.threatsTotal ?? progress.threats,
    bytes: result.scannedBytes, duration: result.durationMs,
    label: interrupted ? '扫描结果未确认' : recovering ? '正在确认扫描状态' : failed ? '扫描失败' : cancelled ? '扫描已停止' : complete ? '扫描完成' : running ? '正在检查文件' : '准备开始扫描',
    hint: interrupted ? task.message : recovering ? '正在向能力服务查询原任务' : failed ? '请查看下方失败原因后重试' : cancelled ? '显示已完成部分的统计' : complete ? (number(result.threatsTotal) === null ? '风险统计暂未返回' : result.threatsTotal > 0 ? '发现风险，请查看详细结果' : '本次扫描未发现风险') : running ? '扫描会在后台继续进行' : '选择路径后开始检查',
  }
}
