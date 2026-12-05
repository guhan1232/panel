import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'
import { fmtTime } from '../../utils'

export interface AlertRule {
  id: number
  name: string
  metric: string
  op: string
  threshold: number
  duration_min: number
  cooldown_min: number
  node_id?: number
  enabled: boolean
  last_fired_at?: string
  created_at?: string
}

export interface AlertEvent {
  id: number
  rule_name: string
  metric: string
  value: number | string
  message: string
  created_at: string
}

export interface AlertRuleForm {
  id: number
  name: string
  metric: string
  op: string
  threshold: number | null
  duration_min: number | null
  cooldown_min: number | null
  node_id: number
  enabled: boolean
}

export const metricMap: Record<string, string> = {
  cpu: 'CPU 使用率(%)', mem: '内存使用率(%)', disk: '磁盘使用率(%)', load1: '1分钟负载'
}
export const metricLabel = (metric: string) => metricMap[metric] || metric
export const metricOptions = Object.entries(metricMap).map(([value, label]) => ({ value, label }))
export const opOptions = [
  { label: '大于 >', value: '>' },
  { label: '小于 <', value: '<' }
]

const emptyForm = (): AlertRuleForm => ({
  id: 0, name: '', metric: 'cpu', op: '>', threshold: 90, duration_min: 3, cooldown_min: 30, node_id: 0, enabled: false
})

export interface RemoteNode {
  id: number
  name: string
}

export function useAlertsModel() {
  const [rules, setRules] = useState<AlertRule[]>([])
  const [nodes, setNodes] = useState<RemoteNode[]>([])
  const [events, setEvents] = useState<AlertEvent[]>([])
  const [loading, setLoading] = useState(false)
  const [eLoading, setELoading] = useState(false)
  const [ePage, setEPage] = useState(1)
  const [eSize] = useState(10)
  const [eTotal, setETotal] = useState(0)
  const [dlgOpen, setDlgOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [form, setForm] = useState<AlertRuleForm>(emptyForm)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const reloadTimers = useRef<number[]>([])

  useEffect(() => () => {
    for (const timer of reloadTimers.current) window.clearTimeout(timer)
  }, [])

  const loadEvents = useCallback(async (page = 1) => {
    setELoading(true)
    try {
      const d: any = await api.get('/alerts/events', { params: { page, size: eSize } })
      setEvents(d.items || [])
      setETotal(d.total || 0)
    } finally {
      setELoading(false)
    }
  }, [eSize])

  const loadNodes = useCallback(async () => {
    try {
      const list: any[] = await api.get('/nodes') as any
      // 过滤回环节点（agent 经 127.0.0.1/::1 回连 = 面板本机自身，与「本机」选项重复）
      setNodes(list
        .filter((x: any) => x.node.ip !== '127.0.0.1' && x.node.ip !== '::1')
        .map((x: any) => ({ id: x.node.id, name: x.node.name })))
    } catch {
      setNodes([])
    }
  }, [])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      setRules(await api.get('/alerts/rules') as AlertRule[])
    } finally {
      setLoading(false)
    }
    void loadNodes()
    void loadEvents()
  }, [loadEvents, loadNodes])

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0)
    return () => window.clearTimeout(timer)
  }, [load])

  const enabledCount = rules.filter((rule) => rule.enabled).length
  const disabledCount = rules.length - enabledCount
  const lastFired = (() => {
    let latest = ''
    for (const rule of rules) if (rule.last_fired_at && String(rule.last_fired_at) > latest) latest = String(rule.last_fired_at)
    return fmtTime(latest || null)
  })()
  const filtered = (() => {
    const q = keyword.trim().toLowerCase()
    if (!q) return rules
    return rules.filter((rule) =>
      [rule.name, metricLabel(rule.metric)].some((v) => String(v ?? '').toLowerCase().includes(q))
    )
  })()
  const listSummary = keyword.trim()
    ? `${filtered.length} / ${rules.length} 条`
    : `${rules.length} 条 · ${enabledCount} 启用`

  const updateForm = (key: keyof AlertRuleForm, value: string | number | boolean | null) => {
    setForm((current) => ({ ...current, [key]: value }))
  }

  const openCreate = () => {
    setForm(emptyForm())
    setErrors({})
    setDlgOpen(true)
  }

  const openEdit = (row: AlertRule) => {
    // 只取表单字段：其余列（last_fired_at / created_at 等）不应回写到请求体
    setForm({
      ...emptyForm(),
      id: row.id, name: row.name, metric: row.metric, op: row.op, threshold: row.threshold,
      duration_min: row.duration_min, cooldown_min: row.cooldown_min,
      node_id: row.node_id ?? 0, enabled: !!row.enabled
    })
    setErrors({})
    setDlgOpen(true)
  }

  const validate = (): boolean => {
    const next: Record<string, string> = {}
    if (!form.name.trim()) next.name = '请填写规则名称'
    if (form.threshold == null) next.threshold = '请填写阈值'
    if (form.duration_min == null) next.duration_min = '请填写持续时间'
    if (form.cooldown_min == null) next.cooldown_min = '请填写冷却时间'
    if (Object.keys(next).length) {
      setErrors(next)
      toast.warning('请先补全标红的必填项')
      return false
    }
    setErrors({})
    return true
  }

  const save = async () => {
    if (saving) return
    if (!validate()) return
    setSaving(true)
    try {
      if (form.id) await api.put(`/alerts/rules/${form.id}`, { ...form })
      else await api.post('/alerts/rules', { ...form })
      setDlgOpen(false)
      toast.success('已保存')
      void load()
    } finally {
      setSaving(false)
    }
  }

  const toggle = async (row: AlertRule) => {
    await api.post(`/alerts/rules/${row.id}/toggle`)
    void load()
  }

  const del = async (row: AlertRule) => {
    try {
      await confirmBox({
        title: '删除',
        content: `确认删除规则「${row.name}」？`,
        okText: '删除',
        cancelText: '取消',
        danger: true
      })
    } catch {
      return
    }
    await api.delete(`/alerts/rules/${row.id}`)
    void load()
  }

  const changeEventPage = (page: number) => {
    setEPage(page)
    void loadEvents(page)
  }

  return {
    rules,
    filtered,
    nodes,
    events,
    loading,
    eLoading,
    ePage,
    eSize,
    eTotal,
    keyword,
    setKeyword,
    listSummary,
    enabledCount,
    disabledCount,
    lastFired,
    dlgOpen,
    setDlgOpen,
    saving,
    form,
    errors,
    updateForm,
    load,
    loadEvents,
    changeEventPage,
    openCreate,
    openEdit,
    save,
    toggle,
    del
  }
}
