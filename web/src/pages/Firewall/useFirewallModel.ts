import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

export interface FirewallRule {
  id: number
  protocol: string
  ports: string
  source: string
  action: string
  direction: string
  remark: string
  auto?: boolean
}

export interface FirewallStatus {
  tool: string
  enabled: boolean
  anti_scan: boolean
  message?: string
  /** 系统原生防火墙（nftables/iptables），仅 tool=none 时返回 */
  native_tool?: string
  native_active?: boolean
  /** 本机无任何生效防火墙规则 → 端口层面直接放行，仅 tool=none 时返回 */
  direct_open?: boolean
  /** 云服务商（华为云/阿里云/腾讯云等），仅 tool=none 时返回 */
  cloud?: string
}

export interface FirewallForm {
  protocol: string
  ports: string
  sourceMode: string
  source: string
  action: string
  direction: string
  remark: string
}

export const protocolOptions = [
  { label: 'TCP', value: 'tcp' },
  { label: 'UDP', value: 'udp' }
]
export const actionOptions = [
  { label: '放行', value: 'accept' },
  { label: '阻止', value: 'deny' }
]
export const sourceModeOptions = [
  { label: '所有IP', value: 'all' },
  { label: '指定IP/网段', value: 'custom' }
]
export const directionOptions = [
  { label: '入站(默认)', value: 'in' },
  { label: '出站', value: 'out' }
]

const emptyForm = (): FirewallForm => ({
  protocol: 'tcp', ports: '', sourceMode: 'all', source: '', action: 'accept', direction: 'in', remark: ''
})

export function useFirewallModel() {
  const [fw, setFw] = useState<FirewallStatus>({ tool: 'none', enabled: false, anti_scan: false, message: '' })
  const [rules, setRules] = useState<FirewallRule[]>([])
  const [loading, setLoading] = useState(false)
  const [installing, setInstalling] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const [switching, setSwitching] = useState(false)
  const [antiScanning, setAntiScanning] = useState(false)
  const [addOpen, setAddOpen] = useState(false)
  const [importOpen, setImportOpen] = useState(false)
  const [importText, setImportText] = useState('')
  const [form, setForm] = useState<FirewallForm>(emptyForm)
  const [errors, setErrors] = useState({ ports: '', source: '' })
  // load 竞态保护：操作后快速连点/并发刷新时，仅允许最新一次请求回填状态
  const loadSeq = useRef(0)

  const load = useCallback(async () => {
    const seq = ++loadSeq.current
    setLoading(true)
    try {
      const [status, ruleRows] = await Promise.all([
        api.get('/firewall/status') as Promise<FirewallStatus>,
        api.get('/firewall/rules') as Promise<FirewallRule[]>
      ])
      if (seq !== loadSeq.current) return
      setFw({
        tool: status.tool,
        enabled: !!status.enabled,
        anti_scan: !!status.anti_scan,
        message: status.message || '',
        native_tool: status.native_tool || '',
        native_active: !!status.native_active,
        direct_open: !!status.direct_open,
        cloud: status.cloud || ''
      })
      setRules(Array.isArray(ruleRows) ? ruleRows : [])
    } finally {
      if (seq === loadSeq.current) setLoading(false)
    }
  }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0)
    return () => window.clearTimeout(timer)
  }, [load])

  const updateForm = (key: keyof FirewallForm, value: string) => {
    setForm((current) => ({ ...current, [key]: value }))
  }

  const openAdd = () => {
    setForm(emptyForm())
    setErrors({ ports: '', source: '' })
    setAddOpen(true)
  }

  const submitAdd = async () => {
    let portsError = ''
    let sourceError = ''
    if (!form.ports.trim()) portsError = '请输入端口'
    if (form.sourceMode === 'custom' && !form.source.trim()) sourceError = '请填写来源 IP/网段'
    setErrors({ ports: portsError, source: sourceError })
    if (portsError || sourceError) {
      toast.warning(portsError || sourceError)
      return
    }
    await api.post('/firewall/rule', {
      protocol: form.protocol,
      ports: form.ports.trim(),
      source: form.sourceMode === 'custom' ? form.source.trim() : '',
      action: form.action,
      direction: form.direction,
      remark: form.remark.trim()
    })
    toast.success('规则已添加并生效')
    setAddOpen(false)
    void load()
  }

  const delRule = async (row: FirewallRule) => {
    try {
      await confirmBox({
        title: '删除规则',
        content: `确认删除规则「${row.protocol.toUpperCase()} ${row.ports}」？`,
        okText: '删除',
        cancelText: '取消',
        danger: true
      })
    } catch {
      return
    }
    await api.delete('/firewall/rule/' + row.id)
    toast.success('已删除')
    void load()
  }

  const doImport = async () => {
    let list: unknown
    try {
      list = JSON.parse(importText)
    } catch {
      toast.warning('JSON 格式不正确')
      return
    }
    if (!Array.isArray(list) || !list.length) {
      toast.warning('内容应为非空 JSON 数组')
      return
    }
    const r: any = await api.post('/firewall/rules/import', { rules: list }, { timeout: 300000 })
    toast.success(r?.message || '导入完成')
    setImportOpen(false)
    setImportText('')
    void load()
  }

  const exportRules = () => {
    const blob = new Blob([JSON.stringify(rules.map((row) => ({
      protocol: row.protocol, ports: row.ports, source: row.source, action: row.action, direction: row.direction, remark: row.remark
    })), null, 2)], { type: 'application/json' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = 'clupanel-firewall-rules.json'
    a.click()
    URL.revokeObjectURL(a.href)
  }

  const syncRules = async () => {
    try {
      await confirmBox({
        title: '同步规则',
        content: '将面板托管的全部规则重新下发到防火墙（防自锁端口自动保留），继续？',
        okText: '同步',
        cancelText: '取消'
      })
    } catch {
      return
    }
    setSyncing(true)
    try {
      const r: any = await api.post('/firewall/sync', {}, { timeout: 600000 })
      toast.success(r?.message || '同步完成')
      void load()
    } finally {
      setSyncing(false)
    }
  }

  const toggleAntiScan = async () => {
    if (antiScanning) return
    const enable = !fw.anti_scan
    setAntiScanning(true)
    try {
      const r: any = await api.post('/firewall/anti-scan', { enabled: enable }, { timeout: 300000 })
      toast.success(r?.message || (enable ? '防扫描已开启' : '防扫描已关闭'))
    } finally {
      setAntiScanning(false)
      void load()
    }
  }

  const switchFw = async (value: boolean) => {
    if (switching) return
    setSwitching(true)
    setFw((cur) => ({ ...cur, enabled: value })) // 乐观更新：开关立即翻转，不等后端命令跑完
    try {
      const r: any = await api.post('/firewall/switch', { enabled: value }, { timeout: 180000 })
      toast.success(r?.message || (value ? '防火墙已启用' : '防火墙已关闭'))
    } finally {
      setSwitching(false)
      void load() // 以服务器真实状态为准回填；失败时命令可能已部分生效，同样刷新
    }
  }

  const installFw = async () => {
    setInstalling(true)
    try {
      const r: any = await api.post('/firewall/install', {}, { timeout: 620000 })
      toast.success(r?.message || '安装完成')
      await load()
    } finally {
      setInstalling(false)
    }
  }

  // 云场景语义：云服务器的出入站由平台层安全组控制，本机没装 ufw/firewalld
  // 不等于"没有防火墙"——状态标签降级为 warn 并区分表述
  const onCloud = fw.tool === 'none' && !!fw.cloud
  // 端口直通：本机无任何生效防火墙规则，端口层面直接放行——未装防火墙云机的
  // 常态，展示为正常状态而非红色警示
  const directOpen = fw.tool === 'none' && fw.direct_open === true
  const toolLabel = (() => {
    if (fw.tool !== 'none') {
      if (fw.tool === 'firewalld') return fw.enabled ? 'firewalld 运行中' : 'firewalld 未运行'
      return fw.enabled ? 'ufw 已启用' : 'ufw 未启用'
    }
    if (directOpen) return onCloud ? '端口直通 · 云安全组管控' : '端口直通 · 未安装防火墙'
    return onCloud ? `${fw.cloud}未装系统防火墙` : '未检测到防火墙'
  })()
  const statusTone: 'info' | 'ok' | 'warn' | 'danger' | 'neutral' = (() => {
    if (fw.tool !== 'none') return fw.enabled ? 'ok' : 'warn'
    if (directOpen) return onCloud ? 'ok' : 'neutral'
    return onCloud ? 'warn' : 'danger'
  })()

  const backendNote = fw.tool === 'ufw'
    ? 'ufw（Debian/Ubuntu）'
    : fw.tool === 'firewalld'
      ? 'firewalld（RHEL）'
      : fw.message || ''

  return {
    fw,
    rules,
    loading,
    installing,
    syncing,
    switching,
    antiScanning,
    toolLabel,
    statusTone,
    directOpen,
    backendNote,
    addOpen,
    setAddOpen,
    form,
    errors,
    updateForm,
    importOpen,
    setImportOpen,
    importText,
    setImportText,
    openAdd,
    submitAdd,
    delRule,
    doImport,
    exportRules,
    syncRules,
    toggleAntiScan,
    switchFw,
    installFw,
    load
  }
}
