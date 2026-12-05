import type { ComponentType, ReactNode } from 'react'

export interface PanelProps {
  title?: ReactNode
  description?: ReactNode
  icon?: ComponentType<{ className?: string }>
  actions?: ReactNode
  footer?: ReactNode
  flush?: boolean
  dense?: boolean
  children: ReactNode
}

export function Panel({ title, description, icon: Icon, actions, footer, flush, dense, children }: PanelProps) {
  return (
    <section className="flex min-w-0 flex-col rounded-2xl bg-surface shadow-[var(--card-shadow)]">
      {title || actions ? (
        <header className={`flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-b border-separator ${dense ? 'px-3 py-1.5' : 'px-3.5 py-2'}`}>
          <div className="flex min-w-0 items-center gap-2">
            {Icon ? <span className="grid size-6 shrink-0 place-items-center rounded-lg bg-accent-soft text-accent"><Icon className="size-3.5" /></span> : null}
            <div className="min-w-0">
              {title ? <h2 className="truncate text-sm font-semibold leading-5 text-foreground">{title}</h2> : null}
              {description ? <p className="text-xs leading-4 text-muted">{description}</p> : null}
            </div>
          </div>
          {actions}
        </header>
      ) : null}
      <div className={flush ? 'min-w-0' : `flex min-w-0 flex-col gap-3 ${dense ? 'p-3' : 'p-3.5'}`}>{children}</div>
      {footer ? <footer className="flex flex-wrap items-center justify-end gap-2 border-t border-separator px-3.5 py-2">{footer}</footer> : null}
    </section>
  )
}
