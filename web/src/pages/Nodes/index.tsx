import { useRef } from 'react'
import { ChevronDown, Cpu, RefreshCw, Server, Share2, TrendingUp, Upload } from 'lucide-react'
import { Alert, Button, CodeBlock, DataTable, Dialog, Drawer, DropdownMenu, FormField, Input, LoadingMask, NumberField, Panel, PasswordInput, RadioGroup, StatusPill, TextAreaField, type DataTableColumn } from '../../components/kit'
import { EChart, lineChartOption, networkChartOption } from '../../components/kit/EChart'
import { themeStore } from '../../app/stores/theme'
import { FilePick } from '../Setting/FilePick'
import { useStore } from '../../app/stores/react'
import { fmtBytes, fmtTime } from '../../utils'
import { NodeTerminal } from './NodeTerminal'
import { useNodesModel, type NodeRow, type RemoteFile } from './useNodesModel'

export default function NodesPage() {
  const model = useNodesModel()
  useStore(themeStore)
  const uploadInput = useRef<HTMLInputElement>(null)
  const cpuOption = lineChartOption(
    model.metricHistory.map(([time, row]) => [time, { cpu: model.mRange === 'month' ? row.avg_cpu : row.cpu, mem_pct: model.mRange === 'month' ? row.avg_mem : row.mem_pct }]),
    ['CPU %', '内存 %'], ['cpu', 'mem_pct']
  )
  const netOption = networkChartOption(model.metricHistory)
  const columns: DataTableColumn<NodeRow>[] = [
    { key: 'name', header: '节点', width: 130, cell: (row) => <b>{row.node.name}</b> },
    { key: 'hostname', header: '主机', width: 140, cell: (row) => <span className="font-mono">{row.node.hostname}</span> },
    { key: 'system', header: '系统 / 架构', width: 160, cell: (row) => `${row.node.os} / ${row.node.arch}` },
    { key: 'ip', header: 'IP', width: 140, cell: (row) => <span className="font-mono">{row.node.ip}</span> },
    { key: 'status', header: '状态', width: 100, cell: (row) => <StatusPill label={row.online ? '在线' : '离线'} tone={row.online ? 'ok' : 'neutral'} /> },
    { key: 'seen', header: '最近心跳', width: 180, cell: (row) => <span className="font-mono text-muted">{fmtTime(row.node.last_seen)}</span> },
    { key: 'version', header: 'Agent', width: 90, cell: (row) => <span className="font-mono">{row.node.version}</span> },
    { key: 'actions', header: '操作', width: 230, align: 'end', cell: (row) => <div className="flex items-center justify-end gap-1">
      <Button type="text" size="sm" onClick={() => model.openMetrics(row)}>指标</Button>
      <DropdownMenu trigger={<>远程<ChevronDown className="size-3" /></>} triggerDisabled={!row.online || model.auth.role === 'viewer'} items={[{ id: 'exec', label: '命令' }, { id: 'files', label: '文件' }, { id: 'term', label: '终端' }]} onAction={(action) => {
        if (action === 'exec') model.openExec(row)
        else if (action === 'files') model.openFiles(row)
        else model.openNodeTerm(row)
      }} />
      {model.auth.role === 'admin' ? <Button type="danger-ghost" size="sm" onClick={() => void model.del(row)}>删除</Button> : null}
    </div> }
  ]
  const fileColumns: DataTableColumn<RemoteFile>[] = [
    { key: 'name', header: '名称', width: 240, cell: (row) => row.is_dir ? <button type="button" className="font-mono text-accent hover:underline" onClick={() => model.enterDir(row)}>{row.name}/</button> : <span className="font-mono">{row.name}</span> },
    { key: 'size', header: '大小', width: 110, align: 'end', cell: (row) => <span className="font-mono">{row.is_dir ? '-' : fmtBytes(row.size)}</span> },
    { key: 'mode', header: '权限', width: 120, cell: (row) => <span className="font-mono">{row.mode}</span> },
    { key: 'time', header: '修改时间', width: 170, cell: (row) => <span className="font-mono text-muted">{row.mod_time}</span> },
    { key: 'actions', header: '操作', width: 150, align: 'end', cell: (row) => <div className="flex justify-end gap-1">{!row.is_dir ? <Button type="text" size="sm" onClick={() => void model.downloadFile(row)}>下载</Button> : null}<Button type="danger-ghost" size="sm" onClick={() => void model.deleteFile(row)}>删除</Button></div> }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <Panel title="Agent 接入" description="通过 WebSocket 反连，被控端无需开放端口" icon={Share2} actions={<div className="flex flex-wrap gap-2">
        <Button size="sm" onClick={() => void model.copyCmd()}>复制</Button>
        {model.auth.role === 'admin' ? <DropdownMenu trigger={<>更多<ChevronDown className="size-3" /></>} items={[{ id: 'token', label: '重置 Token', variant: 'danger' }]} onAction={() => void model.regenToken()} /> : null}
        {model.auth.role === 'admin' ? <Button size="sm" type="primary" onClick={model.openSSH}>SSH 自动安装</Button> : null}
        <Button size="sm" icon={RefreshCw} onClick={() => void model.load()}>刷新</Button>
      </div>}>
        <Input aria-label="Agent 接入命令" readOnly value={model.agentCmd} onChange={() => {}} className="font-mono" />
        <Alert tone="neutral">在目标服务器下载对应架构的 hanyuxin-agent 并运行（需面板防火墙放行面板端口）；接入后每 15 秒上报一次指标，断线自动重连。admin 可用「SSH 自动安装」免手动部署。</Alert>
      </Panel>

      <Panel title="节点列表" description={`共 ${model.nodes.length} 个节点 · ${model.onlineCount} 在线 · 在线状态依据最近心跳判定`} icon={Server} flush actions={<Button size="sm" icon={RefreshCw} onClick={() => void model.load()}>刷新</Button>}>
        <DataTable columns={columns} rows={model.nodes} rowKey={(row) => String(row.node.id)} loading={model.loading} emptyTitle="还没有接入节点" emptyDescription="复制上方接入命令，在目标服务器启动 Agent 后即可在此看到节点。" ariaLabel="节点列表" />
      </Panel>

      <Drawer open={model.mDlg} title={`节点指标 - ${model.mNode?.node.name || ''}`} width={900} onOpenChange={model.closeMetrics}>
        <div className="flex flex-wrap items-center gap-3">
          <RadioGroup label="指标范围" button value={model.mRange} onChange={(value) => model.changeRange(value as 'hour' | 'month')} options={[{ label: '近 1 小时', value: 'hour' }, { label: '近 30 天', value: 'month' }]} />
          <Button size="sm" icon={RefreshCw} onClick={() => void model.loadMetrics()}>刷新</Button>
          <span className="text-xs text-muted">{model.mRange === 'hour' ? '近 1 小时（15s 采样，保留 3 天）' : '近 30 天（小时聚合，长期保留）'}</span>
        </div>
        <Panel title="CPU / 内存" icon={Cpu} dense><LoadingMask active={model.metricLoading} /><EChart label="节点 CPU 与内存走势" option={cpuOption} height={300} /></Panel>
        {model.mRange === 'hour' ? <Panel title="网络流量" icon={TrendingUp} dense><EChart label="节点网络流量走势" option={netOption} height={240} /></Panel> : null}
      </Drawer>

      <Drawer open={model.fDlg} title={`节点文件 - ${model.fNode?.name || ''}`} width={900} onOpenChange={model.setFDlg}>
        <div className="flex flex-wrap items-center gap-2">
          <Input value={model.fPath} onChange={model.setFPath} className="min-w-48 flex-1 font-mono" placeholder="绝对路径，如 /root" onKeyDown={(event) => { if (event.key === 'Enter') void model.loadFiles() }} />
          <Button size="sm" onClick={() => void model.loadFiles()}>前往</Button>
          <Button size="sm" onClick={model.fUp}>上级</Button>
          <input ref={uploadInput} type="file" className="hidden" onChange={(event) => { const file = event.target.files?.[0]; if (file) void model.uploadFile(file); event.target.value = '' }} />
          <Button size="sm" type="primary" onClick={() => uploadInput.current?.click()}>上传到当前目录</Button>
        </div>
        <Panel flush><DataTable columns={fileColumns} rows={model.files} rowKey={(row) => row.name} loading={model.fLoading} emptyTitle="空目录" ariaLabel="远程文件" /></Panel>
        <Alert tone="warn">远程文件操作经 Agent 通道执行并审计；删除为递归删除，请谨慎。</Alert>
      </Drawer>

      <Drawer open={model.tDlg} title={`节点终端 - ${model.tNode?.name || ''}`} width={900} onOpenChange={model.setTDlg}>{model.tDlg && model.tNode ? <NodeTerminal node={model.tNode} /> : null}</Drawer>

      <Dialog open={model.eDlg} title={`远程命令 - ${model.eNode?.node.name || ''}`} width={680} okText="执行" cancelText="关闭" confirmLoading={model.eRunning} onOpenChange={model.setEDlg} onOk={() => void model.runExec()}>
        <TextAreaField value={model.eScript} onChange={model.setEScript} rows={6} className="font-mono" placeholder="bash 命令，如：df -h" />
        <Alert tone="warn">超时 {model.eTimeout}s；命令经审计记录，请确认执行内容。</Alert>
        {model.eResult ? <CodeBlock code={model.eResult} /> : null}
      </Dialog>

      <Drawer open={model.sDlg} title="SSH 自动安装 Agent" width={680} busy={model.sRunning} onOpenChange={model.setSDlg} footer={<><Button type="text" disabled={model.sRunning} onClick={() => model.setSDlg(false)}>取消</Button><Button type="primary" loading={model.sRunning} onClick={() => void model.runSSHInstall()}>安装并接入</Button></>}>
        <Panel title="连接信息" dense>
          <FormField label="目标主机"><Input value={model.sshForm.host} onChange={(value) => model.updateSSH('host', value)} placeholder="IP 或主机名" /></FormField>
          <FormField label="SSH 端口"><NumberField className="w-44" value={model.sshForm.port} min={1} max={65535} onChange={(value) => model.updateSSH('port', value)} /></FormField>
          <FormField label="用户名"><Input value={model.sshForm.user} onChange={(value) => model.updateSSH('user', value)} placeholder="root" /></FormField>
        </Panel>
        <Panel title="认证" dense>
          <FormField label="认证方式"><RadioGroup label="认证方式" button value={model.sshForm.auth_type} onChange={(value) => model.updateSSH('auth_type', value)} options={[{ label: '密码', value: 'password' }, { label: '私钥', value: 'key' }]} /></FormField>
          {model.sshForm.auth_type === 'password' ? <FormField label="密码"><PasswordInput value={model.sshForm.password} onChange={(value) => model.updateSSH('password', value)} placeholder="SSH 登录密码" /></FormField> : <>
            <FormField label="私钥" help="支持从本地选择私钥文件、粘贴 PEM 私钥、私钥链接（http(s):// 直链）或面板机路径（如 ~/.ssh/id_rsa），接入时自动获取。">
              <FilePick size="sm" icon={Upload} ariaLabel="选择本地私钥文件" onSelect={model.pickKeyFile}>选择私钥文件…</FilePick>
              <TextAreaField value={model.sshForm.private_key} onChange={(value) => model.updateSSH('private_key', value)} rows={5} className="mt-2 font-mono" placeholder="粘贴 PEM，或填私钥链接 / 面板机路径" />
            </FormField>
            <FormField label="私钥口令"><PasswordInput value={model.sshForm.passphrase} onChange={(value) => model.updateSSH('passphrase', value)} placeholder="无口令留空" /></FormField>
          </>}
        </Panel>
        <Panel title="节点信息" dense>
          <FormField label="节点名"><Input value={model.sshForm.name} onChange={(value) => model.updateSSH('name', value)} placeholder="留空默认取目标机主机名" /></FormField>
          <FormField label="面板地址"><Input value={model.sshForm.server} onChange={(value) => model.updateSSH('server', value)} placeholder="ws://IP:端口（目标机需可达）" /></FormField>
        </Panel>
        <Alert tone="neutral">流程：探测架构 → 推送 Agent → 注册 systemd 服务 → 自动上线。SSH 凭据仅本次使用，不保存。</Alert>
      </Drawer>
    </main>
  )
}
