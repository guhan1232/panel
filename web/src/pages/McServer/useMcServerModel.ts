import { useEffect, useRef, useState, type Dispatch, type MutableRefObject, type SetStateAction } from 'react'
import api from '../../api'
import { usePage } from '../../app/page'
import { confirmBox, toast } from '../../feedback'

export interface McServerInfo {
  id: number
  name: string
  core: string
  core_version?: string
  mc_version: string
  port: number
  kind?: string
  min_mem?: number
  max_mem: number
  dir: string
  status: string
  last_exit?: string
  auto_restart?: boolean
  jvm_opts?: string
  java_path?: string
  offline_mode?: boolean
  auto_start?: boolean
  notes?: string
  [key: string]: any
}

export interface McServerItem {
  server: McServerInfo
  running: boolean
  task?: McTask | null
  uptime?: number
  [key: string]: any
}

export interface McTask {
  server_id?: number
  status: string
  step?: string
  progress?: number
  logs?: string[]
  [key: string]: any
}

export interface McCreateForm {
  name: string
  core: string
  mc_version: string
  port: number
  source: string
  java_major: number
  min_mem: number
  max_mem: number
  jvm_opts: string
  seed: string
  offline_mode: boolean
  auto_restart: boolean
  auto_start: boolean
  open_firewall: boolean
  eula: boolean
}

export type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

const emptyCreateForm = (): McCreateForm => ({
  name: '', core: 'paper', mc_version: '', port: 25565, source: 'bmclapi',
  java_major: 0, min_mem: 1024, max_mem: 2048, jvm_opts: '', seed: '',
  offline_mode: false, auto_restart: true, auto_start: false, open_firewall: true, eula: false
})

export const mcSourceOptions = [
  { value: 'bmclapi', label: 'BMCLAPI 国内加速' },
  { value: 'official', label: '官方直连' }
]

// 与后端 RecommendJava 一致的推荐规则（仅用于表单回显）
export function recommendJava(core: string, v: string): number {
  if (core === 'bds') return 0
  const m = /(\d+)\.(\d+)(?:\.(\d+))?/.exec(v || '')
  if (!m) return 21
  const a = +m[1], b = +m[2], c = m[3] ? +m[3] : 0
  if (a > 1) return 21 // 日期式新版本（26.x 等）
  if (a === 1) {
    if (b > 20 || (b === 20 && c >= 5)) return 21
    if (b >= 17) return 17
    if (b >= 13) return 11
  }
  return 8
}

export function fmtUptime(sec: number) {
  if (sec < 60) return `${sec || 0} 秒`
  if (sec < 3600) return `${Math.floor(sec / 60)} 分钟`
  return `${Math.floor(sec / 3600)} 小时 ${Math.floor((sec % 3600) / 60)} 分`
}

export function statusLabel(it: McServerItem) {
  if (it.running) return '运行中'
  if (it.task || it.server.status === 'installing') return '安装中'
  if (it.server.status === 'error') return '异常'
  return '已停止'
}

export function statusTone(it: McServerItem): Tone {
  if (it.running) return 'ok'
  if (it.task || it.server.status === 'installing') return 'info'
  if (it.server.status === 'error') return 'danger'
  return 'neutral'
}

// 轮询与 WS 回调要跨 await 读「当下」的值；ref 与 state 成对更新，state 只喂给渲染。
function useRefState<T>(initial: T): [T, MutableRefObject<T>, Dispatch<SetStateAction<T>>] {
  const [value, setValue] = useState<T>(initial)
  const ref = useRef<T>(initial)
  const set = (next: SetStateAction<T>) => {
    ref.current = typeof next === 'function' ? (next as (prev: T) => T)(ref.current) : next
    setValue(ref.current)
  }
  return [value, ref, set]
}

export function useMcServerModel() {
  const { navigate } = usePage()

  const [tab, setTab] = useState<'servers' | 'javas'>('servers')
  const [loading, loadingRef, setLoading] = useRefState(false)
  const [servers, serversRef, setServers] = useRefState<McServerItem[]>([])
  const [javas, setJavas] = useState<any[]>([])
  const [jLoading, setJLoading] = useState(false)
  const [meta, setMeta] = useState<any>({ cores: [], sources: [] })

  const [createDlg, setCreateDlg] = useState(false)
  const [creating, setCreating] = useState(false)
  // WEB-16：form 用 useRefState（ref 与 state 成对更新）——换核心/换源后异步回调
  // 读 formRef 拿「当下」值，避免闭包旧值请求上一个核心/源。
  const [form, formRef, setForm] = useRefState<McCreateForm>(emptyCreateForm())
  const [versions, setVersions] = useState<any[]>([])
  const [versLoading, setVersLoading] = useState(false)

  const [instDlg, instDlgRef, setInstDlg] = useRefState(false)
  const [instTask, instTaskRef, setInstTask] = useRefState<McTask | null>(null)
  const [instServerId, instServerIdRef, setInstServerId] = useRefState(0)
  const [instServerName, setInstServerName] = useState('')

  const [editDlg, setEditDlg] = useState(false)
  const [saving, setSaving] = useState(false)
  const [editForm, setEditForm] = useState<any>({})

  const [backupDlg, setBackupDlg] = useState(false)
  const [backupTarget, setBackupTarget] = useState<McServerInfo | null>(null)
  const [backupForm, setBackupForm] = useState<any>({ spec: '0 4 * * *', keep: 7, remote: false })

  const [proxyDlg, setProxyDlg] = useState(false)
  const [proxyTarget, setProxyTarget] = useState<McServerInfo | null>(null)
  const [proxyForm, setProxyForm] = useState<any>({ domain: '', http_port: 8123 })

  const [consoleDlg, consoleDlgRef, setConsoleDlg] = useRefState(false)
  const [consoleServer, setConsoleServer] = useState<McServerInfo | null>(null)
  const [consoleLines, setConsoleLines] = useState<string[]>([])
  const [consoleInput, setConsoleInput] = useState('')
  const [consoleRunning, consoleRunningRef, setConsoleRunning] = useRefState(false)
  const [consoleStatus, setConsoleStatus] = useState('')

  const timerRef = useRef<number | null>(null)
  const actionTimerRef = useRef<number | null>(null)
  const reconnectTimerRef = useRef<number | null>(null)
  const listAbortRef = useRef<AbortController | null>(null)
  const consoleWSRef = useRef<WebSocket | null>(null)
  const consoleSequenceRef = useRef(0)
  const disposedRef = useRef(false)

  const updateForm = (patch: Partial<McCreateForm>) => setForm((current) => ({ ...current, ...patch }))

  const coreOptions = (meta.cores || []).map((c: any) => ({ value: c.key, label: `${c.name} — ${c.desc}` }))
  const versionOptions = versions.map((v: any) => ({
    value: String(v.version),
    label: v.label ? `${v.version}（${v.label}）` : (v.date ? `${v.version}（${v.date}）` : String(v.version))
  }))
  const versionHelp = versLoading ? '版本清单加载中…' : (!versions.length ? '暂无清单，可稍后重试或更换下载源' : '')
  const javaOptions = (() => {
    const rec = recommendJava(form.core, form.mc_version)
    const opts = [
      { value: '0', label: `自动推荐（Java ${rec || '-'}）` },
      { value: '8', label: 'Java 8' }, { value: '11', label: 'Java 11' },
      { value: '17', label: 'Java 17' }, { value: '21', label: 'Java 21' }
    ]
    return rec && !opts.some(o => Number(o.value) === rec) ? [...opts, { value: String(rec), label: `Java ${rec}` }] : opts
  })()

  const instLabel = (() => {
    const t = instTask
    if (!t) return '准备中'
    return t.status === 'running' ? (t.step || '安装中') : (t.status === 'done' ? '安装完成' : '安装失败')
  })()
  const instTone: Tone = (() => {
    const t = instTask
    if (!t) return 'neutral'
    return t.status === 'done' ? 'ok' : t.status === 'error' ? 'danger' : 'info'
  })()

  // ---- 加载 ----
  const loadAllRef = useRef<() => Promise<void>>(async () => {})
  useEffect(() => { loadAllRef.current = loadAll })

  const loadAll = async () => {
    if (disposedRef.current || loadingRef.current) return
    if (timerRef.current !== null) { window.clearTimeout(timerRef.current); timerRef.current = null }
    const controller = new AbortController()
    listAbortRef.current = controller
    setLoading(true)
    try {
      // 等待两个请求都落定，任一失败也不能提前启动下一轮并与另一请求重叠。
      const results = await Promise.allSettled([
        api.get('/mcservers', { silent: true, signal: controller.signal }),
        api.get('/mcservers/meta', { silent: true, signal: controller.signal })
      ])
      if (disposedRef.current) return
      const [list, m] = results
      if (list.status !== 'fulfilled' || m.status !== 'fulfilled') return
      setServers((list.value as any) || [])
      setMeta(m.value || { cores: [], sources: [] })
      if (instDlgRef.current && instServerIdRef.current) {
        const id = instServerIdRef.current
        const t = (serversRef.current || []).find((x: any) => x.server.id === id)?.task
        if (t) setInstTask(t)
        else if (!instTaskRef.current || instTaskRef.current.status === 'running') {
          const done = ((await api.get('/mcservers/tasks', { silent: true, signal: controller.signal })) as any[] || [])
            .filter((t2: any) => t2.server_id === id).pop()
          if (disposedRef.current || !instDlgRef.current || instServerIdRef.current !== id) return
          // 终态只更新展示；不再递归刷新，也不重复查询已落定的任务。
          if (done) setInstTask(done)
          else setInstDlg(false)
        }
      }
    } catch { /* 静默（首次无实例时 404 不弹错） */ }
    finally {
      listAbortRef.current = null
      setLoading(false)
      schedulePoll()
    }
  }

  const schedulePoll = () => {
    if (timerRef.current !== null) { window.clearTimeout(timerRef.current); timerRef.current = null }
    if (disposedRef.current) return
    const hasTask = (serversRef.current || []).some((s: any) => s.task || s.server.status === 'installing')
    // 请求完成后再计时，慢请求与手动刷新均不产生并行轮询。
    timerRef.current = window.setTimeout(() => { timerRef.current = null; void loadAllRef.current() }, hasTask ? 2000 : 8000)
  }

  const loadJavas = async () => {
    setJLoading(true)
    try {
      const d: any = await api.get('/mcservers/javas')
      setJavas(d.javas || [])
    } finally { setJLoading(false) }
  }

  const onTab = (next: 'servers' | 'javas') => {
    setTab(next)
    if (next === 'javas') void loadJavas()
  }

  const goSoftStore = () => { void navigate('/softstore') }

  // ---- 新建 ----
  const openCreate = () => {
    setForm((current) => ({ ...current, name: '', mc_version: '' }))
    setCreateDlg(true)
    if (!meta.cores?.length) void loadAllRef.current()
    // WEB-16：首次打开加载默认核心（paper）的版本列表，创建时版本非空校验才成立
    void loadVersions(form.core || 'paper', form.source)
  }

  const onCoreChange = async (core: string) => {
    updateForm({ core, mc_version: '' })
    setVersions([])
    if (!core) return
    if (core === 'bds') { updateForm({ port: 19132, java_major: 0 }); return }
    updateForm({ port: 25565 })
    // WEB-16：显式传入刚选择的核心——闭包里的 form.core 还是旧值
    await loadVersions(core, formRef.current.source)
  }

  const onSourceChange = async (source: string) => {
    updateForm({ source })
    // WEB-16：换源后版本列表需要按新源重新加载
    if (formRef.current.core && formRef.current.core !== 'bds') await loadVersions(formRef.current.core, source)
  }

  // WEB-16：版本请求代次——旧请求迟到不得覆盖新选择
  const versSeq = useRef(0)

  const loadVersions = async (coreArg?: string, sourceArg?: string) => {
    const core = coreArg ?? formRef.current.core
    const source = sourceArg ?? formRef.current.source
    if (!core || core === 'bds') return
    const seq = ++versSeq.current
    setVersLoading(true)
    try {
      const d: any = await api.get('/mcservers/versions', { params: { core, source } })
      if (seq !== versSeq.current) return
      setVersions(d.versions || [])
    } catch {
      if (seq === versSeq.current) setVersions([])
    } finally {
      if (seq === versSeq.current) setVersLoading(false)
    }
  }

  const onVersionChange = () => {
    updateForm({ java_major: 0 }) // 按所选版本自动推荐
  }

  const doCreate = async () => {
    const f = form
    if (!/^[a-z0-9][a-z0-9-]{1,31}$/.test(f.name)) { toast.warning('实例名需为 2-32 位小写字母/数字/短横线'); return }
    if (!f.mc_version) { toast.warning('请选择游戏版本'); return }
    if (!f.eula) { toast.warning('需先同意 Minecraft EULA'); return }
    setCreating(true)
    try {
      const r: any = await api.post('/mcservers', f)
      setCreateDlg(false)
      setInstServerId(r.server?.id || 0)
      setInstServerName(r.server?.name || f.name)
      setInstTask(null)
      setInstDlg(true)
      toast.success('实例已创建，开始安装')
      await loadAllRef.current()
    } catch { /* 拦截器已提示 */ }
    finally { setCreating(false) }
  }

  // ---- 操作 ----
  const act = async (it: McServerItem, action: string) => {
    try {
      if (action === 'stop') {
        await confirmBox({
          title: '确认',
          content: `确认停止实例 ${it.server.name}？（会向控制台发送 stop，最长等待 20 秒）`,
          okText: '停止',
          cancelText: '取消',
          danger: true
        })
      }
      if (action === 'restart') {
        await confirmBox({
          title: '确认',
          content: `确认重启实例 ${it.server.name}？`,
          okText: '重启',
          cancelText: '取消'
        })
      }
    } catch { return }
    await api.post(`/mcservers/i/${it.server.id}/${action}`)
    toast.success(action === 'start' ? '启动指令已下发' : action === 'stop' ? '已停止' : '已重启')
    if (!disposedRef.current) {
      if (actionTimerRef.current !== null) window.clearTimeout(actionTimerRef.current)
      actionTimerRef.current = window.setTimeout(() => { actionTimerRef.current = null; void loadAllRef.current() }, 800)
    }
  }

  const onMore = async (key: string, it: McServerItem) => {
    const s = it.server
    switch (key) {
      case 'edit':
        setEditForm({ id: s.id, name: s.name, port: s.port, min_mem: s.min_mem, max_mem: s.max_mem, jvm_opts: s.jvm_opts, java_path: s.java_path, offline_mode: s.offline_mode, auto_restart: s.auto_restart, auto_start: s.auto_start, notes: s.notes })
        setEditDlg(true)
        break
      case 'files':
        void navigate(`/files?path=${encodeURIComponent(String(s.dir || ''))}`)
        break
      case 'firewall':
        try {
          const r: any = await api.post(`/mcservers/i/${s.id}/firewall`)
          toast.success(`已通过 ${r.tool} 放行 ${r.ports.join(', ')}（云服务器请同步放行安全组）`)
        } catch { /* 已提示 */ }
        break
      case 'backup':
        setBackupTarget(s)
        setBackupForm({ spec: '0 4 * * *', keep: 7, remote: false })
        setBackupDlg(true)
        break
      case 'proxy':
        setProxyTarget(s)
        setProxyForm({ domain: '', http_port: 8123 })
        setProxyDlg(true)
        break
      case 'tunnel':
        toast.info('请先在「隧道穿透」安装隧道客户端，然后把实例端口映射到公网节点')
        void navigate('/tunnel')
        break
      case 'remove':
      case 'purge': {
        const purge = key === 'purge'
        try {
          await confirmBox({
            title: purge ? '危险操作' : '确认',
            content: purge ? `确认删除实例 ${s.name} 并清空其整个目录？世界数据将不可恢复！` : `确认删除实例记录 ${s.name}？（目录 ${s.dir} 保留）`,
            okText: purge ? '删除并清空' : '删除记录',
            cancelText: '取消',
            danger: true
          })
        } catch { return }
        await api.delete(`/mcservers/i/${s.id}${purge ? '?purge=1' : ''}`)
        toast.success(purge ? '已删除并清理目录' : '已删除记录')
        void loadAllRef.current()
        break
      }
    }
  }

  // ---- 编辑 ----
  const updateEditForm = (patch: Record<string, any>) => setEditForm((current: any) => ({ ...current, ...patch }))
  const doEdit = async () => {
    setSaving(true)
    try {
      await api.put(`/mcservers/i/${editForm.id}`, editForm)
      setEditDlg(false)
      toast.success('已保存（重启实例后生效）')
      void loadAllRef.current()
    } finally { setSaving(false) }
  }

  // ---- 备份任务 ----
  const updateBackupForm = (patch: Record<string, any>) => setBackupForm((current: any) => ({ ...current, ...patch }))
  const doBackup = async () => {
    setSaving(true)
    try {
      await api.post(`/mcservers/i/${backupTarget?.id}/backup-task`, backupForm)
      setBackupDlg(false)
      toast.success('备份任务已创建，可在「任务告警」页管理')
    } catch { /* 已提示 */ }
    finally { setSaving(false) }
  }

  // ---- 反代 ----
  const updateProxyForm = (patch: Record<string, any>) => setProxyForm((current: any) => ({ ...current, ...patch }))
  const doProxy = async () => {
    setSaving(true)
    try {
      const r: any = await api.post(`/mcservers/i/${proxyTarget?.id}/proxy-site`, proxyForm)
      setProxyDlg(false)
      toast.success(`反代站点 ${r.site} 已创建（→ ${r.upstream}）`)
    } catch { /* 已提示 */ }
    finally { setSaving(false) }
  }

  // ---- 控制台 ----
  const pushLine = (line: string) => {
    setConsoleLines((current) => [...current, line].slice(-1000))
  }

  function connectConsole(sequence: number, id: number) {
    const active = () => !disposedRef.current && consoleDlgRef.current && sequence === consoleSequenceRef.current
    if (!id || !active()) return
    const proto = location.protocol === 'https:' ? 'wss' : 'ws'
    const ws = new WebSocket(`${proto}://${location.host}/api/ws/mc/${id}`)
    consoleWSRef.current = ws
    const current = () => active() && consoleWSRef.current === ws
    ws.onmessage = (ev: MessageEvent) => {
      if (!current()) return
      try {
        const m = JSON.parse(ev.data)
        if (m.type === 'log') pushLine(m.data)
        else if (m.type === 'status') setConsoleStatus(m.data)
        else if (m.type === 'exit') { setConsoleRunning(false); pushLine('[面板] 连接关闭') }
      } catch { /* 忽略非 JSON */ }
    }
    ws.onopen = () => { if (current()) setConsoleRunning(true) }
    ws.onclose = () => {
      if (!current()) return
      consoleWSRef.current = null
      setConsoleRunning(false)
      setConsoleStatus('连接已断开，2 秒后重连…')
      reconnectTimerRef.current = window.setTimeout(() => {
        reconnectTimerRef.current = null
        if (active()) connectConsole(sequence, id)
      }, 2000)
    }
  }

  // 关闭抽屉、切实例和卸载共用销毁逻辑；失效代次同时拦截已经排队的旧事件。
  const disposeConsole = () => {
    consoleSequenceRef.current++
    if (reconnectTimerRef.current !== null) { window.clearTimeout(reconnectTimerRef.current); reconnectTimerRef.current = null }
    const ws = consoleWSRef.current
    consoleWSRef.current = null
    if (ws) {
      ws.onopen = null
      ws.onmessage = null
      ws.onclose = null
      ws.onerror = null
      ws.close()
    }
    setConsoleRunning(false)
  }

  const openConsole = (it: McServerItem) => {
    if (disposedRef.current) return
    disposeConsole()
    setConsoleServer(it.server)
    setConsoleLines([])
    setConsoleInput('')
    setConsoleStatus('正在连接…')
    setConsoleDlg(true)
    connectConsole(consoleSequenceRef.current, it.server.id)
  }

  const closeConsole = () => { setConsoleDlg(false) }

  useEffect(() => {
    if (!consoleDlg) disposeConsole()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [consoleDlg])

  const sendCmd = () => {
    const cmd = consoleInput.trim()
    if (!cmd || !quickCmd(cmd)) return
    setConsoleInput('')
  }

  const quickCmd = (cmd: string) => {
    if (disposedRef.current || !consoleDlgRef.current || !consoleRunningRef.current || consoleWSRef.current?.readyState !== WebSocket.OPEN) return false
    consoleWSRef.current.send(JSON.stringify({ type: 'input', data: cmd }))
    return true
  }

  // ---- 生命周期 ----
  // 首次加载走 setTimeout(0)：StrictMode 下 mount→cleanup→mount 同步连发，
  // 若同步调用 loadAll，第一趟请求被 cleanup 中止、第二趟被 loading 守卫挡掉，会空转一轮轮询。
  useEffect(() => {
    disposedRef.current = false
    const boot = window.setTimeout(() => void loadAllRef.current(), 0)
    return () => {
      window.clearTimeout(boot)
      disposedRef.current = true
      if (timerRef.current !== null) { window.clearTimeout(timerRef.current); timerRef.current = null }
      if (actionTimerRef.current !== null) { window.clearTimeout(actionTimerRef.current); actionTimerRef.current = null }
      listAbortRef.current?.abort()
      disposeConsole()
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return {
    tab, onTab, goSoftStore,
    loading, servers, javas, jLoading, meta,
    createDlg, setCreateDlg, creating, form, updateForm, openCreate,
    coreOptions, sourceOptions: mcSourceOptions, versionOptions, versionHelp, javaOptions,
    onCoreChange, onSourceChange, onVersionChange, loadVersions, doCreate,
    instDlg, setInstDlg, instTask, instServerId, setInstServerId, instServerName, instLabel, instTone,
    act, onMore,
    editDlg, setEditDlg, saving, editForm, updateEditForm, doEdit,
    backupDlg, setBackupDlg, backupForm, updateBackupForm, doBackup,
    proxyDlg, setProxyDlg, proxyForm, updateProxyForm, doProxy,
    consoleDlg, consoleServer, consoleLines, consoleInput, setConsoleInput, consoleRunning, consoleStatus,
    openConsole, closeConsole, sendCmd, quickCmd, loadAll, loadJavas
  }
}
