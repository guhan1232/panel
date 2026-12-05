import { useRef, type ComponentType, type ReactNode } from 'react'
import { Button } from '../../components/kit'

export interface FilePickProps {
  accept?: string
  disabled?: boolean
  loading?: boolean
  size?: 'sm' | 'md' | 'lg'
  icon?: ComponentType<{ className?: string }>
  /** 通过校验的文件回调（等价 UiUpload 的 @select + before-upload） */
  onSelect: (picked: File | File[]) => void
  /** 返回 false 则拦截该文件（等价 UiUpload 的 before-upload） */
  beforeUpload?: (file: File) => boolean
  children?: ReactNode
  ariaLabel?: string
}

/** 裸 file input 触发器：kit 无 Upload 组件，等价直译 UiUpload 的选文件行为。 */
export function FilePick({ accept, disabled, loading, size, icon, onSelect, beforeUpload, children, ariaLabel }: FilePickProps) {
  const inputRef = useRef<HTMLInputElement | null>(null)
  return (
    <>
      <input
        ref={inputRef}
        type="file"
        accept={accept}
        disabled={disabled}
        aria-label={ariaLabel}
        className="hidden"
        onChange={(event) => {
          const input = event.target as HTMLInputElement
          const files = Array.from(input.files || [])
          try {
            if (!files.length) return
            const accepted = beforeUpload ? files.filter((file) => beforeUpload(file)) : files
            if (!accepted.length) return
            onSelect(accepted.length === 1 ? accepted[0] : accepted)
          } finally {
            input.value = ''
          }
        }}
      />
      <Button size={size} icon={icon} disabled={disabled} loading={loading} onClick={() => inputRef.current?.click()}>{children}</Button>
    </>
  )
}
