import { createContext, useId, type ReactNode } from 'react'

// FormField 自动关联：可见 label 生成 id，字段组件经此上下文挂 aria-labelledby，
// 避免 react-aria 对无名控件的 a11y 警告。手动传 htmlFor 的调用方仍按原方式工作。
export const FieldLabelContext = createContext<string | undefined>(undefined)

// WEB-09：字段辅助上下文——help/error 描述 ID 与必填状态供控件合并 aria 属性，
// 读屏读出名称、必填和错误；错误清除后 describedBy 自动移除旧关联。
export interface FieldA11y {
  describedBy?: string
  invalid?: boolean
  required?: boolean
}
export const FieldA11yContext = createContext<FieldA11y | undefined>(undefined)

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
  const helpId = useId()
  const errorId = useId()
  const a11y: FieldA11y = {
    describedBy: [help ? helpId : '', error ? errorId : ''].filter(Boolean).join(' ') || undefined,
    invalid: !!error,
    required: !!required,
  }
  return (
    <FieldLabelContext.Provider value={label ? labelId : undefined}>
      <FieldA11yContext.Provider value={a11y}>
        <div className="flex min-w-0 flex-col gap-1.5">
          {label ? (
            <label id={labelId} htmlFor={htmlFor} className="flex items-center gap-1 text-sm font-medium text-foreground">
              {label}
              {required ? <span className="text-danger">*</span> : null}
            </label>
          ) : null}
          {children}
          {help ? <p id={helpId} className="text-xs text-muted">{help}</p> : null}
          {error ? <p id={errorId} className="text-xs text-danger">{error}</p> : null}
        </div>
      </FieldA11yContext.Provider>
    </FieldLabelContext.Provider>
  )
}
