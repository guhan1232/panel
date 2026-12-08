import { useEffect, useRef, useState, type Dispatch, type MutableRefObject, type SetStateAction } from 'react'
import api from '../../api'
import { usePage } from '../../app/page'
import { confirmBox, toast } from '../../feedback'

export type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

export type DockerStoreModel = ReturnType<typeof useDockerStoreModel>

/* ---- 表格行键：后端返回的行没有统一 id，显式给键避免重复 key 警告 ---- */
export const statKey = (r: any, i: number) => String(r?.Name ?? i)
export const imgKey = (r: any, i: number) => `${r?.Repository ?? ''}:${r?.Tag ?? ''}:${i}`
export const searchKey = (r: any, i: number) => String(r?.name ?? i)
export const appKey = (r: any, i: number) => String(r?.app?.id ?? r?.app?.name ?? i)
export const historyKey = (r: any, i: number) => `${r?.at ?? ''}:${i}`
export const mountKey = (r: any, i: number) => `${r?.source ?? ''}:${r?.destination ?? ''}:${i}`

const STATE_LABEL: Record<string, string> = {
  running: '运行中',
  exited: '已退出',
  paused: '已暂停',
  created: '已创建',
  restarting: '重启中',
  dead: '异常'
}

export function stateLabel(st: string) {
  return STATE_LABEL[st] || st
}

export function stateTone(st: string): Tone {
  if (st === 'running') return 'ok'
  if (st === 'exited' || st === 'dead') return 'danger'
  if (st === 'paused' || st === 'created' || st === 'restarting') return 'warn'
  return 'neutral'
}

// 拓扑沿用旧语义：running=正常，unknown=中性，其余=异常
export function topoTone(st: string): Tone {
  if (st === 'running') return 'ok'
  if (st === 'unknown') return 'neutral'
  return 'danger'
}

// genPass 随机强密码（16 位字母数字，与后端 GenPass 字符集一致）。
export function genPass() {
  const chars = 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789'
  let s = ''
  const arr = new Uint8Array(16)
  crypto.getRandomValues(arr)
  for (let i = 0; i < 16; i++) s += chars[arr[i] % chars.length]
  return s
}

// 密码/密钥类参数：输入框掩码 + 提供随机生成
export function isSecretKey(key: string) {
  return /pass|password|secret|token/i.test(key)
}

// ---- 预设凭证 ----
export const presetKeys = ['wordpress', 'halo', 'typecho', 'new-api', 'sub2api', 'discuz', 'flarum']

export const sourceOptions = [
  { value: 'all', label: '全部' },
  { value: 'builtin', label: '内置' },
  { value: 'remote', label: '镜像源' }
]

export const mirrorPresets = [
  'https://docker.m.daocloud.io',
  'https://docker.1ms.run',
  'https://hub.rat.dev',
  'https://docker.nju.edu.cn',
  'https://docker.mirrors.ustc.edu.cn',
  'https://hub-mirror.c.163.com'
]

export const cpuSelectOptions = ['0.5', '1', '2', '4'].map((v) => ({ label: `${v} 核`, value: v }))
export const memSelectOptions = ['64m', '128m', '256m', '512m', '1g', '2g'].map((v) => ({ label: v, value: v }))
export const restartOptions = [
  { label: '模板默认', value: '' },
  { label: 'always', value: 'always' },
  { label: 'unless-stopped', value: 'unless-stopped' },
  { label: 'on-failure:3', value: 'on-failure:3' },
  { label: 'no（不自动重启）', value: 'no' }
]
export const networkModeOptions = [
  { label: 'bridge（默认）', value: '' },
  { label: 'host（直接共享宿主网络，IPv6 友好）', value: 'host' }
]
export const netDriverOptions = [
  { label: 'bridge（默认）', value: 'bridge' },
  { label: 'macvlan', value: 'macvlan' },
  { label: 'overlay（集群）', value: 'overlay' }
]

// ---- 容器详情抽屉（左侧分区导航 + 右侧内容） ----
export const ctSections = [
  { key: 'status', label: '容器状态' },
  { key: 'info', label: '容器详情' },
  { key: 'mounts', label: '数据存储卷' },
  { key: 'stats', label: '实时监控' },
  { key: 'logs', label: '容器日志' },
  { key: 'proxy', label: '反向代理' },
  { key: 'term', label: '容器终端' }
]

// 轮询/异步回调里要读「当下」的值时，ref 与 state 成对更新，state 只喂给渲染（照抄 McServer 范式）。
function useRefState<T>(initial: T): [T, MutableRefObject<T>, Dispatch<SetStateAction<T>>] {
  const [value, setValue] = useState<T>(initial)
  const ref = useRef<T>(initial)
  const set = (next: SetStateAction<T>) => {
    ref.current = typeof next === 'function' ? (next as (prev: T) => T)(ref.current) : next
    setValue(ref.current)
  }
  return [value, ref, set]
}

export function useDockerStoreModel() {
  const { navigate } = usePage()

  const disposedRef = useRef(false)

  const [tab, setTab] = useState('apps')
  const [loading, setLoading] = useState(false)
  const [docker, setDocker] = useState<any>({})
  const [templates, setTemplates] = useState<any[]>([])
  const [apps, setApps] = useState<any[]>([])
  const [mirrorsList, setMirrorsList] = useState<any[]>([])
  const [installing, setInstalling] = useState(false)
  const [uninstalling, setUninstalling] = useState(false)

  // ---- 部署抽屉（安装选项） ----
  const [dlg, setDlg] = useState(false)
  const [deploying, setDeploying] = useState(false)
  const [cur, setCur] = useState<any>(null)
  const [instName, setInstName] = useState('')
  const [instMirror, setInstMirror] = useState('auto')
  const [instParams, setInstParams] = useState<Record<string, string>>({})
  const [instCpu, setInstCpu] = useState('')
  const [instMem, setInstMem] = useState('')
  const [instRestart, setInstRestart] = useState('')
  const [instNetwork, setInstNetwork] = useState('')

  // ---- 日志弹窗（容器日志 / 编排日志共用） ----
  const [logDlg, setLogDlg] = useState(false)
  const [logName, setLogName] = useState('')
  const [logContent, setLogContent] = useState('')

  // ---- 各 Tab 数据 ----
  const [containers, setContainers] = useState<any>({})
  const [ctLoading, setCtLoading] = useState(false)
  const [images, setImages] = useState<any>({})
  const [imgLoading, setImgLoading] = useState(false)
  const [overview, setOverview] = useState<any>(null)
  const [topology, setTopology] = useState<any[]>([])
  const [statsRows, setStatsRows] = useState<any[]>([])
  const [ovLoading, setOvLoading] = useState(false)
  const [netRows, setNetRows] = useState<any[]>([])
  const [netLoading, setNetLoading] = useState(false)
  const [volRows, setVolRows] = useState<any[]>([])
  const [volLoading, setVolLoading] = useState(false)

  // ---- 镜像搜索 / 拉取 ----
  const [searchTerm, setSearchTerm] = useState('')
  const [searchRows, setSearchRows] = useState<any[]>([])
  const [searchLoading, setSearchLoading] = useState(false)
  const [pulling, setPulling] = useState('')
  const [pullDlg, setPullDlg] = useState(false)
  const [pullImageName, setPullImageName] = useState('')
  const [pullOutput, setPullOutput] = useState('')

  // ---- 镜像仓库登录 ----
  const [regForm, setRegForm] = useState({ registry: '', username: '', password: '' })
  const [regLogining, setRegLogining] = useState(false)

  // ---- 预设凭证 ----
  const [credDlg, setCredDlg] = useState(false)
  const [credName, setCredName] = useState('')
  const [credItems, setCredItems] = useState<any[]>([])
  const [credRevealed, setCredRevealed] = useState(false)
  const [credEditDlg, setCredEditDlg] = useState(false)
  const [credEditItem, setCredEditItem] = useState<any>({})
  const [credEditValue, setCredEditValue] = useState('')

  // ---- 编排 ----
  const [composeDlg, setComposeDlg] = useState(false)
  const [composeName, setComposeName] = useState('')
  const [composeContent, setComposeContent] = useState('')
  const [composeSaving, setComposeSaving] = useState(false)
  const [customDlg, setCustomDlg] = useState(false)
  const [customName, setCustomName] = useState('')
  const [customContent, setCustomContent] = useState('')
  const [customDeploying, setCustomDeploying] = useState(false)
  const [upgrading, setUpgrading] = useState('')
  const [updateResult, setUpdateResult] = useState<{ name: string; changed: boolean; output: string } | null>(null)
  const [updateDlg, setUpdateDlg] = useState(false)
  const [historyDlg, setHistoryDlg] = useState(false)
  const [historyName, setHistoryName] = useState('')
  const [historyRows, setHistoryRows] = useState<any[]>([])

  // ---- 网络 / 存储卷弹窗 ----
  const [netDlg, setNetDlg] = useState(false)
  const [netForm, setNetForm] = useState({ name: '', driver: 'bridge' })
  const [netMembersDlg, setNetMembersDlg] = useState(false)
  const [netMembersName, setNetMembersName] = useState('')
  const [netMembers, setNetMembers] = useState<any[]>([])
  const [netMembersLoading, setNetMembersLoading] = useState(false)
  const [volDetailDlg, setVolDetailDlg] = useState(false)
  const [volDetailName, setVolDetailName] = useState('')
  const [volDetail, setVolDetail] = useState<any>(null)

  // ---- 数据备份 ----
  const [backupDlg, setBackupDlg] = useState(false)
  const [backupName, backupNameRef, setBackupName] = useRefState('')
  const [backupRows, setBackupRows] = useState<any[]>([])
  const [backupLoading, setBackupLoading] = useState(false)
  const [backupCreating, setBackupCreating] = useState(false)
  const [s3Ready, setS3Ready] = useState(false)
  const [s3Uploading, setS3Uploading] = useState('')

  // ---- 镜像源设置 ----
  const [mirrorSaving, setMirrorSaving] = useState(false)
  const [mirrorInfo, setMirrorInfo] = useState<any>({})
  const [mirrorForm, setMirrorForm] = useState({ registry_mirrors: '', insecure_registries: '' })

  // ---- 容器详情抽屉 ----
  const [ctDetailDlg, setCtDetailDlg] = useState(false)
  const [ctDetailName, setCtDetailName] = useState('')
  const [ctSection, setCtSection] = useState('status')
  const [ctDetail, setCtDetail] = useState<any>(null)
  const [ctMounts, setCtMounts] = useState<any[]>([])
  const [ctMountsLoading, setCtMountsLoading] = useState(false)
  const [ctStats, setCtStats] = useState<any>(null)
  const [ctLogContent, setCtLogContent] = useState('')
  const [rpDomain, setRpDomain] = useState('')
  const [rpPort, setRpPort] = useState('')
  const [rpPorts, setRpPorts] = useState<number[]>([])
  const [rpUpstream, setRpUpstream] = useState('')
  const [rpCreating, setRpCreating] = useState(false)

  // ---- 模板筛选 ----
  const [keyword, setKeyword] = useState('')
  const [sourceFilter, setSourceFilter] = useState<'all' | 'builtin' | 'remote'>('all')

  /* ---- 计算值 ---- */
  const ctRows: any[] = Array.isArray(containers) ? containers : []
  const imgRows: any[] = Array.isArray(images) ? images : []
  const srvVersion = (() => {
    try {
      return overview?.version?.Server?.Version || overview?.info?.ServerVersion || '-'
    } catch {
      return '-'
    }
  })()

  const dockerMirrors = [
    { id: 'auto', name: '自动（优先加速源）' },
    { id: 'off', name: '官方直连' },
    ...mirrorsList.filter((m: any) => m.docker)
  ]
  const mirrorOptions = dockerMirrors.map((m) => ({ label: m.name, value: m.id }))

  const rpPortOptions = rpPorts.map((p) => ({ label: String(p), value: String(p) }))

  const filteredTemplates = (() => {
    const q = keyword.trim().toLowerCase()
    return templates.filter((t: any) => {
      if (sourceFilter === 'builtin' && t.source === 'remote') return false
      if (sourceFilter === 'remote' && t.source !== 'remote') return false
      if (!q) return true
      return [t.name, t.key, t.desc].some((v: any) => String(v || '').toLowerCase().includes(q))
    })
  })()

  // ---- 加载 ----
  const loadRef = useRef<() => Promise<void>>(async () => {})
  const openMirrorsRef = useRef<() => Promise<void>>(async () => {})

  const load = async () => {
    setLoading(true)
    try {
      setDocker(await api.get('/apps/docker/status'))
      setTemplates(((await api.get('/apps/templates')) as any[]).filter((t: any) => t.kind === 'compose'))
      setApps(((await api.get('/apps')) as any[]).filter((a: any) => a.app.kind === 'compose'))
      try {
        setMirrorsList((await api.get('/apps/mirrors')) as any[])
      } catch {
        setMirrorsList([])
      }
    } finally {
      setLoading(false)
    }
  }

  const refreshCurrent = async () => {
    await loadRef.current()
    await switchTab(tab)
  }

  const openMirrors = async () => {
    const info: any = await api.get('/apps/docker/mirrors')
    setMirrorInfo(info)
    setMirrorForm({
      registry_mirrors: (info.registry_mirrors || []).join('\n'),
      insecure_registries: (info.insecure_registries || []).join('\n')
    })
  }

  // 异步回调（boot 定时器）里要读最新闭包：ref 模式照抄 McServer loadAllRef。
  useEffect(() => {
    loadRef.current = load
    openMirrorsRef.current = openMirrors
  })

  async function switchTab(k: string) {
    if (k === 'containers') await loadContainers()
    else if (k === 'images') await loadImages()
    else if (k === 'overview') await loadOverview()
    else if (k === 'networks') await loadNetworks()
    else if (k === 'volumes') await loadVolumes()
  }

  // 切 Tab：对应旧版 v-model:active-key + watch(activeTab, switchTab)
  const onTab = (next: string) => {
    setTab(next)
    void switchTab(next)
  }

  const loadContainers = async () => {
    setCtLoading(true)
    try {
      setContainers(await api.get('/apps/docker/containers'))
    } catch {
      setContainers([])
    } finally {
      setCtLoading(false)
    }
  }

  const loadImages = async () => {
    setImgLoading(true)
    try {
      setImages(await api.get('/apps/docker/images'))
    } catch {
      setImages([])
    } finally {
      setImgLoading(false)
    }
  }

  const loadOverview = async () => {
    setOvLoading(true)
    setOverview(null)
    try {
      const d: any = await api.get('/apps/docker/overview')
      setOverview(d)
      setTopology(d?.topology || [])
    } catch {
      setOverview({ installed: false })
      setTopology([])
    }
    try {
      setStatsRows((await api.get('/apps/docker/stats')) as any[])
    } catch {
      setStatsRows([])
    } finally {
      setOvLoading(false)
    }
  }

  const loadNetworks = async () => {
    setNetLoading(true)
    try {
      setNetRows((await api.get('/apps/docker/networks')) as any[])
    } catch {
      setNetRows([])
    } finally {
      setNetLoading(false)
    }
  }

  const loadVolumes = async () => {
    setVolLoading(true)
    try {
      setVolRows((await api.get('/apps/docker/volumes')) as any[])
    } catch {
      setVolRows([])
    } finally {
      setVolLoading(false)
    }
  }

  // ---- 网络管理 ----
  const updateNetForm = (patch: Partial<{ name: string; driver: string }>) =>
    setNetForm((current) => ({ ...current, ...patch }))

  const createNetwork = async () => {
    if (!netForm.name) {
      toast.warning('请填写网络名称')
      return
    }
    await api.post('/apps/docker/networks', { name: netForm.name, driver: netForm.driver })
    toast.success('网络已创建')
    setNetDlg(false)
    setNetForm((current) => ({ ...current, name: '' }))
    void loadNetworks()
  }

  const delNetwork = async (name: string) => {
    try {
      await confirmBox({ title: '删除网络', content: `确认删除网络「${name}」？`, okText: '删除', danger: true })
    } catch {
      return
    }
    await api.delete(`/apps/docker/networks/${encodeURIComponent(name)}`)
    toast.success('已删除')
    void loadNetworks()
  }

  const openNetMembers = async (name: string) => {
    setNetMembersName(name)
    setNetMembersDlg(true)
    setNetMembersLoading(true)
    try {
      setNetMembers((await api.get(`/apps/docker/networks/${encodeURIComponent(name)}/members`)) as any[])
    } catch {
      setNetMembers([])
    } finally {
      setNetMembersLoading(false)
    }
  }

  // ---- 存储卷管理 ----
  const delVolume = async (name: string) => {
    try {
      await confirmBox({
        title: '删除存储卷',
        content: `确认删除存储卷「${name}」？数据不可恢复！`,
        okText: '删除',
        danger: true
      })
    } catch {
      return
    }
    await api.delete(`/apps/docker/volumes/${encodeURIComponent(name)}`)
    toast.success('已删除')
    void loadVolumes()
  }

  const openVolDetail = async (name: string) => {
    setVolDetailName(name)
    setVolDetailDlg(true)
    setVolDetail(null)
    try {
      setVolDetail(await api.get(`/apps/docker/volumes/${encodeURIComponent(name)}/detail`))
    } catch { /* ignore */ }
  }

  // ---- 镜像搜索 / 拉取 ----
  const doSearch = async () => {
    if (!searchTerm.trim()) return
    setSearchLoading(true)
    try {
      setSearchRows((await api.get('/apps/docker/search', { params: { term: searchTerm.trim() } })) as any[])
    } catch {
      setSearchRows([])
    } finally {
      setSearchLoading(false)
    }
  }

  const pullImage = async (name: string) => {
    setPullImageName(name)
    setPullOutput('开始拉取…')
    setPullDlg(true)
    setPulling(name)
    try {
      const d: any = await api.post('/apps/docker/pull', { image: name }, { timeout: 920000 })
      setPullOutput(d.output || '拉取完成')
      toast.success('拉取完成')
    } catch (e: any) {
      setPullOutput(e?.message || '拉取失败')
    } finally {
      setPulling('')
      void loadImages()
    }
  }

  const pruneImages = async () => {
    try {
      await confirmBox({ title: '清理镜像', content: '清理所有未被容器引用的镜像？不可恢复。', okText: '清理', danger: true })
    } catch {
      return
    }
    await api.post('/apps/docker/images/prune?force=1')
    toast.success('已清理')
    void loadImages()
  }

  // ---- 镜像仓库登录 ----
  const updateRegForm = (patch: Partial<{ registry: string; username: string; password: string }>) =>
    setRegForm((current) => ({ ...current, ...patch }))

  const doLogin = async () => {
    if (!regForm.registry || !regForm.username || !regForm.password) {
      toast.warning('请填写完整')
      return
    }
    setRegLogining(true)
    try {
      await api.post('/apps/docker/login', { ...regForm }, { timeout: 90000 })
      toast.success('仓库登录成功')
      setRegForm((current) => ({ ...current, password: '' }))
    } finally {
      setRegLogining(false)
    }
  }

  // ---- 容器操作 ----
  const ctAct = async (row: any, action: string) => {
    await api.post(`/apps/docker/containers/${encodeURIComponent(row.Names)}/${action}`)
    toast.success('已' + (action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'))
    void loadContainers()
  }

  const ctRemove = async (row: any) => {
    try {
      await confirmBox({
        title: '删除容器',
        content: `确认删除容器「${row.Names}」？（数据卷不受影响）`,
        okText: '删除',
        danger: true
      })
    } catch {
      return
    }
    await api.post(`/apps/docker/containers/${encodeURIComponent(row.Names)}/remove?force=1`)
    toast.success('已删除')
    void loadContainers()
  }

  const ctLogs = async (row: any) => {
    const d: any = await api.get(`/apps/docker/containers/${encodeURIComponent(row.Names)}/logs`, { params: { tail: 300 } })
    setLogName(row.Names)
    setLogContent(d.logs)
    setLogDlg(true)
  }

  // ctTerm 跳转终端页并自动开容器终端标签
  const ctTerm = (row: any) => {
    void navigate(`/terminal?container=${encodeURIComponent(row.Names)}`)
  }

  const onCtMore = (key: string, row: any) => {
    if (key === 'term') ctTerm(row)
    else if (key === 'download') downloadLogs(row)
    else if (key === 'remove') void ctRemove(row)
  }

  // ---- 容器详情抽屉 ----
  const openCtDetail = async (row: any) => {
    setCtDetailName(row.Names)
    setCtSection('status')
    setCtDetail(null)
    setCtMounts([])
    setCtStats(null)
    setCtLogContent('')
    setRpDomain('')
    setRpPort('')
    setRpPorts([])
    setRpUpstream('')
    setCtDetailDlg(true)
    // 详情 + 反代端口预览并行拉
    try {
      setCtDetail(await api.get(`/apps/docker/containers/${encodeURIComponent(row.Names)}/detail`))
    } catch { /* 详情失败不阻断 */ }
    try {
      const pv: any = await api.get(`/apps/docker/containers/${encodeURIComponent(row.Names)}/reverse-proxy/preview`)
      setRpPorts(pv.ports || [])
      setRpUpstream(pv.upstream || '')
      if ((pv.ports || []).length) setRpPort(String(pv.ports[0]))
    } catch { /* 未发布端口 */ }
  }

  const detailAct = async (action: string) => {
    await api.post(`/apps/docker/containers/${encodeURIComponent(ctDetailName)}/${action}`)
    toast.success('已' + (action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'))
    try {
      setCtDetail(await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName)}/detail`))
    } catch { /* ignore */ }
    void loadContainers()
  }

  const loadCtMounts = async () => {
    setCtMountsLoading(true)
    try {
      setCtMounts((await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName)}/mounts`)) as any[])
    } catch {
      setCtMounts([])
    } finally {
      setCtMountsLoading(false)
    }
  }

  const loadCtStats = async () => {
    try {
      setCtStats(await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName)}/stats`))
    } catch {
      setCtStats(null)
    }
  }

  const loadCtLogs = async (tail: number) => {
    try {
      const d: any = await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName)}/logs`, { params: { tail } })
      setCtLogContent(d.logs)
    } catch {
      setCtLogContent('')
    }
  }

  // 分区切换按需加载（对应旧版 watch(ctSection)）；走 setTimeout(0) 异步边界，
  // 避免在 effect 内同步 setState，同时清理挂起定时器防止快速切换时的乱序加载。
  useEffect(() => {
    const timer = window.setTimeout(() => {
      if (ctSection === 'mounts') void loadCtMounts()
      else if (ctSection === 'stats') void loadCtStats()
      else if (ctSection === 'logs' && !ctLogContent) void loadCtLogs(300)
    }, 0)
    return () => { window.clearTimeout(timer) }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ctSection])

  const createReverseProxy = async () => {
    if (!rpDomain.trim()) {
      toast.warning('请填写域名')
      return
    }
    if (!rpPort) {
      toast.warning('容器未发布端口，无法反代')
      return
    }
    setRpCreating(true)
    try {
      const d: any = await api.post(
        `/apps/docker/containers/${encodeURIComponent(ctDetailName)}/reverse-proxy`,
        { domain: rpDomain.trim(), port: Number(rpPort) },
        { timeout: 60000 }
      )
      toast.success(d.message || '反代站点已创建')
      setRpDomain('')
    } finally {
      setRpCreating(false)
    }
  }

  // ---- 日志下载 ----
  function downloadLogs(row: any) {
    const proto = location.protocol === 'https:' ? 'https' : 'http'
    window.open(`${proto}://${location.host}/api/apps/docker/containers/${encodeURIComponent(row.Names)}/logs/download`, '_blank')
  }

  // ---- 数据备份 ----
  const openBackup = async (row: any) => {
    setBackupName(row.app.name)
    setBackupDlg(true)
    void loadBackups()
    try {
      const s: any = await api.get('/s3/config')
      setS3Ready(!!s?.bucket)
    } catch {
      setS3Ready(false)
    }
  }

  const loadBackups = async () => {
    setBackupLoading(true)
    try {
      const all: any = await api.get('/apps/docker/backups')
      // openBackup 同一 tick 内先 setName 再加载，必须读 ref 拿「当下」的实例名
      const name = backupNameRef.current
      setBackupRows(
        (Array.isArray(all) ? all : []).filter((b: any) => b.app === name || b.file.startsWith(name + '-'))
      )
    } catch {
      setBackupRows([])
    } finally {
      setBackupLoading(false)
    }
  }

  const createBackup = async () => {
    setBackupCreating(true)
    try {
      await api.post(`/apps/docker/compose/${encodeURIComponent(backupName)}/backup`, {}, { timeout: 920000 })
      toast.success('备份完成')
      void loadBackups()
    } finally {
      setBackupCreating(false)
    }
  }

  function downloadBackup(file: string) {
    const proto = location.protocol === 'https:' ? 'https' : 'http'
    window.open(`${proto}://${location.host}/api/apps/docker/backups/${encodeURIComponent(file)}/download`, '_blank')
  }

  const uploadBackup = async (file: string) => {
    setS3Uploading(file)
    try {
      await api.post(`/apps/docker/backups/${encodeURIComponent(file)}/upload`, {}, { timeout: 920000 })
      toast.success('已上传到对象存储')
    } finally {
      setS3Uploading('')
    }
  }

  const restoreBackup = async (row: any) => {
    try {
      await confirmBox({
        title: '恢复备份',
        content: `用「${row.file}」恢复「${backupName}」？容器将停止→替换数据→重启（当前数据自动留存为回滚点）。`,
        okText: '恢复',
        danger: true
      })
    } catch { return }
    await api.post(`/apps/docker/backups/${encodeURIComponent(row.file)}/restore`, {}, { timeout: 920000 })
    toast.success('恢复完成')
    void loadRef.current()
  }

  const deleteBackup = async (file: string) => {
    try {
      await confirmBox({ title: '删除备份', content: `删除备份「${file}」？不可恢复。`, okText: '删除', danger: true })
    } catch { return }
    await api.delete(`/apps/docker/backups/${encodeURIComponent(file)}?force=1`)
    toast.success('已删除')
    void loadBackups()
  }

  // ---- 更新历史 ----
  const openHistory = async (row: any) => {
    setHistoryName(row.app.name)
    setHistoryDlg(true)
    try {
      setHistoryRows((await api.get(`/apps/docker/compose/${encodeURIComponent(row.app.name)}/history`)) as any[])
    } catch {
      setHistoryRows([])
    }
  }

  // ---- 一键检查更新 ----
  // WEB-18：该操作实际执行 compose pull + up -d（写操作），如实命名「更新并重建」
  // 并要求确认影响；同步防重复——同一时间只允许一个更新任务。
  const checkUpdate = async (row: any) => {
    const name = row.app.name
    if (upgrading) return toast.warning('已有应用更新任务进行中，请稍后再试')
    try {
      await confirmBox({
        title: '更新并重建',
        content: `将拉取 ${name} 的最新镜像并重建容器（compose pull + up -d），服务会短暂重启。确认继续？`,
        okText: '更新并重建',
        cancelText: '取消'
      })
    } catch { return }
    setUpgrading(name)
    try {
      const d: any = await api.post(`/apps/docker/compose/${encodeURIComponent(name)}/upgrade`, {}, { timeout: 920000 })
      setUpdateResult({ name, changed: !!d.changed, output: d.output || '' })
      setUpdateDlg(true)
      if (d.changed) toast.success(`${name} 已更新到最新镜像并重建`)
      else toast.info(`${name} 已是最新版本`)
      void loadRef.current()
    } finally {
      setUpgrading('')
    }
  }

  // ---- 编排编辑 ----
  const editCompose = async (row: any) => {
    const d: any = await api.get('/apps/docker/compose', { params: { name: row.app.name } })
    setComposeName(d.name)
    setComposeContent(d.content)
    setComposeDlg(true)
  }

  const saveCompose = async () => {
    setComposeSaving(true)
    try {
      await api.post('/apps/docker/compose', { name: composeName, content: composeContent }, { timeout: 900000 })
      toast.success('已保存并应用')
      setComposeDlg(false)
    } finally {
      setComposeSaving(false)
    }
  }

  // ---- 自定义 Compose ----
  const openCustom = () => {
    setCustomName('')
    setCustomContent('services:\n  web:\n    image: nginx:alpine\n    ports:\n      - "8080:80"')
    setCustomDlg(true)
  }

  const deployCustom = async () => {
    if (!customName) {
      toast.warning('请填写实例名称')
      return
    }
    setCustomDeploying(true)
    try {
      await api.post('/apps/docker/compose-deploy', { name: customName, content: customContent }, { timeout: 900000 })
      toast.success('部署完成')
      setCustomDlg(false)
      void loadRef.current()
      setTab('compose')
    } finally {
      setCustomDeploying(false)
    }
  }

  const onAppMore = (key: string, row: any) => {
    if (key === 'backup') void openBackup(row)
    else if (key === 'history') void openHistory(row)
    else if (key === 'uninstall') void uninstall(row)
  }

  // ---- 镜像源设置 ----
  const updateMirrorForm = (patch: Partial<{ registry_mirrors: string; insecure_registries: string }>) =>
    setMirrorForm((current) => ({ ...current, ...patch }))

  const addPreset = (m: string) => {
    setMirrorForm((current) => {
      const lines = current.registry_mirrors.split('\n').map((s: string) => s.trim()).filter(Boolean)
      if (!lines.includes(m)) lines.push(m)
      return { ...current, registry_mirrors: lines.join('\n') }
    })
  }

  const saveMirrors = async () => {
    try {
      await confirmBox({
        title: '重启确认',
        content: '保存需要重启 Docker 服务，运行中的容器会短暂中断（restart=always 的容器会自动恢复），继续？',
        okText: '保存并重启'
      })
    } catch {
      return
    }
    setMirrorSaving(true)
    try {
      const d: any = await api.post('/apps/docker/mirrors', {
        registry_mirrors: mirrorForm.registry_mirrors.split('\n').map((s: string) => s.trim()).filter(Boolean),
        insecure_registries: mirrorForm.insecure_registries.split('\n').map((s: string) => s.trim()).filter(Boolean),
        restart: true
      }, { timeout: 180000 })
      toast.success(d.restarted ? '已保存并重启 Docker' : '已保存（未重启，下次启动 Docker 生效）')
      setMirrorInfo((current: any) => ({ ...current, live_mirrors: d.live_mirrors }))
    } finally {
      setMirrorSaving(false)
    }
  }

  // ---- 模板部署 ----
  const setParam = (key: string, value: string) => setInstParams((current) => ({ ...current, [key]: value }))

  const openInstall = (t: any) => {
    setCur(t)
    setInstName(t.key)
    setInstMirror('auto')
    setInstCpu('')
    setInstMem('')
    setInstRestart('')
    setInstNetwork('')
    setInstParams(
      Object.fromEntries((t.params || []).map((p: any) => [p.key, isSecretKey(p.key) ? genPass() : (p.def || '')]))
    )
    setDlg(true)
  }

  const deploy = async () => {
    if (!instName) {
      toast.warning('请填写实例名称')
      return
    }
    setDeploying(true)
    try {
      await api.post('/apps', {
        app_key: cur.key,
        name: instName,
        mirror: instMirror,
        params: {
          ...instParams,
          ...(instCpu ? { cpu_limit: instCpu } : {}),
          ...(instMem ? { mem_limit: instMem } : {}),
          ...(instRestart ? { restart: instRestart } : {}),
          ...(instNetwork ? { network: instNetwork } : {})
        }
      }, { timeout: 900000 })
      toast.success('部署完成')
      setDlg(false)
      void loadRef.current()
    } finally {
      setDeploying(false)
    }
  }

  // ---- 编排应用日志 ----
  const viewLogs = async (row: any) => {
    const d: any = await api.get(`/apps/${row.app.id}/logs`)
    setLogName(row.app.name)
    setLogContent(d.content)
    setLogDlg(true)
  }

  // ---- 卸载应用（双重确认，可选删除数据目录） ----
  const uninstall = async (row: any) => {
    let removeData = false
    try {
      await confirmBox({ title: '卸载', content: `确认卸载应用「${row.app.name}」？`, okText: '卸载', danger: true })
    } catch {
      return
    }
    try {
      await confirmBox({
        title: '删除数据',
        content: '是否同时删除数据目录（数据库文件等，不可恢复）？',
        okText: '删除数据',
        cancelText: '保留数据',
        danger: true
      })
      removeData = true
    } catch {
      removeData = false
    }
    await api.post(`/apps/${row.app.id}/uninstall`, { remove_data: removeData })
    toast.success('已卸载')
    void loadRef.current()
  }

  // ---- Docker 引擎安装 / 卸载 ----
  const installDocker = async () => {
    try {
      await confirmBox({
        title: '安装 Docker',
        content: '将通过官方脚本安装 Docker（需要外网，耗时数分钟），继续？',
        okText: '安装'
      })
    } catch {
      return
    }
    setInstalling(true)
    try {
      await api.post('/apps/docker/install', {}, { timeout: 1800000 })
      toast.success('Docker 安装完成')
      void loadRef.current()
    } finally {
      setInstalling(false)
    }
  }

  const uninstallDocker = async () => {
    try {
      await confirmBox({
        title: '卸载 Docker',
        content: '将停止 Docker 服务并卸载引擎软件包，全部容器应用（编排实例）将不可用，继续？',
        okText: '卸载',
        danger: true
      })
    } catch {
      return
    }
    let removeData = false
    try {
      await confirmBox({
        title: '删除 Docker 数据',
        content: '是否同时删除数据目录 /var/lib/docker（全部镜像、容器、存储卷，不可恢复）？',
        okText: '删除数据',
        cancelText: '保留数据',
        danger: true
      })
      removeData = true
    } catch {
      removeData = false
    }
    setUninstalling(true)
    try {
      await api.post('/apps/docker/uninstall', { remove_data: removeData }, { timeout: 920000 })
      toast.success(removeData ? 'Docker 与数据已卸载' : 'Docker 已卸载（数据已保留）')
      void loadRef.current()
    } finally {
      setUninstalling(false)
    }
  }

  // ---- 预设凭证 ----
  const openCreds = async (row: any) => {
    setCredName(row.app.name)
    setCredRevealed(false)
    try {
      const d: any = await api.get('/apps/docker/credentials', { params: { name: row.app.name, reveal: '1' } })
      setCredItems(d.items || [])
      setCredDlg(true)
    } catch {
      toast.warning('该实例暂无预设凭证记录')
    }
  }

  const openEditCred = (it: any) => {
    setCredEditItem(it)
    setCredEditValue('')
    setCredEditDlg(true)
  }

  const saveCred = async () => {
    const v = credEditValue
    if (!v) {
      toast.warning('请输入新密码')
      return
    }
    try {
      await api.put(
        '/apps/docker/credentials',
        { name: credName, key: credEditItem.key, value: v },
        { timeout: 120000 }
      )
      toast.success('密码已修改并生效')
      setCredEditDlg(false)
      // 刷新凭证显示
      const d: any = await api.get('/apps/docker/credentials', { params: { name: credName, reveal: '1' } })
      setCredItems(d.items || [])
    } catch (e: any) {
      toast.error(e?.message || '修改失败')
    }
  }

  const copyCred = (v: string) => {
    navigator.clipboard.writeText(v).then(() => toast.success('已复制'))
  }

  // ---- 生命周期 ----
  // 首次加载走 setTimeout(0)：StrictMode 下 mount→cleanup→mount 同步连发，
  // 若同步调用 load，第一趟请求被 cleanup 丢弃、第二趟空转（照抄 McServer 范式）。
  // 旧版 onMounted：load() 与 openMirrors() 并行发起。
  useEffect(() => {
    disposedRef.current = false
    const boot = window.setTimeout(() => {
      void loadRef.current()
      void openMirrorsRef.current()
    }, 0)
    return () => {
      window.clearTimeout(boot)
      disposedRef.current = true
    }
  }, [])

  return {
    // 顶部引擎条
    docker, loading, installing, uninstalling, installDocker, uninstallDocker, refreshCurrent,
    // Tab
    tab, onTab,
    // 应用商店
    templates, keyword, setKeyword, sourceFilter, setSourceFilter, filteredTemplates, openCustom, openInstall,
    // 总览
    overview, srvVersion, topology, statsRows, ovLoading, loadOverview,
    // 容器
    containers, ctRows, ctLoading, loadContainers, ctAct, ctLogs, ctRemove, onCtMore, openCtDetail, ctTerm,
    // 镜像
    images, imgRows, imgLoading, loadImages, pruneImages,
    searchTerm, setSearchTerm, searchRows, searchLoading, doSearch, pulling, pullImage,
    // 编排
    apps, load, onAppMore, openCreds, editCompose, checkUpdate, viewLogs, uninstall,
    openBackup, openHistory,
    // 网络
    netRows, netLoading, loadNetworks, netDlg, setNetDlg, netForm, updateNetForm, createNetwork, delNetwork,
    netMembersDlg, setNetMembersDlg, netMembersName, netMembers, netMembersLoading, openNetMembers,
    // 存储卷
    volRows, volLoading, loadVolumes, volDetailDlg, setVolDetailDlg, volDetailName, volDetail, delVolume, openVolDetail,
    // 镜像仓库登录
    regForm, updateRegForm, regLogining, doLogin,
    // 镜像源设置
    mirrorInfo, mirrorForm, updateMirrorForm, addPreset, mirrorSaving, saveMirrors,
    // 部署抽屉
    dlg, setDlg, deploying, cur, instName, setInstName, instMirror, setInstMirror, instParams, setParam,
    instCpu, setInstCpu, instMem, setInstMem, instRestart, setInstRestart, instNetwork, setInstNetwork,
    mirrorOptions, deploy,
    // 日志 / 拉取弹窗
    logDlg, setLogDlg, logName, logContent, pullDlg, setPullDlg, pullImageName, pullOutput,
    // 凭证
    credDlg, setCredDlg, credName, credItems, credRevealed, setCredRevealed, copyCred,
    credEditDlg, setCredEditDlg, credEditItem, credEditValue, setCredEditValue, openEditCred, saveCred,
    // 数据备份
    backupDlg, setBackupDlg, backupName, backupRows, backupLoading, backupCreating, s3Ready, s3Uploading,
    createBackup, downloadBackup, uploadBackup, restoreBackup, deleteBackup,
    // 检查更新 / 更新历史
    upgrading, updateResult, updateDlg, setUpdateDlg, historyDlg, setHistoryDlg, historyName, historyRows,
    // 自定义 Compose
    customDlg, setCustomDlg, customName, setCustomName, customContent, setCustomContent, customDeploying, deployCustom,
    // 编排编辑
    composeDlg, setComposeDlg, composeName, composeContent, setComposeContent, composeSaving, saveCompose,
    // 容器详情抽屉
    ctDetailDlg, setCtDetailDlg, ctDetailName, ctSection, setCtSection, ctDetail, detailAct,
    ctMounts, ctMountsLoading, ctStats, loadCtStats, ctLogContent, loadCtLogs, downloadLogs,
    rpDomain, setRpDomain, rpPort, setRpPort, rpPortOptions, rpUpstream, rpCreating, createReverseProxy
  }
}
