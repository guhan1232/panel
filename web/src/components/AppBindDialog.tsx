import { useEffect, useRef, useState } from 'react'
import { QRCodeSVG } from 'qrcode.react'
import { RefreshCw } from 'lucide-react'
import api from '../api'
import { confirmBox, toast } from '../feedback'
import { Alert, Button, CodeBlock, Descriptions, Dialog, StatusPill } from './kit'

interface BindStatus { enabled?: boolean; bound?: boolean; device_name?: string; bound_at?: string }
interface BindInfo { host: string; entrance: string }

export function AppBindDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const [status, setStatus] = useState<BindStatus>({ enabled: false, bound: false })
  const [bindInfo, setBindInfo] = useState<BindInfo | null>(null)
  const [keyFull, setKeyFull] = useState('')
  const [rebinding, setRebinding] = useState(false)
  const [revealed, setRevealed] = useState(false)
  const [busy, setBusy] = useState(false)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])

  const load = async () => {
    try { const data = await api.get('/auth/bind/status') as BindStatus; if (mounted.current) setStatus(data) } catch { /* 保持当前状态 */ }
  }
  const loadBindInfo = async () => {
    try { const data = await api.get('/auth/app-bind') as BindInfo; if (mounted.current) setBindInfo(data) } catch { /* 保持当前状态 */ }
  }

  useEffect(() => {
    if (!open) return
    const startTimer = window.setTimeout(() => {
      void load()
      void loadBindInfo()
    }, 0)
    let stopped = false
    const timer = window.setInterval(() => {
      void api.get('/auth/bind/status').then((data) => {
        if (stopped || !mounted.current) return
        setStatus(data as BindStatus)
        if ((data as BindStatus).bound) {
          stopped = true
          window.clearInterval(timer)
          setRebinding(false)
        }
      }).catch(() => {})
    }, 2000)
    return () => { stopped = true; window.clearInterval(timer); window.clearTimeout(startTimer) }
    // WEB-05：轮询按绑定流程代次重启——rebinding 切换时旧 interval 被清理重建，
    // 同一次打开中「已绑定 → 重新绑定」能重新开始感知 bound。
  }, [open, rebinding])

  const qrText = bindInfo && keyFull ? `hanyuxin://bind?v=1&host=${encodeURIComponent(bindInfo.host)}&entrance=${encodeURIComponent(bindInfo.entrance)}&key=${keyFull}&name=${encodeURIComponent(bindInfo.host)}` : ''
  const phase = !status.enabled ? 'idle' : status.bound ? rebinding ? 'rebind' : 'bound' : 'pending'
  const phaseLabel = ({ idle: '未生成密钥', pending: '等待扫码绑定', rebind: '等待重新绑定', bound: '已绑定' } as Record<string, string>)[phase]
  const phaseTone = phase === 'bound' ? 'ok' : phase === 'idle' ? 'neutral' : 'warn'
  const copyBind = async () => {
    if (!qrText) return
    try { await navigator.clipboard.writeText(qrText); toast.success('已复制绑定信息，在 Windows 客户端「添加面板 → 导入」中粘贴即可') } catch { toast.error('复制失败，请改用「显示」绑定密钥手动录入') }
  }
  const generate = async () => {
    setBusy(true)
    try {
      const data = await api.post('/auth/bind/generate') as { key: string }
      setKeyFull(data.key)
      setRevealed(true)
      await load()
      await loadBindInfo()
    } finally { if (mounted.current) setBusy(false) }
  }
  const startRebind = async () => { setRebinding(true); await generate() }
  const unbind = async () => {
    setBusy(true)
    try {
      await api.post('/auth/bind/unbind')
      setKeyFull('')
      setRevealed(false)
      await load()
    } finally { if (mounted.current) setBusy(false) }
  }
  const confirmUnbind = async () => {
    try { await confirmBox({ title: '取消绑定', content: '将解绑当前设备并吊销其会话，确定？', okText: '解绑', cancelText: '取消', danger: true }) } catch { return }
    await unbind()
  }
  const keyMask = keyFull ? `${keyFull.slice(0, 8)}••••••••` : '—'

  return <Dialog open={open} title="绑定 APP" width={460} showFooter={false} onOpenChange={onOpenChange}>
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-between"><StatusPill label={phaseLabel} tone={phaseTone} /><Button size="sm" icon={RefreshCw} loading={busy} onClick={() => void load()}>刷新状态</Button></div>
      {!status.enabled ? <><Alert tone="neutral">生成绑定密钥后，用 APP 扫码或手动输入即可绑定（免账号密码，直接登录）。</Alert><Button type="primary" loading={busy} onClick={() => void generate()}>生成绑定密钥</Button></> : null}
      {status.enabled && status.bound && rebinding ? <>
        <div className="grid min-h-56 place-items-center self-center rounded-lg border border-separator bg-white p-3">{qrText ? <QRCodeSVG value={qrText} size={200} level="M" /> : <RefreshCw className="size-6 animate-spin text-muted" />}</div>
        <Alert tone="warn">已生成新密钥并吊销旧设备会话——用 APP 重新扫码即绑定到新设备。</Alert>
        <div className="flex justify-end"><Button size="sm" type="primary" disabled={!qrText} onClick={() => void copyBind()}>复制绑定信息</Button></div>
        {keyFull ? <CodeBlock code={keyFull} /> : null}
      </> : null}
      {status.enabled && !(status.bound && rebinding) ? <>
        <div className="grid min-h-56 place-items-center self-center rounded-lg border border-separator bg-white p-3">{qrText ? <QRCodeSVG value={qrText} size={200} level="M" /> : <RefreshCw className="size-6 animate-spin text-muted" />}</div>
        {!status.bound ? <>
          <p className="text-xs leading-6 text-muted">手机 APP：打开寒语馨面板 APP → 扫一扫，自动绑定并登录。密钥长期有效，绑定后此码不再变化。</p>
          <div className="flex flex-col items-start gap-2 border-t border-dashed border-separator pt-3"><p className="text-xs text-muted"><b>Windows 桌面客户端：</b>打开客户端 → 添加面板 →「导入」，粘贴下方内容自动填地址与安全入口。</p><Button size="sm" type="primary" disabled={!qrText} onClick={() => void copyBind()}>复制绑定信息</Button></div>
          {/* WEB-05：刷新后 keyFull 为空（密钥仅生成时展示一次）——待绑定态提供重新生成入口 */}
          {!keyFull ? <Button size="sm" loading={busy} onClick={async () => {
            try { await confirmBox({ title: '重新生成绑定密钥', content: '旧密钥将作废，已绑定设备（如有）的会话会被吊销，确定？', okText: '重新生成' }) } catch { return }
            await generate()
          }}>重新生成绑定密钥</Button> : null}
        </> : <>
          <Alert tone="ok" title="绑定成功">APP 已绑定本面板，打开 APP 即可免密使用</Alert>
          <Descriptions items={[{ label: '已绑定设备', value: status.device_name || 'APP' }, { label: '绑定时间', value: status.bound_at || '—' }]} />
          <div className="flex justify-end gap-2"><Button type="danger" loading={busy} onClick={() => void confirmUnbind()}>取消绑定</Button><Button loading={busy} onClick={() => void startRebind()}>重新绑定设备</Button></div>
          <p className="text-xs text-muted">重新绑定会生成新密钥并吊销旧设备会话，用 APP 重新扫码即可切换到新设备。</p>
        </>}
        <div className="flex flex-col gap-2 border-t border-separator pt-3">
          <div className="flex items-center justify-between"><span className="text-xs text-muted">绑定密钥</span><div className="flex items-center gap-2"><code className="font-mono text-xs">{keyMask}</code><Button type="text" size="sm" onClick={() => setRevealed((value) => !value)}>{revealed ? '隐藏' : '显示'}</Button></div></div>
          {revealed && keyFull ? <CodeBlock code={keyFull} /> : null}
        </div>
      </> : null}
    </div>
  </Dialog>
}
