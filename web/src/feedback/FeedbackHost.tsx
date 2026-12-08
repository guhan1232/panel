import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { AlertDialog } from '@heroui/react/alert-dialog'
import { Button } from '@heroui/react/button'
import { Input } from '@heroui/react/input'
import { Toast } from '@heroui/react/toast'
import { getSnapshot, settle, subscribe, type DialogRequest } from './store'

let host: HTMLElement | null = null
let root: Root | null = null

export function ensureFeedbackHost(): boolean {
  if (typeof document === 'undefined') return false
  if (!host || !host.isConnected) {
    host = document.createElement('div')
    host.id = 'react-feedback-host'
    document.body.appendChild(host)
    root = createRoot(host)
    root.render(<FeedbackHost />)
  }
  return true
}

function FeedbackHost() {
  const queue = useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
  const active = queue[0]

  return (
    <>
      <Toast.Provider maxVisibleToasts={4} placement="top" />
      {active ? <FeedbackDialog key={active.id} request={active} /> : null}
    </>
  )
}

function FeedbackDialog({ request }: { request: DialogRequest }) {
  const [value, setValue] = useState(request.value)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (request.kind !== 'prompt') return
    inputRef.current?.focus()
    inputRef.current?.select()
  }, [request.kind])

  const close = (ok: boolean) => settle(request.id, ok, value)

  return (
    <AlertDialog.Backdrop
      isOpen
      isDismissable
      isKeyboardDismissDisabled={false}
      onOpenChange={(open) => {
        if (!open) close(false)
      }}
    >
      <AlertDialog.Container placement="center" size="sm">
        <AlertDialog.Dialog className="sm:max-w-[420px]">
          <AlertDialog.CloseTrigger className="absolute right-6 top-6" />
          <AlertDialog.Header>
            <AlertDialog.Icon status={request.danger ? 'danger' : 'accent'} />
            <AlertDialog.Heading>
              {request.title || (request.kind === 'prompt' ? '请输入' : '提示')}
            </AlertDialog.Heading>
          </AlertDialog.Header>
          <AlertDialog.Body>
            {request.content ? (
              <p className="whitespace-pre-wrap text-sm text-foreground">{request.content}</p>
            ) : null}
            {request.kind === 'prompt' ? (
              <Input
                ref={inputRef}
                fullWidth
                value={value}
                type={request.inputType}
                placeholder={request.placeholder}
                onChange={(event) => setValue(event.target.value)}
                onKeyDown={(event) => {
                  // WEB-09：输入法组合期间的 Enter 是选词确认，不关闭弹框；
                  // 结束组合后的 Enter 才提交（用原生事件的 isComposing 判断）。
                  if (event.key === 'Enter' && !(event.nativeEvent as KeyboardEvent).isComposing) {
                    event.preventDefault()
                    close(true)
                  }
                }}
              />
            ) : null}
          </AlertDialog.Body>
          <AlertDialog.Footer>
            <Button variant="tertiary" onPress={() => close(false)}>
              {request.cancelText}
            </Button>
            <Button
              variant={request.danger ? 'danger' : 'primary'}
              onPress={() => close(true)}
            >
              {request.okText}
            </Button>
          </AlertDialog.Footer>
        </AlertDialog.Dialog>
      </AlertDialog.Container>
    </AlertDialog.Backdrop>
  )
}
