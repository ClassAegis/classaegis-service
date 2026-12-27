<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ArrowRight, Download, Refresh } from '@element-plus/icons-vue'
import Icon from './WorkbenchIcon.vue'
import { finished, refreshTasks, startTask, taskState } from '../tasks'
import { detailPanels, driveDetails, linkRate, usage } from '../hardwareDetails'

const tabs = [
  ['overview', '概览', 'monitor'], ['cpu', '处理器', 'chip'], ['memory', '内存', 'chip'],
  ['boards', '主板', 'chip'], ['graphics', '显卡', 'monitor'], ['drives', '硬盘', 'disk'],
  ['network', '网络与音频', 'network'], ['os', '系统', 'file'], ['monitors', '显示器', 'monitor'],
  ['cameras', '摄像头', 'camera'],
]
const tab = ref('overview')
const requested = ref('')
const requestType = ref('DEVICE_INFO')
const busy = ref(false)
const error = ref('')
const pending = computed(() => taskState.tasks.find(task => task.id === requested.value))
const reading = computed(() => busy.value || (pending.value && !finished(pending.value)))
const cacheKey = 'classaegis.hardwareInventory.v1'
function readCache() {
  try {
    const cached = JSON.parse(localStorage.getItem(cacheKey))
    if (Array.isArray(cached?.result?.boards) && Number.isFinite(cached.updatedAt)) return cached
  } catch { /* A missing or invalid cache triggers a new read. */ }
  return null
}
const snapshot = ref(readCache())
const cacheError = ref('')
const latestConfig = computed(() => taskState.tasks.find(task => task.type === 'DEVICE_INFO' && task.status === 'SUCCESS' && Array.isArray(task.result?.boards)))
watch(latestConfig, task => {
  if (!task || task.updatedAt < (snapshot.value?.updatedAt ?? 0)) return
  const { cpuLoad, gpuLoad, temperatures, ...result } = task.result
  snapshot.value = { result, updatedAt: task.updatedAt }
  try {
    localStorage.setItem(cacheKey, JSON.stringify(snapshot.value))
    cacheError.value = ''
  } catch { cacheError.value = '配置已读取，本次会话有效。缓存保存失败。' }
}, { immediate: true })
const data = computed(() => snapshot.value?.result)
const sample = ref(null)
const usageError = ref('')
let mounted = false
let sampleRunning = false
let sampleTimer
const edid = computed(() => taskState.tasks.find(task => task.type === 'DISPLAY_EDID' && task.status === 'SUCCESS')?.result?.edid || [])
const failure = computed(() => error.value || taskState.error || (pending.value?.status === 'FAILED' ? pending.value.message || '读取失败，请重试。' : ''))
const unit = (value, suffix) => value == null || value === '' ? '' : `${value} ${suffix}`
const size = (value) => typeof value === 'number' ? `${Number((value / 2 ** 30).toFixed(1))} GiB` : ''
function date(value) {
  const time = value ? new Date(value) : null
  return time && Number.isFinite(time.getTime()) ? time.toLocaleString('zh-CN') : ''
}
const list = (key) => data.value?.[key] || []
const total = (items, key) => items.reduce((sum, item) => sum + (item[key] || 0), 0)
const join = (...parts) => parts.filter(Boolean).join(' · ')
const count = (items) => items.length ? `${items.length} 项` : ''
const ram = computed(() => data.value?.computer?.TotalPhysicalMemory)
const boot = computed(() => data.value?.secureBoot == null ? '' : data.value.secureBoot ? '开启' : '关闭')
const groups = computed(() => [
  ['cpu', 'CPU', 'chip', list('cpu')[0]?.Name, join(unit(list('cpu')[0]?.NumberOfCores, '核'), unit(list('cpu')[0]?.NumberOfLogicalProcessors, '线程'))],
  ['boards', '主板', 'chip', list('boards')[0]?.Product, data.value?.bios?.SMBIOSBIOSVersion],
  ['graphics', '显卡', 'monitor', list('graphics')[0]?.Name, count(list('graphics'))],
  ['memory', '内存', 'chip', size(ram.value), count(list('memory'))],
  ['drives', '硬盘', 'disk', list('drives')[0]?.Model, size(total(list('drives'), 'Size') || null)],
  ['monitors', '显示器', 'monitor', list('monitors')[0]?.Name || resolution(list('graphics')[0]), count(list('monitors'))],
  ['network', '音频', 'audio', list('sound')[0]?.Name, count(list('sound'))],
  ['network', '网卡', 'network', list('network')[0]?.Name, linkRate(list('network')[0]?.Speed)],
  ['os', '系统', 'file', data.value?.os?.Caption, data.value?.os?.BuildNumber],
  ['cameras', '摄像头', 'camera', list('cameras')[0]?.Name, count(list('cameras'))],
])
function resolution(device) {
  return device?.CurrentHorizontalResolution && device.CurrentVerticalResolution
    ? join(`${device.CurrentHorizontalResolution} × ${device.CurrentVerticalResolution}`, unit(device.CurrentRefreshRate, 'Hz'))
    : ''
}
const meters = computed(() => {
  const os = sample.value?.os
  const volumes = (sample.value?.volumes || []).filter(item => typeof item.Size === 'number' && typeof item.FreeSpace === 'number')
  const disk = total(volumes, 'Size')
  const free = total(volumes, 'FreeSpace')
  return [
    ['CPU', 'chip', unit(sample.value?.cpuClockMHz, 'MHz'), sample.value?.cpuLoad],
    ['内存', 'chip', size(ram.value), usage(os?.TotalVisibleMemorySize, os?.FreePhysicalMemory)],
    ['显卡', 'monitor', list('graphics')[0]?.Name, sample.value?.gpuLoad],
    ['磁盘', 'disk', disk ? `${size(disk - free)} / ${size(disk)}` : '', usage(disk, free)],
    ['温度', 'wave', unit(sample.value?.temperatures?.[0]?.Celsius, '°C'), null],
  ]
})
const panels = computed(() => detailPanels(tab.value, data.value, sample.value?.capturedAt ?? Date.now(), sample.value))
const volumes = computed(() => {
  if (tab.value !== 'drives' || !data.value) return []
  const drives = driveDetails(data.value)
  return list('volumes').map(volume => {
    const live = sample.value?.volumes?.find(item => item.DeviceID === volume.DeviceID)
    return {
      ...volume,
      ...live,
      used: usage(live?.Size, live?.FreeSpace),
      media: drives.find(drive => drive.letters.includes(volume.DeviceID))?.media,
    }
  })
})
const details = computed(() => {
  switch (tab.value) {
    case 'monitors': return [
      ...list('monitors').map(d => [d.Name || '显示器', [['状态', d.Active ? '活动' : '未活动'], ['设备实例', d.InstanceName]]]),
      ...edid.value.map(d => [d.name || 'EDID', [['厂商代码', d.manufacturer], ['产品编号', d.productId], ['校验', d.valid && d.checksumValid ? '通过' : '未通过']]]),
    ]
    case 'cameras': return list('cameras').map(d => [d.Name, [['设备实例', d.PNPDeviceID], ['状态', d.Status]]])
    default: return []
  }
})
async function read(type = 'DEVICE_INFO') {
  if (reading.value) return
  requestType.value = type
  busy.value = true
  error.value = ''
  try {
    const existing = taskState.tasks.find(task => task.type === type && !finished(task))
    const task = existing || await startTask(type, type === 'DEVICE_INFO' ? { hardware: true } : {})
    requested.value = task.id
  } catch (e) { error.value = String(e?.message || e) }
  finally { busy.value = false }
}
async function refreshUsage() {
  if (sampleRunning) return
  sampleRunning = true
  try {
    const result = await window.ocm?.getHardwareUsage?.()
    if (!Number.isFinite(result?.capturedAt)) throw Error('资源占用暂不可用')
    if (mounted) {
      sample.value = result
      usageError.value = ''
    }
  } catch {
    if (mounted) {
      sample.value = null
      usageError.value = '资源占用暂不可用，将自动重试'
    }
  } finally { sampleRunning = false }
}
onMounted(async () => {
  mounted = true
  refreshUsage()
  sampleTimer = setInterval(refreshUsage, 5000)
  if (snapshot.value) return
  await refreshTasks().catch(() => {})
  if (mounted && !snapshot.value) await read()
})
onUnmounted(() => {
  mounted = false
  clearInterval(sampleTimer)
})
function exportConfig() {
  if (!data.value) return
  const file = new Blob([JSON.stringify({ ...data.value, edid: edid.value, capturedAt: new Date(snapshot.value.updatedAt).toISOString() }, null, 2)], { type: 'application/json' })
  const url = URL.createObjectURL(file)
  const link = document.createElement('a')
  link.href = url
  link.download = `classaegis-hardware-${new Date().toISOString().slice(0, 10)}.json`
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
</script>

<template>
  <section class="inventory" aria-label="本机配置">
    <div class="inventory-toolbar">
      <h2>本机配置</h2>
      <div class="actions">
        <button type="button" :disabled="reading" @click="read()"><Refresh />{{ reading && requestType === 'DEVICE_INFO' ? '正在读取' : '重新读取' }}</button>
        <button type="button" :disabled="!data" @click="exportConfig"><Download />导出配置</button>
      </div>
    </div>
    <p v-if="failure" class="read-error" role="alert">{{ failure }}</p>
    <p v-if="cacheError" class="empty" role="status">{{ cacheError }}</p>
    <div class="computer">
      <div class="computer-icon"><Icon name="monitor" /></div>
      <div class="computer-info">
        <strong>{{ join(data?.computer?.Manufacturer, data?.computer?.Model) || data?.computer?.Name || '本机' }}</strong>
        <small>{{ join(data?.os?.Caption, data?.os?.OSArchitecture) || '—' }}</small>
        <small v-if="snapshot">{{ join(data.computer?.Name, '配置读取于 ' + date(snapshot.updatedAt)) }}</small>
      </div>
      <div class="firmware">
        <span>BIOS <b>{{ data?.bios?.SMBIOSBIOSVersion || '—' }}</b></span>
        <span>启动模式 <b>{{ data?.firmware || '—' }}</b></span>
        <span>安全启动 <b>{{ boot || '—' }}</b></span>
      </div>
    </div>
    <nav class="inventory-tabs" aria-label="硬件分类">
      <button v-for="[key, label, icon] in tabs" :key="key" type="button" :aria-pressed="tab === key" @click="tab = key">
        <Icon :name="icon" />{{ label }}
      </button>
    </nav>
    <div v-if="tab === 'overview'" class="overview">
      <div class="parts">
        <button v-for="[key, label, icon, name, meta] in groups" :key="label" type="button" @click="tab = key">
          <span class="part-icon"><Icon :name="icon" /></span><span class="part-label">{{ label }}</span>
          <span class="part-data"><strong>{{ name || '—' }}</strong><small v-if="meta">{{ meta }}</small></span>
          <ArrowRight class="arrow" />
        </button>
      </div>
      <aside class="resource" aria-label="资源用量">
        <header><Icon name="wave" /><h3>资源用量</h3><small>{{ sample ? date(sample.capturedAt) : '每 5 秒刷新' }}</small></header>
        <p v-if="usageError" class="empty">{{ usageError }}</p>
        <div v-for="[label, icon, value, percent] in meters" :key="label" class="meter">
          <div class="meter-text"><span><Icon :name="icon" />{{ label }}</span><strong>{{ value || '—' }}</strong></div>
          <div v-if="Number.isFinite(percent)" class="meter-ring" :aria-label="`${label} 使用率 ${Math.round(percent)}%`" :style="{ '--used': Math.max(0, Math.min(100, percent)) + '%' }">
            <span>{{ Math.round(percent) }}%</span>
          </div>
        </div>
      </aside>
    </div>
    <div v-else class="details">
      <section v-if="tab === 'drives' && data" class="detail-section">
        <h3 class="detail-heading"><Icon name="disk" />硬盘</h3>
        <h4 class="spec-heading">分区占用 <small>{{ volumes.length }} 个分区</small></h4>
        <div v-if="volumes.length" class="partition-grid">
          <div v-for="volume in volumes" :key="volume.DeviceID" class="partition">
            <div v-if="volume.used != null" class="meter-ring" :class="{ 'near-full': volume.used >= 85 }" :style="{ '--used': volume.used + '%' }"><span>{{ volume.used }}%</span></div>
            <div><strong>{{ volume.VolumeName || '本地磁盘' }}</strong>
              <small>{{ volume.used != null ? `${size(volume.Size - volume.FreeSpace)} / ${size(volume.Size)}` : '未获取到' }}</small>
              <small>{{ join(volume.DeviceID, volume.media, volume.FileSystem) }}</small>
            </div>
          </div>
        </div>
        <p v-else class="empty">未读取到分区</p>
      </section>
      <section v-for="(panel, i) in panels" :key="i" class="detail-section">
        <h3 class="detail-heading"><Icon :name="tabs.find(item => item[0] === tab)?.[2]" />{{ panel.title }}</h3>
        <div v-if="panel.metrics.length" class="spec-summary">
          <div v-if="panel.meter" class="summary-meter">
            <div class="meter-ring" :style="{ '--used': (panel.meter[1] ?? 0) + '%' }"><span>{{ Number.isFinite(panel.meter[1]) ? Math.round(panel.meter[1]) + '%' : '—' }}</span></div>
            <small>{{ panel.meter[0] }}</small>
          </div>
          <dl class="summary-values">
            <div v-for="[label, value, span] in panel.metrics" :key="label" :class="{ 'wide-field': span === 4 }">
              <dt>{{ label }}</dt><dd :class="{ unavailable: value == null || value === '' }">{{ value == null || value === '' ? '未获取到' : value }}</dd>
            </div>
          </dl>
        </div>
        <div v-for="(group, index) in panel.groups" :key="index" class="spec-group">
          <h4 v-if="group.title" class="spec-heading">{{ group.title }}</h4>
          <dl v-if="group.fields.length" class="spec-values">
            <div v-for="([label, value, span], fieldIndex) in group.fields" :key="fieldIndex" :class="{ 'span-two': span === 2, 'wide-field': span === 3 }">
              <dt>{{ label }}</dt><dd :class="{ unavailable: value == null || value === '' }">{{ value == null || value === '' ? '未获取到' : value }}</dd>
            </div>
          </dl>
          <p v-else class="empty">未获取到</p>
        </div>
      </section>
      <div v-if="tab === 'monitors'" class="actions">
        <button type="button" :disabled="reading" @click="read('DISPLAY_EDID')">读取 EDID</button>
      </div>
      <section v-for="([name, fields], i) in details" :key="i" class="device">
        <h3>{{ name || `设备 ${i + 1}` }}</h3>
        <dl><div v-for="[key, value] in fields" :key="key"><dt>{{ key }}</dt><dd>{{ value || '—' }}</dd></div></dl>
      </section>
      <p v-if="!details.length && !panels.length && !volumes.length" class="empty" role="status">{{ reading ? '正在读取设备' : '暂未读取到设备信息' }}</p>
    </div>
  </section>
</template>

<style scoped>
.inventory { min-width: 0; color: var(--ink); font-size: 12px; }
.inventory button { font: inherit; cursor: pointer; }
.inventory button:disabled { opacity: .55; cursor: default; }
.inventory button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.inventory svg { width: 15px; height: 15px; flex: 0 0 auto; }
.inventory-toolbar, .actions, .computer, .firmware, .resource header, .meter, .meter-text span { display: flex; align-items: center; gap: 8px; }
.inventory-toolbar { justify-content: space-between; gap: 12px; margin-bottom: 10px; }
h2 { margin: 0; font-size: 17px; }
h3 { margin: 0; font-size: 12px; }
.actions button { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); color: var(--ink); padding: 6px 10px; }
.actions button:hover:not(:disabled) { border-color: var(--accent); }
.computer { flex-wrap: wrap; gap: 12px; padding: 12px 14px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface); }
.computer-icon, .part-icon { display: grid; place-items: center; color: var(--accent); background: var(--accent-soft); border-radius: 6px; flex: 0 0 auto; }
.computer-icon { width: 40px; height: 40px; }
.computer-icon svg { width: 24px; height: 24px; }
.computer-info { min-width: 170px; flex: 1; display: grid; gap: 4px; overflow-wrap: anywhere; }
.computer-info strong { font-size: 14px; }
small, .part-label, dt { color: var(--slate); }
.firmware { flex-wrap: wrap; }
.firmware span { background: var(--surface-soft); padding: 5px 7px; border-radius: 5px; color: var(--slate); font-size: 10px; }
.firmware b { color: var(--ink); margin-left: 3px; }
.inventory-tabs { display: flex; gap: 3px; overflow: auto; margin: 10px 0 0; padding: 4px; border: 1px solid var(--line); border-radius: 8px 8px 0 0; background: var(--surface); }
.inventory-tabs button { display: flex; align-items: center; justify-content: center; gap: 4px; flex: 1 0 auto; background: transparent; color: var(--slate); border: 1px solid transparent; border-radius: 5px; padding: 6px 5px; white-space: nowrap; }
.inventory-tabs button[aria-pressed="true"] { background: var(--accent-soft); color: var(--accent); border-color: var(--line); }
.inventory-tabs button:hover { color: var(--accent); }
.overview, .details { border: 1px solid var(--line); border-top: 0; border-radius: 0 0 8px 8px; background: var(--surface); }
.overview { display: grid; grid-template-columns: minmax(0, 2.2fr) minmax(210px, 1fr); }
.parts { padding: 5px 12px; min-width: 0; }
.parts button { width: 100%; display: grid; grid-template-columns: 25px 46px minmax(0, 1fr) 13px; align-items: center; gap: 7px; padding: 5px 0; text-align: left; color: var(--ink); background: transparent; border: 0; border-bottom: 1px solid var(--line); min-height: 35px; }
.parts button:last-child { border-bottom: 0; }
.parts button:hover .part-data strong { color: var(--accent); }
.part-icon { width: 25px; height: 25px; }
.part-data { display: flex; align-items: baseline; flex-wrap: wrap; column-gap: 8px; overflow-wrap: anywhere; }
.part-data strong { font-size: 12px; font-weight: 600; }
.arrow { color: var(--muted); }
.resource { border-left: 1px solid var(--line); padding: 11px 12px; min-width: 0; }
.resource header { flex-wrap: wrap; margin-bottom: 4px; }
.resource header > svg { color: var(--accent); }
.resource header small { margin-left: auto; font-size: 9px; }
.meter { justify-content: space-between; padding: 8px 0; min-height: 49px; border-bottom: 1px solid var(--line); }
.meter:last-child { border: 0; }
.meter-text { display: grid; gap: 3px; overflow-wrap: anywhere; }
.meter-text span { color: var(--slate); }
.meter-text strong { font-size: 11px; }
.meter-ring { flex: 0 0 38px; height: 38px; display: grid; place-items: center; border-radius: 50%; background: conic-gradient(var(--accent) var(--used), var(--line) 0); }
.meter-ring span { display: grid; place-items: center; width: 32px; height: 32px; border-radius: 50%; background: var(--surface); font-size: 10px; }
.details { padding: 4px 14px; }
.detail-section { padding: 12px 0; }
.detail-section + .detail-section, .spec-group + .spec-group { border-top: 1px solid var(--line); }
.detail-heading, .spec-heading { display: flex; align-items: center; gap: 7px; }
.detail-heading svg { color: var(--accent); }
.spec-heading { margin: 9px 0 4px; font-size: 11px; }
.spec-heading::before { content: ''; width: 3px; height: 11px; border-radius: 2px; background: var(--accent); }
.spec-heading small { margin-left: auto; font-weight: 400; }
.spec-summary { display: flex; align-items: flex-end; gap: 16px; padding: 16px 0 11px; border-bottom: 1px solid var(--line); }
.summary-values, .spec-values { min-width: 0; margin: 0; }
.summary-values { flex: 1; grid-template-columns: repeat(4,minmax(0,1fr)); }
.summary-values dd { font-weight: 650; font-size: 13px; }
.summary-meter { display: grid; justify-items: center; gap: 4px; flex: 0 0 52px; }
.summary-meter .meter-ring { width: 46px; height: 46px; }
.summary-meter .meter-ring span { width: 39px; height: 39px; }
.spec-group { padding: 6px 0; }
.spec-values { grid-template-columns: repeat(3,minmax(0,1fr)); column-gap: 16px; row-gap: 0; }
.spec-values > div { display: grid; grid-template-columns: minmax(72px,auto) minmax(0,1fr); align-items: baseline; gap: 5px; padding: 5px 0; border-bottom: 1px solid var(--line); }
.spec-values dd { margin: 0; }
.spec-values .span-two { grid-column: span 2; }
.wide-field { grid-column: 1 / -1; }
.unavailable { color: var(--muted); font-weight: 400; }
.partition-grid { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); gap: 8px; }
.partition { display: flex; align-items: center; gap: 9px; min-width: 0; padding: 8px; border: 1px solid var(--line); border-radius: 8px; background: var(--surface-soft); }
.partition > div:last-child { display: grid; gap: 4px; overflow-wrap: anywhere; }
.partition .meter-ring span { background: var(--surface-soft); }
.near-full { background: conic-gradient(var(--danger) var(--used), var(--line) 0); }
.details .actions { padding: 8px 0; }
.device { border-bottom: 1px solid var(--line); padding: 10px 0; }
.device:last-child { border: 0; }
.device h3 { overflow-wrap: anywhere; }
dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(125px, 1fr)); gap: 10px; margin: 10px 0 0; }
dd { margin: 4px 0 0; overflow-wrap: anywhere; }
.read-error { color: var(--danger); }
.empty { color: var(--slate); }
@media (max-width: 650px) {
  .summary-values, .spec-values, .partition-grid { grid-template-columns: repeat(2,minmax(0,1fr)); }
  .overview { grid-template-columns: minmax(0, 1fr); }
  .resource { border-left: 0; border-top: 1px solid var(--line); }
  .inventory-toolbar { flex-wrap: wrap; }
}
</style>
