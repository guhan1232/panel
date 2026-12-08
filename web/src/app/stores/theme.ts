import { createStore } from './create-store'
import { safeGetItem, safeSetItem } from '../../utils/safe-storage'

export interface ThemeState {
  dark: boolean
}

// WEB-06：localStorage 读取经 safeGetItem——隐私模式/存储被禁用时 getItem 抛错
// 不能让应用在错误边界建立前启动失败。
function storedTheme(): boolean {
  return safeGetItem('wm_theme') === 'dark'
}

export const themeStore = createStore<ThemeState>(() => ({ dark: storedTheme() }))

export function applyTheme(): void {
  const { dark } = themeStore.get()
  if (typeof document !== 'undefined') {
    document.documentElement.classList.toggle('dark', dark)
  }
  safeSetItem('wm_theme', dark ? 'dark' : 'light')
}

export function toggleTheme(): void {
  themeStore.set((state) => ({ dark: !state.dark }))
  applyTheme()
}
