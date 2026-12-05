import { StrictMode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock } = vi.hoisted(() => ({ apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() } }))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({
  toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() },
  confirmBox: vi.fn(),
  promptBox: vi.fn()
}))

import { useDashboardModel } from '../../src/pages/Dashboard/useDashboardModel'
import { isIPStr, useCertsModel } from '../../src/pages/Certs/useCertsModel'
import { isFinal, parseDomains, statusTone } from '../../src/components/certs/usePaidCertModel'

beforeEach(() => {
  apiMock.get.mockReset().mockResolvedValue([])
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
})

afterEach(() => vi.useRealTimers())

describe('S3 models', () => {
  it('keeps Dashboard polling to one timer under StrictMode and stops it on unmount', async () => {
    vi.useFakeTimers()
    apiMock.get.mockImplementation(async (url: string) => url === '/nodes' ? [] : { current: { cpu: 10 }, host: {}, disks: [], procs: [], history: [] })
    const { result, unmount } = renderHook(() => useDashboardModel(), { wrapper: StrictMode })
    await act(async () => { await vi.advanceTimersByTimeAsync(0) })
    expect(result.current.loaded).toBe(true)
    const before = apiMock.get.mock.calls.filter(([url]) => url === '/dashboard/summary').length
    await act(async () => { await vi.advanceTimersByTimeAsync(3000) })
    expect(apiMock.get.mock.calls.filter(([url]) => url === '/dashboard/summary')).toHaveLength(before + 1)
    unmount()
    const afterUnmount = apiMock.get.mock.calls.length
    await act(async () => { await vi.advanceTimersByTimeAsync(30000) })
    expect(apiMock.get).toHaveBeenCalledTimes(afterUnmount)
  })

  it('forces IP certificates to Let’s Encrypt and an IP-compatible challenge', async () => {
    expect(isIPStr('256.1.1.1')).toBe(false)
    expect(isIPStr('1.2.3.4')).toBe(true)
    expect(isIPStr('2001:db8::1')).toBe(true)
    apiMock.get.mockImplementation(async (url: string) => url === '/certs/cas' ? [{ id: 'letsencrypt', name: "Let's Encrypt", has_staging: true }, { id: 'zerossl', name: 'ZeroSSL', has_staging: true }] : [])
    const { result } = renderHook(() => useCertsModel())
    act(() => result.current.openIssue())
    await waitFor(() => expect(apiMock.get).toHaveBeenCalledWith('/certs/cas'))
    act(() => {
      result.current.updateIssue('ca', 'zerossl')
      result.current.updateIssue('challenge', 'dns01')
      result.current.updateIssue('domains', '1.2.3.4')
    })
    await waitFor(() => {
      expect(result.current.issue.ca).toBe('letsencrypt')
      expect(result.current.issue.challenge).toBe('http01')
      expect(result.current.isIPCert).toBe(true)
    })
  })

  it('parses paid order domains and classifies final statuses', () => {
    expect(parseDomains({ domains: '["example.com","*.example.com"]' })).toEqual(['example.com', '*.example.com'])
    expect(parseDomains({ domains: 'invalid' })).toEqual([])
    expect(statusTone('issued')).toBe('ok')
    expect(statusTone('pending_validation')).toBe('warn')
    expect(statusTone('cancelled')).toBe('danger')
    expect(isFinal('issued')).toBe(true)
    expect(isFinal('validating')).toBe(false)
  })
})
