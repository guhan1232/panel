import { createStore } from './create-store'

export interface ThemeState {
  dark: boolean
}

function storedTheme(): boolean {
  return typeof localStorage !== 'undefined' && localStorage.getItem('wm_theme') === 'dark'
}

export const themeStore = createStore<ThemeState>(() => ({ dark: storedTheme() }))

export function applyTheme(): void {
  const { dark } = themeStore.get()
  if (typeof document !== 'undefined') {
    document.documentElement.classList.toggle('dark', dark)
  }
  if (typeof localStorage !== 'undefined') {
    localStorage.setItem('wm_theme', dark ? 'dark' : 'light')
  }
}

export function toggleTheme(): void {
  themeStore.set((state) => ({ dark: !state.dark }))
  applyTheme()
}
