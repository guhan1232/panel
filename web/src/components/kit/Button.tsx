import type { ComponentType, ReactNode } from 'react'
import { Button as HeroButton } from '@heroui/react/button'
import { Spinner } from '@heroui/react/spinner'

export interface ButtonProps {
  type?: 'default' | 'primary' | 'danger' | 'danger-ghost' | 'ghost' | 'text'
  size?: 'sm' | 'md' | 'lg'
  loading?: boolean
  block?: boolean
  icon?: ComponentType<{ className?: string }>
  htmlType?: 'button' | 'submit' | 'reset'
  title?: string
  ariaLabel?: string
  disabled?: boolean
  onClick?: () => void
  className?: string
  children?: ReactNode
}

const variants = {
  default: 'secondary',
  primary: 'primary',
  danger: 'danger',
  'danger-ghost': 'danger-soft',
  ghost: 'ghost',
  text: 'tertiary'
} as const

export function Button({
  type = 'default',
  size = 'md',
  loading = false,
  block = false,
  icon: Icon,
  htmlType = 'button',
  title,
  ariaLabel,
  disabled = false,
  onClick,
  className,
  children
}: ButtonProps) {
  const button = (
    <HeroButton
      type={htmlType}
      variant={variants[type]}
      size={size}
      isDisabled={disabled || loading}
      isIconOnly={!!Icon && !children}
      className={block ? `w-full ${className ?? ''}` : className}
      aria-label={ariaLabel}
      onPress={onClick}
    >
      {loading ? <Spinner size="sm" /> : Icon ? <Icon /> : null}
      {children}
    </HeroButton>
  )
  return title ? <span title={title} className={block ? 'block w-full' : 'inline-flex'}>{button}</span> : button
}
