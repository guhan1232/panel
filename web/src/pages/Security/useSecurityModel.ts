import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { toast, confirmBox } from '../../feedback'
import { authStore } from '../../app/stores/auth'
import { useStore } from '../../app/stores/react'

export interface VulnFinding {
  id: number
  component: string
  version?: string
  kind?: string
  severity: string
  cvss?: number
  cve_ids?: string
  title?: string
  note?: string
  fix?: string
  source?: string
  ecosystem?: string
  ignored?: boolean
}

export interface ScanSummary {
  component_count?: number
  high_count?: number
  med_count?: number
  low_count?: number
  started_at?: string
  finished_at?: string
  status?: string
  error?: string
  step?: string
  osv_attempted?: boolean
  osv_ok?: boolean
  summary?: string
}

export interface ScanHistoryRow {
  started_at?: string
  status: string
  component_count: number
  high_count: number
  med_count: number
  low_count: number
  osv_attempted?: boolean
  osv_ok?: boolean
  summary?: string
}

export interface FixJobState {
  running: boolean
  step: string
  lines: string[]
  summary: string
  total: number
  upgraded: number
  no_fix: number
  failed: number
  finished: boolean
}

export interface AiForm {
  enabled: boolean
  preset: string
  base_url: string
  api_key: string
  model: string
  timeout_sec: number
}

export interface AutoForm {
  enabled: boolean
  freq: string
  weekday: number
  hour: number
  last_auto: string
}

export const sevOptions = [
  { label: '全部', value: '' },
  { label: '高危', value: 'high' },
  { label: '中危', value: 'medium' },
  { label: '低危', value: 'low' }
]

export const freqOptions = [
  { label: '每天', value: 'daily' },
  { label: '每周', value: 'weekly' }
]

const weekdayNames = ['周日', '周一', '周二', '周三', '周四', '周五', '周六']
export const weekdayOptions = weekdayNames.map((name, index) => ({ label: name, value: String(index) }))

export const kindMap: Record<string, string> = {
  system_pkg: '系统包', docker_image: 'Docker 镜像', runtime: '运行时', app: '应用',
  kernel: '内核', service: '服务', library: '库', panel: '面板'
}
export const kindLabel = (kind: string) => kindMap[kind] || kind
export const sevTone = (severity: string): 'ok' | 'warn' | 'danger' | 'info' | 'neutral' =>
  severity === 'high' ? 'danger' : severity === 'medium' ? 'warn' : 'neutral'
export const sevLabel = (severity: string) =>
  severity === 'high' ? '高危' : severity === 'medium' ? '中危' : '低危'

export function cveList(ids?: string, max = 50): string[] {
  return (ids || '').split(',').filter(Boolean).slice(0, max)
}
export function cveCount(ids?: string): number {
  return (ids || '').split(',').filter(Boolean).length
}
export function openCve(cve: string) {
  window.open(`https://nvd.nist.gov/vuln/detail/${cve}`, '_blank', 'noopener')
}

export function useSecurityModel() {
  const auth = useStore(authStore)

  const [scan, setScan] = useState<ScanSummary | null>(null)
  const [aiReady, setAiReady] = useState(true)
  const [loaded, setLoaded] = useState(false)
  const [rows, setRows] = useState<VulnFinding[]>([])
  const [historyRows, setHistoryRows] = useState<ScanHistoryRow[]>([])
  const [loadingRows, setLoadingRows] = useState(false)
  const [sevFilter, setSevFilter] = useState('')
  const [showIgnored, setShowIgnored] = useState(false)
  const [detailOpen, setDetailOpen] = useState(false)
  const [detail, setDetail] = useState<VulnFinding | null>(null)

  const [scanning, setScanning] = useState(false)
  const [scanStep, setScanStep] = useState('')
  const pollTimer = useRef<number | null>(null)
  const scanGen = useRef(0) // WEB-20：扫描流程代次——卸载/重启流程后迟到响应不再新建 timer
  const mounted = useRef(true)
  const stopPoll = () => {
    if (pollTimer.current) { window.clearInterval(pollTimer.current); pollTimer.current = null }
  }

  const [fixOpen, setFixOpen] = useState(false)
  const [fixJob, setFixJob] = useState<FixJobState>({
    running: false, step: '', lines: [], summary: '', total: 0, upgraded: 0, no_fix: 0, failed: 0, finished: false
  })
  const fixTimer = useRef<number | null>(null)
  const stopFixPoll = () => {
    if (fixTimer.current) { window.clearInterval(fixTimer.current); fixTimer.current = null }
  }

  const [presets, setPresets] = useState<any[]>([])
  const [aiMasked, setAiMasked] = useState('')
  const [aiForm, setAiForm] = useState<AiForm>({ enabled: false, preset: 'custom', base_url: '', api_key: '', model: '', timeout_sec: 120 })
  const [autoForm, setAutoForm] = useState<AutoForm>({ enabled: false, freq: 'daily', weekday: 0, hour: 3, last_auto: '' })
  const [savingCfg, setSavingCfg] = useState(false)
  const [testingAI, setTestingAI] = useState(false)
  const [testingOSV, setTestingOSV] = useState(false)

  const updateAiForm = (key: keyof AiForm, value: string | number | boolean) => {
    setAiForm((current) => ({ ...current, [key]: value }))
  }
  const updateAutoForm = (key: keyof AutoForm, value: string | number | boolean) => {
    setAutoForm((current) => ({ ...current, [key]: value }))
  }

  async function loadFindings(severity = '', ignored = false) {
    setLoadingRows(true)
    try {
      const d: any = await api.get('/vulnscan/findings', {
        params: { severity: severity || undefined, ignored: ignored ? 1 : undefined }
      })
      setRows(d.rows || [])
    } finally {
      setLoadingRows(false)
    }
  }

  async function loadHistory() {
    try {
      const d: any = await api.get('/vulnscan/history')
      setHistoryRows(d.rows || [])
    } catch { /* 静默 */ }
  }

  async function pollStatus(silent = false) {
    try {
      const d: any = await api.get('/vulnscan/status')
      if (d.status === 'running') {
        setScanning(true)
        setScanStep(d.step || '')
        return
      }
      stopPoll()
      setScanning(false)
      setScanStep('')
      if (silent) return
      if (d.status === 'failed') toast.error('扫描失败：' + (d.error || '未知原因'))
      else if (d.status === 'done') toast.success('扫描完成')
      loadAll()
    } catch { /* 状态拉取失败不打断轮询 */ }
  }

  async function loadSummary() {

    try {
      const d: any = await api.get('/vulnscan/summary')
      // WEB-20：卸载后返回不再写状态或新建 timer（此前 stopPoll 已跑过，新 timer 泄漏）
      if (!mounted.current) return
      setScan(d.scan || null)
      setAiReady(!!d.ai_ready)
      setLoaded(true)
      if (d.scan && d.scan.status === 'running' && !pollTimer.current) {
        setScanning(true)
        setScanStep(d.scan.step || '')
        pollTimer.current = window.setInterval(() => void pollStatus(), 2000)
      }
    } catch {
      if (mounted.current) setLoaded(true)
    }
  }

  function loadAll() {
    void loadSummary()
    void loadFindings(sevFilter, showIgnored)
    void loadHistory()
  }

  const runScan = async () => {

    try {
      await api.post('/vulnscan/run')
    } catch {
      return
    }
    // WEB-20：卸载后返回不再新建 timer（新 timer 无 cleanup 会泄漏轮询）
    if (!mounted.current) return
    setScanning(true)
    setScanStep('排队中')
    if (!pollTimer.current) pollTimer.current = window.setInterval(() => void pollStatus(), 2000)
  }

  const changeSevFilter = (value: string) => {
    setSevFilter(value)
    void loadFindings(value, showIgnored)
  }

  const changeShowIgnored = (value: boolean) => {
    setShowIgnored(value)
    void loadFindings(sevFilter, value)
  }

  const toggleIgnore = async (row: VulnFinding) => {
    try {
      await api.post(`/vulnscan/findings/${row.id}/ignore`, { ignored: !row.ignored })
      toast.success(row.ignored ? '已恢复' : '已忽略')
      void loadFindings(sevFilter, showIgnored)
    } catch { /* 失败提示已由拦截器弹出 */ }
  }

  const openDetail = (row: VulnFinding) => {
    setDetail(row)
    setDetailOpen(true)
  }

  async function loadCfg() {
    try {
      const d: any = await api.get('/vulnscan/config')
      setPresets(d.presets || [])
      setAiForm({
        enabled: !!d.ai?.enabled, preset: d.ai?.preset || 'custom', base_url: d.ai?.base_url || '',
        api_key: '', model: d.ai?.model || '', timeout_sec: d.ai?.timeout_sec || 120
      })
      setAiMasked(d.ai?.api_key_masked || '')
      setAutoForm({
        enabled: !!d.auto?.enabled, freq: d.auto?.freq || 'daily', weekday: d.auto?.weekday ?? 0,
        hour: d.auto?.hour ?? 3, last_auto: d.auto?.last_auto || ''
      })
    } catch { /* 非 admin 已被路由层隐藏 */ }
  }

  const applyPreset = () => {
    setAiForm((current) => {
      const p = presets.find((x: any) => x.key === current.preset)
      if (p && current.preset !== 'custom') {
        return { ...current, base_url: p.base_url, model: current.model || p.model }
      }
      return current
    })
  }

  const saveCfg = async () => {
    setSavingCfg(true)
    try {
      const payload: any = { auto: { ...autoForm } }
      payload.ai = { ...aiForm }
      if (!aiForm.api_key) delete payload.ai.api_key
      await api.put('/vulnscan/config', payload)
      toast.success('设置已保存')
      void loadCfg()
      void loadSummary()
    } catch { /* 失败提示已由拦截器弹出 */ } finally {
      setSavingCfg(false)
    }
  }

  const testAI = async () => {
    setTestingAI(true)
    try {
      const body: any = { preset: aiForm.preset, base_url: aiForm.base_url, model: aiForm.model }
      if (aiForm.api_key) body.api_key = aiForm.api_key
      const d: any = await api.post('/vulnscan/ai/test', body)
      toast.success(`AI 连接正常（模型 ${d.model}）`)
    } catch { /* 失败提示已由拦截器弹出 */ } finally {
      setTestingAI(false)
    }
  }

  const testOSV = async () => {
    setTestingOSV(true)
    try {
      const d: any = await api.post('/vulnscan/osv/test', {})
      toast.success(`OSV 数据源连通正常（${d.latency_ms}ms）`)
    } catch { /* 失败提示已由拦截器弹出 */ } finally {
      setTestingOSV(false)
    }
  }

  const fixableCount = rows.filter((row) => row.kind === 'system_pkg' && !row.ignored).length

  async function pollFix(silent = false) {
    try {
      const d: any = await api.get('/vulnscan/fix/status')
      const finished = !d.running && (d.lines || []).length > 0
      setFixJob({
        running: !!d.running,
        step: d.step || '',
        lines: d.lines || [],
        summary: d.summary || '',
        total: d.total || 0,
        upgraded: d.upgraded || 0,
        no_fix: d.no_fix || 0,
        failed: d.failed || 0,
        finished
      })
      if (finished) {
        stopFixPoll()
        if (!silent) {
          if (d.failed > 0) toast.warning('升级部分完成，存在失败组件，详情见日志')
          else if (d.total > 0) toast.success('升级任务已完成')
        }
      }
    } catch { /* 拉取失败不打断轮询 */ }
  }

  const confirmFix = async (components: string[]) => {
    setFixOpen(false)
    const label = components.length ? `组件「${components.join('、')}」` : `${fixableCount} 个存在漏洞的系统包`
    try {
      await confirmBox({
        title: '确认一键升级',
        content: `将对${label}执行系统包管理器（apt/dnf）自动升级，全程可能持续数分钟。注意：内核类组件升级后需重启才能生效；升级过程中请勿在系统上手动执行 apt/dnf 操作。另外，Debian/RHEL 对部分低优先级 CVE 不回补丁——已是仓库最新版本的组件会标记「无修复版本」，升级后其发现仍会保留，属发行版策略。`,
        okText: '开始升级',
        cancelText: '取消',
        danger: true
      })
    } catch (e) {
      if (e !== 'cancel') toast.error('无法打开确认弹窗: ' + ((e as any)?.message || e))
      return
    }
    try {
      await api.post('/vulnscan/fix', components.length ? { components } : {})
    } catch { return }
    if (!mounted.current) return // WEB-20：卸载后返回不再新建 fix timer
    setFixOpen(true)
    setFixJob({ running: true, step: '', lines: [], summary: '', total: components.length || fixableCount, upgraded: 0, no_fix: 0, failed: 0, finished: false })
    stopFixPoll()
    fixTimer.current = window.setInterval(() => void pollFix(), 2000)
  }

  const openFixLog = async () => {
    setFixOpen(true)
    await pollFix(true)
  }

  useEffect(() => {
    mounted.current = true
    const timer = window.setTimeout(() => {
      loadAll()
      void pollStatus(true)
      if (auth.role === 'admin') void loadCfg()
    }, 0)
    return () => {
      // WEB-20：卸载递增代次——迟到响应不再新建 timer/轮询（ref 比对在卸载后的
      // 迟到回调里进行，cleanup 递增正是其生效机制，exhaustive-deps 属误报）
      mounted.current = false
      // eslint-disable-next-line react-hooks/exhaustive-deps
      scanGen.current++
      window.clearTimeout(timer); stopPoll(); stopFixPoll()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return {
    auth,
    scan,
    aiReady,
    loaded,
    rows,
    historyRows,
    loadingRows,
    sevFilter,
    showIgnored,
    changeSevFilter,
    changeShowIgnored,
    detailOpen,
    setDetailOpen,
    detail,
    openDetail,
    toggleIgnore,
    scanning,
    scanStep,
    runScan,
    loadAll,
    presets,
    aiMasked,
    aiForm,
    autoForm,
    updateAiForm,
    updateAutoForm,
    applyPreset,
    saveCfg,
    savingCfg,
    testAI,
    testingAI,
    testOSV,
    testingOSV,
    fixableCount,
    fixOpen,
    setFixOpen,
    fixJob,
    confirmFix,
    openFixLog
  }
}
