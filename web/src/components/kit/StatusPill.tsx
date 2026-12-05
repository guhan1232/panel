import { Chip } from '@heroui/react/chip'

export interface StatusPillProps {
  label: string
  tone?: 'ok' | 'warn' | 'danger' | 'info' | 'neutral'
}

const colors = {
  ok: 'success',
  warn: 'warning',
  danger: 'danger',
  info: 'accent',
  neutral: 'default'
} as const

export function StatusPill({ label, tone = 'neutral' }: StatusPillProps) {
  return <Chip color={colors[tone]} variant="soft">{label}</Chip>
}
