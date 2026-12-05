import type { ReactNode } from 'react'
import { Modal } from '@heroui/react/modal'
import { Button } from './Button'

export interface DrawerProps {
  open: boolean
  title: ReactNode
  width?: number
  side?: 'left' | 'right'
  children: ReactNode
  footer?: ReactNode
  busy?: boolean
  onOpenChange: (open: boolean) => void
}

export function Drawer({ open, title, width = 720, side = 'right', children, footer, busy = false, onOpenChange }: DrawerProps) {
  const justify = side === 'left' ? 'justify-start' : 'justify-end'
  return (
    <Modal.Backdrop
      isOpen={open}
      onOpenChange={onOpenChange}
      isDismissable={!busy}
      isKeyboardDismissDisabled={busy}
      className={`items-stretch p-0 ${justify}`}
    >
      <Modal.Container size="lg" className={`h-full max-h-none w-full p-0 sm:max-w-none ${justify}`}>
        <Modal.Dialog className="m-0 h-full max-h-none rounded-none" style={{ width: typeof width === 'number' ? `min(${width}px, 100vw)` : width }}>
          <Modal.CloseTrigger />
          <Modal.Header><Modal.Heading>{title}</Modal.Heading></Modal.Header>
          {/* HeroUI Modal.Body 默认 overflow-visible；抽屉内容必须自身滚动，否则长表单/长表格溢出且无法下滑 */}
          <Modal.Body className="flex flex-col gap-4 overflow-y-auto overscroll-contain">{children}</Modal.Body>
          {footer ? <Modal.Footer>{footer}</Modal.Footer> : null}
        </Modal.Dialog>
      </Modal.Container>
    </Modal.Backdrop>
  )
}

export function DrawerFooter({ onClose, children }: { onClose: () => void; children: ReactNode }) {
  return <><Button type="text" onClick={onClose}>取消</Button>{children}</>
}
