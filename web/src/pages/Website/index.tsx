import { useMemo } from 'react'
import { ChevronDown, Code2, Download, LayoutTemplate, Plus, RefreshCw, Search, ShieldCheck } from 'lucide-react'
import { Switch } from '@heroui/react/switch'
import { Alert, Button, CodeBlock, DataTable, Dialog, Drawer, DropdownMenu, EmptyState, FormField, Input, LoadingMask, PageHeader, Panel, Segmented, SelectField, StatusPill, TextAreaField, type DataTableColumn, type DropdownMenuItem } from '../../components/kit'
import { EChart } from '../../components/kit/EChart'
import { chartPalette, fmtBytes } from '../../utils'
import { REALIP_CUSTOM, realIPPresets, siteTypeLabel, useWebsiteModel, type AccessRow, type Site } from './useWebsiteModel'

const AUTO_CERT = '__auto__'
const backendTypes = [{ id: 'java', name: 'Java' }, { id: 'node', name: 'Node' }, { id: 'go', name: 'Go' }, { id: 'python', name: 'Python' }, { id: 'dotnet', name: '.Net' }, { id: 'other', name: '其他' }]

// Nginx 服务管理下拉：高频操作（重启/重载）外置，其余收纳
const nginxMoreItems: DropdownMenuItem[] = [
  { id: 'start', label: '启动' },
  { id: 'stop', label: '停止' },
  { id: 'configs', label: '配置文件', icon: Code2 },
  { id: 'tpl', label: '默认页面模板', icon: LayoutTemplate },
  { id: 'antimap', label: '反测绘', icon: ShieldCheck },
  { id: 'import', label: '同步系统站点', icon: Search }
]

// 站点行「更多」下拉：日志/备份/流量/请求头/启停/删除 收纳，操作列只留高频按钮
const siteMoreItems = (site: Site): DropdownMenuItem[] => [
  { id: 'log', label: '日志' },
  { id: 'backup', label: '备份' },
  { id: 'traffic', label: '流量' },
  { id: 'realip', label: `请求头${site.real_ip_header ? '（已配置）' : ''}` },
  { id: 'toggle', label: site.enabled ? '停用' : '启用' },
  { id: 'del', label: '删除', variant: 'danger' }
]

const accessModeHint: Record<string, string> = {
  direct: '保存站点后把绑定域名（不含泛域名）的 A 记录指向服务器公网 IP；已存在的 CNAME 会自动移除以避免冲突。',
  cdn: '保存站点 → 开通恒枢云 CDN 站点（回源本机、自动绑定证书）→ 加速域名 CNAME 到 CDN 分配值（自动移除同名 A 记录）。',
  none: '不自动写解析；稍后可在站点行「CDN」弹窗应用配置，或手动到 DNS 服务商添加。'
}

export default function WebsitePage() {
  const model = useWebsiteModel()
  const dnsOptions = model.dnsAccounts.map((account) => ({ value: String(account.id), label: `${account.name}（${model.dnsProviderName(account.provider)}）` }))
  const certOptions = [{ value: '', label: '不启用 SSL' }, { value: AUTO_CERT, label: '自动申请 Let’s Encrypt（DNS-01）' }, ...model.certs.map((cert) => ({ value: cert.domain, label: cert.domain }))]
  const trafficOption = useMemo(() => {
    const palette = chartPalette()
    return {
      tooltip: { trigger: 'axis' as const }, legend: { data: ['请求 PV', '访客 UV'], textStyle: { color: palette.muted } },
      grid: { left: 44, right: 48, top: 32, bottom: 24 },
      xAxis: { type: 'category' as const, data: model.trafficSummary.days || [], axisLabel: { color: palette.muted }, axisLine: { lineStyle: { color: palette.line } } },
      yAxis: [{ type: 'value' as const, axisLabel: { color: palette.muted }, splitLine: { lineStyle: { color: palette.line, type: 'dashed' as const } } }, { type: 'value' as const, axisLabel: { color: palette.muted }, splitLine: { show: false } }],
      series: [
        { name: '请求 PV', type: 'line', smooth: true, data: (model.trafficSummary.series || []).map((item: any) => item.pv), lineStyle: { color: palette.accent }, itemStyle: { color: palette.accent } },
        { name: '访客 UV', type: 'line', smooth: true, yAxisIndex: 1, data: (model.trafficSummary.series || []).map((item: any) => item.uv), lineStyle: { color: palette.success }, itemStyle: { color: palette.success } }
      ]
    }
  }, [model.trafficSummary])
  const columns: DataTableColumn<Site>[] = [
    { key: 'name', header: '站点', width: 170, cell: (site) => <div className="flex flex-col gap-1"><b>{site.name}</b><span className="text-xs text-muted">{siteTypeLabel(site)}</span></div> },
    { key: 'domains', header: '域名', width: 220, cell: (site) => <span className="font-mono text-xs">{site.domains}</span> },
    { key: 'root', header: '根目录 / 上游', width: 220, cell: (site) => <button type="button" className="truncate font-mono text-xs text-accent hover:underline" title={site.root || site.upstream} onClick={() => model.openRoot(site)}>{site.root || site.upstream || '—'}</button> },
    { key: 'ssl', header: 'HTTPS', width: 100, cell: (site) => <StatusPill label={site.ssl_cert ? '已启用' : '未启用'} tone={site.ssl_cert ? 'ok' : 'neutral'} /> },
    { key: 'status', header: '状态', width: 120, cell: (site) => <StatusPill label={site.conf_exists === false ? '配置缺失' : site.enabled ? '运行中' : '已停用'} tone={site.conf_exists === false ? 'danger' : site.enabled ? 'ok' : 'neutral'} /> },
    { key: 'actions', header: '操作', width: 170, align: 'end', cell: (site) => (
      <div className="flex items-center justify-end gap-1">
        <Button type="text" size="sm" onClick={() => model.openEdit(site)}>编辑</Button>
        <Button type="text" size="sm" onClick={() => model.openCdn(site)}>CDN</Button>
        <DropdownMenu trigger={<>更多<ChevronDown className="size-3" /></>} items={siteMoreItems(site)} onAction={(id) => {
          if (id === 'log') model.viewLog(site, 'access')
          else if (id === 'backup') model.openSiteBackup(site)
          else if (id === 'traffic') model.openTraffic(site)
          else if (id === 'realip') model.openHeaders(site)
          else if (id === 'toggle') void model.toggle(site)
          else if (id === 'del') void model.del(site)
        }} />
      </div>
    ) }
  ]
  const accessColumns: DataTableColumn<AccessRow>[] = [{ key: 'domain', header: '域名', cell: (row) => <span className="font-mono">{row.domain}</span> }, { key: 'dns', header: 'DNS', cell: (row) => row.dns }, { key: 'cdn', header: 'CDN', cell: (row) => row.cdn }, { key: 'status', header: '状态', width: 100, cell: (row) => <StatusPill label={row.ok ? '成功' : '失败'} tone={row.ok ? 'ok' : 'danger'} /> }, { key: 'msg', header: '说明', cell: (row) => <span className="text-muted">{row.msg}</span> }]
  const backupColumns: DataTableColumn<any>[] = [{ key: 'file', header: '备份文件', cell: (row) => <span className="font-mono text-xs">{row.file}</span> }, { key: 'size', header: '大小', width: 100, align: 'end', cell: (row) => fmtBytes(row.size) }, { key: 'time', header: '时间', width: 180, cell: (row) => row.time }, { key: 'actions', header: '操作', width: 220, align: 'end', cell: (row) => <div className="flex justify-end gap-1"><Button type="text" size="sm" onClick={() => model.downloadSiteBackup(row)}>下载</Button><Button type="text" size="sm" onClick={() => void model.restoreSiteBackup(row)}>恢复</Button><Button type="danger-ghost" size="sm" onClick={() => void model.deleteSiteBackup(row)}>删除</Button></div> }]
  const ipColumns: DataTableColumn<any>[] = [{ key: 'ip', header: 'IP', cell: (row) => <span className="font-mono">{row.ip}</span> }, { key: 'hits', header: '请求', width: 100, align: 'end', cell: (row) => row.hits }, { key: 'bytes', header: '流量', width: 120, align: 'end', cell: (row) => fmtBytes(row.bytes) }, { key: 'location', header: '归属地', cell: (row) => [row.ip_location?.country, row.ip_location?.province, row.ip_location?.city, row.ip_location?.district].filter(Boolean).join(' ') || '-' }]

  const updateCDN = <K extends keyof typeof model.cdnCfg>(key: K, value: typeof model.cdnCfg[K]) => model.setCDNCfg((current) => ({ ...current, [key]: value }))

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader title="网站管理" description="Nginx 站点、域名解析、SSL、CDN、备份与流量" actions={<div className="flex flex-wrap gap-2"><Button size="sm" icon={RefreshCw} onClick={() => void model.load()}>刷新</Button><Button size="sm" type="primary" icon={Plus} onClick={() => model.openCreate()}>创建站点</Button></div>} />
      {!model.nginx.installed ? <Alert tone="warn" title="Nginx 未安装">安装 Nginx 后才能管理网站。<div className="mt-3"><Button type="primary" loading={model.installing} onClick={() => void model.installNginx()}>一键安装 Nginx</Button></div></Alert> : null}
      <Panel dense actions={<div className="flex flex-wrap items-center gap-2"><StatusPill label={model.nginxLabel} tone={model.nginxTone} /><Button size="sm" disabled={!model.nginx.installed} loading={model.acting === 'restart'} onClick={() => void model.nginxDo('restart')}>重启</Button><Button size="sm" disabled={!model.nginx.installed} loading={model.acting === 'reload'} onClick={() => void model.nginxDo('reload')}>重载</Button><DropdownMenu trigger={<>管理<ChevronDown className="size-3" /></>} triggerDisabled={!model.nginx.installed || !!model.acting} items={nginxMoreItems} onAction={(id) => { if (id === 'configs') model.openConfigs(); else if (id === 'tpl') void model.openPlaceholderTpl(); else if (id === 'antimap') model.openAntimap(); else if (id === 'import') void model.importScan(); else void model.nginxDo(id) }} /></div>}>
        <div className="flex flex-wrap items-center gap-3"><Segmented value={model.seg} onChange={(value) => { model.setSeg(String(value)); model.setSubFilter('') }} options={[{ value: 'all', label: `全部 ${model.catCounts.all || 0}` }, { value: 'html', label: `HTML ${model.catCounts.html || 0}` }, { value: 'php', label: `PHP ${model.catCounts.php || 0}` }, { value: 'proxy', label: `反代 ${model.catCounts.proxy || 0}` }]} />{model.seg === 'proxy' ? <SelectField className="w-40" value={model.subFilter} onChange={(value) => model.setSubFilter(String(value))} options={[{ value: '', label: '全部反代' }, ...backendTypes.map((type) => ({ value: type.id, label: type.name }))]} /> : null}<span className="ml-auto text-xs text-muted">{model.filteredSites.length} 个站点 · CDN {model.cdnTotal} 个绑定</span></div>
      </Panel>
      <Panel flush><DataTable columns={columns} rows={model.filteredSites} rowKey={(site) => String(site.id)} loading={model.loading} emptyTitle="还没有网站" emptyDescription="创建第一个站点，或同步系统已有 Nginx 配置。" ariaLabel="网站列表" /></Panel>

      <Drawer open={model.dlg} title={`${model.form.id ? '编辑' : '创建'}站点${model.form.sub_type ? ' · ' + model.form.sub_type : ''}`} width={900} busy={model.saving} onOpenChange={model.setDlg} footer={<><Button type="text" disabled={model.saving} onClick={() => model.setDlg(false)}>取消</Button><Button type="primary" loading={model.saving} onClick={() => void model.save()}>保存并重载 Nginx</Button></>}>
        <Panel title="基本信息" dense>
          <div className="grid gap-3 sm:grid-cols-2"><FormField label="站点名称"><Input value={model.form.name} onChange={(value) => model.updateForm('name', value)} /></FormField><FormField label="类型"><SelectField value={model.form.type} onChange={(value) => model.updateForm('type', String(value) as Site['type'])} options={[{ value: 'static', label: '静态站' }, { value: 'php', label: 'PHP 站' }, { value: 'proxy', label: '反向代理' }]} /></FormField></div>
          {model.form.type === 'proxy' ? <FormField label="项目类型"><SelectField value={model.form.sub_type} onChange={(value) => model.updateForm('sub_type', String(value))} options={[{ value: '', label: '纯反代' }, ...backendTypes.map((type) => ({ value: type.id, label: type.name }))]} /></FormField> : null}
          <FormField label="绑定域名"><TextAreaField value={model.form.domains} onChange={(value) => model.updateForm('domains', value)} rows={2} className="font-mono" placeholder="example.com, www.example.com" /></FormField>
          {model.form.type !== 'proxy' ? <FormField label="网站根目录" help={model.form.id ? undefined : '留空将自动使用 /www/wwwroot/<站点名称>'}><Input value={model.form.root} onChange={(value) => model.updateForm('root', value)} className="font-mono" placeholder={`/www/wwwroot/${model.form.name || 'example.com'}`} /></FormField> : <FormField label="上游地址"><Input value={model.form.upstream} onChange={(value) => model.updateForm('upstream', value)} className="font-mono" placeholder="http://127.0.0.1:3000" /></FormField>}
          {model.form.type === 'php' ? <FormField label="PHP-FPM Socket"><SelectField value={model.form.php_socket} onChange={(value) => model.updateForm('php_socket', String(value))} options={model.phpOptions.map((option) => ({ value: option.value, label: `PHP ${option.version}` }))} /></FormField> : null}
          {model.form.type === 'proxy' ? <div className="flex flex-col gap-2"><div className="flex items-center justify-between"><span className="text-sm font-medium">附加 location</span><Button size="sm" onClick={() => model.updateForm('extra', [...model.form.extra, { prefix: '', target: '' }])}>添加</Button></div>{model.form.extra.map((location, index) => <div key={index} className="flex gap-2"><Input value={location.prefix} onChange={(value) => model.updateExtra(index, 'prefix', value)} placeholder="/api" className="font-mono" /><Input value={location.target} onChange={(value) => model.updateExtra(index, 'target', value)} placeholder="http://127.0.0.1:8080" className="font-mono" /><Button size="sm" type="danger-ghost" onClick={() => model.updateForm('extra', model.form.extra.filter((_, itemIndex) => itemIndex !== index))}>删除</Button></div>)}</div> : null}
        </Panel>
        <Panel title="域名接入" description="保存站点后自动执行：写解析、开通 CDN 并回源绑定" dense>
          <FormField label="接入方式" help={accessModeHint[model.form.access_mode]}><Segmented value={model.form.access_mode} onChange={(value) => model.updateForm('access_mode', value)} options={[{ value: 'direct', label: '直接接入' }, { value: 'cdn', label: 'CDN 加速（恒枢云）' }, { value: 'none', label: '暂不解析' }]} /></FormField>
          {model.form.access_mode !== 'none' ? <FormField label="DNS 账户" help={model.dnsAccounts.length ? '保存站点后自动按所选方式写解析，结果弹窗逐域名反馈；明细见「域名解析 → 解析日志」。' : '还没有 DNS 账户：到「域名解析」页添加，或选「暂不解析」稍后手动到服务商配置。'}><SelectField value={String(model.form.dns_account_id || '')} onChange={(value) => model.updateForm('dns_account_id', Number(value))} options={dnsOptions} placeholder="选择 DNS 账户" /></FormField> : null}
          {model.form.access_mode === 'cdn' ? <div className="grid gap-3 sm:grid-cols-2"><FormField label="CDN 套餐"><SelectField value={model.cdnPackageValue} onChange={(value) => model.setCDNPackage(String(value))} options={model.cdnPackages.map((item: any) => ({ value: model.pkgOptionValue(item), label: model.pkgLabel(item) }))} /></FormField><FormField label="回源协议"><SelectField value={model.cdnCfg.origin_protocol} onChange={(value) => updateCDN('origin_protocol', String(value))} options={[{ value: 'follow', label: '跟随源站' }, { value: 'http', label: 'HTTP' }, { value: 'https', label: 'HTTPS' }]} /></FormField><FormField label="回源地址"><Input value={model.cdnCfg.origin_addr} onChange={(value) => updateCDN('origin_addr', value)} placeholder="服务器 IP 或域名" /></FormField><FormField label="强制 HTTPS"><Switch isSelected={model.cdnCfg.force_https} onChange={(value) => updateCDN('force_https', value)}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>{model.cdnCfg.force_https ? '开启' : '关闭'}</Switch.Content></Switch></FormField>{!model.cdnStatus.valid ? <div className="sm:col-span-2"><Alert tone="warn">CDN API 密钥未配置或已失效。<Button size="sm" className="ml-2" onClick={model.goCdnSetting}>前往配置</Button></Alert></div> : null}</div> : null}
        </Panel>
        <Panel title="SSL 证书" dense>
          <FormField label="证书"><SelectField value={model.form.ssl_cert} onChange={(value) => model.updateForm('ssl_cert', String(value))} options={certOptions} /></FormField>
          {model.form.ssl_cert === AUTO_CERT ? <FormField label="ACME 邮箱" help="用于 Let’s Encrypt 账户注册与到期通知"><Input value={model.certEmail} onChange={model.setCertEmail} placeholder="admin@example.com" /></FormField> : null}
          <FormField label="强制 HTTPS"><Switch isSelected={model.form.force_https} onChange={(value) => model.updateForm('force_https', value)}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>{model.form.force_https ? '开启' : '关闭'}</Switch.Content></Switch></FormField>
        </Panel>
      </Drawer>

      <Dialog open={model.logDlg} title={`${model.logSite} · ${model.logType === 'access' ? '访问日志' : '错误日志'}`} width={900} showFooter={false} onOpenChange={model.setLogDlg}>
        <div className="mb-2 flex flex-wrap items-center gap-2">
          <span className="truncate font-mono text-xs text-muted" title={`/var/log/nginx/clupanel_${model.logSite}.${model.logType}.log`}>clupanel_{model.logSite}.{model.logType}.log</span>
          <div className="ml-auto flex gap-2">
            <Button size="sm" icon={RefreshCw} loading={model.logLoading} onClick={model.refreshLog}>刷新</Button>
            <Button size="sm" icon={Download} onClick={model.downloadLog}>下载日志</Button>
          </div>
        </div>
        <CodeBlock code={model.logContent} className="max-h-[60vh]" />
      </Dialog>
      <Dialog open={model.tplDlg} title="默认页面模板" width={900} okText="保存" confirmLoading={model.tplSaving} onOpenChange={model.setTplDlg} onOk={() => void model.savePlaceholderTpl()}>
        <Alert tone="info" title="仅对之后新建的静态 / PHP 站点生效">自定义模板将在创建站点时写入 index.html 与 404.html；目标已存在同名文件时绝不覆盖。留空使用内置默认模板（404 内置默认已接入腾讯公益 404）。</Alert>
        <div className="mt-3 flex flex-col gap-3">
          <FormField label="index.html 模板"><TextAreaField value={model.tplIndexHTML} onChange={model.setTplIndexHTML} rows={13} className="font-mono text-xs" placeholder="留空使用内置默认模板" /></FormField>
          <FormField label="404.html 模板"><TextAreaField value={model.tpl404HTML} onChange={model.setTpl404HTML} rows={13} className="font-mono text-xs" placeholder="留空使用内置默认模板（腾讯公益 404）" /></FormField>
          <div><Button size="sm" type="danger-ghost" onClick={model.resetPlaceholderTpl}>清空并恢复内置默认</Button></div>
        </div>
      </Dialog>
      <Dialog open={model.confDlg} title="Nginx 配置文件" width={820} showFooter={false} onOpenChange={model.setConfDlg}>
        <div className="relative overflow-hidden rounded-2xl bg-surface shadow-[var(--card-shadow)]">
          <div className="flex items-center gap-3 border-b border-separator px-4 py-2 text-xs text-muted">
            <span className="min-w-0 flex-1">文件</span>
            <span className="w-44 shrink-0">目录</span>
            <span className="w-16 shrink-0 text-end">大小</span>
            <span className="w-40 shrink-0">修改时间</span>
            <span className="w-20 shrink-0">来源</span>
            <span className="w-14 shrink-0 text-end">操作</span>
          </div>
          {(model.confList || []).map((row: any) => (
            <div key={`${row.dir}/${row.file}`} className="flex items-center gap-3 border-b border-separator/60 px-4 py-2.5 hover:bg-surface-secondary/50 last:border-b-0">
              <span className="min-w-0 flex-1 truncate font-mono" title={row.file}>{row.file}</span>
              <span className="w-44 shrink-0 truncate font-mono text-xs text-muted" title={row.dir}>{row.dir}</span>
              <span className="w-16 shrink-0 text-end text-xs">{fmtBytes(row.size)}</span>
              <span className="w-40 shrink-0 truncate text-xs">{row.time || '-'}</span>
              <span className="w-20 shrink-0">{row.managed ? <StatusPill label="面板生成" tone="info" /> : <span className="text-xs text-muted">自定义</span>}</span>
              <span className="w-14 shrink-0 text-end"><Button size="sm" type="text" onClick={() => void model.editConf(row)}>编辑</Button></span>
            </div>
          ))}
          {!model.confLoading && (model.confList || []).length === 0 ? <div className="p-2"><EmptyState title="没有配置文件" compact /></div> : null}
          <LoadingMask active={!!model.confLoading} />
        </div>
      </Dialog>
      <Dialog open={model.confEditDlg} title={`编辑 ${model.confEditFile.file || ''}`} width={900} okText="保存并重载" confirmLoading={model.confSaving} onOpenChange={model.setConfEditDlg} onOk={() => void model.saveConf()}>
        <div className="mb-2 flex flex-wrap items-center gap-2">
          {model.confEditFile.dir ? <span className="truncate font-mono text-xs text-muted" title={`${model.confEditFile.dir}/${model.confEditFile.file}`}>{model.confEditFile.dir}/{model.confEditFile.file}</span> : null}
          {model.confEditFile.managed ? <StatusPill label="面板生成" tone="info" /> : null}
          <span className="ml-auto text-xs text-muted">保存时自动 nginx -t 校验，失败自动回滚</span>
        </div>
        <TextAreaField value={model.confContent} onChange={model.setConfContent} className="h-[60vh] min-h-[420px] resize-y font-mono text-xs" />
      </Dialog>
      <Dialog open={model.arDlg} title="域名接入结果" width={900} showFooter={false} onOpenChange={model.setArDlg}>{model.arCert ? <Alert tone={model.arCert.ok ? 'ok' : 'danger'} title={model.arCert.ok ? '证书处理完成' : '证书处理未完成'}>{model.arCert.text}</Alert> : null}<DataTable columns={accessColumns} rows={model.arRows} rowKey={(row) => row.domain} emptyTitle="没有接入明细" ariaLabel="域名接入结果" /></Dialog>

      <Dialog open={model.antimapDlg} title="反测绘与蜜罐规则" width={820} showFooter={false} onOpenChange={model.setAntimapDlg}>
        <Alert tone="info" title="一套统一的反测绘规则">部署后站点具备：404 响应长度归一（消除按响应大小探测路径）、蜜罐路径慢速陷阱（扫描器线程挂住约 1 小时）、canary 令牌诱饵（robots.txt 内嵌 8 条蜜罐令牌）、扫描器 UA 拦截、蜜罐命中 IP 每 10 分钟自动封禁。仅支持静态 / PHP 站点；robots.txt 将由规则接管（内置诱饵版）。</Alert>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <span className="text-sm font-medium">全局规则</span>
          {model.antimapInstalled ? <StatusPill label="已安装" tone="ok" /> : <StatusPill label="未安装" tone="neutral" />}
          <Button size="sm" icon={RefreshCw} loading={model.antimapLoading} onClick={() => void model.loadAntimapStatus()}>刷新</Button>
          {model.antimapInstalled && model.antimapSites.some((row) => row.antimap) ? <Button size="sm" type="danger-ghost" className="ml-auto" loading={model.antimapActing === 'uninstall'} onClick={() => void model.antimapUninstall()}>全局卸载</Button> : null}
        </div>
        <div className="relative mt-2 flex flex-col divide-y divide-separator rounded-2xl border border-separator">
          {model.antimapSites.map((row) => (
            <div key={row.id} className="flex items-center gap-3 px-4 py-2.5">
              <div className="flex min-w-0 flex-col"><b className="truncate">{row.name}</b><span className="text-xs text-muted">{row.type === 'static' ? '静态站' : row.type === 'php' ? 'PHP 站' : '反代'}</span></div>
              <div className="ml-auto flex items-center gap-2">
                <StatusPill label={row.antimap ? '已部署' : row.type === 'proxy' ? '不支持' : '未部署'} tone={row.antimap ? 'ok' : 'neutral'} />
                {row.antimap ? <Button size="sm" type="danger-ghost" loading={model.antimapActing === 'remove-' + row.id} onClick={() => void model.antimapRemove(row)}>移除</Button> : <Button size="sm" type="primary" disabled={row.type === 'proxy'} loading={model.antimapActing === 'deploy-' + row.id} onClick={() => void model.antimapDeploy(row)}>部署</Button>}
              </div>
            </div>
          ))}
          {!model.antimapLoading && model.antimapSites.length === 0 ? <div className="p-3"><EmptyState title="还没有站点" compact /></div> : null}
          <LoadingMask active={model.antimapLoading} />
        </div>
      </Dialog>

      <Drawer open={model.cdnDlg} title={`CDN 管理 · ${model.cdnSite?.name || ''}`} width={820} onOpenChange={model.setCdnDlg}>
        {!model.cdnStatus.valid ? <Alert tone="warn">CDN API 密钥未配置或已失效。<Button size="sm" className="ml-2" onClick={model.goCdnSetting}>前往系统设置</Button></Alert> : null}
        <Panel title="开通 / 更新 CDN" dense><div className="grid gap-3 sm:grid-cols-2"><FormField label="套餐"><SelectField value={model.cdnPackageValue} onChange={(value) => model.setCDNPackage(String(value))} options={model.cdnPackages.map((item: any) => ({ value: model.pkgOptionValue(item), label: model.pkgLabel(item) }))} /></FormField><FormField label="回源地址"><Input value={model.cdnCfg.origin_addr} onChange={(value) => updateCDN('origin_addr', value)} /></FormField><FormField label="回源协议"><SelectField value={model.cdnCfg.origin_protocol} onChange={(value) => updateCDN('origin_protocol', String(value))} options={[{ value: 'follow', label: '跟随源站' }, { value: 'http', label: 'HTTP' }, { value: 'https', label: 'HTTPS' }]} /></FormField><FormField label="DNS 账户"><SelectField value={String(model.cdnCfg.dns_account_id || '')} onChange={(value) => updateCDN('dns_account_id', Number(value))} options={dnsOptions} /></FormField></div><Button type="primary" loading={model.cdnApplying} onClick={() => void model.applyCdnCfg()}>应用 CDN 配置</Button></Panel>
        <Panel title="当前绑定" dense><DataTable columns={[{ key: 'domain', header: '域名', cell: (row) => <span className="font-mono">{row.domain}</span> }, { key: 'cname', header: 'CNAME', cell: (row) => <span className="font-mono text-xs">{row.cname}</span> }, { key: 'package', header: '购买记录', cell: (row) => row.sold_package_id ? `#${row.sold_package_id}` : '—' }, { key: 'status', header: '状态', cell: (row) => <StatusPill label={row.status || '已绑定'} tone="ok" /> }]} rows={model.cdnBindings} rowKey={(row) => row.id || row.domain} emptyTitle="暂无 CDN 绑定" ariaLabel="CDN 绑定" /></Panel>
        <Panel title="运维操作" dense><div className="flex flex-wrap items-end gap-2"><FormField label="同步 CNAME 的 DNS 账户"><SelectField className="w-60" value={model.cdnSyncAccount} onChange={(value) => model.setCdnSyncAccount(String(value))} options={dnsOptions} /></FormField><Button size="sm" onClick={() => void model.syncCname()}>同步 CNAME</Button><Button size="sm" loading={model.cdnRefreshing} onClick={() => void model.refreshCdnCache()}>刷新缓存</Button><Button size="sm" type="danger" onClick={() => void model.destroyCdn()}>删除 CDN 站点</Button></div></Panel>
      </Drawer>

      <Drawer open={model.hdrDlg} title={`请求头（CDN 真实 IP）· ${model.hdrSite?.name || ''}`} width={560} busy={model.hdrSaving} onOpenChange={model.setHdrDlg} footer={<><Button type="text" disabled={model.hdrSaving} onClick={() => model.setHdrDlg(false)}>取消</Button><Button type="primary" loading={model.hdrSaving} onClick={() => void model.saveHeaders()}>保存并重载 Nginx</Button></>}>
        <Alert tone="info" title="配合 CDN 获取访客真实 IP">站点经 CDN 回源后，Nginx 看到的来源地址是 CDN 回源 IP。配置后按所选请求头还原真实访客 IP：访问日志、流量统计与反代上游收到的 IP 均为真实值。每个站点独立配置，互不影响。</Alert>
        <div className="mt-3 flex flex-col gap-3">
          <FormField label="客户端真实 IP 请求头" help={model.hdrHeader ? '保存后生成 set_real_ip_from / real_ip_header / real_ip_recursive on 指令并重载 Nginx。' : '选择「不启用（关闭）」即移除该站点的真实 IP 还原。'}>
            <SelectField value={model.hdrHeader} onChange={(value) => model.setHdrHeader(String(value))} options={[{ value: '', label: '不启用（关闭）' }, ...realIPPresets.map((header) => ({ value: header, label: header })), { value: REALIP_CUSTOM, label: '自定义…' }]} />
          </FormField>
          {model.hdrHeader === REALIP_CUSTOM ? <FormField label="自定义请求头名称"><Input value={model.hdrCustom} onChange={model.setHdrCustom} className="font-mono" placeholder="如 X-Client-IP" /></FormField> : null}
          <FormField label="信任网段" help="每行一个 IP 或 CIDR，仅这些来源的请求头会被采信为真实 IP。留空 = 信任所有来源（CDN 回源网段不固定时使用；已自动启用递归解析剔除伪造头）。">
            <TextAreaField value={model.hdrFrom} onChange={model.setHdrFrom} rows={4} className="font-mono text-xs" placeholder={'173.245.48.0/20\n2400:cb00::/32\n留空 = 信任所有来源'} />
          </FormField>
        </div>
      </Drawer>

      <Drawer open={model.bakDlg} title={`站点备份 · ${model.bakSite?.name || ''}`} width={900} onOpenChange={model.setBakDlg} footer={<><Button loading={model.bakCreating} type="primary" onClick={() => void model.createSiteBackup()}>立即备份</Button><label className="inline-flex cursor-pointer items-center gap-2 text-sm"><input type="file" className="hidden" onChange={(event) => model.setUploadBakFile(event.target.files?.[0] || null)} />选择上传恢复包</label>{model.uploadBakFile ? <Button loading={model.bakCreating} onClick={() => void model.uploadRestore()}>上传并恢复 {model.uploadBakFile.name}</Button> : null}</>}>
        <DataTable columns={backupColumns} rows={model.siteBackups} rowKey={(row) => row.file} loading={model.bakLoading} emptyTitle="暂无站点备份" ariaLabel="站点备份" />
      </Drawer>

      <Drawer open={model.trafficDlg} title={`访问流量 · ${model.trafficSite}`} width={980} onOpenChange={model.setTrafficDlg}>
        <div className="flex flex-wrap items-center gap-2"><SelectField className="w-28" value={String(model.trafficDays)} onChange={(value) => { const days = Number(value); model.setTrafficDays(days); void model.loadTrafficSummary(model.trafficSite, days) }} options={[7, 14, 30].map((days) => ({ value: String(days), label: `${days} 天` }))} /><Button size="sm" loading={model.trafficRefreshing} onClick={() => void model.runRefresh()}>立即刷新统计</Button><Button size="sm" onClick={model.refreshTraffic}>刷新</Button>{model.auth.role === 'admin' ? <Switch isSelected={!!model.trafficSummary.enabled} onChange={(value) => void model.toggleTraffic(value)} aria-label="启用流量统计"><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>启用流量统计</Switch.Content></Switch> : null}</div>
        <div className="grid gap-3 sm:grid-cols-3"><Panel title="今日 PV / UV" dense><p className="text-xl font-semibold">{model.trafficSummary.today?.pv || 0} / {model.trafficSummary.today?.uv || 0}</p></Panel><Panel title="今日流量" dense><p className="text-xl font-semibold">{fmtBytes(model.trafficSummary.today?.bytes)}</p></Panel><Panel title="累计 PV / IP" dense><p className="text-xl font-semibold">{model.trafficSummary.total?.pv || 0} / {model.trafficSummary.total?.ips || 0}</p></Panel></div>
        <Panel title="PV / UV 走势" dense><EChart label="站点访问流量走势" option={trafficOption} height={280} /></Panel>
        <Panel title="来源 IP" dense><div className="mb-3 flex gap-2"><Input value={model.trafficQ} onChange={model.setTrafficQ} placeholder="搜索 IP" className="w-56" /><SelectField className="w-28" value={model.trafficSort} onChange={(value) => model.setTrafficSort(String(value))} options={[{ value: 'hits', label: '请求数' }, { value: 'bytes', label: '流量' }]} /><Button size="sm" onClick={() => { model.setTrafficPage(1); void model.loadTrafficIPs(model.trafficSite, 1, model.trafficQ) }}>查询</Button></div><DataTable columns={ipColumns} rows={model.trafficIPs} rowKey={(row) => row.ip} emptyTitle="暂无 IP 统计" ariaLabel="来源 IP" /><div className="mt-3 flex items-center justify-between"><span className="text-xs text-muted">共 {model.trafficTotal} 条 · 第 {model.trafficPage} 页</span><div className="flex gap-2"><Button size="sm" disabled={model.trafficPage <= 1} onClick={() => { const next = model.trafficPage - 1; model.setTrafficPage(next); void model.loadTrafficIPs(model.trafficSite, next, model.trafficQ) }}>上一页</Button><Button size="sm" disabled={(model.trafficPage * 10) >= model.trafficTotal} onClick={() => { const next = model.trafficPage + 1; model.setTrafficPage(next); void model.loadTrafficIPs(model.trafficSite, next, model.trafficQ) }}>下一页</Button></div></div></Panel>
      </Drawer>
    </main>
  )
}
