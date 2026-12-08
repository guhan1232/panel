import { Switch } from '@heroui/react/switch'
import { Copy, FileText, Monitor, Store } from 'lucide-react'
import type { ReactNode } from 'react'
import { ChevronDown, Download, Plus, RefreshCw, Search, Server } from '../../app/icons'
import {
  Alert, Button, CardPager, CodeBlock, DataTable, Dialog, Drawer, DrawerFooter, DropdownMenu, EmptyState, FormField,
  Input, LoadingMask, PageHeader, Panel, PasswordInput, Segmented, SelectField, StatusPill, TextAreaField, useCardPager,
  type DataTableColumn, type DropdownMenuItem
} from '../../components/kit'
import { fmtTime } from '../../utils'
import {
  composerSelectOptions, isSecretParam, kindLabel, paramOptions, peclSelectOptions, pypiSelectOptions,
  registrySelectOptions, rtModeOptions, sourceLabel, useSoftStoreModel,
  type AppInstanceRow, type AppSourceRow, type RuntimeInstalled, type StoreTab
} from './useSoftStoreModel'

// 旧 UiChip 等价：小号描边徽标（default=中性灰 / ok=成功绿），mono 用等宽字体
function Chip({ children, mono, tone = 'default' }: { children: ReactNode; mono?: boolean; tone?: 'default' | 'ok' }) {
  return (
    <span
      className={`inline-flex h-[22px] shrink-0 items-center gap-1 whitespace-nowrap rounded-[3px] border px-2 text-xs ${
        tone === 'ok' ? 'border-success/30 bg-success-soft text-success' : 'border-separator bg-surface-secondary text-foreground/80'
      }${mono ? ' font-mono text-[11px]' : ''}`}
    >
      {children}
    </span>
  )
}

// 旧 .store-sec：抽屉/弹窗内的表单分区标题（下划线分隔）
function Sec({ title, action, children }: { title: ReactNode; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <div className="flex items-center justify-between gap-2 border-b border-separator pb-1.5 text-xs font-semibold text-muted">
        <span>{title}</span>
        {action}
      </div>
      {children}
    </div>
  )
}

// 旧 .store-card：目录卡片（发丝线 + hover 边框加深，不加阴影）
function StoreCard({ children }: { children: ReactNode }) {
  return <article className="flex min-w-0 flex-col gap-2 rounded-2xl bg-surface shadow-[var(--card-shadow)] p-3 hover:border-field-border">{children}</article>
}

function CardHead({ icon, children }: { icon: string; children: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-2">
      <span className="grid size-[34px] shrink-0 place-items-center rounded bg-surface-tertiary text-base font-semibold leading-none text-foreground/80">{icon}</span>
      {children}
    </div>
  )
}

function CardTitle({ name, version }: { name: ReactNode; version?: ReactNode }) {
  return (
    <div className="flex min-w-0 items-baseline gap-1.5">
      <b className="min-w-0 truncate text-sm font-semibold">{name}</b>
      {version != null && version !== '' ? <span className="shrink-0 font-mono text-[11px] text-muted">{version}</span> : null}
    </div>
  )
}

function CardDesc({ text }: { text: ReactNode }) {
  return <p className="m-0 line-clamp-2 min-h-[38px] text-xs leading-relaxed text-foreground/80">{text}</p>
}

export default function SoftStorePage() {
  const model = useSoftStoreModel()

  // 卡片网格前端分页：一页 18 个；关键词/分类/来源筛选变化时回第 1 页
  const appsPager = useCardPager(model.filteredTemplates.length)
  const scriptsPager = useCardPager(model.customScripts.length)
  const rtPager = useCardPager(model.filteredRuntimes.length)

  const storeTabs: Array<{ value: StoreTab; label: string }> = [
    { value: 'apps', label: `应用商店（${model.templates.length}）` },
    { value: 'scripts', label: `脚本管理（${model.customScripts.length}）` },
    { value: 'sources', label: `应用源（${model.appSources.length}）` },
    { value: 'runtime', label: `运行环境（${model.runtimes.length}）` },
    { value: 'installed', label: `已安装（${model.apps.length}）` }
  ]

  const procItems: DropdownMenuItem[] = [
    { id: 'start', label: '启动' },
    { id: 'stop', label: '停止' },
    { id: 'restart', label: '重启' }
  ]

  const sourceColumns: DataTableColumn<AppSourceRow>[] = [
    {
      key: 'name', header: '源', width: 220, cell: (row) => (
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-1">
            <b>{row.name}</b>
            {row.builtin ? <StatusPill label="内置" tone="neutral" /> : null}
            <StatusPill label={row.enabled ? '已启用' : '已停用'} tone={row.enabled ? 'ok' : 'neutral'} />
            {row.err ? <StatusPill label="刷新失败" tone="danger" /> : null}
          </div>
          {row.err ? <span className="text-xs text-danger">{row.err}</span> : null}
        </div>
      )
    },
    { key: 'url', header: '清单地址', width: 240, cell: (row) => <span className="block max-w-full truncate font-mono" title={row.url}>{row.url}</span> },
    { key: 'count', header: '应用', width: 80, align: 'end', cell: (row) => <span className="font-mono">{row.count}</span> },
    { key: 'updated', header: '更新于', width: 170, cell: (row) => <span className="font-mono">{row.updated || '从未'}</span> },
    {
      key: 'actions', header: '操作', width: 270, align: 'end', cell: (row) => (
        <div className="flex items-center justify-end gap-1">
          <Switch isSelected={!!row.enabled} onChange={(value) => void model.toggleSource(row, value)} aria-label={`启用 ${row.name}`}>
            <Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content>
          </Switch>
          <Button size="sm" loading={model.refreshingId === row.id} onClick={() => void model.refreshSource(row)}>刷新</Button>
          <Button size="sm" onClick={() => model.openSrcDlg(row)}>编辑</Button>
          {!row.builtin ? <Button size="sm" type="danger-ghost" onClick={() => void model.delSource(row)}>删除</Button> : null}
        </div>
      )
    }
  ]

  const appColumns: DataTableColumn<AppInstanceRow>[] = [
    { key: 'name', header: '实例名', width: 140, cell: (row) => <b>{row.app.name}</b> },
    { key: 'app_key', header: '软件', width: 140, cell: (row) => <span className="font-mono">{row.app.app_key}</span> },
    { key: 'kind', header: '形态', width: 90, cell: (row) => <Chip>{kindLabel(row.app.kind)}</Chip> },
    { key: 'version', header: '版本', width: 110, cell: (row) => <span className="font-mono">{row.app.version || '-'}</span> },
    { key: 'status', header: '状态', width: 180, cell: (row) => <span className="font-mono">{row.status}</span> },
    {
      key: 'login', header: '登录', width: 92, cell: (row) => row.app.login_url
        ? <Button type="text" size="sm" onClick={() => void model.showLogin(row)}>登录信息</Button>
        : <span className="text-muted">—</span>
    },
    { key: 'created_at', header: '安装时间', width: 170, cell: (row) => <span className="font-mono">{fmtTime(row.app.created_at)}</span> },
    {
      key: 'actions', header: '操作', width: 250, align: 'end', cell: (row) => (
        <div className="flex items-center justify-end gap-1">
          {!row.app.tool ? (
            <DropdownMenu trigger={<>进程<ChevronDown className="size-3" /></>} items={procItems} onAction={(id) => void model.act(row, id)} />
          ) : null}
          <Button type="text" size="sm" onClick={() => void model.openUpgrade(row)}>升级</Button>
          <Button type="text" size="sm" onClick={() => void model.viewLogs(row)}>日志</Button>
          <Button type="danger-ghost" size="sm" onClick={() => void model.uninstall(row)}>卸载</Button>
        </div>
      )
    }
  ]

  const versionColumns: DataTableColumn<any>[] = [
    {
      // 版本号为主列：不设 width（弹性吸收剩余空间），发布日期/操作列固定宽贴右
      key: 'version', header: '版本', cell: (row) => (
        <span className="inline-flex items-center gap-1.5">
          <b className="font-mono">{row.version}</b>
          {row.lts ? <Chip mono>LTS</Chip> : null}
        </span>
      )
    },
    ...(model.rtLang?.key === 'nodejs' ? ([
      { key: 'npm', header: 'NPM', width: 90, cell: (row: any) => <span className="font-mono">{row.npm || '-'}</span> },
      { key: 'v8', header: 'V8', width: 110, cell: (row: any) => <span className="font-mono">{row.v8 || '-'}</span> }
    ] as DataTableColumn<any>[]) : []),
    { key: 'date', header: '发布日期', width: 120, cell: (row) => <span className="font-mono">{row.date || '-'}</span> },
    {
      key: 'actions', header: '操作', width: 110, align: 'end', cell: (row) => (
        <Button size="sm" type="primary" loading={model.installingVer === row.version} onClick={() => void model.installVer(row)}>安装</Button>
      )
    }
  ]

  const rtInstalledColumns: DataTableColumn<RuntimeInstalled>[] = [
    { key: 'version', header: '版本', cell: (row) => <span className="font-mono">{row.version}</span> },
    { key: 'default', header: '默认', width: 80, cell: (row) => (row.is_default ? <Chip tone="ok">默认</Chip> : <span className="text-muted">-</span>) },
    { key: 'dir', header: '软件路径', cell: (row) => <span className="block max-w-full truncate font-mono" title={row.dir}>{row.dir}</span> },
    { key: 'created_at', header: '安装时间', width: 170, cell: (row) => <span className="font-mono">{fmtTime(row.created_at)}</span> },
    {
      key: 'actions', header: '操作', width: 170, align: 'end', cell: (row) => (
        <div className="flex items-center justify-end gap-1">
          <Button
            type="text" size="sm"
            disabled={!!row.is_default || model.rtLang?.key === 'php'}
            onClick={() => void model.setDefault(row)}
          >设为默认</Button>
          <Button type="danger-ghost" size="sm" onClick={() => void model.rmRuntime(row)}>卸载</Button>
        </div>
      )
    }
  ]

  return (
    <main className="relative flex min-w-0 flex-col gap-4">
      <PageHeader title="软件商店" description="浏览软件模板、安装多版本运行时，并在统一工作区管理已部署实例与下载来源。" />

      {/* 顶部命令栏：搜索 + 分类/来源过滤 + 全局动作 */}
      <Panel dense>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted" />
              <Input
                className="w-[260px] pl-8"
                value={model.keyword}
                onChange={(value) => { model.setKeyword(value); appsPager.reset(); rtPager.reset() }}
                placeholder="搜索软件、脚本或运行时"
                aria-label="搜索软件、脚本或运行时"
              />
            </div>
            {model.storeTab === 'apps' ? (
              <>
                <Segmented options={model.catOptions} value={model.catFilter} onChange={(value) => { model.setCatFilter(value); appsPager.reset() }} />
                <Segmented options={model.sourceFilterOptions} value={model.sourceFilter} onChange={(value) => { model.setSourceFilter(value); appsPager.reset() }} />
              </>
            ) : null}
          </div>
          <div className="flex items-center gap-1">
            {model.storeTab === 'apps' ? <Button size="sm" type="ghost" onClick={() => model.openScriptDlg()}>上传脚本</Button> : null}
            {model.storeTab === 'sources' ? <Button size="sm" type="primary" onClick={() => model.openSrcDlg()}>添加仓库源</Button> : null}
            <Button size="sm" loading={model.refreshing} icon={RefreshCw} onClick={() => void model.refreshAllSources()}>刷新</Button>
          </div>
        </div>
      </Panel>

      <Segmented value={model.storeTab} onChange={(value) => model.setStoreTab(value)} options={storeTabs} />

      {/* ============ Tab 1 应用商店 ============ */}
      {model.storeTab === 'apps' ? (
        <Panel
          title="软件目录"
          description="内置应用、仓库托管脚本与本地三方脚本包一键安装；容器类见 Docker 页，系统包可选镜像源。"
          icon={Store}
          actions={<StatusPill label={`显示 ${model.filteredTemplates.length} / ${model.templates.length}`} tone="neutral" />}
        >
          {model.filteredTemplates.length ? (
            <div className="grid min-w-0 gap-4 [grid-template-columns:repeat(auto-fill,minmax(240px,1fr))]">
              {appsPager.slice(model.filteredTemplates).map((t) => (
                <StoreCard key={String(t.key)}>
                  <CardHead icon={t.icon || (t.name || '?').slice(0, 1)}><Chip>{sourceLabel(t)}</Chip></CardHead>
                  <CardTitle name={t.name} version={t.version ? `v${t.version}` : undefined} />
                  <div className="flex flex-wrap items-center gap-1">
                    <Chip>{kindLabel(t.kind)}</Chip>
                    {t.category ? <Chip>{t.category}</Chip> : null}
                  </div>
                  <CardDesc text={t.desc || '（暂无描述）'} />
                  <div className="mt-auto flex items-center gap-2 pt-1">
                    <Button type="primary" block className="min-w-0 flex-1" onClick={() => void model.openInstall(t)}>安装</Button>
                    {t.source === 'local' ? (
                      <Button onClick={() => void model.editScript(String(t.key).replace('custom:', ''))}>编辑</Button>
                    ) : null}
                  </div>
                </StoreCard>
              ))}
            </div>
          ) : (
            <EmptyState compact title="没有匹配的软件" description="试试更换关键词、切换分类，或到「脚本管理」上传自己的脚本包。" />
          )}
          <CardPager pager={appsPager} />
        </Panel>
      ) : null}

      {/* ============ Tab 2 脚本管理 ============ */}
      {model.storeTab === 'scripts' ? (
        <Panel
          title="三方脚本包"
          description="上传自带元数据与参数声明的 bash 脚本包，出现在「应用商店」可直接安装；直接运行会留痕可查日志。"
          icon={FileText}
          actions={<Button size="sm" type="primary" onClick={() => model.openScriptDlg()}>上传脚本包</Button>}
        >
          {model.customScripts.length ? (
            <div className="grid min-w-0 gap-4 [grid-template-columns:repeat(auto-fill,minmax(240px,1fr))]">
              {scriptsPager.slice(model.customScripts).map((s) => (
                <StoreCard key={s.name}>
                  <CardHead icon={s.icon || (s.title || s.name).slice(0, 1)}><Chip mono>{s.name}</Chip></CardHead>
                  <CardTitle name={s.title || s.name} version={s.version ? `v${s.version}` : undefined} />
                  <div className="flex flex-wrap items-center gap-1">
                    {s.category ? <Chip>{s.category}</Chip> : null}
                    <Chip>{`${(s.params || []).length} 个参数`}</Chip>
                  </div>
                  <CardDesc text={s.desc || s.head || 'bash 脚本'} />
                  <div className="mt-auto flex flex-wrap items-center gap-2 pt-1">
                    <Button
                      size="sm" type="primary"
                      onClick={() => void model.openInstall({ key: 'custom:' + s.name, name: s.title || s.name, desc: s.desc, kind: 'script', params: s.params })}
                    >安装</Button>
                    <Button size="sm" onClick={() => void model.editScript(s.name)}>编辑</Button>
                    <Button size="sm" type="text" onClick={() => void model.viewScriptLog(s.name)}>日志</Button>
                    <Button size="sm" type="danger-ghost" onClick={() => void model.delScript(s.name)}>删除</Button>
                  </div>
                </StoreCard>
              ))}
            </div>
          ) : (
            <EmptyState compact title="还没有脚本包" description="点击右上角「上传脚本包」：填写名称、描述、参数声明并粘贴 bash 内容。" />
          )}
          <CardPager pager={scriptsPager} />

          <Alert tone="neutral">
            脚本以 bash 在面板服务器执行（限时 30 分钟，环境变量注入 PANEL_APP_NAME）；参数以「双花括号包裹参数名」占位符替换进脚本，安装时按声明生成表单。
          </Alert>
        </Panel>
      ) : null}

      {/* ============ Tab 3 应用源 ============ */}
      {model.storeTab === 'sources' ? (
        <>
          <Panel
            title="仓库源"
            description="从 git 仓库清单（catalog.json）获取软件安装脚本与源码声明；支持添加任意 http(s) 清单地址，启用后合并进「应用商店」。"
            icon={Server}
            flush
            actions={<Button size="sm" type="primary" onClick={() => model.openSrcDlg()}>添加仓库源</Button>}
          >
            <DataTable
              columns={sourceColumns}
              rows={model.appSources}
              rowKey={(row) => String(row.id)}
              emptyTitle="暂无仓库源"
              emptyDescription="添加仓库源后，清单中的软件会出现在「应用商店」。"
              ariaLabel="仓库源"
            />
            <div className="p-4">
              <Alert tone="info">
                {`清单格式：JSON 裸数组或 {"apps":[...]}；应用声明支持 script（bash 内容或 http(s) 脚本地址）/ native（二进制发行包）/ compose 三类，字段与示例见仓库 docs/catalog.example.json。同名 key 按源顺序先注册者优先。`}
              </Alert>
            </div>
          </Panel>

          <Panel title="GitHub 加速" description="国内服务器直连 GitHub Release 下载常失败；配置 ghproxy 风格加速前缀后，安装 GitHub 类应用（frp / MinIO 等）自动拼接加速。「自动」模式优先使用此处配置；留空 = 不启用，回退内置公共加速源。">
            <div className="flex flex-wrap items-center gap-2">
              <Input
                className="min-w-0 flex-1"
                value={model.ghAccel}
                onChange={model.setGhAccel}
                placeholder="https://your-gh-proxy.example"
                aria-label="GitHub 加速前缀"
                onKeyDown={(event) => { if (event.key === 'Enter') void model.saveGhAccel() }}
              />
              <Button type="primary" loading={model.ghSaving} onClick={() => void model.saveGhAccel()}>保存</Button>
            </div>
            <p className="text-xs leading-relaxed text-muted">
              格式：加速前缀（如 https://ghfast.top），实际下载 = 前缀 + / + 原始 GitHub 地址；保存即生效，无需重启。
            </p>
          </Panel>
        </>
      ) : null}

      {/* ============ Tab 4 运行环境 ============ */}
      {model.storeTab === 'runtime' ? (
        <Panel
          title="运行时环境"
          description="编程语言多版本共存，安装后可切换默认版本并软链到系统路径。"
          icon={Monitor}
          actions={<StatusPill label={`${model.filteredRuntimes.length} 个运行时`} tone="neutral" />}
        >
          {model.filteredRuntimes.length ? (
            <div className="grid min-w-0 gap-4 [grid-template-columns:repeat(auto-fill,minmax(240px,1fr))]">
              {rtPager.slice(model.filteredRuntimes).map((r) => (
                <StoreCard key={r.key}>
                  <CardHead icon={(r.name || '?').slice(0, 1)}><StatusPill label={`${(r.installed || []).length} 个版本`} tone="neutral" /></CardHead>
                  <CardTitle name={r.name} version={r.key} />
                  <CardDesc text={r.desc} />
                  {(r.installed || []).length ? (
                    <div className="flex flex-wrap items-center gap-1">
                      {(r.installed || []).map((i) => (
                        <Chip key={i.id} mono tone={i.is_default ? 'ok' : 'default'}>{i.version}{i.is_default ? '（默认）' : ''}</Chip>
                      ))}
                    </div>
                  ) : null}
                  <div className="mt-auto flex items-center gap-2 pt-1">
                    <Button size="sm" block className="min-w-0 flex-1" onClick={() => model.openRt(r)}>安装 / 管理版本</Button>
                  </div>
                </StoreCard>
              ))}
            </div>
          ) : (
            <EmptyState compact title="没有匹配的运行时" description="更换关键词后再试。" />
          )}
          <CardPager pager={rtPager} />
        </Panel>
      ) : null}

      {/* ============ Tab 5 已安装 ============ */}
      {model.storeTab === 'installed' ? (
        <Panel
          title="实例管理"
          description="启动、停止、重启、升级、查看日志或卸载已安装软件"
          icon={Download}
          flush
          actions={<StatusPill label={`${model.apps.length} 个实例`} tone="neutral" />}
        >
          <DataTable
            columns={appColumns}
            rows={model.apps}
            rowKey={(row) => String(row.app.id)}
            loading={model.loading}
            emptyTitle="还没有安装软件"
            emptyDescription="从「应用商店」选择软件，选择下载源即可安装。"
            ariaLabel="已安装实例"
          />
        </Panel>
      ) : null}

      {/* 安装抽屉 */}
      <Drawer
        open={model.dlg}
        title={`安装 ${model.cur?.name || ''}`}
        width={680}
        onOpenChange={model.setDlg}
        footer={(
          <DrawerFooter onClose={() => model.setDlg(false)}>
            <Button type="primary" loading={model.deploying} onClick={() => void model.deploy()}>安装（下载发行包可能较慢）</Button>
          </DrawerFooter>
        )}
      >
        <Sec title="基本信息">
          <FormField label="实例名称">
            <Input value={model.instName} onChange={model.setInstName} placeholder="如 prod-node" aria-label="实例名称" />
          </FormField>
          {model.cur?.versions?.length && model.cur?.kind !== 'package' ? (
            <FormField label="版本" help={model.versionHelp}>
              <SelectField value={model.instVer} options={model.curVersionOptions} onChange={(value) => model.setInstVer(String(value))} ariaLabel="版本" />
            </FormField>
          ) : null}
          <label className="flex items-start gap-2 text-sm">
            <input
              type="checkbox" className="mt-1" checked={model.openFw} aria-label="在防火墙放行该应用的端口"
              onChange={(event) => model.setOpenFw(event.target.checked)}
            />
            在防火墙放行该应用的端口（默认仅本机回环可达；云服务器另需在安全组放行）
          </label>
        </Sec>

        {model.cur?.kind === 'native' ? (
          <Sec title="下载与安装">
            <FormField label="下载源" help={model.sourceHelp}>
              <SelectField value={model.instSource} options={model.downloadSourceOptions} onChange={(value) => model.setInstSource(String(value))} ariaLabel="下载源" />
            </FormField>
          </Sec>
        ) : null}

        {model.cur?.kind === 'package' ? (
          <Sec title="安装方式">
            {model.cur?.versions?.length ? (
              <FormField
                label="版本（系统镜像源内可用）"
                help="版本列表来自系统镜像源实时查询；默认使用系统推荐版本，也可指定具体版本（apt/dnf 按版本号安装）。"
              >
                <SelectField value={model.instVer} options={model.curVersionOptions} onChange={(value) => model.setInstVer(String(value))} ariaLabel="版本（系统镜像源内可用）" />
              </FormField>
            ) : (
              <p className="text-xs leading-relaxed text-muted">
                经系统镜像源安装（apt/dnf 当前配置的源；系统设置可一键更换国内镜像），由 systemd 托管服务。
              </p>
            )}
          </Sec>
        ) : null}

        {model.visibleParams.length ? (
          <Sec title="参数">
            {model.visibleParams.map((p) => (
              <FormField key={p.key} label={p.label}>
                {(p.options || []).length ? (
                  <SelectField
                    value={model.instParams[p.key] ?? ''}
                    options={paramOptions(p)}
                    onChange={(value) => model.setInstParam(p.key, String(value))}
                    ariaLabel={p.label || p.key}
                  />
                ) : isSecretParam(p.key) ? (
                  <PasswordInput
                    value={model.instParams[p.key] ?? ''}
                    onChange={(value) => model.setInstParam(p.key, value)}
                    placeholder={p.def || ''}
                    aria-label={p.label || p.key}
                  />
                ) : (
                  <Input
                    value={model.instParams[p.key] ?? ''}
                    onChange={(value) => model.setInstParam(p.key, value)}
                    placeholder={p.def || ''}
                    aria-label={p.label || p.key}
                  />
                )}
              </FormField>
            ))}
          </Sec>
        ) : null}
      </Drawer>

      {/* 升级 */}
      <Dialog
        open={model.upDlg}
        title={`升级 ${model.upRow?.app?.name || ''}`}
        width={520}
        okText="开始升级"
        cancelText="取消"
        confirmLoading={model.upRunning}
        onOpenChange={model.setUpDlg}
        onOk={() => void model.doUpgrade()}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <div className="flex min-w-0 flex-col gap-4">
            <FormField label="当前版本">
              <span className="font-mono">{model.upRow?.app?.version || '未记录'}</span>
            </FormField>
            <FormField label="目标版本">
              <SelectField value={model.upVer} options={model.upVersionOptions} placeholder="请选择目标版本" onChange={(value) => model.setUpVer(String(value))} ariaLabel="目标版本" />
            </FormField>
          </div>
          <Alert tone="warn">升级会按所选版本重新安装并重启服务；仓库中不存在该版本时会失败。</Alert>
        </div>
      </Dialog>

      {/* 实例日志 */}
      <Dialog open={model.logDlg} title={`日志 - ${model.logName}`} width={860} showFooter={false} onOpenChange={model.setLogDlg}>
        <CodeBlock code={model.logContent} language={`${model.logName} / logs`} />
      </Dialog>

      {/* 登录信息（脚本应用 PANEL_INFO_* 回显） */}
      <Dialog open={model.loginDlg} title="登录信息" width={560} showFooter={false} onOpenChange={model.setLoginDlg}>
        <div className="flex min-w-0 flex-col gap-3">
          <div className="flex min-w-0 flex-col">
            <div className="flex items-baseline justify-between gap-4 border-b border-separator py-1.5 text-sm last:border-b-0">
              <span className="shrink-0 text-xs text-muted">登录地址</span>
              <span className="flex min-w-0 items-center justify-end gap-1">
                <a href={model.loginRow?.login_url} target="_blank" rel="noopener" className="font-mono text-accent hover:underline">{model.loginRow?.login_url}</a>
                <Button size="sm" icon={Copy} ariaLabel="复制地址" onClick={() => void model.copyLogin(model.loginRow?.login_url, '地址')} />
              </span>
            </div>
            <div className="flex items-baseline justify-between gap-4 border-b border-separator py-1.5 text-sm last:border-b-0">
              <span className="shrink-0 text-xs text-muted">用户名</span>
              <span className="flex min-w-0 items-center justify-end gap-1">
                <span className="font-mono">{model.loginRow?.login_user}</span>
                <Button size="sm" icon={Copy} ariaLabel="复制用户名" onClick={() => void model.copyLogin(model.loginRow?.login_user, '用户名')} />
              </span>
            </div>
            <div className="flex items-baseline justify-between gap-4 border-b border-separator py-1.5 text-sm last:border-b-0">
              <span className="shrink-0 text-xs text-muted">密码</span>
              <span className="flex min-w-0 items-center justify-end gap-1">
                <span className="font-mono">{model.loginRow?.login_pass}</span>
                <Button size="sm" icon={Copy} ariaLabel="复制密码" onClick={() => void model.copyLogin(model.loginRow?.login_pass, '密码')} />
              </span>
            </div>
          </div>
          <Alert tone="info">凭据由安装脚本回显并保存于面板；在应用内修改密码后此处不会自动同步。</Alert>
        </div>
      </Dialog>

      {/* 上传/编辑脚本包 */}
      <Dialog
        open={model.scriptDlg}
        title={model.scriptEditing ? `编辑脚本包 - ${model.scriptForm.name}` : '上传脚本包（bash）'}
        width={760}
        okText="保存"
        cancelText="取消"
        confirmLoading={model.scriptSaving}
        onOpenChange={model.setScriptDlg}
        onOk={() => void model.saveScript()}
      >
        <div className="flex min-w-0 flex-col gap-4">
          <Sec title="从仓库获取">
            <div className="flex flex-wrap items-center gap-2">
              <Input
                className="min-w-0 flex-1"
                value={model.scriptForm.fetchUrl}
                onChange={(value) => model.updateScriptForm({ fetchUrl: value })}
                placeholder="脚本 raw 地址，如 https://cnb.cool/xxx/-/raw/main/scripts/foo.sh"
                aria-label="脚本 raw 地址"
                onKeyDown={(event) => { if (event.key === 'Enter') void model.fetchScript() }}
              />
              <Button loading={model.scriptFetching} onClick={() => void model.fetchScript()}>获取内容</Button>
            </div>
            <p className="text-xs leading-relaxed text-muted">从 git 仓库 raw 链接拉取脚本内容自动填入下方（由面板服务器代理请求，绕过浏览器跨域）。</p>
          </Sec>

          <Sec title="元数据">
            <div className="grid gap-4 sm:grid-cols-2">
              <FormField label="脚本名（key）" required>
                <Input value={model.scriptForm.name} disabled={model.scriptEditing} onChange={(value) => model.updateScriptForm({ name: value })} placeholder="如 init-blog（小写字母数字_-）" />
              </FormField>
              <FormField label="显示名">
                <Input value={model.scriptForm.title} onChange={(value) => model.updateScriptForm({ title: value })} placeholder="默认与脚本名一致" />
              </FormField>
              <FormField label="版本">
                <Input value={model.scriptForm.version} onChange={(value) => model.updateScriptForm({ version: value })} placeholder="1.0.0" />
              </FormField>
              <FormField label="分类">
                <Input value={model.scriptForm.category} onChange={(value) => model.updateScriptForm({ category: value })} placeholder="如 系统工具 / 网站" />
              </FormField>
              <FormField label="图标（emoji 或单字）">
                <Input value={model.scriptForm.icon} onChange={(value) => model.updateScriptForm({ icon: value })} placeholder="如 🚀" />
              </FormField>
              <FormField label="描述">
                <Input value={model.scriptForm.desc} onChange={(value) => model.updateScriptForm({ desc: value })} placeholder="脚本用途说明，显示在商店卡片" />
              </FormField>
            </div>
          </Sec>

          <Sec
            title="参数声明"
            action={<Button type="text" size="sm" icon={Plus} onClick={model.addScriptParam}>添加参数</Button>}
          >
            {model.scriptForm.params.map((p, idx) => (
              <div key={idx} className="flex flex-wrap items-center gap-2">
                <Input className="w-[180px]" value={p.key} onChange={(value) => model.updateScriptParam(idx, { key: value })} placeholder="key（如 db_pass）" aria-label="参数 key" />
                <Input className="w-[220px]" value={p.label ?? ''} onChange={(value) => model.updateScriptParam(idx, { label: value })} placeholder="表单标签" aria-label="参数表单标签" />
                <Input className="w-[160px]" value={p.def ?? ''} onChange={(value) => model.updateScriptParam(idx, { def: value })} placeholder="默认值" aria-label="参数默认值" />
                <Button type="danger-ghost" size="sm" onClick={() => model.removeScriptParam(idx)}>移除</Button>
              </div>
            ))}
            <p className="text-xs leading-relaxed text-muted">安装时按声明生成表单；值以「双花括号包裹 key」占位符替换进脚本内容。</p>
          </Sec>

          <Sec title="脚本内容">
            <TextAreaField
              value={model.scriptForm.content}
              onChange={(value) => model.updateScriptForm({ content: value })}
              rows={12}
              placeholder={'#!/bin/bash\necho hello'}
              className="font-mono"
              aria-label="脚本内容"
            />
          </Sec>

          <Alert tone="warn">脚本将以 bash 在面板服务器执行；保存后即出现在「应用商店」（来源=本地脚本），可带参数一键安装。</Alert>
        </div>
      </Dialog>

      {/* 脚本日志 */}
      <Dialog open={model.scriptLogDlg} title={`脚本日志 - ${model.scriptLogName}`} width={860} showFooter={false} onOpenChange={model.setScriptLogDlg}>
        <CodeBlock code={model.scriptLogContent} language={`${model.scriptLogName} / script log`} />
      </Dialog>

      {/* 添加/编辑仓库源 */}
      <Dialog
        open={model.srcDlg}
        title={model.srcEditing ? `编辑仓库源 - ${model.srcForm.name}` : '添加仓库源'}
        width={640}
        okText="保存"
        cancelText="取消"
        confirmLoading={model.srcSaving}
        onOpenChange={model.setSrcDlg}
        onOk={() => void model.saveSource()}
      >
        <div className="flex min-w-0 flex-col gap-4">
          <FormField label="源名称" required>
            <Input value={model.srcForm.name} onChange={(value) => model.updateSrcForm({ name: value })} placeholder="如 我的应用仓库" />
          </FormField>
          <FormField
            label="仓库地址或清单 URL"
            required
            help="可直接填 git 仓库地址：面板按 CNB/GitLab/GitHub 的 raw 路径约定自动发现 catalog.json；也可填完整清单 URL。保存时立即拉取校验，应用声明支持 script/native/compose 三类。"
          >
            <Input
              value={model.srcForm.url}
              onChange={(value) => model.updateSrcForm({ url: value })}
              placeholder="https://cnb.cool/xxx/yyy（git 仓库，自动发现 catalog.json）或完整清单 URL"
            />
          </FormField>
        </div>
      </Dialog>

      {/* 运行时抽屉 */}
      <Drawer open={model.rtDlg} width={860} title={`运行时版本 - ${model.rtLang?.name || ''}`} onOpenChange={model.setRtDlg}>
        <div className="flex flex-wrap items-center gap-2">
          <SelectField
            className="w-[200px]"
            value={model.rtSource}
            options={model.rtSourceOptions}
            onChange={(value) => { model.setRtSource(String(value)); void model.loadVersions() }}
            ariaLabel="版本下载源"
          />
          <Segmented options={rtModeOptions} value={model.rtFilterMode} onChange={(value) => model.setRtFilterMode(value)} />
          <Input className="w-[150px]" value={model.rtFilter} onChange={model.setRtFilter} placeholder="版本过滤" aria-label="版本过滤" />
          <Button size="sm" icon={RefreshCw} onClick={() => void model.loadVersions()}>更新版本列表</Button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {model.rtLang?.key === 'nodejs' ? (
            <>
              <span className="text-xs text-muted">registry 源</span>
              <SelectField
                className="w-[220px]"
                value={model.npmRegistry}
                options={registrySelectOptions}
                placeholder="未设置"
                onChange={(value) => { model.setNpmRegistry(String(value)); void model.saveRegistry(String(value)) }}
                ariaLabel="npm registry 源"
              />
              {model.rtInstalled.length ? (
                <>
                  <span className="text-xs text-muted">命令行版本</span>
                  <SelectField
                    className="w-[170px]"
                    value={model.defaultInstId}
                    options={model.rtInstalledOptions}
                    onChange={(value) => model.setDefaultById(Number(value))}
                    ariaLabel="命令行默认版本"
                  />
                </>
              ) : null}
            </>
          ) : null}
          {model.rtLang?.key === 'python' ? (
            <>
              <span className="text-xs text-muted">pypi 源</span>
              <SelectField
                className="w-[260px]"
                value={model.pypiIndex}
                options={pypiSelectOptions}
                placeholder="未设置"
                onChange={(value) => { model.setPypiIndex(String(value)); void model.savePypi(String(value)) }}
                ariaLabel="pip 镜像源"
              />
            </>
          ) : null}
          {model.rtLang?.key === 'php' ? (
            <>
              <span className="text-xs text-muted">Composer 源</span>
              <SelectField
                className="w-[220px]"
                value={model.composerUrl}
                options={composerSelectOptions}
                placeholder="未设置"
                onChange={(value) => { model.setComposerUrl(String(value)); void model.saveComposer(String(value)) }}
                ariaLabel="Composer 镜像源"
              />
              {!model.composerInstalled ? (
                <Button size="sm" type="primary" loading={model.composerInstalling} onClick={() => void model.installComposer()}>安装 Composer</Button>
              ) : null}
              <span className="text-xs text-muted">PECL 源</span>
              <SelectField
                className="w-[200px]"
                value={model.peclMirror}
                options={peclSelectOptions}
                placeholder="未设置"
                onChange={(value) => { model.setPeclMirror(String(value)); void model.savePecl(String(value)) }}
                ariaLabel="PECL 镜像源"
              />
            </>
          ) : null}
        </div>

        <div className="max-h-[380px] overflow-y-auto">
          <DataTable
            columns={versionColumns}
            rows={model.filteredVersions}
            rowKey={(row, index) => String(row.version ?? index)}
            loading={model.rtLoading}
            emptyTitle="没有匹配的版本"
            ariaLabel="运行时版本"
          />
        </div>

        <div className="border-b border-separator pb-1.5 text-xs font-semibold text-muted">已安装</div>
        <DataTable
          columns={rtInstalledColumns}
          rows={model.rtInstalled}
          rowKey={(row) => String(row.id)}
          emptyTitle="尚未安装任何版本"
          ariaLabel="已安装运行时"
        />
      </Drawer>

      {/* 页级首屏加载遮罩（旧 v-loading="loading && !booted"） */}
      <LoadingMask active={model.loading && !model.booted} />
    </main>
  )
}
