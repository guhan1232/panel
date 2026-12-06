// noVNC 的模块声明（@novnc/novnc 未随包发布 TS 类型）
declare module '@novnc/novnc' {
  export interface RFBOptions {
    scaleViewport?: boolean
    resizeSession?: boolean
    shared?: boolean
    credentials?: { password?: string }
    background?: string
  }
  export interface RFB {
    scaleViewport: boolean
    resizeSession: boolean
    focus(options?: { preventScroll?: boolean }): void
    blur(): void
    sendCredentials(cred: { password?: string }): void
    sendCtrlAltDel(): void
    disconnect(): void
    addEventListener(type: string, fn: (ev: unknown) => void): void
    removeEventListener(type: string, fn: (ev: unknown) => void): void
  }
  export class RFB {
    constructor(target: HTMLElement, urlOrChannel: string | WebSocket, options?: RFBOptions)
  }
}