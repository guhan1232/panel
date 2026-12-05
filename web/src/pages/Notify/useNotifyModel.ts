import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import { toast } from '../../feedback'

export interface EmailConfig {
  enabled: boolean
  host: string
  port: number
  ssl: boolean
  user: string
  pass: string
  from: string
  toStr: string
}

export interface WebhookConfig {
  enabled: boolean
  type: string
  url: string
  chat_id: string
}

export interface S3Config {
  enabled: boolean
  endpoint: string
  access_key: string
  secret_key: string
  bucket: string
  use_ssl: boolean
  prefix: string
}

export const hookTypes = [
  { label: '钉钉', value: 'dingtalk' },
  { label: '企业微信', value: 'wecom' },
  { label: '飞书', value: 'feishu' },
  { label: '通用 JSON', value: 'generic' },
  { label: 'Server酱', value: 'serverchan' },
  { label: 'Bark', value: 'bark' },
  { label: 'Telegram Bot', value: 'telegram' }
]

export function useNotifyModel() {
  const [email, setEmail] = useState<EmailConfig>({ enabled: false, host: '', port: 465, ssl: true, user: '', pass: '', from: '', toStr: '' })
  const [hook, setHook] = useState<WebhookConfig>({ enabled: false, type: 'dingtalk', url: '', chat_id: '' })
  const [s3, setS3] = useState<S3Config>({ enabled: false, endpoint: '', access_key: '', secret_key: '', bucket: '', use_ssl: true, prefix: 'backups/' })
  const [busy, setBusy] = useState('')
  const busyRef = useRef('')

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const config: any = await api.get('/notify/config')
          const emailConfig = config?.email || {}
          setEmail((current) => ({ ...current, ...emailConfig, toStr: Array.isArray(emailConfig.to) ? emailConfig.to.join(',') : '' }))
          setHook((current) => ({ ...current, ...(config?.webhook || {}) }))
          const storage: any = await api.get('/s3/config')
          setS3((current) => ({ ...current, ...storage }))
        } catch {
          /* 错误提示已由 axios 拦截器统一处理 */
        }
      })()
    }, 0)
    return () => window.clearTimeout(timer)
  }, [])

  const run = useCallback(async (key: string, fn: () => Promise<void>) => {
    if (busyRef.current) return
    busyRef.current = key
    setBusy(key)
    try {
      await fn()
    } finally {
      busyRef.current = ''
      setBusy('')
    }
  }, [])

  const updateEmail = <K extends keyof EmailConfig>(key: K, value: EmailConfig[K]) => setEmail((current) => ({ ...current, [key]: value }))
  const updateHook = <K extends keyof WebhookConfig>(key: K, value: WebhookConfig[K]) => setHook((current) => ({ ...current, [key]: value }))
  const updateS3 = <K extends keyof S3Config>(key: K, value: S3Config[K]) => setS3((current) => ({ ...current, [key]: value }))

  const saveEmail = async () => {
    const { toStr, ...rest } = email
    await api.post('/notify/email', { ...rest, to: toStr.split(/[,;\s]+/).filter(Boolean) })
    toast.success('已保存')
  }

  const saveHook = async () => {
    await api.post('/notify/webhook', { ...hook })
    toast.success('已保存')
  }

  const saveS3 = async () => {
    await api.post('/s3/config', { ...s3 })
    toast.success('已保存')
  }

  return {
    email,
    hook,
    s3,
    busy,
    updateEmail,
    updateHook,
    updateS3,
    saveEmail: () => run('email', saveEmail),
    saveHook: () => run('webhook', saveHook),
    saveS3: () => run('s3', saveS3),
    testEmail: () => run('email-test', async () => {
      await saveEmail()
      await api.post('/notify/test', { channel: 'email' })
      toast.success('发送成功，请查收')
    }),
    testHook: () => run('webhook-test', async () => {
      await saveHook()
      await api.post('/notify/test', { channel: 'webhook' })
      toast.success('发送成功，请查收')
    }),
    testS3: () => run('s3-test', async () => {
      await saveS3()
      await api.post('/s3/test')
      toast.success('桶连接正常')
    })
  }
}
