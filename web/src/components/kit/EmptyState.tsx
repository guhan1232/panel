import type { ReactNode } from 'react'

export interface EmptyStateProps {
  title?: string
  description?: string
  action?: ReactNode
  compact?: boolean
}

export function EmptyState({ title = '暂无数据', description, action, compact }: EmptyStateProps) {
  return (
    <div className={`flex flex-col items-center justify-center gap-2 text-center ${compact ? 'py-6' : 'py-12'}`}>
      <div className="size-10 rounded-full bg-surface-secondary" />
      <p className="font-medium text-foreground">{title}</p>
      {description ? <p className="max-w-md text-sm text-muted">{description}</p> : null}
      {action}
    </div>
  )
}
