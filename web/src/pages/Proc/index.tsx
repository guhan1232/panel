import { Switch } from '@heroui/react/switch'
import { ChevronDown, RefreshCw } from '../../app/icons'
import { Button, DataTable, DropdownMenu, PageHeader, Segmented, StatusPill, type DataTableColumn } from '../../components/kit'
import { svcTone, useProcModel, type ProcessRow, type ServiceRow } from './useProcModel'

const tabs = [
  { label: '进程', value: 'procs' as const },
  { label: 'systemd 服务', value: 'services' as const }
]
const sorts = [
  { label: '按 CPU', value: 'cpu' as const },
  { label: '按内存', value: 'mem' as const }
]

export default function ProcPage() {
  const model = useProcModel()

  const processColumns: DataTableColumn<ProcessRow>[] = [
    { key: 'pid', header: 'PID', width: 100, cell: (row) => <span className="font-mono">{row.pid}</span> },
    { key: 'name', header: '进程名', cell: (row) => row.name },
    { key: 'cpu', header: 'CPU%', width: 120, align: 'end', cell: (row) => <span className={`font-mono ${row.cpu > 60 ? 'text-danger' : ''}`}>{row.cpu.toFixed(1)}</span> },
    { key: 'mem', header: '内存%', width: 120, align: 'end', cell: (row) => <span className="font-mono">{row.mem_pct.toFixed(1)}</span> },
    {
      key: 'actions', header: '操作', width: 150, align: 'end', cell: (row) => (
        <div className="flex justify-end gap-1">
          <Button type="text" size="sm" onClick={() => void model.kill(row, false)}>结束</Button>
          <Button type="danger-ghost" size="sm" onClick={() => void model.kill(row, true)}>强杀</Button>
        </div>
      )
    }
  ]

  const serviceColumns: DataTableColumn<ServiceRow>[] = [
    { key: 'unit', header: '服务', cell: (row) => <span className="font-mono">{row.unit}</span> },
    { key: 'active', header: '状态', width: 120, cell: (row) => <StatusPill label={row.active} tone={svcTone(row.active)} /> },
    { key: 'sub', header: '子状态', width: 120, cell: (row) => row.sub },
    { key: 'enabled', header: '自启', width: 110, cell: (row) => <span className="font-mono">{row.enabled}</span> },
    { key: 'description', header: '描述', cell: (row) => row.description },
    {
      key: 'actions', header: '操作', width: 230, align: 'end', cell: (row) => (
        <div className="flex items-center justify-end gap-1">
          <Button type="text" size="sm" disabled={row.active === 'active'} onClick={() => void model.svcAction(row, 'start')}>启动</Button>
          <Button type="text" size="sm" disabled={row.active !== 'active'} onClick={() => void model.svcAction(row, 'stop')}>停止</Button>
          <DropdownMenu
            trigger={<>更多<ChevronDown className="size-3" /></>}
            items={[
              { id: 'restart', label: '重启' },
              { id: 'enable', label: '设为自启' },
              { id: 'disable', label: '禁用自启', variant: 'danger' }
            ]}
            onAction={(action) => void model.svcAction(row, action)}
          />
        </div>
      )
    }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="进程与服务"
        description="实时列表与 systemd 单元控制"
        actions={<Segmented options={tabs} value={model.tab} onChange={model.changeTab} />}
      />

      {model.tab === 'procs' ? (
        <>
          <div className="flex flex-wrap items-center gap-3 rounded-2xl bg-surface shadow-[var(--card-shadow)] p-3">
            <Segmented options={sorts} value={model.sortBy} onChange={model.changeSort} />
            <Switch isSelected={model.auto} onChange={model.setAuto}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>自动刷新</Switch.Content></Switch>
            <span className="text-xs text-muted">共 {model.procs.length} 个进程 · 每 5 秒采样</span>
            <div className="ml-auto"><Button size="sm" icon={RefreshCw} onClick={() => void model.loadProcs()}>刷新</Button></div>
          </div>
          <DataTable columns={processColumns} rows={model.procs} rowKey={(row) => String(row.pid)} loading={model.pLoading} emptyTitle="暂无进程数据" ariaLabel="进程列表" />
        </>
      ) : (
        <>
          <div className="flex items-center justify-between rounded-2xl bg-surface shadow-[var(--card-shadow)] p-3">
            <span className="text-xs text-muted">共 {model.svcs.length} 个服务单元</span>
            <Button size="sm" icon={RefreshCw} onClick={() => void model.loadSvcs()}>刷新</Button>
          </div>
          <DataTable columns={serviceColumns} rows={model.svcs} rowKey={(row) => row.unit} loading={model.sLoading} emptyTitle="暂无服务数据" ariaLabel="systemd 服务列表" />
        </>
      )}
    </main>
  )
}
