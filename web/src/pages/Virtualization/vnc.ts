// vnc.ts —— VNC 控制台：noVNC 懒加载（独立 chunk，不进首屏，§6.5）。
// 后端把浏览器 WebSocket 与 libvirt 只监听 127.0.0.1 的 VNC 端口之间做双向转发。
interface RFBOptions { scaleViewport?: boolean; resizeSession?: boolean; background?: string }
interface RFBLike {
  scaleViewport: boolean
  resizeSession: boolean
  disconnect(): void
  addEventListener(type: string, fn: (ev: unknown) => void): void
}

export interface VNCSession {
  disconnect(): void
  /** 连接与断开事件（用于状态展示） */
  onStatus(status: 'connected' | 'closed' | 'error'): void
}

export async function connectVNC(el: HTMLElement, instanceId: number): Promise<VNCSession> {
  // noVNC 打包成独立的懒加载 chunk（§6.5 控制台代码）
  const mod = (await import('@novnc/novnc')) as unknown as { RFB: new (t: HTMLElement, u: string, o?: RFBOptions) => RFBLike }
  const protocol = location.protocol === 'https:' ? 'wss' : 'ws'
  const url = `${protocol}://${location.host}/api/ws/virt/vnc/${instanceId}`
  const rfb = new mod.RFB(el, url, { scaleViewport: true, resizeSession: false, background: '#10162b' })
  const session: VNCSession = {
    onStatus: () => {},
    disconnect: () => {
      try { rfb.disconnect() } catch { /* 已断开 */ }
    }
  }
  rfb.addEventListener('connect', () => session.onStatus('connected'))
  rfb.addEventListener('disconnect', () => session.onStatus('closed'))
  return session
}