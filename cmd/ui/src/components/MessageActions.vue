<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<script setup>
import { computed, ref } from 'vue'
import { ElMessageBox } from 'element-plus'
import { finished, startTask, taskState } from '../tasks'
import Icon from './WorkbenchIcon.vue'
import { duringWindowRequest, useReleaseBlock, useVisiblePolling } from '../windowLifecycle'
const title = ref('课佑消息')
const body = ref('')
const mode = ref('normal')
const duration = ref(15)
const error = ref('')
const busy = ref(false)
const modes = {normal:'普通公告',marquee:'跑马灯',typewriter:'打字机',blink:'闪烁提醒',fullscreen:'全屏公告',toast:'系统通知'}
const states = { queued:'排队中', starting:'启动中', displayed:'显示中', closing:'正在关闭', acknowledged:'用户已阅', expired:'已到期', dismissed:'用户已关闭', closed:'已远程关闭', failed:'显示失败或中断' }
const items = computed(() => taskState.tasks.find(t => t.type === 'MESSAGE_STATUS' && t.status === 'SUCCESS')?.result?.items || [])
const active = item => ['queued','starting','displayed','closing'].includes(item.state)
let refreshing = false
async function refresh() {
 if (refreshing || taskState.tasks.some(task => task.type === 'MESSAGE_STATUS' && !finished(task))) return
 refreshing = true
 try { await startTask('MESSAGE_STATUS') }
 catch(e) { error.value = String(e?.message || e) }
 finally { refreshing = false }
}
useReleaseBlock(() => busy.value || title.value !== '课佑消息' || body.value !== '' || mode.value !== 'normal' || duration.value !== 15)
async function send() {
 error.value=''; busy.value=true
 try {
  if (!body.value.trim() || body.value.length > 4000 || !Number.isInteger(duration.value) || duration.value < 1 || duration.value > 300) throw Error('请填写正文，并设置 1～300 秒显示时长')
  await ElMessageBox.confirm('将在本机屏幕显示消息，允许用户关闭。确认发送？','显示通知',{confirmButtonText:'确认发送',cancelButtonText:'取消'})
  await startTask('SEND_MESSAGE',{title:title.value,body:body.value,mode:mode.value,ttlSeconds:duration.value},true)
 } catch(e) { if(e !== 'cancel' && e !== 'close') error.value=String(e?.message || e) }
 finally {busy.value=false}
}
async function close(item) {
 try {
  await duringWindowRequest(async () => {
   await ElMessageBox.confirm('确认关闭这条消息窗口？','结束通知',{confirmButtonText:'确认关闭',cancelButtonText:'取消'})
   await startTask('MESSAGE_CLOSE',{id:item.id},true)
  })
 } catch(e) {if(e !== 'cancel' && e !== 'close') error.value=String(e?.message || e)}
}
let signature=''
let needsSync = true
useVisiblePolling(async () => {
  const mutations=taskState.tasks.filter(t=>['SEND_MESSAGE','MESSAGE_CLOSE'].includes(t.type)).map(t=>`${t.id}:${t.status}`).join(',')
  if (mutations !== signature || items.value.some(active) || needsSync) {
   signature=mutations
   needsSync = false
   await refresh()
  }
}, 2500, { onResume: () => { needsSync = true } })
</script>
<template>
 <section class="message-actions" aria-label="消息通知">
  <div class="message-layout">
  <div class="message-preview"><div class="preview-heading"><Icon name="monitor"/><span>屏幕效果预览</span><small>尚未发送</small></div><div class="preview-screen" :class="mode"><div class="screen-topline"><i></i><i></i><i></i></div><div class="screen-desktop"><div class="desktop-grid"><i></i><i></i><i></i><i></i></div><div class="preview-notice"><Icon name="bell"/><div><strong>{{ title || '消息标题' }}</strong><p>{{ body || '在右侧填写内容，即可预览通知效果。' }}</p></div><span class="preview-close">×</span><small>已阅 / 关闭</small></div></div><div class="screen-taskbar"><i></i><span></span><span></span></div></div><div class="preview-stand"></div><div class="preview-meta"><span><Icon name="bell"/>{{ modes[mode] }}</span><span>{{ duration }} 秒显示时长</span></div><p class="preview-caption">此处仅为排版示意；发送后由本机消息窗口展示。系统通知由 Windows 控制样式和送达。</p></div>
  <div class="message-editor"><div class="editor-heading"><span class="editor-index">01</span><div><h4>编辑公告</h4><p>内容、样式与显示时长</p></div></div>
  <p v-if="error" role="alert">{{ error }}</p>
  <label>消息标题<input v-model="title" maxlength="120" /></label>
  <label>消息正文<textarea v-model="body" maxlength="4000" rows="3" placeholder="填写需要展示的纯文本消息" /></label>
  <div class="message-options"><label>显示模式<select v-model="mode" aria-label="显示模式"><option value="normal">普通公告</option><option value="marquee">跑马灯</option><option value="typewriter">打字机</option><option value="blink">闪烁提醒</option><option value="fullscreen">全屏公告</option><option value="toast">系统通知</option></select></label><label>持续秒数<input v-model.number="duration" type="number" min="1" max="300" /></label></div>
  <div class="message-buttons"><button class="send-message" :disabled="busy || !body.trim()" @click="send"><Icon name="bell"/>在本机显示消息</button><button @click="refresh">刷新消息状态</button></div>
  <p class="editor-footnote">大屏消息最多一条，支持 Esc 关闭；最长显示 5 分钟。</p>
  </div></div>
  <div v-if="items.length" class="delivery-heading"><Icon name="history"/><span>最近消息</span><small>以实际窗口回执为准</small></div><ul v-if="items.length"><li v-for="item in items" :key="item.id"><i :class="{active:active(item),failed:item.state==='failed'}"></i><span>{{ item.mode }} · {{ states[item.state] || item.state }} · {{ new Date(item.createdAt).toLocaleTimeString() }}</span><button v-if="active(item)" :disabled="item.state==='closing'" @click="close(item)">结束这条消息</button></li></ul>
 </section>
</template>
<style scoped>
.message-actions{margin:0;padding:0}h4{font-size:13px;font-weight:500}p{font-size:11px;color:var(--muted);line-height:1.8}p[role=alert]{color:var(--danger)}label{display:grid;gap:8px;font-size:12px;margin:12px 0}input,textarea,select{font:inherit;background:var(--surface-soft);color:var(--ink);border:1px solid var(--line);border-radius:6px;padding:9px;max-width:100%;box-sizing:border-box}textarea{resize:vertical}.message-options,.message-buttons{display:flex;gap:12px;flex-wrap:wrap}button{background:var(--surface-soft);color:var(--ink);border:1px solid var(--line);padding:8px 12px;border-radius:6px;cursor:pointer}button:disabled{opacity:.45;cursor:not-allowed}ul{list-style:none;padding:0}li{display:flex;gap:12px;align-items:center;flex-wrap:wrap;margin:10px 0;font-size:12px}button:focus-visible,input:focus-visible,textarea:focus-visible,select:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
</style>
<style scoped>
.message-layout{display:grid;grid-template-columns:minmax(0,1.35fr) minmax(245px,1fr);gap:18px;align-items:start}.message-preview,.message-editor{min-width:0;border:1px solid var(--line);border-radius:16px;background:var(--surface);padding:22px}.message-editor{background:linear-gradient(150deg,var(--surface-raised),var(--surface));padding:20px}.preview-heading{display:flex;align-items:center;gap:8px;color:var(--slate);font-size:11px}.preview-heading>svg{width:16px;height:16px;color:var(--feature-blue)}.preview-heading>small{font-size:9px;margin-left:auto;color:var(--muted)}.preview-screen{margin-top:28px;border:5px solid var(--line);border-radius:10px;overflow:hidden;min-height:220px;background:var(--canvas);position:relative}.screen-topline{display:flex;gap:4px;padding:8px 9px;border-bottom:1px solid var(--line)}.screen-topline i{width:4px;height:4px;border-radius:50%;background:var(--muted)}.screen-desktop{position:relative;min-height:175px;padding:20px 12px;display:flex;align-items:center;justify-content:center;background:radial-gradient(ellipse at 75% 70%,var(--accent-soft),transparent 65%)}.desktop-grid{position:absolute;inset:16px;display:grid;grid-template-columns:16px 16px;grid-template-rows:18px 18px;gap:10px;opacity:.25}.desktop-grid i{border:1px solid var(--muted);border-radius:3px}.preview-notice{position:relative;display:flex;align-items:start;gap:9px;min-width:0;max-width:100%;width:240px;padding:18px 14px 36px;border:1px solid var(--line);border-radius:8px;background:var(--surface);box-shadow:var(--shadow);box-sizing:border-box}.preview-notice>svg{width:19px;height:19px;color:var(--accent);flex-shrink:0}.preview-notice>div{min-width:0;flex:1}.preview-notice strong{display:block;font-size:11px;font-weight:550;padding-right:7px;overflow-wrap:anywhere}.preview-notice p{font-size:10px;line-height:1.8;margin:8px 0 0;color:var(--slate);max-height:86px;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere}.preview-close{position:absolute;right:8px;top:5px;color:var(--muted);font-size:14px}.preview-notice>small{position:absolute;bottom:10px;right:14px;border-radius:4px;background:var(--accent-soft);color:var(--accent);font-size:8px;padding:3px 6px}.screen-taskbar{display:flex;gap:5px;align-items:center;justify-content:center;height:19px;background:var(--surface-raised);border-top:1px solid var(--line)}.screen-taskbar>*{height:6px;width:6px;background:var(--muted);opacity:.35;border-radius:2px}.screen-taskbar>i{background:var(--feature-blue);opacity:.7}.preview-stand{margin:0 auto;width:58px;height:16px;background:var(--line);clip-path:polygon(24% 0,76% 0,86% 75%,100% 75%,100% 100%,0 100%,0 75%,14% 75%)}.preview-meta{display:flex;justify-content:space-between;align-items:center;gap:8px;margin-top:20px;font-size:10px;color:var(--slate)}.preview-meta>span{display:flex;align-items:center;gap:5px}.preview-meta svg{width:13px;height:13px;color:var(--feature-blue)}.preview-caption{font-size:10px;line-height:1.8;margin-top:14px;color:var(--muted)}.editor-heading{display:flex;gap:10px;align-items:center;margin-bottom:20px}.editor-index{display:grid;place-items:center;width:30px;height:30px;border-radius:8px;background:var(--accent-soft);color:var(--accent);font-size:11px}.editor-heading h4{margin:0;font-size:13px;font-weight:550}.editor-heading p{margin:4px 0 0;font-size:9px}.message-editor label{font-size:10px;margin:12px 0}.message-editor input,.message-editor select,.message-editor textarea{width:100%;font-size:11px}.message-editor textarea{min-height:94px;line-height:1.8}.message-options{display:grid;grid-template-columns:1.4fr 1fr;gap:10px}.message-buttons{display:flex;flex-direction:column;gap:8px;margin-top:8px}.message-buttons>button{font-size:11px;padding:10px}.message-buttons>.send-message{display:flex;align-items:center;justify-content:center;gap:8px;background:var(--accent);color:#251d12;border-color:var(--accent);font-weight:550}.send-message svg{width:15px;height:15px}.editor-footnote{font-size:9px;line-height:1.8;margin-bottom:0}.delivery-heading{display:flex;align-items:center;gap:7px;margin-top:22px;font-size:11px}.delivery-heading svg{width:15px;height:15px;color:var(--accent)}.delivery-heading small{margin-left:auto;color:var(--muted);font-size:9px}li{margin:0;padding:13px 0;border-bottom:1px solid var(--line);font-size:10px}li>i{width:6px;height:6px;background:var(--muted);border-radius:50%}li>i.active{background:var(--ok)}li>i.failed{background:var(--danger)}li>button{font-size:10px;margin-left:auto}.preview-screen.marquee .preview-notice{width:100%;padding:11px 10px;border-radius:4px}.marquee .preview-notice>svg,.marquee .preview-notice>small,.marquee .preview-close,.marquee .preview-notice strong{display:none}.marquee .preview-notice p{white-space:nowrap;text-overflow:ellipsis;overflow:hidden;margin:0;font-size:11px}.preview-screen.toast .screen-desktop{align-items:end;justify-content:end}.toast .preview-notice{width:190px;padding:13px}.toast .preview-notice>small{display:none}.preview-screen.fullscreen .screen-desktop{padding:0;min-height:215px}.fullscreen .preview-notice{width:100%;max-width:none;min-height:215px;border:0;border-radius:0;align-items:center;background:var(--surface)}.fullscreen .preview-notice strong{font-size:17px}.fullscreen .preview-notice p{font-size:11px}.preview-screen.blink .preview-notice{border-color:var(--accent);box-shadow:0 0 0 4px var(--accent-soft)}.typewriter .preview-notice p:after{content:'▏';color:var(--accent)}@media(max-width:880px){.message-layout{grid-template-columns:minmax(0,1.2fr) minmax(235px,1fr);gap:12px}.message-preview{padding:18px}.message-editor{padding:18px 15px}.preview-screen{margin-top:24px}.screen-desktop{padding:20px 8px}.preview-meta{flex-wrap:wrap}}@media(max-width:680px){.message-layout{grid-template-columns:1fr}}
</style>
