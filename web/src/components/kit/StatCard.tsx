import type { ComponentType, ReactNode } from 'react'

export interface StatCardProps {
  title: ReactNode
  value: ReactNode
  hint?: ReactNode
  icon?: ComponentType<{ className?: string }>
  tone?: 'default' | 'success' | 'warning' | 'danger'
}

export function StatCard({ title, value, hint, icon: Icon, tone = 'default' }: StatCardProps) {
  const colors = {
    default: 'text-foreground',
    success: 'text-success',
    warning: 'text-warning',
    danger: 'text-danger'
  }
  return (
    <div className="rounded-2xl bg-surface p-3.5 shadow-[var(--card-shadow)]">
      <div className="flex items-center justify-between gap-2">
        <p className="text-[13px] text-muted">{title}</p>
        {Icon ? <Icon className="size-4 text-muted" /> : null}
      </div>
      <p className={`mt-1.5 text-2xl font-semibold tabular-nums ${colors[tone]}`}>{value}</p>
      {hint ? <p className="mt-0.5 text-xs leading-4 text-muted">{hint}</p> : null}
    </div>
  )
}
