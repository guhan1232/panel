export function fmtBytes(n?: number | null): string {
  if (n == null || isNaN(n)) return '-'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let i = 0
  let v = n
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

export function fmtDuration(sec?: number | null): string {
  if (sec == null || sec < 0) return '-'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = Math.floor(sec % 60)
  if (d > 0) return `${d}天${h}小时`
  if (h > 0) return `${h}小时${m}分钟`
  if (m > 0) return `${m}分钟${s}秒`
  return `${s}秒`
}

export function fmtCost(ms?: number | null): string {
  if (ms == null) return '-'
  if (ms < 1000) return `${ms} ms`
  return `${(ms / 1000).toFixed(1)} s`
}

/** IP 归属地展示文本：国家 省份 城市 区县（后端 ip_location 对象，12h 缓存） */
export function ipLocText(row: any): string {
  const l = row?.ip_location
  if (!l) return ''
  return [l.country, l.province, l.city, l.district].filter(Boolean).join(' ')
}

/** IP 归属地运营商（供 title 提示） */
export function ipISPText(row: any): string {
  return row?.ip_location?.isp || ''
}

/**
 * Resolve chart colors from the live design tokens so ECharts follows the
 * active light / dark theme instead of hard-coded legacy hex values.
 */
export function chartPalette() {
  const s = getComputedStyle(document.documentElement)
  const read = (name: string, fallback: string) => s.getPropertyValue(name).trim() || fallback
  return {
    accent: read('--ui-primary', '#2f6bff'),
    success: read('--ui-ok', '#0f9d68'),
    warning: read('--ui-warn', '#c97a06'),
    muted: read('--ui-ink-3', '#727d8d'),
    line: read('--ui-line', '#dde3eb'),
    surface: read('--ui-panel', '#ffffff'),
    ink: read('--ui-ink', '#11151c')
  }
}

// 终端/代码块深色底（CSS 变量运行时读取，供 xterm theme 使用）
export function codeBg(): string {
  return getComputedStyle(document.documentElement).getPropertyValue('--ui-code-bg').trim() || '#141a22'
}

/** 读取本地文本文件内容（UTF-8）：供"从本地选择私钥/证书文件"后填入表单等场景。 */
export function readTextFile(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(reader.error || new Error('读取文件失败'))
    reader.readAsText(file)
  })
}

export function fmtTime(t?: string | number | null): string {
  if (!t) return '-'
  const d = new Date(t)
  if (isNaN(d.getTime())) return '-'
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}
