import { useEffect, useRef } from 'react'
import { codeBg } from '../../utils'
import type { NodeTarget } from './useNodesModel'

// NET-OPT P0-6/B3/B4：节点终端——PTY 输出二进制帧（TextDecoder 流式解码跨帧拼接
// 多字节字符）、输入 JSON 帧化、窗口尺寸随 ResizeObserver 同步到 agent PTY。
export function NodeTerminal({ node }: { node: NodeTarget }) {
  const container = useRef<HTMLDivElement>(null)

  useEffect(() => {
    let cancelled = false
    let terminal: import('@xterm/xterm').Terminal | null = null
    let fitAddon: import('@xterm/addon-fit').FitAddon | null = null
    let socket: WebSocket | null = null
    let observer: ResizeObserver | null = null

    void (async () => {
      const XTerm = await import('@xterm/xterm').then((module) => module.Terminal)
      const XFit = await import('@xterm/addon-fit').then((module) => module.FitAddon)
      await import('@xterm/xterm/css/xterm.css').catch(() => {})
      if (cancelled || !container.current) return
      terminal = new XTerm({ cursorBlink: true, fontSize: 13, theme: { background: codeBg() } })
      fitAddon = new XFit()
      terminal.loadAddon(fitAddon)
      terminal.open(container.current)
      fitAddon.fit()
      const decoder = new TextDecoder()
      const sendRaw = (data: string) => { if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: 'input', data })) }
      const sendResize = () => { if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: 'resize', cols: terminal!.cols, rows: terminal!.rows })) }
      terminal.onData(sendRaw)
      const protocol = location.protocol === 'https:' ? 'wss' : 'ws'
      socket = new WebSocket(`${protocol}://${location.host}/api/ws/nodeterm/${node.id}?cols=${terminal.cols || 120}&rows=${terminal.rows || 32}`)
      socket.binaryType = 'arraybuffer'
      socket.onmessage = (event: MessageEvent) => {
        if (!terminal) return
        if (typeof event.data !== 'string') {
          terminal.write(decoder.decode(event.data, { stream: true }))
          return
        }
        terminal.write(event.data)
      }
      socket.onopen = () => sendResize()
      terminal.writeln('\x1b[36m云枢面板 · 节点终端\x1b[0m  连接中...')
      observer = new ResizeObserver(() => { fitAddon?.fit(); sendResize() })
      observer.observe(container.current)
    })()

    return () => {
      cancelled = true
      observer?.disconnect()
      socket?.close()
      socket = null
      terminal?.dispose()
      terminal = null
      fitAddon = null
    }
  }, [node.id])

  return <div ref={container} className="h-[460px] w-full p-2" style={{ background: codeBg() }} />
}
