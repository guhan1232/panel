import { enqueue } from './store'

type ToastApi = typeof import('@heroui/react/toast').toast

let feedbackPromise: Promise<ToastApi> | null = null

function loadFeedback(): Promise<ToastApi> {
  if (!feedbackPromise) {
    feedbackPromise = Promise.all([import('./FeedbackHost'), import('@heroui/react/toast')])
      .then(([host, toastModule]) => {
        if (typeof document === 'undefined') throw new Error('feedback host requires document')
        host.ensureFeedbackHost()
        return toastModule.toast
      })
      .catch((error) => {
        feedbackPromise = null
        throw error
      })
  }
  return feedbackPromise
}

export const toast = {
  success(text: string): void {
    void loadFeedback().then((api) => api.success(text, { timeout: 2600 })).catch(() => {})
  },
  error(text: string): void {
    void loadFeedback().then((api) => api.danger(text, { timeout: 4000 })).catch(() => {})
  },
  warning(text: string): void {
    void loadFeedback().then((api) => api.warning(text, { timeout: 2600 })).catch(() => {})
  },
  info(text: string): void {
    void loadFeedback().then((api) => api.info(text, { timeout: 2600 })).catch(() => {})
  }
}

export function confirmBox(options: {
  title?: string
  content: string
  okText?: string
  cancelText?: string
  danger?: boolean
}): Promise<'confirm'> {
  if (typeof document === 'undefined') return Promise.reject('cancel')
  return loadFeedback()
    .then(() => enqueue({
      kind: 'confirm',
      title: options.title ?? '',
      content: options.content ?? '',
      okText: options.okText ?? '确定',
      cancelText: options.cancelText ?? '取消',
      danger: !!options.danger,
      value: '',
      placeholder: '',
      inputType: 'text'
    }))
    .then(() => 'confirm', () => Promise.reject('cancel'))
}

export function promptBox(options: {
  title?: string
  content?: string
  value?: string
  placeholder?: string
  type?: 'text' | 'password'
}): Promise<{ value: string }> {
  if (typeof document === 'undefined') return Promise.reject('cancel')
  return loadFeedback()
    .then(() => enqueue({
      kind: 'prompt',
      title: options.title ?? '',
      content: options.content ?? '',
      okText: '确定',
      cancelText: '取消',
      danger: false,
      value: options.value ?? '',
      placeholder: options.placeholder ?? '',
      inputType: options.type === 'password' ? 'password' : 'text'
    }))
    .then((value) => ({ value }), () => Promise.reject('cancel'))
}
