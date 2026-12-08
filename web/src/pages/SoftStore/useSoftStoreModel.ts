import { useEffect, useRef, useState, type Dispatch, type MutableRefObject, type SetStateAction } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

// ---- 类型 ----
export type StoreTab = 'apps' | 'scripts' | 'sources' | 'runtime' | 'installed'
export type SourceFilter = 'all' | 'builtin' | 'remote' | 'local'
export type RtFilterMode = 'common' | 'lts' | 'all'

export interface ScriptParam {
  key: string
  label?: string
  def?: string
  options?: Array<{ label: string; value: string }>
  [key: string]: any
}

export interface AppTemplate {
  key: string
  name: string
  desc?: string
  version?: string
  icon?: string
  category?: string
  kind: string
  source?: string
  source_name?: string
  params?: ScriptParam[]
  default_version?: string
  dynamic_versions?: boolean
  versions?: any[]
  versions_param?: string
  soft_sources?: string[]
  [key: string]: any
}

export interface CustomScript {
  name: string
  title?: string
  desc?: string
  head?: string
  version?: string
  category?: string
  icon?: string
  params?: ScriptParam[]
  [key: string]: any
}

export interface AppSourceRow {
  id: string
  name: string
  url: string
  enabled?: boolean
  builtin?: boolean
  err?: string
  count?: number
  updated?: string
  [key: string]: any
}

export interface RuntimeInstalled {
  id: number
  version: string
  is_default?: boolean
  dir?: string
  created_at?: string
  [key: string]: any
}

export interface RuntimeLang {
  key: string
  name: string
  desc?: string
  sources?: Array<{ id: string; name: string }>
  installed?: RuntimeInstalled[]
  [key: string]: any
}

export interface AppInstanceRow {
  app: {
    id: number
    name: string
    app_key: string
    kind: string
    version?: string
    login_url?: string
    created_at?: string
    tool?: string
    [key: string]: any
  }
  status: string
  [key: string]: any
}

export interface ScriptFormState {
  name: string
  title: string
  desc: string
  version: string
  category: string
  icon: string
  params: ScriptParam[]
  content: string
  fetchUrl: string
}

export interface SourceFormState {
  id: string
  name: string
  url: string
}

export const kindLabel = (k: string) => ({ native: '二进制', package: '系统包', compose: '容器', script: '脚本' } as Record<string, string>)[k] || k
export const sourceLabel = (t: AppTemplate) => (t.source === 'builtin' ? '内置' : t.source === 'local' ? '本地脚本' : t.source_name || '仓库')
export const isSecretParam = (k: string) => String(k || '').includes('pass') || k === 'password'
export const paramOptions = (p: ScriptParam) => (p.options || []).map((o: any) => ({ label: o.label, value: String(o.value) }))

// ---- 运行时镜像/源静态选项 ----
const registryOptions = [
  { id: 'https://registry.npmmirror.com', name: 'npmmirror 中国镜像' },
  { id: 'https://registry.npmjs.org', name: 'npm 官方' },
  { id: 'https://mirrors.cloud.tencent.com/npm/', name: '腾讯云镜像' },
  { id: 'https://mirrors.huaweicloud.com/repository/npm/', name: '华为云镜像' }
]
const pypiOptions = [
  { id: 'https://pypi.tuna.tsinghua.edu.cn/simple/', name: '清华大学镜像（社区首选）' },
  { id: 'https://mirrors.aliyun.com/pypi/simple/', name: '阿里云镜像' },
  { id: 'https://pypi.mirrors.ustc.edu.cn/simple/', name: '中科大镜像' },
  { id: 'https://repo.huaweicloud.com/repository/pypi/simple/', name: '华为云镜像' },
  { id: 'https://mirrors.cloud.tencent.com/pypi/simple/', name: '腾讯云镜像' },
  { id: 'https://pypi.doubanio.com/simple/', name: '豆瓣镜像' },
  { id: 'https://pypi.org/simple/', name: 'PyPI 官方' }
]
const composerMirrorOptions = [
  { id: 'https://mirrors.aliyun.com/composer/', name: '阿里云镜像（首选）' },
  { id: 'https://mirrors.cloud.tencent.com/composer/', name: '腾讯云镜像' },
  { id: 'https://repo.huaweicloud.com/repository/php/', name: '华为云镜像' },
  { id: 'https://packagist.cn', name: 'Packagist CN' },
  { id: 'https://packagist.org', name: 'Packagist 官方' }
]
const peclOptions = [
  { id: 'https://pecl.php.net', name: 'PECL 官方' },
  { id: 'https://mirrors.aliyun.com/pecl/', name: '阿里云镜像' },
  { id: 'https://mirrors.tuna.tsinghua.edu.cn/pecl/', name: '清华 TUNA' }
]

const toSelectOptions = (list: Array<{ id: string; name: string }>) =>
  list.map((o) => ({ label: o.name, value: o.id }))
export const registrySelectOptions = toSelectOptions(registryOptions)
export const pypiSelectOptions = toSelectOptions(pypiOptions)
export const composerSelectOptions = toSelectOptions(composerMirrorOptions)
export const peclSelectOptions = toSelectOptions(peclOptions)
export const rtModeOptions: Array<{ value: RtFilterMode; label: string }> = [
  { value: 'common', label: '常用版本' },
  { value: 'lts', label: '仅 LTS' },
  { value: 'all', label: '全部版本' }
]

const emptyScriptForm = (): ScriptFormState => ({ name: '', title: '', desc: '', version: '', category: '', icon: '', params: [], content: '', fetchUrl: '' })

// 跨 await / 同步连发 setter 之后要读「当下」的值；ref 与 state 成对更新，state 只喂给渲染。
function useRefState<T>(initial: T): [T, MutableRefObject<T>, Dispatch<SetStateAction<T>>] {
  const [value, setValue] = useState<T>(initial)
  const ref = useRef<T>(initial)
  const set = (next: SetStateAction<T>) => {
    ref.current = typeof next === 'function' ? (next as (prev: T) => T)(ref.current) : next
    setValue(ref.current)
  }
  return [value, ref, set]
}

export function useSoftStoreModel() {
  const [storeTab, setStoreTab] = useState<StoreTab>('apps')
  const [keyword, setKeyword] = useState('')
  const [loading, setLoading] = useState(false)
  const [booted, setBooted] = useState(false)

  // ---- 商店目录 ----
  const [templates, setTemplates] = useState<AppTemplate[]>([])
  const [catFilter, setCatFilter] = useState('all')
  const [sourceFilter, setSourceFilter] = useState<SourceFilter>('all')

  // ---- 脚本包 ----
  const [customScripts, setCustomScripts] = useState<CustomScript[]>([])
  const [scriptDlg, setScriptDlg] = useState(false)
  const [scriptEditing, setScriptEditing] = useState(false)
  const [scriptSaving, setScriptSaving] = useState(false)
  const [scriptForm, scriptFormRef, setScriptForm] = useRefState<ScriptFormState>(emptyScriptForm())
  const [scriptFetching, setScriptFetching] = useState(false)
  const [scriptLogDlg, setScriptLogDlg] = useState(false)
  const [scriptLogName, setScriptLogName] = useState('')
  const [scriptLogContent, setScriptLogContent] = useState('')

  // ---- 仓库源 ----
  const [appSources, setAppSources] = useState<AppSourceRow[]>([])
  const [srcDlg, setSrcDlg] = useState(false)
  const [srcEditing, setSrcEditing] = useState(false)
  const [srcSaving, setSrcSaving] = useState(false)
  const [srcForm, setSrcForm] = useState<SourceFormState>({ id: '', name: '', url: '' })
  const [refreshingId, setRefreshingId] = useState<string>('')
  const [refreshing, setRefreshing] = useState(false) // 顶部「刷新」：从仓库更新全部脚本期间显示加载态

  // ---- 安装/实例管理（沿用安装引擎）----
  const [apps, setApps] = useState<AppInstanceRow[]>([])
  const [sources, setSources] = useState<any[]>([])
  const [ghAccel, ghAccelRef, setGhAccel] = useRefState('')
  const [ghSaving, setGhSaving] = useState(false)
  const [loginDlg, setLoginDlg] = useState(false)
  const [loginRow, setLoginRow] = useState<any>(null)

  const [dlg, , setDlg] = useRefState(false)
  const [deploying, , setDeploying] = useRefState(false)
  const [cur, curRef, setCur] = useRefState<AppTemplate | null>(null)
  const [instName, setInstName] = useState('')
  const [instSource, setInstSource] = useState('auto')
  const [instVer, instVerRef, setInstVer] = useRefState('')
  const [instParams, setInstParams] = useState<Record<string, string>>({})
  const [openFw, setOpenFw] = useState(false)

  const [logDlg, setLogDlg] = useState(false)
  const [logName, setLogName] = useState('')
  const [logContent, setLogContent] = useState('')

  // ---- 升级 ----
  const [upDlg, setUpDlg] = useState(false)
  const [upRow, setUpRow] = useState<AppInstanceRow | null>(null)
  const [upVer, upVerRef, setUpVer] = useRefState('')
  const [upVersions, setUpVersions] = useState<any[]>([])
  const [upRunning, setUpRunning] = useState(false)

  // ---- 运行环境（功能保留）----
  const [runtimes, runtimesRef, setRuntimes] = useRefState<RuntimeLang[]>([])
  const [rtDlg, rtDlgRef, setRtDlg] = useRefState(false)
  const [rtLang, rtLangRef, setRtLang] = useRefState<RuntimeLang | null>(null)
  const [rtSource, rtSourceRef, setRtSource] = useRefState('')
  const [rtVersions, setRtVersions] = useState<any[]>([])
  const [rtFilter, setRtFilter] = useState('')
  const [rtLoading, setRtLoading] = useState(false)
  const [installingVer, setInstallingVer] = useState('')
  const [rtFilterMode, setRtFilterMode] = useState<RtFilterMode>('common')
  const [npmRegistry, setNpmRegistry] = useState('')
  const [regLoading, setRegLoading] = useState(false)
  const [pypiIndex, setPypiIndex] = useState('')
  const [pypiLoading, setPypiLoading] = useState(false)
  const [composerUrl, setComposerUrl] = useState('')
  const [composerLoading, setComposerLoading] = useState(false)
  const [composerInstalling, setComposerInstalling] = useState(false)
  const [composerInstalled, setComposerInstalled] = useState(false)
  const [peclMirror, setPeclMirror] = useState('')

  const disposedRef = useRef(false)
  const loadAllRef = useRef<() => Promise<void>>(async () => {})

  // ---- 商店目录派生 ----
  const builtinCount = templates.filter((t) => t.source === 'builtin').length
  const remoteCount = templates.filter((t) => t.source === 'remote').length
  const localCount = templates.filter((t) => t.source === 'local').length
  const catOptions = (() => {
    const cats = new Set<string>()
    for (const t of templates) if (t.category) cats.add(t.category)
    return [{ value: 'all', label: '全部分类' }, ...[...cats].sort().map((c) => ({ value: c, label: c }))]
  })()
  const sourceFilterOptions: Array<{ value: SourceFilter; label: string }> = [
    { value: 'all', label: `全部 ${templates.length}` },
    { value: 'builtin', label: `内置 ${builtinCount}` },
    { value: 'remote', label: `仓库 ${remoteCount}` },
    { value: 'local', label: `本地 ${localCount}` }
  ]
  const filteredTemplates = templates.filter((t) => {
    const q = keyword.trim().toLowerCase()
    if (sourceFilter !== 'all' && t.source !== sourceFilter) return false
    if (catFilter !== 'all' && t.category !== catFilter) return false
    if (!q) return true
    return [t.name, t.key, t.desc, t.category, kindLabel(t.kind)].some((v) => String(v || '').toLowerCase().includes(q))
  })

  // ---- 安装抽屉派生 ----
  // 下载源置灰时显示原因（nginx.org/packages.redis.io 官方仓库无通用镜像站收录，如实标注）
  const sourceHint = (() => {
    const c = cur
    if (!c || !instVer || instVer === 'distro') return ''
    if (c.key === 'nginx-pkg' || c.key === 'redis-pkg') return '该历史版本无通用镜像站收录，仅官方直连（auto/official）可选'
    if (c.key === 'mariadb') return '该历史版本仅官方直连与阿里云镜像可选'
    if (c.key === 'postgresql-pkg') return '该历史版本仅官方直连与阿里云/腾讯镜像可选'
    return ''
  })()
  const sourceHelp = [
    sourceHint,
    '镜像站仅收录部分软件（未收录的源会置灰）；GitHub 类发布走加速通道，直连失败可在「应用源 → GitHub 加速」配置自定义加速地址'
  ].filter(Boolean).join('；')
  const versionHelp = cur?.dynamic_versions
    ? '版本清单实时取自应用源声明的镜像站目录（仅展示镜像站实际收录的版本）。'
    : '版本清单来自官方源和镜像目录，与面板运行在 Windows 还是 Linux 无关。'
  const curVersionOptions = (cur?.versions || []).map((v: any) => ({
    label: v.note ? `${v.version}（${v.note}）` : String(v.version),
    value: String(v.version)
  }))
  const downloadSourceOptions = sources.map((s: any) => ({ label: s.name, value: String(s.id), disabled: sourceDisabled(String(s.id)) }))
  // 动态版本场景下，versions_param 声明的参数由版本下拉接管，不再重复渲染输入框
  const visibleParams = (() => {
    const c = cur
    const list = c?.params || []
    if (c?.dynamic_versions && c?.versions?.length) {
      const key = c.versions_param
      return list.filter((p) => p.key !== key)
    }
    return list
  })()

  const upVersionOptions = upVersions.map((v: any) => ({
    label: v.note ? `${v.version}（${v.note}）` : String(v.version),
    value: String(v.version)
  }))

  const filteredRuntimes = (() => {
    const q = keyword.trim().toLowerCase()
    if (!q) return runtimes
    return runtimes.filter((r) => [r.name, r.key, r.desc].some((v) => String(v || '').toLowerCase().includes(q)))
  })()

  // ---- 运行时抽屉派生 ----
  const rtSourceOptions = (rtLang?.sources || []).map((s) => ({ label: s.name, value: s.id }))
  const rtInstalled: RuntimeInstalled[] = rtLang?.installed || []
  const rtInstalledOptions = rtInstalled.map((i) => ({ label: i.version, value: String(i.id) }))
  const defaultInstId = (() => {
    const d = rtInstalled.find((i) => i.is_default)
    return d ? String(d.id) : undefined
  })()
  const filteredVersions = (() => {
    let list = rtVersions
    if (rtFilterMode === 'lts') list = list.filter((v) => v.lts)
    else if (rtFilterMode === 'common') {
      const newest = list[0]?.version
      list = list.filter((v) => v.lts || v.version === newest)
    }
    const f = rtFilter.trim().toLowerCase()
    if (!f) return list
    return list.filter((v) => v.version.toLowerCase().includes(f))
  })()

  // ---- 加载 ----
  const load = async () => {
    setLoading(true)
    try {
      const raw: any = await api.get('/apps/templates')
      setTemplates(raw.filter((t: any) => t.kind !== 'compose'))
      setApps(((await api.get('/apps')) as any).filter((a: any) => a.app.kind !== 'compose'))
      setSources((await api.get('/apps/soft-sources')) as any)
    } finally {
      setLoading(false)
      setBooted(true)
    }
  }

  const loadGhAccel = async () => {
    try {
      const d: any = await api.get('/apps/github-accel')
      setGhAccel(d.url || '')
    } catch { /* 回读失败保持空 */ }
  }

  const loadScripts = async () => {
    try {
      setCustomScripts((await api.get('/apps/scripts')) as any)
    } catch {
      setCustomScripts([])
    }
  }

  const loadSourcesList = async () => {
    try {
      setAppSources((await api.get('/apps/sources')) as any)
    } catch {
      setAppSources([])
    }
  }

  const loadRuntimes = async () => {
    try {
      setRuntimes((await api.get('/runtimes')) as any)
    } catch {
      setRuntimes([])
    }
  }

  const loadAll = async () => {
    void load()
    void loadGhAccel()
    void loadScripts()
    void loadSourcesList()
    void loadRuntimes()
  }

  // loadAllRef 每渲染同步为最新 loadAll；boot/mount 效果经 ref 间接调用
  useEffect(() => { loadAllRef.current = loadAll })

  const saveGhAccel = async () => {
    setGhSaving(true)
    try {
      const d: any = await api.put('/apps/github-accel', { url: ghAccelRef.current })
      setGhAccel(d.url || '')
      toast.success(ghAccelRef.current ? 'GitHub 加速已保存' : 'GitHub 加速已清除')
      void load() // 刷新下载源列表（自定义条目显隐随配置变化）
    } finally {
      setGhSaving(false)
    }
  }

  // ---- 脚本包 ----
  const updateScriptForm = (patch: Partial<ScriptFormState>) => setScriptForm((current) => ({ ...current, ...patch }))
  const addScriptParam = () => setScriptForm((current) => ({ ...current, params: [...current.params, { key: '', label: '', def: '' }] }))
  const updateScriptParam = (idx: number, patch: Partial<ScriptParam>) =>
    setScriptForm((current) => ({ ...current, params: current.params.map((p, i) => (i === idx ? { ...p, ...patch } : p)) }))
  const removeScriptParam = (idx: number) =>
    setScriptForm((current) => ({ ...current, params: current.params.filter((_, i) => i !== idx) }))

  const openScriptDlg = () => {
    setScriptEditing(false)
    setScriptForm(emptyScriptForm())
    setScriptDlg(true)
  }

  const fetchScript = async () => {
    const u = scriptFormRef.current.fetchUrl.trim()
    if (!/^https?:\/\//.test(u)) {
      toast.warning('请填写 http(s) 脚本地址')
      return
    }
    setScriptFetching(true)
    try {
      const d: any = await api.post('/apps/scripts/fetch', { url: u })
      updateScriptForm({ content: d.content || '' })
      // 脚本名为空时按 URL 文件名自动填充
      if (!scriptFormRef.current.name.trim()) {
        const base = u.split('?')[0].split('#')[0].split('/').pop() || ''
        if (base.endsWith('.sh')) updateScriptForm({ name: base.slice(0, -3).toLowerCase().replace(/[^a-z0-9_-]/g, '-') })
      }
      toast.success('脚本内容已获取')
    } catch {
      /* 拉取失败提示由全局错误处理展示 */
    } finally {
      setScriptFetching(false)
    }
  }

  const editScript = async (name: string) => {
    try {
      const d: any = await api.get(`/apps/scripts/${name}`)
      setScriptEditing(true)
      // 保留 fetchUrl（旧 Object.assign 语义：仅覆盖列出的字段）
      setScriptForm((current) => ({
        ...current,
        name: d.name, title: d.title, desc: d.desc, version: d.version, category: d.category,
        icon: d.icon || '', content: d.content, params: (d.params || []).map((p: any) => ({ ...p }))
      }))
      setScriptDlg(true)
    } catch {
      toast.warning('脚本读取失败')
    }
  }

  const saveScript = async () => {
    const form = scriptFormRef.current
    const name = form.name.trim()
    if (!/^[a-z0-9][a-z0-9_-]{1,62}$/.test(name)) {
      toast.warning('脚本名仅允许小写字母数字_-（2-64 位）')
      return
    }
    if (!form.content.trim()) {
      toast.warning('脚本内容不能为空')
      return
    }
    for (const p of form.params) {
      if (p.key && !/^[a-z][a-z0-9_]{0,31}$/.test(p.key)) {
        toast.warning(`参数 key 非法：${p.key}（小写字母开头，字母数字下划线）`)
        return
      }
    }
    setScriptSaving(true)
    try {
      await api.post('/apps/scripts', {
        name, title: form.title, desc: form.desc, version: form.version,
        category: form.category, icon: form.icon, params: form.params.filter((p) => p.key), content: form.content
      })
      toast.success('脚本包已保存，可在「应用商店」安装')
      setScriptDlg(false)
      void loadAllRef.current()
    } finally {
      setScriptSaving(false)
    }
  }

  const delScript = async (name: string) => {
    try {
      await confirmBox({ title: '删除', content: `确认删除脚本包「${name}」？`, okText: '删除', cancelText: '取消', danger: true })
    } catch {
      return
    }
    await api.delete(`/apps/scripts/${name}`)
    toast.success('已删除')
    void loadAllRef.current()
  }

  const viewScriptLog = async (name: string) => {
    try {
      const d: any = await api.get(`/apps/scripts/${name}/log`)
      setScriptLogName(name)
      setScriptLogContent(d.log || '（暂无日志）')
      setScriptLogDlg(true)
    } catch {
      toast.warning('暂无日志')
    }
  }

  // ---- 仓库源 ----
  const openSrcDlg = (s?: AppSourceRow) => {
    setSrcEditing(!!s)
    setSrcForm({ id: s?.id || '', name: s?.name || '', url: s?.url || '' })
    setSrcDlg(true)
  }

  const updateSrcForm = (patch: Partial<SourceFormState>) => setSrcForm((current) => ({ ...current, ...patch }))

  const saveSource = async () => {
    if (!srcForm.name.trim() || !srcForm.url.trim()) {
      toast.warning('请填写源名称与清单地址')
      return
    }
    setSrcSaving(true)
    try {
      if (srcEditing) {
        await api.put(`/apps/sources/${srcForm.id}`, { name: srcForm.name, url: srcForm.url })
        toast.success('仓库源已更新')
      } else {
        await api.post('/apps/sources', { name: srcForm.name, url: srcForm.url })
        toast.success('仓库源已添加')
      }
      setSrcDlg(false)
      void loadAllRef.current()
    } finally {
      setSrcSaving(false)
    }
  }

  const toggleSource = async (s: AppSourceRow, enabled: boolean) => {
    await api.put(`/apps/sources/${s.id}`, { enabled })
    s.enabled = enabled
    void loadAllRef.current()
  }

  const refreshSource = async (s: AppSourceRow) => {
    setRefreshingId(s.id)
    try {
      await api.post(`/apps/sources/${s.id}/refresh`)
      toast.success('已刷新')
      void loadAllRef.current()
    } finally {
      setRefreshingId('')
    }
  }

  // 顶部「刷新」：一次点击即从全部启用仓库源重新拉取清单并更新脚本，再回读界面数据。
  const refreshAllSources = async () => {
    setRefreshing(true)
    try {
      const r: any = (await api.post('/apps/refresh-sources', {}, { timeout: 120000 })) || {}
      if (r?.errors?.length) {
        toast.warning(`刷新完成，但 ${r.errors.length} 个源失败：${r.errors[0]}`)
      } else {
        toast.success(`已从仓库更新 ${r.sources} 个源、${r.apps} 个应用脚本${r.changed ? `（${r.changed} 个源清单有变化）` : ''}`)
      }
    } catch {
      /* 失败提示由 api 拦截器统一展示 */
    } finally {
      setRefreshing(false)
      void loadAllRef.current()
    }
  }

  const delSource = async (s: AppSourceRow) => {
    try {
      await confirmBox({
        title: '删除',
        content: `确认删除仓库源「${s.name}」？其应用将从商店移除（已安装实例不受影响）。`,
        okText: '删除',
        cancelText: '取消',
        danger: true
      })
    } catch {
      return
    }
    await api.delete(`/apps/sources/${s.id}`)
    toast.success('已删除')
    void loadAllRef.current()
  }

  // ---- 安装/实例管理 ----
  const showLogin = async (row: AppInstanceRow) => {
    // N4：列表不再内联 login_pass，凭据按需从 /apps/:id/login 拉取
    try {
      setLoginRow(await api.get(`/apps/${row.app.id}/login`))
      setLoginDlg(true)
    } catch { /* 错误已由拦截器提示 */ }
  }

  const copyLogin = async (v: string | undefined, label: string) => {
    try {
      await navigator.clipboard.writeText(String(v || ''))
      toast.success(label + '已复制')
    } catch {
      toast.error('复制失败，请手动选择复制')
    }
  }

  // WEB-14：安装抽屉会话代次——A 的迟到版本响应不得把 cur 改回旧模板
  //（否则混用 B 的名称/参数与 A 的版本列表）。
  const installSeq = useRef(0)

  const openInstall = async (t: AppTemplate) => {
    const seq = ++installSeq.current
    setCur(t)
    setInstName(String(t.key || '').replace('custom:', ''))
    setInstSource('auto')
    setInstVer(t.default_version || '')
    setInstParams(Object.fromEntries((t.params || []).map((p) => [p.key, p.def || ''])))
    setDlg(true)
    // native 拉官方发行版本清单；package 拉系统镜像源内可用版本（可 pin 指定版本）；
    // 脚本应用声明 versions_url（dynamic_versions）时拉镜像站实时版本目录
    if (t.kind === 'native' || t.kind === 'package' || t.dynamic_versions) {
      try {
        const d: any = await api.get('/apps/versions', { params: { key: t.key } })
        if (seq !== installSeq.current) return
        setCur({ ...t, versions: d.versions || [] })
        if (d.default && !instVerRef.current) setInstVer(d.default)
      } catch { /* 拉取失败时无版本选择（脚本应用回落版本参数静态 options） */ }
    }
  }

  function sourceDisabled(id: string) {
    const c = cur
    if (!c) return false
    if (c.soft_sources && !c.soft_sources.includes(id)) return true
    // nginx.org 与 packages.redis.io 的历史版本没有对应的通用 apt 镜像，避免提交后才失败。
    if (c.key === 'nginx-pkg' && instVer && instVer !== 'distro') return !['auto', 'official'].includes(id)
    if (c.key === 'redis-pkg' && instVer && instVer !== 'distro') return !['auto', 'official'].includes(id)
    if (c.key === 'mariadb' && instVer && instVer !== 'distro') return !['auto', 'official', 'aliyun'].includes(id)
    if (c.key === 'postgresql-pkg' && instVer && instVer !== 'distro') return !['auto', 'official', 'aliyun', 'tencent'].includes(id)
    return false
  }

  const setInstParam = (key: string, value: string) => setInstParams((current) => ({ ...current, [key]: value }))

  const deploy = async () => {
    const target = curRef.current
    if (!instName) {
      toast.warning('请填写实例名称')
      return
    }
    // E3：脚本以 root 执行，安装前强制二次确认（内容可在脚本页核对）
    if (target?.kind === 'script') {
      try {
        await confirmBox({
          title: '脚本执行确认',
          content: '脚本将以 root 权限执行。请确认脚本来源可信（仅允许 HTTPS 地址、内容已在脚本页核对），继续安装？',
          okText: '继续安装',
          cancelText: '取消',
          danger: true
        })
      } catch { return }
    }
    setDeploying(true)
    try {
      // package 走系统镜像源（可指定源内版本 pin 安装），无下载源选择
      // G5：防火墙放行改为安装时可选（默认不自动放行公网入站）
      const payload = target?.kind === 'package'
        ? { app_key: target.key, name: instName, version: instVerRef.current, params: { ...instParams }, open_firewall: openFw }
        : { app_key: target?.key, name: instName, version: instVerRef.current, mirror: instSource, params: { ...instParams }, open_firewall: openFw }
      const d: any = await api.post('/apps', payload, { timeout: 1900000 })
      toast.success(d?.status || '安装完成')
      setDlg(false)
      // 脚本回显了登录信息 → 安装完成即弹出展示（N4：凭据按需拉取）
      if (d?.app?.login_url) {
        try {
          setLoginRow(await api.get(`/apps/${d.app.id}/login`))
        } catch {
          setLoginRow(d.app)
        }
        setLoginDlg(true)
      }
      void loadAllRef.current()
    } finally {
      setDeploying(false)
    }
  }

  const act = async (row: AppInstanceRow, action: string) => {
    await api.post(`/apps/${row.app.id}/${action}`, {}, { timeout: 900000 })
    toast.success('已执行 ' + action)
    void load()
  }

  const viewLogs = async (row: AppInstanceRow) => {
    const d: any = await api.get(`/apps/${row.app.id}/logs`)
    setLogName(row.app.name)
    setLogContent(d.content)
    setLogDlg(true)
  }

  const uninstall = async (row: AppInstanceRow) => {
    let removeData = false
    try {
      await confirmBox({ title: '卸载', content: `确认卸载「${row.app.name}」？`, okText: '卸载', cancelText: '取消', danger: true })
    } catch {
      return
    }
    try {
      await confirmBox({
        title: '删除文件',
        content: '是否同时删除安装目录（不可恢复）？',
        okText: '删除文件',
        cancelText: '保留文件',
        danger: true
      })
      removeData = true
    } catch {
      removeData = false
    }
    // 面板依赖保护：nginx 等被面板反代/网站占用的系统包需二次确认强卸
    let force = false
    try {
      await api.post(`/apps/${row.app.id}/uninstall`, { remove_data: removeData, force })
    } catch (e: any) {
      const msg = String(e?.msg || e?.message || '')
      if (!msg.includes('面板正在使用')) throw e
      try {
        await confirmBox({ title: '面板依赖警告', content: msg, okText: '仍要强制卸载', cancelText: '取消', danger: true })
      } catch {
        return
      }
      force = true
      await api.post(`/apps/${row.app.id}/uninstall`, { remove_data: removeData, force })
    }
    toast.success('已卸载')
    void loadAllRef.current()
  }

  // ---- 升级 ----
  const openUpgrade = async (row: AppInstanceRow) => {
    setUpRow(row)
    setUpVer('')
    setUpVersions([])
    setUpDlg(true)
    try {
      const d: any = await api.get('/apps/versions', { params: { key: row.app.app_key } })
      setUpVersions(d.versions || [])
      if (d.default && !upVerRef.current) setUpVer(d.default)
    } catch { /* 清单拉取失败时保持空 */ }
  }

  const doUpgrade = async () => {
    const row = upRow
    if (!upVerRef.current) {
      toast.warning('请选择目标版本')
      return
    }
    setUpRunning(true)
    try {
      await api.post(`/apps/${row?.app.id}/upgrade`, { version: upVerRef.current }, { timeout: 900000 })
      toast.success('已升级到 ' + upVerRef.current)
      setUpDlg(false)
      void load()
    } finally {
      setUpRunning(false)
    }
  }

  // ---- 运行环境 ----
  // 抽屉打开期间刷新运行时列表后回填 rtLang，让「已安装」表跟着更新
  const reloadRuntimes = async () => {
    await loadRuntimes()
    const lang = rtLangRef.current
    if (!rtDlgRef.current || !lang) return
    const fresh = runtimesRef.current.find((r) => r.key === lang.key)
    if (fresh) setRtLang(fresh)
  }

  const openRt = (r: RuntimeLang) => {
    setRtLang(r)
    setRtSource(r.sources?.[0]?.id || '')
    setRtVersions([])
    setRtFilter('')
    setRtFilterMode(r.key === 'nodejs' ? 'common' : 'all')
    setNpmRegistry('')
    setRtDlg(true)
    void loadVersions()
    if (r.key === 'nodejs') void loadRegistry()
    if (r.key === 'python') void loadPypi()
    if (r.key === 'php') { void loadComposerInfo(); void loadPecl() }
  }

  const loadRegistry = async () => {
    setRegLoading(true)
    try {
      const d: any = await api.get('/runtimes/nodejs/registry')
      setNpmRegistry(d.registry || '')
    } finally {
      setRegLoading(false)
    }
  }

  const saveRegistry = async (val: string) => {
    await api.post('/runtimes/nodejs/registry', { registry: val })
    toast.success('npm registry 已设置')
  }

  const loadPypi = async () => {
    setPypiLoading(true)
    try {
      const d: any = await api.get('/runtimes/python/pypi')
      setPypiIndex(d.index_url || '')
    } finally {
      setPypiLoading(false)
    }
  }

  const savePypi = async (val: string) => {
    await api.post('/runtimes/python/pypi', { index_url: val })
    toast.success('pip 源已设置，pip install 将走该镜像')
  }

  const setDefaultById = (id: number) => { void setDefault({ id }) }

  const loadVersions = async () => {
    const lang = rtLangRef.current
    if (!lang) return
    setRtLoading(true)
    try {
      setRtVersions((await api.get(`/runtimes/${lang.key}/versions`, { params: { source: rtSourceRef.current }, timeout: 60000 })) as any)
    } finally {
      setRtLoading(false)
    }
  }

  const installVer = async (row: any) => {
    setInstallingVer(row.version)
    try {
      // PHP 经发行版仓库安装（含仓库配置与 apt-get update），服务端上限 30 分钟
      const timeout = rtLangRef.current?.key === 'php' ? 1800000 : 900000
      const d: any = await api.post(`/runtimes/${rtLangRef.current?.key}/install`, { version: row.version, source: rtSourceRef.current }, { timeout })
      toast.success('安装完成，软链: ' + (d.links || []).join(', '))
      await reloadRuntimes()
    } finally {
      setInstallingVer('')
    }
  }

  const setDefault = async (row: { id: number }) => {
    await api.post(`/runtimes/${rtLangRef.current?.key}/set-default`, { instance_id: row.id })
    toast.success('已设为默认')
    await reloadRuntimes()
  }

  const rmRuntime = async (row: RuntimeInstalled) => {
    try {
      await confirmBox({
        title: '卸载运行时',
        content: `确认卸载 ${rtLangRef.current?.name || ''} ${row.version}？对应软链将移除。`,
        okText: '卸载',
        cancelText: '取消',
        danger: true
      })
    } catch {
      return
    }
    await api.delete(`/runtimes/${row.id}`)
    toast.success('已卸载')
    await reloadRuntimes()
  }

  const loadComposerInfo = async () => {
    setComposerLoading(true)
    try {
      const d: any = await api.get('/runtimes/php/composer')
      setComposerInstalled(!!d.installed)
      setComposerUrl(d.url || '')
    } finally {
      setComposerLoading(false)
    }
  }

  const saveComposer = async (val: string) => {
    await api.post('/runtimes/php/composer', { url: val })
    toast.success('Composer 源已设置')
  }

  const installComposer = async () => {
    setComposerInstalling(true)
    try {
      await api.post('/runtimes/php/composer/install', {}, { timeout: 900000 })
      toast.success('Composer 已安装')
      setComposerInstalled(true)
    } finally {
      setComposerInstalling(false)
    }
  }

  const loadPecl = async () => {
    try {
      const d: any = await api.get('/runtimes/php/pecl')
      setPeclMirror(d.mirror || '')
    } catch {
      setPeclMirror('')
    }
  }

  const savePecl = async (val: string) => {
    await api.post('/runtimes/php/pecl', { mirror: val })
    toast.success('PECL 镜像已设置')
  }

  // ---- 生命周期 ----
  // 首次加载走 setTimeout(0)：StrictMode 下 mount→cleanup→mount 同步连发，
  // 若同步调用 loadAll，第一趟请求被 cleanup 打断、第二趟空转一轮。
  useEffect(() => {
    disposedRef.current = false
    const boot = window.setTimeout(() => void loadAllRef.current(), 0)
    return () => {
      window.clearTimeout(boot)
      disposedRef.current = true
    }
  }, [])

  return {
    storeTab, setStoreTab,
    keyword, setKeyword, loading, booted,
    templates, catFilter, setCatFilter, sourceFilter, setSourceFilter, catOptions, sourceFilterOptions, filteredTemplates,
    customScripts, scriptDlg, setScriptDlg, scriptEditing, scriptSaving, scriptForm, updateScriptForm,
    addScriptParam, updateScriptParam, removeScriptParam, scriptFetching, openScriptDlg, fetchScript, editScript, saveScript,
    delScript, viewScriptLog, scriptLogDlg, setScriptLogDlg, scriptLogName, scriptLogContent,
    appSources, srcDlg, setSrcDlg, srcEditing, srcSaving, srcForm, updateSrcForm, openSrcDlg, saveSource,
    toggleSource, refreshSource, refreshAllSources, delSource, refreshingId, refreshing,
    apps, sources, ghAccel, setGhAccel, ghSaving, saveGhAccel, loginDlg, setLoginDlg, loginRow, showLogin, copyLogin,
    dlg, setDlg, deploying, cur, instName, setInstName, instSource, setInstSource, instVer, setInstVer,
    instParams, setInstParam, openFw, setOpenFw, sourceHelp, versionHelp, curVersionOptions, downloadSourceOptions,
    visibleParams, openInstall, deploy,
    logDlg, setLogDlg, logName, logContent,
    upDlg, setUpDlg, upRow, upVer, setUpVer, upVersionOptions, upRunning, openUpgrade, doUpgrade,
    act, viewLogs, uninstall,
    runtimes, rtDlg, setRtDlg, rtLang, rtSource, setRtSource, rtSourceOptions, rtFilter, setRtFilter, rtLoading,
    installingVer, rtFilterMode, setRtFilterMode, npmRegistry, setNpmRegistry, regLoading,
    pypiIndex, setPypiIndex, pypiLoading, composerUrl, setComposerUrl, composerLoading, composerInstalling,
    composerInstalled, peclMirror, setPeclMirror,
    filteredRuntimes, openRt, loadVersions, installVer, setDefault, setDefaultById, rmRuntime,
    saveRegistry, savePypi, saveComposer, installComposer, savePecl,
    rtInstalled, rtInstalledOptions, defaultInstId, filteredVersions
  }
}
