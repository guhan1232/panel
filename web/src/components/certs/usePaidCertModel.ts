import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

export interface PaidOrder {
  id: number
  order_id: string
  product_id: number
  product_name?: string
  audit_type?: string
  domains: string
  validate: string
  status: string
  amount?: string
  cert_dir?: string
}
export interface PaidProduct { id: number; [key: string]: any }
export interface DNSRecord { host: string; value: string }
type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

export function parseDomains(row: { domains?: string }): string[] {
  try { const parsed = JSON.parse(row.domains || '[]'); return Array.isArray(parsed) ? parsed : [] } catch { return [] }
}
export function statusTone(status: string): Tone {
  const value = (status || '').toLowerCase()
  if (['issued', 'complete', 'completed', 'active', 'success'].includes(value)) return 'ok'
  if (['failed', 'rejected', 'expired', 'cancelled', 'canceled', 'refund', 'refunded'].includes(value)) return 'danger'
  if (['pending', 'pending_validation', 'validating', 'processing', 'paid'].includes(value)) return 'warn'
  return 'info'
}
export function isFinal(status: string): boolean {
  return ['issued', 'complete', 'completed', 'active', 'success', 'failed', 'rejected', 'expired', 'cancelled', 'canceled', 'refund', 'refunded'].includes((status || '').toLowerCase())
}
export function validateLabel(value: string): string {
  return ({ dns: 'DNS 验证', file: '文件验证', email: '邮箱验证' } as Record<string, string>)[value] || value
}
function extractList(data: any): any[] {
  if (Array.isArray(data)) return data
  if (data && typeof data === 'object') {
    for (const key of ['list', 'items', 'data', 'products', 'rows']) if (Array.isArray(data[key])) return data[key]
  }
  return []
}
function extractBalance(data: any): string {
  if (data == null) return ''
  if (typeof data === 'number' || typeof data === 'string') return String(data)
  if (typeof data === 'object') {
    for (const key of ['balance', 'available', 'amount', 'money', 'credit', 'total']) if (data[key] != null && typeof data[key] !== 'object') return `${data[key]}${data.currency ? ' ' + data.currency : ''}`
    return JSON.stringify(data)
  }
  return ''
}
function productField(row: Partial<PaidProduct>, kind: string): string {
  const keys: Record<string, string[]> = {
    name: ['name', 'title', 'product_name', 'brand_name'], brand: ['brand', 'brand_name'],
    brand_key: ['brand_key'], audit_type: ['audit_type', 'type', 'dv_type'], price: ['price', 'sale_price', 'amount', 'current_price']
  }
  for (const key of keys[kind] || []) if (row[key] != null && typeof row[key] !== 'object') return String(row[key])
  return ''
}
function walkRecords(node: any, out: DNSRecord[] = [], depth = 0): DNSRecord[] {
  if (!node || depth > 6 || typeof node !== 'object') return out
  if (Array.isArray(node)) { node.forEach((item) => walkRecords(item, out, depth + 1)); return out }
  const host = node.host || node.dns_host || node.record_host || node.record || node.name || node.sub_domain || node.subdomain
  const value = node.value || node.dns_value || node.record_value || node.txt_value || node.txt
  if (typeof host === 'string' && typeof value === 'string' && host && value && value.length < 400) { out.push({ host, value }); return out }
  Object.values(node).forEach((item) => walkRecords(item, out, depth + 1))
  return out
}
function extractEmails(data: any): string[] {
  const output: string[] = []
  const walk = (node: any, depth: number) => {
    if (!node || depth > 6) return
    if (typeof node === 'string') { if (node.includes('@') && node.includes('.')) output.push(node); return }
    if (Array.isArray(node)) { node.forEach((item) => walk(item, depth + 1)); return }
    if (typeof node === 'object') {
      for (const key of ['emails', 'email_suffix', 'suffixes', 'suffix', 'list', 'items', 'data']) if (node[key] != null) walk(node[key], depth + 1)
      Object.values(node).forEach((item) => walk(item, depth + 1))
    }
  }
  walk(data, 0)
  return [...new Set(output)]
}
const extraDefaults = { contact_name: '', contact_phone: '', contact_email: '', org_name: '', org_unit: '', org_phone: '', org_address: '', org_city: '', org_province: '', org_country: 'CN', org_postal_code: '' }

export function usePaidCertModel(onImported?: () => void) {
  const [balanceText, setBalanceText] = useState('')
  const [orders, setOrders] = useState<PaidOrder[]>([])
  const [loading, setLoading] = useState(false)
  const [prodDlg, setProdDlg] = useState(false)
  const [prodFilter, setProdFilter] = useState('')
  const [products, setProducts] = useState<PaidProduct[]>([])
  const [loadingProducts, setLoadingProducts] = useState(false)
  const [quoteText, setQuoteText] = useState('')
  const [orderDlg, setOrderDlg] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [quoting, setQuoting] = useState(false)
  const [curProd, setCurProd] = useState<PaidProduct | null>(null)
  const [orderForm, setOrderForm] = useState({ domains: '', months: '12', validate: 'dns' })
  const [extra, setExtra] = useState({ ...extraDefaults })
  const [chalDlg, setChalDlg] = useState(false)
  const [chalRow, setChalRow] = useState<PaidOrder | null>(null)
  const [chalData, setChalData] = useState<any>(null)
  const [rawChal, setRawChal] = useState('')
  const [chalLoading, setChalLoading] = useState(false)
  const [verifying, setVerifying] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [writing, setWriting] = useState('')
  const [emailDomain, setEmailDomain] = useState('')
  const [emailList, setEmailList] = useState<string[]>([])
  const [emailSuffix, setEmailSuffix] = useState('')
  const [resending, setResending] = useState(false)
  const [dnsRecords, setDNSRecords] = useState<DNSRecord[]>([])
  const challengeRequest = useRef(0)

  const curProdName = curProd ? productField(curProd, 'name') || `#${curProd.id}` : ''
  const curAuditType = (productField(curProd || {}, 'audit_type') || 'DV').toUpperCase()
  const parseInput = (value: string) => value.split(/[,;\n\s]+/).map((item) => item.trim()).filter(Boolean)

  const loadBalance = async () => {
    try { setBalanceText(extractBalance(await api.get('/paidcert/balance'))) } catch { setBalanceText('') }
  }
  const loadOrders = async () => {
    setLoading(true)
    try { setOrders(await api.get('/paidcert/orders') as PaidOrder[]) } finally { setLoading(false) }
  }
  useEffect(() => {
    const timer = window.setTimeout(() => { void loadOrders(); void loadBalance() }, 0)
    return () => window.clearTimeout(timer)
  }, [])

  const updateOrder = (id: number, patch: Partial<PaidOrder>) => {
    setOrders((current) => current.map((order) => order.id === id ? { ...order, ...patch } : order))
    setChalRow((current) => current?.id === id ? { ...current, ...patch } : current)
  }
  const syncOrder = async (row: PaidOrder) => {
    setSyncing(true)
    try {
      const result = await api.post(`/paidcert/orders/${row.id}/sync`) as { order?: Partial<PaidOrder> }
      if (result.order) updateOrder(row.id, result.order)
      const merged = { ...row, ...result.order }
      if (['issued', 'complete', 'completed', 'active', 'success'].includes((merged.status || '').toLowerCase())) toast.success(`订单 ${row.order_id} 已签发` + (merged.cert_dir ? '，证书已导入托管库' : '，可点「导入证书」入库'))
    } finally { setSyncing(false) }
  }
  const importCert = async (row: PaidOrder) => {
    const result = await api.post(`/paidcert/orders/${row.id}/import`) as { order?: Partial<PaidOrder>; dir: string }
    if (result.order) updateOrder(row.id, result.order)
    toast.success(`证书已导入托管库（${result.dir}），可在上方证书列表部署到网站`)
    void loadOrders()
    onImported?.()
  }
  const downloadZip = async (row: PaidOrder) => {
    try {
      const response = await api.get(`/paidcert/orders/${row.id}/download`, { responseType: 'blob' }) as unknown as Blob
      if (response instanceof Blob && response.type.includes('json')) { toast.error('下载失败：' + ((await response.text()).slice(0, 120) || '响应异常')); return }
      const blob = response instanceof Blob ? response : new Blob([response], { type: 'application/zip' })
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = `xinssl-${row.order_id}.zip`
      anchor.click()
      URL.revokeObjectURL(url)
    } catch { toast.error('下载失败') }
  }
  const cancelOrder = async (row: PaidOrder) => {
    try { await confirmBox({ title: '取消订单', content: `确认取消订单「${row.order_id}」？未签发订单取消后余额退回`, okText: '取消订单', cancelText: '返回', danger: true }) } catch { return }
    await api.post(`/paidcert/orders/${row.id}/cancel`)
    toast.success('已提交取消')
    void loadOrders()
  }
  const removeLocal = async (row: PaidOrder) => {
    try { await confirmBox({ title: '删除记录', content: `仅删除本地订单记录「${row.order_id}」，不影响 XinSSL 账户`, okText: '删除', cancelText: '取消', danger: true }) } catch { return }
    await api.delete(`/paidcert/orders/${row.id}`)
    void loadOrders()
  }

  const loadProducts = async (filter = prodFilter) => {
    setLoadingProducts(true)
    try {
      const all: PaidProduct[] = []
      for (let page = 1; page <= 10; page++) {
        const params: Record<string, any> = { page, page_size: 50 }
        if (filter) params.audit_type = filter
        const list = extractList(await api.get('/paidcert/products', { params }))
        all.push(...list)
        if (list.length < 50) break
      }
      setProducts(all)
    } catch { setProducts([]) } finally { setLoadingProducts(false) }
  }
  const openProducts = () => { setProdDlg(true); if (!products.length) void loadProducts() }
  const summarizeQuote = (row: PaidProduct, data: any) => {
    const base = `${row.name || row.id} · ${orderForm.months} 个月`
    if (data == null) return base
    if (typeof data === 'object' && !Array.isArray(data)) {
      for (const key of ['amount', 'total', 'price', 'total_price', 'pay']) if (data[key] != null && typeof data[key] !== 'object') return `${base} = ${data[key]}${data.currency ? ' ' + data.currency : ''}`
    }
    return `${base} → ${JSON.stringify(data)}`
  }
  const quoteProduct = async (row: PaidProduct) => {
    const domains = parseInput(orderForm.domains)
    if (!domains.length) { toast.warning('请先在申请抽屉填写域名，或直接点「申请」'); setProdDlg(false); startOrder(row); return }
    setQuoteText(summarizeQuote(row, await api.post('/paidcert/quote', { product_id: row.id, domains, months: Number(orderForm.months) })))
  }
  const startOrder = (row: PaidProduct) => { setCurProd(row); setOrderDlg(true) }
  const updateOrderForm = <K extends keyof typeof orderForm>(key: K, value: typeof orderForm[K]) => setOrderForm((current) => ({ ...current, [key]: value }))
  const doQuote = async () => {
    if (!curProd) return toast.warning('请先选择产品')
    const domains = parseInput(orderForm.domains)
    if (!domains.length) return toast.warning('请填写域名')
    setQuoting(true)
    try { setQuoteText(summarizeQuote(curProd, await api.post('/paidcert/quote', { product_id: curProd.id, domains, months: Number(orderForm.months) }))) } finally { setQuoting(false) }
  }
  const submitOrder = async () => {
    if (!curProd) return toast.warning('请先选择产品')
    const domains = parseInput(orderForm.domains)
    if (!domains.length) return toast.warning('请填写域名')
    if (domains.some((domain) => domain.startsWith('*')) && orderForm.validate !== 'dns') return toast.warning('泛域名仅支持 DNS 验证')
    if (curAuditType !== 'DV') {
      const missing: string[] = []
      if (!extra.contact_name) missing.push('联系人姓名')
      if (!extra.contact_phone) missing.push('联系人电话')
      if (!extra.contact_email) missing.push('联系人邮箱')
      if (!extra.org_name) missing.push('公司名称')
      if (missing.length) return toast.warning('OV/EV 证书需要填写：' + missing.join('、'))
    }
    setSubmitting(true)
    try {
      const cleaned = Object.fromEntries(Object.entries(extra).filter(([, value]) => value))
      const result = await api.post('/paidcert/orders', {
        product_id: curProd.id, product_name: productField(curProd, 'name'), brand: productField(curProd, 'brand'),
        audit_type: curAuditType, domains, validate: orderForm.validate, months: Number(orderForm.months), extra: cleaned
      }, { timeout: 60000 }) as { order?: { order_id?: string } }
      toast.success(`下单成功：${result.order?.order_id || ''}，请在订单列表完成验证`)
      setOrderDlg(false)
      void loadOrders()
    } finally { setSubmitting(false) }
  }

  const refreshChallenge = async (row = chalRow) => {
    if (!row) return
    const request = ++challengeRequest.current
    setChalLoading(true)
    try {
      const data = await api.get(`/paidcert/orders/${row.id}/challenge`)
      if (request !== challengeRequest.current) return
      setChalData(data)
      setRawChal(JSON.stringify(data, null, 2))
      setDNSRecords(walkRecords(data))
      const domains = parseDomains(row)
      if (!emailDomain && domains.length) setEmailDomain(domains[0].replace('*.', ''))
    } finally { if (request === challengeRequest.current) setChalLoading(false) }
  }
  const openChallenge = (row: PaidOrder) => { setChalRow(row); setChalDlg(true); void refreshChallenge(row) }
  const closeChallenge = (open: boolean) => { setChalDlg(open); if (!open) challengeRequest.current++ }
  const writeDNS = async (record: DNSRecord) => {
    if (!chalRow) return
    setWriting(record.host)
    try {
      const result = await api.post(`/paidcert/orders/${chalRow.id}/dns-record`, { host: record.host, value: record.value }) as { host: string; zone: string; sub?: string }
      toast.success(`已写入 TXT：${result.host} → ${result.zone}${result.sub ? '（子域 ' + result.sub + '）' : ''}，等待生效后点「触发验证」`)
    } finally { setWriting('') }
  }
  const verifyOrder = async () => {
    if (!chalRow) return
    setVerifying(true)
    try {
      const result = await api.post(`/paidcert/orders/${chalRow.id}/verify`) as { order?: Partial<PaidOrder> }
      if (result.order) updateOrder(chalRow.id, result.order)
      toast.success('已提交 CA 复核，请稍后点「同步状态」查看签发结果')
      void loadOrders()
    } finally { setVerifying(false) }
  }
  const loadEmails = async () => {
    if (!emailDomain) return toast.warning('请填写主域名')
    const emails = extractEmails(await api.get('/paidcert/domain-emails', { params: { domain: emailDomain } }))
    setEmailList(emails)
    if (!emails.length) toast.info('上游未返回可用邮箱列表，请参考原始数据')
  }
  const resendEmail = async () => {
    if (!chalRow) return
    setResending(true)
    try { await api.post(`/paidcert/orders/${chalRow.id}/resend-email`, { email_suffix: emailSuffix || '' }); toast.success('已请求重发验证邮件') } finally { setResending(false) }
  }
  const changeWay = async (validate: string) => {
    if (!chalRow) return
    await api.post(`/paidcert/orders/${chalRow.id}/check-way`, { validate })
    toast.success(`已切换为${validateLabel(validate)}，请刷新挑战获取新验证数据`)
    updateOrder(chalRow.id, { validate })
    void refreshChallenge({ ...chalRow, validate })
  }

  return {
    balanceText, orders, loading, loadBalance, loadOrders, syncOrder, importCert, downloadZip, cancelOrder, removeLocal,
    prodDlg, setProdDlg, prodFilter, setProdFilter, products, loadingProducts, quoteText, loadProducts, openProducts,
    orderDlg, setOrderDlg, submitting, quoting, curProd, curProdName, curAuditType, orderForm, updateOrderForm, extra, setExtra,
    quoteProduct, startOrder, doQuote, submitOrder, chalDlg, closeChallenge, chalRow, chalData, rawChal, chalLoading,
    verifying, syncing, writing, emailDomain, setEmailDomain, emailList, emailSuffix, setEmailSuffix, resending, dnsRecords,
    openChallenge, refreshChallenge: () => void refreshChallenge(), writeDNS, verifyOrder, loadEmails, resendEmail, changeWay,
    productField, productFilterOptions: [{ value: '', label: '全部' }, { value: 'DV', label: 'DV（域名型）' }, { value: 'OV', label: 'OV（企业型）' }, { value: 'EV', label: 'EV（增强型）' }],
    monthOptions: [1, 3, 6, 12, 24, 36].map((month) => ({ value: String(month), label: `${month} 个月` })),
    emailOptions: emailList.map((email) => ({ value: email, label: email }))
  }
}
