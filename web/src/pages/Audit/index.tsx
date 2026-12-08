import { Pagination } from '@heroui/react/pagination'
import { Popover } from '@heroui/react/popover'
import { Download, Eye, RefreshCw, Search } from '../../app/icons'
import { Button, DataTable, Input, PageHeader, Panel, SelectField, StatusPill, type DataTableColumn } from '../../components/kit'
import { fmtCost, ipISPText, ipLocText } from '../../utils'
import { methodTones, roleLabels, roleTones, useAuditModel, type AuditRow } from './useAuditModel'

const methods = ['GET', 'POST', 'PUT', 'DELETE'].map((value) => ({ label: value, value }))

export default function AuditPage() {
  const model = useAuditModel()
  const columns: DataTableColumn<AuditRow>[] = [
    { key: 'time', header: '时间', width: 165, cell: (row) => <span className="font-mono">{row.time || row.created_at || '-'}</span> },
    {
      key: 'user', header: '用户', width: 150, cell: (row) => (
        <div className="flex flex-col gap-1">
          <span className="truncate font-semibold">{row.username || '-'}</span>
          {row.role ? <StatusPill label={roleLabels[row.role] || row.role} tone={roleTones[row.role] || 'neutral'} /> : null}
        </div>
      )
    },
    { key: 'action', header: '动作', width: 200, cell: (row) => <span className="truncate" title={row.action}>{row.action}</span> },
    {
      key: 'method', header: '方法 / 路径', cell: (row) => (
        <div className="min-w-0">
          <StatusPill label={row.method || '-'} tone={methodTones[row.method || ''] || 'neutral'} />
          <div className="mt-1 truncate font-mono text-xs" title={row.path}>{row.path}</div>
        </div>
      )
    },
    {
      key: 'ip', header: '来源 IP', width: 200, cell: (row) => (
        <div className="min-w-0">
          <span className="font-mono">{row.ip || '-'}</span>
          {ipLocText(row) ? <div className="truncate text-xs text-muted" title={ipISPText(row)}>{ipLocText(row)}</div> : null}
        </div>
      )
    },
    { key: 'status', header: '状态', width: 90, cell: (row) => <StatusPill label={String(row.status || '-')} tone={(row.status || 0) >= 400 ? 'danger' : 'ok'} /> },
    { key: 'cost', header: '耗时', width: 90, cell: (row) => <span className="font-mono">{fmtCost(row.cost_ms)}</span> },
    {
      key: 'body', header: '详情', width: 80, align: 'center', cell: (row) => row.body ? (
        <Popover>
          <Button size="sm" icon={Eye} ariaLabel="查看请求体" />
          <Popover.Content className="max-w-xl">
            <Popover.Dialog>
              <Popover.Heading>请求体</Popover.Heading>
              <pre className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-all font-mono text-xs">{row.body}</pre>
            </Popover.Dialog>
          </Popover.Content>
        </Popover>
      ) : <span className="text-muted">-</span>
    }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="审计日志"
        description="全局写操作与登录事件留痕，可按方法、路径与用户筛选"
        actions={
          <>
            <Button size="sm" icon={RefreshCw} onClick={model.reload}>刷新</Button>
            {model.auth.role === 'admin' ? <Button size="sm" icon={Download} onClick={() => void model.exportCSV()}>导出 CSV</Button> : null}
          </>
        }
      />

      <Panel dense>
        <div className="flex flex-wrap items-center gap-2">
          <SelectField className="w-32" ariaLabel="按 HTTP 方法筛选" options={methods} value={model.filters.method} onChange={(value) => model.updateFilter('method', Array.isArray(value) ? '' : value)} placeholder="全部方法" />
          <Input className="w-56" value={model.filters.q} onChange={(value) => model.updateFilter('q', value)} onKeyDown={(event) => { if (event.key === 'Enter') model.search() }} placeholder="路径关键字，如 /api/apps" />
          <Input className="w-40" value={model.filters.username} onChange={(value) => model.updateFilter('username', value)} onKeyDown={(event) => { if (event.key === 'Enter') model.search() }} placeholder="用户名" />
          <Button size="sm" type="primary" icon={Search} onClick={model.search}>查询</Button>
          <Button size="sm" onClick={model.reset}>重置</Button>
          <span className="ml-auto text-xs text-muted">共 {model.total} 条记录</span>
        </div>
      </Panel>

      <Panel flush>
        <DataTable columns={columns} rows={model.items} rowKey={(row, index) => String(row.id ?? index)} loading={model.loading} emptyTitle="暂无审计记录" emptyDescription="执行写操作或登录后会在全部保留期内留痕" ariaLabel="审计日志" />
        <div className="border-t border-separator p-3">
          <Pagination className="justify-end">
            <Pagination.Content>
              <Pagination.Item>
                <Pagination.Previous isDisabled={model.page === 1} onPress={() => model.changePage(model.page - 1)}><Pagination.PreviousIcon />上一页</Pagination.Previous>
              </Pagination.Item>
              {/* WEB-24：受控滑动窗口——页码窗口随当前页移动，第八页后仍有对应数字 */}
              {(() => {
                const totalPages = Math.max(1, Math.ceil(model.total / model.size))
                const windowStart = Math.max(1, Math.min(model.page - 3, totalPages - 6))
                const windowEnd = Math.min(totalPages, windowStart + 6)
                return Array.from({ length: windowEnd - windowStart + 1 }, (_, index) => windowStart + index).map((value) => (
                  <Pagination.Item key={value}><Pagination.Link isActive={value === model.page} onPress={() => model.changePage(value)}>{value}</Pagination.Link></Pagination.Item>
                ))
              })()}
              <Pagination.Item>
                <Pagination.Next isDisabled={model.page * model.size >= model.total} onPress={() => model.changePage(model.page + 1)}>下一页<Pagination.NextIcon /></Pagination.Next>
              </Pagination.Item>
            </Pagination.Content>
          </Pagination>
        </div>
      </Panel>
    </main>
  )
}
