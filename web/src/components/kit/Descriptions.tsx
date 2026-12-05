import type { ReactNode } from 'react'

export interface DescriptionItem {
  label: ReactNode
  value: ReactNode
}

export function Descriptions({ items, columns = 2 }: { items: DescriptionItem[]; columns?: 1 | 2 | 3 }) {
  return (
    <dl className={`grid gap-x-4 gap-y-3 ${columns === 1 ? 'grid-cols-1' : columns === 2 ? 'grid-cols-2' : 'grid-cols-3'}`}>
      {items.map((item, index) => (
        <div key={index} className="min-w-0">
          <dt className="text-xs text-muted">{item.label}</dt>
          <dd className="mt-1 text-sm text-foreground">{item.value}</dd>
        </div>
      ))}
    </dl>
  )
}
