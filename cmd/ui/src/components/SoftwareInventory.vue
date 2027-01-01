<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { taskState, startTask, refreshTasks, finished } from '../tasks'
import { array, bytes } from '../workbenchData'
import { ElMessage, ElMessageBox } from 'element-plus'
import Icon from './WorkbenchIcon.vue'
import { duringWindowRequest, windowActive } from '../windowLifecycle'
const query=ref(''),source=ref('all'),scope=ref('all'),sort=ref('name'),page=ref(1),selectedId=ref(''),submitting=ref(false),error=ref(''),activeAction=ref(''),brokenIcons=ref(new Set())
const pageSize=12
const latest=computed(()=>taskState.tasks.find(t=>t.type==='SOFTWARE_LIST'))
const snapshot=computed(()=>taskState.tasks.find(t=>t.type==='SOFTWARE_LIST'&&t.status==='SUCCESS'&&!t.resultTruncated))
const result=computed(()=>snapshot.value?.result)
const items=computed(()=>array(result.value?.items))
const loading=computed(()=>submitting.value || (latest.value && !finished(latest.value)))
const loaded=computed(()=>!!snapshot.value && Array.isArray(result.value?.items))
const failure=computed(()=>error.value || (['FAILED','INTERRUPTED'].includes(latest.value?.status) ? latest.value.message || '软件清单读取失败' : snapshot.value && !loaded.value ? 'Core 返回的软件清单格式错误' : ''))
const desktop=computed(()=>items.value.filter(i=>i.source==='desktop').length)
const store=computed(()=>items.value.filter(i=>i.source==='store').length)
const sized=computed(()=>items.value.filter(i=>typeof i.estimatedSizeBytes==='number' && i.estimatedSizeBytes>=0))
const knownBytes=computed(()=>sized.value.reduce((sum,i)=>sum+i.estimatedSizeBytes,0))
const filtered=computed(()=>{
 const needle=query.value.trim().toLocaleLowerCase()
 const rows=items.value.filter(i=>(!needle||[i.name,i.publisher,i.version].some(s=>String(s||'').toLocaleLowerCase().includes(needle)))&&(source.value==='all'||i.source===source.value)&&(scope.value==='all'||(scope.value==='machine'?array(i.scopes).includes('machine'):array(i.scopes).some(s=>['loadedUser','allUsers','currentUser'].includes(s)))))
 return rows.sort((a,b)=>sort.value==='size' ? (b.estimatedSizeBytes??-1)-(a.estimatedSizeBytes??-1)||a.name.localeCompare(b.name,'zh-CN') : sort.value==='date' ? String(b.installDate||'').localeCompare(String(a.installDate||''))||a.name.localeCompare(b.name,'zh-CN') : a.name.localeCompare(b.name,'zh-CN'))
})
const pages=computed(()=>Math.max(1,Math.ceil(filtered.value.length/pageSize)))
const rows=computed(()=>filtered.value.slice((page.value-1)*pageSize,page.value*pageSize))
const selected=computed(()=>items.value.find(i=>i.id===selectedId.value))
const sourceLabel=value=>value==='store'?'Store 应用':'桌面软件'
const scopeLabel=values=>array(values).map(v=>({machine:'整机',loadedUser:'已加载用户',allUsers:'所有用户',currentUser:'当前服务账户'}[v]||v)).join('、')||'未提供'
const timestamp=value=>value ? new Date(value).toLocaleString('zh-CN',{hour12:false}) : '—'
function clear(){query.value='';source.value='all';scope.value='all'}
async function refresh(){if(loading.value)return;submitting.value=true;error.value='';try{await startTask('SOFTWARE_LIST',{includeStore:true})}catch(e){error.value=String(e?.message||e)}finally{submitting.value=false}}
function taskFor(id,type){return taskState.tasks.find(t=>t.type===type&&t.result?.id===id)}
async function runAction(item,type){
 if(activeAction.value)return
 if(type==='SOFTWARE_UNINSTALL'){
  try {
   await duringWindowRequest(() => ElMessageBox.confirm(`将启动「${item.name}」的整机卸载程序。卸载程序可能会再次询问确认，是否继续？`,'确认卸载',{type:'warning',confirmButtonText:'启动卸载程序',cancelButtonText:'取消',closeOnClickModal:false}))
  } catch { return }
 }
 activeAction.value=`${type}:${item.id}`;error.value=''
 try{
  const submitted=await startTask(type,{id:item.id},type==='SOFTWARE_UNINSTALL')
  const current = finished(submitted) ? submitted : await waitForResult(submitted.id)
  if(!current)throw Error('操作仍在执行，可稍后刷新查看结果')
  if(current.status!=='SUCCESS')throw Error(current.message||'操作失败')
  ElMessage.success(type==='SOFTWARE_OPEN'?'已启动应用':'已启动卸载程序')
  if(type==='SOFTWARE_UNINSTALL'){
   await new Promise(resolve=>setTimeout(resolve,1500))
   if (windowActive.value) await refresh()
   else refreshOnResume = true
  }
 }catch(e){error.value=String(e?.message||e)}finally{activeAction.value=''}
}
function waitForResult(id) {
 return new Promise(resolve => {
  function complete(task) {
   clearTimeout(timer)
   stop()
   resolve(task)
  }
  const stop = watch(() => taskState.tasks.find(task => task.id === id), task => {
   if (task && finished(task)) complete(task)
  })
  const timer = setTimeout(() => complete(null), 20000)
  const current = taskState.tasks.find(task => task.id === id)
  if (current && finished(current)) complete(current)
 })
}
let refreshOnResume = false
watch(windowActive, active => {
 if (!active || !refreshOnResume) return
 refreshOnResume = false
 refresh()
})
function iconFailed(id){brokenIcons.value=new Set([...brokenIcons.value,id])}
watch([query,source,scope,sort,result],()=>{page.value=1})
onMounted(async()=>{
 try { await refreshTasks() } catch(e) { error.value=String(e?.message||e) }
 if (!latest.value || finished(latest.value)) {
  if (windowActive.value) refresh()
  else refreshOnResume = true
 }
})
</script>

<template>
 <section class="software-inventory" aria-label="已安装软件列表">
  <div class="inventory-toolbar"><span class="snapshot-time"><i :class="{loading}"></i>{{ loading ? loaded ? '正在更新，先显示上次清单' : '正在读取本机应用…' : loaded ? `更新于 ${timestamp(result.collectedAt)}` : '尚未取得软件清单' }}</span><button class="refresh-button" :disabled="loading" @click="refresh"><Icon name="history"/>{{ loading?'读取中':'刷新软件列表' }}</button></div>
  <p v-if="failure" role="alert" class="inventory-error">{{ failure }}{{ loaded ? '；下方显示上次成功读取的清单。' : '' }}</p>
  <div class="inventory-overview">
   <div class="app-total"><span class="overview-icon"><Icon name="chip"/></span><div><span class="eyebrow">本机应用</span><b>{{ loaded ? items.length : '—' }}<small>项</small></b></div></div>
   <div class="source-breakdown"><div><span><i></i>桌面软件 <b>{{ loaded?desktop:'—' }}</b></span><span><i></i>Store 应用 <b>{{ loaded?store:'—' }}</b></span></div><div class="source-chart" role="img" :aria-label="loaded ? `桌面软件 ${desktop} 项，Store 应用 ${store} 项` : '等待软件来源统计'"><i :style="{width:`${items.length?desktop/items.length*100:0}%`}"></i><i :style="{width:`${items.length?store/items.length*100:0}%`}"></i></div><small>按应用来源统计</small></div>
   <div class="size-overview"><span class="eyebrow">已上报的估算占用</span><b>{{ loaded && sized.length ? bytes(knownBytes) : '—' }}</b><small>{{ loaded?`${sized.length} / ${items.length} 项提供大小`:'等待容量数据' }}</small></div>
  </div>
  <div v-if="array(result?.warnings).length" class="inventory-warning" role="status"><Icon name="file"/><div><strong>部分来源未能完整读取</strong><p v-for="warning in result.warnings" :key="warning">{{ warning }}</p></div></div>
  <p v-if="result?.truncated" class="inventory-warning">清单达到 4,000 项上限，当前显示的是截断结果。</p>
  <div class="inventory-content">
   <div class="filter-heading"><h2>应用清单 <small v-if="loaded">{{ filtered.length }} 项</small></h2><span>点击应用查看安装详情</span></div>
   <div class="inventory-filters"><label class="search-field"><Icon name="search"/><input v-model="query" aria-label="搜索软件" placeholder="搜索名称、发布者或版本" :disabled="!loaded" /></label><label><span class="sr-only">软件来源</span><select v-model="source" aria-label="软件来源"><option value="all">全部来源</option><option value="desktop">桌面软件</option><option value="store">Store 应用</option></select></label><label><span class="sr-only">安装范围</span><select v-model="scope" aria-label="安装范围"><option value="all">全部范围</option><option value="machine">整机</option><option value="user">用户</option></select></label><label><span class="sr-only">软件排序</span><select v-model="sort" aria-label="软件排序"><option value="name">名称排序</option><option value="size">占用从大到小</option><option value="date">安装日期最新</option></select></label></div>
   <div v-if="!loaded && loading" class="inventory-skeleton" aria-label="正在加载软件清单"><div v-for="n in 5" :key="n"><i></i><span></span><span></span></div></div>
   <div v-else-if="!loaded" class="inventory-empty"><Icon name="chip"/><h3>暂时无法显示软件</h3><p>读取失败时可刷新重试，错误原因显示在上方。</p></div>
   <div v-else-if="!filtered.length" class="inventory-empty"><Icon :name="items.length?'search':'chip'"/><h3>{{ items.length?'没有匹配的应用':'未发现已注册的应用' }}</h3><p>{{ items.length?'尝试其他关键词，或清除筛选条件。':'本次采集没有返回可显示的软件条目。' }}</p><button v-if="items.length" @click="clear">清除筛选</button></div>
   <div v-else class="inventory-table-wrap"><table><thead><tr><th>软件名称 / 版本</th><th class="publisher-cell">发布者</th><th>估算大小</th><th class="date-cell">安装日期</th><th>操作</th></tr></thead><tbody><tr v-for="item in rows" :key="item.id"><td><div class="app-cell"><img v-if="item.iconData&&!brokenIcons.has(item.id)" class="app-avatar app-icon" :src="item.iconData" :alt="`${item.name} 图标`" @error="iconFailed(item.id)"/><span v-else class="app-avatar" :class="item.source">{{ item.name.slice(0,1).toLocaleUpperCase() }}</span><div><button class="app-name" @click="selectedId=item.id">{{ item.name }}</button><small><span>{{ sourceLabel(item.source) }}</span><i>·</i>{{ item.version || '版本未提供' }}</small></div></div></td><td class="publisher-cell"><span>{{ item.publisher || '未提供' }}</span></td><td class="size-cell">{{ bytes(item.estimatedSizeBytes) }}</td><td class="date-cell">{{ item.installDate || '—' }}</td><td><div class="row-actions"><button class="action-button" :disabled="!item.canOpen||!!activeAction" :title="item.canOpen?'打开应用':'系统未提供可用的启动入口'" :aria-label="`打开 ${item.name}`" @click="runAction(item,'SOFTWARE_OPEN')">打开</button><button class="action-button danger-action" :disabled="!item.canUninstall||!!activeAction" :title="item.canUninstall?'卸载应用':'此安装范围暂不支持安全卸载'" :aria-label="`卸载 ${item.name}`" @click="runAction(item,'SOFTWARE_UNINSTALL')">卸载</button><button class="detail-button" :aria-label="`查看 ${item.name} 详情`" @click="selectedId=item.id">›</button></div></td></tr></tbody></table></div>
   <div v-if="loaded" class="inventory-footer"><span>{{ filtered.length ? `显示 ${(page-1)*pageSize+1}–${Math.min(page*pageSize,filtered.length)} / ${filtered.length} 项`:'0 项匹配' }}</span><div v-if="pages>1"><button :disabled="page<=1" aria-label="上一页软件" @click="page--">‹</button><span>{{ page }} / {{ pages }}</span><button :disabled="page>=pages" aria-label="下一页软件" @click="page++">›</button></div></div>
  </div>
  <p class="inventory-caption">清单来自软件注册信息及可读取的 Store 应用。大小和日期由应用上报，不代表实测磁盘占用或完整安装历史；便携软件、未加载用户配置中的桌面应用可能不在列表中。</p>
  <el-dialog :model-value="!!selected" title="软件详情" width="min(520px, calc(100vw - 40px))" class="software-detail-dialog" @close="selectedId=''">
   <template v-if="selected"><div class="detail-title"><span class="app-avatar" :class="selected.source">{{ selected.name.slice(0,1).toLocaleUpperCase() }}</span><div><h3>{{ selected.name }}</h3><small>{{ sourceLabel(selected.source) }}</small></div></div><dl class="software-facts"><div><dt>版本</dt><dd>{{ selected.version || '未提供' }}</dd></div><div><dt>发布者</dt><dd>{{ selected.publisher || '未提供' }}</dd></div><div><dt>安装范围</dt><dd>{{ scopeLabel(selected.scopes) }}</dd></div><div><dt>安装日期</dt><dd>{{ selected.installDate || '未提供' }}</dd></div><div><dt>估算大小</dt><dd>{{ bytes(selected.estimatedSizeBytes) }}</dd></div><div><dt>安装位置</dt><dd>{{ selected.installLocation || '未提供' }}</dd></div><div v-if="selected.packageName"><dt>包标识</dt><dd>{{ selected.packageName }}</dd></div></dl></template><template #footer><button class="refresh-button" @click="selectedId=''">关闭详情</button></template>
  </el-dialog>
 </section>
</template>

<style scoped>
.software-inventory{color:var(--ink);min-width:0}.inventory-toolbar{display:flex;justify-content:space-between;align-items:center;gap:12px;margin-bottom:15px}.snapshot-time{display:flex;align-items:center;gap:7px;font-size:10px;color:var(--muted)}.snapshot-time>i{width:5px;height:5px;border-radius:50%;background:var(--slate)}.snapshot-time>i.loading{background:var(--accent);box-shadow:0 0 0 4px var(--accent-soft)}button,input,select{font:inherit}button{cursor:pointer}button:disabled{opacity:.45;cursor:not-allowed}.refresh-button{display:inline-flex;align-items:center;justify-content:center;gap:7px;padding:9px 12px;border:1px solid var(--line);background:var(--surface);color:var(--ink);font-size:11px;border-radius:7px}.refresh-button>svg{width:14px;height:14px}.inventory-overview{display:grid;grid-template-columns:.85fr 1.3fr 1fr;gap:24px;align-items:center;border:1px solid var(--hero-blue-line);background:var(--feature-hero-blue);border-radius:14px;padding:24px;margin-bottom:20px}.app-total{display:flex;align-items:center;gap:15px}.overview-icon{display:grid;place-items:center;width:49px;height:49px;border:1px solid var(--hero-blue-line);background:rgba(var(--feature-blue-rgb),.08);border-radius:13px;color:var(--feature-blue)}.overview-icon>svg{width:28px;height:28px}.eyebrow{display:block;font-size:10px;color:var(--slate)}.app-total b{display:block;font-size:32px;font-weight:550;line-height:1.3;margin-top:5px;letter-spacing:-1px}.app-total b small{font-size:10px;color:var(--muted);font-weight:400;margin-left:7px;letter-spacing:0}.source-breakdown>div:first-child{display:flex;gap:20px;justify-content:space-between;font-size:10px;color:var(--slate)}.source-breakdown span{display:flex;align-items:center;gap:5px;white-space:nowrap}.source-breakdown span i{height:5px;width:5px;border-radius:50%;background:var(--feature-blue)}.source-breakdown span:nth-child(2) i{background:var(--feature-mint)}.source-breakdown b{font-weight:500;color:var(--ink)}.source-chart{display:flex;gap:2px;background:var(--surface-raised);height:7px;border-radius:4px;overflow:hidden;margin:12px 0 8px}.source-chart i:first-child{background:var(--feature-blue)}.source-chart i:last-child{background:var(--feature-mint)}.source-breakdown>small,.size-overview>small{font-size:9px;color:var(--muted)}.size-overview{padding-left:23px;border-left:1px solid var(--line)}.size-overview>b{display:block;font-size:23px;font-weight:500;margin:9px 0 5px;letter-spacing:-.6px}.inventory-content{border:1px solid var(--line);background:var(--surface);border-radius:14px;padding:20px 22px 0;overflow:hidden}.filter-heading{display:flex;justify-content:space-between;align-items:center;gap:10px;margin-bottom:18px}.filter-heading h2{font-size:14px;font-weight:550;margin:0}.filter-heading h2 small{display:inline-block;margin-left:8px;padding:3px 7px;border-radius:5px;font-size:9px;background:var(--surface-raised);color:var(--slate);font-weight:400}.filter-heading>span{font-size:9px;color:var(--muted)}.inventory-filters{display:grid;grid-template-columns:minmax(160px,1fr) auto auto auto;gap:9px;margin-bottom:20px}.search-field{display:flex;align-items:center;gap:8px;border:1px solid var(--line);border-radius:7px;padding:0 10px;background:var(--surface-soft)}.search-field svg{width:15px;height:15px;color:var(--muted);flex-shrink:0}.search-field input{border:0;background:transparent;color:var(--ink);font-size:11px;width:100%;min-width:0;outline:none;padding:10px 0}.search-field:focus-within{outline:1px solid var(--accent)}.inventory-filters select{width:100%;border:1px solid var(--line);border-radius:7px;color:var(--slate);background:var(--surface-soft);padding:10px 7px;font-size:10px}.inventory-table-wrap{max-width:100%}table{width:100%;border-collapse:collapse;table-layout:fixed;text-align:left}th{font-size:9px;color:var(--muted);font-weight:400;padding:0 0 12px;border-bottom:1px solid var(--line)}th:first-child{width:43%}th:nth-child(2){width:23%}th:nth-child(3){width:15%}th:nth-child(4){width:16%}th:last-child{width:3%}td{padding:15px 6px 15px 0;border-bottom:1px solid var(--line);font-size:10px;color:var(--slate);vertical-align:middle;overflow-wrap:anywhere}.app-cell{display:flex;gap:12px;align-items:center;min-width:0}.app-avatar{display:grid;place-items:center;height:34px;width:34px;flex-shrink:0;border-radius:9px;border:1px solid var(--hero-blue-line);background:rgba(var(--feature-blue-rgb),.08);color:var(--feature-blue);font-size:15px;font-weight:500}.app-avatar.store{color:var(--feature-mint);background:rgba(var(--feature-mint-rgb),.08);border-color:var(--hero-mint-line)}.app-cell>div{min-width:0}.app-name{display:block;border:0;background:none;padding:0;text-align:left;color:var(--ink);font-size:11px;line-height:1.6;overflow-wrap:anywhere;max-width:100%}.app-name:hover{color:var(--feature-blue)}.app-cell small{display:flex;align-items:baseline;gap:5px;flex-wrap:wrap;font-size:9px;color:var(--muted);margin-top:4px;line-height:1.5;overflow-wrap:anywhere}.app-cell small span{color:var(--slate)}.app-cell small i{font-style:normal}.size-cell{font-variant-numeric:tabular-nums}.publisher-cell>span{display:block;line-height:1.7;font-size:10px}.detail-button{border:0;background:none;color:var(--muted);font-size:22px;padding:3px 0 3px 3px}.detail-button:hover{color:var(--accent)}.inventory-footer{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:15px 0;font-size:10px;color:var(--muted)}.inventory-footer>div{display:flex;gap:12px;align-items:center}.inventory-footer button{display:grid;place-items:center;width:26px;height:26px;border:1px solid var(--line);border-radius:6px;color:var(--slate);background:var(--surface-soft);font-size:18px}.inventory-caption{font-size:9px;color:var(--muted);line-height:1.9;margin:14px 2px 0}.inventory-empty{display:flex;flex-direction:column;align-items:center;padding:45px 10px;color:var(--muted);text-align:center}.inventory-empty>svg{width:45px;height:45px;color:var(--feature-blue);margin-bottom:14px}.inventory-empty h3{font-weight:500;font-size:14px;color:var(--ink);margin:0 0 10px}.inventory-empty p{font-size:11px;margin:0 0 12px}.inventory-empty button{font-size:11px;background:var(--accent-soft);color:var(--accent);border:1px solid var(--hero-amber-line);padding:8px 12px;border-radius:6px}.inventory-error{font-size:11px;color:var(--danger);padding:12px;border:1px solid var(--danger-soft);background:var(--danger-soft);border-radius:8px;line-height:1.8}.inventory-warning{display:flex;gap:10px;padding:12px 14px;border:1px solid var(--hero-amber-line);background:var(--accent-soft);border-radius:9px;margin:0 0 17px;color:var(--accent);font-size:10px;line-height:1.8}.inventory-warning>svg{width:17px;height:17px;flex-shrink:0;margin-top:2px}.inventory-warning strong{font-weight:500}.inventory-warning p{margin:4px 0 0;color:var(--slate)}.inventory-skeleton>div{display:grid;grid-template-columns:34px 1.5fr 1fr;gap:14px;align-items:center;padding:17px 0;border-top:1px solid var(--line)}.inventory-skeleton i{height:34px;border-radius:9px;background:var(--surface-raised)}.inventory-skeleton span{height:7px;border-radius:4px;background:var(--surface-raised)}.inventory-skeleton span:last-child{width:60%}.sr-only{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap}.detail-title{display:flex;gap:13px;align-items:center;margin:4px 0 24px}.detail-title h3{font-size:17px;font-weight:500;margin:0 0 6px;color:var(--ink);overflow-wrap:anywhere}.detail-title small{font-size:10px;color:var(--muted)}.software-facts{margin:0}.software-facts>div{display:grid;grid-template-columns:76px minmax(0,1fr);gap:12px;padding:13px 0;border-top:1px solid var(--line);font-size:11px;line-height:1.8}.software-facts dt{color:var(--muted)}.software-facts dd{margin:0;color:var(--ink);overflow-wrap:anywhere}button:focus-visible,select:focus-visible{outline:2px solid var(--accent);outline-offset:3px}@media(max-width:980px){.inventory-overview{gap:18px;padding:20px}.overview-icon{width:40px;height:40px}.app-total{gap:11px}.app-total b{font-size:28px}.size-overview{padding-left:17px}.size-overview>b{font-size:20px}.source-breakdown>div:first-child{gap:10px;font-size:9px}}@media(max-width:880px){.inventory-overview{grid-template-columns:.9fr 1.2fr 1fr;gap:14px;padding:17px}.overview-icon{display:none}.app-total b{font-size:27px}.source-breakdown>div:first-child{flex-wrap:wrap;gap:6px}.source-chart{margin-top:8px}.size-overview>b{font-size:18px}.inventory-content{padding:17px 17px 0}.inventory-filters{gap:6px;grid-template-columns:minmax(135px,1fr) auto auto auto}.inventory-filters select{padding:9px 5px;font-size:9px}.publisher-cell{display:none}th:first-child{width:58%}th:nth-child(3){width:20%}th:nth-child(4){width:19%}.app-cell{gap:9px}.app-name{font-size:10px}.app-cell small{font-size:8px}.app-avatar{width:30px;height:30px;font-size:13px}.inventory-caption{font-size:9px}.filter-heading>span{font-size:9px}}@media(max-width:640px){.inventory-overview{grid-template-columns:1fr 1fr}.source-breakdown{grid-column:1/-1;grid-row:2}.inventory-filters{grid-template-columns:1fr 1fr}.search-field{grid-column:1/-1}.date-cell{display:none}th:first-child{width:71%}th:nth-child(3){width:26%}.filter-heading>span{display:none}}
.app-icon{object-fit:contain;padding:2px;background:var(--surface);border-color:var(--line)}
.row-actions{display:flex;align-items:center;justify-content:flex-end;gap:5px;white-space:nowrap}
.action-button{border:1px solid var(--line);border-radius:5px;background:var(--surface-soft);color:var(--ink);padding:5px 8px;font-size:9px}
.action-button:hover:not(:disabled){border-color:var(--accent);color:var(--accent)}
.action-button.danger-action{color:var(--danger)}
.action-button.danger-action:hover:not(:disabled){border-color:var(--danger);background:var(--danger-soft)}
th:first-child{width:35%}th:nth-child(2){width:18%}th:nth-child(3){width:12%}th:nth-child(4){width:12%}th:last-child{width:23%}
@media(max-width:880px){th:first-child{width:48%}th:nth-child(3){width:17%}th:nth-child(4){width:14%}th:last-child{width:21%}.row-actions{gap:3px}.action-button{padding:5px 6px}}
@media(max-width:640px){th:first-child{width:56%}th:nth-child(3){width:17%}th:last-child{width:27%}.row-actions{flex-wrap:wrap}.action-button{padding:5px}}
</style>
<style>.software-detail-dialog{--el-dialog-bg-color:var(--surface);--el-text-color-primary:var(--ink);--el-text-color-regular:var(--slate);border:1px solid var(--line);border-radius:14px}.software-detail-dialog .el-dialog__title{font-size:14px}</style>
