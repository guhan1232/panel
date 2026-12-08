import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import { t } from '../../app/i18n'
import { usePage } from '../../app/page'
import { fetchMe, login as loginRequest } from '../../app/stores/auth'
import { brandStore, loadBrand } from '../../app/stores/brand'
import { useStore } from '../../app/stores/react'

type AlertTone = 'danger' | 'info' | 'warn'
type QrState = '' | 'pending' | 'scanned' | 'confirmed' | 'expired'

interface FieldErrors {
  username: string
  password: string
  code: string
  captcha: string
}

const emptyErrors = (): FieldErrors => ({ username: '', password: '', code: '', captcha: '' })

function checkErrors(target: FieldErrors, username: string, password: string, need2fa: boolean, code: string): FieldErrors {
  const next = emptyErrors()
  if (!username) next.username = '请输入用户名'
  if (!password) next.password = '请输入密码'
  if (need2fa && !code) next.code = '请输入两因素验证码'
  return next
}

function loginErrorText(error: any): string {
  return error?.msg || error?.response?.data?.msg || (error?.message === 'Network Error' ? '网络错误，请稍后重试' : '') || error?.message || '登录失败，请检查用户名与密码'
}

export function useLoginModel() {
  const { route, navigate, replaceQuery } = usePage()
  const brand = useStore(brandStore)
  const [alertMsg, setAlertMsg] = useState<{ tone: AlertTone; text: string } | null>(() =>
    route.query.oauth_err ? { tone: 'danger', text: String(route.query.oauth_err) } : null
  )
  const [fieldErr, setFieldErr] = useState<FieldErrors>(emptyErrors)
  const [bindErr, setBindErr] = useState<FieldErrors>(emptyErrors)

  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [loading, setLoading] = useState(false)
  const [need2fa, setNeed2fa] = useState(false)
  const [totpCode, setTotpCode] = useState('')
  const [tab, setTab] = useState<'pwd' | 'qr'>('pwd')

  const [captchaId, setCaptchaId] = useState('')
  const [captchaSvg, setCaptchaSvg] = useState('')
  const [captchaCode, setCaptchaCode] = useState('')

  const [qrText, setQrText] = useState('')
  const [qrKey, setQrKey] = useState('')
  const [qrState, setQrState] = useState<QrState>('')
  const qrKeyRef = useRef('')
  const pollTimer = useRef<number | undefined>(undefined)
  const qrGen = useRef(0) // WEB-20：QR 流程代次——startQr 递增，迟到响应不再设新 timer
  const mounted = useRef(true)

  const [oauths, setOauths] = useState<Array<{ id: string; label: string }>>([])
  const [oauthBindMode, setOauthBindMode] = useState<null | { ticket: string; provider: string; providerUser: string }>(() =>
    route.query.oauth_bind
      ? { ticket: String(route.query.oauth_bind), provider: String(route.query.p || ''), providerUser: String(route.query.u || '') }
      : null
  )
  const [bindUsername, setBindUsername] = useState('')
  const [bindPassword, setBindPassword] = useState('')
  const [bindCode, setBindCode] = useState('')
  const [bindLoading, setBindLoading] = useState(false)
  const [bind2fa, setBind2fa] = useState(false)

  const stopQr = useCallback(() => {
    if (pollTimer.current) window.clearInterval(pollTimer.current)
    pollTimer.current = undefined
  }, [])

  const poll = useCallback(async () => {
    const key = qrKeyRef.current
    if (!key) return
    try {
      const data: any = await api.get('/auth/qr/state', { params: { key } })
      if (!mounted.current) return
      setQrState(data.state)
      if (data.state === 'confirmed' && data.ticket) {
        stopQr()
        await api.post('/auth/qr/exchange', { key, ticket: data.ticket })
        await fetchMe()
        if (mounted.current) await navigate('/')
      }
    } catch {
      /* 瞬时网络错误继续轮询 */
    }
  }, [navigate, stopQr])

  const startQr = useCallback(async () => {
    stopQr()
    const gen = ++qrGen.current // WEB-20：代次隔离——期间切回密码/重新创建的迟到响应丢弃
    setQrText('')
    setQrKey('')
    qrKeyRef.current = ''
    setQrState('')
    try {
      const data: any = await api.post('/auth/qr/create', { ua: navigator.userAgent })
      if (!mounted.current || gen !== qrGen.current) return
      qrKeyRef.current = data.key
      setQrKey(data.key)
      setQrText(data.qr_text)
      setQrState('pending')
      pollTimer.current = window.setInterval(poll, 2000)
    } catch {
      if (mounted.current && gen === qrGen.current) setQrState('expired')
    }
  }, [poll, stopQr])

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
      stopQr()
    }
  }, [stopQr])

  // 图形验证码：web 端登录强制；单次有效，失败/过期后由 loadCaptcha 换新
  const loadCaptcha = useCallback(async () => {
    setCaptchaSvg('')
    setCaptchaCode('')
    try {
      const data: any = await api.get('/auth/captcha', { silent: true })
      if (!mounted.current) return
      setCaptchaId(String(data?.id || ''))
      setCaptchaSvg(String(data?.svg || ''))
    } catch {
      if (mounted.current) setCaptchaId('')
    }
  }, [])

  const changeTab = (next: 'pwd' | 'qr') => {
    setTab(next)
    if (next === 'qr') void startQr()
    else {
      // WEB-20：切回密码登录立即失效 QR 流程（此前轮询在密码页继续跑到过期）
      stopQr()
      void loadCaptcha()
    }
  }

  const loadOauthProviders = useCallback(async () => {
    try {
      const data: any = await api.get('/auth/oauth/providers')
      setOauths(Array.isArray(data) ? data : [])
    } catch {
      setOauths([])
    }
  }, [])

  useEffect(() => {
    const query = route.query
    if (!query.oauth_err && !query.oauth_bind) return
    const next = { ...query }
    delete next.oauth_err
    delete next.oauth_bind
    delete next.p
    delete next.u
    void replaceQuery(next)
  }, [replaceQuery, route.query])

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void loadBrand()
      void loadOauthProviders()
      void loadCaptcha()
    }, 0)
    return () => window.clearTimeout(timer)
  }, [loadCaptcha, loadOauthProviders])

  const updateField = (field: 'username' | 'password' | 'totpCode' | 'captchaCode', value: string) => {
    if (field === 'username') setUsername(value)
    if (field === 'password') setPassword(value)
    if (field === 'totpCode') setTotpCode(value)
    if (field === 'captchaCode') setCaptchaCode(value)
    setFieldErr(emptyErrors())
    setAlertMsg(null)
  }

  const updateBindField = (field: 'username' | 'password' | 'code', value: string) => {
    if (field === 'username') setBindUsername(value)
    if (field === 'password') setBindPassword(value)
    if (field === 'code') setBindCode(value)
    setBindErr(emptyErrors())
    setAlertMsg(null)
  }

  const submit = async () => {
    const errors = checkErrors(fieldErr, username, password, need2fa, totpCode)
    if (!captchaCode) errors.captcha = '请输入图形验证码'
    setFieldErr(errors)
    if (errors.username || errors.password || errors.code || errors.captcha) return
    setAlertMsg(null)
    setLoading(true)
    try {
      await loginRequest(username, password, totpCode, { id: captchaId, code: captchaCode })
      await navigate('/')
    } catch (error: any) {
      if (error?.need_2fa) {
        // 服务端已回存验证码，二次提交沿用同一张图，无需刷新
        setNeed2fa(true)
        setAlertMsg({ tone: 'info', text: '该账号已启用两因素验证，请输入验证码' })
      } else {
        setAlertMsg({ tone: 'danger', text: loginErrorText(error) })
        void loadCaptcha()
      }
    } finally {
      setLoading(false)
    }
  }

  const oauthStart = (id: string) => {
    window.location.href = `/api/auth/oauth/${id}/start`
  }

  const cancelOauthBind = () => {
    setOauthBindMode(null)
    setBindUsername('')
    setBindPassword('')
    setBindCode('')
    setBind2fa(false)
    setBindErr(emptyErrors())
    setAlertMsg(null)
  }

  const oauthBind = async () => {
    const errors = checkErrors(bindErr, bindUsername, bindPassword, bind2fa, bindCode)
    setBindErr(errors)
    if (errors.username || errors.password || errors.code) return
    setAlertMsg(null)
    setBindLoading(true)
    try {
      const data: any = await api.post('/auth/oauth/bind', {
        ticket: oauthBindMode?.ticket,
        username: bindUsername,
        password: bindPassword,
        code: bindCode
      })
      if (data?.need_2fa) {
        setBind2fa(true)
        setAlertMsg({ tone: 'info', text: '该账号已启用两因素验证，请输入验证码' })
        return
      }
      await fetchMe()
      await navigate('/')
    } catch (error: any) {
      setAlertMsg({ tone: 'danger', text: error?.message || '绑定失败，请检查用户名与密码' })
    } finally {
      setBindLoading(false)
    }
  }

  return {
    brandName: brand.name || '寒语馨面板',
    brandMark: (brand.name || '寒').slice(0, 1),
    hasBg: brand.hasBg,
    alertMsg,
    fieldErr,
    bindErr,
    username,
    password,
    loading,
    need2fa,
    totpCode,
    tab,
    captchaId,
    captchaSvg,
    captchaCode,
    tabOptions: [
      { label: t('账密登录'), value: 'pwd' as const },
      { label: t('扫码登录'), value: 'qr' as const }
    ],
    qrText,
    qrKey,
    qrState,
    oauths,
    oauthBindMode,
    bindUsername,
    bindPassword,
    bindCode,
    bindLoading,
    bind2fa,
    changeTab,
    updateField,
    updateBindField,
    submit,
    startQr,
    loadCaptcha,
    oauthStart,
    cancelOauthBind,
    oauthBind
  }
}
