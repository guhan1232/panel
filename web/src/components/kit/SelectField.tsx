import { useContext, useState } from 'react'
import { Input } from './Input'
import { FieldLabelContext } from './FormField'
import { Label } from '@heroui/react/label'
import { ListBox } from '@heroui/react/list-box'
import { Select } from '@heroui/react/select'

export interface SelectOption {
  label: string
  value: string
  disabled?: boolean
}

export interface SelectFieldProps {
  options: SelectOption[]
  value?: string | string[]
  onChange?: (value: string | string[]) => void
  placeholder?: string
  label?: string
  filterable?: boolean
  multiple?: boolean
  disabled?: boolean
  error?: boolean
  className?: string
  ariaLabel?: string
}

export function SelectField({
  options,
  value,
  onChange,
  placeholder,
  label,
  filterable = false,
  multiple = false,
  disabled,
  error,
  className,
  ariaLabel
}: SelectFieldProps) {
  const [query, setQuery] = useState('')
  const labelId = useContext(FieldLabelContext)
  const selected: string[] = multiple
    ? (Array.isArray(value) ? value : [])
    : typeof value === 'string' && value ? [value] : []
  const filtered = options.filter((option) => option.label.toLowerCase().includes(query.toLowerCase()))

  return (
    <Select
      className={className}
      isDisabled={disabled}
      placeholder={placeholder}
      selectionMode={multiple ? 'multiple' : 'single'}
      value={multiple ? selected : selected[0] ?? null}
      // HeroUI Select 根组件经 useField 校验可访问名（Trigger 上的不够），需在根上传。
      aria-label={ariaLabel}
      aria-labelledby={labelId}
      onChange={(next) => {
        const values = Array.isArray(next) ? next.map(String) : next == null ? [] : [String(next)]
        onChange?.(multiple ? values : values[0] ?? '')
      }}
    >
      {label ? <Label>{label}</Label> : null}
      <Select.Trigger aria-label={ariaLabel} aria-labelledby={labelId} aria-invalid={error || undefined}>
        <Select.Value />
        <Select.Indicator />
      </Select.Trigger>
      <Select.Popover>
        {filterable ? <Input value={query} onChange={setQuery} placeholder="搜索" aria-label="搜索" className="m-2 w-[calc(100%-1rem)]" /> : null}
        <ListBox>
          {filtered.map((option) => (
            <ListBox.Item key={option.value} id={option.value} textValue={option.label} isDisabled={option.disabled}>
              {option.label}
            </ListBox.Item>
          ))}
        </ListBox>
      </Select.Popover>
    </Select>
  )
}
