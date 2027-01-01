// SPDX-License-Identifier: AGPL-3.0-only
import { createApp } from 'vue'
import ElementPlus from 'element-plus'
import 'element-plus/dist/index.css'
import App from './App.vue'
import './appearance'
import './theme.css'
import { installDesktopBridge } from './bridge'

installDesktopBridge()
async function mount() {
  const restored = await window.ocm?.getWindowSnapshot?.().catch(() => null)
  createApp(App, { restored }).use(ElementPlus).mount('#app')
}
void mount()
