import type { ReactNode } from 'react'
import { Alert as HeroAlert } from '@heroui/react/alert'

export interface AlertProps {
  tone?: 'info' | 'ok' | 'warn' | 'danger' | 'neutral'
  title?: string
  children?: ReactNode
}

const statuses = {
  info: 'accent',
  ok: 'success',
  warn: 'warning',
  danger: 'danger',
  neutral: 'default'
} as const

export function Alert({ tone = 'info', title, children }: AlertProps) {
  return (
    <HeroAlert status={statuses[tone]}>
      <HeroAlert.Indicator />
      <HeroAlert.Content>
        {title ? <HeroAlert.Title>{title}</HeroAlert.Title> : null}
        {children ? <HeroAlert.Description>{children}</HeroAlert.Description> : null}
      </HeroAlert.Content>
    </HeroAlert>
  )
}
