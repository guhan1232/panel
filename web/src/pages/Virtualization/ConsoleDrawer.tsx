// ConsoleDrawer.tsx —— 控制台抽屉：文本控制台（xterm）与 VNC（noVNC 懒加载 chunk，不进首屏）。
// 控制台等同于物理接触机器（§6.7）：入口只对 admin/operator + 非只读凭据开放（后端 RequireExecution）。
import { useEffect, useRef, useState } from 'react'
import { Drawer, Button, StatusPill } from '../../components/kit'
import type { InstItem } from './useVirtualizationModel'
import type { useVirtualizationModel } from './useVirtualizationModel'
import { VirtConsole } from './console'
import { connectVNC, type VNCSession } from './vnc'

// 外层：实例或模式变化时以 key 强制重建内部组件（xterm/RFB 会话不跨实例复用）。
export function ConsoleDrawer({ model }: { model: ReturnType<typeof useVirtualizationModel> }) {
  const inst = model.consoleInst
  if (!inst) return null
  return <ConsoleDrawerInner key={`${inst.id}-${model.consoleMode}`} inst={inst} mode={model.consoleMode} model={model} />
}

function ConsoleDrawerInner({ inst, mode, model }: {
  inst: InstItem
  mode: 'text' | 'vnc'
  model: ReturnType<typeof useVirtualizationModel>
}) {
  const [dark, setDark] = useState(true)
  const [connStatus, setConnStatus] = useState<'connecting' | 'connected' | 'closed'>('connecting')
  const [vncStatus, setVncStatus] = useState<'connecting' | 'connected' | 'closed' | 'error'>('connecting')
  const termHostRef = useRef<HTMLDivElement | null>(null)
  const vncHostRef = useRef<HTMLDivElement | null>(null)
  const sessionRef = useRef<VirtConsole | null>(null)
  const vncRef = useRef<VNCSession | null>(null)

  // 文本控制台生命周期（dark 切换时重开：xterm 主题不可变）
  useEffect(() => {
    if (mode !== 'text') return
    const timer = window.setTimeout(() => {
      setConnStatus('connecting')
      const c = new VirtConsole(dark)
      c.onStatus = (status) => setConnStatus(status as 'connecting' | 'connected' | 'closed')
      sessionRef.current = c
      if (termHostRef.current) c.mount(termHostRef.current)
      c.connect(inst.id)
    }, 0)
    return () => {
      window.clearTimeout(timer)
      sessionRef.current?.destroy()
      sessionRef.current = null
    }
  }, [inst.id, mode, dark])

  // VNC 生命周期（noVNC 懒加载）
  useEffect(() => {
    if (mode !== 'vnc') return
    let canceled = false
    const timer = window.setTimeout(() => {
      setVncStatus('connecting')
      const host = vncHostRef.current
      if (!host) return
      void connectVNC(host, inst.id).then((session) => {
        if (canceled) {
          session.disconnect()
          return
        }
        session.onStatus = (status) => setVncStatus(status === 'connected' ? 'connected' : status === 'error' ? 'error' : 'closed')
        vncRef.current = session
      }).catch(() => setVncStatus('error'))
    }, 0)
    return () => {
      canceled = true
      window.clearTimeout(timer)
      vncRef.current?.disconnect()
      vncRef.current = null
    }
  }, [inst.id, mode])

  const isVM = inst.engine === 'kvm' || (inst.engine === 'incus' && inst.type === 'vm')
  return (
    <Drawer
      open
      title={`控制台 · ${inst.name}`}
      width={860}
      onOpenChange={(open) => { if (!open) model.closeConsole() }}
    >
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          {mode === 'text' ? <StatusPill label={connStatus === 'connected' ? '已连接' : connStatus === 'connecting' ? '连接中' : '已断开'} tone={connStatus === 'connected' ? 'ok' : connStatus === 'connecting' ? 'info' : 'danger'} /> : null}
          {mode === 'vnc' ? <StatusPill label={vncStatus === 'connected' ? '已连接' : vncStatus === 'connecting' ? '连接中' : vncStatus === 'error' ? '连接失败' : '已断开'} tone={vncStatus === 'connected' ? 'ok' : vncStatus === 'connecting' ? 'info' : 'danger'} /> : null}
          <span className="text-xs text-muted">
            {mode === 'text' ? '会话有日志留痕；等同于物理接触机器，请谨慎操作' : '画面为像素流，不记录输入；VNC 仅监听本机，访问受面板会话控制'}
          </span>
          {inst.engine === 'kvm' ? (
            <div className="ml-auto flex gap-1">
              <Button size="sm" type={mode === 'text' ? 'primary' : 'text'} onClick={() => model.openConsole(inst, 'text')}>串口</Button>
              <Button size="sm" type={mode === 'vnc' ? 'primary' : 'text'} disabled={inst.status !== 'running'} onClick={() => model.openConsole(inst, 'vnc')}>VNC</Button>
              {mode === 'text' ? <Button size="sm" type="text" onClick={() => setDark(!dark)}>{dark ? '亮色' : '暗色'}</Button> : null}
            </div>
          ) : null}
        </div>
        {mode === 'text' ? (
          <div className="overflow-hidden rounded-xl border border-[var(--hr-border)] bg-black">
            <div ref={termHostRef} className="h-[520px] w-full" />
          </div>
        ) : null}
        {mode === 'vnc' ? (
          <div className="overflow-hidden rounded-xl border border-[var(--hr-border)] bg-black">
            <div ref={vncHostRef} className="h-[520px] w-full" />
          </div>
        ) : null}
        {mode === 'vnc' && vncStatus !== 'connected' ? (
          <p className="text-xs text-muted">
            {vncStatus === 'connecting' ? '正在连接本机 VNC 端口…' : '连接失败：确认虚拟机处于运行状态（virsh vncdisplay 需要运行中实例）'}
          </p>
        ) : null}
        {mode === 'text' && connStatus === 'closed' ? (
          <p className="text-xs text-muted">会话已结束；实例停止时控制台自动断开，重新打开即可恢复。</p>
        ) : null}
        {!isVM ? <p className="text-xs text-muted">容器文本控制台可直接进入系统；KVM 虚拟机的串口控制台需要系统内 getty 监听 ttyS0（云镜像的 cloud-init 默认已配置）。</p> : null}
      </div>
    </Drawer>
  )
}