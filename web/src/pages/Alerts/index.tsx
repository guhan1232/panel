import { Switch } from '@heroui/react/switch'
import { Bell, CheckCircle2, CirclePause, FileText, History, Pencil, Plus, RefreshCw, Timer, Trash2, TriangleAlert } from '../../app/icons'
import {
  Button, DataTable, Drawer, FormField, Input, NumberField, Panel,
  PageHeader, SelectField, StatCard, StatusPill, type DataTableColumn
} from '../../components/kit'
import { Pagination } from '@heroui/react/pagination'
import { fmtTime } from '../../utils'
import {
  metricLabel, metricOptions, opOptions, useAlertsModel, type AlertEvent, type AlertRule
} from './useAlertsModel'

export default function AlertsPage() {
  const model = useAlertsModel()
  const form = model.form
  const errors = model.errors

  const ruleColumns: DataTableColumn<AlertRule>[] = [
    { key: 'name', header: '规则', cell: (row) => <b>{row.name}</b> },
    {
      key: 'condition', header: '条件', cell: (row) => (
        <>{metricLabel(row.metric)} {row.op} {row.threshold}，持续 {row.duration_min} 分钟</>
      )
    },
    { key: 'cooldown_min', header: '冷却', width: 90, align: 'end', cell: (row) => <span className="font-mono">{row.cooldown_min} 分</span> },
    { key: 'last_fired_at', header: '最近触发', width: 180, cell: (row) => <span className="font-mono">{fmtTime(row.last_fired_at)}</span> },
    {
      key: 'enabled', header: '启用', width: 72, align: 'center', cell: (row) => (
        <Switch isSelected={!!row.enabled} onChange={() => void model.toggle(row)} aria-label={`启用规则 ${row.name}`}>
          <Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content>
        </Switch>
      )
    },
    {
      key: 'actions', header: '操作', width: 150, align: 'end', cell: (row) => (
        <div className="flex justify-end gap-1">
          <Button type="text" size="sm" icon={Pencil} onClick={() => model.openEdit(row)}>编辑</Button>
          <Button type="danger-ghost" size="sm" icon={Trash2} onClick={() => void model.del(row)}>删除</Button>
        </div>
      )
    }
  ]

  const eventColumns: DataTableColumn<AlertEvent>[] = [
    { key: 'rule_name', header: '规则' },
    { key: 'metric', header: '指标', width: 150, cell: (row) => metricLabel(row.metric) },
    { key: 'value', header: '当时值', width: 110, align: 'end', cell: (row) => <span className="font-mono">{row.value}</span> },
    { key: 'message', header: '详情' },
    { key: 'created_at', header: '时间', width: 180, cell: (row) => <span className="font-mono">{fmtTime(row.created_at)}</span> }
  ]

  const ePageCount = Math.max(1, Math.ceil(model.eTotal / model.eSize))

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader title="告警策略" description="阈值规则每 30 秒评估一次，触发后按冷却时间去重" />

      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        <StatCard title="告警规则" value={model.rules.length} hint="阈值规则每 30 秒评估一次" icon={Bell} />
        <StatCard title="启用中" value={model.enabledCount} hint="触发后按冷却时间去重" icon={CheckCircle2} tone="success" />
        <StatCard title="已停用" value={model.disabledCount} hint="不再参与评估" icon={CirclePause} />
        <StatCard title="最近触发" value={model.lastFired} hint="经「通知与存储」中配置的渠道推送" icon={TriangleAlert} />
      </div>

      <Panel
        title="告警规则"
        description="阈值规则每 30 秒评估一次，触发后按冷却时间去重"
        icon={Bell}
        flush
        actions={
          <>
            <StatusPill label={model.listSummary} tone="neutral" />
            <Input className="w-56" value={model.keyword} onChange={model.setKeyword} placeholder="搜索规则 / 指标" aria-label="搜索告警规则" />
            <Button size="sm" icon={RefreshCw} onClick={model.load}>刷新</Button>
            <Button size="sm" type="primary" icon={Plus} onClick={model.openCreate}>新建告警规则</Button>
          </>
        }
      >
        <DataTable
          columns={ruleColumns}
          rows={model.filtered}
          rowKey={(row) => String(row.id)}
          loading={model.loading}
          emptyTitle="还没有告警规则"
          emptyDescription="设置 CPU、内存、磁盘或负载阈值，异常时通过通知渠道推送。"
          ariaLabel="告警规则"
        />
      </Panel>

      <Panel title="触发历史" description="最近告警事件，按时间倒序" icon={History} flush
        actions={<StatusPill label={`共 ${model.eTotal} 条`} tone="neutral" />}
      >
        <DataTable
          columns={eventColumns}
          rows={model.events}
          rowKey={(row) => String(row.id)}
          loading={model.eLoading}
          emptyTitle="暂无触发记录"
          ariaLabel="触发历史"
        />

        {model.eTotal > model.eSize ? (
          <div className="border-t border-separator p-3">
            <Pagination className="justify-end">
              <Pagination.Content>
                <Pagination.Item>
                  <Pagination.Previous isDisabled={model.ePage === 1} onPress={() => model.changeEventPage(model.ePage - 1)}><Pagination.PreviousIcon />上一页</Pagination.Previous>
                </Pagination.Item>
                {/* WEB-24：受控滑动窗口——窗口随当前页移动 */}
                {(() => {
                  const windowStart = Math.max(1, Math.min(model.ePage - 3, ePageCount - 6))
                  const windowEnd = Math.min(ePageCount, windowStart + 6)
                  return Array.from({ length: windowEnd - windowStart + 1 }, (_, index) => windowStart + index).map((value) => (
                    <Pagination.Item key={value}><Pagination.Link isActive={value === model.ePage} onPress={() => model.changeEventPage(value)}>{value}</Pagination.Link></Pagination.Item>
                  ))
                })()}
                <Pagination.Item>
                  <Pagination.Next isDisabled={model.ePage * model.eSize >= model.eTotal} onPress={() => model.changeEventPage(model.ePage + 1)}>下一页<Pagination.NextIcon /></Pagination.Next>
                </Pagination.Item>
              </Pagination.Content>
            </Pagination>
          </div>
        ) : null}
      </Panel>

      {/* 新建 / 编辑规则 */}
      <Drawer open={model.dlgOpen} title={form.id ? '编辑规则' : '新建规则'} width={680} onOpenChange={model.setDlgOpen} busy={model.saving} footer={
        <>
          <Button onClick={() => model.setDlgOpen(false)}>取消</Button>
          <Button type="primary" loading={model.saving} onClick={() => void model.save()}>保存</Button>
        </>
      }>
        <Panel title="基本信息" icon={FileText} dense>
          <div className="flex flex-col gap-4">
            <FormField label="规则名称" required error={errors.name}>
              <Input value={form.name} onChange={(value) => model.updateForm('name', value)} placeholder="如 CPU 过载" error={!!errors.name} />
            </FormField>
            <FormField label="监控对象" help="远程节点取最新上报指标判定；磁盘指标暂不支持远程节点。">
              <SelectField
                ariaLabel="监控对象"
                options={[
                  { label: '本机（面板所在服务器）', value: '0' },
                  ...model.nodes.map((nd) => ({ label: `${nd.name}（远程）`, value: String(nd.id) }))
                ]}
                value={String(form.node_id)}
                onChange={(value) => model.updateForm('node_id', Number(Array.isArray(value) ? 0 : value))}
              />
            </FormField>
            <FormField label="监控指标">
              <SelectField ariaLabel="监控指标" options={metricOptions} value={form.metric} onChange={(value) => model.updateForm('metric', Array.isArray(value) ? 'cpu' : value)} />
            </FormField>
            <FormField
              label="启用"
              help={form.id ? '关闭后规则不再参与评估。' : '新建规则默认停用，保存后可在列表中直接开启。'}
            >
              <Switch isSelected={form.enabled} onChange={(value) => model.updateForm('enabled', value)} aria-label="启用规则">
                <Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content>
              </Switch>
            </FormField>
          </div>
        </Panel>

        <Panel title="触发与冷却" icon={Timer} dense>
          <div className="flex flex-col gap-4">
            <FormField label="触发条件" required error={errors.threshold}>
              <div className="flex flex-wrap items-center gap-2">
                <div className="w-32"><SelectField ariaLabel="比较符" options={opOptions} value={form.op} onChange={(value) => model.updateForm('op', Array.isArray(value) ? '>' : value)} /></div>
                <NumberField className="w-44" value={form.threshold ?? 0} onChange={(value) => model.updateForm('threshold', value)} />
              </div>
            </FormField>
            <FormField label="持续(分钟)" error={errors.duration_min} help="0 = 立即触发">
              <NumberField value={form.duration_min ?? 0} onChange={(value) => model.updateForm('duration_min', value)} min={0} />
            </FormField>
            <FormField label="冷却(分钟)" error={errors.cooldown_min} help="触发后冷却，最小 5 分钟">
              <NumberField value={form.cooldown_min ?? 5} onChange={(value) => model.updateForm('cooldown_min', value)} min={5} />
            </FormField>
          </div>
        </Panel>
      </Drawer>
    </div>
  )
}
