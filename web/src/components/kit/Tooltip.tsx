import { Tooltip as HeroTooltip } from '@heroui/react/tooltip'
import type { ReactNode } from 'react'

export interface TooltipProps {
  title: ReactNode
  children: ReactNode
}

export function Tooltip({ title, children }: TooltipProps) {
  return (
    <HeroTooltip>
      <HeroTooltip.Trigger>{children}</HeroTooltip.Trigger>
      <HeroTooltip.Content showArrow placement="top">{title}</HeroTooltip.Content>
    </HeroTooltip>
  )
}
