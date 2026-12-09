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

import { useCertsModel } from '../../src/pages/Certs/useCertsModel'

// 初始加载在 window.setTimeout(0) 中触发，需 fake timers 显式推进（同 paidcert-model.test.tsx 模式）
const flush = () => act(async () => { await vi.advanceTimersByTimeAsync(0) })

// 挂载与打开抽屉的接口默认返回
const defaultGet = (url: string) => {
  if (url === '/certs') return []
  if (url === '/certs/cas') return [{ id: 'letsencrypt', name: "Let's Encrypt", has_staging: true }]
  if (url === '/certs/dns-providers') return [{ id: 'alidns', name: '阿里云 DNS', fields: [{ key: 'api_key', label: 'API Key', required: true }] }]
  if (url === '/dns/accounts') return [{ id: 3, name: '华为云主账户', provider: 'huaweicloud' }]
  if (url === '/dns/providers') return [{ id: 'huaweicloud', name: '华为云 DNS' }]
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

const openDrawer = async () => {
  const { result } = renderHook(() => useCertsModel())
  await flush()
  act(() => { result.current.openIssue() })
  await flush()
  return result
}

describe('DNS-01 凭据来源（引用「域名解析」账户 vs 手动填写）', () => {
  it('打开抽屉加载域名解析账户与服务商映射', async () => {
    const result = await openDrawer()
    expect(result.current.dnsAccounts).toEqual([{ id: 3, name: '华为云主账户', provider: 'huaweicloud' }])
    expect(result.current.options.dnsAccounts).toEqual([{ value: '3', label: '华为云主账户（华为云 DNS）' }])
  })

  it('账户模式：payload 带 dns_account_id，不发明文凭据', async () => {
    const result = await openDrawer()
    act(() => {
      result.current.updateIssue('domains', 'example.com')
      result.current.updateIssue('email', 'a@b.example.com')
      result.current.updateIssue('challenge', 'dns01')
      result.current.updateIssue('dns_account_id', '3')
    })
    await act(async () => { await result.current.doIssue() })
    const calls = apiMock.post.mock.calls.filter(([url]) => url === '/certs/issue')
    expect(calls.length).toBe(1)
    const payload = calls[0][1]
    expect(payload.dns_account_id).toBe(3)
    expect(payload.dns_provider).toBeUndefined()
    expect(payload.dns_fields).toBeUndefined()
    expect(feedbackMock.toast.success).toHaveBeenCalled()
  })

  it('手动模式：payload 带 dns_provider/dns_fields，不发 dns_account_id', async () => {
    const result = await openDrawer()
    act(() => {
      result.current.updateIssue('domains', 'example.com')
      result.current.updateIssue('email', 'a@b.example.com')
      result.current.updateIssue('challenge', 'dns01')
      result.current.updateIssue('dns_mode', 'manual')
      result.current.updateIssue('dns_provider', 'huaweicloud')
      result.current.updateDNSField('access_key', 'AK')
    })
    await act(async () => { await result.current.doIssue() })
    const payload = apiMock.post.mock.calls.filter(([url]) => url === '/certs/issue')[0][1]
    expect(payload.dns_provider).toBe('huaweicloud')
    expect(payload.dns_fields).toEqual({ access_key: 'AK' })
    expect(payload.dns_account_id).toBeUndefined()
  })

  it('账户模式未选账户被拦截（不发请求）', async () => {
    const result = await openDrawer()
    act(() => {
      result.current.updateIssue('domains', 'example.com')
      result.current.updateIssue('email', 'a@b.example.com')
      result.current.updateIssue('challenge', 'dns01')
    })
    await act(async () => { await result.current.doIssue() })
    expect(feedbackMock.toast.warning).toHaveBeenCalled()
    expect(apiMock.post.mock.calls.filter(([url]) => url === '/certs/issue').length).toBe(0)
  })

  it('非 DNS 挑战不带任何 DNS 字段（WEB-11）', async () => {
    const result = await openDrawer()
    act(() => {
      result.current.updateIssue('domains', 'example.com')
      result.current.updateIssue('email', 'a@b.example.com')
    })
    await act(async () => { await result.current.doIssue() })
    const payload = apiMock.post.mock.calls.filter(([url]) => url === '/certs/issue')[0][1]
    expect(payload.challenge).toBe('http01')
    expect(payload.dns_account_id).toBeUndefined()
    expect(payload.dns_provider).toBeUndefined()
    expect(payload.dns_fields).toBeUndefined()
  })
})
describe('部署弹窗目标网站列表（按域名匹配命中）', () => {
  it('解包 entry.site 后只列出证书 SAN 覆盖的站点并默认命中第一个', async () => {
    apiMock.get.mockImplementation((url: string) => {
      // /sites 实际返回 [{site, conf_exists}] 包装结构；此前直接当站点数组用，
      // name/domains/id 全为 undefined——下拉显示 "undefined (undefined)" 且 site_id 传 NaN
      if (url === '/sites') return [
        { site: { id: 7, name: 'mc 站', domains: 'minecraft.hanyuxin.cn' }, conf_exists: true },
        { site: { id: 9, name: '别的站', domains: 'other.com' }, conf_exists: true }
      ]
      return defaultGet(url)
    })
    const { result } = renderHook(() => useCertsModel())
    await flush()
    // 证书 domains SAN 全集含 *.hanyuxin.cn：覆盖单层子域 minecraft.hanyuxin.cn，
    // 不覆盖 other.com（异域）——只列匹配站点并默认选中（按域名匹配命中）
    await act(async () => {
      await result.current.openDeploy({ domain: 'hanyuxin.cn', domains: ['hanyuxin.cn', '*.hanyuxin.cn'], days_left: 89, source: 'acme' })
    })
    expect(result.current.options.sites).toEqual([{ value: '7', label: 'mc 站（minecraft.hanyuxin.cn）' }])
    expect(result.current.deploySite).toBe('7')
  })

  it('无匹配站点时列表为空（弹窗展示告警提示）', async () => {
    apiMock.get.mockImplementation((url: string) => {
      if (url === '/sites') return [{ site: { id: 9, name: '别的站', domains: 'other.com' }, conf_exists: true }]
      return defaultGet(url)
    })
    const { result } = renderHook(() => useCertsModel())
    await flush()
    await act(async () => {
      await result.current.openDeploy({ domain: 'hanyuxin.cn', domains: ['hanyuxin.cn'], days_left: 89, source: 'acme' })
    })
    expect(result.current.options.sites).toEqual([])
    expect(result.current.deploySite).toBe('')
  })

  it('doDeploy 携带 force_https 与证书域名', async () => {
    apiMock.get.mockImplementation((url: string) => {
      if (url === '/sites') return [{ site: { id: 7, name: 'mc 站', domains: 'minecraft.hanyuxin.cn' }, conf_exists: true }]
      return defaultGet(url)
    })
    const { result } = renderHook(() => useCertsModel())
    await flush()
    await act(async () => {
      await result.current.openDeploy({ domain: 'hanyuxin.cn', domains: ['hanyuxin.cn', '*.hanyuxin.cn'], days_left: 89, source: 'acme' })
    })
    await act(async () => { await result.current.doDeploy() })
    const call = apiMock.post.mock.calls.filter(([url]) => url === '/sites/apply-cert')[0]
    expect(call[1]).toEqual({ site_id: 7, cert_domain: 'hanyuxin.cn', force_https: true })
    expect(feedbackMock.toast.success).toHaveBeenCalled()
  })
})