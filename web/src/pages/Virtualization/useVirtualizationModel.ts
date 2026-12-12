import { useCallback, useEffect, useRef, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'
import { authStore } from '../../app/stores/auth'
import { useStore } from '../../app/stores/react'

// ---- 类型（与 internal/modules/virt 响应一一对应） ----

export interface HostInfo {
  cpu: number; mem_total_gb: number; disk_total_gb: number; disk_free_gb: number
  os_id: string; os_ver: string; os_major: number; os_pretty: string
  kvm_dev: boolean; user_ns: boolean; cgroup_mounted: boolean; subuid: boolean
}
export interface GateItem { key: string; label: string; required: string; actual: string; passed: boolean }
export interface EngineCaps { container: boolean; vm: boolean; graph_console: boolean; serial_console: boolean; port_forward: boolean; os_list: string[] }
export interface EngineReport {
  kind: 'lxc' | 'kvm' | 'incus'; name: string; display: boolean; usable: boolean
  installed: boolean; state: string; version: string; items: GateItem[]
  reason: string; caps: EngineCaps; installed_count: number
}
export interface MaxSpec { cpu: number; mem_gb: number; disk_gb: number }
export interface VirtGateCfg { cpu: number; mem_gb: number; disk_gb: number }
export interface VirtCfg {
  kvm: VirtGateCfg; lxc: VirtGateCfg; tier_cpu: number; tier_mem_gb: number
  base_reserve_gb: number; overhead: Record<string, number>
  storage_dir: string; image_remote: string
}
export interface CheckData {
  host: HostInfo; max_instance: MaxSpec; max_tier: number; installed_count: number
  installed: string[]; allocable_mem_gb: number; reserve_gb: number
  engines: EngineReport[]; config: VirtCfg; running_vm_mem_gb: number
}
export interface InstItem {
  id: number; engine: 'lxc' | 'kvm' | 'incus'; engine_name: string; type: 'container' | 'vm'
  name: string; uuid: string; vcpu: number; memory_mb: number; disk_gb: number
  status: string; ips: string[]; os: string; updated_at: string
}
export interface ImageItem {
  id: number; kind: string; name: string; os: string; arch: string
  size: number; sha256: string; source: string; created_at: string
}
export interface BuiltinMirror { id: 'tuna' | 'ustc' | 'aliyun'; name: string; url: string }
export interface BuiltinImage { name: string; os: string; arch: string; url: string; mirrors?: BuiltinMirror[] }
export interface TaskItem {
  id: string; action: string; target: string; status: 'running' | 'done' | 'error' | 'canceled'
  step: string; progress: number; logs: string[]; err?: string; start_at: string
}
export interface ForwardItem { listen_port: number; target_port: number; protocol: string }
export type VirtTab = 'instances' | 'images' | 'tasks'

export const fmtSize = (bytes: number) => bytes >= 1 << 30 ? `${(bytes / (1 << 30)).toFixed(1)} GB` : `${(bytes / (1 << 20)).toFixed(0)} MB`
export const fmtTime = (v?: string) => v ? String(v).replace('T', ' ').slice(0, 19) : ''
export const statusTone = (s: string) => (s === 'running' ? 'ok' : s === 'stopped' ? 'neutral' : 'info') as 'ok' | 'neutral' | 'info'
export const statusLabel = (s: string) => ({ running: '运行中', stopped: '已停止', paused: '已暂停', other: '其它', unknown: '未知' }[s] || s)

// sameTasks 任务列表浅比较（id/状态/进度/步骤均未变视为相同）：轮询 2s 一次，
// 无变化时复用旧引用，避免每 2s 触发整页无谓重渲染。
const sameTasks = (a: TaskItem[], b: TaskItem[]) =>
  a.length === b.length && a.every((x, i) => {
    const y = b[i]
    return x.id === y.id && x.status === y.status && x.step === y.step && x.progress === y.progress && x.err === y.err
  })

// 创建向导的镜像别名（Incus simplestreams 常用云镜像）
export const incusAliases = [
  { value: 'debian/12/cloud', label: 'Debian 12（容器/VM）' },
  { value: 'debian/13/cloud', label: 'Debian 13' },
  { value: 'ubuntu/22.04/cloud', label: 'Ubuntu 22.04' },
  { value: 'ubuntu/24.04/cloud', label: 'Ubuntu 24.04' }
]
export const lxcDists = [
  { dist: 'debian', release: '12', label: 'Debian 12 (bookworm)' },
  { dist: 'debian', release: '13', label: 'Debian 13 (trixie)' },
  { dist: 'ubuntu', release: '22.04', label: 'Ubuntu 22.04 LTS' },
  { dist: 'ubuntu', release: '24.04', label: 'Ubuntu 24.04 LTS' }
]

// ---- KVM Windows 安装（guest_os，后端白名单同源） ----
export const winVersions = [
  { value: 'win10', label: 'Windows 10' },
  { value: 'win11', label: 'Windows 11（UEFI + TPM）' },
  { value: 'win2k19', label: 'Windows Server 2019' },
  { value: 'win2k22', label: 'Windows Server 2022' },
  { value: 'win2k25', label: 'Windows Server 2025（UEFI + TPM）' }
]
export const isWinGuest = (v: string) => v.startsWith('win')

// ---- 内置镜像下载源（国内=清华 TUNA / 中科大 USTC / 阿里，国际=官方源） ----
// 收录情况各异（Debian→中科大、Ubuntu→清华+中科大、Rocky→中科大+阿里、Alma→仅官方），
// 未收录的镜像在对应源下禁用按钮。
export type ImageMirrorId = 'official' | 'tuna' | 'ustc' | 'aliyun'
export const imageMirrorOptions: { value: ImageMirrorId; label: string }[] = [
  { value: 'official', label: '官方源（国际）' },
  { value: 'tuna', label: '清华大学镜像' },
  { value: 'ustc', label: '中科大镜像' },
  { value: 'aliyun', label: '阿里云镜像' }
]
export const imageMirrorName = (id: ImageMirrorId): string =>
  ({ official: '官方源', tuna: '清华大学镜像站', ustc: '中科大镜像站', aliyun: '阿里云镜像站' }[id])
// builtinUrlFor 镜像在指定下载源下的 URL：官方恒有；国内镜像站未收录返回空。
export const builtinUrlFor = (img: BuiltinImage, mirrorId: ImageMirrorId): string => {
  if (mirrorId === 'official') return img.url
  return img.mirrors?.find((m) => m.id === mirrorId)?.url || ''
}

// ---- Incus simplestreams 镜像库预设（settings.image_remote） ----
// 2026-12-12 实测：TUNA lxc-images 的 simplestreams 索引经 302 重定向到
// meta/simplestreams/v1/ 可用（incus 客户端自动跟随）；中科大未收录 lxc-images、
// 浙大 streams 404、南大公网不可达，均不纳入预设，保留手填自定义。
export const incusRemoteOptions = [
  { value: 'https://images.linuxcontainers.org', label: '官方源（国际）' },
  { value: 'https://mirrors.tuna.tsinghua.edu.cn/lxc-images/', label: '清华大学镜像' }
]

const emptyCreate = () => ({
  engine: 'lxc' as 'lxc' | 'kvm' | 'incus',
  name: '', vcpu: 1, memGB: 1, diskGB: 10,
  dist: 'debian', release: '12',
  type: 'container' as 'container' | 'vm', alias: 'debian/12/cloud',
  mode: 'cloud' as 'cloud' | 'iso', image: '', user: 'debian', password: '',
  guestOS: '', // KVM 访客系统：'' = Linux；Windows 为 win10/win11/win2k19/win2k22/win2k25
  sshKeys: '', // SSH 公钥（多行，一行一个；KVM cloud / Incus 经 cloud-init 注入）
  bridge: '', macvtap: ''
})
const emptySettings = () => ({
  kvm: { cpu: 8, mem_gb: 16, disk_gb: 200 },
  lxc: { cpu: 8, mem_gb: 6, disk_gb: 100 },
  tier_cpu: 8, tier_mem_gb: 16, base_reserve_gb: 4,
  overhead: { kvm: 0.5, lxc: 0.25, incus: 1 } as Record<string, number>,
  storage_dir: '', image_remote: 'https://images.linuxcontainers.org'
})

export function useVirtualizationModel() {
  const [tab, setTab] = useState<VirtTab>('instances')
  const [check, setCheck] = useState<CheckData | null>(null)
  const [checkLoading, setCheckLoading] = useState(true)
  const [insts, setInsts] = useState<InstItem[]>([])
  const [instLoading, setInstLoading] = useState(true)
  const [images, setImages] = useState<ImageItem[]>([])
  const [builtinCloud, setBuiltinCloud] = useState<BuiltinImage[]>([])
  const [tasks, setTasks] = useState<TaskItem[]>([])
  const [busy, setBusy] = useState<string>('')
  const [engineBusy, setEngineBusy] = useState<string>('')

  // 控制台（定义提前：loadInstances 的「创建后自动进控制台」引用它，避免 TDZ）
  const [consoleInst, setConsoleInst] = useState<InstItem | null>(null)
  const [consoleMode, setConsoleMode] = useState<'text' | 'vnc'>('text')
  const openConsole = useCallback((row: InstItem, mode: 'text' | 'vnc' = 'text') => {
    setConsoleMode(mode)
    setConsoleInst(row)
  }, [])

  // 创建向导
  const [dlgCreate, setDlgCreate] = useState(false)
  const [createForm, setCreateForm] = useState(emptyCreate)
  const [creating, setCreating] = useState(false)
  const [engineFilter, setEngineFilter] = useState('')

  // 设置（门槛调整）
  const [dlgSettings, setDlgSettings] = useState(false)
  const [settings, setSettings] = useState(emptySettings)
  const [savingCfg, setSavingCfg] = useState(false)
  const [showAdvanced, setShowAdvanced] = useState(false)

  // 镜像
  const [dlgImage, setDlgImage] = useState(false)
  const [imageUrl, setImageUrl] = useState('')
  const [imageKind, setImageKind] = useState<'iso' | 'cloud'>('iso')
  const [imageMirror, setImageMirror] = useState<ImageMirrorId>('official')
  const [pulling, setPulling] = useState(false)

  // 控制台（state 在上方已声明）

  // 端口转发（Incus）
  const [dlgForwards, setDlgForwards] = useState<InstItem | null>(null)
  const [forwards, setForwards] = useState<ForwardItem[]>([])
  const [fwdLoading, setFwdLoading] = useState(false)
  const [fwdForm, setFwdForm] = useState({ listen_port: 0, target_port: 0, protocol: 'tcp' })

  const role = useStore(authStore).role
  const isAdmin = role === 'admin'
  const canExecute = role === 'admin' || role === 'operator'


  const loadCheck = useCallback(async () => {
    try {
      const data = await api.get('/virt/check') as unknown as CheckData
      setCheck(data)
    } catch { /* 拦截器已提示 */ } finally { setCheckLoading(false) }
  }, [])

  const loadInstances = useCallback(async (silent = false) => {
    // 静默刷新（轮询）不切换 loading：DataTable 的 loading 会在「表格+遮罩 ↔ 空态」
    // 之间整块切换，轮询反复置 true/false 会造成列表每 2 秒闪一次（页面闪烁）。
    if (!silent) setInstLoading(true)
    try {
      const list = await api.get('/virt/instances') as unknown as InstItem[]
      setInsts(engineFilter ? list.filter((x) => x.engine === engineFilter) : list)
      // 创建后自动进控制台：目标实例首次出现在同步列表即打开一次（详见 autoConsoleRef）
      if (autoConsoleRef.current) {
        const target = autoConsoleRef.current
        const found = list.find((x) => x.engine === target.engine && x.name === target.name)
        if (found) {
          autoConsoleRef.current = null
          openConsole(found, target.mode)
        }
      }
    } catch {
      if (!silent) setInsts([])
    } finally {
      if (!silent) setInstLoading(false)
    }
  }, [engineFilter, openConsole])

  const loadImages = useCallback(async () => {
    try {
      const data = await api.get('/virt/images') as unknown as { items: ImageItem[]; builtin_cloud: BuiltinImage[] }
      setImages(data?.items || [])
      setBuiltinCloud(data?.builtin_cloud || [])
    } catch { setImages([]) }
  }, [])

  const loadTasks = useCallback(async () => {
    try {
      const list = await api.get('/virt/tasks') as unknown as TaskItem[]
      // 无变化时复用旧引用，避免每 2s 的无谓全页重渲染
      setTasks((prev) => sameTasks(prev, list) ? prev : list)
      // 有进行中的任务（创建/安装/下载）时实例状态可能刚变化：静默刷新实例
      if (list.some((x) => x.status === 'running')) void loadInstances(true)
    } catch { /* 忽略 */ }
  }, [loadInstances])

  const syncNow = useCallback(async () => {
    setBusy('sync')
    try { await api.post('/virt/sync'); void loadInstances() } finally { setBusy('') }
  }, [loadInstances])

  const install = useCallback(async (kind: string) => {
    setEngineBusy(kind)
    try {
      await api.post(`/virt/engines/${kind}/install`, {}, { timeout: 60000 })
      toast.success('安装已开始，请关注任务进度')
      void loadCheck(); void loadTasks()
    } finally { setEngineBusy('') }
  }, [loadCheck, loadTasks])

  const uninstall = useCallback(async (r: EngineReport) => {
    try {
      await confirmBox({
        title: `卸载 ${r.name}`,
        content: `确认卸载 ${r.name} 入口？（入口下还有实例时会被拒绝；软件包卸载后已装数据保留）`,
        danger: true
      })
    } catch { return }
    setEngineBusy(r.kind)
    try {
      await api.post(`/virt/engines/${r.kind}/uninstall`, {}, { timeout: 60000 })
      toast.success('卸载已开始')
      void loadCheck(); void loadTasks()
    } finally { setEngineBusy('') }
  }, [loadCheck, loadTasks])

  const openCreate = () => { setCreateForm(emptyCreate()); setDlgCreate(true) }
  const updateCreate = <K extends keyof ReturnType<typeof emptyCreate>>(key: K, value: ReturnType<typeof emptyCreate>[K]) =>
    setCreateForm((f) => ({ ...f, [key]: value }))

  // 创建成功后自动进控制台（可视化操作）：KVM ISO → VNC 图形安装界面，KVM 云镜像 →
  // 串口控制台看启动过程。创建 API 返回时实例还没入库（长任务完成才 upsertInstance），
  // 用 ref 挂起目标，实例首次出现在同步列表即打开一次。LXC/Incus 创建后是停止态，
  // 控制台连不上，不自动开。
  const autoConsoleRef = useRef<{ engine: 'kvm'; name: string; mode: 'text' | 'vnc' } | null>(null)

  const createInstance = useCallback(async () => {
    const f = createForm
    if (!f.name.trim()) return toast.warning('请填写实例名')
    if (!/^[a-z0-9][a-z0-9-_.]{1,63}$/.test(f.name)) return toast.warning('实例名需为 2-64 位小写字母/数字，可含 -_.，以字母或数字开头')
    if (!f.vcpu || !f.memGB || !f.diskGB) return toast.warning('请填写 CPU / 内存 / 磁盘')
    const win = f.engine === 'kvm' && isWinGuest(f.guestOS)
    if (f.engine === 'kvm' && !f.image.trim()) return toast.warning(f.mode === 'iso' ? '请选择 ISO 镜像' : '请选择云镜像')
    if (f.engine === 'kvm' && f.mode === 'cloud' && !f.password.trim()) return toast.warning('请填写注入密码（cloud-init）')
    // WEB-17：Incus 用户选择的是镜像别名（f.alias），此前提交仍取 f.image 发送空值——
    // 按引擎区分：Incus 把 alias 映射到后端 image 字段。
    if (f.engine === 'incus' && !f.alias.trim()) return toast.warning('请选择镜像别名')
    setCreating(true)
    try {
      // Windows 无 cloud-init：注入字段一律清空提交（后端显式拒绝非空）
      await api.post('/virt/instances', {
        engine: f.engine, type: f.engine === 'kvm' ? 'vm' : f.type,
        name: f.name, vcpu: f.vcpu, memory_mb: Math.round(f.memGB * 1024), disk_gb: f.diskGB,
        dist: f.dist, release: f.release, image: f.engine === 'incus' ? f.alias : f.image, mode: f.mode,
        guest_os: f.engine === 'kvm' ? f.guestOS : '',
        user: win ? '' : f.user, password: win ? '' : f.password, ssh_pub_keys: win ? '' : f.sshKeys,
        bridge: f.bridge, macvtap: f.macvtap
      }, { timeout: 60000 })
      if (f.engine === 'kvm') {
        autoConsoleRef.current = { engine: 'kvm', name: f.name, mode: f.mode === 'iso' ? 'vnc' : 'text' }
      }
      toast.success(f.engine === 'kvm' && f.mode === 'iso' ? '创建任务已开始，完成后自动打开 VNC 图形安装界面' : '创建任务已开始（模板/镜像下载需数分钟），请关注任务进度')
      setDlgCreate(false)
      void loadTasks(); void loadInstances()
    } finally { setCreating(false) }
  }, [createForm, loadTasks, loadInstances])

  const power = useCallback(async (row: InstItem, action: string) => {
    setBusy(`p${row.id}`)
    try {
      const resp = await api.post(`/virt/instances/${row.id}/${action}`) as { warn?: string }
      if (resp?.warn) toast.warning(resp.warn)
      else toast.success({ start: '已启动', stop: '已停止', restart: '已重启', 'force-stop': '已强制停止' }[action] || '操作完成')
      void loadInstances(); void loadCheck()
    } finally { setBusy('') }
  }, [loadInstances, loadCheck])

  const removeInst = useCallback(async (row: InstItem) => {
    // 两段确认（§8.3 不变量）：第一段确认删除，第二段确认「是否删磁盘」（默认不删）
    try {
      await confirmBox({
        title: `删除实例「${row.name}」`,
        content: `确认删除 ${row.engine_name} 实例「${row.name}」？该操作不可恢复。`,
        danger: true
      })
    } catch { return }
    let disks = false
    try {
      await confirmBox({
        title: '是否同时删除磁盘？',
        content: '点「确定」将连同磁盘数据一起删除（不可找回）；点「取消」仅删除实例本身、保留磁盘文件。',
        danger: true,
        okText: '删除实例和磁盘',
        cancelText: '保留磁盘'
      })
      disks = true
    } catch { /* 保留磁盘继续删除 */ }
    setBusy(`d${row.id}`)
    try {
      await api.delete(`/virt/instances/${row.id}`, { params: disks ? { disks: 1 } : {} })
      toast.success(disks ? '实例与磁盘已删除' : '实例已删除（磁盘数据保留）')
      void loadInstances(); void loadCheck()
    } finally { setBusy('') }
  }, [loadInstances, loadCheck])

  const resize = useCallback(async (row: InstItem, vcpu: number, memGB: number) => {
    setBusy(`r${row.id}`)
    try {
      await api.post(`/virt/instances/${row.id}/resize`, { vcpu, memory_mb: Math.round(memGB * 1024) })
      toast.success('规格已更新（重启实例后生效）')
      void loadInstances()
    } finally { setBusy('') }
  }, [loadInstances])

  // ejectISO 弹出 KVM 虚拟机光驱里的 ISO（Windows 装完弹出安装盘，重启不再进安装器）。
  const ejectISO = useCallback(async (row: InstItem) => {
    setBusy(`e${row.id}`)
    try {
      await api.post(`/virt/instances/${row.id}/eject-iso`)
      toast.success('ISO 已弹出，重启后将直接从磁盘引导')
    } catch { /* 拦截器已提示 */ } finally { setBusy('') }
  }, [])

  // ---- 镜像 ----
  const openImageDlg = () => { setImageUrl(''); setDlgImage(true) }
  const pullImage = useCallback(async () => {
    if (!/^https?:\/\//.test(imageUrl.trim())) return toast.warning('请填写 http(s):// 开头的镜像 URL')
    setPulling(true)
    try {
      await api.post('/virt/images/url', { url: imageUrl.trim(), kind: imageKind })
      toast.success('下载任务已开始（支持断点续传），请关注任务进度')
      setDlgImage(false)
      void loadImages(); void loadTasks()
    } finally { setPulling(false) }
  }, [imageUrl, imageKind, loadImages, loadTasks])

  const uploadImage = useCallback(async (file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('kind', imageKind)
    setPulling(true)
    try {
      await api.post('/virt/images', fd, { timeout: 0, headers: { 'Content-Type': 'multipart/form-data' } })
      toast.success('镜像已上传')
      setDlgImage(false)
      void loadImages()
    } finally { setPulling(false) }
  }, [imageKind, loadImages])

  const deleteImage = useCallback(async (row: ImageItem) => {
    try { await confirmBox({ title: '删除镜像', content: `确认删除镜像「${row.name}」？`, danger: true }) } catch { return }
    await api.delete(`/virt/images/${row.id}`)
    void loadImages()
  }, [loadImages])

  const downloadBuiltin = useCallback(async (img: BuiltinImage) => {
    const url = builtinUrlFor(img, imageMirror)
    if (!url) return toast.warning(`${imageMirrorName(imageMirror)}未收录「${img.name}」，请切换下载源`)
    try {
      await api.post('/virt/images/url', { url, kind: 'cloud', name: img.name })
      toast.success('云镜像下载已开始（支持断点续传）')
      setDlgImage(false)
      void loadImages(); void loadTasks()
    } catch { /* 拦截器已提示 */ }
  }, [imageMirror, loadImages, loadTasks])

  // ---- 任务 ----
  const cancelTask = useCallback(async (id: string) => {
    try { await api.post(`/virt/tasks/${id}/cancel`) } catch { /* 拦截器已提示 */ }
    void loadTasks()
  }, [loadTasks])

  // ---- 设置 ----
  const openSettings = () => {
    if (check) setSettings({
      kvm: { ...check.config.kvm }, lxc: { ...check.config.lxc },
      tier_cpu: check.config.tier_cpu, tier_mem_gb: check.config.tier_mem_gb,
      base_reserve_gb: check.config.base_reserve_gb, overhead: { ...check.config.overhead },
      storage_dir: check.config.storage_dir, image_remote: check.config.image_remote
    })
    setShowAdvanced(false)
    setDlgSettings(true)
  }
  const updateSettings = (patch: Partial<ReturnType<typeof emptySettings>>) => setSettings((s) => ({ ...s, ...patch }))
  const saveSettings = useCallback(async () => {
    setSavingCfg(true)
    try {
      await api.put('/virt/config', settings)
      toast.success('配置已保存（已装入口与已有实例不受影响）')
      setDlgSettings(false)
      void loadCheck()
    } finally { setSavingCfg(false) }
  }, [settings, loadCheck])
  const restoreDefault = useCallback(() => {
    setSettings({ ...emptySettings(), storage_dir: settings.storage_dir })
    toast.info('已恢复默认值，点击保存生效')
  }, [settings.storage_dir])

  // ---- 端口转发（仅 Incus） ----
  const openForwards = useCallback(async (row: InstItem) => {
    setDlgForwards(row); setFwdLoading(true); setFwdForm({ listen_port: 0, target_port: 0, protocol: 'tcp' })
    try { setForwards(await api.get(`/virt/instances/${row.id}/forwards`) as unknown as ForwardItem[]) }
    catch { setForwards([]) } finally { setFwdLoading(false) }
  }, [])
  const addForward = useCallback(async () => {
    if (!dlgForwards) return
    if (fwdForm.listen_port < 1024 || fwdForm.listen_port > 65535) return toast.warning('宿主机监听端口需在 1024-65535')
    if (fwdForm.target_port < 1 || fwdForm.target_port > 65535) return toast.warning('实例目标端口需在 1-65535')
    try {
      await api.post(`/virt/instances/${dlgForwards.id}/forwards`, fwdForm)
      toast.success('转发已添加（实例运行中即时生效）')
      await openForwards(dlgForwards)
    } catch { /* 拦截器已提示 */ }
  }, [dlgForwards, fwdForm, openForwards])
  const delForward = useCallback(async (row: InstItem, f: ForwardItem) => {
    try {
      await api.delete(`/virt/instances/${row.id}/forwards/${f.listen_port}`, { params: { protocol: f.protocol } })
      await openForwards(row)
    } catch { /* 拦截器已提示 */ }
  }, [openForwards])

  // ---- 控制台 ----

  const closeConsole = useCallback(() => setConsoleInst(null), [])

  // 初始化加载 + 轮询（2s 轮任务，任务回调内决定是否顺带刷新实例；15s 轮实例与检测）。
  // 初始化套 setTimeout(0)：与 Dns 页同款，避免 effect 同步 setState 的级联渲染。
  useEffect(() => {
    const init = window.setTimeout(() => {
      void loadCheck(); void loadInstances(); void loadImages(); void loadTasks()
    }, 0)
    const t1 = window.setInterval(() => { void loadTasks() }, 2000)
    const t2 = window.setInterval(() => { void loadInstances(true); void loadCheck() }, 15000)
    return () => { window.clearTimeout(init); window.clearInterval(t1); window.clearInterval(t2) }
  }, [loadCheck, loadInstances, loadImages, loadTasks])

  const activeTasks = tasks.filter((x) => x.status === 'running')
  const usableEngines = (check?.engines || []).filter((e) => e.display)

  return {
    tab, setTab, check, checkLoading, insts, instLoading, images, builtinCloud, tasks, activeTasks, busy, engineBusy,
    isAdmin, canExecute, engineFilter, setEngineFilter,
    loadCheck, loadInstances, loadImages, syncNow,
    install, uninstall,
    dlgCreate, setDlgCreate, createForm, updateCreate, openCreate, creating, createInstance,
    usableEngines,
    dlgSettings, setDlgSettings, settings, updateSettings, openSettings, saveSettings, savingCfg, restoreDefault, showAdvanced, setShowAdvanced,
    dlgImage, setDlgImage, openImageDlg, imageUrl, setImageUrl, imageKind, setImageKind, imageMirror, setImageMirror, pulling, pullImage, uploadImage, deleteImage, downloadBuiltin,
    cancelTask,
    dlgForwards, setDlgForwards, forwards, fwdLoading, fwdForm, setFwdForm, openForwards, addForward, delForward,
    consoleInst, consoleMode, openConsole, closeConsole,
    power, removeInst, resize, ejectISO
  }
}