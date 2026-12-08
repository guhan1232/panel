import api from '../../api'
import { invalidateSession, sessionGeneration, setSessionInvalidateHandler } from '../../api/session-guard'
import { createStore } from './create-store'

export interface AuthState {
  username: string
  role: string
  checked: boolean
}

export const authStore = createStore<AuthState>({
  username: '',
  role: '',
  checked: false
})

// WEB-01：401 时由 api 层通知本模块清空认证缓存并递增代次
setSessionInvalidateHandler(() => {
  authStore.set({ username: '', role: '', checked: true })
})

export async function fetchMe(): Promise<void> {
  const gen = sessionGeneration()
  try {
    const data: any = await api.get('/auth/me')
    // WEB-01：慢 me 响应在请求期间发生退出/401（代次已变）时不得写回旧身份
    if (gen !== sessionGeneration()) return
    authStore.set({ username: data?.username || '', role: data?.role || '' })
  } catch {
    if (gen !== sessionGeneration()) return
    authStore.set({ username: '', role: '' })
  }
  if (gen === sessionGeneration()) authStore.set({ checked: true })
}

export async function login(username: string, password: string, code = '', captcha?: { id: string; code: string }): Promise<void> {
  const result: any = await api.post('/auth/login', {
    username,
    password,
    code,
    captcha_id: captcha?.id,
    captcha_code: captcha?.code
  })
  if (result && typeof result === 'object' && result.need_2fa) {
    const error: any = new Error('need_2fa')
    error.need_2fa = true
    throw error
  }
  await fetchMe()
}

export async function logout(): Promise<void> {
  try {
    await api.post('/auth/logout')
  } catch {
    /* ignore */
  }
  // WEB-01：退出同样走集中失效（清空缓存 + 递增代次，迟到响应不再写回）
  invalidateSession()
}
