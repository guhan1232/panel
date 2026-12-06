// console.ts —— 虚拟化文本控制台会话：xterm + WebSocket → PTY 桥（lxc-console / virsh console / incus console）。
// 复用终端页面的桥接约定：{type:"input"} 下发、服务端回显、控制帧 connected/exit。
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'

interface WSMsg { type: string; data?: string; cols?: number; rows?: number }

export class VirtConsole {
  term: Terminal
  fit: FitAddon
  ws: WebSocket | null = null
  status: 'connecting' | 'connected' | 'closed' = 'connecting'
  private destroyed = false
  private container: HTMLElement | null = null
  private ro: ResizeObserver | null = null
  onStatus: (status: string) => void = () => {}

  constructor(dark: boolean) {
    this.term = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
      scrollback: 5000,
      theme: {
        background: dark ? '#10162b' : '#ffffff',
        foreground: dark ? '#d6deeb' : '#263238',
        cursor: dark ? '#7fd1ff' : '#0b57d0',
        selectionBackground: dark ? '#3b5c8f' : '#b3d1f7'
      }
    })
    this.fit = new FitAddon()
    this.term.loadAddon(this.fit)
    this.term.onData((data) => this.send({ type: 'input', data }))
    this.term.attachCustomKeyEventHandler((event) => !(event.type === 'keydown' && event.ctrlKey && event.shiftKey && ['v', 'f', 'k'].includes(event.key.toLowerCase())))
  }

  private setStatus(status: 'connecting' | 'connected' | 'closed') {
    if (this.destroyed) return
    this.status = status
    this.onStatus(status)
  }

  mount(element: HTMLElement) {
    if (this.destroyed || this.ws) return
    this.container = element
    this.term.open(element)
    this.ro = new ResizeObserver(() => this.fitNow())
    this.ro.observe(element)
    this.fitNow()
  }

  fitNow() {
    if (this.destroyed) return
    try {
      this.fit.fit()
      if (this.ws?.readyState === WebSocket.OPEN) {
        this.send({ type: 'resize', cols: this.term.cols, rows: this.term.rows })
      }
    } catch { /* 容器隐藏或尺寸尚未稳定 */ }
  }

  connect(instanceId: number) {
    if (this.destroyed || this.ws) return
    const protocol = location.protocol === 'https:' ? 'wss' : 'ws'
    const url = `${protocol}://${location.host}/api/ws/virt/console/${instanceId}?cols=${this.term.cols || 120}&rows=${this.term.rows || 32}`
    const socket = new WebSocket(url)
    this.ws = socket
    socket.onopen = () => { if (!this.destroyed && this.ws === socket) this.setStatus('connected') }
    socket.onmessage = (event) => {
      if (this.destroyed || this.ws !== socket) return
      if (typeof event.data === 'string' && event.data.startsWith('{"type":')) {
        try {
          const message = JSON.parse(event.data) as WSMsg
          if (message.type === 'connected') { this.term.writeln('\x1b[32m[已连接 ' + (message.data || '') + ']\x1b[0m'); return }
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

  send(message: WSMsg) { if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(message)) }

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
  }
}