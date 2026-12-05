import { Cpu, Database, MemoryStick, Monitor, Smartphone, TrendingUp } from 'lucide-react'
import { AppBindDialog } from '../../components/AppBindDialog'
import { Button, DataTable, PageHeader, Panel, SelectField, StatCard, StatusPill, type DataTableColumn } from '../../components/kit'
import { EChart, lineChartOption, networkChartOption } from '../../components/kit/EChart'
import { themeStore } from '../../app/stores/theme'
import { useStore } from '../../app/stores/react'
import { fmtBytes, fmtDuration, fmtTime } from '../../utils'
import { useDashboardModel, type DiskRow, type ProcessRow } from './useDashboardModel'

const fix = (value?: number) => value == null ? '-' : value.toFixed(1)

export default function DashboardPage() {
  const model = useDashboardModel()
  useStore(themeStore)
  const cpuOption = lineChartOption(model.history, ['CPU %', '内存 %'], ['cpu', 'mem_pct'])
  const netOption = networkChartOption(model.history)
  const diskColumns: DataTableColumn<DiskRow>[] = [
    { key: 'mount', header: '挂载点', width: 110, cell: (row) => row.mount },
    { key: 'usage', header: '用量', width: 150, cell: (row) => <div className="flex items-center gap-2"><div className="h-1.5 min-w-16 flex-1 overflow-hidden rounded-full bg-surface-tertiary"><div className={`h-full rounded-full ${row.used_pct > 90 ? 'bg-danger' : row.used_pct > 75 ? 'bg-warning' : 'bg-accent'}`} style={{ width: `${Math.min(100, Math.round(row.used_pct))}%` }} /></div><span className="font-mono text-xs">{Math.min(100, Math.round(row.used_pct))}%</span></div> },
    { key: 'size', header: '已用 / 总量', width: 150, cell: (row) => <span className="font-mono">{fmtBytes(row.used)} / {fmtBytes(row.total)}</span> }
  ]
  const processColumns: DataTableColumn<ProcessRow>[] = [
    { key: 'pid', header: 'PID', width: 90, cell: (row) => <span className="font-mono">{row.pid}</span> },
    { key: 'name', header: '进程', width: 180, cell: (row) => row.name },
    { key: 'cpu', header: 'CPU%', width: 100, align: 'end', cell: (row) => <span className={`font-mono ${row.cpu > 60 ? 'text-danger' : ''}`}>{row.cpu.toFixed(1)}</span> },
    { key: 'mem', header: '内存%', width: 100, align: 'end', cell: (row) => <span className="font-mono">{row.mem_pct.toFixed(1)}</span> }
  ]
  const monitorOptions = [{ value: 'local', label: '本机（面板所在服务器）' }, ...model.remoteNodes.map((node) => ({ value: String(node.node.id), label: `${node.node.name}${node.online ? '' : '（离线）'}` }))]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader title="仪表盘" description="实时资源指标、运行概览与健康状态" actions={<div className="flex flex-wrap items-center gap-2"><SelectField ariaLabel="监控对象" className="w-[240px]" options={monitorOptions} value={model.nodeSel} onChange={(value) => model.setNodeSel(String(value))} /><Button size="sm" icon={Smartphone} onClick={() => model.setBindDlg(true)}>绑定 APP</Button></div>} />
      <Panel dense>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3"><StatusPill label={model.health.text} tone={model.health.tone} /><span className="text-xs text-muted">{model.remote ? '远程节点 · Agent 每 15 秒上报一次' : '本机（面板所在服务器）· 每 3 秒采样'}{!model.remote && model.host.uptime ? ` · 已运行 ${fmtDuration(model.host.uptime)}` : ''}{model.remote && model.current.time ? ` · 最近上报 ${fmtTime(model.current.time)}` : ''}</span></div>
        </div>
        <div className="mt-3 flex flex-wrap gap-2">
          <StatusPill label={`CPU ${fix(model.current.cpu)}%`} tone={model.pctTone(model.current.cpu)} />
          <StatusPill label={`内存 ${fix(model.current.mem_pct)}%`} tone={model.pctTone(model.current.mem_pct)} />
          <StatusPill label={`负载 ${model.current.load1 != null ? model.current.load1.toFixed(2) : '-'}`} tone={model.loadTone} />
          {!model.remote && model.diskMax != null ? <StatusPill label={`磁盘 ${model.diskMax}%`} tone={model.pctTone(model.diskMax)} /> : null}
        </div>
        {model.remote ? <p className="mt-3 text-xs text-muted">远程节点仅采集基础指标；磁盘与进程请用「节点管理」或终端。</p> : null}
      </Panel>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard title="CPU 使用率" value={model.loaded ? `${fix(model.current.cpu)}%` : '—'} icon={Cpu} tone={(model.current.cpu || 0) > 85 ? 'danger' : 'default'} hint="实时占用 · 阈值 85% 告警" />
        <StatCard title="内存" value={fmtBytes(model.current.mem_used)} icon={MemoryStick} tone={(model.current.mem_pct || 0) > 85 ? 'danger' : 'default'} hint={`共 ${fmtBytes(model.current.mem_total)} · 使用率 ${fix(model.current.mem_pct)}%`} />
        <StatCard title="1 分钟负载" value={model.current.load1 != null ? model.current.load1.toFixed(2) : '-'} icon={TrendingUp} tone={model.loadTone === 'ok' ? 'default' : model.loadTone === 'warn' ? 'warning' : 'danger'} hint={`网络 ↓ ${fmtBytes(model.current.recv)}/s · ↑ ${fmtBytes(model.current.sent)}/s`} />
        <StatCard title="系统环境" value={[model.host.platform, model.host.platform_version].filter(Boolean).join(' ') || '-'} icon={Monitor} hint={model.remote ? `远程节点 · ${model.host.hostname || '-'}` : `${model.host.hostname || '本机'}${model.host.kernel_version ? ` · 内核 ${model.host.kernel_version} (${model.host.kernel_arch})` : ''}`} />
      </div>

      <div className="grid min-w-0 gap-4 xl:grid-cols-2">
        <Panel title="CPU / 内存走势" description="实时曲线 · 百分比" icon={Cpu}><EChart label="CPU 与内存走势" option={cpuOption} /></Panel>
        <Panel title="网络流量" description="下载 / 上传 每秒速率" icon={TrendingUp}><EChart label="网络流量走势" option={netOption} /></Panel>
      </div>

      {!model.remote ? <div className="grid min-w-0 gap-4 xl:grid-cols-2">
        <Panel title="磁盘" description={model.diskDesc} icon={Database} flush><DataTable columns={diskColumns} rows={model.disks} rowKey={(row) => row.mount} emptyTitle="未检测到磁盘信息" ariaLabel="磁盘用量" /></Panel>
        <Panel title="CPU 占用 Top 进程" description="按当前占用排序" icon={Cpu} flush><DataTable columns={processColumns} rows={model.procs} rowKey={(row) => String(row.pid)} emptyTitle="暂无进程数据" ariaLabel="Top 进程" /></Panel>
      </div> : null}

      <AppBindDialog open={model.bindDlg} onOpenChange={model.setBindDlg} />
    </main>
  )
}
