import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock } = vi.hoisted(() => ({ apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() } }))
vi.mock('../../src/api', () => ({ default: apiMock }))
vi.mock('../../src/feedback', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }))
vi.mock('../../src/app/page', () => ({ usePage: () => ({ route: { query: {} }, replaceQuery: vi.fn(), navigate: vi.fn() }) }))

import { useWebsiteModel, type Site } from '../../src/pages/Website/useWebsiteModel'

const site = (id: number, name: string): Site => ({ id, name, type: 'static', domains: `${name}.test`, root: `/www/${name}`, locations: '[]', access_mode: 'none' })
const deferred = <T,>() => { let resolve!: (value: T) => void; const promise = new Promise<T>((done) => { resolve = done }); return { promise, resolve } }

beforeEach(() => {
  // WEB-15：证书回绑前会重取 /sites 当前配置——mock 提供站点 1（值与编辑快照一致）
  apiMock.get.mockReset().mockImplementation(async (url: string) => url === '/cdn/status'
    ? { valid: true, configured: true }
    : url === '/sites' ? [{ site: site(1, 'alpha'), conf_exists: true }] : [])
  apiMock.post.mockReset().mockResolvedValue({})
  apiMock.put.mockReset().mockResolvedValue({})
  apiMock.delete.mockReset().mockResolvedValue({})
})

async function mounted() {
  const hook = renderHook(() => useWebsiteModel())
  await waitFor(() => expect(apiMock.get).toHaveBeenCalledWith('/sites'))
  return hook
}

describe('Website M20', () => {
  it('freezes A save/DNS/certificate context and cannot close or overwrite B', async () => {
    const firstSave = deferred<any>(), dns = deferred<any>(), issue = deferred<any>(), saveB = deferred<any>()
    let bindingCalls = 0
    // WEB-15：模拟真实落库——PUT /sites/1 更新站点当前状态，签发回绑重取 GET /sites
    // 时读到最新值（此处站点未被二次修改，应与第一次保存的快照一致）。
    let siteState: any = { ...site(1, 'alpha') }
    apiMock.put.mockImplementation((url: string, body: any) => {
      if (url === '/sites/2') return saveB.promise
      if (url === '/sites/1') {
        siteState = { ...siteState, ...body } // 每次 PUT 都落库（含第一次保存）
        if (++bindingCalls === 1) return firstSave.promise
      }
      return Promise.resolve({})
    })
    apiMock.get.mockImplementation(async (url: string) => url === '/cdn/status'
      ? { valid: true, configured: true }
      : url === '/sites' ? [{ site: siteState, conf_exists: true }] : [])
    apiMock.post.mockImplementation((url: string) => url === '/dns/resolve-site' ? dns.promise : url === '/certs/issue-account' ? issue.promise : Promise.resolve({ items: [] }))
    const { result } = await mounted()
    act(() => result.current.openEdit(site(1, 'alpha')))
    act(() => {
      result.current.updateForm('access_mode', 'direct')
      result.current.updateForm('dns_account_id', 7)
      result.current.updateForm('ssl_cert', '__auto__')
      result.current.updateForm('extra', [{ prefix: '/a', target: '/alpha' }])
      result.current.setCertEmail('a@example.test')
    })
    let savingA!: Promise<void>
    act(() => { savingA = result.current.save() })
    act(() => result.current.openEdit(site(2, 'beta')))
    act(() => {
      result.current.updateForm('extra', [{ prefix: '/b', target: '/beta' }])
      result.current.setCertEmail('b@example.test')
    })
    let savingB!: Promise<void>
    act(() => { savingB = result.current.save() })
    await act(async () => { firstSave.resolve({}) })
    await waitFor(() => expect(apiMock.post).toHaveBeenCalledWith('/dns/resolve-site', { site_id: 1, dns_account_id: 7 }))
    await act(async () => { dns.resolve([{ domain: 'alpha.test', status: 'success', value: '192.0.2.1', action: 'create' }]) })
    await waitFor(() => expect(apiMock.post).toHaveBeenCalledWith('/certs/issue-account', { domains: ['alpha.test'], email: 'a@example.test', dns_account_id: 7 }, { timeout: 360000 }))
    await act(async () => { issue.resolve({ dir: '/certs/alpha.test' }); await savingA })
    const binding = apiMock.put.mock.calls.filter(([url]) => url === '/sites/1').at(-1)
    expect(binding?.[1]).toEqual(expect.objectContaining({ name: 'alpha', domains: 'alpha.test', root: '/www/alpha', dns_account_id: 7, locations: '[{"prefix":"/a","target":"/alpha"}]', ssl_cert: '/certs/alpha.test/fullchain.pem' }))
    expect(result.current.form.name).toBe('beta')
    expect(result.current.dlg).toBe(true)
    expect(result.current.saving).toBe(true)
    expect(result.current.arCert).toBeNull()
    expect(result.current.arDlg).toBe(false)
    await act(async () => { saveB.resolve({}); await savingB })
  })

  it('captures CDN settings before the first await', async () => {
    const first = deferred<any>()
    apiMock.put.mockReturnValueOnce(first.promise)
    apiMock.post.mockResolvedValue({ items: [] })
    const { result } = await mounted()
    act(() => result.current.openEdit(site(1, 'alpha')))
    act(() => {
      result.current.updateForm('access_mode', 'cdn')
      result.current.updateForm('dns_account_id', 7)
      result.current.setCDNCfg({ package_id: 8, origin_addr: '192.0.2.1', origin_protocol: 'https', force_https: true, dns_account_id: 0 })
    })
    let saving!: Promise<void>
    act(() => { saving = result.current.save() })
    act(() => {
      result.current.openEdit(site(2, 'beta'))
      result.current.setCDNCfg({ package_id: 9, origin_addr: '192.0.2.2', origin_protocol: 'http', force_https: false, dns_account_id: 99 })
    })
    await act(async () => { first.resolve({}); await saving })
    expect(apiMock.post).toHaveBeenCalledWith('/cdn/sites/1', { package_id: 8, origin_addr: '192.0.2.1', origin_protocol: 'https', force_https: true, dns_account_id: 7 })
    expect(result.current.cdnCfg).toEqual(expect.objectContaining({ package_id: 9, origin_addr: '192.0.2.2', dns_account_id: 99 }))
    expect(result.current.dlg).toBe(true)
  })

  it('reports signing failure without a certificate-binding PUT', async () => {
    apiMock.post.mockImplementation(async (url: string) => { if (url === '/certs/issue-account') throw new Error('issuance failed'); return [] })
    const { result } = await mounted()
    act(() => result.current.openEdit(site(1, 'alpha')))
    act(() => { result.current.updateForm('ssl_cert', '__auto__'); result.current.updateForm('dns_account_id', 7) })
    await act(async () => { await result.current.save() })
    expect(apiMock.put.mock.calls.filter(([url]) => url === '/sites/1')).toHaveLength(1)
    expect(result.current.arCert?.ok).toBe(false)
    expect(result.current.arCert?.text).toContain('issuance failed')
    expect(result.current.saving).toBe(false)
  })
})
