import { useEffect, useRef, useState, type ComponentType, type Dispatch, type MutableRefObject, type SetStateAction } from 'react'
import { Palette, Plug, Puzzle, Shield, Stamp, Wrench } from 'lucide-react'
import api from '../../api'
import { usePage } from '../../app/page'
import { authStore } from '../../app/stores/auth'
import { applyBg, brandStore, DEFAULT_PANEL_NAME, loadBrand } from '../../app/stores/brand'
import { useStore } from '../../app/stores/react'
import { confirmBox, promptBox, toast } from '../../feedback'
import { isIPStr } from '../Certs/useCertsModel'

/* ================= 类型 ================= */

export type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

export interface TokenState {
  enabled?: boolean
  token?: string
  mode?: string
  scopes?: string[]
  readonly?: boolean
  scopes_known?: string[]
  hashed?: boolean
  today_calls?: number
  [key: string]: any
}

export interface PermForm {
  mode: string
  scopes: string[]
  readonly: boolean
}

/* 轮询/升级等待要跨 await 读「当下」的值；ref 与 state 成对更新，state 只喂给渲染（照抄 McServer）。 */
function useRefState<T>(initial: T): [T, MutableRefObject<T>, Dispatch<SetStateAction<T>>] {
  const [value, setValue] = useState<T>(initial)
  const ref = useRef<T>(initial)
  const set = (next: SetStateAction<T>) => {
    ref.current = typeof next === 'function' ? (next as (prev: T) => T)(ref.current) : next
    setValue(ref.current)
  }
  return [value, ref, set]
}

/* ================= 常量 ================= */

/* 设置页分组（?tab= 深链）。信息架构：外观拆自 account，API/MCP 与应用集成拆自 access */
export const TAB_KEYS = ['appearance', 'account', 'api', 'integrations', 'network', 'ops']

/* 旧深链值映射：外部书签 /setting?tab=access 仍可打开（Website 页 CDN 引导跳转依赖此兼容） */
const LEGACY_TAB_MAP: Record<string, string> = { access: 'api' }

/* 桌面端左侧分组导航（图标 + 名称 + 一句职责描述） */
export const SETTING_SECTIONS: { key: string; label: string; description: string; icon: ComponentType<{ className?: string }> }[] = [
  { key: 'appearance', label: '外观与导航', description: '面板名称、背景图、侧边栏开关', icon: Palette },
  { key: 'account', label: '账号与安全', description: '凭据、两因素验证、在线会话', icon: Shield },
  { key: 'api', label: 'API 与 MCP', description: '开放 API、AI 客户端接入', icon: Plug },
  { key: 'integrations', label: '应用与集成', description: '移动 APP、CDN、第三方登录', icon: Puzzle },
  { key: 'network', label: '网络与证书', description: 'HTTPS 证书、域名反向代理', icon: Stamp },
  { key: 'ops', label: '系统运维', description: '运行参数、升级与备份恢复', icon: Wrench }
]

/* 移动端 Segmented 短标签（≤900px 时替代左侧导航） */
export const TAB_OPTIONS = [
  { label: '外观', value: 'appearance' },
  { label: '账号', value: 'account' },
  { label: 'API', value: 'api' },
  { label: '集成', value: 'integrations' },
  { label: '网络', value: 'network' },
  { label: '运维', value: 'ops' }
]

/* 侧边栏功能开关（隐藏导航项，全局设置；仪表盘/系统设置由后端强制保留） */
export type NavToggleItem = { path: string; label: string }
export const navToggleGroups: { label: string; items: NavToggleItem[] }[] = [
  {
    label: '站点与服务',
    items: [
      { path: '/website', label: '网站' },
      { path: '/dns', label: '域名解析' },
      { path: '/databases', label: '数据库' },
      { path: '/softstore', label: '软件商店' },
      { path: '/dockerstore', label: 'Docker 容器管理' },
      { path: '/terminal', label: '终端' }
    ]
  },
  {
    label: '系统运维',
    items: [
      { path: '/tasks', label: '任务告警' },
      { path: '/files', label: '文件管理' },
      { path: '/proc', label: '进程管理' },
      { path: '/tunnel', label: '隧道穿透' },
      { path: '/nodes', label: '节点管理' },
      { path: '/security', label: '安全中心' },
      { path: '/certs', label: 'SSL 证书' }
    ]
  },
  {
    label: '面板',
    items: [
      { path: '/audit', label: '审计日志' },
      { path: '/notify', label: '通知与存储' },
      { path: '/users', label: '用户管理' }
    ]
  }
]

/* 在线会话自动踢出策略（10 分钟 ~ 48 小时，0=不启用） */
export const policyOptions = [
  { value: '0', label: '不启用' },
  { value: '10', label: '10 分钟' },
  { value: '30', label: '30 分钟' },
  { value: '60', label: '1 小时' },
  { value: '120', label: '2 小时' },
  { value: '360', label: '6 小时' },
  { value: '720', label: '12 小时' },
  { value: '1440', label: '24 小时' },
  { value: '2880', label: '48 小时' }
]

export const restoreItemOptions = [
  { label: '数据库（账号/设置/站点等）', value: 'db' },
  { label: '配置（端口/入口/TLS）', value: 'config' },
  { label: '托管证书', value: 'certs' }
]

export const oauthRoleOptions = [
  { label: '默认角色：只读', value: 'viewer' },
  { label: '默认角色：操作员', value: 'operator' },
  { label: '默认角色：管理员', value: 'admin' }
]

export const permModeOptions = [
  { label: '完整权限（等效管理员）', value: 'full' },
  { label: '按模块授权', value: 'custom' }
]

const scopeNames: Record<string, string> = {
  status: '总览仪表盘', sites: '网站', runtimes: '运行时', nodes: '节点', certs: 'SSL 证书',
  firewall: '防火墙', dbmgr: '数据库', apps: '应用商店', tasks: '计划任务', files: '文件管理',
  term: '终端', proc: '进程', notify: '通知', alerts: '告警', audit: '审计日志',
  s3: '对象存储', setting: '面板设置', auth: '账号会话', mcp: 'MCP 工具'
}
const scopeLabel = (s: string) => scopeNames[s] || s
export const scopeOptions = (t: TokenState | null) => (t?.scopes_known || []).map((s: string) => ({ label: scopeLabel(s), value: s }))

const permLabelOf = (t: TokenState) => {
  if (!t.enabled) return '—'
  const mode = t.mode === 'custom' ? `自定义 ${(t.scopes || []).length} 个模块` : '完整权限'
  return t.readonly ? `${mode} · 只读` : mode
}

const BG_MAX_BYTES = 8 * 1024 * 1024

function syncForm(form: PermForm, t: TokenState, apply: (next: PermForm) => void) {
  apply({ mode: t.mode || 'full', scopes: [...(t.scopes || [])], readonly: !!t.readonly })
}

/* ================= 模型 ================= */

export function useSettingModel() {
  const { route, replaceQuery } = usePage()

  // 卸载守卫：升级轮询（applyUpgrade）等在模型前部引用，声明须保持在最前。
  const disposedRef = useRef(false)

  const auth = useStore(authStore)
  const isAdmin = auth.role === 'admin'
  const panelOrigin = location.origin

  /* ---- Tab 深链（?tab=，切换时保留其余参数；旧值 access 自动映射到 api） ---- */
  const rawTab = String(route.query.tab ?? '')
  const mappedTab = LEGACY_TAB_MAP[rawTab] || rawTab
  const tab = TAB_KEYS.includes(mappedTab) ? mappedTab : 'account'
  const onTab = (next: string) => { void replaceQuery({ ...route.query, tab: next }) }

  /* ---- 面板运行参数（/setting/info） ---- */
  const [panelInfo, setPanelInfo] = useState<any>({})

  const loadInfo = async () => {
    try {
      const d: any = await api.get('/setting/info')
      setPanelInfo((current: any) => ({ ...current, ...(d || {}) }))
    } catch {
      /* 忽略：保留已读取到的字段 */
    }
  }

  /* ---- 面板名称（自定义品牌名） ---- */
  const [panelName, setPanelName] = useState(brandStore.get().name)
  const [savingPanelName, setSavingPanelName] = useState(false)

  const savePanelName = async () => {
    setSavingPanelName(true)
    try {
      const d: any = await api.post('/setting/name', { name: panelName })
      const name = (d.name || '').trim() || DEFAULT_PANEL_NAME
      brandStore.set({ name })
      localStorage.setItem('wm_panel_name', name)
      document.title = name + ' · 服务器管理面板'
      toast.success('面板名称已保存')
    } finally {
      setSavingPanelName(false)
    }
  }

  /* ---- 账号与安全 ---- */
  const [sessions, setSessions] = useState<any[]>([])
  const [newUsername, setNewUsername] = useState('')
  const [savingName, setSavingName] = useState(false)
  const [pwdForm, setPwdForm] = useState<any>({ old: '', n1: '', n2: '' })
  const [saving, setSaving] = useState(false)
  const [faSecret, setFaSecret] = useState('')
  const [faURL, setFaURL] = useState('')
  const [faCode, setFaCode] = useState('')
  const [faSaving, setFaSaving] = useState(false)
  const [faReplacing, setFaReplacing] = useState(false) // SEC-04：已启用 2FA 的更换流程（需旧码+密码）
  const [faOldCode, setFaOldCode] = useState('')
  const [faPassword, setFaPassword] = useState('')
  const [revokingOthers, setRevokingOthers] = useState(false)

  const loadSessions = async () => {
    try {
      // 空库时接口返回 data=null，必须兜底数组
      setSessions((((await api.get('/auth/sessions')) as any) || []) as any)
    } catch {
      setSessions([])
    }
  }

  const saveUsername = async () => {
    const name = newUsername.trim()
    if (name.length < 3) {
      toast.warning('用户名至少 3 位')
      return
    }
    setSavingName(true)
    try {
      await api.post('/setting/profile', { username: name })
      toast.success('用户名已改为 ' + name + '，下次登录使用新用户名')
      authStore.set({ username: name })
      setNewUsername('')
    } finally {
      setSavingName(false)
    }
  }

  const updatePwdForm = (patch: Record<string, any>) => setPwdForm((current: any) => ({ ...current, ...patch }))

  const submit = async () => {
    if (!pwdForm.old || !pwdForm.n1 || !pwdForm.n2) {
      toast.warning('请填写完整')
      return
    }
    if (pwdForm.n1 !== pwdForm.n2) {
      toast.warning('两次输入的新密码不一致')
      return
    }
    if (pwdForm.n1.length < 8) {
      toast.warning('新密码至少 8 位')
      return
    }
    setSaving(true)
    try {
      await api.post('/setting/password', { old: pwdForm.old, new: pwdForm.n1 })
      toast.success('密码已修改')
      setPwdForm({ old: '', n1: '', n2: '' })
    } finally {
      setSaving(false)
    }
  }

  const setup2fa = async () => {
    const st: any = await api.get('/setting/2fa/status')
    setFaReplacing(!!st?.enabled)
    setFaOldCode('')
    setFaPassword('')
    const d: any = await api.post('/setting/2fa/setup')
    setFaSecret(d.secret)
    setFaURL(d.url)
    setFaCode('')
  }

  const confirm2fa = async () => {
    // SEC-04：更换已启用的 2FA 需旧因子验证码 + 账号密码，仅凭会话不能覆盖旧因子
    if (faReplacing && (!faOldCode || faOldCode.length < 6 || !faPassword)) {
      toast.warning('更换两因素验证需输入旧验证码与登录密码')
      return
    }
    setFaSaving(true)
    try {
      await api.post('/setting/2fa/enable', {
        secret: faSecret, code: faCode,
        old_code: faReplacing ? faOldCode : undefined,
        password: faReplacing ? faPassword : undefined,
      })
      toast.success('两因素验证已启用，下次登录需输入动态码')
      setFaSecret('')
    } finally {
      setFaSaving(false)
    }
  }

  const disable2fa = async () => {
    try {
      await confirmBox({ title: '解除绑定', content: '确认解除两因素验证？需要输入登录密码', danger: true })
    } catch {
      return
    }
    try {
      const r = await promptBox({ title: '密码确认', content: '输入登录密码确认解除', type: 'password' })
      await api.post('/setting/2fa/disable', { password: r.value })
      toast.success('已解除')
    } catch {
      /* 取消或密码错误 */
    }
  }

  /* ---- 在线会话策略 ---- */
  const [sessionPolicy, setSessionPolicyState] = useState<any>({ offline: 0, notLogin: 0 })
  const [policySaving, setPolicySaving] = useState(false)

  const updateSessionPolicy = (patch: Record<string, any>) => setSessionPolicyState((current: any) => ({ ...current, ...patch }))

  const loadPolicy = async () => {
    try {
      const d: any = await api.get('/auth/session-policy')
      setSessionPolicyState({ offline: d.offline_minutes || 0, notLogin: d.not_login_minutes || 0 })
    } catch {
      setSessionPolicyState({ offline: 0, notLogin: 0 })
    }
  }

  const savePolicy = async () => {
    setPolicySaving(true)
    try {
      await api.put('/auth/session-policy', { offline_minutes: sessionPolicy.offline, not_login_minutes: sessionPolicy.notLogin })
      toast.success('自动踢出策略已保存，超时会话将在下次访问时被拒绝并清理')
      loadSessions()
    } finally {
      setPolicySaving(false)
    }
  }

  const revokeOthers = async () => {
    try {
      await confirmBox({
        title: '退出其他设备',
        content: '将退出除当前设备外的全部登录会话（包括其它浏览器/终端/脚本），继续？',
        danger: true
      })
    } catch {
      return
    }
    setRevokingOthers(true)
    try {
      const r: any = await api.post('/auth/sessions/revoke-others')
      toast.success('已退出 ' + (r?.revoked ?? 0) + ' 个其他会话')
      loadSessions()
    } finally {
      setRevokingOthers(false)
    }
  }

  const revoke = async (row: any) => {
    try {
      await confirmBox({ title: '踢出', content: '确认踢出该会话？', danger: true })
    } catch {
      return
    }
    await api.delete('/auth/sessions/' + row.id)
    toast.success('已踢出')
    loadSessions()
  }

  /* ---- 背景设置（全局背景图：上传/外链/清除；mode=none 即纯色底） ---- */
  const [bgCfg, setBgCfg] = useState<any>({ mode: 'none' })
  const [bgUrl, setBgUrl] = useState('')
  const [bgUploading, setBgUploading] = useState(false)
  const [bgSaving, setBgSaving] = useState(false)

  const bgPreview = (() => {
    if (bgCfg.mode === 'upload' && bgCfg.url) return `${bgCfg.url}?v=${encodeURIComponent(bgCfg.v || '')}`
    if (bgCfg.mode === 'url' && bgCfg.url) return bgCfg.url
    return ''
  })()

  const loadBg = async () => {
    try {
      setBgCfg(((await api.get('/setting/bg')) as any) || { mode: 'none' })
    } catch {
      setBgCfg({ mode: 'none' })
    }
  }

  const checkBgFile = (f: File): boolean => {
    if (f.size > BG_MAX_BYTES) {
      toast.warning('背景图不能超过 8MB')
      return false
    }
    return true
  }

  const uploadBg = async (picked: File | File[]) => {
    const f = Array.isArray(picked) ? picked[0] : picked
    if (!f) return
    setBgUploading(true)
    try {
      const fd = new FormData()
      fd.append('file', f)
      await api.post('/setting/bg-upload', fd, { timeout: 120000, headers: { 'Content-Type': 'multipart/form-data' } })
      toast.success('背景已更新')
      await Promise.all([loadBg(), loadBrand()])
      applyBg(brandStore.get().background)
    } catch {
      /* 失败提示已由 api 拦截器统一给出 */
    } finally {
      setBgUploading(false)
    }
  }

  const saveBgUrl = async () => {
    setBgSaving(true)
    try {
      await api.post('/setting/bg', { url: bgUrl.trim() })
      toast.success('背景已更新')
      await Promise.all([loadBg(), loadBrand()])
      applyBg(brandStore.get().background)
    } finally {
      setBgSaving(false)
    }
  }

  const clearBg = async () => {
    try {
      await confirmBox({ title: '清除背景', content: '清除后恢复纯色底，继续？', danger: true })
    } catch {
      return
    }
    setBgSaving(true)
    try {
      await api.delete('/setting/bg')
      toast.success('已恢复纯色底')
      setBgUrl('')
      await Promise.all([loadBg(), loadBrand()])
      applyBg(brandStore.get().background)
    } finally {
      setBgSaving(false)
    }
  }

  /* ---- 侧边栏功能开关 ---- */
  const [navHidden, navHiddenRef, setNavHidden] = useRefState<string[]>([])
  const [navSaving, setNavSaving] = useState(false)

  const loadNavHidden = async () => {
    try {
      const d: any = await api.get('/setting/nav')
      setNavHidden(d?.hidden || [])
    } catch {
      setNavHidden([])
    }
  }

  const toggleNav = (path: string, show: boolean) => {
    if (show) setNavHidden((current) => current.filter((p) => p !== path))
    else if (!navHiddenRef.current.includes(path)) setNavHidden((current) => [...current, path])
  }

  const saveNavHidden = async () => {
    setNavSaving(true)
    try {
      const d: any = await api.post('/setting/nav', { hidden: navHiddenRef.current })
      setNavHidden(d?.hidden || [])
      toast.success('侧边栏显示设置已保存，刷新导航后生效')
    } finally {
      setNavSaving(false)
    }
  }

  const resetNavHidden = async () => {
    setNavHidden([])
    await saveNavHidden()
  }

  /* ---- 移动 APP 配置（docs/APP.md §7 F3） ---- */
  const [appForm, setAppForm] = useState<any>({ public_url: '', apk_url: '', latest_version: '', release_notes: '' })
  const [appSaving, setAppSaving] = useState(false)
  const [bindDlg, setBindDlg] = useState(false)

  const updateAppForm = (patch: Record<string, any>) => setAppForm((current: any) => ({ ...current, ...patch }))

  const loadAppConfig = async () => {
    try {
      const d: any = await api.get('/setting/app-config')
      setAppForm((current: any) => ({ ...current, ...(d || {}) }))
    } catch {
      /* 保持空值 */
    }
  }

  const saveAppConfig = async () => {
    if (!isAdmin) {
      toast.warning('仅管理员可修改 APP 配置')
      return
    }
    setAppSaving(true)
    try {
      await api.post('/setting/app-config', { ...appForm })
      toast.success('APP 配置已保存')
    } finally {
      setAppSaving(false)
    }
  }

  /* ---- 系统软件源（apt/dnf 持久化换源） ---- */
  const [sysSrc, setSysSrc] = useState<any>({ pkg: 'apt', os_id: '', os_ver: '', current: '', backup: false, targets: [] })
  const [sysTarget, setSysTarget] = useState('aliyun')
  const [sysSrcBusy, setSysSrcBusy] = useState(false)
  const [sysSrcOut, setSysSrcOut] = useState('')

  const sysTargetOptions = (sysSrc.targets || []).map((t: any) => ({ label: t.name, value: t.id }))

  const loadSysSrc = async () => {
    try {
      const d: any = await api.get('/apps/sys-source')
      setSysSrc((current: any) => ({ ...current, ...(d || {}) }))
    } catch {
      /* 保持空值 */
    }
  }

  const applySysSrc = async () => {
    setSysSrcBusy(true)
    try {
      const d: any = await api.post('/apps/sys-source', { target: sysTarget }, { timeout: 200000 })
      setSysSrcOut(d?.update || '')
      toast.success('已切换到 ' + (d?.name || sysTarget) + ' 源')
      loadSysSrc()
    } finally {
      setSysSrcBusy(false)
    }
  }

  const restoreSysSrc = async () => {
    try {
      await confirmBox({ title: '恢复原始源', content: '将把系统软件源恢复为最初备份的原始源文件，继续？', danger: true })
    } catch {
      return
    }
    setSysSrcBusy(true)
    try {
      const d: any = await api.post('/apps/sys-source/restore', {}, { timeout: 200000 })
      setSysSrcOut(d?.update || '')
      toast.success('已恢复原始系统源')
      loadSysSrc()
    } finally {
      setSysSrcBusy(false)
    }
  }

  /* ---- 在线升级 ---- */
  const [upChecking, setUpChecking] = useState(false)
  const [upgrading, setUpgrading] = useState(false)
  const [upApplying, setUpApplying] = useState(false)
  const [upProgress, setUpProgress] = useState<any>(null)
  const progressTimerRef = useRef<number | null>(null)
  const [upInfo, upInfoRef, setUpInfo] = useRefState<any>({ current: '', remote: '', arch: '', binary_url: '', sha256: '', notes: '', has_update: false, reachable: undefined, err: '' })

  const checkUpgrade = async () => {
    // 升级检查会发起外部请求（拉取清单），按审查要求改 POST（viewer 已被非 GET 拦截）
    setUpChecking(true)
    try {
      setUpInfo((await api.post('/setting/upgrade/check', {})) as any)
    } finally {
      setUpChecking(false)
    }
  }

  const stopProgressPoll = () => {
    if (progressTimerRef.current != null) {
      window.clearInterval(progressTimerRef.current)
      progressTimerRef.current = null
    }
  }

  // 面板已进入重启阶段：关掉按钮 loading，转入「轮询恢复后自动刷新」的等待流程
  const beginWaitRecovery = () => {
    setUpApplying(false)
    setUpgrading(true)
    toast.info('面板正在重启，恢复后自动刷新页面…')
    void (async () => {
      for (let i = 0; i < 40 && !disposedRef.current; i++) {
        await new Promise((r) => setTimeout(r, 3000))
        if (disposedRef.current) return
        try {
          await api.get('/setting/brand', { silent: true } as any)
          toast.success('面板已升级至 v' + (upInfoRef.current.remote || '') + ' 并重启完成')
          setTimeout(() => location.reload(), 1200)
          return
        } catch {
          /* 尚未恢复，继续等 */
        }
      }
      if (!disposedRef.current) toast.warning('面板重启时间较长，请稍后手动刷新页面核对版本')
    })()
  }

  // 轮询升级进度（800ms 一次）：error 停轮询并报错；restart/done 转入重启等待
  const startProgressPoll = () => {
    stopProgressPoll()
    progressTimerRef.current = window.setInterval(() => {
      if (disposedRef.current) {
        stopProgressPoll()
        return
      }
      void (async () => {
        try {
          const d: any = await api.get('/setting/upgrade/progress', { silent: true } as any)
          if (disposedRef.current) return
          setUpProgress(d)
          if (d?.stage === 'error') {
            stopProgressPoll()
            toast.error(d?.err || '升级失败')
          } else if (d?.stage === 'restart' || d?.stage === 'done') {
            stopProgressPoll()
            beginWaitRecovery()
          }
        } catch {
          /* 单次失败忽略（网络抖动），下次继续 */
        }
      })()
    }, 800)
  }

  // 页面刷新 / 首次进入时恢复进行中的升级进度（apply 受理后刷新页面不丢进度条）
  const resumeUpgradeProgress = async () => {
    try {
      const d: any = await api.get('/setting/upgrade/progress', { silent: true } as any)
      if (disposedRef.current || !d) return
      if (d.running) {
        setUpProgress(d)
        startProgressPoll()
      } else if (d.stage === 'restart' || d.stage === 'done') {
        setUpProgress(d)
        beginWaitRecovery()
      }
    } catch {
      /* 忽略 */
    }
  }

  const applyUpgrade = async () => {
    try {
      await confirmBox({
        title: '在线升级',
        content: '升级会替换面板二进制并自动重启（约 10~30 秒不可访问），继续？',
        danger: true
      })
    } catch {
      return
    }
    setUpApplying(true)
    try {
      // 受理即返回：后续进度（下载/校验/备份/替换/重启）走进度条轮询展示
      await api.post('/setting/upgrade/apply', {
        binary_url: upInfoRef.current.binary_url,
        urls: upInfoRef.current.urls && upInfoRef.current.urls.length ? upInfoRef.current.urls : [upInfoRef.current.binary_url],
        sha256: upInfoRef.current.sha256 || '',
        encoding: upInfoRef.current.encoding || ''
      }, { timeout: 30000 })
      setUpApplying(false)
      setUpProgress({ running: true, stage: 'download', percent: 0, downloaded: 0, total: 0, message: '升级任务已受理…' })
      startProgressPoll()
    } finally {
      setUpApplying(false)
    }
  }

  /* ---- 面板备份导入恢复 ---- */
  const [restoreDlg, setRestoreDlg] = useState(false)
  const [restoring, setRestoring] = useState(false)
  const [restoreFile, setRestoreFile] = useState<File | null>(null)
  const [restoreItems, restoreItemsRef, setRestoreItems] = useRefState<string[]>(['db', 'config', 'certs'])
  const [rollbackBusy, setRollbackBusy] = useState(false)
  const [hasRollback, setHasRollback] = useState(false)

  const openRestoreDlg = () => {
    setRestoreFile(null)
    setRestoreDlg(true)
  }

  const onRestoreSelect = (picked: File | File[]) => {
    setRestoreFile(Array.isArray(picked) ? picked[0] || null : picked)
  }

  const toggleRestoreItem = (value: string, checked: boolean) => {
    if (checked) setRestoreItems((current) => (current.includes(value) ? current : [...current, value]))
    else setRestoreItems((current) => current.filter((item) => item !== value))
  }

  const checkRollback = async () => {
    try {
      const info: any = await api.get('/setting/tls/status')
      setHasRollback(!!info.data_dir)
    } catch {
      /* 忽略 */
    }
  }

  const doRestore = async () => {
    if (!restoreFile) {
      toast.warning('请选择备份 zip 文件')
      return
    }
    if (!restoreItemsRef.current.length) {
      toast.warning('请至少勾选一个恢复项')
      return
    }
    setRestoring(true)
    try {
      const fd = new FormData()
      fd.append('file', restoreFile)
      restoreItemsRef.current.forEach((i) => fd.append('items', i))
      const r: any = await api.post('/setting/panel-restore', fd, { timeout: 600000, headers: { 'Content-Type': 'multipart/form-data' } })
      toast.success(r?.message || '恢复任务已执行')
      setRestoreDlg(false)
    } finally {
      setRestoring(false)
    }
  }

  const doRollback = async () => {
    try {
      await confirmBox({
        title: '回滚确认',
        content: '将用最近一次恢复前的回滚点覆盖当前面板数据并重启，继续？',
        danger: true
      })
    } catch {
      return
    }
    setRollbackBusy(true)
    try {
      const r: any = await api.post('/setting/panel-restore/rollback', {}, { timeout: 300000 })
      toast.success(r?.message || '回滚任务已执行')
    } finally {
      setRollbackBusy(false)
    }
  }

  const downloadBackup = async () => {
    // 备份接口为 POST + 仅 admin：改用 fetch 下载（window.open 的 GET 方式已废弃）
    try {
      const r = await fetch('/api/setting/panel-backup', { method: 'POST' })
      if (!r.ok) {
        const data = await r.json().catch(() => null)
        toast.error(data?.msg || `备份下载失败（${r.status}）`)
        return
      }
      const blob = await r.blob()
      const cd = r.headers.get('Content-Disposition') || ''
      const name = decodeURIComponent(cd.match(/filename\*?=(?:UTF-8'')?"?([^";]+)"?/)?.[1] || 'hanyuxin-panel-backup.zip')
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = name
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
    } catch (e: any) {
      toast.error(e?.message || '备份下载失败')
    }
  }

  /* ---- 域名反代（复用 website 模块 NGINX 能力） ---- */
  const [nginx, setNginx] = useState<any>({})
  const [nginxInstalling, setNginxInstalling] = useState(false)
  const [proxySite, setProxySite] = useState<any>(null)
  const [certList, setCertList] = useState<any[]>([])
  const [proxyForm, setProxyForm] = useState<any>({ domain: '', certSel: '', forceHttps: true })
  const [proxySaving, setProxySaving] = useState(false)

  const updateProxyForm = (patch: Record<string, any>) => setProxyForm((current: any) => ({ ...current, ...patch }))

  const loadProxy = async () => {
    try {
      setNginx((await api.get('/sites/nginx/status')) || { installed: false })
    } catch {
      setNginx({ installed: false })
    }
    try {
      setProxySite((await api.get('/sites/panel-proxy')) as any)
    } catch {
      setProxySite(null)
    }
    try {
      // 空库时 /certs 返回 data=null，必须兜底数组（证书下拉 map 崩溃）
      setCertList((((await api.get('/certs')) as any) || []) as any)
    } catch {
      setCertList([])
    }
  }

  const installNginx = async () => {
    setNginxInstalling(true)
    try {
      await api.post('/sites/nginx/install', {}, { timeout: 700000 })
      toast.success('NGINX 安装完成')
      loadProxy()
    } finally {
      setNginxInstalling(false)
    }
  }

  const applyProxy = async () => {
    const domain = proxyForm.domain.trim().toLowerCase()
    if (!domain) {
      toast.warning('请填写反代域名')
      return
    }
    setProxySaving(true)
    try {
      let certPath = ''
      let keyPath = ''
      if (proxyForm.certSel === 'panel' && tls.cert_path) {
        certPath = tls.cert_path
        keyPath = tls.key_path || ''
      } else if (proxyForm.certSel && proxyForm.certSel !== 'panel') {
        const c: any = certList.find((x: any) => x.domain === proxyForm.certSel)
        if (!c?.cert_path) {
          toast.warning('所选证书缺少路径信息')
          return
        }
        certPath = c.cert_path
        keyPath = c.key_path
      }
      // WEB-19：重配反代优先更新既有站点（原 /website/:id 是错误路由 404 静默失效，
      // 且"先删后建"在创建失败时留下反代失联窗口）；站点路由为 /sites/:id。
      const payload = {
        name: 'panel-proxy',
        type: 'proxy',
        system: true,
        upstream: (tls.tls ? 'https' : 'http') + '://127.0.0.1:' + String(tls.listen || '').replace(':', ''),
        domains: domain,
        ssl_cert: certPath,
        ssl_key: keyPath,
        force_https: !!proxyForm.forceHttps && !!certPath,
        enabled: true
      }
      if (proxySite?.site?.id) {
        await api.put('/sites/' + proxySite.site.id, payload, { timeout: 120000 })
      } else {
        await api.post('/sites', payload, { timeout: 120000 })
      }
      toast.success('反代已启用：请确认域名 A 记录已指向服务器公网 IP，然后用 https://' + domain + '/s/入口 访问')
      loadProxy()
    } finally {
      setProxySaving(false)
    }
  }

  const toggleProxy = async () => {
    try {
      await api.post('/sites/panel-proxy/toggle')
      toast.success('已切换')
      loadProxy()
    } catch (e: any) {
      toast.error(e?.message || '切换失败')
    }
  }

  const [proxyLogDlg, setProxyLogDlg] = useState(false)
  const [proxyLogName, setProxyLogName] = useState('')
  const [proxyLogContent, setProxyLogContent] = useState('')

  const viewProxyLog = async (type: string) => {
    if (!proxySite?.site?.id) return
    const d: any = await api.get('/sites/' + proxySite.site.id + '/log', { params: { type, lines: 200 } })
    setProxyLogName((proxySite.site?.domains || 'panel-proxy') + ' / ' + (type === 'error' ? '错误日志' : '访问日志'))
    setProxyLogContent(d.content || d.logs || '（暂无日志）')
    setProxyLogDlg(true)
  }

  const removeProxy = async () => {
    try {
      await confirmBox({ title: '移除反代', content: '移除反代站点后，域名将不再指向面板。继续？', danger: true })
    } catch {
      return
    }
    if (proxySite) await api.delete('/website/' + proxySite.site?.id)
    toast.success('反代已移除')
    loadProxy()
  }

  /* ---- HTTPS 证书 ---- */
  const [tls, setTls] = useState<any>({})
  const [tlsBusy, setTlsBusy] = useState('')
  const [caDlg, setCaDlg] = useState(false)
  const [extraIps, setExtraIps] = useState('')
  const [acmeDlg, setAcmeDlg] = useState(false)
  const [acmeForm, setAcmeForm] = useState<any>({ domain: '', email: '' })
  const [caForm, setCaForm] = useState<any>({ cert: '', key: '' })
  const [uploadDlg, setUploadDlg] = useState(false)
  const [uploadForm, setUploadForm] = useState<any>({ cert: '', key: '' })
  /* 当前签发目标是 IP（Let's Encrypt shortlived 短期证书，约 6 天，自动续期）还是域名 */
  const acmeIsIP = isIPStr(String(acmeForm.domain || ''))

  const updateAcmeForm = (patch: Record<string, any>) => setAcmeForm((current: any) => ({ ...current, ...patch }))
  const updateCaForm = (patch: Record<string, any>) => setCaForm((current: any) => ({ ...current, ...patch }))
  const updateUploadForm = (patch: Record<string, any>) => setUploadForm((current: any) => ({ ...current, ...patch }))

  const openAcmeDlg = () => {
    setAcmeDlg(true)
  }

  const acmeApply = async () => {
    if (!acmeForm.domain.trim()) {
      toast.warning('请填写域名或公网 IP（IP 将签发短期证书并自动续期）')
      return
    }
    setAcmeDlg(false)
    applyTls('acme')
  }

  const loadTls = async () => {
    try {
      setTls(await api.get('/setting/tls/status'))
    } catch {
      /* ignore */
    }
  }

  const applyTls = async (mode: 'builtin' | 'ca' | 'acme' | 'upload') => {
    if (mode === 'ca' && (!caForm.cert || !caForm.key) && tls.ca_source !== 'custom') {
      setCaDlg(true)
      return
    }
    if (mode === 'upload') {
      if (!uploadForm.cert.trim() || !uploadForm.key.trim()) {
        toast.warning('请同时提供证书（PEM）与私钥（PEM）')
        return
      }
      setUploadDlg(false)
    }
    setTlsBusy(mode)
    try {
      await api.post('/setting/tls/apply', {
        mode,
        ca_cert: caForm.cert,
        ca_key: caForm.key,
        cert_pem: uploadForm.cert,
        key_pem: uploadForm.key,
        extra_ips: extraIps.split(',').map((s: string) => s.trim()).filter(Boolean),
        extra_dns: [],
        acme_domain: acmeForm.domain,
        acme_email: acmeForm.email
      }, { timeout: mode === 'acme' ? 240000 : 60000 })
      toast.success('证书已应用，面板正在重启为 HTTPS…约 3 秒后用 https://IP:端口/s/入口 重新打开')
    } finally {
      setTlsBusy('')
      setCaDlg(false)
    }
  }

  const openCaDlg = () => {
    setCaDlg(true)
  }

  const openUploadDlg = () => {
    setUploadDlg(true)
  }

  const readPemFile = (picked: File | File[], which: 'cert' | 'key', form: 'ca' | 'upload' = 'ca') => {
    const f = Array.isArray(picked) ? picked[0] : picked
    if (!f) return
    const r = new FileReader()
    r.onload = () => {
      const value = String(r.result || '')
      if (form === 'upload') updateUploadForm({ [which]: value })
      else updateCaForm({ [which]: value })
    }
    r.readAsText(f)
  }

  /* ---- 开放 API Token 与 MCP Token（相互独立：密钥、权限、生命周期各自配置） ---- */
  const [apiToken, setApiToken] = useState<TokenState>({ enabled: false, token: '', mode: 'full', scopes: [], readonly: false, scopes_known: [] })
  const [mcpToken, setMcpToken] = useState<TokenState>({ enabled: false, token: '', mode: 'full', scopes: [], readonly: false, scopes_known: [] })
  const [apiRevealed, setApiRevealed] = useState(false)
  const [tokenBusy, setTokenBusy] = useState(false)
  const [permSaving, setPermSaving] = useState(false)
  const [apiPermForm, setApiPermForm] = useState<PermForm>({ mode: 'full', scopes: [], readonly: false })
  const [mcpPermForm, setMcpPermForm] = useState<PermForm>({ mode: 'full', scopes: [], readonly: false })

  const updateApiPermForm = (patch: Partial<PermForm>) => setApiPermForm((current) => ({ ...current, ...patch }))
  const updateMcpPermForm = (patch: Partial<PermForm>) => setMcpPermForm((current) => ({ ...current, ...patch }))

  const apiPermLabel = permLabelOf(apiToken)
  const mcpPermLabel = permLabelOf(mcpToken)

  const [fwStatus, setFwStatus] = useState<any>({ tool: 'none', enabled: false })
  const [tlsEnabled, setTlsEnabled] = useState(false)
  const fwOk = fwStatus.tool !== 'none' && fwStatus.enabled
  const fwLabel = fwStatus.tool === 'none' ? '未检测（不拦截）' : fwOk ? '已放行' : '未放行'
  const [promptShown, setPromptShown] = useState(false)
  const [mcpPrompt, setMcpPrompt] = useState('')
  const [guideLoading, setGuideLoading] = useState(false)

  const loadMcpEnv = async () => {
    try {
      setFwStatus(await api.get('/firewall/status'))
    } catch {
      /* 忽略 */
    }
    try {
      setTlsEnabled(!!((await api.get('/setting/tls/status')) as any)?.tls?.enabled)
    } catch {
      /* 忽略 */
    }
  }

  const loadTokens = async () => {
    try {
      const apiResult = (await api.get('/setting/api-token')) as TokenState
      setApiToken(apiResult)
      syncForm(apiPermForm, apiResult, setApiPermForm)
    } catch {
      /* 非 admin 忽略 */
    }
    try {
      const mcpResult = (await api.get('/mcp/token')) as TokenState
      setMcpToken(mcpResult)
      syncForm(mcpPermForm, mcpResult, setMcpPermForm)
      setPromptShown(false)
    } catch {
      /* 非 admin 忽略 */
    }
    loadMcpEnv()
  }

  const genToken = async (target: 'api' | 'mcp') => {
    const st = target === 'api' ? apiToken : mcpToken
    const form = target === 'api' ? apiPermForm : mcpPermForm
    const apply = target === 'api' ? setApiPermForm : setMcpPermForm
    if (st.enabled) {
      try {
        await confirmBox({
          title: '重置 Token',
          content: `重置后已配置的 ${target === 'api' ? 'API' : 'MCP'} 客户端将立即失效，需更新 Token，继续？`,
          danger: true
        })
      } catch {
        return
      }
    }
    setTokenBusy(true)
    try {
      const path = target === 'api' ? '/setting/api-token' : '/mcp/token'
      const r: TokenState = (await api.post(path, { mode: form.mode, scopes: form.scopes, readonly: form.readonly })) as TokenState
      if (target === 'api') {
        setApiToken(r)
        setApiRevealed(true)
      } else {
        setMcpToken(r)
        setPromptShown(false)
      }
      syncForm(form, r, apply)
      toast.success('Token 已生成')
    } finally {
      setTokenBusy(false)
    }
  }

  const savePerm = async (target: 'api' | 'mcp') => {
    const form = target === 'api' ? apiPermForm : mcpPermForm
    const apply = target === 'api' ? setApiPermForm : setMcpPermForm
    if (form.mode === 'custom' && form.scopes.length === 0) {
      toast.warning('请至少勾选一个模块，或改用完整权限')
      return
    }
    setPermSaving(true)
    try {
      const path = target === 'api' ? '/setting/api-token' : '/mcp/token'
      const r: TokenState = (await api.put(path, { mode: form.mode, scopes: form.scopes, readonly: form.readonly })) as TokenState
      if (target === 'api') setApiToken(r)
      else setMcpToken(r)
      syncForm(form, r, apply)
      toast.success('权限已更新并立即生效')
    } finally {
      setPermSaving(false)
    }
  }

  const clearToken = async (target: 'api' | 'mcp') => {
    const isApi = target === 'api'
    try {
      await confirmBox({
        title: isApi ? '禁用开放 API' : '禁用 MCP Server',
        content: isApi ? '禁用后所有 API 客户端立即失效，继续？' : '禁用后所有已配置的 MCP 客户端立即失效，继续？',
        danger: true
      })
    } catch {
      return
    }
    setTokenBusy(true)
    try {
      const path = isApi ? '/setting/api-token' : '/mcp/token'
      const r: TokenState = (await api.delete(path)) as TokenState
      if (isApi) {
        setApiToken(r)
        setApiRevealed(false)
      } else {
        setMcpToken(r)
      }
      toast.success('已禁用')
    } finally {
      setTokenBusy(false)
    }
  }

  const loadAgentGuide = async () => {
    setGuideLoading(true)
    try {
      const r: any = await api.get('/mcp/agent-guide')
      setMcpPrompt(r?.markdown || '')
      setPromptShown(true)
      if (!r?.markdown) toast.warning('提示词生成失败，请重试')
    } catch {
      toast.error('获取安装提示词失败（需 admin 会话且已启用 MCP Token）')
    } finally {
      setGuideLoading(false)
    }
  }

  const copyPrompt = async () => {
    try {
      await navigator.clipboard.writeText(mcpPrompt)
      toast.success('提示词已复制，请整篇粘贴至 AI 工具执行')
    } catch {
      toast.warning('复制失败，请手动选择文本复制')
    }
  }

  /* ---- 第三方登录（OAuth）：提供商配置、全局策略与当前用户绑定 ---- */
  const [oauthLoading, setOauthLoading] = useState(false)
  const [oauthSaving, setOauthSaving] = useState(false)
  const [oauthProvs, oauthProvsRef, setOauthProvs] = useRefState<any[]>([])
  const [oauthEnabled, setOauthEnabled] = useState<{ id: string; label: string }[]>([]) // 匿名可读，供非 admin 用户的绑定按钮
  const [oauthGlobal, setOauthGlobal] = useState<any>({ auto_register: false, auto_role: 'viewer' })
  const [oauthSecrets, oauthSecretsRef, setOauthSecrets] = useRefState<Record<string, string>>({})
  const [oauthBinds, setOauthBinds] = useState<any[]>([])

  const updateOAuthGlobal = (patch: Record<string, any>) => setOauthGlobal((current: any) => ({ ...current, ...patch }))

  const loadOAuth = async () => {
    setOauthLoading(true)
    try {
      const d: any = await api.get('/auth/oauth/config')
      setOauthProvs((d?.providers || []).map((p: any) => ({ ...p })))
      setOauthGlobal({ auto_register: !!d?.global?.auto_register, auto_role: d?.global?.auto_role || 'viewer' })
    } catch {
      /* 非 admin 忽略 */
    }
    try {
      // 空库时列表接口返回 data=null，必须兜底数组（IntegrationsTab map 崩溃）
      setOauthEnabled((((await api.get('/auth/oauth/providers')) as any) || []) as any)
    } catch {
      setOauthEnabled([])
    }
    try {
      setOauthBinds((((await api.get('/auth/oauth/binds')) as any) || []) as any)
    } catch {
      setOauthBinds([])
    }
    setOauthLoading(false)
  }

  // 新增一个自定义 OIDC 提供商（稳定 ID 前端生成，进回调 URL：仅字母/数字/中划线）
  const addOAuthProv = () => {
    if (oauthProvsRef.current.length >= 10) {
      toast.warning('最多配置 10 个第三方登录提供商')
      return
    }
    const id = 'c-' + Math.random().toString(36).slice(2, 10)
    setOauthProvs((current) => [
      ...current,
      {
        id,
        label: '',
        enabled: false,
        client_id: '',
        scopes: '',
        auth_url: '',
        token_url: '',
        user_info_url: '',
        sub_field: '',
        name_field: '',
        base_url: '',
        has_secret: false
      }
    ])
  }

  const updateOAuthProv = (idx: number, patch: Record<string, any>) => {
    setOauthProvs((current) => current.map((item, i) => (i === idx ? { ...item, ...patch } : item)))
  }

  const removeOAuthProv = async (idx: number) => {
    const p: any = oauthProvsRef.current[idx]
    if (!p) return
    try {
      await confirmBox({
        title: '删除提供商',
        content: `删除「${p.label || p.id}」后，已绑定该提供商的第三方账号将无法登录，继续？`,
        danger: true
      })
    } catch {
      return
    }
    setOauthProvs((current) => current.filter((_, i) => i !== idx))
    setOauthSecrets((current) => {
      const next = { ...current }
      delete next[p.id]
      return next
    })
    // 直接保存，删除立即生效
    setOauthSaving(true)
    try {
      await api.put('/auth/oauth/config', {
        providers: oauthProvsRef.current,
        secrets: { ...oauthSecretsRef.current },
        global: { auto_register: oauthGlobal.auto_register, auto_role: oauthGlobal.auto_role }
      })
      toast.success('已删除')
      loadOAuth()
    } finally {
      setOauthSaving(false)
    }
  }

  const updateOAuthSecret = (id: string, value: string) => {
    setOauthSecrets((current) => ({ ...current, [id]: value }))
  }

  const saveOAuth = async () => {
    const unnamed = oauthProvsRef.current.find((p) => !String(p.label || '').trim() && p.enabled)
    if (unnamed) {
      toast.warning('已启用的提供商需填写显示名称')
      return
    }
    setOauthSaving(true)
    try {
      await api.put('/auth/oauth/config', {
        providers: oauthProvsRef.current,
        secrets: { ...oauthSecretsRef.current },
        global: { auto_register: oauthGlobal.auto_register, auto_role: oauthGlobal.auto_role }
      })
      setOauthSecrets({})
      toast.success('OAuth 配置已保存')
      loadOAuth()
    } finally {
      setOauthSaving(false)
    }
  }

  const oauthCallbackURL = (id: string) => {
    const p: any = oauthProvsRef.current.find((x) => x.id === id)
    const base = p?.base_url ? String(p.base_url).replace(/\/+$/, '') : panelOrigin
    return `${base}/api/auth/oauth/${id}/callback`
  }

  const copyText = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success('已复制')
    } catch {
      toast.warning('复制失败，请手动选择复制')
    }
  }

  // 发起绑定：带当前会话跳提供商授权页，回调后绑定当前用户并回设置页
  const oauthLinkNow = (id: string) => {
    window.location.href = `/api/auth/oauth/${id}/link`
  }

  const oauthUnbindNow = async (provider: string) => {
    try {
      await confirmBox({ title: '解绑确认', content: '解绑后该第三方账号将无法登录面板，继续？', danger: true })
    } catch {
      return
    }
    await api.post(`/auth/oauth/unbind/${provider}`)
    toast.success('已解绑')
    loadOAuth()
  }

  // link 回调成功后的提示（/setting?oauth_bound=1）：仅移除该参数，保留 ?tab= 等其余深链
  const handleOauthBoundQuery = () => {
    const q = new URLSearchParams(window.location.search)
    if (!q.get('oauth_bound')) return
    toast.success('第三方账号绑定成功')
    q.delete('oauth_bound')
    const rest = q.toString()
    window.history.replaceState({}, '', window.location.pathname + (rest ? `?${rest}` : ''))
  }

  /* ---- CDN 加速（恒枢云 SCDN）：API 密钥手动配置 ---- */
  const [cdnStatus, setCdnStatus] = useState<any>({})
  const [cdnKeyForm, setCdnKeyForm] = useState<any>({ key: '' })
  const [cdnKeySaving, setCdnKeySaving] = useState(false)

  // 已购套餐里可指定 package_id 的项（-1 = 不限流量）
  const cdnPackages = ((cdnStatus as any).packages || []).filter((p: any) => p && p.id != null)

  const pkgLabel = (p: any) => {
    const remain = p.traffic_remain_gb == null ? '' : Number(p.traffic_remain_gb) < 0 ? '流量不限' : `剩 ${p.traffic_remain_gb}GB`
    const exp = p.expires_at ? `，至 ${String(p.expires_at).slice(0, 10)}` : ''
    // 同名套餐可能有多份购买记录（如购买+分配各一份），带 #记录id 与上游控制台对照
    return `${p.package_name || p.id}（${remain}${exp}${p.id ? `，#${p.id}` : ''}）`
  }

  const updateCdnKeyForm = (patch: Record<string, any>) => setCdnKeyForm((current: any) => ({ ...current, ...patch }))

  const loadCdnStatus = async () => {
    try {
      setCdnStatus(((await api.get('/cdn/status')) as any) || {})
    } catch {
      setCdnStatus({})
    }
  }

  const saveCdnKey = async () => {
    const key = cdnKeyForm.key.trim()
    if (!key) {
      toast.warning('请填写 API 密钥')
      return
    }
    setCdnKeySaving(true)
    try {
      const r: any = await api.post('/cdn/key', { key })
      setCdnKeyForm({ key: '' })
      toast.success('API 密钥已保存并验证通过' + (r?.username ? `（账号 ${r.username}）` : ''))
      loadCdnStatus()
    } finally {
      setCdnKeySaving(false)
    }
  }

  const clearCdnKey = async () => {
    try {
      await confirmBox({
        title: '清除 CDN 密钥',
        content: '清除后网站将无法新接入 CDN（已开通的恒枢云站点不受影响，可在其控制台管理），继续？',
        danger: true
      })
    } catch {
      return
    }
    setCdnKeySaving(true)
    try {
      await api.delete('/cdn/key')
      toast.success('已清除 CDN API 密钥')
      loadCdnStatus()
    } finally {
      setCdnKeySaving(false)
    }
  }

  /* ================= 生命周期 ================= */

  // 首次加载走 setTimeout(0)：StrictMode 下 mount→cleanup→mount 同步连发，
  // 若同步调用 loadAll，第一趟请求被 cleanup 打断、第二趟会空转（照抄 McServer 范式）。
  const loadAllRef = useRef<() => Promise<void>>(async () => {})

  const loadAll = async () => {
    if (disposedRef.current) return
    await loadInfo()
    if (disposedRef.current) return
    loadSessions()
    loadPolicy()
    loadTls()
    loadProxy()
    loadAppConfig()
    loadSysSrc()
    loadCdnStatus()
    loadBg()
    loadNavHidden()
    checkRollback()
    if (authStore.get().role === 'admin') loadTokens()
    loadOAuth()
    handleOauthBoundQuery()
    checkUpgrade().catch(() => {})
    resumeUpgradeProgress()
    try {
      await loadBrand()
      if (disposedRef.current) return
      setPanelName(brandStore.get().name)
      applyBg(brandStore.get().background)
    } catch {
      /* 保持本地缓存 */
    }
  }

  useEffect(() => { loadAllRef.current = loadAll })

  useEffect(() => {
    disposedRef.current = false
    const boot = window.setTimeout(() => void loadAllRef.current(), 0)
    return () => {
      window.clearTimeout(boot)
      disposedRef.current = true
      stopProgressPoll()
    }
  }, [])

  return {
    /* 总览与共享 */
    auth, isAdmin, panelOrigin, tab, onTab,
    panelInfo, loadInfo,
    upInfo, upChecking, upgrading, upApplying, upProgress, checkUpgrade, applyUpgrade,
    /* 外观与导航 */
    bgCfg, bgPreview, bgUrl, setBgUrl, bgUploading, bgSaving, checkBgFile, uploadBg, saveBgUrl, clearBg, loadBg,
    navHidden, navSaving, toggleNav, saveNavHidden, resetNavHidden, loadNavHidden,
    panelName, setPanelName, savingPanelName, savePanelName,
    /* 账号与安全 */
    sessions, loadSessions, revokingOthers, revokeOthers, revoke,
    newUsername, setNewUsername, savingName, saveUsername,
    pwdForm, updatePwdForm, saving, submit,
    faSecret, faURL, faCode, setFaCode, faSaving, faReplacing, faOldCode, setFaOldCode, faPassword, setFaPassword, setup2fa, confirm2fa, disable2fa,
    sessionPolicy, updateSessionPolicy, policySaving, savePolicy, loadPolicy,
    /* API 与 MCP */
    apiToken, mcpToken, apiRevealed, setApiRevealed, tokenBusy, permSaving,
    apiPermForm, updateApiPermForm, mcpPermForm, updateMcpPermForm,
    apiPermLabel, mcpPermLabel, loadTokens, genToken, savePerm, clearToken,
    fwStatus, tlsEnabled, fwOk, fwLabel, promptShown, setPromptShown, mcpPrompt, guideLoading, loadAgentGuide, copyPrompt,
    /* 应用与集成 */
    appForm, updateAppForm, appSaving, bindDlg, setBindDlg, loadAppConfig, saveAppConfig,
    cdnStatus, cdnPackages, cdnKeyForm, updateCdnKeyForm, cdnKeySaving, loadCdnStatus, saveCdnKey, clearCdnKey, pkgLabel,
    oauthLoading, oauthSaving, oauthProvs, oauthEnabled, oauthGlobal, updateOAuthGlobal, oauthSecrets, updateOAuthSecret, oauthBinds,
    loadOAuth, addOAuthProv, updateOAuthProv, removeOAuthProv, saveOAuth, oauthCallbackURL, copyText, oauthLinkNow, oauthUnbindNow,
    /* 网络与证书 */
    tls, tlsBusy, loadTls, applyTls,
    caDlg, setCaDlg, caForm, updateCaForm, readPemFile, openCaDlg,
    uploadDlg, setUploadDlg, uploadForm, updateUploadForm, openUploadDlg,
    acmeDlg, setAcmeDlg, acmeForm, updateAcmeForm, openAcmeDlg, acmeApply, acmeIsIP,
    extraIps, setExtraIps,
    nginx, nginxInstalling, proxySite, certList, proxyForm, updateProxyForm, proxySaving,
    loadProxy, installNginx, applyProxy, toggleProxy, removeProxy,
    proxyLogDlg, setProxyLogDlg, proxyLogName, proxyLogContent, viewProxyLog,
    /* 系统运维 */
    sysSrc, sysTarget, setSysTarget, sysSrcBusy, sysSrcOut, sysTargetOptions, loadSysSrc, applySysSrc, restoreSysSrc,
    restoreDlg, setRestoreDlg, restoring, restoreFile, onRestoreSelect, restoreItems, toggleRestoreItem,
    rollbackBusy, hasRollback, openRestoreDlg, doRestore, doRollback, downloadBackup
  }
}

export type SettingModel = ReturnType<typeof useSettingModel>
