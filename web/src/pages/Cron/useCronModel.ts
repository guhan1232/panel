import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

export interface CronTask {
  id: number
  name: string
  type: string
  spec: string
  command?: string
  params?: string
  enabled?: boolean
  next_run?: string
  last_status?: string
  timeout_sec: number | null
  concurrent?: boolean
  notify_fail: number | null
  node_id: number
}

export interface CronNode {
  id: number
  name: string
  online: boolean
}

export interface CronForm {
  id: number
  name: string
  type: string
  spec: string
  command: string
  source: string
  keep: number | null
  url: string
  db_engine: string
  db_name: string
  pattern: string
  size_mb: number | null
  keep_days: number | null
  prune_mode: string
  keep_minutes: number | null
  timeout_sec: number | null
  concurrent: boolean
  notify_fail: number | null
  node_id: number
}

export type CronFormKey = keyof CronForm
export type CronFormValue = string | number | boolean | null

export interface TaskLogRow {
  id: number
  status: string
  trigger: string
  start_at?: string
  cost_ms?: number | null
  exit_code?: number | null
}

export const typeMap: Record<string, string> = {
  shell: 'Shell 脚本', backup_dir: '目录备份', visit_url: '访问 URL',
  backup_db: '数据库备份', log_rotate: '日志切割', sys_update: '系统更新', docker_prune: 'Docker 清理'
}
export const typeLabel = (type: string) => typeMap[type] || type
export const typeOptions = Object.entries(typeMap).map(([value, label]) => ({ value, label }))
export const dbEngineOptions = [
  { label: 'MySQL', value: 'mysql' },
  { label: 'PostgreSQL', value: 'pg' }
]
export const pruneModeOptions = [
  { label: '仅未使用镜像（安全）', value: 'images' },
  { label: '深度清理（镜像+已停容器+网络+卷）', value: 'all' }
]

export const cronPresets = [
  { k: '每分钟', v: '* * * * *' },
  { k: '每5分钟', v: '*/5 * * * *' },
  { k: '每小时', v: '0 * * * *' },
  { k: '每天 03:00', v: '0 3 * * *' },
  { k: '每周日 03:00', v: '0 3 * * 0' },
  { k: '每月1日 03:00', v: '0 3 1 * *' }
]

const emptyForm = (): CronForm => ({
  id: 0, name: '', type: 'shell', spec: '*/5 * * * *', command: '', source: '', keep: 1, url: '',
  db_engine: 'mysql', db_name: '', pattern: '', size_mb: 50, keep_days: 30, prune_mode: 'images',
  keep_minutes: 1440, timeout_sec: 0, concurrent: false, notify_fail: 0, node_id: 0
})

export function useCronModel() {
  const [tasks, setTasks] = useState<CronTask[]>([])
  const [loading, setLoading] = useState(false)
  const [dlgOpen, setDlgOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [form, setForm] = useState<CronForm>(emptyForm)
  const [errors, setErrors] = useState<Record<string, string>>({})

  const [nodes, setNodes] = useState<CronNode[]>([])
  const [nodesLoaded, setNodesLoaded] = useState(false)
  const [nodesLoading, setNodesLoading] = useState(false)
  const nodesLoadingRef = useRef(false)

  const [logsOpen, setLogsOpen] = useState(false)
  const [logsTask, setLogsTask] = useState<CronTask | null>(null)
  const [logItems, setLogItems] = useState<TaskLogRow[]>([])
  const [logsLoading, setLogsLoading] = useState(false)
  const [logPage, setLogPage] = useState(1)
  const [logSize] = useState(10)
  const [logTotal, setLogTotal] = useState(0)
  const [outOpen, setOutOpen] = useState(false)
  const [outContent, setOutContent] = useState('')

  const reloadTimers = useRef<number[]>([])

  useEffect(() => () => {
    for (const timer of reloadTimers.current) window.clearTimeout(timer)
  }, [])

  async function loadNodes() {
    if (nodesLoadingRef.current) return
    nodesLoadingRef.current = true
    setNodesLoading(true)
    try {
      const list: any[] = await api.get('/nodes') as any
      setNodes(list.map((x: any) => ({ id: x.node.id, name: x.node.name, online: !!x.online })))
      setNodesLoaded(true)
    } catch {
      setNodes([])
      setNodesLoaded(false)
    } finally {
      nodesLoadingRef.current = false
      setNodesLoading(false)
    }
  }

  async function load() {
    setLoading(true)
    try {
      setTasks(await api.get('/tasks') as CronTask[])
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    const nodesTimer = window.setTimeout(() => void loadNodes(), 0)
    const loadTimer = window.setTimeout(() => void load(), 0)
    return () => { window.clearTimeout(nodesTimer); window.clearTimeout(loadTimer) }
  }, [])

  const nodeIssue = (() => {
    if (!form.node_id) return ''
    if (nodesLoading) return '正在验证原执行节点。'
    if (!nodesLoaded) return '节点列表读取失败，无法确认原执行节点。'
    if (!nodes.some((nd) => nd.id === form.node_id)) return `原执行节点 #${form.node_id} 已失效。`
    return ''
  })()

  const enabledCount = tasks.filter((t) => t.enabled).length
  const disabledCount = tasks.length - enabledCount
  const abnormalCount = tasks.filter((t) => t.last_status === 'failed' || t.last_status === 'timeout').length
  const filtered = (() => {
    const q = keyword.trim().toLowerCase()
    if (!q) return tasks
    return tasks.filter((t) =>
      [t.name, t.spec, typeLabel(t.type)].some((v) => String(v ?? '').toLowerCase().includes(q))
    )
  })()
  const listSummary = keyword.trim()
    ? `${filtered.length} / ${tasks.length} 条`
    : `${tasks.length} 条 · ${enabledCount} 启用`

  const updateForm = (key: CronFormKey, value: CronFormValue) => {
    setForm((current) => ({ ...current, [key]: value }))
  }

  function clearErrors() {
    setErrors({})
  }

  /** 表单自校验：必填文本 + 数值不能为空（空值会以 null 提交给后端） */
  function validate(): boolean {
    const next: Record<string, string> = {}
    if (!form.name.trim()) next.name = '请填写任务名称'
    if (!form.spec.trim()) next.spec = '请填写执行周期'
    if (form.type === 'shell' && !form.command.trim()) next.command = '请填写脚本内容'
    if (form.type === 'backup_dir') {
      if (!form.source.trim()) next.source = '请填写备份目录'
      if (form.keep == null) next.keep = '请填写保留份数'
    }
    if (form.type === 'visit_url' && !form.url.trim()) next.url = '请填写访问 URL'
    if (form.type === 'backup_db') {
      if (!form.db_name.trim()) next.db_name = '请填写数据库名'
      if (form.keep == null) next.keep = '请填写保留份数'
    }
    if (form.type === 'log_rotate') {
      if (!form.pattern.trim()) next.pattern = '请填写日志匹配'
      if (form.size_mb == null) next.size_mb = '请填写切割阈值'
      if (form.keep_days == null) next.keep_days = '请填写保留天数'
    }
    if (form.type === 'docker_prune' && form.keep_minutes == null) next.keep_minutes = '请填写保留窗口'
    if (form.timeout_sec == null) next.timeout_sec = '请填写超时时间'
    if (form.notify_fail == null) next.notify_fail = '请填写失败告警次数'
    if (Object.keys(next).length) {
      setErrors(next)
      toast.warning('请先补全标红的必填项')
      return false
    }
    clearErrors()
    return true
  }

  const openCreate = () => {
    setForm(emptyForm())
    clearErrors()
    setDlgOpen(true)
  }

  const openEdit = (row: CronTask) => {
    void loadNodes()
    setForm(() => {
      const base: CronForm = {
        ...emptyForm(),
        id: row.id, name: row.name, type: row.type, spec: row.spec, command: row.command || '',
        node_id: row.node_id ?? 0, timeout_sec: row.timeout_sec, concurrent: !!row.concurrent, notify_fail: row.notify_fail
      }
      try {
        const p = row.params ? JSON.parse(row.params) : {}
        base.source = p.source || ''
        base.keep = p.keep ?? 1
        base.url = p.url || ''
        base.db_engine = p.engine || 'mysql'
        base.db_name = p.database || ''
        base.pattern = p.pattern || ''
        base.size_mb = p.size_mb || 50
        base.keep_days = p.keep_days || 30
        base.prune_mode = p.mode || 'images'
        base.keep_minutes = p.keep_minutes || 1440
      } catch {
        /* ignore */
      }
      return base
    })
    clearErrors()
    setDlgOpen(true)
  }

  function payload() {
    const base: any = { name: form.name, type: form.type, spec: form.spec, timeout_sec: form.timeout_sec, concurrent: form.concurrent, notify_fail: form.notify_fail, node_id: form.node_id }
    if (form.type === 'shell') base.command = form.command
    else if (form.type === 'backup_dir') base.params = JSON.stringify({ source: form.source, keep: form.keep })
    else if (form.type === 'visit_url') base.params = JSON.stringify({ url: form.url })
    else if (form.type === 'backup_db') base.params = JSON.stringify({ engine: form.db_engine, database: form.db_name, keep: form.keep })
    else if (form.type === 'log_rotate') base.params = JSON.stringify({ pattern: form.pattern, size_mb: form.size_mb, keep_days: form.keep_days })
    else if (form.type === 'docker_prune') base.params = JSON.stringify({ mode: form.prune_mode || 'images', keep_minutes: form.keep_minutes || 1440 })
    return base
  }

  const save = async () => {
    if (saving) return
    if (nodeIssue) { toast.warning(nodeIssue); return }
    if (!validate()) return
    setSaving(true)
    try {
      if (form.id) await api.put(`/tasks/${form.id}`, payload())
      else await api.post('/tasks', payload())
      setDlgOpen(false)
      toast.success('已保存')
      void load()
    } finally {
      setSaving(false)
    }
  }

  const toggle = async (row: CronTask) => {
    await api.post(`/tasks/${row.id}/toggle`)
    void load()
  }

  const runNow = async (row: CronTask) => {
    await api.post(`/tasks/${row.id}/run`)
    toast.success('已触发执行')
    reloadTimers.current.push(window.setTimeout(() => void load(), 800))
  }

  const del = async (row: CronTask) => {
    try {
      await confirmBox({
        title: '删除任务',
        content: `确认删除任务「${row.name}」？执行历史将一并删除`,
        okText: '删除',
        cancelText: '取消',
        danger: true
      })
    } catch {
      return
    }
    await api.delete(`/tasks/${row.id}`)
    void load()
  }

  const openLogs = (row: CronTask) => {
    setLogsTask(row)
    setLogsOpen(true)
    setLogPage(1)
    // 日志按新任务重查：先落状态再请求
    reloadTimers.current.push(window.setTimeout(() => void loadLogsForRow(row, 1), 0))
  }

  async function loadLogsForRow(row: CronTask, page: number) {
    setLogsLoading(true)
    try {
      const d: any = await api.get(`/tasks/${row.id}/logs`, { params: { page, size: logSize } })
      setLogItems(d.items || [])
      setLogTotal(d.total || 0)
    } finally {
      setLogsLoading(false)
    }
  }

  const changeLogPage = (page: number) => {
    setLogPage(page)
    if (logsTask) void loadLogsForRow(logsTask, page)
  }

  const refreshLogs = () => {
    if (logsTask) void loadLogsForRow(logsTask, logPage)
  }

  const viewLog = async (row: TaskLogRow) => {
    const d: any = await api.get(`/task-logs/${row.id}`)
    setOutContent(d.output || '（无输出）')
    setOutOpen(true)
  }

  const stopRun = async () => {
    if (!logsTask) return
    await api.delete(`/tasks/${logsTask.id}/running`)
    toast.success('已发送终止信号')
    reloadTimers.current.push(window.setTimeout(() => { if (logsTask) void loadLogsForRow(logsTask, logPage) }, 800))
  }

  return {
    tasks,
    filtered,
    loading,
    keyword,
    setKeyword,
    listSummary,
    enabledCount,
    disabledCount,
    abnormalCount,
    dlgOpen,
    setDlgOpen,
    saving,
    form,
    errors,
    updateForm,
    nodes,
    nodesLoaded,
    nodesLoading,
    nodeIssue,
    loadNodes,
    load,
    openCreate,
    openEdit,
    save,
    toggle,
    runNow,
    del,
    openLogs,
    logsOpen,
    setLogsOpen,
    logsTask,
    logItems,
    logsLoading,
    logPage,
    logSize,
    logTotal,
    changeLogPage,
    refreshLogs,
    outOpen,
    setOutOpen,
    outContent,
    viewLog,
    stopRun
  }
}
