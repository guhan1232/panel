import type { ReactNode } from 'react'
import { Modal } from '@heroui/react/modal'
import { Button } from './Button'

export interface DialogProps {
  open: boolean
  title?: ReactNode
  width?: string | number
  okText?: string
  cancelText?: string
  confirmLoading?: boolean
  okDisabled?: boolean
  showFooter?: boolean
  showCancel?: boolean
  maskClosable?: boolean
  hideClose?: boolean
  onOpenChange?: (open: boolean) => void
  onOk?: () => void
  onCancel?: () => void
  children?: ReactNode
}

export function Dialog({
  open,
  title,
  width,
  okText = '确定',
  cancelText = '取消',
  confirmLoading = false,
  okDisabled = false,
  showFooter = true,
  showCancel = true,
  maskClosable = true,
  hideClose = false,
  onOpenChange,
  onOk,
  onCancel,
  children
}: DialogProps) {
  const close = () => {
    onOpenChange?.(false)
    onCancel?.()
  }
  return (
    <Modal.Backdrop
      isOpen={open}
      onOpenChange={(next) => {
        onOpenChange?.(next)
        if (!next) onCancel?.()
      }}
      isDismissable={maskClosable && !confirmLoading}
      isKeyboardDismissDisabled={confirmLoading}
    >
      <Modal.Container size="sm">
        {/* max-h + overflow-clip 约束对话框不超出视口，Body 自身滚动（HeroUI Modal.Body 默认 overflow-visible 不会滚） */}
        <Modal.Dialog className="max-h-full min-h-0 overflow-clip sm:max-w-[520px]" style={width ? { maxWidth: typeof width === 'number' ? `${width}px` : width } : undefined}>
          {/* 关闭按钮显式 utilities 层定位：右上角，间距 24px 与弹窗 p-6 对称、与标题首行垂直居中。
              不能依赖 HeroUI 包内的 .modal__close-trigger（components 层 end-4）——一旦层序失效，
              CloseButton 自身 relative 回归主导，按钮会掉回流内贴在左上角。 */}
          {hideClose ? null : <Modal.CloseTrigger className="absolute right-6 top-6" />}
          <Modal.Header><Modal.Heading>{title}</Modal.Heading></Modal.Header>
          <Modal.Body className="overflow-y-auto overscroll-contain">{children}</Modal.Body>
          {showFooter ? (
            <Modal.Footer>
              {showCancel ? <Button type="text" disabled={confirmLoading} onClick={close}>{cancelText}</Button> : null}
              <Button type="primary" loading={confirmLoading} disabled={okDisabled} onClick={onOk}>{okText}</Button>
            </Modal.Footer>
          ) : null}
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  )
}
