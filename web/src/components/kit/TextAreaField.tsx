import { useContext, type ComponentPropsWithoutRef } from 'react'
import { TextArea } from '@heroui/react/textarea'
import { FieldLabelContext } from './FormField'

export interface TextAreaFieldProps extends Omit<ComponentPropsWithoutRef<typeof TextArea>, 'value' | 'onChange'> {
  value: string
  onChange: (value: string) => void
}

export function TextAreaField({ value, onChange, ...props }: TextAreaFieldProps) {
  const labelId = useContext(FieldLabelContext)
  return <TextArea aria-labelledby={labelId} {...props} value={value} onChange={(event) => onChange(event.target.value)} />
}
