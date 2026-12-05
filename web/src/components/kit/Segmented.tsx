import type { ReactNode } from 'react'

export interface SegmentedOption<T extends string = string> {
  label: ReactNode
  value: T
  disabled?: boolean
}

export interface SegmentedProps<T extends string = string> {
  options: Array<string | SegmentedOption<T>>
  value: T
  onChange: (value: T) => void
  block?: boolean
}

export function Segmented<T extends string = string>({ options, value, onChange, block }: SegmentedProps<T>) {
  const normalized = options.map((option) => typeof option === 'string' ? { label: option, value: option as T } : option)
  return (
    <div role="group" className={`inline-flex rounded-full bg-surface-tertiary p-1 ${block ? 'flex w-full' : ''}`}>
      {normalized.map((option) => (
        <button
          key={option.value}
          type="button"
          disabled={option.disabled}
          aria-pressed={option.value === value}
          onClick={() => option.value !== value && onChange(option.value)}
          className={`flex-1 whitespace-nowrap rounded-full px-3 py-1.5 text-sm transition-colors ${
            option.value === value ? 'bg-[var(--seg-active)] font-medium text-foreground shadow-sm ring-1 ring-border' : 'text-muted hover:text-foreground'
          }`}
        >
          {option.label}
        </button>
      ))}
    </div>
  )
}
