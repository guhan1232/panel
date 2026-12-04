/**
 * 命令式反馈：toast / confirmBox / promptBox / v-loading。
 *
 * 对外契约（页面里全是 `try { await confirmBox(...) } catch { return }`）：
 *   confirmBox → resolve('confirm') / reject('cancel')
 *   promptBox  → resolve({ value })   / reject('cancel')
 * 样式全部复用 src/ui/ui.css 的 .ui-toasts / .ui-toast / .ui-mask / .ui-modal 体系。
 */
import {
  createVNode,
  defineComponent,
  h,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  render,
  Teleport,
  type Directive,
  type PropType,
  type VNode
} from 'vue'
import {
  CheckCircleFilled,
  CloseCircleFilled,
  CloseOutlined,
  ExclamationCircleFilled,
  InfoCircleFilled
} from '@ant-design/icons-vue'
import { lockBodyScroll, unlockBodyScroll } from './overlays/scrollLock'

/* =========================================================================
   toast
   ========================================================================= */
type ToastKind = 'ok' | 'warn' | 'danger' | 'info'

interface ToastItem {
  el: HTMLElement
  timer: number
}

const TOAST_ICONS: Record<ToastKind, unknown> = {
  ok: CheckCircleFilled,
  warn: ExclamationCircleFilled,
  danger: CloseCircleFilled,
  info: InfoCircleFilled
}

const MAX_TOASTS = 4
const toasts: ToastItem[] = []
let toastHost: HTMLElement | null = null

function getToastHost(): HTMLElement | null {
  if (typeof document === 'undefined') return null
  if (!toastHost || !toastHost.isConnected) {
    toastHost = document.createElement('div')
    toastHost.className = 'ui-toasts'
    toastHost.setAttribute('role', 'status')
    toastHost.setAttribute('aria-live', 'polite')
    document.body.appendChild(toastHost)
  }
  return toastHost
}

function dismissToast(item: ToastItem): void {
  window.clearTimeout(item.timer)
  item.el.remove()
  const index = toasts.indexOf(item)
  if (index >= 0) toasts.splice(index, 1)
}

function pushToast(kind: ToastKind, text: string, duration: number): void {
  const host = getToastHost()
  if (!host) return

  const el = document.createElement('div')
  el.className = `ui-toast ui-toast--${kind}`

  const icon = document.createElement('span')
  icon.className = 'ui-toast__icon'
  render(createVNode(TOAST_ICONS[kind] as any), icon)

  const label = document.createElement('span')
  label.textContent = text

  el.appendChild(icon)
  el.appendChild(label)

  const item: ToastItem = { el, timer: 0 }
  item.timer = window.setTimeout(() => dismissToast(item), duration)
  el.addEventListener('click', () => dismissToast(item))

  host.appendChild(el)
  toasts.push(item)

  // 最多同时保留 4 条，丢弃最早的
  while (toasts.length > MAX_TOASTS) dismissToast(toasts[0])
}

export const toast = {
  success(text: string): void {
    pushToast('ok', text, 2600)
  },
  error(text: string): void {
    pushToast('danger', text, 4000)
  },
  warning(text: string): void {
    pushToast('warn', text, 2600)
  },
  info(text: string): void {
    pushToast('info', text, 2600)
  }
}

/* =========================================================================
   confirmBox / promptBox
   ========================================================================= */
type Settle = (ok: boolean, value: string) => void

const Dialog = defineComponent({
  name: 'UiFeedbackDialog',
  props: {
    title: { type: String, default: '' },
    content: { type: String, default: '' },
    okText: { type: String, default: '确定' },
    cancelText: { type: String, default: '取消' },
    danger: { type: Boolean, default: false },
    prompt: { type: Boolean, default: false },
    value: { type: String, default: '' },
    placeholder: { type: String, default: '' },
    inputType: { type: String as PropType<'text' | 'password'>, default: 'text' },
    onSettle: { type: Function as PropType<Settle>, required: true }
  },
  setup(props) {
    const inputRef = ref<HTMLInputElement | null>(null)
    const text = ref(props.value)
    const focused = ref(false)
    let maskDown = false

    function settle(ok: boolean): void {
      props.onSettle(ok, text.value)
    }

    function onKeydown(e: KeyboardEvent): void {
      if (e.key === 'Escape') {
        e.preventDefault()
        settle(false)
        return
      }
      if (e.key === 'Enter' && props.prompt) {
        // 焦点在按钮上时交给按钮自身的 click，避免触发两次
        const target = e.target as HTMLElement | null
        if (target && target.tagName === 'BUTTON') return
        e.preventDefault()
        settle(true)
      }
    }

    onMounted(() => {
      lockBodyScroll()
      document.addEventListener('keydown', onKeydown)
      if (props.prompt) {
        void nextTick(() => {
          inputRef.value?.focus()
          inputRef.value?.select()
        })
      }
    })

    onBeforeUnmount(() => {
      document.removeEventListener('keydown', onKeydown)
      unlockBodyScroll()
    })

    return () =>
      h(Teleport, { to: 'body' }, [
        h(
          'div',
          {
            class: 'ui-mask',
            onMousedown: (e: MouseEvent) => {
              maskDown = e.target === e.currentTarget
            },
            onClick: (e: MouseEvent) => {
              const onMask = maskDown && e.target === e.currentTarget
              maskDown = false
              if (onMask) settle(false)
            }
          },
          [
            h(
              'div',
              {
                class: 'ui-modal',
                style: 'max-width: 420px',
                role: 'dialog',
                'aria-modal': 'true'
              },
              [
                props.title
                  ? h('div', { class: 'ui-modal__head' }, [
                      h('div', { class: 'ui-modal__title' }, props.title),
                      h(
                        'button',
                        {
                          class: 'ui-modal__close',
                          type: 'button',
                          'aria-label': '关闭',
                          onClick: () => settle(false)
                        },
                        [h(CloseOutlined)]
                      )
                    ])
                  : null,
                h('div', { class: 'ui-modal__body' }, [
                  props.content
                    ? h(
                        'div',
                        {
                          style:
                            'color: var(--ui-ink-2); font-size: var(--ui-fs-13); line-height: 1.7; white-space: pre-wrap'
                        },
                        props.content
                      )
                    : null,
                  props.prompt
                    ? h(
                        'div',
                        { class: ['ui-input-wrap', focused.value ? 'is-focus' : ''] },
                        [
                          h('input', {
                            ref: inputRef,
                            class: 'ui-input',
                            type: props.inputType,
                            value: text.value,
                            placeholder: props.placeholder,
                            onInput: (e: Event) => {
                              text.value = (e.target as HTMLInputElement).value
                            },
                            onFocus: () => {
                              focused.value = true
                            },
                            onBlur: () => {
                              focused.value = false
                            }
                          })
                        ]
                      )
                    : null
                ]),
                h('div', { class: 'ui-modal__foot' }, [
                  h(
                    'button',
                    { class: 'ui-btn', type: 'button', onClick: () => settle(false) },
                    props.cancelText
                  ),
                  h(
                    'button',
                    {
                      class: ['ui-btn', props.danger ? 'ui-btn--danger' : 'ui-btn--primary'],
                      type: 'button',
                      onClick: () => settle(true)
                    },
                    props.okText
                  )
                ])
              ]
            )
          ]
        )
      ])
  }
})

function mountDialog(props: Record<string, unknown>, onOk: (value: string) => void, onCancel: () => void): void {
  if (typeof document === 'undefined') {
    onCancel()
    return
  }
  const container = document.createElement('div')
  document.body.appendChild(container)

  let settled = false
  const vnode: VNode = createVNode(Dialog, {
    ...props,
    onSettle: (ok: boolean, value: string) => {
      if (settled) return
      settled = true
      render(null, container) // 卸载组件 → 移除 keydown 监听 + 还原 body 滚动
      container.remove()
      if (ok) onOk(value)
      else onCancel()
    }
  })
  render(vnode, container)
}

export function confirmBox(options: {
  title?: string
  content: string
  okText?: string
  cancelText?: string
  danger?: boolean
}): Promise<'confirm'> {
  return new Promise<'confirm'>((resolve, reject) => {
    mountDialog(
      {
        prompt: false,
        title: options.title ?? '',
        content: options.content ?? '',
        okText: options.okText ?? '确定',
        cancelText: options.cancelText ?? '取消',
        danger: !!options.danger
      },
      () => resolve('confirm'),
      () => reject('cancel')
    )
  })
}

export function promptBox(options: {
  title?: string
  content?: string
  value?: string
  placeholder?: string
  type?: 'text' | 'password'
}): Promise<{ value: string }> {
  return new Promise<{ value: string }>((resolve, reject) => {
    mountDialog(
      {
        prompt: true,
        title: options.title ?? '',
        content: options.content ?? '',
        value: options.value ?? '',
        placeholder: options.placeholder ?? '',
        inputType: options.type === 'password' ? 'password' : 'text',
        okText: '确定',
        cancelText: '取消',
        danger: false
      },
      (value: string) => resolve({ value }),
      () => reject('cancel')
    )
  })
}

/* =========================================================================
   v-loading
   ========================================================================= */
function syncLoading(el: HTMLElement, active: boolean): void {
  const existing = el.querySelector('.ui-loading-mask')
  if (active && !existing) {
    const mask = document.createElement('div')
    mask.className = 'ui-loading-mask'
    const spin = document.createElement('span')
    spin.className = 'ui-spin'
    mask.appendChild(spin)
    el.appendChild(mask)
  } else if (!active && existing) {
    existing.remove()
  }
}

export const loadingDirective: Directive<HTMLElement, boolean> = {
  mounted(el, binding) {
    el.classList.add('ui-loading-host')
    syncLoading(el, !!binding.value)
  },
  updated(el, binding) {
    syncLoading(el, !!binding.value)
  },
  unmounted(el) {
    el.querySelector('.ui-loading-mask')?.remove()
  }
}
