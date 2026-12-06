import type { ReactNode } from 'react'
import { Inbox } from 'lucide-react'

export interface EmptyStateProps {
  title?: string
  description?: string
  action?: ReactNode
  compact?: boolean
}

// 左对齐横排空状态：图标 + 标题/描述 + 动作按钮右置（替代旧版"灰色圆圈 + 居中文字"的简陋样式）。
export function EmptyState({ title = '暂无数据', description, action, compact }: EmptyStateProps) {
  return (
    <div className={`flex items-center gap-3 rounded-xl border border-dashed border-separator bg-surface-secondary/40 px-4 ${compact ? 'py-2.5' : 'py-3.5'}`}>
      <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-surface-tertiary text-muted">
        <Inbox className="size-4" />
      </span>
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium text-foreground">{title}</p>
        {description ? <p className="mt-0.5 text-xs leading-relaxed text-muted">{description}</p> : null}
      </div>
      {action ? <span className="flex shrink-0 items-center gap-2">{action}</span> : null}
    </div>
  )
}
