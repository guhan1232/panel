import api from '../../api'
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

export async function fetchMe(): Promise<void> {
  try {
    const data: any = await api.get('/auth/me')
    authStore.set({ username: data?.username || '', role: data?.role || '' })
  } catch {
    authStore.set({ username: '', role: '' })
  }
  authStore.set({ checked: true })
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
  authStore.set({ username: '', role: '' })
}
