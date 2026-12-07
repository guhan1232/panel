import { useEffect, useRef } from 'react'
import { ArrowDown, ArrowUp, Link2, Monitor, Plus, Server, Settings, Upload, X } from 'lucide-react'
import { FilePick } from '../Setting/FilePick'
import { Alert, Button, DataTable, Dialog, Drawer, EmptyState, FormField, Input, NumberField, PageHeader, Panel, PasswordInput, RadioGroup, SelectField, StatusPill, TextAreaField, type DataTableColumn } from '../../components/kit'
import type { HostInfo, TermTab } from './term-session'
import { useTerminalModel, type HostForm } from './useTerminalModel'

type HostRow = HostInfo & { __local?: boolean }

export default function TerminalPage() {
  const model = useTerminalModel()
  useEffect(() => {
    const frame = requestAnimationFrame(() => model.sessions.current.get(model.activeId)?.fitNow())
    return () => cancelAnimationFrame(frame)
  }, [model.fullscreen, model.activeId, model.sessions])

  const hostColumns: DataTableColumn<HostRow>[] = [
    { key: 'host', header: '主机', width: 320, cell: (row) => <div className="flex min-w-0 flex-col gap-1.5"><button type="button" className="text-left font-semibold text-foreground hover:text-accent" onClick={() => row.__local ? model.openLocal() : model.openHost(row)}>{row.name || row.host}</button>{row.__local ? <span className="truncate text-xs text-muted">面板所在服务器 · 本地 PTY，无需 SSH 凭据</span> : <span className="truncate font-mono text-xs text-muted">{row.username}@{row.host}:{row.port}</span>}</div> },
    { key: 'auth', header: '认证', width: 130, cell: (row) => <StatusPill label={row.__local ? '本地 Shell' : row.auth_type === 'key' ? '私钥' : '密码'} tone={row.__local ? 'ok' : 'info'} /> },
    { key: 'sort', header: '排序', width: 96, cell: (row) => row.__local ? <span className="text-muted">—</span> : <div className="flex gap-1"><Button size="sm" type="ghost" icon={ArrowUp} ariaLabel="上移" disabled={model.hosts.findIndex((host) => host.id === row.id) <= 0} onClick={() => void model.moveHost(model.hosts.findIndex((host) => host.id === row.id), -1)} /><Button size="sm" type="ghost" icon={ArrowDown} ariaLabel="下移" disabled={model.hosts.findIndex((host) => host.id === row.id) >= model.hosts.length - 1} onClick={() => void model.moveHost(model.hosts.findIndex((host) => host.id === row.id), 1)} /></div> },
    { key: 'actions', header: '操作', width: 200, align: 'end', cell: (row) => <div className="flex justify-end gap-1"><Button type="text" size="sm" onClick={() => row.__local ? model.openLocal() : model.openHost(row)}>连接</Button>{!row.__local ? <><Button type="text" size="sm" onClick={() => model.openEdit(row)}>编辑</Button><Button type="danger-ghost" size="sm" onClick={() => void model.removeHost(row)}>删除</Button></> : null}</div> }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader title="Web 终端" description="多标签同时管理多台服务器；会话经登录态鉴权，全部操作审计。" actions={<div className="flex gap-2"><Button size="sm" icon={Link2} onClick={model.openQuick}>快速连接</Button><Button size="sm" type="primary" icon={Plus} onClick={model.openAdd}>新增主机</Button></div>} />
      <Panel title="SSH 主机" description={model.hostDesc} icon={Server}>
        <DataTable columns={hostColumns} rows={model.hostRows} rowKey={(row) => String(row.id)} emptyTitle="本机 Shell" ariaLabel="SSH 主机" />
        {!model.hosts.length ? <p className="text-xs text-muted">还没有收藏主机：点「新增主机」收藏常用 SSH；「快速连接」可不保存临时使用；本机 Shell 始终可用。</p> : null}
      </Panel>

      <Panel title="终端会话" description={model.sessionDesc} icon={Monitor} actions={<div className="flex flex-wrap items-center gap-2">
        <SelectField ariaLabel="终端配色" className="w-28" options={model.themeOptions} value={model.themeName} onChange={(value) => model.applyTheme(String(value))} />
        <Button size="sm" title="Ctrl+Shift+C" onClick={model.copySelection}>复制</Button>
        <Button size="sm" title="Ctrl+Shift+V / 右键" onClick={() => void model.pasteClipboard()}>粘贴</Button>
        <Button size="sm" title="Ctrl+Shift+K" onClick={model.clearTerminal}>清屏</Button>
        <Button size="sm" ariaLabel="减小字号" onClick={() => model.changeFont(-1)}>A-</Button>
        <span className="font-mono text-xs text-muted">{model.fontSize}px</span>
        <Button size="sm" ariaLabel="增大字号" onClick={() => model.changeFont(1)}>A+</Button>
        <Button size="sm" title="Ctrl+Shift+F" onClick={() => model.setFullscreen((current) => !current)}>{model.fullscreen ? '退出全屏' : '全屏'}</Button>
      </div>}>
        <div className="flex gap-1 overflow-x-auto border-b border-separator pb-2" role="tablist">
          {model.tabs.map((tab) => <div key={tab.id} role="tab" tabIndex={0} aria-selected={tab.id === model.activeId} onClick={() => model.activate(tab.id)} onKeyDown={(event) => { if (event.key === 'Enter') model.activate(tab.id) }} className={`flex shrink-0 cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm ${tab.id === model.activeId ? 'border-accent bg-accent-soft text-foreground' : 'border-separator text-muted hover:bg-surface-secondary'}`}>
            <span className={`size-2 rounded-full ${tab.status === 'connected' ? 'bg-success' : tab.status === 'connecting' ? 'bg-warning' : 'bg-muted'}`} />
            <span>{tab.title}</span>
            <button type="button" aria-label={`关闭 ${tab.title}`} className="rounded p-0.5 hover:bg-surface-tertiary" onClick={(event) => { event.stopPropagation(); model.closeTab(tab.id) }}><X className="size-3" /></button>
          </div>)}
          {!model.tabs.length ? <span className="px-2 py-2 text-xs text-muted">没有打开的终端</span> : null}
        </div>
        <div className="relative min-h-[300px] overflow-hidden rounded-lg border border-separator" style={{ height: model.termHeight, background: model.paneBg }}>
          {model.tabs.map((tab) => <TerminalPane key={tab.id} session={model.sessions.current.get(tab.id)} active={tab.id === model.activeId} background={model.paneBg} />)}
          {!model.tabs.length ? <div className="absolute inset-0 flex flex-col justify-center bg-surface px-4"><EmptyState title="没有打开的终端" description="从上方主机列表点「连接」，或使用「快速连接」临时连接；本机 Shell 始终可用。" /></div> : null}
        </div>
        <div className="flex gap-2 overflow-x-auto pb-1">
          {model.keyItems.map((key) => <Button key={key.label} size="sm" className="min-w-14 font-mono" title={key.title} onClick={() => model.sendKey(key)}>{key.label}</Button>)}
          <Button size="sm" className="min-w-14" icon={Settings} ariaLabel="自定义快捷键条" title="自定义快捷键条" onClick={model.openKeys} />
        </div>
        <p className="text-xs text-muted">选中自动复制 · 右键复制/粘贴 · Ctrl+Shift+C/V 复制粘贴 · Ctrl+Shift+F 全屏 · Ctrl+Shift+K 清屏 · 空闲 10 分钟提醒、15 分钟自动断开</p>
      </Panel>

      <Drawer open={model.dlgOpen} title={model.dlgTitle} width={680} onOpenChange={model.setDlgOpen} footer={<><Button type="text" onClick={() => model.setDlgOpen(false)}>取消</Button><Button type="primary" onClick={() => void model.dlgOk()}>{model.dlg.mode === 'quick' ? '连接' : '保存'}</Button></>}>
        <Panel title="连接信息" dense>
          <FormField label="类型"><RadioGroup label="连接类型" value={model.dlg.mode} onChange={(value) => model.updateDlg('mode', value as HostForm['mode'])} options={[{ value: 'quick', label: '临时连接（不保存）' }, { value: 'new', label: '保存为收藏' }, ...(model.dlg.mode === 'edit' ? [{ value: 'edit', label: '编辑收藏' }] : [])]} /></FormField>
          {model.dlg.mode !== 'quick' ? <FormField label="备注名"><Input value={model.dlg.name} onChange={(value) => model.updateDlg('name', value)} placeholder="如：生产 Web" /></FormField> : null}
          <FormField label="主机" required><Input value={model.dlg.host} onChange={(value) => model.updateDlg('host', value)} placeholder="IP 或域名" /></FormField>
          <FormField label="端口"><NumberField className="w-44" value={model.dlg.port} min={1} max={65535} onChange={(value) => model.updateDlg('port', value)} /></FormField>
          <FormField label="用户名" required><Input value={model.dlg.username} onChange={(value) => model.updateDlg('username', value)} placeholder="root" /></FormField>
        </Panel>
        <Panel title="认证" dense>
          <FormField label="认证方式"><RadioGroup label="认证方式" value={model.dlg.authType} onChange={(value) => model.updateDlg('authType', value as HostForm['authType'])} options={[{ value: 'password', label: '密码' }, { value: 'key', label: '私钥' }]} /></FormField>
          {model.dlg.authType === 'password' ? <FormField label="密码"><PasswordInput value={model.dlg.password} onChange={(value) => model.updateDlg('password', value)} placeholder={model.dlg.mode === 'edit' ? '留空表示不修改' : ''} /></FormField> : <>
            <FormField label="私钥" help="支持从本地选择私钥文件、粘贴 PEM 私钥、私钥链接（http(s):// 直链）或面板机路径（如 ~/.ssh/id_rsa），保存或连接时自动获取。">
              <FilePick size="sm" icon={Upload} ariaLabel="选择本地私钥文件" onSelect={model.pickKeyFile}>选择私钥文件…</FilePick>
              <TextAreaField value={model.dlg.privateKey} onChange={(value) => model.updateDlg('privateKey', value)} rows={4} className="mt-2 font-mono" placeholder="粘贴 PEM，或填私钥链接 / 面板机路径" />
            </FormField>
            <FormField label="私钥口令（可选）"><PasswordInput value={model.dlg.passphrase} onChange={(value) => model.updateDlg('passphrase', value)} /></FormField>
          </>}
          {model.dlg.mode === 'quick' ? <Alert tone="warn" title="临时连接">临时连接的凭据只在本次会话内存中使用，不落库、不保存。</Alert> : null}
        </Panel>
      </Drawer>

      <Dialog open={model.keysOpen} title="自定义快捷键条" okText="保存" onOpenChange={model.setKeysOpen} onOk={model.saveKeys}>
        <p className="text-sm text-muted">每行一个按钮，格式 <code className="font-mono">显示文本:发送内容</code>，支持 \t \e（Esc）等转义；留空发送内容则只显示不可发。</p>
        <TextAreaField value={model.keysDraft} onChange={model.setKeysDraft} rows={8} className="font-mono" />
      </Dialog>
    </main>
  )
}

function TerminalPane({ session, active, background }: { session?: TermTab; active: boolean; background: string }) {
  const element = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!session || !element.current) return
    let mounted = false
    const timer = window.setTimeout(() => {
      if (!element.current) return
      session.mount(element.current)
      mounted = session.mounted
      session.connect(session.pendingCred)
    }, 0)
    return () => { window.clearTimeout(timer); if (mounted) session.destroy() }
  }, [session])
  return <div ref={element} className="h-full w-full p-2" style={{ display: active ? 'block' : 'none', background }} />
}
