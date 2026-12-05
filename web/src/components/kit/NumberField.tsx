import type { ComponentPropsWithoutRef } from 'react'
import { Input } from './Input'

export interface NumberFieldProps extends Omit<ComponentPropsWithoutRef<typeof Input>, 'value' | 'onChange' | 'type'> {
  value: number
  onChange: (value: number) => void
  min?: number
  max?: number
}

export function NumberField({ value, onChange, min, max, ...props }: NumberFieldProps) {
  return (
    <Input
      {...props}
      type="number"
      value={Number.isFinite(value) ? String(value) : ''}
      onChange={(next) => {
        const parsed = Number(next)
        if (next === '') return
        if (!Number.isFinite(parsed)) return
        let result = parsed
        if (min != null) result = Math.max(min, result)
        if (max != null) result = Math.min(max, result)
        onChange(result)
      }}
    />
  )
}
