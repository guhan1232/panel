import { useEffect, useRef, useState } from 'react'
import api from '../../api'
import { usePage } from '../../app/page'
import { confirmBox, toast } from '../../feedback'
import { TermTab, THEMES, type HostInfo, type TabMsg } from './term-session'
import { readTextFile } from '../../utils'

export interface TerminalTab { id: number; title: string; status: 'connecting' | 'connected' | 'closed' }
export interface HostForm { mode: 'quick' | 'new' | 'edit'; id: number; name: string; host: string; port: number; username: string; authType: 'password' | 'key'; password: string; privateKey: string; passphrase: string }
export interface TerminalKey { label: string; title?: string; sequence?: string }

export const DEFAULT_KEYS = 'Esc:\\e\nTab:\\t\nCtrl+C:\\x03\nCtrl+D:\\x04\nCtrl+U:\\x15\nCtrl+W:\\x17\n↑:\\e[A\n↓:\\e[B\n←:\\e[D\n→:\\e[C'
const emptyForm = (mode: HostForm['mode']): HostForm => ({ mode, id: 0, name: '', host: '', port: 22, username: 'root', authType: 'password', password: '', privateKey: '', passphrase: '' })

export function parseKeys(raw: string): TerminalKey[] {
  const keys: TerminalKey[] = []
  for (const line of raw.split('\n')) {
    const value = line.trim()
    const index = value.indexOf(':')
    if (index <= 0) continue
    const label = value.slice(0, index).trim()
    const sequence = value.slice(index + 1)
    const decoded = sequence.replace(/\\t/g, '\t').replace(/\\e/g, '\x1b').replace(/\\x([0-9a-fA-F]{2})/g, (_, hex: string) => String.fromCharCode(Number.parseInt(hex, 16))).replace(/\\n/g, '\n')
    keys.push({ label, title: sequence || undefined, sequence: sequence === '' ? undefined : decoded })
  }
  return keys
}

export function useTerminalModel() {
  const page = usePage()
  const [hosts, setHosts] = useState<HostInfo[]>([])
  const [tabs, setTabs] = useState<TerminalTab[]>([])
  const [activeId, setActiveId] = useState(0)
  const [themeName, setThemeName] = useState(() => localStorage.getItem('term_theme') || 'dark')
  const [fontSize, setFontSize] = useState(14)
  const [fullscreen, setFullscreen] = useState(false)
  const [keysOpen, setKeysOpen] = useState(false)
  const [keysDraft, setKeysDraft] = useState(() => localStorage.getItem('term_keys') || DEFAULT_KEYS)
  const [keyItems, setKeyItems] = useState<TerminalKey[]>(() => parseKeys(localStorage.getItem('term_keys') || DEFAULT_KEYS))
  const [dlgOpen, setDlgOpen] = useState(false)
  const [dlg, setDlg] = useState<HostForm>(() => emptyForm('quick'))
  const sessions = useRef(new Map<number, TermTab>())

  const loadHosts = async () => {
    try { const list = await api.get('/term/hosts') as HostInfo[]; setHosts(list); return list } catch { setHosts([]); return [] }
  }
  const activeSession = () => activeId ? sessions.current.get(activeId) || null : null
  const activate = (id: number) => {
    setActiveId(id)
    requestAnimationFrame(() => { const session = sessions.current.get(id); session?.fitNow(); session?.term.focus() })
  }
  const handleIdle = async (session: TermTab, message: string) => {
    try { await confirmBox({ title: '会话空闲', content: message, okText: '继续会话', cancelText: '断开' }); session.keepAlive(); toast.success('会话已保持') } catch { session.send({ type: 'input', data: 'exit\n' }) }
  }
  const addTab = (session: TermTab) => {
    session.onStatus = (id, status) => setTabs((current) => current.map((tab) => tab.id === id ? { ...tab, status: status as TerminalTab['status'] } : tab))
    session.onIdle = (message) => void handleIdle(session, message)
    sessions.current.set(session.id, session)
    setTabs((current) => [...current, { id: session.id, title: session.title, status: session.status }])
    setActiveId(session.id)
  }
  const openHost = (host: HostInfo) => addTab(new TermTab({ title: host.name || host.host, hostId: host.id, hostLabel: `${host.username}@${host.host}`, theme: themeName, fontSize }))
  const openLocal = () => addTab(new TermTab({ title: '本机', hostId: null, hostLabel: 'local', theme: themeName, fontSize, mode: 'local' }))
  const openDocker = (container: string) => addTab(new TermTab({ title: container, hostId: null, hostLabel: 'docker', theme: themeName, fontSize, mode: 'docker', container }))
  const closeTab = (id: number) => {
    sessions.current.get(id)?.destroy()
    sessions.current.delete(id)
    setTabs((current) => {
      const next = current.filter((tab) => tab.id !== id)
      if (activeId === id) setActiveId(next[next.length - 1]?.id || 0)
      return next
    })
  }
  const openQuick = () => { setDlg(emptyForm('quick')); setDlgOpen(true) }
  const openAdd = () => { setDlg(emptyForm('new')); setDlgOpen(true) }
  const openEdit = (host: HostInfo) => { setDlg({ ...emptyForm('edit'), id: host.id, name: host.name, host: host.host, port: host.port, username: host.username, authType: host.auth_type }); setDlgOpen(true) }
  const updateDlg = <K extends keyof HostForm>(key: K, value: HostForm[K]) => setDlg((current) => ({ ...current, [key]: value }))
  const dlgOk = async () => {
    if (!dlg.host || !dlg.username) return toast.warning('请填写主机与用户名')
    if (dlg.mode === 'quick') {
      const cred: TabMsg = { type: 'cred', host: dlg.host, port: dlg.port, username: dlg.username, auth_type: dlg.authType, password: dlg.password, private_key: dlg.privateKey, passphrase: dlg.passphrase }
      const session = new TermTab({ title: dlg.host, hostId: null, hostLabel: `${dlg.username}@${dlg.host}`, theme: themeName, fontSize })
      session.pendingCred = cred
      addTab(session)
      setDlgOpen(false)
      return
    }
    const payload: Record<string, unknown> = { name: dlg.name, host: dlg.host, port: dlg.port, username: dlg.username, auth_type: dlg.authType }
    if (dlg.authType === 'password') payload.password = dlg.password
    else { payload.private_key = dlg.privateKey; payload.passphrase = dlg.passphrase }
    if (dlg.mode === 'edit') await api.put(`/term/hosts/${dlg.id}`, payload)
    else await api.post('/term/hosts', payload)
    setDlgOpen(false)
    toast.success('已保存')
    void loadHosts()
  }
  const pickKeyFile = (picked: File | File[]) => {
    const file = Array.isArray(picked) ? picked[0] : picked
    if (!file) return
    void readTextFile(file).then((text) => { if (text.trim()) updateDlg('privateKey', text) }).catch(() => toast.warning('读取私钥文件失败'))
  }
  const moveHost = async (index: number, direction: number) => {
    if (index < 0) return
    const next = [...hosts]
    const [item] = next.splice(index, 1)
    next.splice(index + direction, 0, item)
    setHosts(next)
    await api.post('/term/hosts/reorder', { ids: next.map((host) => host.id) })
  }
  const removeHost = async (host: HostInfo) => {
    try { await confirmBox({ title: '删除收藏主机', content: `确认删除收藏「${host.name || host.host}」？`, okText: '删除', cancelText: '取消', danger: true }) } catch { return }
    await api.delete(`/term/hosts/${host.id}`)
    void loadHosts()
  }
  const copySelection = () => {
    const selection = activeSession()?.term.getSelection()
    if (selection && navigator.clipboard) navigator.clipboard.writeText(selection).catch(() => {})
  }
  const pasteClipboard = async () => {
    const session = activeSession()
    if (!session) return
    try { session.paste(await navigator.clipboard.readText()) } catch { toast.warning('浏览器拒绝了剪贴板权限，请使用 Ctrl+Shift+V 或右键粘贴') }
  }
  const clearTerminal = () => activeSession()?.term.clear()
  const changeFont = (delta: number) => {
    setFontSize((current) => {
      const next = Math.min(28, Math.max(10, current + delta))
      sessions.current.forEach((session) => { session.term.options.fontSize = next; session.fitNow() })
      return next
    })
  }
  const applyTheme = (name: string) => {
    setThemeName(name)
    localStorage.setItem('term_theme', name)
    const theme = THEMES[name] || THEMES.dark
    sessions.current.forEach((session) => { session.term.options.theme = { background: theme.bg, foreground: theme.fg, cursor: theme.cursor, selectionBackground: theme.sel } })
  }
  const sendKey = (key: TerminalKey) => {
    const session = activeSession()
    if (!session) return
    if (key.sequence !== undefined) session.send({ type: 'input', data: key.sequence })
    session.term.focus()
  }
  const openKeys = () => { setKeysDraft(localStorage.getItem('term_keys') || DEFAULT_KEYS); setKeysOpen(true) }
  const saveKeys = () => {
    localStorage.setItem('term_keys', keysDraft)
    setKeyItems(parseKeys(keysDraft))
    setKeysOpen(false)
    toast.success('快捷键条已保存')
  }

  useEffect(() => {
    let cancelled = false
    const container = String(page.route.query.container || '')
    const timer = window.setTimeout(() => {
      if (container) {
        openDocker(container)
        void page.replaceQuery({})
        return
      }
      void loadHosts().then((list) => {
        if (cancelled) return
        if (list.length) openHost(list[0])
        else openLocal()
      })
    }, 0)
    return () => { cancelled = true; window.clearTimeout(timer) }
    // 默认会话只在挂载时建立一次。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!event.ctrlKey || !event.shiftKey) return
      const key = event.key.toLowerCase()
      if (key === 'v') {
        event.preventDefault()
        const session = sessions.current.get(activeId)
        if (!session) return
        void navigator.clipboard.readText().then((text) => session.paste(text)).catch(() => toast.warning('浏览器拒绝了剪贴板权限，请使用 Ctrl+Shift+V 或右键粘贴'))
      } else if (key === 'c') {
        if (sessions.current.get(activeId)?.term.hasSelection()) event.preventDefault()
      } else if (key === 'f') { event.preventDefault(); setFullscreen((current) => !current) } else if (key === 'k') { event.preventDefault(); sessions.current.get(activeId)?.term.clear() } else if (/^[1-9]$/.test(key) && event.altKey) {
        event.preventDefault()
        const tab = tabs[Number(key) - 1]
        if (tab) activate(tab.id)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [activeId, tabs])

  useEffect(() => () => { sessions.current.forEach((session) => session.destroy()); sessions.current.clear() }, [])

  const hostRows: Array<HostInfo & { __local?: boolean }> = [{ id: -1, name: '本机（面板所在服务器）', host: '', port: 0, username: '', auth_type: 'password', has_password: false, has_key: false, sort: -1, __local: true }, ...hosts]
  const dlgTitle = dlg.mode === 'edit' ? '编辑主机' : dlg.mode === 'quick' ? '快速连接（不保存）' : '新增收藏主机'
  return {
    hosts, hostRows, tabs, activeId, sessions, themeName, fontSize, fullscreen, keysOpen, keysDraft, keyItems, dlgOpen, dlg, dlgTitle,
    activate, closeTab, openHost, openLocal, openQuick, openAdd, openEdit, updateDlg, setDlgOpen, dlgOk, pickKeyFile, moveHost, removeHost,
    copySelection, pasteClipboard, clearTerminal, changeFont, applyTheme, setFullscreen, sendKey, openKeys, setKeysOpen, setKeysDraft, saveKeys,
    themeOptions: Object.entries(THEMES).map(([value, theme]) => ({ value, label: theme.name })),
    paneBg: (THEMES[themeName] || THEMES.dark).bg,
    termHeight: fullscreen ? 'calc(100vh - 320px)' : '52vh',
    hostDesc: hosts.length ? `已收藏 ${hosts.length} 台 · 凭据云端 AES 加密存储，点击即开新标签连接；支持上/下移排序` : '本机 Shell 始终可用；收藏主机凭据云端 AES 加密存储',
    sessionDesc: tabs.length ? `${tabs.length} 个会话 · 多标签并行 · 会话经登录态鉴权，操作全部审计` : '多标签并行 · 会话经登录态鉴权，操作全部审计'
  }
}
