// 编辑器配色。单一数据源同时驱动 CSS 变量与 canvas（minimap / 缩进参考线）。
//
// · chrome（活动栏 / 标签栏 / 侧栏 / 面包屑 / 状态栏 / 输入 / 浮层）一律引用面板的 --ui-* 令牌，
//   亮暗随 tokens.css 的 html.dark 自动切换，不再维护两套色板。
// · canvas 需要真实色值（fillStyle 不认 var()），所以语法着色、选区、命中、参考线、
//   minimap 滑块仍按 dark / light 各给一份字面值。
import type { TokKind } from './languages'

export interface Theme {
  name: 'dark' | 'light'
  vars: Record<string, string>
  token: Record<TokKind, string>
  base: string
  guide: string
  guideActive: string
}

const darkTokens: Record<TokKind, string> = {
  comment: '#6a9955',
  string: '#ce9178',
  number: '#b5cea8',
  keyword: '#569cd6',
  builtin: '#4ec9b0',
  type: '#4ec9b0',
  function: '#dcdcaa',
  property: '#9cdcfe',
  variable: '#9cdcfe',
  constant: '#4fc1ff',
  meta: '#808080',
  punctuation: '#d4d4d4',
  tag: '#569cd6',
  attr: '#9cdcfe',
  heading: '#569cd6',
  strong: '#569cd6',
  emphasis: '#569cd6',
  link: '#3794ff',
  inserted: '#b5cea8',
  deleted: '#ce9178',
  invalid: '#f44747'
}

const lightTokens: Record<TokKind, string> = {
  comment: '#008000',
  string: '#a31515',
  number: '#098658',
  keyword: '#0000ff',
  builtin: '#267f99',
  type: '#267f99',
  function: '#795e26',
  property: '#001080',
  variable: '#001080',
  constant: '#0070c1',
  meta: '#808080',
  punctuation: '#3b3b3b',
  tag: '#800000',
  attr: '#e50000',
  heading: '#800000',
  strong: '#800000',
  emphasis: '#800000',
  link: '#0000ff',
  inserted: '#098658',
  deleted: '#a31515',
  invalid: '#cd3131'
}

/** chrome：全部走面板令牌，静态表面只有发丝线 + 色调阶梯 */
const CHROME: Record<string, string> = {
  '--vsc-bg': 'var(--ui-panel)',
  '--vsc-fg': 'var(--ui-ink)',
  '--vsc-gutter-bg': 'var(--ui-panel)',
  '--vsc-gutter-fg': 'var(--ui-ink-4)',
  '--vsc-gutter-active-fg': 'var(--ui-ink)',
  '--vsc-tabbar-bg': 'var(--ui-sunken)',
  '--vsc-tab-active-bg': 'var(--ui-panel)',
  '--vsc-tab-inactive-bg': 'var(--ui-sunken)',
  '--vsc-tab-fg': 'var(--ui-ink)',
  '--vsc-tab-inactive-fg': 'var(--ui-ink-3)',
  '--vsc-tab-border': 'var(--ui-primary)',
  '--vsc-activity-bg': 'var(--ui-raised)',
  '--vsc-activity-fg': 'var(--ui-ink-3)',
  '--vsc-activity-active-fg': 'var(--ui-ink)',
  '--vsc-activity-active-border': 'var(--ui-primary)',
  '--vsc-side-bg': 'var(--ui-raised)',
  '--vsc-side-fg': 'var(--ui-ink-2)',
  '--vsc-side-hover': 'var(--ui-sunken)',
  '--vsc-side-active': 'var(--ui-primary-soft)',
  '--vsc-status-bg': 'var(--ui-sunken)',
  '--vsc-status-fg': 'var(--ui-ink-2)',
  '--vsc-status-hover': 'var(--ui-line)',
  '--vsc-crumb-fg': 'var(--ui-ink-3)',
  '--vsc-crumb-hover': 'var(--ui-ink)',
  '--vsc-panel-bg': 'var(--ui-raised)',
  '--vsc-panel-border': 'var(--ui-line)',
  '--vsc-input-bg': 'var(--ui-panel)',
  '--vsc-input-border': 'var(--ui-line-strong)',
  '--vsc-input-focus': 'var(--ui-primary)',
  '--vsc-widget-bg': 'var(--ui-panel)',
  '--vsc-widget-border': 'var(--ui-line-strong)',
  '--vsc-minimap-bg': 'var(--ui-panel)',
  '--vsc-accent': 'var(--ui-primary)',
  '--vsc-accent-hover': 'var(--ui-primary-hover)',
  '--vsc-accent-fg': 'var(--ui-on-primary)',
  '--vsc-badge-bg': 'var(--ui-sunken)',
  '--vsc-badge-fg': 'var(--ui-ink-2)',
  '--vsc-shadow': 'rgba(9, 13, 20, 0.32)'
}

/** canvas / 编辑内核相关的字面色值 */
const DARK_CANVAS: Record<string, string> = {
  '--vsc-caret': '#aeafad',
  '--vsc-sel': 'rgba(38, 79, 120, 0.72)',
  '--vsc-sel-inactive': 'rgba(58, 61, 65, 0.72)',
  '--vsc-active-line': 'rgba(255, 255, 255, 0.055)',
  '--vsc-guide': 'rgba(255, 255, 255, 0.11)',
  '--vsc-guide-active': 'rgba(255, 255, 255, 0.3)',
  '--vsc-minimap-slider': 'rgba(121, 121, 121, 0.22)',
  '--vsc-minimap-slider-hover': 'rgba(121, 121, 121, 0.38)',
  '--vsc-hit': 'rgba(234, 92, 0, 0.33)',
  '--vsc-hit-cur': 'rgba(255, 150, 50, 0.62)',
  '--vsc-bracket': 'rgba(91, 140, 255, 0.85)',
  '--vsc-scrollbar': 'rgba(121, 121, 121, 0.3)',
  '--vsc-scrollbar-hover': 'rgba(121, 121, 121, 0.55)'
}

const LIGHT_CANVAS: Record<string, string> = {
  '--vsc-caret': '#11151c',
  '--vsc-sel': 'rgba(173, 214, 255, 0.85)',
  '--vsc-sel-inactive': 'rgba(229, 235, 241, 0.85)',
  '--vsc-active-line': 'rgba(0, 0, 0, 0.045)',
  '--vsc-guide': 'rgba(0, 0, 0, 0.1)',
  '--vsc-guide-active': 'rgba(0, 0, 0, 0.32)',
  '--vsc-minimap-slider': 'rgba(100, 100, 100, 0.2)',
  '--vsc-minimap-slider-hover': 'rgba(100, 100, 100, 0.36)',
  '--vsc-hit': 'rgba(234, 92, 0, 0.24)',
  '--vsc-hit-cur': 'rgba(255, 150, 50, 0.55)',
  '--vsc-bracket': 'rgba(47, 107, 255, 0.8)',
  '--vsc-scrollbar': 'rgba(100, 100, 100, 0.32)',
  '--vsc-scrollbar-hover': 'rgba(100, 100, 100, 0.55)'
}

function build(name: 'dark' | 'light', token: Record<TokKind, string>, canvas: Record<string, string>): Theme {
  const vars: Record<string, string> = { ...CHROME, ...canvas }
  for (const k of Object.keys(token) as TokKind[]) vars[`--t-${k}`] = token[k]
  return {
    name,
    vars,
    token,
    base: vars['--vsc-fg'],
    guide: vars['--vsc-guide'],
    guideActive: vars['--vsc-guide-active']
  }
}

export const DARK: Theme = build('dark', darkTokens, DARK_CANVAS)
export const LIGHT: Theme = build('light', lightTokens, LIGHT_CANVAS)
