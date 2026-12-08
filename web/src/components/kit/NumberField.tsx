import { useState } from 'react'
import type { ComponentPropsWithoutRef } from 'react'
import { Input } from './Input'

export interface NumberFieldProps extends Omit<ComponentPropsWithoutRef<typeof Input>, 'value' | 'onChange' | 'type' | 'min' | 'max'> {
  value: number
  onChange: (value: number) => void
  min?: number
  max?: number
}

// WEB-08：数字字段保留编辑草稿——输入过程不夹紧范围（此前 min=10 时输入首位 2 会被
// 立即改成 10、清空被忽略），失焦/回车时才解析并夹紧提交；原生 min/max 透传。
// 渲染期同步外部值变化（React 官方 "adjusting state when props change" 模式）。
export function NumberField({ value, onChange, min, max, ...props }: NumberFieldProps) {
  const [draft, setDraft] = useState(() => (Number.isFinite(value) ? String(value) : ''))
  const [lastValue, setLastValue] = useState(value)
  if (value !== lastValue) {
    setLastValue(value)
    setDraft(Number.isFinite(value) ? String(value) : '')
  }
  const commit = () => {
    const parsed = Number(draft)
    if (draft.trim() === '' || !Number.isFinite(parsed)) {
      setDraft(Number.isFinite(value) ? String(value) : '')
      return
    }
    let result = parsed
    if (min != null) result = Math.max(min, result)
    if (max != null) result = Math.min(max, result)
    setDraft(String(result))
    if (result !== value) onChange(result)
  }
  return (
    <Input
      {...props}
      type="number"
      min={min}
      max={max}
      value={draft}
      onChange={(next) => setDraft(next)}
      onBlur={(e) => {
        commit()
        props.onBlur?.(e)
      }}
      onKeyDown={(e) => {
        if (e.key === 'Enter') {
          e.preventDefault()
          commit()
        }
        props.onKeyDown?.(e)
      }}
    />
  )
}
