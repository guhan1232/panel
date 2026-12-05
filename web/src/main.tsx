import { createRoot } from 'react-dom/client'
// 主题 CSS 必须先于应用模块注入：kit.css 会先声明 @layer components，
// 顺序颠倒会让 preflight(base) 盖掉组件样式（全站按钮无底色的根因）。
import './styles/theme.css'
import './styles/base.css'
import { AppRoot } from './app/root'
import { applyTheme } from './app/stores/theme'

applyTheme()

const container = document.getElementById('app')
if (!container) throw new Error('missing #app root element')

createRoot(container, {
  onUncaughtError: (error) => { console.error('[uncaught]', error) },
  onCaughtError: (error) => { console.error('[caught]', error) }
}).render(<AppRoot />)
