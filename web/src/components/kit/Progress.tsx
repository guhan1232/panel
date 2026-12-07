import { ProgressBar } from '@heroui/react/progress-bar'

export interface ProgressProps {
  /** 0~100；负数或 NaN 视为不确定进度（转圈动画） */
  value: number
  color?: 'default' | 'accent' | 'success' | 'warning' | 'danger'
  size?: 'sm' | 'md' | 'lg'
  className?: string
}

export function Progress({ value, color = 'accent', size = 'sm', className }: ProgressProps) {
  const indeterminate = !Number.isFinite(value) || value < 0
  return (
    <ProgressBar
      aria-label="进度"
      size={size}
      color={color}
      isIndeterminate={indeterminate}
      value={indeterminate ? undefined : Math.min(100, Math.max(0, value))}
      className={className}
    >
      <ProgressBar.Track>
        <ProgressBar.Fill />
      </ProgressBar.Track>
    </ProgressBar>
  )
}