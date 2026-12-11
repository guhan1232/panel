import { act, renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const { apiMock } = vi.hoisted(() => ({ apiMock: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() } }))
vi.mock('../../src/api', () => ({ default: apiMock }))
import { confirmBox, toast } from '../../src/feedback'
vi.mock('../../src/feedback', () => ({ toast: { success: vi.fn(), warning: vi.fn(), error: vi.fn(), info: vi.fn() }, confirmBox: vi.fn(), promptBox: vi.fn() }))
vi.mock('../../src/app/page', () => ({ usePage: () => ({ route: { query: {} }, replaceQuery: vi.fn(), navigate: vi.fn() }) }))

import { useWebsiteModel, type Site } from '../../src/pages/Website/useWebsiteModel'

const site = (id: number, name: string): Site => ({ id, name, type: 'static', domains: `${name}.test`, root: `/www/${name}`, locations: '[]', access_mode: 'none' })
const deferred = <T,>() => { let resolve!: (value: T) => void; const promise = new Promise<T>((done) => { resolve = done }); return { promise, resolve } }

// 2026-12-10 实测 GET /api/me/packages 原始结构（精简）：两份三网BGP购买记录的
// package_id 同为 5（一份购买 #28、一份分配 #43），另有已下架产品的国内/亚太记录
// 与过期、缺 package_id 的异常样本。
const packages = [
  { id: 19, package_id: 1, package_name: '国内套餐', traffic_remain_gb: -1, expires_at: '2027-07-13T15:00:28.024Z' },
  { id: 24, package_id: 3, package_name: '亚太套餐', traffic_remain_gb: -1, expires_at: '2027-07-29T11:09:50.881Z' },
  { id: 28, package_id: 5, package_name: '三网BGP套餐', traffic_remain_gb: 10000, expires_at: '2027-09-04T13:59:54.411Z' },
  { id: 43, package_id: 5, package_name: '三网BGP套餐', traffic_remain_gb: 10000, expires_at: '2036-12-03T18:30:57.948Z' },
  { id: 77, package_id: 9, package_name: '已过期套餐', traffic_remain_gb: 5, expires_at: '2026-01-01T00:00:00.000Z' },
  { id: 88, package_id: null, package_name: '缺产品ID', traffic_remain_gb: 5, expires_at: '2027-01-01T00:00:00.000Z' }
]
const withPackages = (mock = apiMock.get) => mock.mockImplementation(async (url: string) => url === '/cdn/status'
  ? { valid: true, configured: true, packages }
  : url === '/sites' ? [{ site: site(1, 'alpha'), conf_exists: true }] : [])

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
      result.current.setCDNCfg({ package_id: 8, sold_package_id: 88, origin_addr: '192.0.2.1', origin_protocol: 'https', force_https: true, dns_account_id: 0 })
    })
    let saving!: Promise<void>
    act(() => { saving = result.current.save() })
    act(() => {
      result.current.openEdit(site(2, 'beta'))
      result.current.setCDNCfg({ package_id: 9, sold_package_id: null, origin_addr: '192.0.2.2', origin_protocol: 'http', force_https: false, dns_account_id: 99 })
    })
    await act(async () => { first.resolve({}); await saving })
    expect(apiMock.post).toHaveBeenCalledWith('/cdn/sites/1', { package_id: 8, sold_package_id: 88, origin_addr: '192.0.2.1', origin_protocol: 'https', force_https: true, dns_account_id: 7 })
    expect(result.current.cdnCfg).toEqual(expect.objectContaining({ package_id: 9, sold_package_id: null, origin_addr: '192.0.2.2', dns_account_id: 99 }))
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

  // 日志弹窗：viewLog 记录站点上下文；downloadLog 按 id+type 打开导出接口；
  // refreshLog 用当前上下文重新拉取（不重置站点/类型）。
  it('views, refreshes and downloads site logs with recorded context', async () => {
    const open = vi.fn()
    vi.stubGlobal('open', open)
    try {
      apiMock.get.mockImplementation(async (url: string) => url === '/cdn/status'
        ? { valid: true, configured: true }
        : url === '/sites' ? [{ site: site(1, 'alpha'), conf_exists: true }]
        : url === '/sites/5/log' ? { content: 'log line' } : [])
      const { result } = await mounted()
      act(() => result.current.viewLog(site(5, 'kfs'), 'access'))
      expect(result.current.logDlg).toBe(true)
      expect(result.current.logSite).toBe('kfs')
      expect(result.current.logType).toBe('access')
      // waitFor 状态落地而非「API 已调用」——后者在响应 resolve 前即通过，存在竞态
      await waitFor(() => expect(result.current.logContent).toBe('log line'))
      expect(apiMock.get).toHaveBeenLastCalledWith('/sites/5/log', { params: { type: 'access', lines: 300 } })
      expect(result.current.logLoading).toBe(false)
      act(() => result.current.downloadLog())
      expect(open).toHaveBeenCalledWith('/api/sites/5/log/download?type=access')
      // 切错误日志：下载 URL 的 type 同步变化
      act(() => result.current.viewLog(site(5, 'kfs'), 'error'))
      await waitFor(() => expect(result.current.logContent).toBe('log line'))
      expect(apiMock.get).toHaveBeenLastCalledWith('/sites/5/log', { params: { type: 'error', lines: 300 } })
      act(() => result.current.downloadLog())
      expect(open).toHaveBeenLastCalledWith('/api/sites/5/log/download?type=error')
      // 刷新：按当前上下文（站点 5 / error）重拉——先证明确有新调用（参数与上次
      // viewLog 完全相同，lastCalledWith 无法区分），再等状态落地
      const callsBeforeRefresh = apiMock.get.mock.calls.length
      act(() => result.current.refreshLog())
      await waitFor(() => expect(apiMock.get.mock.calls.length).toBeGreaterThan(callsBeforeRefresh))
      await waitFor(() => expect(result.current.logContent).toBe('log line'))
      expect(apiMock.get).toHaveBeenLastCalledWith('/sites/5/log', { params: { type: 'error', lines: 300 } })
    } finally { vi.unstubAllGlobals() }
  })

  // 下载在尚未成功加载日志（logSiteId=0）时不触发无效请求
  it('does not open download without a loaded site', async () => {
    const open = vi.fn()
    vi.stubGlobal('open', open)
    try {
      const { result } = await mounted()
      act(() => result.current.downloadLog())
      expect(open).not.toHaveBeenCalled()
    } finally { vi.unstubAllGlobals() }
  })

  // 2026-12-10 报障回归：同一套餐多份购买记录不再按 package_id 合并吞并——旧逻辑
  // 把两份三网BGP（package_id 同为 5）合并成一项，用户误以为上游只有一份套餐。
  it('keeps every purchased package record instead of merging by package_id', async () => {
    withPackages()
    const { result } = await mounted()
    await waitFor(() => expect(result.current.cdnPackages).toHaveLength(4))
    // 两份三网BGP（package_id 同为 5）都保留；label 带 #记录id 供与上游控制台对照
    const bgp = result.current.cdnPackages.filter((item: any) => item.package_id === 5)
    expect(bgp.map((item: any) => item.id)).toEqual([28, 43])
    expect(result.current.pkgLabel(bgp[0])).toBe('三网BGP套餐（剩 10000GB，至 2027-09-04，#28）')
    // 下拉 value 用记录唯一 id（两份 package_id 相同不能重复）；过期 / 缺 package_id 剔除
    expect(result.current.pkgOptionValue(bgp[1])).toBe('43')
    expect(result.current.cdnPackages.some((item: any) => item.id === 77)).toBe(false)
    expect(result.current.cdnPackages.some((item: any) => item.id === 88)).toBe(false)
  })

  // 选中记录写回双字段（package_id=产品 id + sold_package_id=购买记录 id）并按记录回显选中
  it('maps the selected record to both ids and echoes it back', async () => {
    withPackages()
    const { result } = await mounted()
    await waitFor(() => expect(result.current.cdnPackages).toHaveLength(4))
    act(() => result.current.setCDNPackage('43'))
    expect(result.current.cdnCfg.package_id).toBe(5)
    expect(result.current.cdnCfg.sold_package_id).toBe(43)
    expect(result.current.cdnPackageValue).toBe('43') // 回显优先按已选购买记录精确匹配
    act(() => result.current.setCDNPackage(''))
    expect(result.current.cdnCfg.package_id).toBeNull()
    expect(result.current.cdnCfg.sold_package_id).toBeNull()
    expect(result.current.cdnPackageValue).toBe('')
  })

  // 反测绘与蜜罐：状态加载、部署（幂等重写 conf）调用参数、移除/全局卸载需确认
  it('loads antimap status and deploys/removes/uninstalls with confirmation', async () => {
    apiMock.get.mockImplementation(async (url: string) => url === '/cdn/status'
      ? { valid: true, configured: true }
      : url === '/sites' ? [{ site: site(1, 'alpha'), conf_exists: true }]
      : url === '/sites/antimap/status' ? { installed: true, sites: [{ id: 1, name: 'alpha', type: 'static', antimap: false }] } : [])
    const { result } = await mounted()
    act(() => result.current.openAntimap())
    expect(result.current.antimapDlg).toBe(true)
    // waitFor 状态落地（弹窗打开与状态加载异步）
    await waitFor(() => expect(result.current.antimapInstalled).toBe(true))
    await waitFor(() => expect(result.current.antimapSites).toEqual([{ id: 1, name: 'alpha', type: 'static', antimap: false }]))
    // 部署：POST 带超时参数，随后刷新状态
    await act(async () => { await result.current.antimapDeploy({ id: 1, name: 'alpha', type: 'static', antimap: false }) })
    expect(apiMock.post).toHaveBeenCalledWith('/sites/1/antimap/deploy', {}, { timeout: 120000 })
    expect(result.current.antimapActing).toBe('')
    // 移除需确认：取消时不发请求
    vi.mocked(confirmBox).mockRejectedValueOnce(new Error('cancel'))
    await act(async () => { await result.current.antimapRemove({ id: 1, name: 'alpha', type: 'static', antimap: true }) })
    expect(apiMock.post.mock.calls.filter(([url]) => url === '/sites/1/antimap/remove')).toHaveLength(0)
    // 确认后移除
    vi.mocked(confirmBox).mockResolvedValueOnce(undefined as never)
    await act(async () => { await result.current.antimapRemove({ id: 1, name: 'alpha', type: 'static', antimap: true }) })
    expect(apiMock.post).toHaveBeenCalledWith('/sites/1/antimap/remove', {}, { timeout: 120000 })
    // 全局卸载需确认（确认后调用）
    vi.mocked(confirmBox).mockResolvedValueOnce(undefined as never)
    await act(async () => { await result.current.antimapUninstall() })
    expect(apiMock.post).toHaveBeenCalledWith('/sites/antimap/uninstall', {}, { timeout: 180000 })
  })
})
