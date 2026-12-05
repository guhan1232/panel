export type DialogKind = 'confirm' | 'prompt'

export interface DialogRequest {
  id: number
  kind: DialogKind
  title: string
  content: string
  okText: string
  cancelText: string
  danger: boolean
  value: string
  placeholder: string
  inputType: 'text' | 'password'
  resolve: (value: string) => void
  reject: (reason: 'cancel') => void
}

let nextId = 1
const queue: DialogRequest[] = []
let snapshot: DialogRequest[] = []
const listeners = new Set<() => void>()

function emit(): void {
  snapshot = [...queue]
  for (const listener of listeners) listener()
}

export function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function getSnapshot(): DialogRequest[] {
  return snapshot
}

export type DialogOptions = Omit<DialogRequest, 'id' | 'resolve' | 'reject'>

export function enqueue(request: DialogOptions): Promise<string> {
  return new Promise((resolve, reject) => {
    queue.push({ ...request, id: nextId++, resolve, reject })
    emit()
  })
}

export function settle(id: number, ok: boolean, value: string): void {
  const index = queue.findIndex((item) => item.id === id)
  if (index < 0) return
  const [request] = queue.splice(index, 1)
  emit()
  if (ok) request.resolve(value)
  else request.reject('cancel')
}
