<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<script setup>
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { HomeFilled, InfoFilled, Setting, Monitor, Brush, RefreshLeft } from '@element-plus/icons-vue'
import StatusView from './views/StatusView.vue'
import ShieldIcon from './components/ShieldIcon.vue'
import appIcon from '../build/icons/128x128.png'
import PopupIcon from './components/PopupIcon.vue'
import SoftwareIcon from './components/SoftwareIcon.vue'
import ToolboxIcon from './components/ToolboxIcon.vue'
import AboutView from './views/AboutView.vue'
import FeatureView from './views/FeatureView.vue'
import SettingsView from './views/SettingsView.vue'
import { operationInfo } from './featureOperations'

import { unavailable } from './runtime'
import { useCoreUpdates } from './coreUpdates'
import { connectWindowLifecycle, useReleaseBlock, windowActive } from './windowLifecycle'
import { preferenceError } from './preferences'
import { storageError } from './appearance'

useCoreUpdates()
useReleaseBlock(() => Boolean(preferenceError.value || storageError.value))
function minimizeWindow() { return window.ocm.minimizeWindow() }
function closeWindow() { return window.ocm.closeWindow() }

const props = defineProps({ restored: Object })
const page = ref(props.restored?.page || 'home')
const operation = ref(props.restored?.operation || '')
const restoredOperation = ref(Boolean(operation.value))
const hasOpened = ref(windowActive.value)
watch(windowActive, active => { if (active) hasOpened.value = true }, { flush: 'sync' })
const content = ref(null)
onMounted(() => {
  connectWindowLifecycle(() => ({
    page: page.value,
    operation: operation.value,
    scrollTop: content.value?.scrollTop ?? 0,
  })).catch(console.error)
})
watch(hasOpened, async (opened) => {
  if (!opened) return
  await nextTick()
  if (content.value) content.value.scrollTop = props.restored?.scrollTop ?? 0
}, { once: true })
const operationTitle = computed(() => operationInfo(page.value, operation.value)?.title)
function navigate(target) { operation.value = ''; page.value = target }
watch([page, operation], async () => {
  restoredOperation.value = false
  await nextTick()
  if (content.value) content.value.scrollTop = 0
  content.value?.querySelector('h1')?.focus({ preventScroll: true })
})
const navItems = [
  { id: 'home', label: '首页', icon: HomeFilled },
  { id: 'antivirus', label: '杀毒', icon: ShieldIcon },
  { id: 'cleanup', label: '清理', icon: Brush },
  { id: 'freeze', label: '还原', icon: RefreshLeft },
  { id: 'popup', label: '弹窗拦截', icon: PopupIcon },
  { id: 'software', label: '软件管理', icon: SoftwareIcon },
  { id: 'tools', label: '工具箱', icon: ToolboxIcon },
]
const pageMeta = computed(() => [...navItems, { id: 'about', label: '关于课佑' }, { id: 'settings', label: '设置' }].find((item) => item.id === page.value) || navItems[0])
</script>

<template>
  <div class="app-shell">
    <aside class="rail">
      <img class="rail-brand" :src="appIcon" alt="ClassAegisService" width="46" height="46" />
      <nav class="rail-nav" aria-label="主导航">
        <button v-for="item in navItems" :key="item.id" type="button" class="rail-item" :class="{ active: page === item.id }" :disabled="!!unavailable(item.id)" :title="unavailable(item.id) || item.label" @click="navigate(item.id)">
          <el-icon :size="21"><component :is="item.icon" /></el-icon>
          <span>{{ item.label }}</span>
        </button>
      </nav>
      <div class="rail-bottom">
        <button type="button" class="rail-item" :class="{ active: page === 'about' }" title="关于课佑" @click="navigate('about')"><el-icon :size="20"><InfoFilled /></el-icon><span>关于</span></button>
        <button type="button" class="rail-item" :class="{ active: page === 'settings' }" title="设置" @click="navigate('settings')"><el-icon :size="21"><Setting /></el-icon><span>设置</span></button>
      </div>
    </aside>

    <div class="workspace">
      <header class="topbar">
        <div class="topbar-title"><strong>ClassAegisService</strong><span>/</span><button v-if="operationTitle" class="breadcrumb-parent" @click="operation = ''">{{ pageMeta.label }}</button><span v-else>{{ pageMeta.label }}</span><template v-if="operationTitle"><span>/</span><span aria-current="page">{{ operationTitle }}</span></template></div>
        <div class="topbar-actions">
          <span class="protected-chip"><i></i> 本机状态监测</span>
          <span class="topbar-device"><el-icon :size="14"><Monitor /></el-icon>Windows 终端</span>
          <div class="window-controls" aria-label="窗口控制">
            <button type="button" class="window-action" title="最小化" aria-label="最小化" @click="minimizeWindow">
              <svg viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M1 6h10" /></svg>
            </button>
            <button type="button" class="window-action close" title="收起到托盘，继续接收通知" aria-label="收起到托盘" @click="closeWindow">
              <svg viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="m1.5 1.5 9 9m0-9-9 9" /></svg>
            </button>
          </div>
        </div>
      </header>

      <main v-if="hasOpened" :key="page" ref="content" class="workspace-body">
        <StatusView v-if="page === 'home'" @navigate="navigate" />
        <SettingsView v-else-if="page === 'settings'" @navigate="navigate" /><AboutView v-else-if="page === 'about'" /><FeatureView v-else :key="page" :page="page" :operation="operation" :restored-operation="restoredOperation" @open-operation="operation = $event" @back="operation = ''" />
      </main>

      <footer class="workspace-footer">
        <span>ClassAegisService</span><span class="footer-spacer"></span><span>协议 v0.1</span>
      </footer>
    </div>
  </div>
</template>

<style>
:root {
  --canvas: #202122;
  --surface: #28292a;
  --surface-raised: #303132;
  --surface-soft: var(--art-bg);
  --line: #3b3c3d;
  --ink: #f1f1ef;
  --ink-soft: #d1d2d0;
  --slate: #a0a19e;
  --muted: #777976;
  --accent: #e3a24b;
  --accent-deep: #c88732;
  --accent-soft: rgba(227, 162, 75, .14);
  --ok: #6cc49a;
  --ok-soft: rgba(108, 196, 154, .15);
  --warning: #e3a24b;
  --warning-soft: rgba(227, 162, 75, .14);
  --danger: #e16b65;
  --danger-soft: rgba(225, 107, 101, .16);
  --shadow: 0 12px 28px rgba(0, 0, 0, .16);
  --el-color-primary: var(--accent);
  --el-text-color-primary: var(--ink);
  --el-text-color-regular: var(--ink-soft);
}

* { box-sizing: border-box; }
*::-webkit-scrollbar { width: 4px; height: 4px; background: transparent; }
*::-webkit-scrollbar-track { background: transparent; margin-block: 10px; }
*::-webkit-scrollbar-thumb { border-radius: 4px; background: var(--scroll-thumb); }
*::-webkit-scrollbar-thumb:hover { background: var(--scroll-hover); }
*::-webkit-scrollbar-button { display: none; width: 0; height: 0; }
*::-webkit-scrollbar-corner { background: transparent; }
.el-scrollbar__bar.is-vertical { width: 4px; }
.el-scrollbar__bar.is-horizontal { height: 4px; }
.el-scrollbar__thumb { background-color: var(--scroll-hover); }
html, body { margin: 0; height: 100%; overflow: hidden; background: var(--canvas); color: var(--ink); font-family: 'Microsoft YaHei UI', 'Microsoft YaHei', 'Segoe UI', system-ui, sans-serif; -webkit-font-smoothing: antialiased; }
button { font: inherit; }
#app { height: 100vh; }
.app-shell { display: flex; height: 100%; min-width: 0; background: var(--canvas); }

.rail { display: flex; width: 68px; flex: 0 0 68px; flex-direction: column; align-items: center; padding: 17px 6px 12px; border-right: 1px solid var(--shell-line); background: var(--rail-bg); }
.rail-brand { display: block; flex: 0 0 auto; margin-bottom: 8px; }
.rail-nav, .rail-bottom { display: grid; width: 100%; gap: 2px; }
.rail-nav { flex: 1; min-height: 0; overflow-y: auto; grid-template-rows: repeat(7, minmax(48px, 1fr)); align-content: stretch; }
.rail-bottom { grid-auto-rows: 48px; flex-shrink: 0; margin-top: auto; padding-top: 10px; }
.rail-item { position: relative; display: grid; grid-template-rows: 22px 12px; justify-items: center; align-content: center; gap: 4px; width: 100%; height: 100%; min-height: 48px; max-height: 54px; align-self: center; padding: 5px 0; border: 0; border-radius: 10px; background: transparent; color: var(--rail-text); cursor: pointer; font-size: 10px; transition: background .15s ease, color .15s ease; }
.rail-item > .el-icon { display: flex; align-items: center; justify-content: center; width: 22px; height: 22px; font-size: 20px !important; }
.rail-item > .el-icon svg { display: block; width: 20px; height: 20px; }
.rail-item > span { line-height: 12px; }
.rail-item:hover { background: var(--rail-hover); color: var(--rail-hover-text); }
.rail-item.active { background: var(--rail-active); color: var(--accent); }
.rail-item.active::before { position: absolute; top: 50%; transform: translateY(-50%); left: 0; width: 3px; height: 30px; border-radius: 0 3px 3px 0; background: var(--accent); content: ''; }

.workspace { display: flex; min-width: 0; flex: 1; flex-direction: column; background: var(--canvas); }
.topbar { display: flex; align-items: center; justify-content: space-between; height: 40px; flex: 0 0 40px; padding: 0 0 0 26px; border-bottom: 1px solid var(--shell-line); background: var(--header-bg); -webkit-app-region: drag; }
.topbar-title, .topbar-actions, .protected-chip, .topbar-device { display: flex; align-items: center; }
.topbar-title { gap: 9px; color: var(--muted); font-size: 12px; }
.topbar-title strong { color: var(--ink); font-size: 13px; }
.topbar-title span:nth-child(2) { color: #5f605e; }
.breadcrumb-parent { border:0; padding:0; background:transparent; color:var(--slate); font-size:inherit; cursor:pointer; -webkit-app-region:no-drag; }
.breadcrumb-parent:hover { color:var(--accent); }
.topbar-actions { align-self: stretch; gap: 12px; color: var(--muted); }
.protected-chip { gap: 6px; color: var(--ok); font-size: 10px; }
.protected-chip i { width: 6px; height: 6px; border-radius: 50%; background: var(--ok); box-shadow: 0 0 0 3px rgba(108, 196, 154, .1); }
.topbar-device { gap: 5px; font-size: 10px; }
.window-controls { position: relative; display: flex; align-self: stretch; margin-left: 4px; padding-left: 8px; }
.window-controls::before { position: absolute; left: 0; top: 50%; width: 1px; height: 18px; background: var(--line); transform: translateY(-50%); content: ''; }
.window-action { display: grid; place-items: center; width: 46px; height: 100%; padding: 0; border: 0; background: transparent; color: var(--control-text); cursor: pointer; -webkit-app-region: no-drag; }
.window-action svg { display: block; width: 12px; height: 12px; stroke: currentColor; stroke-width: 1; }
.window-action:focus-visible { outline: 1px solid var(--accent); outline-offset: -4px; }
.window-action:hover { background: var(--control-hover); color: var(--ink); }
.window-action.close:hover { background: #b83d3d; color: #fff; }
.workspace-body { min-height: 0; flex: 1; overflow: auto; padding: 28px 44px 22px; }
.workspace-footer { display: flex; align-items: center; gap: 9px; min-height: 34px; padding: 0 42px 12px; color: #70716f; font-family: 'Segoe UI', sans-serif; font-size: 9px; }
.footer-divider { width: 3px; height: 3px; border-radius: 50%; background: #50514f; }
.footer-spacer { flex: 1; }

@media (max-width: 760px) {
  .rail { width: 66px; flex-basis: 66px; }
  .rail-item span { display: none; }
  .workspace-body { padding: 24px 20px 18px; }
  .workspace-footer { padding-left: 20px; padding-right: 20px; }
  .topbar { padding: 0 0 0 17px; }
  .topbar-device { display: none; }
}
</style>

<style scoped>
.rail-item:disabled { opacity: .45; cursor: not-allowed; }
</style>
