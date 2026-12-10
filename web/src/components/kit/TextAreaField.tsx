import { useContext, type ComponentPropsWithoutRef } from 'react'
import { TextArea } from '@heroui/react/textarea'
import { FieldLabelContext } from './FormField'

export interface TextAreaFieldProps extends Omit<ComponentPropsWithoutRef<typeof TextArea>, 'value' | 'onChange'> {
  value: string
  onChange: (value: string) => void
}

export function TextAreaField({ value, onChange, fullWidth = true, ...props }: TextAreaFieldProps) {
  const labelId = useContext(FieldLabelContext)
  // HeroUI TextArea 的 fullWidth 默认 false（textarea--full-width 缺失，宽度回退 HTML 默认
  // cols≈20 字符）——rows 大的编辑弹窗渲染成高瘦竖列（2026-12-10 用户三次报障"竖的"根因），
  // 封装层统一默认全宽；特殊窄场景显式传 fullWidth={false} 覆盖。
  return <TextArea aria-labelledby={labelId} fullWidth={fullWidth} {...props} value={value} onChange={(event) => onChange(event.target.value)} />
}
