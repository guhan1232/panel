import { Download, HardDrive, Monitor, RefreshCw, Server, Wrench } from 'lucide-react'
import {
  Alert, Button, DataTable, Dialog, FormField, Input, NumberField, PageHeader, Panel,
  PasswordInput, Segmented, SelectField, StatusPill, TextAreaField, type DataTableColumn
} from '../../components/kit'
import {
  builtinUrlFor, fmtSize, fmtTime, imageMirrorName, imageMirrorOptions, incusAliases, incusRemoteOptions,
  isWinGuest, lxcDists, statusLabel, statusTone, useVirtualizationModel, winVersions,
  type BuiltinImage, type EngineReport, type GateItem, type ImageItem, type ImageMirrorId, type InstItem, type TaskItem
} from './useVirtualizationModel'
import { ConsoleDrawer } from './ConsoleDrawer'

const tabs = [
  { label: '实例', value: 'instances' as const },
  { label: '镜像', value: 'images' as const },
  { label: '任务', value: 'tasks' as const }
]
const engineFilterOptions = [
  { value: '', label: '全部入口' },
  { value: 'lxc', label: 'LXC 容器' },
  { value: 'kvm', label: 'KVM 虚拟机' },
  { value: 'incus', label: 'Incus' }
]
const stateLabels: Record<string, { label: string; tone: 'ok' | 'info' | 'neutral' | 'danger' }> = {
  not_installed: { label: '未安装', tone: 'neutral' },
  installing: { label: '安装中', tone: 'info' },
  installed: { label: '已安装', tone: 'ok' },
  failed: { label: '失败', tone: 'danger' }
}

// GateItems 逐项检测结果展示。
function GateItems({ items }: { items: GateItem[] }) {
  return (
    <div className="flex flex-col gap-1">
      {items.map((it) => (
        <div key={it.key} className="flex items-center justify-between gap-2 text-xs">
          <span className="text-muted">{it.label}</span>
          <span className="flex items-center gap-1.5 font-mono">
            <span className={it.passed ? 'text-success' : 'text-danger'}>{it.actual}</span>
            <span className="text-muted">/ {it.required}</span>
            <StatusPill label={it.passed ? '达标' : '不达标'} tone={it.passed ? 'ok' : 'danger'} />
          </span>
        </div>
      ))}
    </div>
  )
}

export default function VirtualizationPage() {
  const model = useVirtualizationModel()
  const { check } = model

  const instColumns: DataTableColumn<InstItem>[] = [
    { key: 'name', header: '实例', width: 200, cell: (row) => (
      <div className="flex flex-col gap-0.5">
        <b className="font-mono">{row.name}</b>
        <span className="flex gap-1">
          <StatusPill label={row.engine_name} tone={row.engine === 'lxc' ? 'info' : row.engine === 'kvm' ? 'ok' : 'warn'} />
          <StatusPill label={row.type === 'vm' ? '虚拟机' : '容器'} tone="neutral" />
        </span>
      </div>
    ) },
    { key: 'status', header: '状态', width: 100, cell: (row) => <StatusPill label={statusLabel(row.status)} tone={statusTone(row.status)} /> },
    { key: 'spec', header: '规格', width: 190, cell: (row) => (
      <span className="font-mono text-xs">{row.vcpu} 核 / {(row.memory_mb / 1024).toFixed(1)}G / {row.disk_gb}G</span>
    ) },
    { key: 'ips', header: 'IP', width: 150, cell: (row) => <span className="font-mono text-xs">{row.ips.join(', ') || '—'}</span> },
    { key: 'os', header: '系统', width: 150, cell: (row) => <span className="text-xs text-muted">{row.os || '—'}</span> },
    { key: 'updated', header: '同步时间', width: 160, cell: (row) => <span className="font-mono text-xs text-muted">{fmtTime(row.updated_at)}</span> },
    { key: 'actions', header: '操作', width: 340, align: 'end', cell: (row) => {
      const busy = model.busy === `p${row.id}` || model.busy === `d${row.id}` || model.busy === `r${row.id}` || model.busy === `e${row.id}`
      const running = row.status === 'running'
      const exec = model.canExecute
      const admin = model.isAdmin
      return (
        <div className="flex justify-end gap-1">
          {exec && !running ? <Button type="text" size="sm" disabled={busy} onClick={() => void model.power(row, 'start')}>启动</Button> : null}
          {exec && running ? <Button type="text" size="sm" disabled={busy} onClick={() => void model.power(row, 'stop')}>停止</Button> : null}
          {exec && running ? <Button type="text" size="sm" disabled={busy} onClick={() => void model.power(row, 'restart')}>重启</Button> : null}
          {exec && running ? <Button type="danger-ghost" size="sm" disabled={busy} onClick={() => void model.power(row, 'force-stop')}>强停</Button> : null}
          {exec ? <Button type="text" size="sm" icon={Monitor} onClick={() => model.openConsole(row, 'text')}>控制台</Button> : null}
          {exec && row.engine === 'kvm' && running ? <Button type="text" size="sm" onClick={() => model.openConsole(row, 'vnc')}>VNC</Button> : null}
          {/* Windows 装完弹出安装盘：光驱常驻时每次重启都会再次引导进安装器 */}
          {exec && row.engine === 'kvm' ? <Button type="text" size="sm" disabled={busy} title="弹出光驱里的 ISO（Windows 安装完成后执行）" onClick={() => void model.ejectISO(row)}>弹 ISO</Button> : null}
          {exec && row.engine === 'incus' ? <Button type="text" size="sm" disabled={busy} onClick={() => void model.openForwards(row)}>转发</Button> : null}
          {exec ? <Button type="text" size="sm" disabled={busy} onClick={() => {
            const vcpu = row.vcpu || 1
            const memGB = Math.max(0.5, Math.round((row.memory_mb / 1024) * 2) / 2)
            void model.resize(row, vcpu, memGB)
          }}>调整</Button> : null}
          {admin ? <Button type="danger-ghost" size="sm" disabled={busy} onClick={() => void model.removeInst(row)}>删除</Button> : null}
        </div>
      )
    } }
  ]

  const imageColumns: DataTableColumn<ImageItem>[] = [
    { key: 'name', header: '文件名', width: 280, cell: (row) => <b className="font-mono">{row.name}</b> },
    { key: 'kind', header: '类型', width: 100, cell: (row) => <StatusPill label={row.kind === 'iso' ? 'ISO' : row.kind === 'cloud' ? '云镜像' : '模板'} tone="info" /> },
    { key: 'os', header: '系统', width: 140, cell: (row) => <span className="text-muted">{row.os || '—'}</span> },
    { key: 'size', header: '大小', width: 110, align: 'end', cell: (row) => <span className="font-mono">{fmtSize(row.size)}</span> },
    { key: 'source', header: '来源', width: 100, cell: (row) => <span className="text-xs text-muted">{row.source === 'upload' ? '上传' : 'URL'}</span> },
    { key: 'created', header: '时间', width: 160, cell: (row) => <span className="font-mono text-xs text-muted">{fmtTime(row.created_at)}</span> },
    { key: 'actions', header: '操作', width: 110, align: 'end', cell: (row) => (
      <div className="flex justify-end gap-1">
        <Button type="danger-ghost" size="sm" disabled={!model.isAdmin} onClick={() => void model.deleteImage(row)}>删除</Button>
      </div>
    ) }
  ]

  const taskColumns: DataTableColumn<TaskItem>[] = [
    { key: 'target', header: '目标', width: 180, cell: (row) => <b className="font-mono">{row.target}</b> },
    { key: 'action', header: '动作', width: 110, cell: (row) => <StatusPill label={{ install: '安装', uninstall: '卸载', create: '创建', download: '下载' }[row.action] || row.action} tone="info" /> },
    { key: 'step', header: '进度', width: 220, cell: (row) => (
      <span className="flex items-center gap-2 text-xs">
        <span>{row.step}</span>
        <span className="font-mono text-muted">{row.progress}%</span>
      </span>
    ) },
    { key: 'status', header: '状态', width: 100, cell: (row) => <StatusPill
      label={{ running: '进行中', done: '完成', error: '失败', canceled: '已取消' }[row.status] || row.status}
      tone={row.status === 'done' ? 'ok' : row.status === 'error' ? 'danger' : row.status === 'running' ? 'info' : 'neutral'} /> },
    { key: 'start', header: '开始时间', width: 160, cell: (row) => <span className="font-mono text-xs text-muted">{fmtTime(row.start_at)}</span> },
    { key: 'err', header: '错误', width: 220, cell: (row) => <span className="text-xs text-danger">{row.err || ''}</span> },
    { key: 'actions', header: '操作', width: 100, align: 'end', cell: (row) => (
      row.status === 'running' && model.canExecute
        ? <Button type="danger-ghost" size="sm" onClick={() => void model.cancelTask(row.id)}>取消</Button>
        : null
    ) }
  ]

  const fmt = (n: number, digits = 1) => `${n.toFixed(digits)}G`

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="虚拟机与容器"
        description="LXC 容器、KVM 虚拟机与 Incus 三入口：先做环境检测，默认 NAT，不自动建网桥"
        actions={<Segmented options={tabs} value={model.tab} onChange={(value) => model.setTab(value as typeof model.tab)} />}
      />

      {/* 顶部摘要：当前配置、可装/已装入口数、已分配与物理容量（§6.5） */}
      {check ? (
        <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
          <div className="rounded-2xl bg-surface p-3.5 shadow-[var(--card-shadow)]">
            <p className="text-[13px] text-muted">宿主机</p>
            <p className="mt-1.5 font-mono text-lg font-semibold">{check.host.cpu} 核 / {fmt(check.host.mem_total_gb, 0)}</p>
            <p className="mt-0.5 text-xs text-muted">{check.host.os_pretty || `${check.host.os_id} ${check.host.os_ver}`}</p>
          </div>
          <div className="rounded-2xl bg-surface p-3.5 shadow-[var(--card-shadow)]">
            <p className="text-[13px] text-muted">入口（可装 / 已装）</p>
            <p className="mt-1.5 text-2xl font-semibold tabular-nums">{check.max_tier} / {check.installed_count}</p>
            <p className="mt-0.5 text-xs text-muted">同装分档上限 {check.max_tier} 个；建议只装一个入口</p>
          </div>
          <div className="rounded-2xl bg-surface p-3.5 shadow-[var(--card-shadow)]">
            <p className="text-[13px] text-muted">内存分配</p>
            <p className="mt-1.5 text-2xl font-semibold tabular-nums">{fmt(check.running_vm_mem_gb)} / {fmt(check.allocable_mem_gb)}</p>
            <p className="mt-0.5 text-xs text-muted">运行中虚拟机 / 可分配（总内存 − 预留 {fmt(check.reserve_gb)}）</p>
          </div>
          <div className="rounded-2xl bg-surface p-3.5 shadow-[var(--card-shadow)]">
            <p className="text-[13px] text-muted">单台上限（本机一半）</p>
            <p className="mt-1.5 font-mono text-lg font-semibold">{check.max_instance.cpu} 核 / {fmt(check.max_instance.mem_gb)} / {fmt(check.max_instance.disk_gb, 0)}</p>
            <p className="mt-0.5 text-xs text-muted">存储分区剩余 {fmt(check.host.disk_free_gb, 0)} / 总容量 {fmt(check.host.disk_total_gb, 0)}</p>
          </div>
        </div>
      ) : null}

      {/* 入口卡片三张（§6.5）：门槛与能力检测结果、安装或卸载按钮；不满足灰显并写明差在哪 */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
        {(check?.engines || []).filter((e) => e.display || e.kind === 'incus').map((e) => (
          <EngineCard key={e.kind} engine={e} model={model} />
        ))}
      </div>
      {(check?.engines || []).length >= 3 && (check?.engines || []).filter((e) => e.display).length >= 2 ? (
        <Alert tone="warn">同装多个入口的代价：每多一个入口，就多一套网络、一个 dnsmasq、一方在写 iptables。建议只装一个入口。</Alert>
      ) : null}

      {model.tab === 'instances' ? (
        <Panel
          title="实例列表"
          description="三个入口的实例合并展示；实例由引擎守护进程托管，面板重启不影响运行中的实例"
          icon={Server}
          flush
          actions={
            <div className="flex flex-wrap items-center gap-2">
              <SelectField filterable={false} className="w-[150px]" options={engineFilterOptions} value={model.engineFilter} onChange={(value) => { model.setEngineFilter(String(value)); setTimeout(() => void model.loadInstances(), 0) }} />
              <Button size="sm" icon={RefreshCw} onClick={() => { void model.loadInstances(); void model.syncNow() }}>同步</Button>
              <Button size="sm" type="primary" disabled={!model.canExecute || !model.usableEngines.some((e) => e.installed)} onClick={model.openCreate}>创建实例</Button>
            </div>
          }
        >
          {model.activeTasks.length ? (
            <div className="flex flex-col gap-1.5 border-b border-[var(--hr-border)] px-3 py-2">
              {model.activeTasks.map((t) => (
                <div key={t.id} className="flex items-center justify-between gap-2 text-xs">
                  <span className="text-muted">{t.target} · {t.step}</span>
                  <span className="flex items-center gap-2">
                    <span className="h-1.5 w-32 overflow-hidden rounded-full bg-[var(--bg-muted)]">
                      <span className="block h-full rounded-full bg-[var(--accent)] transition-all" style={{ width: `${t.progress}%` }} />
                    </span>
                    <span className="font-mono text-muted">{t.progress}%</span>
                  </span>
                </div>
              ))}
            </div>
          ) : null}
          <DataTable
            columns={instColumns} rows={model.insts} rowKey={(row) => String(row.id)}
            loading={model.instLoading || model.checkLoading}
            emptyTitle="还没有实例" emptyDescription="先安装一个入口，再从镜像创建容器或虚拟机。"
            ariaLabel="实例列表"
          />
        </Panel>
      ) : null}

      {model.tab === 'images' ? (
        <Panel
          title="镜像管理"
          description="ISO 与云镜像：本地上传（流式写盘）、URL 拉取（断点续传、可取消）；ISO 安装与 Windows 引导走 KVM 入口"
          icon={HardDrive}
          flush
          actions={
            <div className="flex flex-wrap gap-2">
              <Button size="sm" icon={RefreshCw} onClick={() => void model.loadImages()}>刷新</Button>
              <Button size="sm" type="primary" disabled={!model.canExecute} onClick={model.openImageDlg}>添加镜像</Button>
            </div>
          }
        >
          <DataTable
            columns={imageColumns} rows={model.images} rowKey={(row) => String(row.id)}
            emptyTitle="还没有镜像" emptyDescription="创建 KVM 虚拟机需要先准备云镜像或 ISO；下方内置云镜像可一键下载。"
            ariaLabel="镜像列表"
          />
          {model.builtinCloud.length ? (
            <div className="border-t border-[var(--hr-border)] px-3 py-2">
              <div className="mb-2 flex flex-wrap items-center gap-x-3 gap-y-2">
                <p className="text-xs text-muted">内置云镜像（先选下载源再点镜像名，国内服务器建议走镜像站）：</p>
                <Segmented
                  options={imageMirrorOptions}
                  value={model.imageMirror}
                  onChange={(value) => model.setImageMirror(value as ImageMirrorId)}
                />
              </div>
              <BuiltinCloudButtons model={model} />
            </div>
          ) : null}
        </Panel>
      ) : null}

      {model.tab === 'tasks' ? (
        <Panel title="任务进度" description="安装、创建、下载等长任务；失败有完整日志，可取消（下载支持断点续传）" icon={Wrench} flush>
          <DataTable
            columns={taskColumns} rows={model.tasks} rowKey={(row) => row.id}
            emptyTitle="暂无任务" emptyDescription="安装入口、创建实例、下载镜像时会在这里显示进度。"
            ariaLabel="任务列表"
          />
        </Panel>
      ) : null}

      {/* ---- 创建向导（§6.5：Segmented 拼步骤） ---- */}
      <Dialog open={model.dlgCreate} title="创建实例" width={620} showFooter={false} onOpenChange={model.setDlgCreate}>
        <FormField label="入口">
          <Segmented
            options={[
              { label: 'LXC 容器', value: 'lxc' },
              { label: 'KVM 虚拟机', value: 'kvm' },
              { label: 'Incus', value: 'incus' }
            ]}
            value={model.createForm.engine}
            onChange={(value) => model.updateCreate('engine', value as typeof model.createForm.engine)}
          />
        </FormField>
        <div className="grid grid-cols-2 gap-2">
          <FormField label="实例名" help="2-64 位小写字母/数字，可含 -_.">
            <Input className="font-mono" value={model.createForm.name} onChange={(value) => model.updateCreate('name', value)} placeholder="如 web1" />
          </FormField>
          {model.createForm.engine === 'incus' ? (
            <FormField label="实例类型">
              <SelectField
                className="w-full"
                options={[{ value: 'container', label: '容器' }, { value: 'vm', label: '虚拟机' }]}
                value={model.createForm.type}
                onChange={(value) => model.updateCreate('type', value as typeof model.createForm.type)}
              />
            </FormField>
          ) : null}
          {model.createForm.engine === 'kvm' ? (
            <FormField label="系统类型" help={isWinGuest(model.createForm.guestOS) ? 'Windows 仅支持 ISO 安装：ISO 请自行从微软官网下载后在「镜像」页上传或 URL 拉取；创建后自动打开 VNC 图形安装界面' : 'Linux 支持 ISO 安装与云镜像导入'}>
              <Segmented
                options={[{ label: 'Linux', value: 'linux' }, { label: 'Windows', value: 'win' }]}
                value={isWinGuest(model.createForm.guestOS) ? 'win' : 'linux'}
                onChange={(value) => {
                  const win = value === 'win'
                  if (win && model.createForm.mode !== 'iso') model.updateCreate('mode', 'iso')
                  model.updateCreate('guestOS', win ? (isWinGuest(model.createForm.guestOS) ? model.createForm.guestOS : 'win10') : '')
                }}
              />
            </FormField>
          ) : null}
          {model.createForm.engine === 'kvm' && isWinGuest(model.createForm.guestOS) ? (
            <FormField label="Windows 版本" help="Win11 / Server 2025 自动配置 UEFI + TPM 2.0（宿主机需已装 ovmf）；磁盘与网卡自动换安装器自带的 SATA / e1000（无 virtio 驱动）">
              <SelectField
                className="w-full"
                options={winVersions}
                value={model.createForm.guestOS}
                onChange={(value) => model.updateCreate('guestOS', String(value))}
              />
            </FormField>
          ) : null}
          {model.createForm.engine === 'kvm' && !isWinGuest(model.createForm.guestOS) ? (
            <FormField label="安装方式" help={model.createForm.mode === 'cloud' ? '云镜像 + cloud-init，无需 ISO 和 VNC' : '从 ISO 安装：创建后自动打开 VNC 图形控制台完成安装'}>
              <SelectField
                className="w-full"
                options={[{ value: 'cloud', label: '云镜像导入' }, { value: 'iso', label: 'ISO 安装' }]}
                value={model.createForm.mode}
                onChange={(value) => model.updateCreate('mode', value as typeof model.createForm.mode)}
              />
            </FormField>
          ) : null}
          {model.createForm.engine === 'lxc' ? (
            <FormField label="发行版">
              <SelectField
                className="w-full"
                options={lxcDists.map((d) => ({ value: `${d.dist}|${d.release}`, label: d.label }))}
                value={`${model.createForm.dist}|${model.createForm.release}`}
                onChange={(value) => { const [dist, release] = String(value).split('|'); model.updateCreate('dist', dist); model.updateCreate('release', release) }}
              />
            </FormField>
          ) : null}
          {model.createForm.engine === 'incus' && model.createForm.type === 'container' || model.createForm.engine === 'incus' ? (
            <FormField label="镜像" help="simplestreams 镜像别名">
              <SelectField
                className="w-full"
                options={incusAliases}
                value={model.createForm.alias}
                onChange={(value) => model.updateCreate('alias', String(value))}
              />
            </FormField>
          ) : null}
          {model.createForm.engine === 'incus' ? (
            <FormField label="SSH 公钥（可选）" help="注入镜像默认账号（debian/ubuntu），实例启动后直接免密 SSH">
              <TextAreaField rows={3} value={model.createForm.sshKeys} onChange={(value) => model.updateCreate('sshKeys', value)} placeholder="ssh-ed25519 AAAA... user@host" />
            </FormField>
          ) : null}
          {model.createForm.engine === 'kvm' ? (
            <FormField label={model.createForm.mode === 'iso' ? 'ISO 镜像' : '云镜像'} help="先在「镜像」页下载或上传">
              <SelectField
                className="w-full"
                options={model.images.filter((img) => img.kind === (model.createForm.mode === 'iso' ? 'iso' : 'cloud')).map((img) => ({ value: img.name, label: `${img.name}（${fmtSize(img.size)}）` }))}
                value={model.createForm.image}
                onChange={(value) => model.updateCreate('image', String(value))}
              />
            </FormField>
          ) : null}
        </div>
        {model.createForm.engine === 'kvm' && model.createForm.mode === 'cloud' ? (
          <>
            <div className="grid grid-cols-2 gap-2">
              <FormField label="账号（cloud-init 注入）"><Input className="font-mono" value={model.createForm.user} onChange={(value) => model.updateCreate('user', value)} /></FormField>
              <FormField label="密码"><PasswordInput value={model.createForm.password} onChange={(value) => model.updateCreate('password', value)} /></FormField>
            </div>
            <FormField label="SSH 公钥（可选）" help="一行一个 OpenSSH 公钥（ssh-ed25519 / ssh-rsa / ecdsa），创建后直接免密 SSH 登录；留空则仅用密码登录">
              <TextAreaField rows={3} value={model.createForm.sshKeys} onChange={(value) => model.updateCreate('sshKeys', value)} placeholder="ssh-ed25519 AAAA... user@host" />
            </FormField>
          </>
        ) : null}
        <div className="grid grid-cols-3 gap-2">
          <FormField label={`CPU 核数（≤ ${check?.max_instance.cpu ?? '—'}）`}>
            <NumberField className="w-full" value={model.createForm.vcpu} min={1} max={check?.max_instance.cpu || 64} onChange={(value) => model.updateCreate('vcpu', value)} />
          </FormField>
          <FormField label={`内存 G（≤ ${check ? Math.floor(check.max_instance.mem_gb) : '—'}）`}>
            <NumberField className="w-full" value={model.createForm.memGB} min={0.5} max={check?.max_instance.mem_gb || 8} onChange={(value) => model.updateCreate('memGB', value)} />
          </FormField>
          <FormField label={`磁盘 G（≤ ${check ? Math.floor(check.max_instance.disk_gb) : '—'}）`}>
            <NumberField className="w-full" value={model.createForm.diskGB} min={5} max={check?.max_instance.disk_gb || 200} onChange={(value) => model.updateCreate('diskGB', value)} />
          </FormField>
        </div>
        <FormField label="网桥（可选）" help="只允许选择宿主机已有的网桥；留空走引擎默认 NAT（实例能出网，外部默认进不来）">
          <Input className="font-mono" value={model.createForm.bridge} onChange={(value) => model.updateCreate('bridge', value)} placeholder="如 lxcbr0 / virbr0 / br0" />
        </FormField>
        <Alert tone="neutral">
          虚拟机内存是实占的：启动时会检查「运行中虚拟机内存之和 ≤ 总内存 − 预留」。CPU 与磁盘允许超分。
        </Alert>
        <div className="flex justify-end gap-2">
          <Button type="text" disabled={model.creating} onClick={() => model.setDlgCreate(false)}>取消</Button>
          <Button type="primary" loading={model.creating} onClick={() => void model.createInstance()}>创建</Button>
        </div>
      </Dialog>

      {/* ---- 设置弹窗：门槛调整（§6.5：门槛调整放在页内设置弹窗，不占菜单） ---- */}
      <Dialog open={model.dlgSettings} title="虚拟化设置（门槛调整）" width={620} showFooter={false} onOpenChange={model.setDlgSettings}>
        <Alert tone="neutral">门槛只是必要条件，还会叠加能力检测（KVM 要能打开 /dev/kvm，LXC 要内核支持）。下限为默认值的一半；单台上限「一半」与 Incus 白名单不可调整。</Alert>
        <div className="grid grid-cols-3 gap-2">
          <FormField label="KVM 门槛 CPU 核"><NumberField className="w-full" value={model.settings.kvm.cpu} min={4} onChange={(value) => model.updateSettings({ kvm: { ...model.settings.kvm, cpu: value } })} /></FormField>
          <FormField label="内存 G"><NumberField className="w-full" value={model.settings.kvm.mem_gb} min={8} onChange={(value) => model.updateSettings({ kvm: { ...model.settings.kvm, mem_gb: value } })} /></FormField>
          <FormField label="磁盘 G"><NumberField className="w-full" value={model.settings.kvm.disk_gb} min={100} onChange={(value) => model.updateSettings({ kvm: { ...model.settings.kvm, disk_gb: value } })} /></FormField>
          <FormField label="LXC 门槛 CPU 核"><NumberField className="w-full" value={model.settings.lxc.cpu} min={4} onChange={(value) => model.updateSettings({ lxc: { ...model.settings.lxc, cpu: value } })} /></FormField>
          <FormField label="内存 G"><NumberField className="w-full" value={model.settings.lxc.mem_gb} min={3} onChange={(value) => model.updateSettings({ lxc: { ...model.settings.lxc, mem_gb: value } })} /></FormField>
          <FormField label="磁盘 G"><NumberField className="w-full" value={model.settings.lxc.disk_gb} min={50} onChange={(value) => model.updateSettings({ lxc: { ...model.settings.lxc, disk_gb: value } })} /></FormField>
          <FormField label="同装分档 每入口核"><NumberField className="w-full" value={model.settings.tier_cpu} min={4} onChange={(value) => model.updateSettings({ tier_cpu: value })} /></FormField>
          <FormField label="同装分档 每入口 G"><NumberField className="w-full" value={model.settings.tier_mem_gb} min={8} onChange={(value) => model.updateSettings({ tier_mem_gb: value })} /></FormField>
          <FormField label="基础预留 G"><NumberField className="w-full" value={model.settings.base_reserve_gb} min={2} onChange={(value) => model.updateSettings({ base_reserve_gb: value })} /></FormField>
        </div>
        <Button type="text" size="sm" onClick={() => model.setShowAdvanced(!model.showAdvanced)}>
          {model.showAdvanced ? '收起高级设置' : '高级设置（入口固定开销 / 存储目录 / 镜像源）'}
        </Button>
        {model.showAdvanced ? (
          <div className="grid grid-cols-2 gap-2">
            <FormField label="libvirt 开销 G"><NumberField className="w-full" value={model.settings.overhead.kvm ?? 0.5} min={0} onChange={(value) => model.updateSettings({ overhead: { ...model.settings.overhead, kvm: value } })} /></FormField>
            <FormField label="lxc 开销 G"><NumberField className="w-full" value={model.settings.overhead.lxc ?? 0.25} min={0} onChange={(value) => model.updateSettings({ overhead: { ...model.settings.overhead, lxc: value } })} /></FormField>
            <FormField label="Incus 开销 G"><NumberField className="w-full" value={model.settings.overhead.incus ?? 1} min={0} onChange={(value) => model.updateSettings({ overhead: { ...model.settings.overhead, incus: value } })} /></FormField>
            <FormField label="存储目录" help="留空 = 面板数据目录下 virt/storage；门槛与容量按该目录所在分区计算">
              <Input className="font-mono" value={model.settings.storage_dir} onChange={(value) => model.updateSettings({ storage_dir: value })} placeholder="如 /data/virt" />
            </FormField>
            <FormField label="Incus 镜像源" help="simplestreams 镜像库；国内服务器选清华镜像可显著加速实例创建（中科大/浙大未收录可用索引，勿选）">
              <SelectField
                className="w-full"
                filterable={false}
                options={[
                  ...incusRemoteOptions,
                  // 既有自定义 remote 不在预设内时兜底展示，避免打开设置就丢配置
                  ...(incusRemoteOptions.some((o) => o.value === model.settings.image_remote) || !model.settings.image_remote
                    ? []
                    : [{ value: model.settings.image_remote, label: `自定义（${model.settings.image_remote}）` }])
                ]}
                value={model.settings.image_remote}
                onChange={(value) => model.updateSettings({ image_remote: String(value) })}
              />
            </FormField>
          </div>
        ) : null}
        <div className="flex justify-between gap-2">
          <Button type="text" onClick={model.restoreDefault}>恢复默认</Button>
          <div className="flex gap-2">
            <Button type="text" disabled={model.savingCfg} onClick={() => model.setDlgSettings(false)}>取消</Button>
            <Button type="primary" loading={model.savingCfg} disabled={!model.isAdmin} onClick={() => void model.saveSettings()}>保存</Button>
          </div>
        </div>
      </Dialog>

      {/* ---- 镜像添加 ---- */}
      <Dialog open={model.dlgImage} title="添加镜像" width={560} showFooter={false} onOpenChange={model.setDlgImage}>
        <FormField label="镜像类型">
          <Segmented options={[{ label: 'ISO（安装盘）', value: 'iso' }, { label: '云镜像（免安装）', value: 'cloud' }]} value={model.imageKind} onChange={(value) => model.setImageKind(value as typeof model.imageKind)} />
        </FormField>
        <FormField
          label="快捷下载（云镜像）"
          help="先选下载源再点镜像名即开始下载；国内服务器建议走镜像站（Debian 收录于中科大、Ubuntu 收录于清华，未收录的源自动禁用）。ISO 请用 URL 拉取或本地上传"
        >
          <div className="flex flex-col gap-2">
            <Segmented
              options={imageMirrorOptions}
              value={model.imageMirror}
              onChange={(value) => model.setImageMirror(value as ImageMirrorId)}
            />
            <BuiltinCloudButtons model={model} />
          </div>
        </FormField>
        <FormField label="从 URL 拉取" help="流式写盘、断点续传、可取消；大文件不占用面板内存">
          <div className="flex gap-2">
            <Input className="flex-1 font-mono" value={model.imageUrl} onChange={model.setImageUrl} placeholder="https://.../debian-12-generic-amd64.qcow2" />
            <Button type="primary" loading={model.pulling} disabled={!model.canExecute} onClick={() => void model.pullImage()}>开始下载</Button>
          </div>
        </FormField>
        <FormField label="本地上传" help="直接流式写入存储目录">
          <input
            type="file" disabled={!model.canExecute || model.pulling}
            onChange={(e) => { const f = e.target.files?.[0]; if (f) void model.uploadImage(f) }}
            className="block w-full text-sm text-muted"
          />
        </FormField>
      </Dialog>

      {/* ---- 端口转发（仅 Incus，§12 第 8 条） ---- */}
      <Dialog open={!!model.dlgForwards} title={model.dlgForwards ? `端口转发 · ${model.dlgForwards.name}` : '端口转发'} width={560} showFooter={false} onOpenChange={(open) => model.setDlgForwards(open ? model.dlgForwards : null)}>
        <Alert tone="neutral">
          Incus 用自带的 proxy 设备：incusd 监听宿主机端口再转进实例，不写防火墙规则。LXC/KVM 的转发需写 DNAT，在后续版本提供。
        </Alert>
        <div className="flex flex-col gap-1.5">
          {model.fwdLoading ? <p className="text-xs text-muted">加载中…</p> : null}
          {!model.fwdLoading && !model.forwards.length ? <p className="text-xs text-muted">还没有转发规则</p> : null}
          {model.forwards.map((f) => (
            <div key={`${f.protocol}-${f.listen_port}`} className="flex items-center justify-between rounded-lg bg-[var(--bg-muted)] px-2.5 py-1.5 text-xs">
              <span className="font-mono">0.0.0.0:{f.listen_port}/{f.protocol} → 127.0.0.1:{f.target_port}</span>
              {model.dlgForwards && model.canExecute ? (
                <Button type="danger-ghost" size="sm" onClick={() => void model.delForward(model.dlgForwards!, f)}>删除</Button>
              ) : null}
            </div>
          ))}
        </div>
        {model.dlgForwards && model.canExecute ? (
          <div className="grid grid-cols-4 items-end gap-2 border-t border-[var(--hr-border)] pt-3">
            <FormField label="宿主机端口"><NumberField className="w-full" value={model.fwdForm.listen_port} min={1024} max={65535} onChange={(value) => model.setFwdForm({ ...model.fwdForm, listen_port: value })} /></FormField>
            <FormField label="实例端口"><NumberField className="w-full" value={model.fwdForm.target_port} min={1} max={65535} onChange={(value) => model.setFwdForm({ ...model.fwdForm, target_port: value })} /></FormField>
            <FormField label="协议">
              <SelectField className="w-full" options={[{ value: 'tcp', label: 'TCP' }, { value: 'udp', label: 'UDP' }]} value={model.fwdForm.protocol} onChange={(value) => model.setFwdForm({ ...model.fwdForm, protocol: String(value) })} />
            </FormField>
            <Button type="primary" onClick={() => void model.addForward()}>添加</Button>
          </div>
        ) : null}
      </Dialog>

      {/* ---- 控制台抽屉（xterm / noVNC） ---- */}
      <ConsoleDrawer model={model} />
    </main>
  )
}

// BuiltinCloudButtons 内置云镜像一键下载：按当前下载源取 URL（官方/清华/中科大），
// 该源未收录的镜像禁用并提示（收录情况来自后端清单，Debian→中科大、Ubuntu→清华）。
function BuiltinCloudButtons({ model }: { model: ReturnType<typeof useVirtualizationModel> }) {
  return (
    <div className="flex flex-wrap gap-2">
      {model.builtinCloud.map((img: BuiltinImage) => {
        const url = builtinUrlFor(img, model.imageMirror)
        return (
          <Button
            key={img.name} size="sm" icon={Download}
            disabled={!url || !model.canExecute}
            title={url ? img.name : `${imageMirrorName(model.imageMirror)}未收录该镜像，请切换下载源`}
            onClick={() => void model.downloadBuiltin(img)}
          >
            {img.name}
          </Button>
        )
      })}
    </div>
  )
}

// EngineCard 入口卡片（§6.5：门槛与能力检测结果、安装或卸载按钮；不满足灰显并写明差在哪）。
function EngineCard({ engine: e, model }: { engine: EngineReport; model: ReturnType<typeof useVirtualizationModel> }) {
  const state = stateLabels[e.state] || stateLabels.not_installed
  const installing = e.state === 'installing'
  return (
    <div className={`rounded-2xl bg-surface p-4 shadow-[var(--card-shadow)] ${!e.display ? 'opacity-60' : ''}`}>
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <b>{e.name}</b>
          <StatusPill label={state.label} tone={state.tone} />
          {e.version ? <span className="font-mono text-xs text-muted">v{e.version}</span> : null}
        </div>
        {model.isAdmin && e.display ? (
          e.installed ? (
            <Button size="sm" type="danger-ghost" loading={model.engineBusy === e.kind} onClick={() => void model.uninstall(e)}>卸载</Button>
          ) : (
            <Button size="sm" type="primary" disabled={installing || !e.usable} loading={model.engineBusy === e.kind} onClick={() => void model.install(e.kind)}>安装</Button>
          )
        ) : null}
      </div>
      <p className="mt-1 text-xs text-muted">
        {e.caps.container ? '容器' : ''}{e.caps.container && e.caps.vm ? ' + ' : ''}{e.caps.vm ? '虚拟机' : ''}
        {' · '}{e.caps.os_list.join(' / ')}
        {' · '}{e.caps.graph_console ? 'VNC 图形控制台' : e.caps.serial_console ? '文本/串口控制台' : ''}
        {e.caps.port_forward ? ' · 端口转发' : ''}
        {e.installed ? ` · ${e.installed_count} 个实例` : ''}
      </p>
      {!e.display ? (
        <Alert tone="neutral">{e.reason}</Alert>
      ) : (
        <div className="mt-2 flex flex-col gap-2">
          <GateItems items={e.items} />
          {!e.usable ? <p className="text-xs text-danger">{e.reason}</p> : null}
        </div>
      )}
    </div>
  )
}