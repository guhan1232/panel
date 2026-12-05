import { useEffect, useRef, useState } from 'react'
import { ProgressBar } from '@heroui/react/progress-bar'
import { ChevronDown, Cpu, Folder, Globe, Pencil, Plus, RefreshCw, ShieldCheck, Timer, Trash2, Waypoints } from 'lucide-react'
import {
  Button, CodeBlock, DataTable, Descriptions, Dialog, Drawer, DropdownMenu, EmptyState, FormField, Input,
  NumberField, PageHeader, Panel, Segmented, SelectField, StatusPill, type DataTableColumn, type DropdownMenuItem
} from '../../components/kit'
import { fmtUptime, statusLabel, statusTone, useMcServerModel } from './useMcServerModel'

export default function McServerPage() {
  const model = useMcServerModel()
  const logBoxRef = useRef<HTMLDivElement | null>(null)
  const [showAdv, setShowAdv] = useState(false)

  useEffect(() => {
    if (logBoxRef.current) logBoxRef.current.scrollTop = logBoxRef.current.scrollHeight
  }, [model.consoleLines])

  const runningCount = model.servers.filter((s) => s.running).length
  const installingCount = model.servers.filter((s) => !s.running && (s.task || s.server.status === 'installing')).length
  const errorCount = model.servers.filter((s) => !s.running && s.server.status === 'error').length
  const healthTone = !model.servers.length ? 'neutral' : errorCount ? 'danger' : installingCount ? 'info' : runningCount ? 'ok' : 'neutral'
  const healthText = !model.servers.length ? '尚未创建实例'
    : errorCount ? `${errorCount} 个实例异常`
    : installingCount ? `${installingCount} 个实例安装中`
    : runningCount ? `${runningCount} 个实例运行中`
    : '实例均已停止'
  const coreName = (key: string) => (model.meta.cores || []).find((c: any) => c.key === key)?.name || key

  const moreItems = (): DropdownMenuItem[] => [
    { id: 'edit', label: <span className="flex items-center gap-2"><Pencil className="size-3.5" />编辑配置</span> },
    { id: 'files', label: <span className="flex items-center gap-2"><Folder className="size-3.5" />文件管理（实例目录）</span> },
    { id: 'firewall', label: <span className="flex items-center gap-2"><ShieldCheck className="size-3.5" />放行防火墙端口</span> },
    { id: 'backup', label: <span className="flex items-center gap-2"><Timer className="size-3.5" />一键定时备份</span> },
    { id: 'proxy', label: <span className="flex items-center gap-2"><Globe className="size-3.5" />状态页反代（网站）</span> },
    { id: 'tunnel', label: <span className="flex items-center gap-2"><Waypoints className="size-3.5" />公网联机（隧道穿透）</span> },
    { id: 'purge', variant: 'danger', label: <span className="flex items-center gap-2"><Trash2 className="size-3.5" />删除并清空目录</span> },
    { id: 'remove', variant: 'danger', label: <span className="flex items-center gap-2"><Trash2 className="size-3.5" />删除记录（保留目录）</span> }
  ]

  const javaColumns: DataTableColumn<any>[] = [
    { key: 'major', header: '大版本', width: 110, cell: (row) => <span className="font-mono">Java {row.major}</span> },
    { key: 'version', header: '版本', cell: (row) => <span className="font-mono">{row.version}</span> },
    { key: 'path', header: '路径', cell: (row) => <div className="truncate font-mono" title={row.path}>{row.path}</div> },
    { key: 'origin', header: '来源', width: 130, cell: (row) => row.origin }
  ]

  const switches = (rows: Array<[boolean, (checked: boolean) => void, string, string]>) => (
    <div className="grid gap-x-4 gap-y-2 sm:[grid-template-columns:repeat(auto-fill,minmax(220px,1fr))]">
      {rows.map(([checked, onChange, label, aria]) => (
        <label key={aria} className="flex min-w-0 items-center gap-2 text-[13px]">
          <input type="checkbox" checked={checked} aria-label={aria} onChange={(event) => onChange(event.target.checked)} />
          <span className="truncate">{label}</span>
        </label>
      ))}
    </div>
  )

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="MC开服"
        description="Minecraft 开服器：镜像源一键下载服务端核心、自动 Java 环境、进程守护与 Web 控制台，联动防火墙、计划任务、文件与隧道。"
      />

      {/* 运行概览条：结论 + 计数 + 主操作 */}
      <Panel dense>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <StatusPill label={healthText} tone={healthTone} />
            <span className="text-xs text-muted">开服三步：选核心 → 选版本 → 一键安装；公网联机可配合「隧道穿透」</span>
          </div>
          <div className="flex items-center gap-2">
            <Button size="sm" icon={RefreshCw} onClick={() => void model.loadAll()}>刷新</Button>
            <Button size="sm" type="primary" icon={Plus} onClick={model.openCreate}>新建实例</Button>
          </div>
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <StatusPill label={`实例 ${model.servers.length}`} tone="neutral" />
          <StatusPill label={`运行中 ${runningCount}`} tone={runningCount ? 'ok' : 'neutral'} />
          {installingCount ? <StatusPill label={`安装中 ${installingCount}`} tone="info" /> : null}
          {errorCount ? <StatusPill label={`异常 ${errorCount}`} tone="danger" /> : null}
        </div>
      </Panel>

      <Segmented
        value={model.tab}
        onChange={(value) => model.onTab(value as 'servers' | 'javas')}
        options={[
          { label: `实例（${model.servers.length}）`, value: 'servers' },
          { label: `Java 环境（${model.javas.length}）`, value: 'javas' }
        ]}
      />

      {model.tab === 'servers' ? (
        !model.servers.length && !model.loading ? (
          <EmptyState
            title="还没有实例"
            description="点击「新建实例」，选一个服务端核心（原版 / Paper / Purpur / Fabric / Forge / 基岩版），面板会自动准备 Java 环境、下载核心并写好配置，几分钟内即可开服。"
            action={<Button type="primary" icon={Plus} onClick={model.openCreate}>新建实例</Button>}
          />
        ) : (
          <div className="grid min-w-0 gap-4 [grid-template-columns:repeat(auto-fill,minmax(340px,1fr))]">
            {model.servers.map((it) => (
              <article key={it.server.id} className={`flex min-w-0 flex-col rounded-xl border bg-surface ${it.running ? 'border-success/40' : 'border-separator'}`}>
                <header className="flex flex-wrap items-center justify-between gap-3 border-b border-separator px-4 py-3">
                  <div className="min-w-0">
                    <div className="text-sm font-semibold text-foreground">{it.server.name}</div>
                    <div className="font-mono text-xs text-muted">
                      {coreName(it.server.core)} · {it.server.mc_version}{it.server.core_version ? ` (${it.server.core_version})` : ''}
                    </div>
                  </div>
                  <StatusPill label={statusLabel(it)} tone={statusTone(it)} />
                </header>
                <div className="flex min-w-0 flex-col gap-3 p-4">
                  <Descriptions
                    columns={1}
                    items={[
                      { label: '端口', value: <span className="font-mono">{it.server.port}{it.server.kind === 'bedrock' ? ' (UDP)' : ''}</span> },
                      { label: '内存', value: <span className="font-mono">{it.server.min_mem ? `${it.server.min_mem} – ` : ''}{it.server.max_mem}M</span> },
                      { label: '目录', value: <span className="block truncate font-mono" title={it.server.dir}>{it.server.dir}</span> }
                    ]}
                  />
                  {it.task ? (
                    <div>
                      <ProgressBar aria-label="安装进度" value={it.task.progress || 0}>
                        <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
                      </ProgressBar>
                      <p className="mt-1 text-xs text-muted">{it.task.step}</p>
                    </div>
                  ) : it.server.status === 'error' ? (
                    <p className="text-xs text-danger">{it.server.last_exit}</p>
                  ) : it.running ? (
                    <p className="text-xs text-muted">已运行 {fmtUptime(it.uptime || 0)}{it.server.auto_restart ? ' · 崩溃守护中' : ''}</p>
                  ) : it.server.last_exit ? (
                    <p className="text-xs text-muted">{it.server.last_exit}</p>
                  ) : null}
                </div>
                <footer className="flex flex-wrap items-center gap-2 border-t border-separator px-4 py-3">
                  {it.running ? (
                    <>
                      <Button size="sm" onClick={() => void model.act(it, 'stop')}>停止</Button>
                      <Button size="sm" onClick={() => void model.act(it, 'restart')}>重启</Button>
                    </>
                  ) : (
                    <Button size="sm" type="primary" disabled={!!it.task || it.server.status === 'installing'} onClick={() => void model.act(it, 'start')}>启动</Button>
                  )}
                  <Button size="sm" onClick={() => model.openConsole(it)}>控制台</Button>
                  <span className="flex-1" />
                  <DropdownMenu trigger={<>更多<ChevronDown className="size-3" /></>} items={moreItems()} onAction={(id) => void model.onMore(id, it)} />
                </footer>
              </article>
            ))}
          </div>
        )
      ) : (
        <Panel
          title="Java 环境"
          description="MC 实例优先复用「运行时管理」的 OpenJDK；创建实例时缺 Java 会自动按此链路安装"
          icon={Cpu}
          flush
          actions={<>
            <Button size="sm" icon={RefreshCw} onClick={() => void model.loadJavas()}>刷新</Button>
            <Button size="sm" onClick={model.goSoftStore}>去软件商店安装 OpenJDK</Button>
          </>}
        >
          <DataTable
            columns={javaColumns}
            rows={model.javas}
            rowKey={(row, index) => String(row.path ?? index)}
            loading={model.jLoading}
            emptyTitle="未检测到 Java"
            emptyDescription="可在软件商店安装 OpenJDK，或创建实例时自动安装"
            ariaLabel="Java 环境"
          />
        </Panel>
      )}

      {/* 新建实例 */}
      <Dialog
        open={model.createDlg}
        title="新建 MC 实例"
        width={720}
        okText="创建并安装"
        confirmLoading={model.creating}
        onOpenChange={model.setCreateDlg}
        onOk={() => void model.doCreate()}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <FormField label="实例名（小写字母/数字/短横线）" required>
              <Input value={model.form.name} onChange={(value) => model.updateForm({ name: value })} placeholder="survival" maxLength={32} />
            </FormField>
            <FormField label="服务端核心" required>
              <SelectField value={model.form.core} options={model.coreOptions} ariaLabel="服务端核心" onChange={(value) => void model.onCoreChange(String(value))} />
            </FormField>
          </div>

          <FormField
            label={model.form.core === 'forge' ? '游戏版本（Forge 需 1.17+）' : '游戏版本'}
            required
            help={model.versionHelp}
          >
            <SelectField
              value={model.form.mc_version}
              filterable
              options={model.versionOptions}
              placeholder="选择游戏版本"
              disabled={model.form.core === 'bds' ? false : !model.form.core}
              ariaLabel="游戏版本"
              onChange={(value) => { model.updateForm({ mc_version: String(value) }); model.onVersionChange() }}
            />
          </FormField>

          <div className="grid gap-3 sm:grid-cols-3">
            <FormField label="Java 大版本">
              <SelectField
                value={String(model.form.java_major)}
                options={model.javaOptions}
                disabled={model.form.core === 'bds'}
                ariaLabel="Java 大版本"
                onChange={(value) => model.updateForm({ java_major: Number(value) })}
              />
            </FormField>
            <FormField label="端口">
              <NumberField value={model.form.port} min={1024} max={65535} aria-label="端口" onChange={(value) => model.updateForm({ port: value })} />
            </FormField>
            <FormField label="下载源">
              <SelectField value={model.form.source} options={model.sourceOptions} ariaLabel="下载源" onChange={(value) => model.updateForm({ source: String(value) })} />
            </FormField>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <FormField label="最小内存 (MB)">
              <NumberField value={model.form.min_mem} min={256} max={65536} aria-label="最小内存" onChange={(value) => model.updateForm({ min_mem: value })} />
            </FormField>
            <FormField label="最大内存 (MB)">
              <NumberField value={model.form.max_mem} min={256} max={65536} aria-label="最大内存" onChange={(value) => model.updateForm({ max_mem: value })} />
            </FormField>
          </div>

          <div>
            <button
              type="button"
              className="inline-flex items-center gap-1 text-sm text-muted hover:text-foreground"
              onClick={() => setShowAdv((current) => !current)}
            >
              <ChevronDown className={`size-4 transition-transform ${showAdv ? '' : '-rotate-90'}`} />高级选项
            </button>
            {showAdv ? (
              <div className="mt-3 flex min-w-0 flex-col gap-3">
                <FormField label="世界种子（可选）">
                  <Input value={model.form.seed} onChange={(value) => model.updateForm({ seed: value })} placeholder="留空随机" />
                </FormField>
                <FormField label="额外 JVM 参数">
                  <Input value={model.form.jvm_opts} onChange={(value) => model.updateForm({ jvm_opts: value })} placeholder="-Dsnooper-enabled=false ..." className="font-mono text-xs" />
                </FormField>
                {switches([
                  [model.form.offline_mode, (checked) => model.updateForm({ offline_mode: checked }), '离线模式（关闭正版验证）', '离线模式'],
                  [model.form.auto_restart, (checked) => model.updateForm({ auto_restart: checked }), '崩溃守护自动重启', '崩溃守护自动重启'],
                  [model.form.auto_start, (checked) => model.updateForm({ auto_start: checked }), '面板启动时自启', '面板启动时自启'],
                  [model.form.open_firewall, (checked) => model.updateForm({ open_firewall: checked }), '自动放行防火墙端口', '自动放行防火墙端口']
                ])}
              </div>
            ) : null}
          </div>

          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={model.form.eula} onChange={(event) => model.updateForm({ eula: event.target.checked })} />
            我已阅读并同意 Minecraft EULA（最终用户许可协议）
          </label>
        </div>
      </Dialog>

      {/* 安装进度 */}
      <Dialog open={model.instDlg} title="实例安装进度" width={860} showFooter={false} onOpenChange={model.setInstDlg}>
        {model.instTask ? (
          <div className="flex min-w-0 flex-col gap-3">
            <div className="flex items-center justify-between gap-3">
              <b>{model.instServerName}</b>
              <StatusPill label={model.instLabel} tone={model.instTone} />
            </div>
            <ProgressBar aria-label="安装进度" value={model.instTask.progress || 0}>
              <ProgressBar.Track><ProgressBar.Fill /></ProgressBar.Track>
            </ProgressBar>
            <CodeBlock code={(model.instTask.logs || []).join('\n')} language="install.log" />
            <div className="flex items-center gap-2">
              {model.instTask.status !== 'running' ? <Button size="sm" onClick={() => model.setInstDlg(false)}>关闭</Button> : null}
              <span className="text-xs text-muted">安装完成后可一键「启动」进入游戏</span>
            </div>
          </div>
        ) : (
          <p className="text-sm text-muted">准备中…</p>
        )}
      </Dialog>

      {/* 控制台 */}
      <Drawer open={model.consoleDlg} title={`控制台 - ${model.consoleServer?.name || ''}`} width={920} onOpenChange={model.closeConsole}>
        <div className="flex min-w-0 flex-col gap-3">
          <div className="overflow-hidden rounded-2xl bg-surface shadow-[var(--card-shadow)]-secondary">
            <div className="truncate border-b border-separator px-3 py-2 font-mono text-xs text-muted">mc-console · {model.consoleServer?.name || '-'}</div>
            <div ref={logBoxRef} className="h-[52vh] overflow-auto p-3 font-mono text-xs leading-5 text-foreground">
              {model.consoleLines.map((line, index) => <div key={index}>{line}</div>)}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              className="min-w-0 flex-1"
              value={model.consoleInput}
              onChange={model.setConsoleInput}
              disabled={!model.consoleRunning}
              aria-label="控制台命令"
              placeholder="输入命令回车发送（如 list / stop）"
              onKeyDown={(event) => { if (event.key === 'Enter') model.sendCmd() }}
            />
            <Button type="primary" disabled={!model.consoleRunning} onClick={model.sendCmd}>发送</Button>
            <Button disabled={!model.consoleRunning} onClick={() => model.quickCmd('list')}>list</Button>
            <Button type="danger-ghost" disabled={!model.consoleRunning} onClick={() => model.quickCmd('stop')}>stop</Button>
          </div>
          <p className="text-xs text-muted">{model.consoleStatus} · 命令全程留痕</p>
        </div>
      </Drawer>

      {/* 编辑配置 */}
      <Dialog
        open={model.editDlg}
        title={`编辑 - ${model.editForm.name || ''}`}
        okText="保存"
        confirmLoading={model.saving}
        onOpenChange={model.setEditDlg}
        onOk={() => void model.doEdit()}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <div className="grid gap-3 sm:grid-cols-3">
            <FormField label="端口">
              <NumberField value={model.editForm.port} min={1024} max={65535} aria-label="端口" onChange={(value) => model.updateEditForm({ port: value })} />
            </FormField>
            <FormField label="最小内存 (MB)">
              <NumberField value={model.editForm.min_mem} min={256} max={65536} aria-label="最小内存" onChange={(value) => model.updateEditForm({ min_mem: value })} />
            </FormField>
            <FormField label="最大内存 (MB)">
              <NumberField value={model.editForm.max_mem} min={256} max={65536} aria-label="最大内存" onChange={(value) => model.updateEditForm({ max_mem: value })} />
            </FormField>
          </div>
          <FormField label="额外 JVM 参数">
            <Input value={model.editForm.jvm_opts || ''} onChange={(value) => model.updateEditForm({ jvm_opts: value })} className="font-mono text-xs" />
          </FormField>
          <FormField label="Java 路径（留空 = 自动按 Java 大版本解析）">
            <Input value={model.editForm.java_path || ''} onChange={(value) => model.updateEditForm({ java_path: value })} placeholder="如 /usr/local/bin/java" className="font-mono text-xs" />
          </FormField>
          {switches([
            [!!model.editForm.offline_mode, (checked) => model.updateEditForm({ offline_mode: checked }), '离线模式', '离线模式'],
            [!!model.editForm.auto_restart, (checked) => model.updateEditForm({ auto_restart: checked }), '崩溃守护', '崩溃守护'],
            [!!model.editForm.auto_start, (checked) => model.updateEditForm({ auto_start: checked }), '面板自启', '面板自启']
          ])}
          <FormField label="备注">
            <Input value={model.editForm.notes || ''} onChange={(value) => model.updateEditForm({ notes: value })} />
          </FormField>
        </div>
      </Dialog>

      {/* 定时备份 */}
      <Dialog
        open={model.backupDlg}
        title="一键定时备份（计划任务）"
        okText="创建任务"
        confirmLoading={model.saving}
        onOpenChange={model.setBackupDlg}
        onOk={() => void model.doBackup()}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <FormField label="执行周期（cron 表达式）">
            <Input value={model.backupForm.spec} onChange={(value) => model.updateBackupForm({ spec: value })} placeholder="0 4 * * *" className="font-mono text-xs" />
          </FormField>
          <FormField label="保留份数">
            <NumberField value={model.backupForm.keep} min={1} max={60} aria-label="保留份数" onChange={(value) => model.updateBackupForm({ keep: value })} />
          </FormField>
          <label className="flex items-center gap-2 text-[13px]">
            <input type="checkbox" checked={!!model.backupForm.remote} aria-label="同时上传对象存储" onChange={(event) => model.updateBackupForm({ remote: event.target.checked })} />
            同时上传对象存储（需已在「通知与存储」配置 S3）
          </label>
          <p className="text-xs text-muted">将调用「计划任务」模块创建 backup_dir 任务，备份整个实例目录（含世界数据）。</p>
        </div>
      </Dialog>

      {/* 状态页反代 */}
      <Dialog
        open={model.proxyDlg}
        title="状态页反代（网站模块）"
        okText="创建站点"
        confirmLoading={model.saving}
        onOpenChange={model.setProxyDlg}
        onOk={() => void model.doProxy()}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <FormField label="域名（空格分隔多个）" required>
            <Input value={model.proxyForm.domain} onChange={(value) => model.updateProxyForm({ domain: value })} placeholder="map.example.com" className="font-mono text-xs" />
          </FormField>
          <FormField label="HTTP 目标端口" required>
            <NumberField value={model.proxyForm.http_port} min={1} max={65535} aria-label="HTTP 目标端口" onChange={(value) => model.updateProxyForm({ http_port: value })} />
          </FormField>
          <p className="text-xs text-muted">适用于 Dynmap(8123) / BlueMap(8100) 等动态地图与状态页；MC 本体是 TCP 直连端口，无需反代。</p>
        </div>
      </Dialog>
    </main>
  )
}
