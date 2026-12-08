import { ChevronDown, Database as DatabaseIcon, Folder, RefreshCw, Settings, UserRound } from 'lucide-react'
import { Alert, Button, DataTable, DropdownMenu, FormField, Input, NumberField, PageHeader, Panel, PasswordInput, Segmented, SelectField, StatusPill, type DataTableColumn } from '../../components/kit'
import { fmtSize, useDatabasesModel, type BackupFile, type DBConfig, type MySQLUser } from './useDatabasesModel'

const engines = [{ label: 'MySQL', value: 'mysql' as const }, { label: 'PostgreSQL', value: 'pg' as const }, { label: '备份管理', value: 'backup' as const }]

export default function DatabasesPage() {
  const model = useDatabasesModel()
  const backupOptions = [
    ...model.mysqlData.dbs.map((db) => ({ value: `mysql:${db.name}`, label: `${db.name}（MySQL）` })),
    ...model.pgData.dbs.map((db) => ({ value: `pg:${db}`, label: `${db}（PG）` }))
  ]
  const backupColumns: DataTableColumn<BackupFile>[] = [
    { key: 'file', header: '文件', width: 300, cell: (row) => <span className="font-mono">{row.file}</span> },
    { key: 'size', header: '大小', width: 110, align: 'end', cell: (row) => <span className="font-mono">{fmtSize(row.size)}</span> },
    { key: 'time', header: '时间', width: 180, cell: (row) => <span className="font-mono text-muted">{row.time}</span> },
    { key: 'actions', header: '操作', width: 150, align: 'end', cell: (row) => <div className="flex justify-end gap-1"><Button type="text" size="sm" onClick={() => model.downloadBackup(row)}>下载</Button><Button type="danger-ghost" size="sm" onClick={() => void model.deleteBackup(row)}>删除</Button></div> }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader title="数据库" description="连接配置、数据库与用户管理、定时备份" actions={<Segmented options={engines} value={model.engine} onChange={model.changeEngine} />} />

      {model.engine === 'mysql' || model.engine === 'pg' ? <EnginePanel model={model} selected={model.engine} /> : null}

      {model.engine === 'backup' ? <Panel title="数据库备份" description="选择库后立即 dump；计划任务可定时自动备份" icon={Folder} actions={<div className="flex items-center gap-2"><StatusPill label={model.svc.label} tone={model.svc.tone} /><Button size="sm" icon={RefreshCw} onClick={() => void model.loadBackups()}>刷新列表</Button></div>}>
        <div className="flex flex-wrap items-center gap-3">
          <SelectField filterable className="w-[320px]" options={backupOptions} value={model.backupDb} onChange={(value) => model.setBackupDb(String(value))} placeholder="选择要备份的数据库" />
          <Button type="primary" loading={model.backupRunning} onClick={() => void model.runBackup()}>立即备份</Button>
        </div>
        <DataTable columns={backupColumns} rows={model.backupFiles} rowKey={(row) => row.file} loading={model.bkLoading} emptyTitle="暂无备份" emptyDescription="选择数据库后点击「立即备份」，dump 为 gzip 压缩 SQL。" ariaLabel="数据库备份" />
        <Alert tone="neutral">备份文件存于服务器 data/backups/ 目录，dump 经 gzip 压缩；计划任务可定时自动备份。</Alert>
      </Panel> : null}
    </main>
  )
}

function EnginePanel({ model, selected }: { model: ReturnType<typeof useDatabasesModel>; selected: 'mysql' | 'pg' }) {
  const isMySQL = selected === 'mysql'
  const config = isMySQL ? model.mysql : model.pg
  const setConfig = isMySQL ? model.setMySQL : model.setPG
  const missing = isMySQL ? model.mysqlMissing : model.pgMissing
  const data = isMySQL ? model.mysqlData : model.pgData
  const update = <K extends keyof DBConfig>(key: K, value: DBConfig[K]) => setConfig((current) => ({ ...current, [key]: value }))
  const mysqlColumns: DataTableColumn<{ name: string }>[] = [{ key: 'name', header: '库名', cell: (row) => <span className="font-mono">{row.name}</span> }, { key: 'actions', header: '操作', width: 96, align: 'end', cell: (row) => <Button type="danger-ghost" size="sm" onClick={() => void model.dropDb('mysql', row.name)}>删除</Button> }]
  const mysqlUserColumns: DataTableColumn<MySQLUser>[] = [
    { key: 'user', header: '用户', cell: (row) => <span className="font-mono">{row.user}</span> },
    { key: 'host', header: '主机', width: 140, cell: (row) => <span className="font-mono">{row.host}</span> },
    { key: 'actions', header: '操作', width: 96, align: 'end', cell: (row) => <Button type="danger-ghost" size="sm" onClick={() => void model.dropUser('mysql', row)}>删除</Button> }
  ]
  const pgDbColumns: DataTableColumn<string>[] = [{ key: 'name', header: '库名', cell: (row) => <span className="font-mono">{row}</span> }, { key: 'actions', header: '操作', width: 96, align: 'end', cell: (row) => <Button type="danger-ghost" size="sm" onClick={() => void model.dropDb('pg', row)}>删除</Button> }]
  const pgUserColumns: DataTableColumn<string>[] = [{ key: 'name', header: '角色', cell: (row) => <span className="font-mono">{row}</span> }, { key: 'actions', header: '操作', width: 96, align: 'end', cell: (row) => <Button type="danger-ghost" size="sm" onClick={() => void model.dropUser('pg', row)}>删除</Button> }]
  const databaseCount = isMySQL ? (data as typeof model.mysqlData).dbs.length : (data as typeof model.pgData).dbs.length
  const userCount = isMySQL ? (data as typeof model.mysqlData).users.length : (data as typeof model.pgData).users.length

  // 未运行提示：左对齐横排（图标 + 文案 + 动作右置），替代旧版居中堆叠布局
  if (missing) return <Panel flush>
    <div className="flex flex-wrap items-start gap-3 px-4 py-5">
      <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-warning-soft text-warning"><DatabaseIcon className="size-5" /></span>
      <div className="min-w-0 flex-1 basis-64">
        <h2 className="text-sm font-semibold text-foreground">{isMySQL ? 'MySQL / MariaDB 未运行' : 'PostgreSQL 未运行'}</h2>
        <p className="mt-1 text-[13px] leading-5 text-muted">探测 {config.host}:{config.port} 无监听（服务未安装或未启动），数据库管理功能暂不可用。</p>
        <p className="mt-1 text-xs leading-5 text-muted">{isMySQL ? 'MySQL 优先（Ubuntu 走官方源；Debian 自动添加 MySQL 官方 APT 仓库），失败可改用 MariaDB。安装后自动修复 root 免密认证并保存连接配置。' : '可通过「软件商店」或系统包管理器安装 PostgreSQL 后，在此保存连接配置。'}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {isMySQL ? <><Button type="primary" loading={model.installingDb === 'mysql'} onClick={() => void model.installDb('mysql')}>一键安装 MySQL（推荐）</Button><Button loading={model.installingDb === 'mariadb'} onClick={() => void model.installDb('mariadb')}>安装 MariaDB（备选）</Button></> : null}
        <Button size="sm" onClick={() => void model.openConfig()}>打开连接配置并重新探测</Button>
        <Button type="danger-ghost" loading={model.installingDb === 'uninstall'} onClick={() => void model.uninstallDb(isMySQL ? 'mysql' : 'postgresql')}>卸载 / 清理残留</Button>
      </div>
    </div>
  </Panel>

  return <>
    <Panel title="连接配置" description="主机 / 端口 / 账号，保存后立即生效" icon={Settings} actions={<div className="flex items-center gap-2"><StatusPill label={model.svc.label} tone={model.svc.tone} /><Button size="sm" onClick={() => void model.saveCfg(selected)}>保存配置</Button><Button size="sm" type="primary" onClick={() => void model.testConn(selected)}>测试连接</Button></div>}>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <FormField label="主机"><Input className="w-36" value={config.host} onChange={(value) => update('host', value)} /></FormField>
        <FormField label="端口"><NumberField className="w-32" value={config.port} min={1} max={65535} onChange={(value) => update('port', value)} /></FormField>
        <FormField label="用户"><Input className="w-36" value={config.user} onChange={(value) => update('user', value)} /></FormField>
        <FormField label="密码"><PasswordInput className="w-44" value={config.password} onChange={(value) => update('password', value)} /></FormField>
      </div>
    </Panel>
    <div className="flex flex-wrap items-center gap-2 rounded-2xl bg-surface shadow-[var(--card-shadow)] p-3">
      <Button size="sm" onClick={() => void model.createUser(selected)}>创建用户</Button>
      <Button size="sm" onClick={() => void model.grant(selected)}>授权用户到库</Button>
      <div className="ml-auto flex flex-wrap gap-2">
        <DropdownMenu trigger={<>更多<ChevronDown className="size-3" /></>} items={[{ id: 'uninstall', label: isMySQL ? '卸载 MySQL/MariaDB' : '卸载 PostgreSQL', variant: 'danger', disabled: model.installingDb === 'uninstall' }]} onAction={() => void model.uninstallDb(isMySQL ? 'mysql' : 'postgresql')} />
        <Button size="sm" type="primary" onClick={() => void model.createDb(selected)}>创建数据库</Button>
        <Button size="sm" icon={RefreshCw} onClick={() => void model.loadData(selected)}>刷新</Button>
      </div>
    </div>
    <div className="grid min-w-0 gap-4 xl:grid-cols-2">
      <Panel title="数据库" description={`${databaseCount} 个库`} icon={DatabaseIcon} flush>
        {isMySQL ? <DataTable columns={mysqlColumns} rows={(data as typeof model.mysqlData).dbs} rowKey={(row) => row.name} loading={model.dataLoading} emptyTitle="暂无数据库" ariaLabel="数据库列表" /> : <DataTable columns={pgDbColumns} rows={(data as typeof model.pgData).dbs} rowKey={String} loading={model.dataLoading} emptyTitle="暂无数据库" ariaLabel="数据库列表" />}
      </Panel>
      <Panel title={isMySQL ? '用户' : '角色'} description={`${userCount} 个${isMySQL ? '用户' : '角色'}`} icon={UserRound} flush>
        {isMySQL ? <DataTable columns={mysqlUserColumns} rows={(data as typeof model.mysqlData).users} rowKey={(row) => `${row.user}@${row.host}`} loading={model.dataLoading} emptyTitle="暂无用户" ariaLabel="数据库用户" /> : <DataTable columns={pgUserColumns} rows={(data as typeof model.pgData).users} rowKey={String} loading={model.dataLoading} emptyTitle="暂无角色" ariaLabel="数据库用户" />}
      </Panel>
    </div>
  </>
}
