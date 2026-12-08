import { Switch } from '@heroui/react/switch'
import { CheckCircle2, CirclePause, CirclePlay, CircleStop, History, Monitor, Pencil, Plus, RefreshCw, Settings, Timer, Trash2, TriangleAlert } from '../../app/icons'
import {
  Alert, Button, CodeBlock, DataTable, Dialog, Drawer, FormField, Input, NumberField, Panel,
  PageHeader, RadioGroup, SelectField, StatCard, StatusPill, TextAreaField, type DataTableColumn
} from '../../components/kit'
import { Pagination } from '@heroui/react/pagination'
import { fmtCost, fmtTime } from '../../utils'
import {
  cronPresets, dbEngineOptions, pruneModeOptions, typeLabel, typeOptions,
  useCronModel, type CronFormKey, type CronFormValue, type CronTask, type TaskLogRow
} from './useCronModel'

export default function CronPage() {
  const model = useCronModel()
  const form = model.form
  const errors = model.errors
  const update = (key: CronFormKey, value: CronFormValue) => model.updateForm(key, value)

  const taskColumns: DataTableColumn<CronTask>[] = [
    { key: 'id', header: 'ID', width: 64, cell: (row) => <span className="font-mono">{row.id}</span> },
    { key: 'name', header: '任务名称', cell: (row) => <b>{row.name}</b> },
    { key: 'type', header: '类型', width: 120, cell: (row) => <StatusPill label={typeLabel(row.type)} tone="neutral" /> },
    { key: 'spec', header: '执行周期', width: 150, cell: (row) => <span className="font-mono">{row.spec}</span> },
    { key: 'next_run', header: '下次执行', width: 180, cell: (row) => <span className="font-mono">{row.enabled ? fmtTime(row.next_run) : '-'}</span> },
    {
      key: 'last_status', header: '上次状态', width: 110, cell: (row) => row.last_status
        ? <StatusPill label={row.last_status} tone={row.last_status === 'success' ? 'ok' : row.last_status === 'running' ? 'info' : row.last_status === 'failed' || row.last_status === 'timeout' ? 'danger' : 'neutral'} />
        : <span className="text-muted">—</span>
    },
    {
      key: 'enabled', header: '启用', width: 72, align: 'center', cell: (row) => (
        <Switch isSelected={!!row.enabled} onChange={() => void model.toggle(row)} aria-label={`启用任务 ${row.name}`}>
          <Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content>
        </Switch>
      )
    },
    {
      key: 'actions', header: '操作', width: 240, align: 'end', cell: (row) => (
        <div className="flex justify-end gap-1">
          <Button type="text" size="sm" icon={CirclePlay} onClick={() => void model.runNow(row)}>执行</Button>
          <Button type="text" size="sm" icon={History} onClick={() => model.openLogs(row)}>日志</Button>
          <Button type="text" size="sm" icon={Pencil} onClick={() => model.openEdit(row)}>编辑</Button>
          <Button type="danger-ghost" size="sm" icon={Trash2} onClick={() => void model.del(row)}>删除</Button>
        </div>
      )
    }
  ]

  const logColumns: DataTableColumn<TaskLogRow>[] = [
    {
      key: 'status', header: '状态', width: 100, cell: (row) => (
        <StatusPill
          label={row.status}
          tone={row.status === 'success' ? 'ok' : row.status === 'running' ? 'info' : row.status === 'failed' || row.status === 'timeout' ? 'danger' : 'neutral'}
        />
      )
    },
    { key: 'trigger', header: '触发', width: 90 },
    { key: 'start_at', header: '开始时间', width: 180, cell: (row) => <span className="font-mono">{fmtTime(row.start_at)}</span> },
    { key: 'cost_ms', header: '耗时', width: 100, align: 'end', cell: (row) => <span className="font-mono">{fmtCost(row.cost_ms)}</span> },
    { key: 'exit_code', header: '退出码', width: 90, align: 'end', cell: (row) => <span className="font-mono">{row.exit_code}</span> },
    { key: 'output', header: '操作', width: 90, align: 'end', cell: (row) => <Button size="sm" onClick={() => void model.viewLog(row)}>输出</Button> }
  ]

  const pageCount = Math.max(1, Math.ceil(model.logTotal / model.logSize))

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader title="计划任务" description="任务定义持久化于面板数据库，重启后自动恢复调度" />

      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        <StatCard title="任务总数" value={model.tasks.length} hint="内置调度引擎 · 不写入系统 crontab" icon={Timer} />
        <StatCard title="启用中" value={model.enabledCount} hint="按 cron 表达式自动触发" icon={CheckCircle2} tone="success" />
        <StatCard title="已停用" value={model.disabledCount} hint="调度器跳过，可随时恢复" icon={CirclePause} />
        <StatCard
          title="上次异常"
          value={model.abnormalCount}
          hint="上次执行失败或超时的任务"
          icon={TriangleAlert}
          tone={model.abnormalCount ? 'danger' : 'default'}
        />
      </div>

      <Panel
        title="任务列表"
        description="任务定义持久化于面板数据库，重启后自动恢复调度"
        icon={Timer}
        flush
        actions={
          <>
            <StatusPill label={model.listSummary} tone="neutral" />
            <Input className="w-56" value={model.keyword} onChange={model.setKeyword} placeholder="搜索名称 / 周期 / 类型" aria-label="搜索任务" />
            <Button size="sm" icon={RefreshCw} onClick={model.load}>刷新</Button>
            <Button size="sm" type="primary" icon={Plus} onClick={model.openCreate}>新建任务</Button>
          </>
        }
      >
        <DataTable
          columns={taskColumns}
          rows={model.filtered}
          rowKey={(row) => String(row.id)}
          loading={model.loading}
          emptyTitle="还没有计划任务"
          emptyDescription="新建一条任务，按 cron 表达式或预设周期自动执行；支持 Shell、备份、日志切割等类型。"
          ariaLabel="计划任务"
        />
      </Panel>

      {/* 新建 / 编辑 */}
      <Drawer open={model.dlgOpen} title={form.id ? '编辑任务' : '新建任务'} width={680} onOpenChange={model.setDlgOpen} busy={model.saving} footer={
        <>
          <Button onClick={() => model.setDlgOpen(false)}>取消</Button>
          <Button type="primary" loading={model.saving} disabled={!!model.nodeIssue} onClick={() => void model.save()}>保存</Button>
        </>
      }>
        <Alert tone="info">周期支持 5 段 cron、带秒 6 段与 @daily 等描述符；同一任务默认防重叠执行。</Alert>

        <Panel title="基本信息" icon={Timer} dense>
          <div className="flex flex-col gap-4">
            <FormField label="任务名称" required error={errors.name}>
              <Input value={form.name} onChange={(value) => update('name', value)} placeholder="如：每日备份数据库" error={!!errors.name} />
            </FormField>
            <FormField label="任务类型">
              <SelectField ariaLabel="任务类型" options={typeOptions} value={form.type} onChange={(value) => update('type', Array.isArray(value) ? 'shell' : value)} />
            </FormField>
            <FormField label="执行周期" required error={errors.spec} help="分 时 日 月 周，如 */5 * * * *；支持 @daily 等描述符">
              <Input value={form.spec} onChange={(value) => update('spec', value)} placeholder="*/5 * * * *" error={!!errors.spec} />
              <div className="flex flex-wrap items-center gap-2 pt-2">
                {cronPresets.map((p) => (
                  <button
                    key={p.v}
                    type="button"
                    className={`rounded-full border px-2.5 py-1 text-xs transition-colors ${form.spec === p.v ? 'border-accent bg-accent-soft font-semibold text-accent' : 'border-border text-muted hover:border-accent hover:text-accent'}`}
                    onClick={() => update('spec', p.v)}
                  >
                    {p.k}
                  </button>
                ))}
              </div>
            </FormField>
          </div>
        </Panel>

        <Panel title="任务配置" icon={Monitor} dense>
          <div className="flex flex-col gap-4">
            {form.type === 'shell' ? (
              <>
                <FormField label="执行位置" help="远程执行经 Agent 通道下发；离线节点任务会执行失败。">
                  <SelectField
                    ariaLabel="执行位置"
                    options={[
                      { label: '本机（面板所在服务器）', value: '0' },
                      ...(form.node_id && !model.nodes.some((nd) => nd.id === form.node_id)
                        ? [{ label: `原节点 #${form.node_id}（待验证或已失效）`, value: String(form.node_id), disabled: true }]
                        : []),
                      ...model.nodes.map((nd) => ({ label: `${nd.name}（远程${nd.online ? '' : '，离线'}）`, value: String(nd.id) }))
                    ]}
                    value={String(form.node_id)}
                    onChange={(value) => update('node_id', Number(Array.isArray(value) ? 0 : value))}
                  />
                </FormField>
                {model.nodeIssue ? (
                  <Alert tone="warn">
                    {model.nodeIssue} 请刷新节点或明确选择执行位置，不会自动改为本机。
                    <div className="mt-2"><Button type="text" size="sm" icon={RefreshCw} onClick={() => void model.loadNodes()}>刷新节点</Button></div>
                  </Alert>
                ) : null}
                <FormField label="脚本内容" required error={errors.command}>
                  <TextAreaField
                    value={form.command}
                    onChange={(value) => update('command', value)}
                    placeholder={'bash 命令，如：\ntar -czf /tmp/backup.tar.gz /data'}
                  />
                </FormField>
              </>
            ) : null}

            {form.type === 'backup_dir' ? (
              <>
                <FormField label="备份目录" required error={errors.source}>
                  <Input value={form.source} onChange={(value) => update('source', value)} placeholder="/data/www" error={!!errors.source} />
                </FormField>
                <FormField label="保留份数" error={errors.keep} help="超出自动清理，0=永久保留">
                  <NumberField value={form.keep ?? 0} onChange={(value) => update('keep', value)} min={0} />
                </FormField>
              </>
            ) : null}

            {form.type === 'visit_url' ? (
              <FormField label="访问 URL" required error={errors.url} help="非 2xx/3xx 视为失败">
                <Input value={form.url} onChange={(value) => update('url', value)} placeholder="https://example.com/health" error={!!errors.url} />
              </FormField>
            ) : null}

            {form.type === 'backup_db' ? (
              <>
                <FormField label="数据库类型">
                  <RadioGroup options={dbEngineOptions} value={form.db_engine} onChange={(value) => update('db_engine', value)} label="数据库类型" />
                </FormField>
                <FormField label="数据库名" required error={errors.db_name}>
                  <Input value={form.db_name} onChange={(value) => update('db_name', value)} placeholder="mydb" error={!!errors.db_name} />
                </FormField>
                <FormField label="保留份数" error={errors.keep} help="连接凭据使用「数据库」页面保存的配置">
                  <NumberField value={form.keep ?? 0} onChange={(value) => update('keep', value)} min={0} />
                </FormField>
              </>
            ) : null}

            {form.type === 'log_rotate' ? (
              <>
                <FormField label="日志匹配" required error={errors.pattern} help="路径中不含空格">
                  <Input value={form.pattern} onChange={(value) => update('pattern', value)} placeholder="/var/log/nginx/*.log" error={!!errors.pattern} />
                </FormField>
                <FormField label="切割阈值(MB)" error={errors.size_mb}>
                  <NumberField value={form.size_mb ?? 1} onChange={(value) => update('size_mb', value)} min={1} />
                </FormField>
                <FormField label="保留天数" error={errors.keep_days}>
                  <NumberField value={form.keep_days ?? 1} onChange={(value) => update('keep_days', value)} min={1} />
                </FormField>
              </>
            ) : null}

            {form.type === 'docker_prune' ? (
              <>
                <FormField label="清理范围">
                  <SelectField ariaLabel="清理范围" options={pruneModeOptions} value={form.prune_mode} onChange={(value) => update('prune_mode', Array.isArray(value) ? 'images' : value)} />
                </FormField>
                <FormField label="保留窗口(分钟)" error={errors.keep_minutes} help="仅清理创建超过该时长的资源，默认 1440（1 天）">
                  <NumberField value={form.keep_minutes ?? 1} onChange={(value) => update('keep_minutes', value)} min={1} />
                </FormField>
              </>
            ) : null}

            {form.type === 'sys_update' ? (
              <>
                <Alert tone="warn" title="请在低峰期执行">将执行 apt-get upgrade / dnf upgrade 全量系统更新。</Alert>
                <p className="text-xs text-muted">系统更新无需额外参数，保存后按周期自动执行。</p>
              </>
            ) : null}
          </div>
        </Panel>

        <Panel title="执行策略" icon={Settings} dense>
          <div className="flex flex-col gap-4">
            <FormField label="超时(秒)" error={errors.timeout_sec} help="0 = 不限制">
              <NumberField value={form.timeout_sec ?? 0} onChange={(value) => update('timeout_sec', value)} min={0} />
            </FormField>
            <FormField label="允许并发" help="关闭时上一次未结束则跳过本次">
              <Switch isSelected={form.concurrent} onChange={(value) => update('concurrent', value)} aria-label="允许并发">
                <Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content>
              </Switch>
            </FormField>
            <FormField label="失败告警" error={errors.notify_fail} help="连续失败 N 次后告警，0=不告警">
              <NumberField value={form.notify_fail ?? 0} onChange={(value) => update('notify_fail', value)} min={0} />
            </FormField>
          </div>
        </Panel>
      </Drawer>

      {/* 执行日志 */}
      <Drawer open={model.logsOpen} title={`执行日志 - ${model.logsTask?.name || ''}`} width={920} onOpenChange={model.setLogsOpen}>
        <Alert tone="info">每次执行记录状态、耗时、退出码与输出；历史保留 90 天后自动清理。</Alert>

        <div className="flex flex-wrap items-center justify-between gap-2">
          <Button type="danger-ghost" size="sm" icon={CircleStop} onClick={() => void model.stopRun()}>终止运行中实例</Button>
          <Button size="sm" icon={RefreshCw} onClick={model.refreshLogs}>刷新</Button>
        </div>

        <DataTable
          columns={logColumns}
          rows={model.logItems}
          rowKey={(row) => String(row.id)}
          loading={model.logsLoading}
          emptyTitle="暂无执行记录"
          ariaLabel="执行日志"
        />

        {model.logTotal > model.logSize ? (
          <Pagination className="justify-end">
            <Pagination.Content>
              <Pagination.Item>
                <Pagination.Previous isDisabled={model.logPage === 1} onPress={() => model.changeLogPage(model.logPage - 1)}><Pagination.PreviousIcon />上一页</Pagination.Previous>
              </Pagination.Item>
              {/* WEB-24：受控滑动窗口——窗口随当前页移动 */}
              {(() => {
                const windowStart = Math.max(1, Math.min(model.logPage - 3, pageCount - 6))
                const windowEnd = Math.min(pageCount, windowStart + 6)
                return Array.from({ length: windowEnd - windowStart + 1 }, (_, index) => windowStart + index).map((value) => (
                  <Pagination.Item key={value}><Pagination.Link isActive={value === model.logPage} onPress={() => model.changeLogPage(value)}>{value}</Pagination.Link></Pagination.Item>
                ))
              })()}
              <Pagination.Item>
                <Pagination.Next isDisabled={model.logPage * model.logSize >= model.logTotal} onPress={() => model.changeLogPage(model.logPage + 1)}>下一页<Pagination.NextIcon /></Pagination.Next>
              </Pagination.Item>
            </Pagination.Content>
          </Pagination>
        ) : null}
      </Drawer>

      <Dialog open={model.outOpen} onOpenChange={model.setOutOpen} title="任务输出" width={680} showCancel={false} okText="关闭" onOk={() => model.setOutOpen(false)}>
        <CodeBlock code={model.outContent} language="task output" />
      </Dialog>
    </div>
  )
}
