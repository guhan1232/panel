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
    expect(apiMock.post).not.toHaveBeenCalled()
  })

  it('enters the 2FA step when the API requests a code', async () => {
    apiMock.post.mockResolvedValueOnce({ need_2fa: true })
    const { wrapper } = pageWrapper()
    const { result } = renderHook(() => useLoginModel(), { wrapper })

    act(() => {
      result.current.updateField('username', 'admin')
      result.current.updateField('password', 'secret')
    })
    await act(async () => result.current.submit())

    expect(result.current.need2fa).toBe(true)
    expect(result.current.alertMsg?.tone).toBe('info')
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
