import type { ComponentType, ReactNode } from 'react'
import { Dropdown } from '@heroui/react/dropdown'

export interface DropdownMenuItem {
  id: string
  label: ReactNode
  icon?: ComponentType<{ className?: string }>
  variant?: 'default' | 'danger'
  disabled?: boolean
}

export interface DropdownMenuProps {
  // 触发按钮的「内容」（文字/图标）。Dropdown.Trigger 自带按钮与样式（dropdown__trigger），
  // 这里不能再传 <Button>，否则 React 会报 button 嵌套 button 并破坏 DOM 结构。
  trigger: ReactNode
  triggerClassName?: string
  triggerDisabled?: boolean
  items: DropdownMenuItem[]
  onAction?: (id: string) => void
}

export function DropdownMenu({ trigger, triggerClassName, triggerDisabled, items, onAction }: DropdownMenuProps) {
  return (
    <Dropdown>
      <Dropdown.Trigger isDisabled={triggerDisabled} className={triggerClassName}>{trigger}</Dropdown.Trigger>
      <Dropdown.Popover>
        <Dropdown.Menu onAction={(key) => onAction?.(String(key))}>
          {items.map((item) => {
            const Icon = item.icon
            return (
              <Dropdown.Item key={item.id} id={item.id} textValue={String(item.id)} variant={item.variant} isDisabled={item.disabled}>
                {Icon ? <span className="grid size-4 place-items-center opacity-70"><Icon className="size-3.5" /></span> : null}
                {item.label}
              </Dropdown.Item>
            )
          })}
        </Dropdown.Menu>
      </Dropdown.Popover>
    </Dropdown>
  )
}
