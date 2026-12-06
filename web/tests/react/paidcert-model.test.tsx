import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock, feedbackMock } = vi.hoisted(() => ({
  apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  feedbackMock: {
    toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() },
    confirmBox: vi.fn(),
    promptBox: vi.fn()
  }
}))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => feedbackMock)

import { fmtSyncedAt, PRICE_MARKUP, salePriceOf, usePaidCertModel } from '../../src/components/certs/usePaidCertModel'

// 初始加载在 window.setTimeout(0) 中触发，需 fake timers 显式推进（同 mcserver.test.tsx 模式）
const flush = () => act(async () => { await vi.advanceTimersByTimeAsync(0) })

const product = (id: number, price?: string) => ({ id, name: `产品${id}`, brand: 'Sectigo', audit_type: 'DV', ...(price ? { price } : {}) })

// 初始加载的四个接口默认返回
const defaultGet = (url: string) => {
  if (url === '/paidcert/orders') return []
  if (url === '/paidcert/balance') return { balance: '100' }
  if (url === '/paidcert/invite/status') return { eligible: false }
  if (url === '/paidcert/pricing') return { list: [], synced_at: '', markup: PRICE_MARKUP }
  return []
}

beforeEach(() => {
  vi.useFakeTimers()
  apiMock.get.mockReset().mockImplementation(defaultGet)
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
  Object.values(feedbackMock.toast).forEach((fn) => fn.mockReset())
})

afterEach(() => {
  vi.useRealTimers()
})

describe('售价计算（官方价 + 服务费 10 元）', () => {
  it('salePriceOf：官方价加价 10 元', () => {
    expect(salePriceOf('30')).toBe('40')
    expect(salePriceOf('30.00')).toBe('40')
    expect(salePriceOf('12.5')).toBe('22.5')
    expect(salePriceOf(99.99)).toBe('109.99')
    expect(salePriceOf('0')).toBe(String(PRICE_MARKUP))
  })
  it('salePriceOf：非法输入返回空串', () => {
    expect(salePriceOf('')).toBe('')
    expect(salePriceOf('abc')).toBe('')
    expect(salePriceOf(null)).toBe('')
    expect(salePriceOf('-1')).toBe('')
  })
  it('fmtSyncedAt：空值显示从未同步', () => {
    expect(fmtSyncedAt('')).toBe('从未同步')
    expect(fmtSyncedAt('2026-12-07T00:30:00Z')).toContain('同步于 2026-12-07')
  })
})

describe('邀请码兑换与购买拦截', () => {
  it('未兑换邀请码时提交订单被拦截（不发下单请求）', async () => {
    const { result } = renderHook(() => usePaidCertModel())
    await flush()
    act(() => { result.current.startOrder(product(1, '30')) })
    act(() => { result.current.setDomainsInput('example.com') })
    await act(async () => { await result.current.submitOrder() })
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
    const orderCalls = apiMock.post.mock.calls.filter(([url]) => url === '/paidcert/orders')
    expect(orderCalls.length).toBe(0)
  })

  it('兑换成功后资格更新并可正常下单', async () => {
    apiMock.get.mockImplementation((url: string) => {
      if (url === '/paidcert/invite/status') return { eligible: true, code: 'ABCDEF1234567890' }
      return defaultGet(url)
    })
    apiMock.post.mockResolvedValue({ order: { order_id: 'PC100' } })
    const { result } = renderHook(() => usePaidCertModel())
    await flush()
    expect(result.current.inviteStatus?.eligible).toBe(true)

    act(() => { result.current.startOrder(product(1, '30')) })
    act(() => { result.current.setDomainsInput('example.com') })
    await act(async () => { await result.current.submitOrder() })
    const orderCalls = apiMock.post.mock.calls.filter(([url]) => url === '/paidcert/orders')
    expect(orderCalls.length).toBe(1)
    expect(feedbackMock.toast.success).toHaveBeenCalled()
  })

  it('redeemInvite 调用兑换接口并归一化输入', async () => {
    apiMock.post.mockResolvedValue({ eligible: true, code: 'ABCD1234EFGH5678', already: false })
    const { result } = renderHook(() => usePaidCertModel())
    await flush()
    act(() => { result.current.updateInviteInput(' abcd-1234-efgh-5678 ') })
    await act(async () => { await result.current.redeemInvite() })
    expect(apiMock.post).toHaveBeenCalledWith('/paidcert/invite/redeem', { code: 'abcd-1234-efgh-5678' })
    expect(result.current.inviteStatus?.eligible).toBe(true)
    expect(result.current.inviteDlg).toBe(false)
  })

  it('空邀请码提示且不发请求', async () => {
    const { result } = renderHook(() => usePaidCertModel())
    await flush()
    await act(async () => { await result.current.redeemInvite() })
    expect(apiMock.post).not.toHaveBeenCalled()
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
  })
})

describe('官方价格表与售价展示', () => {
  it('价格表优先，无表时按上游价兜底计算', async () => {
    apiMock.get.mockImplementation((url: string) => {
      if (url === '/paidcert/pricing') {
        return { list: [{ product_id: 1, official_price: '30', sale_price: '40' }], synced_at: '2026-12-07T00:00:00Z' }
      }
      return defaultGet(url)
    })
    const { result } = renderHook(() => usePaidCertModel())
    await flush()
    expect(result.current.salePriceFor(product(1, '30'))).toBe('40') // 价格表售价
    expect(result.current.salePriceFor(product(2, '12.5'))).toBe('22.5') // 兜底：12.5 + 10
    expect(result.current.officialPriceFor(product(1, '30'))).toBe('30')
  })

  it('syncPricing 调用同步接口并刷新', async () => {
    apiMock.post.mockResolvedValue({ synced: 2, synced_at: '2026-12-07T01:00:00Z' })
    const { result } = renderHook(() => usePaidCertModel())
    await flush()
    await act(async () => { await result.current.syncPricing() })
    expect(apiMock.post).toHaveBeenCalledWith('/paidcert/pricing/sync')
    expect(feedbackMock.toast.success).toHaveBeenCalled()
  })

  it('询价结果按「售价 = 官方价 + 服务费」口径摘要', async () => {
    const { result } = renderHook(() => usePaidCertModel())
    await flush()
    act(() => { result.current.startOrder(product(1, '30')) })
    act(() => { result.current.setDomainsInput('example.com') })
    apiMock.post.mockResolvedValue({ quote: { amount: '30' }, official_amount: '30', sale_amount: '40', markup: PRICE_MARKUP })
    await act(async () => { await result.current.doQuote() })
    expect(result.current.quoteText).toContain('¥40')
    expect(result.current.quoteText).toContain('官方价 ¥30')
    expect(result.current.quoteText).toContain('服务费 ¥10')
  })
})