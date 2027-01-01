<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessageBox } from 'element-plus'
import { taskState, startTask, refreshTasks, cancelTask, finished, taskLabel } from '../tasks'
import TaskResult from './TaskResult.vue'
import MessageActions from './MessageActions.vue'
import VisualWorkbench from './VisualWorkbench.vue'
import { bytes } from '../workbenchData'
import { duringWindowRequest, useReleaseBlock, windowActive } from '../windowLifecycle'

const props = defineProps({ page: String, operation: String, restoredOperation: Boolean })
const mode = ref(props.operation === 'full-scan' ? 'full' : props.operation === 'custom-scan' ? 'custom' : 'quick')
const scanPage = computed(() => ['quick-scan', 'full-scan', 'custom-scan'].includes(props.operation))
const paths = ref('')
const database = computed(() => taskState.tasks.find(t => t.type === 'AV_DB_INFO')?.result)
const rulesPath = ref('')
const mac = ref('')
const error = ref('')
const busy = ref(false)
const selectedCategories = ref([])
const fallbackCatalog = [
  ['temp','系统临时文件','临时文件'], ['browser_cache','Chrome 和 Edge 缓存','浏览器缓存'],
  ['wer','错误报告','诊断文件'], ['d3dscache','DirectX 着色器缓存','系统缓存'],
  ['thumbcache','缩略图缓存','系统缓存'], ['recycle_bin','回收站','回收站'],
  ['windows_update','Windows 更新缓存','系统缓存'],
].map(([id, name, group]) => ({ id, name, group, recommended: !['recycle_bin','windows_update'].includes(id) }))
const catalog = computed(() => {
  const current = taskState.tasks.find(task => task.type === 'CLEAN_STATUS' && task.status === 'SUCCESS')?.result?.catalog
  return Array.isArray(current) ? current : fallbackCatalog
})
const categories = computed(() => catalog.value.map(({ id, name }) => [id, name]))
const categoryGroups = computed(() => {
  const groups = new Map()
  for (const category of catalog.value) {
    if (!groups.has(category.group)) groups.set(category.group, [])
    groups.get(category.group).push(category)
  }
  return Array.from(groups)
})
const cleanupPage = computed(() => props.page === 'cleanup' && props.operation !== 'clean-records')
const showResults = ref(false)
const selectionEdited = ref(false)
useReleaseBlock(() => !!(busy.value || paths.value || rulesPath.value || mac.value || selectionEdited.value))
const cleanPending = computed(() => taskState.tasks.some(task => /^CLEAN_(SCAN|RUN)$/.test(task.type) && !finished(task)))
function selectRecommended() {
  selectedCategories.value = catalog.value.filter(item => item.recommended && (
    props.operation === 'clean-system' ? ['临时文件','系统缓存','诊断文件'].includes(item.group)
      : props.operation === 'clean-cache' ? ['浏览器缓存','应用缓存','AI 应用缓存'].includes(item.group) : true
  )).map(item => item.id)
}
function toggleGroup(items) {
  selectionEdited.value = true
  const ids = new Set(items.map(item => item.id))
  selectedCategories.value = items.every(item => selectedCategories.value.includes(item.id))
    ? selectedCategories.value.filter(id => !ids.has(id))
    : [...new Set([...selectedCategories.value, ...ids])]
}
const taskPattern = computed(() => ({
  'quick-scan': /^AV_SCAN$/, 'full-scan': /^AV_SCAN$/, 'custom-scan': /^AV_SCAN$/, 'scan-records': /^AV_SCAN$/,
  quarantine: /^AV_QUARANTINE_/, database: /^AV_DB_/,
  'clean-all': /^CLEAN_(SCAN|RUN)$/, 'clean-system': /^CLEAN_(SCAN|RUN)$/, 'clean-cache': /^CLEAN_(SCAN|RUN)$/, 'clean-records': /^CLEAN_/,
  'popup-settings': /^POPUP_(STATUS|SET_ENABLED)$/, 'popup-rules': /^POPUP_RULES_/, 'popup-records': /^POPUP_GET_EVENTS$/,
  processes: /^PROC_/, network: /^WOL_ARP$/, wake: /^WOL_WAKE$/, audit: /^DEVICE_INFO$/,
  hardware: /^(DISPLAY_|AUDIO_|CAMERA_)/, messages: /^(SEND_MESSAGE|MESSAGE_CLOSE)$/,
}[props.operation]))
const tasks = computed(() => taskState.tasks.filter(task => taskPattern.value?.test(task.type)))
const scanning = computed(() => taskState.tasks.some(task => task.type === 'AV_SCAN' && !finished(task)))
const title = { SEND_MESSAGE:'显示消息', MESSAGE_CLOSE:'结束消息', AV_STATUS:'查杀状态', AV_DB_INFO:'病毒库', AV_SCAN:'病毒扫描', AV_DB_UPDATE:'更新本地病毒库', AV_QUARANTINE_LIST:'隔离区', AV_QUARANTINE_RESTORE:'恢复隔离文件', AV_QUARANTINE_DELETE:'删除隔离文件', CLEAN_STATUS:'清理记录', CLEAN_SCAN:'垃圾扫描', CLEAN_RUN:'垃圾清理', POPUP_STATUS:'拦截状态', POPUP_SET_ENABLED:'拦截开关', POPUP_RULES_UPDATE:'规则与白名单更新', POPUP_GET_EVENTS:'拦截记录', PROC_LIST:'进程列表', PROC_SPEEDUP:'释放进程工作集', PROC_USAGE_STATUS:'软件使用统计', DEVICE_INFO:'设备信息', WOL_ARP:'邻居设备', WOL_WAKE:'远程唤醒', DISPLAY_LIST:'显示器', DISPLAY_ADAPTERS:'适配器', DISPLAY_EDID:'显示器 EDID', AUDIO_LIST_DEVICES:'音频设备', CAMERA_LIST:'摄像头清单' }
const avStatus = computed(() => taskState.tasks.find(t => t.type==='AV_STATUS')?.result)
const popupStatus = computed(() => taskState.tasks.find(t => t.type==='POPUP_STATUS' && t.status==='SUCCESS')?.result)
const quarantine = computed(() => taskState.tasks.find(t => t.type==='AV_QUARANTINE_LIST' && t.status==='SUCCESS')?.result?.items || [])
const cleanScan = computed(() => { const latest = taskState.tasks.find(t => t.type==='CLEAN_SCAN'); return latest?.status==='SUCCESS' && latest.result?.cancelled !== true ? latest : undefined })
const scannedCategories = computed(() => cleanScan.value?.result?.categories || [])
const scannedById = computed(() => new Map(scannedCategories.value.map(item => [item.id, item])))
const canClean = computed(() => cleanScan.value?.result?.totalFiles > 0 && !cleanPending.value &&
  !tasks.value.slice(0, tasks.value.findIndex(t => t.id === cleanScan.value.id)).some(t => t.type === 'CLEAN_RUN') &&
  scannedCategories.value.length === selectedCategories.value.length &&
  scannedCategories.value.every(item => selectedCategories.value.includes(item.id)))
const cleanResult = computed(() => tasks.value.find(task => task.type === 'CLEAN_RUN' && task.status === 'SUCCESS')?.result)
function initializeCleanSelection() {
  const saved = scannedCategories.value.map(item => item.id)
  if (props.operation === 'clean-all' && saved.length && saved.every(id => catalog.value.some(item => item.id === id))) {
    selectedCategories.value = saved
  } else {
    selectRecommended()
  }
}
watch(catalog, () => {
  if (cleanupPage.value && !selectionEdited.value && !cleanPending.value) initializeCleanSelection()
})

async function submit(action, payload = {}, confirmation = '') {
  busy.value = true; error.value = ''
  try {
    return await duringWindowRequest(async () => {
      if (confirmation) await ElMessageBox.confirm(confirmation, title[action] || '确认操作', { confirmButtonText:'确认执行', cancelButtonText:'取消', type:'warning' })
      return startTask(action, payload, !!confirmation)
    })
  } catch (e) { if (e !== 'cancel' && e !== 'close') error.value = String(e?.message || e) }
  finally { busy.value = false }
}
async function refresh() { try { await refreshTasks(); error.value='' } catch(e) { error.value=String(e?.message || e) } }
async function stop(task) { try { await cancelTask(task.id) } catch(e) { error.value=String(e?.message || e) } }
function scan() {
  const payload = { mode:mode.value }
  if (mode.value==='custom') { payload.paths=paths.value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean); if(!payload.paths.length){error.value='请填写需要扫描的路径，每行一项';return} }
  submit('AV_SCAN',payload)
}
function scanClean() {
  if (!selectedCategories.value.length || cleanPending.value) return
  showResults.value = false
  submit('CLEAN_SCAN', { categories: [...selectedCategories.value] })
}
function runClean() {
  if (!canClean.value) return
  const { scanId, totalFiles, totalBytes } = cleanScan.value.result
  const categories = scannedCategories.value.map(item => item.id)
  const recycleNote = categories.includes('recycle_bin') ? ' 所选项目包含回收站，确认后会清空。' : ''
  submit('CLEAN_RUN', { categories, scanId },
    `扫描发现 ${totalFiles} 项，约 ${bytes(totalBytes)}。确认后将重新检查所选目录并永久删除符合条件的文件。${recycleNote}`)
}
const seen = new Set(taskState.tasks.map(task => task.id))
watch([() => taskState.tasks, windowActive], ([items, active]) => {
  if (!active) return
  for(const task of items) {
    if(task.status !== 'SUCCESS' || seen.has(task.id)) continue
    seen.add(task.id)
    if(props.page === 'popup' && ['POPUP_SET_ENABLED','POPUP_RULES_UPDATE'].includes(task.type)) submit('POPUP_STATUS')
    if(props.operation === 'database' && task.type === 'AV_DB_UPDATE') submit('AV_DB_INFO')
    if(props.operation === 'quarantine' && ['AV_QUARANTINE_RESTORE','AV_QUARANTINE_DELETE'].includes(task.type)) submit('AV_QUARANTINE_LIST')
  }
})
onMounted(async()=>{
  await refresh()
  if (!windowActive.value) return
  if (cleanupPage.value) {
    // Restore a completed selection when returning from another page.
    const status = taskState.tasks.find(task => task.type === 'CLEAN_STATUS' && task.status === 'SUCCESS')
    if (!status) await submit('CLEAN_STATUS')
    initializeCleanSelection()
    return
  }
  if(scanPage.value) {
    submit('AV_STATUS')
    if(!props.restoredOperation && props.operation !== 'custom-scan' && !scanning.value) scan()
  }
  const action = { quarantine:'AV_QUARANTINE_LIST', database:'AV_DB_INFO', 'clean-records':'CLEAN_STATUS', 'popup-settings':'POPUP_STATUS', 'popup-rules':'POPUP_STATUS', 'popup-records':'POPUP_GET_EVENTS', processes:'PROC_LIST', network:'WOL_ARP', audit:'DEVICE_INFO', hardware:'DISPLAY_LIST' }[props.operation]
  if(action) submit(action)
  if(props.operation==='popup-records') submit('POPUP_STATUS')
})
</script>

<template>
  <section class="operations" aria-label="本机功能操作">
    <header class="operation-toolbar"><span><i></i> 本机能力服务 · 实时数据</span><button type="button" @click="refresh">刷新任务</button></header>
    <p v-if="error || taskState.error" role="alert" class="operation-error">{{ error || taskState.error }}</p>
    <VisualWorkbench :page="page" :operation="operation" :tasks="tasks" :categories="categories" :selected="selectedCategories" :clean-scan="cleanScan">
    <div v-if="page==='antivirus' && scanPage" class="action-area">
      <p class="operation-note">{{ avStatus ? (avStatus.scanning ? '能力服务正在扫描' : '能力服务当前未扫描') : '正在读取查杀状态' }} · {{ avStatus?.db?.loaded ? `病毒库版本 ${avStatus.db.version}` : avStatus?.db?.reason || '正在检查病毒库' }}。发现威胁后自动隔离。</p>
      <label v-if="mode==='custom'">扫描路径<textarea v-model="paths" placeholder="每行填写一个本机文件或文件夹的完整路径" rows="3" /></label>
      <div class="action-buttons"><button v-if="scanning" class="stop-scan" :disabled="tasks.find(t=>t.type==='AV_SCAN' && !finished(t))?.cancelRequested" @click="stop(tasks.find(t=>t.type==='AV_SCAN' && !finished(t)))">取消任务</button><button v-else :disabled="busy || taskState.loading" @click="scan">开始扫描</button><button class="quiet-control" @click="submit('AV_STATUS')">查杀状态</button></div>
    </div>
    <div v-else-if="operation==='database'" class="action-area">
      <div class="action-buttons">
        <button v-if="database?.deployment === 'embedded' && database.mode !== 'offline'" :disabled="busy" @click="submit('AV_DB_UPDATE',{action:'update'},'立即从配置的镜像更新病毒库并请求重载？')">立即更新</button>
        <button :disabled="busy" @click="submit('AV_DB_UPDATE',{action:'reload'},'确认已投放可信病毒库并请求 ClamAV 重新加载？')">重载病毒库</button>
        <button class="quiet-control" @click="submit('AV_DB_INFO')">刷新病毒库信息</button>
      </div>
    </div>
    <div v-else-if="operation==='quarantine'" class="action-area">
      <div class="action-buttons"><button @click="submit('AV_QUARANTINE_LIST')">刷新隔离区</button></div>
      <section v-if="quarantine.length"><h4>隔离区</h4><div v-for="item in quarantine" :key="item.id" class="quarantine-item"><span>{{ item.originalPath }}<small>{{ item.rule }} · {{ item.quarantinedAt }}</small><small>SHA-256 {{ item.sha256 }}</small></span><button :disabled="busy" @click="submit('AV_QUARANTINE_RESTORE',{id:item.id},'恢复后文件可能仍具有风险。确认恢复到原位置？')">恢复</button><button :disabled="busy" @click="submit('AV_QUARANTINE_DELETE',{id:item.id},'将永久删除这个隔离文件，无法撤销。确认删除？')">永久删除</button></div></section>
    </div>
    <div v-else-if="page==='cleanup' && operation!=='clean-records'" class="action-area">
      <p class="operation-note">选择要扫描的项目，核对结果后再清理。更改选择后需重新扫描。</p>
      <div class="clean-selection">
        <span>已选 {{ selectedCategories.length }} / {{ catalog.length }} 项</span>
        <button type="button" :disabled="busy || cleanPending" @click="selectionEdited = true; selectRecommended()">推荐项目</button>
        <button type="button" :disabled="busy || cleanPending" @click="selectionEdited = true; selectedCategories = []">取消全选</button>
      </div>
      <div class="category-options">
        <details v-for="[group, items] in categoryGroups" :key="group" :open="items.length <= 2">
          <summary><strong>{{ group }}</strong><span>{{ items.filter(item => selectedCategories.includes(item.id)).length }} / {{ items.length }}</span></summary>
          <button v-if="items.length > 1" type="button" class="clean-group-toggle" :disabled="busy || cleanPending" @click="toggleGroup(items)">切换本组选择</button>
          <label v-for="item in items" :key="item.id">
            <input v-model="selectedCategories" type="checkbox" :value="item.id" :disabled="busy || cleanPending" @change="selectionEdited = true" />
            <span>{{ item.name }}</span>
            <small v-if="scannedById.has(item.id)">{{ bytes(scannedById.get(item.id).bytes) }}</small>
          </label>
        </details>
      </div>
      <div class="action-buttons">
        <button :disabled="busy || cleanPending || !selectedCategories.length" @click="scanClean">扫描所选项目</button>
        <button :disabled="busy || !canClean" @click="runClean">确认清理所选项目</button>
      </div>
    </div>
    <div v-else-if="operation==='clean-records'" class="action-area"><button @click="submit('CLEAN_STATUS')">读取清理记录</button></div>
    <div v-else-if="page==='popup'" class="action-area">
      <p class="operation-note">{{ popupStatus ? `拦截${popupStatus.enabled ? '已开启' : '已关闭'}，累计拦截 ${popupStatus.stats?.blockedTotal ?? '—'} 次` : '尚未读取拦截状态' }}</p>
      <div v-if="operation==='popup-settings'" class="action-buttons"><button class="quiet-control" @click="submit('POPUP_STATUS')">刷新拦截状态</button><button :disabled="!popupStatus || busy" @click="submit('POPUP_SET_ENABLED',{enabled:!popupStatus.enabled},popupStatus.enabled?'确认关闭弹窗拦截？':'确认启用弹窗拦截？')">{{ popupStatus?.enabled ? '关闭拦截' : '启用拦截' }}</button></div>
      <div v-else-if="operation==='popup-rules'"><p class="operation-note">加载完整规则文件，文件包含 block 和 whitelist 两组规则；更新将替换两组规则。</p><label class="field-label">规则文件路径<input v-model="rulesPath" placeholder="填写本机规则 JSON 文件路径" /></label><button :disabled="!rulesPath.trim() || busy" @click="submit('POPUP_RULES_UPDATE',{path:rulesPath.trim()},'将替换当前拦截规则和白名单，请确认规则文件内容。')">加载规则与白名单</button></div>
      <button v-else @click="submit('POPUP_GET_EVENTS',{clear:false})">刷新拦截记录</button>
    </div>
    <div v-else-if="page==='tools'" class="action-area">
      <MessageActions v-if="operation==='messages'" />
      <template v-else-if="operation==='processes'"><div class="action-buttons"><button @click="submit('PROC_LIST')">读取进程列表</button><button @click="submit('PROC_USAGE_STATUS')">使用与流量统计</button><button :disabled="busy" @click="submit('PROC_SPEEDUP',{},'将修剪用户进程工作集，可能短暂影响应用响应。确认执行？')">释放进程工作集</button></div><p class="operation-note">流量统计为 TCP；未返回的指标表示未知。</p></template>
      <template v-else-if="operation==='network'"><button @click="submit('WOL_ARP')">读取邻居设备</button><p class="operation-note">读取本机缓存的 IP 与 MAC 对应关系。</p></template>
      <template v-else-if="operation==='audit'"><button @click="submit('DEVICE_INFO')">读取设备信息</button></template>
      <template v-else-if="operation==='wake'"><label>目标 MAC 地址<input v-model="mac" placeholder="AA:BB:CC:DD:EE:FF" /></label><button :disabled="!mac.trim() || busy" @click="submit('WOL_WAKE',{mac:mac.trim()},'将向局域网发送唤醒魔术包；发送成功不代表目标设备已经开机。确认发送？')">发送唤醒包</button></template>
      <div v-else-if="operation==='hardware'" class="action-buttons hardware-tabs"><button :class="{selected:tasks[0]?.type==='DISPLAY_LIST'}" @click="submit('DISPLAY_LIST')">显示器清单</button><button :class="{selected:tasks[0]?.type==='DISPLAY_EDID'}" @click="submit('DISPLAY_EDID')">EDID 信息</button><button :class="{selected:tasks[0]?.type==='DISPLAY_ADAPTERS'}" @click="submit('DISPLAY_ADAPTERS')">显示适配器</button><button :class="{selected:tasks[0]?.type==='AUDIO_LIST_DEVICES'}" @click="submit('AUDIO_LIST_DEVICES')">音频设备</button><button :class="{selected:tasks[0]?.type==='CAMERA_LIST'}" @click="submit('CAMERA_LIST')">摄像头清单</button></div>
    </div>
    </VisualWorkbench>
    <section v-if="cleanupPage && cleanScan" class="clean-findings" aria-label="清理扫描结果">
      <h3>扫描结果 <small>{{ cleanScan.result.totalFiles }} 项 · {{ bytes(cleanScan.result.totalBytes) }}</small></h3>
      <p v-if="cleanScan.result.skippedErrors" class="operation-note">扫描时有 {{ cleanScan.result.skippedErrors }} 处无法读取。</p>
      <p v-if="cleanResult" class="operation-note">最近一次清理释放 {{ bytes(cleanResult.deletedBytes) }}，删除 {{ cleanResult.deletedFiles }} 项，{{ cleanResult.failedFiles }} 项未能删除。</p>
      <button v-if="cleanScan.result.findings?.length" type="button" :aria-expanded="showResults" @click="showResults = !showResults">{{ showResults ? '收起文件路径' : '查看文件路径' }}</button>
      <template v-if="showResults">
        <p v-if="cleanScan.result.findingsTruncated" class="operation-note">显示体积最大的 {{ cleanScan.result.findings.length }} 个文件。</p>
        <div v-for="item in cleanScan.result.findings" :key="item.category + item.path" class="clean-file">
          <span>{{ item.path }}</span><small>{{ bytes(item.size) }}</small>
        </div>
      </template>
    </section>
    <section class="tasks" aria-label="功能任务记录"><h3>操作记录 <small>本次运行 · {{ tasks.length }} 条 · 最多显示 20 条</small></h3><p v-if="!tasks.length" class="operation-note">暂无本机任务。</p>
      <article v-for="task in tasks.slice(0, 20)" :key="task.id" class="task-card">
        <header><strong>{{ title[task.type] || task.type }}</strong><span :class="task.status">{{ taskLabel(task) }}</span><button v-if="!finished(task) && ['AV_SCAN','CLEAN_SCAN','CLEAN_RUN'].includes(task.type) && !(scanPage && task.type==='AV_SCAN')" :disabled="task.cancelRequested" @click="stop(task)">取消任务</button></header>
        <small>{{ new Date(task.createdAt).toLocaleString() }}</small>
        <template v-if="!finished(task)"><el-progress v-if="typeof task.progress?.percent==='number'" :percentage="Math.max(0,Math.min(100,task.progress.percent))" /><p v-else class="operation-note">正在等待能力服务返回进度，执行期间可以切换页面。</p></template>
        <p v-if="['FAILED','INTERRUPTED'].includes(task.status)" role="alert" class="operation-error">{{ task.message || '执行失败' }}</p>
        <p v-if="task.resultTruncated" class="operation-note">历史记录已保留，详细结果超过保存上限。</p>
        <details v-if="task.result"><summary>详细数据</summary><TaskResult :value="task.result" /></details>
      </article>
    </section>
  </section>
</template>

<style scoped>
.clean-selection { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; color: var(--slate); font-size: 10px; }
.clean-selection > button, .category-options .clean-group-toggle { width: auto; padding: 4px 6px; font-size: 10px; color: var(--ink); }
.category-options details { margin: 0; border-bottom: 1px solid var(--line); }
.category-options summary { padding: 9px 0; font-size: 11px; }
.category-options summary span, .category-options label small { float: right; margin-left: auto; }
.category-options label { border-bottom: 0; }
.clean-findings { margin-top: 18px; padding: 16px; border: 1px solid var(--line); border-radius: 10px; background: var(--surface); }
.clean-findings h3, .clean-file { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; }
.clean-file { padding: 7px 0; border-bottom: 1px solid var(--line); color: var(--ink-soft); font-size: 11px; }
.clean-file span { overflow-wrap: anywhere; }
.clean-file small { flex: 0 0 auto; }
.operations{margin-top:0;padding:24px;border:1px solid var(--line);border-radius:12px;background:var(--surface);color:var(--ink)}header{display:flex;align-items:center;gap:14px;flex-wrap:wrap}header>button{margin-left:auto}h3,h4{font-weight:500;font-size:13px}h3{margin:0 0 12px}h4{margin-bottom:10px}.operations button{border:1px solid var(--line);border-radius:6px;background:var(--surface-soft);color:var(--ink);padding:8px 12px;font-size:12px;cursor:pointer}.operations button:hover{border-color:var(--accent)}.operations button:disabled{opacity:.45;cursor:not-allowed}.action-buttons{display:flex;flex-wrap:wrap;gap:8px;margin:12px 0}.operation-note,small{font-size:11px;color:var(--muted);line-height:1.8}.operation-error{font-size:12px;color:var(--danger);line-height:1.8;overflow-wrap:anywhere}.action-area>label,details>label,.field-label{display:grid;gap:8px;margin:12px 0;font-size:12px}input:not([type=checkbox]),select,textarea{padding:9px;border:1px solid var(--line);border-radius:6px;background:var(--surface-soft);color:var(--ink);font:inherit;max-width:100%;box-sizing:border-box}textarea{resize:vertical}.category-options{display:flex;flex-wrap:wrap;gap:12px}.category-options label{display:flex;gap:6px;align-items:center;font-size:12px}.tasks{margin-top:22px}.tasks h3 small{font-size:10px;margin-left:8px}.task-card{margin-top:12px;padding:14px;border:1px solid var(--line);border-radius:8px}.task-card header{font-size:12px;margin-bottom:6px}.task-card header span{margin-left:auto;color:var(--slate)}.task-card .FAILED{color:var(--danger)}.task-card .SUCCESS{color:var(--ok)}details{margin-top:12px;font-size:12px}summary{cursor:pointer;color:var(--slate)}.quarantine-item{display:flex;flex-wrap:wrap;gap:8px;padding:12px 0;border-bottom:1px solid var(--line)}.quarantine-item>span{flex:1;min-width:180px;overflow-wrap:anywhere;font-size:12px}.quarantine-item small{display:block}button:focus-visible,input:focus-visible,select:focus-visible,textarea:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.operation-toolbar{margin-bottom:18px}.operation-toolbar h3{margin:0}.action-area>p:first-child{margin-top:0}@media(max-width:880px){.operations{padding:18px}}
</style>
<style scoped>
.operations{padding:0;border:0;background:transparent}.operation-toolbar{margin:0 0 14px;justify-content:space-between}.operation-toolbar>span{font-size:10px;letter-spacing:.2px;color:var(--muted);display:flex;align-items:center;gap:6px}.operation-toolbar i{height:5px;width:5px;border-radius:50%;background:var(--ok)}.operation-toolbar>button{font-size:10px;padding:5px 8px;background:transparent;border-color:transparent;color:var(--slate)}.action-area{min-width:0}.action-area:before{content:'操作与选项';display:block;font-size:12px;font-weight:600;margin-bottom:16px}.action-area:has(.message-actions):before{display:none}.action-area .operation-note{line-height:1.9;font-size:10px;color:var(--slate)}.action-buttons{flex-direction:column;gap:9px;margin:16px 0 0}.action-buttons button,.action-area>button,.action-area>div>button{width:100%;text-align:center;padding:10px 11px}.action-buttons>button:first-child,.action-area>button:first-of-type,.action-area>div:not(.action-buttons)>button{background:var(--accent);border-color:var(--accent);color:#251d12;font-weight:600}.action-buttons>.quiet-control{background:var(--surface-soft)!important;border-color:var(--line)!important;color:var(--ink)!important;font-weight:400!important;order:2}.action-buttons .quiet-control+button{background:var(--feature-blue);border-color:var(--feature-blue);color:var(--canvas);font-weight:600;order:1}.action-area:has(.category-options) .action-buttons>button:first-child{background:var(--surface-soft);color:var(--ink);border-color:var(--line);font-weight:400}.action-area:has(.category-options) .action-buttons>button:nth-child(2){background:var(--feature-mint);border-color:var(--feature-mint);color:var(--canvas);font-weight:600}.action-area:has(.category-options) .operation-note{margin-bottom:17px}.category-options{display:grid;gap:0;flex-direction:column}.category-options label{padding:11px 0;border-bottom:1px solid var(--line);display:flex;align-items:center;gap:9px;font-size:11px;color:var(--slate)}input[type=checkbox]{accent-color:var(--feature-mint);height:14px;width:14px;margin:0}.action-area label{font-size:10px}.action-area textarea{width:100%;min-height:94px;font-size:11px;line-height:1.8}.action-area input:not([type=checkbox]){width:100%;font-size:11px}.tasks{margin-top:24px}.tasks>h3{font-size:12px;display:flex;align-items:center;justify-content:space-between;margin-bottom:15px}.tasks>h3 small{font-size:10px}.task-card{margin-top:0;padding:14px 2px;border:0;border-top:1px solid var(--line);border-radius:0;background:transparent}.task-card header{gap:9px}.task-card header:before{content:'';height:6px;width:6px;border-radius:50%;background:var(--muted)}.task-card:has(.SUCCESS) header:before{background:var(--ok)}.task-card:has(.FAILED) header:before{background:var(--danger)}.task-card:has(.EXECUTING) header:before{background:var(--accent)}.task-card header strong{font-size:11px;font-weight:500}.task-card header span{font-size:10px}.task-card>small{margin-left:15px;font-size:9px}.task-card details{margin:6px 0 0 15px}.task-card summary{font-size:10px}.task-card header button{font-size:10px;padding:5px 8px;margin-left:4px}.quarantine-item{flex-direction:column}.quarantine-item>span{min-width:0;font-size:10px}.quarantine-item button{width:auto!important}.operations button:hover:not(:disabled){filter:brightness(1.07)}@media(max-width:880px){.operations{padding:0}}
</style>
<style scoped>
.action-area:has(.category-options) .category-options{grid-template-columns:repeat(2,minmax(0,1fr));column-gap:9px;row-gap:2px}.category-options label{padding:8px 0;border-bottom:0;font-size:10px;line-height:1.5;align-items:flex-start}.category-options input{flex-shrink:0;margin-top:1px}.action-buttons .stop-scan{background:var(--accent-soft);border-color:var(--hero-amber-line);color:var(--accent)}.action-buttons:has(.stop-scan)>.quiet-control{order:2}.action-buttons:has(.stop-scan)>.stop-scan{order:1}.action-area>p{margin-bottom:12px}@media(max-width:880px){.action-area:before{margin-bottom:12px}.action-buttons{margin-top:12px}.action-area .operation-note{font-size:10px}.category-options label{font-size:9px}}
</style>
<style scoped>
.operation-toolbar i{background:var(--slate)}.hardware-tabs>button:first-child{background:var(--surface-soft);border-color:var(--line);color:var(--ink);font-weight:400}.hardware-tabs>button{position:relative;text-align:left;padding-left:13px;background:transparent}.hardware-tabs>button.selected{border-color:var(--hero-blue-line);background:rgba(var(--feature-blue-rgb),.1);color:var(--feature-blue);font-weight:550}.hardware-tabs>button.selected:after{content:'●';position:absolute;right:12px;font-size:8px;top:50%;transform:translateY(-50%)}.action-buttons button{line-height:1.5}@media(max-width:880px){.action-area:has(.category-options) .action-buttons{gap:7px;margin-top:8px}.action-area:has(.category-options) .operation-note{margin-bottom:11px}.category-options label{padding:7px 0}}
</style>
