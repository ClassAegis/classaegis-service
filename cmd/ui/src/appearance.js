// SPDX-License-Identifier: AGPL-3.0-only
import { ref } from 'vue'

const key = 'classaegis.appearance'
const colorKey = 'classaegis.themeColor'
export const defaultThemeColor = '#e3a24b'
const validColor = (value) => typeof value === 'string' && /^#[0-9a-f]{6}$/i.test(value)
const options = ['light', 'dark', 'system']
const system = window.matchMedia('(prefers-color-scheme: dark)')
function readPreference() {
  try { const value = localStorage.getItem(key); return options.includes(value) ? value : 'system' }
  catch { return 'system' }
}
export const appearance = ref(readPreference())
function readThemeColor() {
  try {
    const value = localStorage.getItem(colorKey)
    return validColor(value) ? value.toLowerCase() : defaultThemeColor
  } catch { return defaultThemeColor }
}
export const themeColor = ref(readThemeColor())
export const storageError = ref('')
function applyTheme() {
  const resolved = appearance.value === 'system' ? (system.matches ? 'dark' : 'light') : appearance.value
  document.documentElement.dataset.theme = resolved
  document.documentElement.style.colorScheme = resolved
}
function applyThemeColor() {
  const root = document.documentElement
  root.style.setProperty('--chosen-accent', themeColor.value)
  root.toggleAttribute('data-custom-accent', themeColor.value !== defaultThemeColor)
}
export function setThemeColor(value) {
  if (!validColor(value)) return
  themeColor.value = value.toLowerCase()
  applyThemeColor()
  try { localStorage.setItem(colorKey, themeColor.value); storageError.value = '' }
  catch { storageError.value = '当前无法保存偏好，本次切换仍然有效。' }
}
export function setAppearance(value) {
  if (!options.includes(value)) return
  appearance.value = value
  applyTheme()
  try { localStorage.setItem(key, value); storageError.value = '' }
  catch { storageError.value = '当前无法保存偏好，本次切换仍然有效。' }
}
system.addEventListener('change', () => { if (appearance.value === 'system') applyTheme() })
window.addEventListener('storage', (event) => {
  if (event.key === key || event.key === null) {
    appearance.value = readPreference()
    applyTheme()
  }
  if (event.key === colorKey || event.key === null) {
    themeColor.value = readThemeColor()
    applyThemeColor()
  }
})
applyTheme()
applyThemeColor()
