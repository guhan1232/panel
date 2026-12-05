import { useEffect, useRef } from 'react'
import { codeBg } from '../../utils'
import type { NodeTarget } from './useNodesModel'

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
      terminal.onData((data) => { if (socket?.readyState === WebSocket.OPEN) socket.send(data) })
      const protocol = location.protocol === 'https:' ? 'wss' : 'ws'
      socket = new WebSocket(`${protocol}://${location.host}/api/ws/nodeterm/${node.id}`)
      socket.onmessage = (event: MessageEvent) => terminal?.write(event.data)
      terminal.writeln('\x1b[36m寒语馨面板 · 节点终端\x1b[0m  连接中...')
      observer = new ResizeObserver(() => fitAddon?.fit())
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
