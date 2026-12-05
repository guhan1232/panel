import type { ReactNode } from 'react'

/**
 * 等价旧版 UiChip：小徽标（默认描边灰底，tone 可选），mono 时等宽字号收一档。
 * kit 未提供 Chip 组件，这里按 ui.css 的 .ui-chip 语义用 Tailwind 复刻。
 */
const chipTones = {
  default: 'border-separator bg-surface-secondary text-muted',
  primary: 'border-accent/40 bg-accent-soft text-accent',
  ok: 'border-success/30 bg-success-soft text-success',
  warn: 'border-warning/30 bg-warning-soft text-warning',
  danger: 'border-danger/30 bg-danger-soft text-danger'
} as const

export function Chip({ children, tone = 'default', mono = true }: {
  children?: ReactNode
  tone?: keyof typeof chipTones
  mono?: boolean
}) {
  return (
    <span
      className={`inline-flex h-[22px] items-center whitespace-nowrap rounded-[3px] border px-2 text-xs ${
        chipTones[tone]
      } ${mono ? 'font-mono text-[11px] tabular-nums' : ''}`}
    >
      {children}
    </span>
  )
}

/** 等价旧版 UiAvatar（text 模式）：取首字符大写，主色底。 */
export function TemplateAvatar({ text }: { text: string }) {
  const chars = Array.from(String(text || '').trim())
  const initial = chars.length ? chars[0].toUpperCase() : ''
  return (
    <span className="grid size-[26px] shrink-0 place-items-center rounded bg-accent text-xs font-semibold text-accent-foreground">
      {initial}
    </span>
  )
}
