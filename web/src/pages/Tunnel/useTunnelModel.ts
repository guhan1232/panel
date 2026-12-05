import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { confirmBox, toast } from '../../feedback'

export interface TunnelItem {
  id: number | string; tool: string; name: string; source: 'panel' | 'system' | 'docker' | 'process'; status: string; detail?: string
  config_files?: string[]; restart_kind?: string; read_only?: boolean; [key: string]: any
}
export const tunnelTemplates: Record<string, { key: string; name: string; params: Array<{ key: string; label: string; def?: string }> }> = {
  'retunnel-server': { key: 'retunnel-server', name: 'ReTunnel 服务端', params: [{ key: 'bridge_port', label: '桥接 TCP 端口', def: '7000' }, { key: 'quic_port', label: 'QUIC UDP 端口（留空关闭）', def: '7001' }, { key: 'web_port', label: 'Web 管理端口', def: '7500' }] },
  'retunnel-client': { key: 'retunnel-client', name: 'ReTunnel 客户端', params: [{ key: 'client_id', label: '客户端 ID（服务端面板签发时使用的 ID）' }, { key: 'server_addr', label: '服务端地址（IP/域名:端口）' }] }
}

export function useTunnelModel() {
  const [items, setItems] = useState<TunnelItem[]>([])
  const [scanning, setScanning] = useState(false)
  const [scannedAt, setScannedAt] = useState(0)
  const [sourceFilter, setSourceFilter] = useState('all')
  const [editDlg, setEditDlg] = useState(false)
  const [editRow, setEditRow] = useState<TunnelItem | null>(null)
  const [editFile, setEditFile] = useState('')
  const [editContent, setEditContent] = useState('')
  const [editRestart, setEditRestart] = useState(true)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState('')
  const [editLoaded, setEditLoaded] = useState(false)
  const editSequence = useRef(0)
  const editAbort = useRef<AbortController | null>(null)
  const editOpen = useRef(false)
  const [filesDlg, setFilesDlg] = useState(false)
  const [filesRow, setFilesRow] = useState<TunnelItem | null>(null)
  const [restartingId, setRestartingId] = useState<number | string | null>(null)
  const [uniDlg, setUniDlg] = useState(false)
  const [uniRow, setUniRow] = useState<TunnelItem | null>(null)
  const [uniPurge, setUniPurge] = useState(false)
  const [uninstalling, setUninstalling] = useState(false)
  const [mgrDlg, setMgrDlg] = useState(false)
  const [mgrRow, setMgrRow] = useState<TunnelItem | null>(null)
  const [mgrData, setMgrData] = useState<any>(null)
  const [mgrLoading, setMgrLoading] = useState(false)
  const mgrSequence = useRef(0)
  const [issueID, setIssueID] = useState('')
  const [issuing, setIssuing] = useState(false)
  const [issueResult, setIssueResult] = useState<any>(null)
  const [checkLoading, setCheckLoading] = useState(false)
  const [checkResult, setCheckResult] = useState<any>(null)
  const [consolePwd, setConsolePwd] = useState('')
  const [consoleInfo, setConsoleInfo] = useState('')
  const [resetPassword, setResetPassword] = useState('')
  const [newPwd, setNewPwd] = useState('')
  const [importID, setImportID] = useState('')
  const [importFP, setImportFP] = useState('')
  const [importing, setImporting] = useState(false)
  const [bundleFile, setBundleFile] = useState<File | null>(null)
  const [instDlg, setInstDlg] = useState(false)
  const [instTpl, setInstTpl] = useState<any>(null)
  const [instName, setInstName] = useState('')
  const [instVer, setInstVer] = useState('')
  const [instVersions, setInstVersions] = useState<any[]>([])
  const [instParams, setInstParams] = useState<Record<string, string>>({})
  const [deploying, setDeploying] = useState(false)

  const filtered = sourceFilter === 'all' ? items : items.filter((item) => item.source === sourceFilter)
  const sourceOptions = [{ value: 'all', label: `全部 ${items.length}` }, ...['panel', 'system', 'docker', 'process'].map((source) => ({ value: source, label: `${sourceLabel(source)} ${items.filter((item) => item.source === source).length}` }))]
  const scannedAtStr = scannedAt ? new Date(scannedAt * 1000).toLocaleTimeString() : '—'
  const mgrTitle = mgrData ? `管理 - ${mgrData.name}（${mgrData.tool === 'retunnel-server' ? '服务端' : '客户端'}）` : '管理'
  const instVersionOptions = instVersions.map((version) => ({ value: version.version, label: version.note ? `${version.version}（${version.note}）` : version.version }))

  const scan = async () => {
    setScanning(true)
    try { const result = await api.get('/apps/tunnel/scan') as { items?: TunnelItem[]; scanned_at?: number }; setItems((result.items || []).map((item) => ({ ...item, config_files: item.config_files || [] }))); setScannedAt(result.scanned_at || 0) } finally { setScanning(false) }
  }
  const copyText = async (text: string) => { try { await navigator.clipboard.writeText(text); toast.success('已复制') } catch { toast.warning('复制失败，请手动选择复制') } }
  const installed = (key: string) => items.some((item) => item.tool === key && item.source === 'panel')

  const disposeEditor = () => {
    editSequence.current++
    editAbort.current?.abort()
    editAbort.current = null
    editOpen.current = false
    setEditLoaded(false)
    setSaving(false)
  }
  const closeEditor = (open: boolean) => { setEditDlg(open); if (!open) disposeEditor() }
  const openEdit = async (row: TunnelItem, file: string) => {
    disposeEditor()
    const sequence = editSequence.current
    const controller = new AbortController()
    editAbort.current = controller
    editOpen.current = true
    setEditRow({ ...row })
    setEditFile(file)
    setEditContent('')
    setSaveError('')
    setEditRestart(!!row.restart_kind)
    setEditDlg(true)
    try {
      const result = await api.get('/apps/tunnel/config', { params: { id: row.id, file }, signal: controller.signal, silent: true }) as { content: string; read_only?: boolean }
      if (sequence !== editSequence.current || !editOpen.current) return
      setEditContent(result.content)
      if (result.read_only) setEditRow((current) => current ? { ...current, read_only: true } : current)
      setEditLoaded(true)
    } catch (error) { if (sequence === editSequence.current && !controller.signal.aborted) setSaveError((error as Error).message || '配置读取失败，请重新打开文件后再保存') } finally { if (sequence === editSequence.current) editAbort.current = null }
  }
  const showFiles = (row: TunnelItem) => { setFilesRow(row); setFilesDlg(true) }
  const openEditFromFiles = (file: string) => { const row = filesRow; setFilesDlg(false); if (row) void openEdit(row, file) }
  const saveConf = async (restart: boolean) => {
    if (!editOpen.current || !editRow || !editLoaded || editRow.read_only || saving) return
    const sequence = editSequence.current
    const snapshot = { id: editRow.id, file: editFile, content: editContent, restart: restart && !!editRow.restart_kind }
    setSaving(true)
    setSaveError('')
    try {
      const result = await api.post('/apps/tunnel/config', snapshot, { timeout: 120000 }) as { restart?: string }
      if (sequence !== editSequence.current) return
      toast.success('配置已保存' + (result?.restart || ''))
      closeEditor(false)
      void scan()
    } catch (error) { if (sequence === editSequence.current) setSaveError((error as any)?.msg || (error as Error).message || '保存失败') } finally { if (sequence === editSequence.current) setSaving(false) }
  }
  const restart = async (row: TunnelItem) => { setRestartingId(row.id); try { await api.post('/apps/tunnel/restart', { id: row.id }, { timeout: 300000 }); toast.success('已重启'); void scan() } finally { setRestartingId(null) } }
  const openUninstall = (row: TunnelItem) => { setUniRow(row); setUniPurge(false); setUniDlg(true) }
  const doUninstall = async () => {
    if (!uniRow) return
    const row = uniRow
    setUninstalling(true)
    try {
      if (row.source === 'panel') await api.post(`/apps/${encodeURIComponent(String(row.id).replace(/^panel:/, ''))}/uninstall`, { remove_data: uniPurge }, { timeout: 300000 })
      else { const result = await api.post('/apps/tunnel/retunnel/uninstall', { id: row.id, purge: uniPurge }, { timeout: 300000 }) as { detail?: string }; toast.success(result?.detail || '已卸载') }
      toast.success('已卸载')
      setUniDlg(false)
      if (mgrRow?.id === row.id) setMgrDlg(false)
      void scan()
    } finally { setUninstalling(false) }
  }

  const loadMgr = async (row = mgrRow) => {
    if (!row) return
    const sequence = ++mgrSequence.current
    setMgrLoading(true)
    try { const result = await api.get('/apps/tunnel/retunnel/overview', { params: { id: row.id } }); if (sequence === mgrSequence.current) setMgrData(result) } finally { if (sequence === mgrSequence.current) setMgrLoading(false) }
  }
  const openManage = (row: TunnelItem) => { setMgrRow(row); setMgrDlg(true); void loadMgr(row) }
  const pairingURL = (zip: string) => `/api/apps/tunnel/retunnel/pairing?id=${encodeURIComponent(mgrData.id)}&zip=${encodeURIComponent(zip)}`
  const doIssue = async () => {
    const id = issueID.trim()
    if (!id) return toast.warning('请填写客户端 ID')
    setIssuing(true)
    try { setIssueResult(await api.post('/apps/tunnel/retunnel/issue', { id: mgrData.id, client_id: id, password: consolePwd || '' })); setIssueID(''); void loadMgr() } catch { /* 拦截器已提示 */ } finally { setIssuing(false) }
  }
  const doCheck = async () => { setCheckLoading(true); setCheckResult(null); try { setCheckResult(await api.post('/apps/tunnel/retunnel/check', { id: mgrData.id })) } finally { setCheckLoading(false) } }
  const consoleOp = async (op: string, extra: Record<string, any> = {}) => { if (!consolePwd) { toast.warning('请先填写 Web 管理密码'); return null }; return api.post('/apps/tunnel/retunnel/console', { id: mgrData.id, password: consolePwd, op, ...extra }) }
  const doChangePassword = async () => {
    if (!consolePwd || !newPwd) return
    const result = await consoleOp('change-password', { params: { old: consolePwd, new: newPwd } })
    if (result) { toast.success('管理密码已更新'); setConsolePwd(newPwd); setNewPwd(''); void loadMgr() }
  }
  const doResetPassword = async () => {
    try { await confirmBox({ title: '重置管理员密码', content: '将短暂停服并生成新的一次性管理员密码，确认？', okText: '重置' }) } catch { return }
    const result = await api.post('/apps/tunnel/retunnel/reset-password', { id: mgrData.id }, { timeout: 180000 }) as { password?: string }
    const password = result?.password || ''
    setResetPassword(password)
    if (password) { void copyText(password); toast.success('新管理员密码已生成并复制') }
    void loadMgr()
  }
  const loadConsole = async () => {
    if (!consolePwd) return
    const result = await api.post('/apps/tunnel/retunnel/console', { id: mgrData.id, password: consolePwd, op: 'clients' }) as any
    const list = Array.isArray(result) ? result : result?.items || result?.clients || []
    setConsoleInfo(`控制台连接成功，当前 ${list.length} 个客户端（与本地列表一致时无需额外操作）`)
  }
  const regenCode = async (clientID: string) => { const result = await consoleOp('regen-code', { client_id: clientID }) as { enroll_code?: string }; if (result?.enroll_code) { toast.success('新注册码已生成'); void copyText(result.enroll_code) }; void loadMgr() }
  const clientAction = async (clientID: string, action: string) => {
    if (action === 'revoke') { try { await confirmBox({ title: '吊销客户端', content: '吊销后客户端立即断开且无法重连，确认？', okText: '吊销', danger: true }) } catch { return } }
    await consoleOp('client-action', { client_id: clientID, action })
    toast.success(action === 'revoke' ? '已吊销' : '已轮换')
    void loadMgr()
  }
  const doImport = async () => {
    if (!bundleFile || !importID.trim()) return toast.warning('请填写客户端 ID 并选择配对包 zip')
    setImporting(true)
    try {
      const form = new FormData()
      form.append('id', mgrData.id)
      form.append('client_id', importID.trim())
      if (importFP.trim()) form.append('fingerprint', importFP.trim())
      form.append('bundle', bundleFile)
      const result = await api.post('/apps/tunnel/retunnel/import', form, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 180000 }) as { restart?: string }
      toast.success('配对包已导入' + (result?.restart || ''))
      setMgrDlg(false)
      void scan()
    } finally { setImporting(false) }
  }

  const openInstall = async (key: string) => {
    const template = tunnelTemplates[key]
    if (!template) return
    setInstTpl(template); setInstName(key); setInstVer(''); setInstVersions([]); setInstParams(Object.fromEntries(template.params.map((param) => [param.key, param.def || '']))); setInstDlg(true)
    try { const result = await api.get('/apps/versions', { params: { key } }) as { versions?: any[]; default?: string }; setInstVersions(result.versions || []); if (result.default) setInstVer(result.default) } catch { /* 使用默认版本 */ }
  }
  const deploy = async () => {
    if (!instName) return toast.warning('请填写实例名称')
    setDeploying(true)
    try { const result = await api.post('/apps', { app_key: instTpl.key, name: instName, version: instVer, params: { ...instParams } }, { timeout: 1900000 }) as { status?: string }; toast.success(result?.status || '安装完成'); setInstDlg(false); void scan() } finally { setDeploying(false) }
  }

  useEffect(() => { const managerRequests = mgrSequence; const timer = window.setTimeout(() => void scan(), 0); return () => { window.clearTimeout(timer); disposeEditor(); managerRequests.current++ } }, [])
  useEffect(() => () => disposeEditor(), [])

  return {
    items, filtered, scanning, scannedAtStr, sourceFilter, setSourceFilter, sourceOptions, scan, installed, copyText,
    editDlg, closeEditor, editRow, editFile, editContent, setEditContent, editRestart, setEditRestart, saving, saveError, editLoaded, openEdit, saveConf,
    filesDlg, setFilesDlg, filesRow, showFiles, openEditFromFiles, restartingId, restart,
    uniDlg, setUniDlg, uniRow, uniPurge, setUniPurge, uninstalling, openUninstall, doUninstall,
    mgrDlg, setMgrDlg, mgrRow, mgrData, mgrLoading, mgrTitle, openManage, loadMgr, pairingURL,
    issueID, setIssueID, issuing, issueResult, doIssue, checkLoading, checkResult, doCheck,
    consolePwd, setConsolePwd, consoleInfo, resetPassword, newPwd, setNewPwd, doChangePassword, doResetPassword, loadConsole, regenCode, clientAction,
    importID, setImportID, importFP, setImportFP, importing, bundleFile, setBundleFile, doImport,
    instDlg, setInstDlg, instTpl, instName, setInstName, instVer, setInstVer, instVersions, instParams, setInstParams, deploying, instVersionOptions, openInstall, deploy
  }
}

export function sourceLabel(source: string): string {
  return ({ panel: '面板', system: '系统', docker: 'Docker', process: '进程' } as Record<string, string>)[source] || source
}
export function sourceTone(source: string): 'ok' | 'neutral' | 'info' | 'warn' {
  return ({ panel: 'ok', system: 'neutral', docker: 'info', process: 'warn' } as const)[source] || 'neutral'
}
export function statusTone(status: string): 'ok' | 'neutral' | 'danger' | 'warn' {
  if (!status) return 'neutral'
  if (status.startsWith('active') || status.startsWith('running') || status.includes('已安装')) return 'ok'
  if (status.startsWith('inactive') || status.startsWith('exited')) return 'neutral'
  if (status.startsWith('failed')) return 'danger'
  return 'warn'
}
