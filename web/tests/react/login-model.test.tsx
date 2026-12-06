import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { PageProvider, type PageProps } from '../../src/app/page'
import { authStore } from '../../src/app/stores/auth'

const { apiMock } = vi.hoisted(() => ({
  apiMock: {
    get: vi.fn(),
    post: vi.fn()
  }
}))

vi.mock('../../src/api', () => ({ default: apiMock }))

import { useLoginModel } from '../../src/pages/Login/useLoginModel'

function pageWrapper(query: PageProps['route']['query'] = {}) {
  const navigate = vi.fn().mockResolvedValue(undefined)
  const replaceQuery = vi.fn().mockResolvedValue(undefined)
  const value: PageProps = {
    route: { path: '/login', query, params: {} },
    navigate,
    replaceQuery
  }
  const wrapper = ({ children }: { children: ReactNode }) => <PageProvider value={value}>{children}</PageProvider>
  return { wrapper, navigate, replaceQuery }
}

beforeEach(() => {
  authStore.set({ username: '', role: '', checked: false })
  apiMock.get.mockReset().mockResolvedValue([])
  apiMock.post.mockReset()
})

describe('useLoginModel', () => {
  it('validates required fields before calling the API', async () => {
    const { wrapper } = pageWrapper()
    const { result } = renderHook(() => useLoginModel(), { wrapper })

    await act(async () => result.current.submit())

    expect(result.current.fieldErr.username).toBe('请输入用户名')
    expect(result.current.fieldErr.password).toBe('请输入密码')
    expect(result.current.fieldErr.captcha).toBe('请输入图形验证码')
    expect(apiMock.post).not.toHaveBeenCalled()
  })

  it('enters the 2FA step when the API requests a code', async () => {
    apiMock.get.mockResolvedValue({ id: 'cap-1', svg: '<svg/>' })
    apiMock.post.mockResolvedValueOnce({ need_2fa: true })
    const { wrapper } = pageWrapper()
    const { result } = renderHook(() => useLoginModel(), { wrapper })

    await waitFor(() => expect(result.current.captchaId).toBe('cap-1'))
    await act(async () => {
      result.current.updateField('username', 'admin')
      result.current.updateField('password', 'secret')
      result.current.updateField('captchaCode', 'ab12')
    })
    await act(async () => result.current.submit())

    expect(result.current.need2fa).toBe(true)
    expect(result.current.alertMsg?.tone).toBe('info')
    expect(apiMock.post).toHaveBeenCalledWith('/auth/login', {
      username: 'admin',
      password: 'secret',
      code: '',
      captcha_id: 'cap-1',
      captcha_code: 'ab12'
    })
    // need_2fa 时服务端已回存验证码，前端不应换图（保留同一张供二次提交）
    expect(result.current.captchaId).toBe('cap-1')
    expect(result.current.captchaCode).toBe('ab12')
  })

  it('initializes OAuth binding and clears one-time query parameters', async () => {
    const { wrapper, replaceQuery } = pageWrapper({ oauth_bind: 'ticket', p: 'github', u: 'alice' })
    const { result } = renderHook(() => useLoginModel(), { wrapper })

    expect(result.current.oauthBindMode).toEqual({ ticket: 'ticket', provider: 'github', providerUser: 'alice' })
    await waitFor(() => expect(replaceQuery).toHaveBeenCalledWith({}))
  })

  it('starts QR login on tab change and renders the QR payload', async () => {
    apiMock.post.mockResolvedValueOnce({ key: 'qr-key', qr_text: 'qr-payload' })
    apiMock.get.mockResolvedValue({ state: 'pending' })
    const { wrapper } = pageWrapper()
    const { result } = renderHook(() => useLoginModel(), { wrapper })

    await act(async () => result.current.changeTab('qr'))

    expect(result.current.tab).toBe('qr')
    expect(result.current.qrText).toBe('qr-payload')
    expect(result.current.qrState).toBe('pending')
  })
})
