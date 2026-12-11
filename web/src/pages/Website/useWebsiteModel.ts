import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { usePage } from '../../app/page'
import { authStore } from '../../app/stores/auth'
import { useStore } from '../../app/stores/react'
import { confirmBox, toast } from '../../feedback'

export interface Site {
  id: number; name: string; type: 'static' | 'php' | 'proxy'; sub_type?: string; domains: string; root: string; php_socket?: string; upstream?: string
  locations?: string; ssl_cert?: string; ssl_key?: string; force_https?: boolean; dns_account_id?: number; access_mode?: string; enabled?: boolean; conf_exists?: boolean
  real_ip_header?: string; real_ip_from?: string
}
export interface SiteForm {
  id: number; name: string; type: Site['type']; sub_type: string; domains: string; root: string; php_socket: string; upstream: string
  extra: Array<{ prefix: string; target: string }>; ssl_cert: string; force_https: boolean; dns_account_id: number; access_mode: string
}
export interface CDNConfig { package_id: number | null; sold_package_id: number | null; origin_addr: string; origin_protocol: string; force_https: boolean; dns_account_id: number }
export interface AccessRow { domain: string; dns: string; cdn: string; ok: boolean; msg: string }
export interface CertResult { ok: boolean; text: string }
export interface AntimapSiteRow { id: number; name: string; type: string; antimap: boolean }

// 请求头（CDN 真实 IP）预设：覆盖主流 CDN 透传头，其余走「自定义…」
export const realIPPresets = ['X-Forwarded-For', 'X-Real-IP', 'CF-Connecting-IP', 'True-Client-IP']
export const REALIP_CUSTOM = '__custom__'

const AUTO_CERT = '__auto__'
const emptyForm = (): SiteForm => ({ id: 0, name: '', type: 'static', sub_type: '', domains: '', root: '', php_socket: '', upstream: '', extra: [], ssl_cert: '', force_https: false, dns_account_id: 0, access_mode: 'direct' })
const emptyCDN = (): CDNConfig => ({ package_id: null, sold_package_id: null, origin_addr: '', origin_protocol: 'follow', force_https: true, dns_account_id: 0 })
const actionNames: Record<string, string> = { create: '新建', update: '已更新', skip: '无变更', delete: '已删除', failed: '失败' }

export function siteCategory(site: Site): string {
  if (site.type === 'proxy') return 'proxy'
  if (site.type === 'php') return 'php'
  if (site.type === 'static') return 'html'
  return site.sub_type || 'other'
}
export function siteTypeLabel(site: Site): string {
  if (site.sub_type) return ({ java: 'Java', node: 'Node', go: 'Go', python: 'Python', dotnet: '.Net', other: '其他' } as Record<string, string>)[site.sub_type] || site.sub_type
  return ({ static: 'HTML', php: 'PHP', proxy: '反代' } as Record<string, string>)[site.type] || site.type
}
export function certDomains(value: string): string[] {
  const output: string[] = []
  for (const domain of value.toLowerCase().split(/[ ,;\n]+/)) {
    const trimmed = domain.trim()
    if (!trimmed || !trimmed.includes('.') || /^\d{1,3}(\.\d{1,3}){3}$/.test(trimmed) || trimmed.includes(':')) continue
    if (!output.includes(trimmed)) output.push(trimmed)
  }
  return output
}
export function buildAccessRows(kind: 'direct' | 'cdn', result: any): AccessRow[] {
  if (kind === 'direct') return (result || []).map((item: any) => ({ domain: item.domain, dns: item.status === 'success' ? `A → ${item.value}（${actionNames[item.action] || item.action}）` : `失败：${item.message || '未知错误'}`, cdn: '—', ok: item.status === 'success', msg: '' }))
  const rows: AccessRow[] = []
  for (const item of result?.items || []) {
    const dns = (result?.dns || []).find((entry: any) => entry.domain === item.domain && entry.action !== 'delete') || (result?.dns || []).find((entry: any) => entry.domain === item.domain)
    const cdn = item.action === 'failed' ? `开通失败：${item.error}` : item.action === 'created' ? `已开通 → ${item.cname}` : item.action === 'exists' ? '已开通（此前已建）' : '—'
    const dnsText = !dns ? '未执行（未选 DNS 账户，需手动配置 CNAME）' : dns.status === 'success' ? `CNAME → ${dns.value}（${actionNames[dns.action] || dns.action}）` : `失败：${dns.message || '未知错误'}`
    rows.push({ domain: item.domain, dns: dnsText, cdn, ok: item.action !== 'failed' && (!dns || dns.status === 'success'), msg: (item.warnings || []).join('；') })
  }
  return rows
}
function phpSocketOf(runtime: any): string {
  if (runtime.binary === 'php-fpm') return '/run/php-fpm/www.sock'
  return runtime.binary ? `/run/php/${runtime.binary}.sock` : `/run/php/php${runtime.version}-fpm.sock`
}

export function useWebsiteModel() {
  const page = usePage()
  const auth = useStore(authStore)
  const [nginx, setNginx] = useState<any>({})
  const [sites, setSites] = useState<Site[]>([])
  const [seg, setSeg] = useState('all')
  const [subFilter, setSubFilter] = useState('')
  const [certs, setCerts] = useState<Array<{ domain: string }>>([])
  const [dnsAccounts, setDNSAccounts] = useState<Array<{ id: number; name: string; provider: string }>>([])
  const [dnsProviders, setDNSProviders] = useState<Array<{ id: string; name: string }>>([])
  const [phpRt, setPhpRt] = useState<any[]>([])
  const [cdnStatus, setCDNStatus] = useState<any>({})
  const [cdnMap, setCDNMap] = useState<Record<number, any[]>>({})
  const [cdnCfg, setCDNCfg] = useState<CDNConfig>(emptyCDN)
  const [certEmail, setCertEmail] = useState(() => localStorage.getItem('wm_acme_email') || '')
  const [loading, setLoading] = useState(false)
  const [dlg, setDlg] = useState(false)
  const [saving, setSaving] = useState(false)
  const [form, setForm] = useState<SiteForm>(emptyForm)
  const [acting, setActing] = useState('')
  const [installing, setInstalling] = useState(false)
  const [importing, setImporting] = useState(false)
  const [arDlg, setArDlg] = useState(false)
  const [arRows, setArRows] = useState<AccessRow[]>([])
  const [arCert, setArCert] = useState<CertResult | null>(null)
  const editorSequence = useRef(0)
  const [logDlg, setLogDlg] = useState(false)
  const [logSite, setLogSite] = useState('')
  const [logSiteId, setLogSiteId] = useState(0)
  const [logType, setLogType] = useState('access')
  const [logContent, setLogContent] = useState('')
  const [logLoading, setLogLoading] = useState(false)
  const logSequence = useRef(0)
  const [confDlg, setConfDlg] = useState(false)
  const [confList, setConfList] = useState<any[]>([])
  const [confLoading, setConfLoading] = useState(false)
  const [confEditDlg, setConfEditDlg] = useState(false)
  const [confEditFile, setConfEditFile] = useState<any>({})
  const [confContent, setConfContent] = useState('')
  const [confSaving, setConfSaving] = useState(false)
  const confSequence = useRef(0)
  const [cdnDlg, setCdnDlg] = useState(false)
  const [cdnSite, setCdnSite] = useState<Site | null>(null)
  const [cdnBindings, setCdnBindings] = useState<any[]>([])
  const [cdnSyncAccount, setCdnSyncAccount] = useState('')
  const [cdnApplying, setCDNApplying] = useState(false)
  const [cdnRefreshing, setCDNRefreshing] = useState(false)
  const cdnSequence = useRef(0)
  const [bakDlg, setBakDlg] = useState(false)
  const [bakSite, setBakSite] = useState<Site | null>(null)
  const [siteBackups, setSiteBackups] = useState<any[]>([])
  const [bakLoading, setBakLoading] = useState(false)
  const [bakCreating, setBakCreating] = useState(false)
  const [uploadBakFile, setUploadBakFile] = useState<File | null>(null)
  const backupSequence = useRef(0)
  const [trafficDlg, setTrafficDlg] = useState(false)
  const [trafficSite, setTrafficSite] = useState('')
  const [trafficDays, setTrafficDays] = useState(14)
  const [trafficSummary, setTrafficSummary] = useState<any>({ enabled: true, today: {}, total: {}, days: [], series: [] })
  const [trafficIPs, setTrafficIPs] = useState<any[]>([])
  const [trafficTotal, setTrafficTotal] = useState(0)
  const [trafficPage, setTrafficPage] = useState(1)
  const [trafficSort, setTrafficSort] = useState('hits')
  const [trafficQ, setTrafficQ] = useState('')
  const [trafficRefreshing, setTrafficRefreshing] = useState(false)
  const trafficSequence = useRef(0)
  // 默认页面模板（新建站点占位页自定义：index.html / 404.html，空 = 内置默认）
  const [tplDlg, setTplDlg] = useState(false)
  const [tplIndexHTML, setTplIndexHTML] = useState('')
  const [tpl404HTML, setTpl404HTML] = useState('')
  const [tplSaving, setTplSaving] = useState(false)
  // 反测绘与蜜罐（404 归一 + 慢速陷阱 + canary 令牌 + 自动封禁）
  const [antimapDlg, setAntimapDlg] = useState(false)
  const [antimapInstalled, setAntimapInstalled] = useState(false)
  const [antimapSites, setAntimapSites] = useState<AntimapSiteRow[]>([])
  const [antimapLoading, setAntimapLoading] = useState(false)
  const [antimapActing, setAntimapActing] = useState('') // 'deploy-<id>' | 'remove-<id>' | 'uninstall'
  // 请求头（CDN 真实 IP，每站点独立配置）：hdrHeader ''=不启用 | 预设 | REALIP_CUSTOM
  const [hdrDlg, setHdrDlg] = useState(false)
  const [hdrSite, setHdrSite] = useState<Site | null>(null)
  const [hdrHeader, setHdrHeader] = useState('')
  const [hdrCustom, setHdrCustom] = useState('')
  const [hdrFrom, setHdrFrom] = useState('')
  const [hdrSaving, setHdrSaving] = useState(false)

  const typeFilter = subFilter || seg
  const filteredSites = typeFilter === 'all' ? sites : sites.filter((site) => siteCategory(site) === typeFilter)
  const catCounts = sites.reduce<Record<string, number>>((counts, site) => { const category = siteCategory(site); counts[category] = (counts[category] || 0) + 1; return counts }, { all: sites.length })
  const cdnTotal = Object.values(cdnMap).reduce((total, list) => total + (Array.isArray(list) ? list.length : 0), 0)
  const phpOptions = phpRt.map((runtime) => ({ value: phpSocketOf(runtime), version: String(runtime.version || '') })).sort((left, right) => {
    const a = left.version.split('.').map(Number); const b = right.version.split('.').map(Number)
    return (b[0] || 0) - (a[0] || 0) || (b[1] || 0) - (a[1] || 0)
  })
  // 每份购买记录一项，不做 package_id 合并：同一套餐存在多份购买记录时上游要求
  // 明确选择其中一份（2026-12-10 报障）。按到期合并展示会让用户误以为上游只有
  // 一份套餐。过滤已过期的记录。
  const cdnPackages: any[] = (cdnStatus.packages || []).filter((item: any) => item?.package_id && !(item.expires_at && new Date(item.expires_at) <= new Date()))
  // 下拉 value 用记录唯一 id（SelectField 的 key/id 不允许重复，两份三网BGP 的
  // package_id 相同会冲突）。上游文档（/docs/api/，2026-12-01 版）：创建/修改均支持
  // package_id（基础套餐）+ sold_package_id（本次购买记录）双字段消歧，同款多份
  // 必须明确选择；仅传产品 package_id 且候选不唯一时报「多份购买记录」。
  const pkgOptionValue = (item: any) => String(item.id ?? item.package_id)
  // 回显优先按已选购买记录（sold_package_id）精确匹配，回退按产品 id 匹配第一条
  const cdnPackageValue = cdnCfg.package_id == null ? '' : pkgOptionValue(
    (cdnCfg.sold_package_id && cdnPackages.find((item: any) => Number(item.id) === cdnCfg.sold_package_id)) ||
    cdnPackages.find((item: any) => item.package_id === cdnCfg.package_id) ||
    { package_id: cdnCfg.package_id }
  )
  const setCDNPackage = (recordValue: string) => {
    const record = cdnPackages.find((item: any) => pkgOptionValue(item) === recordValue)
    setCDNCfg((current: CDNConfig) => ({
      ...current,
      package_id: record ? Number(record.package_id) : recordValue ? Number(recordValue) : null,
      sold_package_id: record && record.id != null ? Number(record.id) : null
    }))
  }

  const loadCdnMap = async () => {
    try { const list = await api.get('/cdn/bindings') as any[]; const map: Record<number, any[]> = {}; for (const binding of list || []) (map[binding.site_id] = map[binding.site_id] || []).push(binding); setCDNMap(map) } catch { setCDNMap({}) }
  }
  const loadCdnStatus = async () => { try { setCDNStatus(await api.get('/cdn/status')) } catch { setCDNStatus({}) } }
  const load = async () => {
    setLoading(true)
    try {
      setNginx(await api.get('/sites/nginx/status'))
      const raw = await api.get('/sites') as any[]
      setSites((raw || []).map((entry) => entry?.site ? { ...entry.site, conf_exists: entry.conf_exists } : entry))
      try { setCerts(await api.get('/certs') as Array<{ domain: string }>) } catch { setCerts([]) }
      try { const runtimes = await api.get('/runtimes') as any[]; setPhpRt(runtimes.find((runtime) => runtime.key === 'php')?.installed || []) } catch { setPhpRt([]) }
      try { setDNSAccounts(await api.get('/dns/accounts') as typeof dnsAccounts) } catch { setDNSAccounts([]) }
      try { setDNSProviders(await api.get('/dns/providers') as typeof dnsProviders) } catch { setDNSProviders([]) }
      void loadCdnMap()
      void loadCdnStatus()
    } finally { setLoading(false) }
  }
  useEffect(() => { const timer = window.setTimeout(() => void load(), 0); return () => window.clearTimeout(timer)
    // 站点数据只在挂载时加载，操作后由显式 refresh/load 更新。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const beginEditor = () => { editorSequence.current++; setSaving(false); setArDlg(false); setArRows([]); setArCert(null) }
  const updateForm = <K extends keyof SiteForm>(key: K, value: SiteForm[K]) => setForm((current) => ({ ...current, [key]: value }))
  const updateExtra = (index: number, key: 'prefix' | 'target', value: string) => setForm((current) => ({ ...current, extra: current.extra.map((item, itemIndex) => itemIndex === index ? { ...item, [key]: value } : item) }))
  const openCreate = (category = 'all') => {
    beginEditor()
    const next = { ...emptyForm(), access_mode: dnsAccounts.length ? 'direct' : 'none', php_socket: phpOptions[0]?.value || '' }
    if (category === 'html') next.type = 'static'
    else if (category === 'php') next.type = 'php'
    else if (category === 'proxy') next.type = 'proxy'
    else if (category !== 'all') { next.type = 'proxy'; next.sub_type = category }
    setForm(next)
    setCDNCfg(emptyCDN())
    void loadCdnStatus()
    setDlg(true)
  }
  const openEdit = (site: Site) => {
    beginEditor()
    let extra: Array<{ prefix: string; target: string }> = []
    try { extra = site.locations ? JSON.parse(site.locations) : [] } catch { extra = [] }
    const ssl = site.ssl_cert ? site.ssl_cert.replace(/.*certs-managed\//, '').replace(/\/fullchain\.pem$/, '') : ''
    setForm({ ...emptyForm(), id: site.id, name: site.name, type: site.type, sub_type: site.sub_type || '', domains: site.domains, root: site.root, php_socket: site.php_socket || '', upstream: site.upstream || '', extra, ssl_cert: ssl, force_https: !!site.force_https, dns_account_id: site.dns_account_id || 0, access_mode: site.access_mode || ((cdnMap[site.id] || []).length ? 'cdn' : site.dns_account_id ? 'direct' : 'none') })
    setCDNCfg(emptyCDN())
    setDlg(true)
  }
  const payload = () => {
    const locations = form.extra.filter((location) => location.prefix && location.target)
    const certDomain = form.ssl_cert === AUTO_CERT ? '' : form.ssl_cert
    return {
      name: form.name, type: form.type, sub_type: form.type === 'proxy' ? form.sub_type : '', domains: form.domains, root: form.root,
      php_socket: form.php_socket, upstream: form.upstream, locations: JSON.stringify(locations),
      ssl_cert: certDomain ? `/opt/hanyuxin/data/certs-managed/${certDomain}/fullchain.pem` : '', ssl_key: certDomain ? `/opt/hanyuxin/data/certs-managed/${certDomain}/privkey.pem` : '',
      force_https: form.force_https, dns_account_id: form.access_mode === 'none' ? 0 : form.dns_account_id || 0, access_mode: form.access_mode
    }
  }
  const cdnPayload = (config: CDNConfig) => ({ package_id: config.package_id || 0, sold_package_id: config.sold_package_id || 0, origin_addr: config.origin_addr.trim(), origin_protocol: config.origin_protocol, force_https: config.force_https, dns_account_id: config.dns_account_id || 0 })
  const save = async () => {
    if (saving) return
    const sequence = editorSequence.current
    const current = () => sequence === editorSequence.current
    const snapshot = { id: form.id, body: payload(), autoCert: form.ssl_cert === AUTO_CERT, domains: certDomains(form.domains), email: certEmail.trim(), dnsAccountId: form.dns_account_id, cdn: cdnPayload({ ...cdnCfg, dns_account_id: form.dns_account_id || 0 }), hasCdn: !!(cdnMap[form.id] || []).length }
    const mode = snapshot.body.access_mode
    if (mode === 'direct' && !snapshot.dnsAccountId) return toast.warning('直接接入需要选择 DNS 账户，或改选其他接入方式')
    if (snapshot.autoCert && !snapshot.dnsAccountId) return toast.warning('自动申请证书需要 DNS 账户（DNS-01 验证）：请在「域名接入」处选择')
    if (mode === 'cdn' && !cdnStatus.valid) return toast.warning('CDN API 密钥未配置或已失效：请到「系统设置 → 接入与扩展」配置后再选择 CDN 加速')
    setSaving(true)
    setArCert(null)
    setArRows([])
    let accessRows: AccessRow[] = []
    let certResult: CertResult | null = null
    const warn = (message: string) => { if (current()) toast.warning(message) }
    try {
      let siteId = snapshot.id
      if (siteId) await api.put(`/sites/${siteId}`, snapshot.body)
      else siteId = ((await api.post('/sites', snapshot.body)) as { id: number }).id
      if (current()) { setDlg(false); toast.success('已保存并重载 Nginx'); void load() }
      if (mode === 'direct') {
        try { accessRows = buildAccessRows('direct', await api.post('/dns/resolve-site', { site_id: siteId, dns_account_id: snapshot.dnsAccountId })) } catch (error) { warn(`站点已保存，但解析执行失败：${(error as Error).message}。可在站点行「CDN」弹窗或「域名解析」页重试`) }
      } else if (mode === 'cdn') {
        try { accessRows = buildAccessRows('cdn', await api.post(`/cdn/sites/${siteId}`, snapshot.cdn)) } catch (error) { warn(`站点已保存，但 CDN 接入失败：${(error as Error).message}。可在站点行「CDN」弹窗重试`) }
      }
      if (snapshot.autoCert) {
        if (!snapshot.domains.length) certResult = { ok: false, text: '证书自动签发跳过：站点没有可签发的域名（纯 IP 不支持 DNS 验证）' }
        else {
          let issued: any = null
          try {
            issued = await api.post('/certs/issue-account', { domains: snapshot.domains, email: snapshot.email, dns_account_id: snapshot.dnsAccountId }, { timeout: 360000 })
            if (current() && snapshot.email) localStorage.setItem('wm_acme_email', snapshot.email)
          } catch (error) { certResult = { ok: false, text: `证书自动签发失败：${(error as Error).message}。站点仍可 HTTP 访问；可在「SSL 证书」页重试签发后到站点编辑绑定` } }
          if (issued?.dir) {
            try {
              // WEB-15：绑定证书前重取站点当前配置——签发进行期间用户可能再次保存并
              // 更新了域名/目录/上游；重放签发前的旧快照会把这些更新覆盖回旧值。
              const list = await api.get('/sites') as Array<any>
              const entry = (list || []).find((item) => ((item?.site?.id ?? item?.id)) === siteId)
              const base = entry?.site || entry
              if (!base) throw new Error('站点已被删除')
              await api.put(`/sites/${siteId}`, {
                name: base.name, type: base.type, sub_type: base.sub_type || '', domains: base.domains, root: base.root,
                php_socket: base.php_socket || '', upstream: base.upstream || '', locations: base.locations || '[]',
                ssl_cert: `${issued.dir}/fullchain.pem`, ssl_key: `${issued.dir}/privkey.pem`,
                force_https: !!base.force_https, dns_account_id: base.dns_account_id || 0, access_mode: base.access_mode || ''
              })
              certResult = { ok: true, text: `已为 ${snapshot.domains.join('、')} 自动签发 Let's Encrypt 证书（DNS 验证 · 自动续期）并绑定站点` }
            } catch (error) { certResult = { ok: false, text: `证书已签发成功，但绑定站点失败：${(error as Error).message}。证书已存于「SSL 证书」页，到站点编辑的 SSL 证书下拉选择后保存即可` } }
          }
        }
      }
      const certInUse = snapshot.autoCert ? !!certResult?.ok : !!snapshot.body.ssl_cert
      if (certInUse && (mode === 'cdn' || snapshot.hasCdn)) {
        try {
          const result = await api.post(`/cdn/sites/${siteId}/push-cert`, {}, { timeout: 180000 }) as { items?: Array<{ ok?: boolean; domain: string }> }
          const failed = (result?.items || []).filter((item) => item.ok === false)
          if (failed.length) { const message = `CDN 边缘证书推送失败 ${failed.length} 个（${failed.map((item) => item.domain).join('、')}），可在站点行「CDN」弹窗重试`; if (certResult) certResult.text += '；' + message; else warn(message) }
        } catch (error) { const message = `CDN 边缘证书推送失败：${(error as Error).message}（可在站点行「CDN」弹窗重试）`; if (certResult) certResult.text += '；' + message; else warn(message) }
      }
      if (current()) { setArRows(accessRows); setArCert(certResult); if (accessRows.length || certResult) setArDlg(true); void loadCdnMap() }
    } finally { if (current()) setSaving(false) }
  }

  const toggle = async (site: Site) => { await api.post(`/sites/${site.id}/toggle`); void load() }
  const del = async (site: Site) => {
    const root = String(site.root || '').replace(/\/+$/, '')
    const filesInBase = (site.type === 'static' || site.type === 'php') && root.startsWith('/www/wwwroot/') && root.length > '/www/wwwroot/'.length
    const message = filesInBase ? `确认删除站点「${site.name}」？（将删除网站文件 ${root}、移除 Nginx 配置，并自动清理 DNS 解析记录与恒枢云 CDN 站点，不可恢复）` : `确认删除站点「${site.name}」？（移除 Nginx 配置，自动清理 DNS 解析记录与恒枢云 CDN 站点；根目录不在 /www/wwwroot 下，网站文件保持不动）`
    try { await confirmBox({ title: '删除站点', content: message, okText: '删除', cancelText: '取消', danger: true }) } catch { return }
    const result = await api.delete(`/sites/${site.id}`, { params: filesInBase ? { files: 1 } : {} }) as { warn?: string; cdn_errors?: string[] }
    const warnings = [...(result?.warn ? [result.warn] : []), ...(result?.cdn_errors?.length ? ['恒枢云 CDN 清理：' + result.cdn_errors.join('；')] : [])]
    if (warnings.length) toast.warning(warnings.join('；'))
    void load(); void loadCdnMap()
  }
  const fetchLog = async (siteId: number, type: string) => {
    const sequence = ++logSequence.current
    setLogLoading(true)
    try {
      const result = await api.get(`/sites/${siteId}/log`, { params: { type, lines: 300 } }) as { content: string }
      if (sequence === logSequence.current) setLogContent(result.content)
    } catch { if (sequence === logSequence.current) setLogDlg(false) } finally { if (sequence === logSequence.current) setLogLoading(false) }
  }
  const viewLog = (site: Site, type: string) => {
    setLogSiteId(site.id); setLogSite(site.name); setLogType(type); setLogContent('加载中…'); setLogDlg(true)
    void fetchLog(site.id, type)
  }
  // 弹窗内刷新：按当前记录的站点/类型重新拉取（弹窗开着点击，不重置状态）
  const refreshLog = () => { setLogContent('加载中…'); void fetchLog(logSiteId, logType) }
  // 日志导出下载：走后端流式接口（window.open 触发浏览器下载，会话 Cookie 自动携带）
  const downloadLog = () => { if (logSiteId) window.open(`/api/sites/${logSiteId}/log/download?type=${logType}`) }
  const openRoot = (site: Site) => void page.navigate('/files?path=' + encodeURIComponent(String(site.root || '')))
  const nginxDo = async (action: string) => {
    if (action === 'stop') { try { await confirmBox({ title: '停止确认', content: '停止 Nginx 后所有网站将无法访问，继续？', okText: '停止', cancelText: '取消', danger: true }) } catch { return } }
    setActing(action)
    try { await api.post('/sites/nginx/action', { action }, { timeout: 120000 }); toast.success(action === 'start' ? '已启动' : action === 'stop' ? '已停止' : action === 'restart' ? '已重启' : '已重载'); void load() } finally { setActing('') }
  }
  const installNginx = async () => { setInstalling(true); try { await api.post('/sites/nginx/install', {}, { timeout: 600000 }); toast.success('安装完成'); void load() } finally { setInstalling(false) } }
  const importScan = async () => {
    try { await confirmBox({ title: '同步系统站点', content: '扫描系统 Nginx 配置目录（conf.d / sites-enabled），把已有站点导入面板管理（面板自建配置跳过）。继续？', okText: '继续', cancelText: '取消' }) } catch { return }
    setImporting(true)
    try { const result = await api.post('/sites/import', {}, { timeout: 120000 }) as { imported?: number; exists?: number }; toast.success(`导入 ${result?.imported ?? 0} 个站点，已存在 ${result?.exists ?? 0} 个`); void load() } finally { setImporting(false) }
  }
  const loadConfigs = async () => { setConfLoading(true); try { setConfList(await api.get('/sites/nginx/configs') as any[]) } catch { setConfList([]) } finally { setConfLoading(false) } }
  const openConfigs = () => { setConfDlg(true); void loadConfigs() }
  const editConf = async (row: any) => {
    const sequence = ++confSequence.current
    const result = await api.get('/sites/nginx/config', { params: { file: row.file, dir: row.dir } }) as { content: string }
    if (sequence !== confSequence.current) return
    setConfEditFile(row); setConfContent(result.content); setConfEditDlg(true)
  }
  const saveConf = async () => { setConfSaving(true); try { await api.post('/sites/nginx/config/save', { file: confEditFile.file, dir: confEditFile.dir, content: confContent, reload: true }, { timeout: 120000 }); toast.success('已保存并重载'); setConfEditDlg(false); void loadConfigs() } finally { setConfSaving(false) } }

  const loadSiteCdnBindings = async (site = cdnSite) => {
    if (!site?.id) return
    const sequence = ++cdnSequence.current
    try { const result = await api.get(`/cdn/sites/${site.id}`) as any[]; if (sequence === cdnSequence.current) setCdnBindings(result) } catch { if (sequence === cdnSequence.current) setCdnBindings([]) }
  }
  const openCdn = (site: Site) => { setCdnSite(site); setCdnDlg(true); setCdnSyncAccount(''); void loadSiteCdnBindings(site); if (!cdnStatus.configured || !cdnStatus.valid) void loadCdnStatus() }
  const applyCdnCfg = async () => { if (!cdnSite?.id) return; setCDNApplying(true); try { const result = await api.post(`/cdn/sites/${cdnSite.id}`, cdnPayload(cdnCfg)); setArRows(buildAccessRows('cdn', result)); setArDlg(true); void loadSiteCdnBindings(); void loadCdnMap() } finally { setCDNApplying(false) } }
  const syncCname = async () => { if (!cdnSite || !cdnSyncAccount) return toast.warning('请先选择 DNS 账户'); const result = await api.post(`/cdn/sites/${cdnSite.id}/cname`, { dns_account_id: Number(cdnSyncAccount) }) as { failed?: number; synced?: number }; if (result.failed) toast.warning(`已同步 ${result.synced ?? 0} 个域名，其中失败 ${result.failed} 个（明细见「域名解析 → 解析日志」）`); else toast.success(`已同步 ${result.synced ?? 0} 个域名的 CNAME 解析`) }
  const refreshCdnCache = async () => { if (!cdnSite) return; setCDNRefreshing(true); try { const result = await api.post(`/cdn/sites/${cdnSite.id}/refresh`, {}) as { count?: number }; toast.success(`已提交 ${result?.count ?? 0} 条 URL 刷新请求`) } finally { setCDNRefreshing(false) } }
  const destroyCdn = async () => {
    if (!cdnSite) return
    try { await confirmBox({ title: '删除 CDN 站点', content: '将删除恒枢云侧的 CDN 站点并清除绑定记录（不可撤销）。删除后请自行把域名解析改回 A 记录指向服务器 IP，否则域名无法访问。', okText: '删除', cancelText: '取消', danger: true }) } catch { return }
    const result = await api.delete(`/cdn/sites/${cdnSite.id}`) as { errors?: string[] }
    if (result?.errors?.length) toast.warning('部分删除失败：' + result.errors.join('；')); else toast.success('已删除 CDN 站点')
    void loadSiteCdnBindings(); void loadCdnMap()
  }
  const goCdnSetting = () => { setDlg(false); setCdnDlg(false); void page.navigate('/setting?tab=integrations') }

  const loadSiteBackups = async (site = bakSite) => {
    if (!site) return
    const sequence = ++backupSequence.current
    setBakLoading(true)
    try { const result = await api.get('/sites/backups') as any[]; if (sequence === backupSequence.current) setSiteBackups(result) } catch { if (sequence === backupSequence.current) setSiteBackups([]) } finally { if (sequence === backupSequence.current) setBakLoading(false) }
  }
  const openSiteBackup = (site: Site) => { setBakSite(site); setBakDlg(true); setUploadBakFile(null); void loadSiteBackups(site) }
  const createSiteBackup = async () => { if (!bakSite) return; setBakCreating(true); try { const result = await api.post(`/sites/${bakSite.id}/backup`, {}, { timeout: 1800000 }) as { file?: string }; toast.success('备份完成：' + (result?.file || '')); void loadSiteBackups() } finally { setBakCreating(false) } }
  const downloadSiteBackup = (row: any) => window.open('/api/sites/backups/download?file=' + encodeURIComponent(row.file))
  const restoreSiteBackup = async (row: any) => { if (!bakSite) return; try { await confirmBox({ title: '恢复确认', content: `将用备份「${row.file}」覆盖站点数据并自动留存当前数据，继续？`, okText: '恢复', cancelText: '取消', danger: true }) } catch { return }; const formData = new FormData(); formData.append('id', String(bakSite.id)); formData.append('file', row.file); const result = await api.post('/sites/backups/restore', formData, { timeout: 1800000, headers: { 'Content-Type': 'multipart/form-data' } }) as { message?: string }; toast.success(result?.message || '恢复完成'); void loadSiteBackups() }
  const deleteSiteBackup = async (row: any) => { try { await confirmBox({ title: '删除', content: `删除备份「${row.file}」？`, okText: '删除', cancelText: '取消', danger: true }) } catch { return }; await api.delete('/sites/backups', { params: { file: row.file } }); void loadSiteBackups() }
  const uploadRestore = async () => {
    if (!uploadBakFile || !bakSite) return
    try { await confirmBox({ title: '上传恢复', content: '上传的备份将覆盖站点数据并自动留存当前数据，继续？', okText: '恢复', cancelText: '取消', danger: true }) } catch { return }
    const formData = new FormData(); formData.append('id', String(bakSite.id)); formData.append('file', uploadBakFile)
    const result = await api.post('/sites/backups/restore', formData, { timeout: 1800000, headers: { 'Content-Type': 'multipart/form-data' } }) as { message?: string }
    toast.success(result?.message || '恢复完成'); setUploadBakFile(null); void loadSiteBackups()
  }

  const loadTrafficSummary = async (siteName = trafficSite, days = trafficDays) => {
    const sequence = ++trafficSequence.current
    try { const result = await api.get('/traffic/summary', { params: { site: siteName, days } }) as any; if (sequence === trafficSequence.current) setTrafficSummary(result) } catch { /* 静默 */ }
  }
  const openPlaceholderTpl = async () => {
    setTplDlg(true); setTplIndexHTML(''); setTpl404HTML('')
    try {
      const result = await api.get('/sites/placeholder') as { index_html?: string; notfound_html?: string }
      setTplIndexHTML(result.index_html || ''); setTpl404HTML(result.notfound_html || '')
    } catch { /* 拦截器已提示，弹窗保持空态可编辑 */ }
  }
  const savePlaceholderTpl = async () => {
    setTplSaving(true)
    try { await api.post('/sites/placeholder', { index_html: tplIndexHTML, notfound_html: tpl404HTML }); toast.success('默认页面模板已保存'); setTplDlg(false) } finally { setTplSaving(false) }
  }
  const resetPlaceholderTpl = () => { setTplIndexHTML(''); setTpl404HTML('') }

  const loadAntimapStatus = async () => {
    setAntimapLoading(true)
    try {
      const result = await api.get('/sites/antimap/status') as { installed?: boolean; sites?: AntimapSiteRow[] }
      setAntimapInstalled(!!result.installed); setAntimapSites(result.sites || [])
    } catch { setAntimapInstalled(false); setAntimapSites([]) } finally { setAntimapLoading(false) }
  }
  const openAntimap = () => { setAntimapDlg(true); void loadAntimapStatus() }
  // 部署幂等：重复部署按同一内容重写 conf（后端 saveSite 全链路 -t+reload）
  const antimapDeploy = async (row: AntimapSiteRow) => {
    setAntimapActing('deploy-' + row.id)
    try {
      await api.post(`/sites/${row.id}/antimap/deploy`, {}, { timeout: 120000 })
      toast.success(`站点「${row.name}」反测绘规则已部署`)
      await loadAntimapStatus(); void load()
    } finally { setAntimapActing('') }
  }
  const antimapRemove = async (row: AntimapSiteRow) => {
    try { await confirmBox({ title: '移除反测绘规则', content: `确认移除站点「${row.name}」的反测绘与蜜罐规则？站点将失去 404 归一、慢速陷阱与自动封禁防护。`, okText: '移除', cancelText: '取消', danger: true }) } catch { return }
    setAntimapActing('remove-' + row.id)
    try {
      await api.post(`/sites/${row.id}/antimap/remove`, {}, { timeout: 120000 })
      toast.success(`站点「${row.name}」反测绘规则已移除`)
      await loadAntimapStatus(); void load()
    } finally { setAntimapActing('') }
  }
  const antimapUninstall = async () => {
    try { await confirmBox({ title: '全局卸载反测绘规则', content: '将从所有站点移除反测绘规则，并删除全局配置、封禁名单与蜜罐资产（不可恢复）。继续？', okText: '卸载', cancelText: '取消', danger: true }) } catch { return }
    setAntimapActing('uninstall')
    try {
      await api.post('/sites/antimap/uninstall', {}, { timeout: 180000 })
      toast.success('反测绘规则已全局卸载')
      await loadAntimapStatus(); void load()
    } finally { setAntimapActing('') }
  }

  // ---- 请求头（CDN 真实 IP，每站点独立配置，保存走 /sites/:id/realip 全链路重建 conf）----
  const openHeaders = (site: Site) => {
    setHdrSite(site)
    const header = site.real_ip_header || ''
    if (header && !realIPPresets.includes(header)) { setHdrHeader(REALIP_CUSTOM); setHdrCustom(header) }
    else { setHdrHeader(header); setHdrCustom('') }
    setHdrFrom((site.real_ip_from || '').split(' ').filter(Boolean).join('\n'))
    setHdrDlg(true)
  }
  const saveHeaders = async () => {
    if (!hdrSite || hdrSaving) return
    const header = hdrHeader === REALIP_CUSTOM ? hdrCustom.trim() : hdrHeader
    if (hdrHeader === REALIP_CUSTOM && !header) return toast.warning('请填写自定义请求头名称')
    if (header && !/^[A-Za-z][A-Za-z0-9_-]*$/.test(header)) return toast.warning('请求头名称非法（字母开头，仅字母/数字/中划线/下划线）')
    setHdrSaving(true)
    try {
      await api.post(`/sites/${hdrSite.id}/realip`, { header, from: hdrFrom })
      toast.success(header ? '请求头配置已保存并重载 Nginx' : '请求头功能已关闭并重载 Nginx')
      setHdrDlg(false); void load()
    } finally { setHdrSaving(false) }
  }

  const loadTrafficIPs = async (siteName = trafficSite, pageNumber = trafficPage, query = trafficQ) => {
    try { const result = await api.get('/traffic/ips', { params: { site: siteName, page: pageNumber, size: 10, sort: trafficSort, q: query } }) as { items?: any[]; total?: number }; setTrafficIPs(result.items || []); setTrafficTotal(result.total || 0) } catch { /* 静默 */ }
  }
  const openTraffic = (site: Site) => { setTrafficSite(site.name); setTrafficQ(''); setTrafficPage(1); setTrafficDlg(true); void loadTrafficSummary(site.name); void loadTrafficIPs(site.name, 1, '') }
  const refreshTraffic = () => { setTrafficPage(1); void loadTrafficSummary(); void loadTrafficIPs(trafficSite, 1, trafficQ) }
  const runRefresh = async () => { setTrafficRefreshing(true); try { await api.post('/traffic/refresh', {}); await loadTrafficSummary(); await loadTrafficIPs() } finally { setTrafficRefreshing(false) } }
  const toggleTraffic = async (enabled: boolean) => { try { await api.post('/traffic/enabled', { enabled }); setTrafficSummary((current: any) => ({ ...current, enabled })); toast.success(enabled ? '流量统计已开启' : '流量统计已停用') } catch { /* 拦截器已提示 */ } }

  return {
    auth, nginx, sites, filteredSites, seg, setSeg, subFilter, setSubFilter, catCounts, cdnTotal, certs, dnsAccounts, dnsProviders, phpOptions, cdnStatus, cdnMap, cdnCfg, setCDNCfg, cdnPackages, certEmail, setCertEmail,
    loading, load, dlg, setDlg, saving, form, updateForm, updateExtra, openCreate, openEdit, save, toggle, del, viewLog, refreshLog, downloadLog, logDlg, setLogDlg, logSite, logType, logContent, logLoading, openRoot,
    acting, installing, importing, nginxDo, installNginx, importScan, confDlg, setConfDlg, confList, confLoading, confEditDlg, setConfEditDlg, confEditFile, confContent, setConfContent, confSaving, openConfigs, editConf, saveConf,
    arDlg, setArDlg, arRows, arCert, cdnDlg, setCdnDlg, cdnSite, cdnBindings, cdnSyncAccount, setCdnSyncAccount, cdnApplying, cdnRefreshing, openCdn, applyCdnCfg, syncCname, refreshCdnCache, destroyCdn, goCdnSetting,
    bakDlg, setBakDlg, bakSite, siteBackups, bakLoading, bakCreating, uploadBakFile, setUploadBakFile, openSiteBackup, createSiteBackup, downloadSiteBackup, restoreSiteBackup, deleteSiteBackup, uploadRestore,
    trafficDlg, setTrafficDlg, trafficSite, trafficDays, setTrafficDays, trafficSummary, trafficIPs, trafficTotal, trafficPage, setTrafficPage, trafficSort, setTrafficSort, trafficQ, setTrafficQ, trafficRefreshing, openTraffic, loadTrafficSummary, loadTrafficIPs, refreshTraffic, runRefresh, toggleTraffic,
    tplDlg, setTplDlg, tplIndexHTML, setTplIndexHTML, tpl404HTML, setTpl404HTML, tplSaving, openPlaceholderTpl, savePlaceholderTpl, resetPlaceholderTpl,
    antimapDlg, setAntimapDlg, antimapInstalled, antimapSites, antimapLoading, antimapActing, openAntimap, antimapDeploy, antimapRemove, antimapUninstall, loadAntimapStatus,
    hdrDlg, setHdrDlg, hdrSite, hdrHeader, setHdrHeader, hdrCustom, setHdrCustom, hdrFrom, setHdrFrom, hdrSaving, openHeaders, saveHeaders,
    dnsProviderName: (id: string) => dnsProviders.find((provider) => provider.id === id)?.name || id,
    pkgLabel: (item: any) => `${item.package_name}（${item.traffic_remain_gb == null ? '' : Number(item.traffic_remain_gb) < 0 ? '流量不限' : `剩 ${item.traffic_remain_gb}GB`}${item.expires_at ? `，至 ${String(item.expires_at).slice(0, 10)}` : ''}${item.id ? `，#${item.id}` : ''}）`,
    pkgOptionValue, cdnPackageValue, setCDNPackage,
    nginxLabel: !nginx.installed ? 'Nginx 未安装' : nginx.running ? 'Nginx 运行中' : 'Nginx 已停止',
    nginxTone: !nginx.installed ? 'danger' as const : nginx.running ? 'ok' as const : 'warn' as const
  }
}
