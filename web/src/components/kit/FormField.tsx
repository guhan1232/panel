import { createContext, useId, type ReactNode } from 'react'

// FormField 自动关联：可见 label 生成 id，字段组件经此上下文挂 aria-labelledby，
// 避免 react-aria 对无名控件的 a11y 警告。手动传 htmlFor 的调用方仍按原方式工作。
export const FieldLabelContext = createContext<string | undefined>(undefined)

export interface FormFieldProps {
  label?: ReactNode
  htmlFor?: string
  required?: boolean
  error?: string
  help?: string
  children: ReactNode
}

export function FormField({ label, htmlFor, required, error, help, children }: FormFieldProps) {
  const labelId = useId()
  return (
    <FieldLabelContext.Provider value={label ? labelId : undefined}>
      <div className="flex min-w-0 flex-col gap-1.5">
        {label ? (
          <label id={labelId} htmlFor={htmlFor} className="flex items-center gap-1 text-sm font-medium text-foreground">
            {label}
            {required ? <span className="text-danger">*</span> : null}
          </label>
        ) : null}
        {children}
        {help ? <p className="text-xs text-muted">{help}</p> : null}
        {error ? <p className="text-xs text-danger">{error}</p> : null}
      </div>
    </FieldLabelContext.Provider>
  )
}
