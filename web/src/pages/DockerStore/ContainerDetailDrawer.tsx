import { Download, RefreshCw, SquareTerminal } from 'lucide-react'
import {
  Alert, Button, CodeBlock, DataTable, Descriptions, Drawer, EmptyState, FormField, Input, Panel,
  SelectField, StatCard, StatusPill, type DataTableColumn
} from '../../components/kit'
import { fmtTime } from '../../utils'
import { ctSections, mountKey, stateLabel, stateTone, type DockerStoreModel } from './useDockerStoreModel'
import { Chip } from './bits'

/** 容器详情抽屉：左侧分区导航（旧版 UiTabs tab-position="left"）+ 右侧内容。 */
export default function ContainerDetailDrawer({ model }: { model: DockerStoreModel }) {
  const mountColumns: DataTableColumn<any>[] = [
    { key: 'type', header: '类型', width: 90, cell: (row) => <StatusPill label={row.type} tone="info" /> },
    { key: 'source', header: '宿主源', cell: (row) => <span className="font-mono">{row.source}</span> },
    { key: 'destination', header: '容器目标', cell: (row) => <span className="font-mono">{row.destination}</span> }
  ]

  const detail = model.ctDetail

  let body: React.ReactNode
  switch (model.ctSection) {
    case 'status':
      body = (
        <Panel title="容器状态" dense>
          <div className="flex flex-col">
            <div className="flex items-baseline justify-between gap-4 border-b border-separator py-2 text-sm last:border-b-0">
              <span className="shrink-0 text-xs text-muted">当前状态</span>
              <span className="text-right font-medium">
                <StatusPill
                  label={stateLabel(detail?.status || '')}
                  tone={stateTone(detail?.status || '')}
                />
              </span>
            </div>
            <div className="flex items-baseline justify-between gap-4 border-b border-separator py-2 text-sm last:border-b-0">
              <span className="shrink-0 text-xs text-muted">容器编排</span>
              <span className="min-w-0 text-right font-medium [overflow-wrap:anywhere]">
                {detail?.project
                  ? `${detail.project}（该容器来自编排，如需管理请前往「编排」界面）`
                  : '独立容器'}
              </span>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {detail?.status !== 'running'
              ? <Button onClick={() => void model.detailAct('start')}>启动</Button>
              : <Button onClick={() => void model.detailAct('stop')}>停止</Button>}
            <Button onClick={() => void model.detailAct('restart')}>重启</Button>
            <Button icon={SquareTerminal} onClick={() => model.ctTerm({ Names: model.ctDetailName })}>容器终端</Button>
          </div>
        </Panel>
      )
      break
    case 'info':
      body = (
        <Panel title="容器详情" dense>
          <Descriptions
            columns={1}
            items={[
              { label: '容器编排', value: detail?.project || '独立容器' },
              { label: '容器名称', value: <span className="font-mono">{detail?.name}</span> },
              { label: '容器 ID', value: <span className="font-mono">{(detail?.id || '').slice(0, 12)}</span> },
              { label: '使用的镜像', value: <span className="font-mono">{detail?.image}</span> },
              { label: '创建时间', value: <span className="font-mono tabular-nums">{fmtTime(detail?.created)}</span> },
              { label: '启动时间', value: <span className="font-mono tabular-nums">{fmtTime(detail?.started_at)}</span> },
              { label: '重启策略', value: detail?.restart_policy || '-' },
              {
                label: '端口',
                value: (
                  <span className="flex flex-wrap items-center gap-1">
                    {(detail?.ports || []).map((p: any) => (
                      <Chip key={`${p.container_port}-${p.host_port}`} tone="ok" mono>
                        {p.host_port} -&gt; {p.container_port}
                      </Chip>
                    ))}
                    {!(detail?.ports || []).length ? <span className="text-muted">--</span> : null}
                  </span>
                )
              },
              {
                label: 'IP',
                value: detail?.ip
                  ? <Chip tone="ok" mono>{detail.ip}</Chip>
                  : <span className="text-muted">--</span>
              },
              { label: 'IPv6', value: <span className="font-mono">{detail?.ip6 || '--'}</span> }
            ]}
          />
        </Panel>
      )
      break
    case 'mounts':
      body = (
        <Panel title="数据存储卷" flush>
          <DataTable
            ariaLabel="数据存储卷"
            columns={mountColumns}
            rows={model.ctMounts}
            rowKey={mountKey}
            loading={model.ctMountsLoading}
            emptyTitle="没有挂载"
            emptyDescription="该容器未声明任何数据卷挂载。"
          />
        </Panel>
      )
      break
    case 'stats':
      body = (
        <Panel title="实时监控" description="容器资源快照（单次采样）" dense>
          <div className="flex min-w-0 flex-col gap-3">
            <div className="flex justify-end">
              <Button size="sm" icon={RefreshCw} onClick={() => void model.loadCtStats()}>刷新快照</Button>
            </div>
            {model.ctStats && model.ctStats.Name ? (
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
                <StatCard title="CPU" value={model.ctStats.CPUPerc} />
                <StatCard title="内存" value={model.ctStats.MemUsage} tone="success" />
                <StatCard title="内存占比" value={model.ctStats.MemPerc} />
                <StatCard title="网络 I/O" value={model.ctStats.NetIO} />
                <StatCard title="磁盘 I/O" value={model.ctStats.BlockIO} />
                <StatCard title="进程数" value={model.ctStats.PIDs} tone="warning" />
              </div>
            ) : (
              <EmptyState compact title="暂无监控数据" description="点击刷新获取容器资源快照。" />
            )}
          </div>
        </Panel>
      )
      break
    case 'logs':
      body = (
        <Panel title="容器日志" flush>
          <div className="flex min-w-0 flex-col gap-3 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" onClick={() => void model.loadCtLogs(100)}>最近 100 行</Button>
              <Button size="sm" onClick={() => void model.loadCtLogs(500)}>最近 500 行</Button>
              <Button size="sm" icon={Download} onClick={() => model.downloadLogs({ Names: model.ctDetailName })}>
                下载全量
              </Button>
            </div>
            <CodeBlock code={model.ctLogContent || '暂无日志'} language={`${model.ctDetailName} / logs`} />
          </div>
        </Panel>
      )
      break
    case 'proxy':
      body = (
        <Panel title="反向代理" dense>
          <div className="flex min-w-0 flex-col gap-3">
            <Alert tone="neutral">
              为该容器发布端口创建域名反代站点（自动在「网站」模块生成 proxy 站点，绑定域名即可访问）。
            </Alert>
            <div className="flex flex-wrap items-end gap-3">
              <div className="min-w-[220px] flex-1">
                <FormField label="域名">
                  <Input
                    value={model.rpDomain}
                    onChange={model.setRpDomain}
                    placeholder="域名，如 halo.example.com"
                  />
                </FormField>
              </div>
              <div className="w-[140px]">
                <FormField label="端口">
                  <SelectField
                    value={model.rpPort}
                    options={model.rpPortOptions}
                    placeholder="端口"
                    ariaLabel="端口"
                    onChange={(value) => model.setRpPort(String(value))}
                  />
                </FormField>
              </div>
              <div>
                <FormField label={'\u00A0'}>
                  <Button type="primary" loading={model.rpCreating} onClick={() => void model.createReverseProxy()}>
                    创建反代
                  </Button>
                </FormField>
              </div>
            </div>
            {model.rpUpstream ? (
              <p className="text-xs text-muted">目标：<span className="font-mono">{model.rpUpstream}</span></p>
            ) : null}
            <p className="text-xs text-muted">创建后可在「网站」模块管理该站点（HTTPS/证书/域名）。</p>
          </div>
        </Panel>
      )
      break
    default:
      body = (
        <Panel title="容器终端" dense>
          <div className="flex flex-col gap-3">
            <Alert tone="neutral">容器终端在「终端」页面打开（独立标签，支持多容器并行）。</Alert>
            <div className="flex items-center gap-2">
              <Button type="primary" icon={SquareTerminal} onClick={() => model.ctTerm({ Names: model.ctDetailName })}>
                打开容器终端
              </Button>
            </div>
          </div>
        </Panel>
      )
  }

  return (
    <Drawer
      open={model.ctDetailDlg}
      title={model.ctDetailName}
      width={980}
      onOpenChange={model.setCtDetailDlg}
    >
      <div className="flex min-w-0 flex-col gap-4 lg:flex-row">
        <nav className="flex flex-wrap gap-1 lg:w-44 lg:shrink-0 lg:flex-col" aria-label="容器详情分区">
          {ctSections.map((s) => (
            <button
              key={s.key}
              type="button"
              aria-pressed={model.ctSection === s.key}
              className={`rounded-md px-3 py-1.5 text-start text-sm transition-colors ${
                model.ctSection === s.key
                  ? 'bg-surface-secondary font-medium text-foreground'
                  : 'text-muted hover:text-foreground'
              }`}
              onClick={() => model.setCtSection(s.key)}
            >
              {s.label}
            </button>
          ))}
        </nav>
        <div className="min-w-0 flex-1">{body}</div>
      </div>
    </Drawer>
  )
}
