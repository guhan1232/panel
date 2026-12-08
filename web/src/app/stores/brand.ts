import api from '../../api'
import { createStore } from './create-store'
import { safeGetItem, safeSetItem } from '../../utils/safe-storage'

export const DEFAULT_PANEL_NAME = '寒语馨面板'

export interface BrandState {
  name: string
  loaded: boolean
  hasBg: boolean
  background: any
}

// WEB-06：localStorage 读写经安全包装，存储异常退回默认名（不阻断启动）
function storedPanelName(): string {
  return safeGetItem('wm_panel_name', DEFAULT_PANEL_NAME) || DEFAULT_PANEL_NAME
}

export const brandStore = createStore<BrandState>(() => ({
  name: storedPanelName(),
  loaded: false,
  hasBg: false,
  background: null
}))

// 自定义背景：把 URL 写到 --app-bg 并挂 wm-has-bg 标记（styles/base.css 的 html.wm-has-bg body 选择器）。
export function applyBg(config: any): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  const mode = config?.mode || 'none'
  let url = String(config?.url || '')
  if (mode === 'upload' && url) {
    url = `${url}?v=${encodeURIComponent(config?.v || '')}`
  }
  if ((mode !== 'upload' && mode !== 'url') || !url) {
    root.style.removeProperty('--app-bg')
    root.classList.remove('wm-has-bg')
    brandStore.set({ hasBg: false })
    return
  }
  root.style.setProperty('--app-bg', `url("${url}")`)
  root.classList.add('wm-has-bg')
  brandStore.set({ hasBg: true })
}

export async function loadBrand(): Promise<void> {
  try {
    const data: any = await api.get('/setting/brand')
    const name = (data.name || '').trim() || DEFAULT_PANEL_NAME
    brandStore.set({ name, loaded: true })
    safeSetItem('wm_panel_name', name)
    if (typeof document !== 'undefined') document.title = `${name} · 服务器管理面板`
  } catch {
    /* 网络异常时保留本地缓存值 */
  }
  try {
    const background: any = await api.get('/setting/bg')
    brandStore.set({ background })
  } catch {
    /* 背景配置读取失败保持现状 */
  }
  applyBg(brandStore.get().background)
}
