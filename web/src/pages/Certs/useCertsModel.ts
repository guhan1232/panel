import { useEffect, useMemo, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

export interface CertRow {
  domain: string
  domains?: string[]
  not_after?: string
  days_left: number
  source: string
}
export interface CertCA { id: string; name: string; doc?: string; eab?: string; has_staging?: boolean }
export interface CertDNSProvider { id: string; name: string; fields: Array<{ key: string; label: string; required?: boolean; secret?: boolean; textarea?: boolean; placeholder?: string }> }
export interface DnsAccountRef { id: number; name: string; provider: string }
export interface CertSite { id: number; name: string; domains: string }
export interface IssueForm {
  domains: string
  email: string
  staging: boolean
  ca: string
  eab_kid: string
  eab_hmac: string
  challenge: string
  dns_mode: string // account（引用「域名解析」账户）| manual（手填凭据）
  dns_account_id: string
  dns_provider: string
  dns_fields: Record<string, string>
}

const initialIssue: IssueForm = {
  domains: '', email: '', staging: true, ca: 'letsencrypt', eab_kid: '', eab_hmac: '',
  challenge: 'http01', dns_mode: 'account', dns_account_id: '', dns_provider: 'alidns', dns_fields: {}
}

export function isIPStr(value: string): boolean {
  const text = value.trim()
  if (!text) return false
  const match = text.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/)
  if (match) return match.slice(1).every((part) => Number(part) <= 255)
  return text.includes(':') && /^[0-9a-fA-F:]+$/.test(text) && text.length >= 2
}

export function sourceLabel(source: string): string {
  return ({ upload: '上传', acme: 'ACME', xinssl: '付费' } as Record<string, string>)[source] || source
}

// domainCoveredBy 站点域名是否被证书 SAN 覆盖（与后端 website.domainCovered 同口径）：
// 精确相等（大小写不敏感，IP 同口径）；证书泛域名 *.suffix 仅单层覆盖 foo.suffix
// （多级子域与裸域不受泛域名证书信任）；站点泛域名仅相等命中。
export function domainCoveredBy(host: string, sans: string[]): boolean {
  const h = host.trim().toLowerCase()
  if (!h) return false
  return sans.some((san) => {
    const s = san.trim().toLowerCase()
    if (!s) return false
    if (s === h) return true
    if (s.startsWith('*.') && !h.startsWith('*.')) {
      const suffix = s.slice(1) // ".example.com"
      const rest = h.endsWith(suffix) ? h.slice(0, -suffix.length) : ''
      return rest !== '' && !rest.includes('.')
    }
    return false
  })
}

export function useCertsModel() {
  const [certs, setCerts] = useState<CertRow[]>([])
  const [loading, setLoading] = useState(false)
  const [issueDlg, setIssueDlg] = useState(false)
  const [issuing, setIssuing] = useState(false)
  const [upDlg, setUpDlg] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [issue, setIssue] = useState<IssueForm>({ ...initialIssue })
  const [dnsProviders, setDnsProviders] = useState<CertDNSProvider[]>([])
  const [dnsAccounts, setDNSAccounts] = useState<DnsAccountRef[]>([])
  const [dnsAccountProviders, setDNSAccountProviders] = useState<Array<{ id: string; name: string }>>([])
  const [cas, setCas] = useState<CertCA[]>([])
  const [deployDlg, setDeployDlg] = useState(false)
  const [deployRow, setDeployRow] = useState<CertRow | null>(null)
  const [deploySite, setDeploySite] = useState('')
  const [sites, setSites] = useState<CertSite[]>([])
  const [deployForceHTTPS, setDeployForceHTTPS] = useState(true)
  const [deploying, setDeploying] = useState(false)
  const [up, setUp] = useState({ cert: '', key: '' })

  const expiringCount = certs.filter((cert) => (cert.days_left ?? 999) < 30).length
  const curCA = cas.find((ca) => ca.id === issue.ca)
  const curDnsFields = dnsProviders.find((provider) => provider.id === issue.dns_provider)?.fields || []
  const isIPCert = issue.domains.split(/[,;\s]+/).filter(Boolean).some(isIPStr)
  const challengeOptions = [
    { label: 'HTTP-01', value: 'http01' },
    { label: 'TLS-ALPN-01', value: 'tlsalpn01' },
    { label: 'DNS-01', value: 'dns01', disabled: isIPCert }
  ]

  const loadCAs = async () => {
    // || []：接口 code=0 但 data 可能为 null（空库 gorm nil slice），直接 set 会引发渲染期 .filter/.map 崩溃
    try { setCas((await api.get('/certs/cas') as CertCA[]) || []) } catch { setCas([]) }
  }
  const loadDnsProviders = async () => {
    try { setDnsProviders((await api.get('/certs/dns-providers') as CertDNSProvider[]) || []) } catch { setDnsProviders([]) }
  }
  const loadDnsAccounts = async () => {
    // || []：接口 code=0 但 data 可能为 null（空库 gorm nil slice），直接 set 会引发渲染期 .filter/.map 崩溃
    try { setDNSAccounts((await api.get('/dns/accounts') as DnsAccountRef[]) || []) } catch { setDNSAccounts([]) }
    try { setDNSAccountProviders((await api.get('/dns/providers') as Array<{ id: string; name: string }>) || []) } catch { setDNSAccountProviders([]) }
  }
  const dnsProviderName = (id: string) => dnsAccountProviders.find((provider) => provider.id === id)?.name || id
  const load = async () => {
    setLoading(true)
    try { setCerts((await api.get('/certs') as CertRow[]) || []) } finally { setLoading(false) }
  }

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0)
    return () => window.clearTimeout(timer)
  }, [])

  useEffect(() => {
    if (!isIPCert) return
    const timer = window.setTimeout(() => setIssue((current) => ({ ...current, ca: 'letsencrypt', challenge: current.challenge === 'dns01' ? 'http01' : current.challenge })), 0)
    return () => window.clearTimeout(timer)
  }, [isIPCert])

  useEffect(() => {
    const timer = window.setTimeout(() => setIssue((current) => ({ ...current, dns_fields: {}, staging: cas.find((ca) => ca.id === current.ca)?.has_staging === false ? false : current.staging })), 0)
    return () => window.clearTimeout(timer)
  }, [issue.ca, cas])

  useEffect(() => {
    const timer = window.setTimeout(() => setIssue((current) => ({ ...current, dns_fields: {} })), 0)
    return () => window.clearTimeout(timer)
  }, [issue.dns_provider])

  const openIssue = () => {
    if (!dnsProviders.length) void loadDnsProviders()
    if (!cas.length) void loadCAs()
    void loadDnsAccounts() // 每次打开抽屉刷新：域名解析页可能刚添加过账户
    setIssueDlg(true)
  }
  const updateIssue = <K extends keyof IssueForm>(key: K, value: IssueForm[K]) => setIssue((current) => ({ ...current, [key]: value }))
  const updateDNSField = (key: string, value: string) => setIssue((current) => ({ ...current, dns_fields: { ...current.dns_fields, [key]: value } }))

  const openDeploy = async (row: CertRow) => {
    setDeployRow(row)
    setDeploySite('')
    setDeployForceHTTPS(true)
    try {
      // /sites 返回 [{site, conf_exists}] 包装结构（同 Website 页解包口径）；不解包
      // name/domains/id 全为 undefined——部署下拉显示 "undefined (undefined)" 且
      // 选中值 site_id 传成 NaN
      const raw = await api.get('/sites') as Array<any>
      const all = (raw || []).map((entry) => (entry?.site ? entry.site : entry))
      // 按域名匹配命中：只展示证书 SAN（domains，含主域兜底）覆盖的站点，
      // 默认选中第一个匹配站点；后端 /sites/apply-cert 同口径强校验兜底
      const sans = row.domains?.length ? row.domains : [row.domain]
      const matched = all.filter((site) => (site.domains || '').split(/[\s,;]+/).filter(Boolean).some((host: string) => domainCoveredBy(host, sans)))
      setSites(matched)
      if (matched.length) setDeploySite(String(matched[0].id))
    } catch { setSites([]) }
    setDeployDlg(true)
  }
  const doDeploy = async () => {
    if (!deploySite) return toast.warning('请选择目标网站')
    setDeploying(true)
    try {
      const result = await api.post('/sites/apply-cert', { site_id: Number(deploySite), cert_domain: deployRow?.domain, force_https: deployForceHTTPS }) as { site?: string }
      toast.success('已部署到站点 ' + (result.site || '') + ' 并启用 HTTPS')
      setDeployDlg(false)
    } finally { setDeploying(false) }
  }

  const doIssue = async () => {
    if (!issue.domains || !issue.email) return toast.warning('请填写域名与邮箱')
    // WEB-11：DNS-01 必须把凭据来源送到接口（账户引用或手填凭据二选一），
    // 其他挑战类型不发送无关 DNS 秘密；IP 证书不支持 DNS-01。
    const isDnsChallenge = !isIPCert && issue.challenge === 'dns01'
    if (isDnsChallenge && issue.dns_mode === 'account' && !issue.dns_account_id) return toast.warning('请选择域名解析账户，或将凭据来源切换为手动填写')
    if (isDnsChallenge && issue.dns_mode === 'manual' && !issue.dns_provider) return toast.warning('DNS-01 验证需选择 DNS 服务商')
    setIssuing(true)
    try {
      await api.post('/certs/issue', {
        domains: issue.domains.split(/[,;\s]+/).filter(Boolean), email: issue.email, staging: issue.staging,
        ca: issue.ca, eab_kid: issue.eab_kid || '', eab_hmac: issue.eab_hmac || '',
        challenge: isIPCert && issue.challenge === 'dns01' ? 'http01' : issue.challenge,
        ...(isDnsChallenge
          ? issue.dns_mode === 'account'
            ? { dns_account_id: Number(issue.dns_account_id) } // 引用制：凭据后端运行时读取，不发明文
            : { dns_provider: issue.dns_provider, dns_fields: issue.dns_fields }
          : {})
      }, { timeout: 200000 })
      toast.success('签发成功')
      setIssueDlg(false)
      void load()
    } finally { setIssuing(false) }
  }

  const doUpload = async () => {
    if (!up.cert || !up.key) return toast.warning('请填写证书与私钥')
    setUploading(true)
    try {
      await api.post('/certs/upload', { cert_pem: up.cert, key_pem: up.key })
      toast.success('已上传')
      setUpDlg(false)
      setUp({ cert: '', key: '' })
      void load()
    } finally { setUploading(false) }
  }

  const del = async (row: CertRow) => {
    try {
      await confirmBox({ title: '删除证书', content: `确认删除证书「${row.domain}」？引用它的站点需手动更换证书`, okText: '删除', cancelText: '取消', danger: true })
    } catch { return }
    await api.delete(`/certs/${row.domain}`)
    void load()
  }

  const options = useMemo(() => ({
    ca: cas.map((ca) => ({ value: ca.id, label: ca.name })),
    dns: dnsProviders.map((provider) => ({ value: provider.id, label: provider.name })),
    dnsAccounts: dnsAccounts.map((account) => ({ value: String(account.id), label: `${account.name}（${dnsProviderName(account.provider)}）` })),
    sites: sites.map((site) => ({ value: String(site.id), label: site.domains ? `${site.name}（${site.domains}）` : `${site.name}` }))
  }), [cas, dnsProviders, sites, dnsAccounts, dnsAccountProviders])


  // ---- 证书多格式下载 ----
  // 用 Button+Dialog 而非 DropdownMenu：操作列三个按钮同为 HeroButton（tertiary/
  // tertiary/danger-soft 同规格），视觉完全统一；格式选择/PFX 密码在对话框完成，
  // 避免表格行内下拉菜单的样式覆盖与溢出问题（v0.42.143 triggerClassName 教训）。
  const [downDlg, setDownDlg] = useState(false)
  const [downRow, setDownRow] = useState<CertRow | null>(null)
  const [downFormat, setDownFormat] = useState('zip')
  const [downPass, setDownPass] = useState('')
  const [downBusy, setDownBusy] = useState(false)

  const openDownloadDlg = (row: CertRow) => {
    setDownRow(row)
    setDownFormat('zip')
    setDownPass('')
    setDownDlg(true)
  }

  const doDownload = async () => {
    if (!downRow) return
    setDownBusy(true)
    try {
      // iis 与 Tomcat pfx 同为 PKCS#12，后端单一入口
      const fmt = downFormat === 'iis' ? 'pfx' : downFormat
      const blob = await api.post(`/certs/${encodeURIComponent(downRow.domain)}/download`, { format: fmt, password: downPass }, { responseType: 'blob' }) as Blob
      const extMap: Record<string, string> = {
        pem: 'pem', key: 'key.pem', crt: 'cer',
        pfx: 'pfx', iis: 'pfx', jks: 'jks',
        zip: 'zip', apache: 'zip', nginx: 'zip', other: 'zip', root: 'crt'
      }
      const ext = extMap[downFormat] || downFormat
      const a = document.createElement('a')
      a.href = URL.createObjectURL(blob)
      a.download = `${downRow.domain.replace(/\*/g, '_')}.${ext}`
      a.click()
      URL.revokeObjectURL(a.href)
      toast.success(`已下载 ${a.download}`)
      setDownDlg(false)
    } catch (error) {
      toast.error((error as Error).message || '下载失败')
    } finally {
      setDownBusy(false)
    }
  }

  return {
    certs, loading, expiringCount, issue, curCA, curDnsFields, isIPCert, challengeOptions, options,
    dnsAccounts, issueDlg, issuing, upDlg, uploading, up, deployDlg, deployRow, deploySite, deployForceHTTPS, setDeployForceHTTPS, deploying,
    load, openIssue, updateIssue, updateDNSField, setIssueDlg, setUpDlg, setUp,
    downDlg, setDownDlg, downRow, downFormat, setDownFormat, downPass, setDownPass, downBusy,
    openDownloadDlg, doDownload,
    openDeploy, setDeployDlg, setDeploySite, doDeploy, doIssue, doUpload, del
  }
}
