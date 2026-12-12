import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { ClipboardAddon } from '@xterm/addon-clipboard'
import '@xterm/xterm/css/xterm.css'

export const THEMES: Record<string, { bg: string; fg: string; cursor: string; sel: string; name: string }> = {
  dark: { bg: '#10162b', fg: '#d6deeb', cursor: '#7fd1ff', sel: '#3b5c8f', name: '暗色' },
  light: { bg: '#ffffff', fg: '#263238', cursor: '#0b57d0', sel: '#b3d1f7', name: '亮色' },
  dracula: { bg: '#282a36', fg: '#f8f8f2', cursor: '#ff79c6', sel: '#44475a', name: 'Dracula' },
  nord: { bg: '#2e3440', fg: '#d8dee9', cursor: '#88c0d0', sel: '#434c5e', name: 'Nord' },
  solarized: { bg: '#002b36', fg: '#93a1a1', cursor: '#eee8d5', sel: '#073642', name: 'Solarized' }
}

export type TabMsg = { type: string; data?: string; cols?: number; rows?: number; container?: string; host?: string; port?: number; username?: string; auth_type?: string; password?: string; private_key?: string; passphrase?: string }
export interface HostInfo { id: number; name: string; host: string; port: number; username: string; auth_type: 'password' | 'key'; has_password: boolean; has_key: boolean; sort: number }

let seq = 0

export class TermTab {
  id = ++seq
  title: string
  hostId: number | null
  hostLabel: string
  mode: 'ssh' | 'local' | 'docker'
  term: Terminal
  fit: FitAddon
  ws: WebSocket | null = null
  status: 'connecting' | 'connected' | 'closed' = 'connecting'
  pendingCred?: TabMsg
  containerName = ''
  mounted = false
  private destroyed = false
  private container: HTMLElement | null = null
  private ro: ResizeObserver | null = null
  // NET-OPT P0-6/B1：PTY 输出改二进制帧，流式解码器跨帧拼接多字节字符
  private decoder = new TextDecoder()
  onStatus: (id: number, status: string) => void = () => {}
  onIdle: (message: string) => void = () => {}

  constructor(opts: { title: string; hostId: number | null; hostLabel: string; theme: string; fontSize: number; mode?: 'ssh' | 'local' | 'docker'; container?: string }) {
    this.title = opts.title
    this.hostId = opts.hostId
    this.hostLabel = opts.hostLabel
    this.mode = opts.mode || 'ssh'
    this.containerName = opts.container || ''
    const theme = THEMES[opts.theme] || THEMES.dark
    this.term = new Terminal({
      cursorBlink: true,
      fontSize: opts.fontSize,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
      scrollback: 5000,
      allowProposedApi: true,
      theme: { background: theme.bg, foreground: theme.fg, cursor: theme.cursor, selectionBackground: theme.sel }
    })
    this.fit = new FitAddon()
    this.term.loadAddon(this.fit)
    this.term.loadAddon(new ClipboardAddon())
    this.term.onSelectionChange(() => {
      const selection = this.term.getSelection()
      if (selection && navigator.clipboard) navigator.clipboard.writeText(selection).catch(() => {})
    })
    this.term.onData((data) => this.send({ type: 'input', data }))
    this.term.attachCustomKeyEventHandler((event) => !(event.type === 'keydown' && event.ctrlKey && event.shiftKey && ['v', 'f', 'k'].includes(event.key.toLowerCase())))
  }

  private setStatus(status: 'connecting' | 'connected' | 'closed') {
    if (this.destroyed) return
    this.status = status
    this.onStatus(this.id, status)
  }

  mount(element: HTMLElement) {
    if (this.destroyed || this.mounted) return
    this.container = element
    this.mounted = true
    this.term.open(element)
    this.ro = new ResizeObserver(() => this.fitNow())
    this.ro.observe(element)
    this.fitNow()
  }

  fitNow() {
    if (this.destroyed) return
    try {
      this.fit.fit()
      if (this.ws?.readyState === WebSocket.OPEN) this.send({ type: 'resize', cols: this.term.cols, rows: this.term.rows })
    } catch { /* 容器隐藏或尺寸尚未稳定 */ }
  }

  connect(cred?: TabMsg) {
    if (this.destroyed || this.ws) return
    const protocol = location.protocol === 'https:' ? 'wss' : 'ws'
    let url: string
    if (this.mode === 'docker') url = `${protocol}://${location.host}/api/ws/docker-exec?cols=${this.term.cols || 120}&rows=${this.term.rows || 32}&name=${encodeURIComponent(this.containerName)}`
    else if (this.mode === 'local') url = `${protocol}://${location.host}/api/ws/terminal?cols=${this.term.cols || 120}&rows=${this.term.rows || 32}`
    else {
      url = `${protocol}://${location.host}/api/ws/ssh?cols=${this.term.cols || 120}&rows=${this.term.rows || 32}`
      if (this.hostId) url += `&host_id=${this.hostId}`
    }
    const socket = new WebSocket(url)
    this.ws = socket
    socket.binaryType = 'arraybuffer'
    socket.onopen = () => {
      if (this.destroyed || this.ws !== socket) return
      if (this.mode === 'ssh' && !this.hostId && cred) socket.send(JSON.stringify(cred))
      this.setStatus('connected')
    }
    socket.onmessage = (event) => {
      if (this.destroyed || this.ws !== socket) return
      if (typeof event.data !== 'string') {
        // NET-OPT P0-6/B1：PTY 原始字节（二进制帧）——流式解码跨帧拼接 UTF-8 多字节字符
        this.term.write(this.decoder.decode(event.data, { stream: true }))
        return
      }
      if (event.data.startsWith('{"type":')) {
        try {
          const message = JSON.parse(event.data) as TabMsg
          if (message.type === 'connected') { this.term.writeln('\x1b[32m[已连接 ' + (message.data || '') + ']\x1b[0m'); return }
          if (message.type === 'idle') { this.onIdle(message.data || ''); return }
          if (message.type === 'exit') {
            this.term.writeln('\r\n\x1b[31m[' + (message.data || '连接已关闭') + ']\x1b[0m')
            this.setStatus('closed')
            return
          }
        } catch { /* 非 JSON 控制帧按 PTY 输出处理 */ }
      }
      this.term.write(event.data)
    }
    socket.onclose = () => {
      if (this.destroyed || this.ws !== socket) return
      if (this.status !== 'closed') {
        this.setStatus('closed')
        this.term.writeln('\r\n\x1b[33m[连接已断开]\x1b[0m')
      }
    }
    socket.onerror = () => { if (!this.destroyed && this.ws === socket) this.setStatus('closed') }
  }

  keepAlive() { this.send({ type: 'input', data: '' }) }
  send(message: TabMsg) { if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(message)) }
  paste(text: string) { if (text) this.send({ type: 'input', data: text }); this.term.focus() }

  destroy() {
    if (this.destroyed) return
    this.destroyed = true
    if (this.ws) {
      this.ws.onopen = null
      this.ws.onmessage = null
      this.ws.onclose = null
      this.ws.onerror = null
      try { this.ws.close() } catch { /* 已关闭 */ }
      this.ws = null
    }
    try { this.ro?.disconnect() } catch { /* 已销毁 */ }
    this.ro = null
    try { this.term.dispose() } catch { /* 已销毁 */ }
    this.container = null
    this.mounted = false
  }
}
