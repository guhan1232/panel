// 品牌信息：自定义面板名称（后端 settings 表 panel_name；空 = 默认「寒语馨面板」）。
// 登录页与布局壳各自 onMounted 调 load()；GET /api/setting/brand 匿名可读（受安全入口防护）。
import { ref } from 'vue'
import api from '../api'

export const DEFAULT_PANEL_NAME = '寒语馨面板'

const name = ref(localStorage.getItem('wm_panel_name') || DEFAULT_PANEL_NAME)
const loaded = ref(false)
const hasBg = ref(false)

// 应用全局背景：仅 upload/url 且有地址时写入 CSS 变量（body 与登录页共用）；未配置/清除后为纯色底。
export function applyBg(cfg: any) {
  const root = document.documentElement
  const mode = cfg?.mode || 'none'
  let url = String(cfg?.url || '')
  if (mode === 'upload' && url) {
    url = `${url}?v=${encodeURIComponent(cfg?.v || '')}`
  }
  if ((mode !== 'upload' && mode !== 'url') || !url) {
    root.style.removeProperty('--ui-app-bg')
    root.classList.remove('ui-has-bg')
    hasBg.value = false
    return
  }
  root.style.setProperty('--ui-app-bg', `url("${url}")`)
  root.classList.add('ui-has-bg')
  hasBg.value = true
}

export function useBrand() {
  async function load() {
    try {
      const d: any = await api.get('/setting/brand')
      name.value = (d.name || '').trim() || DEFAULT_PANEL_NAME
      localStorage.setItem('wm_panel_name', name.value)
      document.title = `${name.value} · 服务器管理面板`
      loaded.value = true
    } catch {
      /* 网络异常时保留本地缓存值 */
    }
    try {
      const bg: any = await api.get('/setting/bg')
      applyBg(bg)
    } catch {
      /* 背景配置读取失败保持现状 */
    }
  }
  return { name, loaded, hasBg, load, applyBg, DEFAULT_PANEL_NAME }
}
