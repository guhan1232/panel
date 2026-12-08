import { useContext, useState, type ComponentPropsWithoutRef } from 'react'
import { Input as HeroInput } from '@heroui/react/input'
import { Eye, EyeOff } from '../../app/icons'
import { FieldA11yContext, FieldLabelContext } from './FormField'

export interface InputProps extends Omit<ComponentPropsWithoutRef<typeof HeroInput>, 'value' | 'onChange'> {
  value: string
  onChange: (value: string) => void
  error?: boolean
}

export function Input({ value, onChange, error, className, ...props }: InputProps) {
  const labelId = useContext(FieldLabelContext)
  const fieldA11y = useContext(FieldA11yContext)
  // WEB-09：合并 FormField 的描述 ID/必填/错误语义（显式传入的调用方属性优先）
  const describedBy = props['aria-describedby'] ?? fieldA11y?.describedBy
  const invalid = props['aria-invalid'] ?? (error || (fieldA11y?.invalid ? true : undefined))
  const required = fieldA11y?.required ? true : undefined
  return (
    <HeroInput
      aria-labelledby={labelId}
      {...props}
      value={value}
      onChange={(event) => onChange(event.target.value)}
      aria-describedby={describedBy}
      aria-invalid={invalid}
      aria-required={required}
      className={error ? 'border-danger ring-danger/20' : className}
    />
  )
}

export function PasswordInput({ value, onChange, error, className, ...props }: InputProps) {
  const [visible, setVisible] = useState(false)
  return (
    <div className="relative w-full">
      {/* 密码字段包裹 form（display:contents 不影响布局）：消除 Chromium
          "Password field is not contained in a form" 警告并获得浏览器密码
          管理器语义；onSubmit 拦截回车意外提交。一处修复全站生效。
          autocomplete 默认 new-password（消除 "should have autocomplete
          attributes" 警告并阻止误填充面板账户密码；显式传入的优先）。 */}
      <form className="contents" autoComplete="off" onSubmit={(e) => e.preventDefault()}>
        <Input
          {...props}
          value={value}
          onChange={onChange}
          error={error}
          type={visible ? 'text' : 'password'}
          autoComplete={props.autoComplete ?? 'new-password'}
          className={`pr-10 ${className ?? ''}`}
        />
      </form>
      <button
        type="button"
        className="absolute end-2 top-1/2 -translate-y-1/2 text-muted"
        aria-label={visible ? '隐藏密码' : '显示密码'}
        onClick={() => setVisible((current) => !current)}
      >
        {visible ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
      </button>
    </div>
  )
}
