import { Switch } from '@heroui/react/switch'
import { TextArea } from '@heroui/react/textarea'
import { ChevronDown, Plus, RefreshCw, Shield } from '../../app/icons'
import { Alert, Button, DataTable, Dialog, DropdownMenu, FormField, Input, PageHeader, Panel, Segmented, SelectField, StatusPill, type DataTableColumn } from '../../components/kit'
import { actionOptions, directionOptions, protocolOptions, sourceModeOptions, useFirewallModel, type FirewallRule } from './useFirewallModel'

export default function FirewallPage() {
  const model = useFirewallModel()
  const columns: DataTableColumn<FirewallRule>[] = [
    { key: 'protocol', header: '协议', width: 90, cell: (row) => <span className="font-mono">{row.protocol.toUpperCase()}</span> },
    { key: 'ports', header: '端口', cell: (row) => <b className="font-mono">{row.ports}</b> },
    { key: 'source', header: '来源', cell: (row) => <span className="font-mono">{row.source || '所有IP'}</span> },
    { key: 'action', header: '策略', width: 100, cell: (row) => <StatusPill label={row.action === 'accept' ? '放行' : '阻止'} tone={row.action === 'accept' ? 'ok' : 'danger'} /> },
    { key: 'direction', header: '方向', width: 90, cell: (row) => row.direction === 'out' ? '出站' : '入站' },
    { key: 'remark', header: '备注', cell: (row) => <span className="text-muted">{row.remark || '-'}</span> },
    { key: 'actions', header: '操作', width: 80, align: 'end', cell: (row) => <Button type="text" size="sm" onClick={() => void model.delRule(row)}>删除</Button> }
  ]

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader title="防火墙" description="统一抽象 ufw 与 firewalld，规则由面板托管（导入/导出/同步）" />
      <Panel
        title="防火墙状态"
        icon={Shield}
        actions={model.fw.tool !== 'none' ? <><StatusPill label={`${model.rules.length} 条规则`} tone="neutral" /><StatusPill label={model.fw.anti_scan ? '防扫描已开启' : '防扫描已关闭'} tone={model.fw.anti_scan ? 'ok' : 'neutral'} /></> : null}
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <StatusPill label={model.toolLabel} tone={model.statusTone} />
            {model.fw.tool !== 'none' ? <Switch isSelected={model.fw.enabled} isDisabled={model.switching} onChange={(value) => void model.switchFw(value)} aria-label="启用防火墙"><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content></Switch> : null}
            {model.backendNote ? <span className="text-xs text-muted">{model.backendNote}</span> : null}
          </div>
          <div className="flex items-center gap-2">
            {model.fw.tool !== 'none' ? (
              <>
                <DropdownMenu
                  trigger={<>更多<ChevronDown className="size-3" /></>}
                  items={[
                    { id: 'import', label: '导入规则' },
                    { id: 'export', label: '导出规则' },
                    { id: 'sync', label: '同步规则', disabled: model.syncing },
                    { id: 'anti-scan', label: model.fw.anti_scan ? '关闭端口防扫描' : '开启端口防扫描', disabled: model.antiScanning }
                  ]}
                  onAction={(action) => {
                    if (action === 'import') model.setImportOpen(true)
                    if (action === 'export') model.exportRules()
                    if (action === 'sync') void model.syncRules()
                    if (action === 'anti-scan') void model.toggleAntiScan()
                  }}
                />
                <Button type="primary" size="sm" icon={Plus} onClick={model.openAdd}>添加端口规则</Button>
              </>
            ) : null}
            <Button size="sm" icon={RefreshCw} onClick={model.load}>刷新</Button>
          </div>
        </div>

        {model.fw.tool === 'none' ? (
          <>
            {model.fw.cloud ? (
              <Alert tone="info" title={`已识别云服务商：${model.fw.cloud}`}>
                云服务器的出入站由平台层「安全组」控制（相当于云防火墙），面板探测不到属于正常现象。
                {model.directOpen
                  ? `本机端口当前直接放行；若外部访问端口不通，请在 ${model.fw.cloud} 控制台的安全组中放行。`
                  : `端口若无法访问，请先在 ${model.fw.cloud} 控制台的安全组中放行。`}
                下方一键安装针对的是系统层防火墙（ufw/firewalld），与安全组互不影响。
              </Alert>
            ) : null}
            {model.fw.native_active ? (
              <Alert tone="warn" title={`检测到系统防火墙 ${model.fw.native_tool}`}>
                本机 {model.fw.native_tool} 有规则在生效（可能含 Docker 等组件写入的规则），面板暂不托管其规则。
              </Alert>
            ) : null}
            {model.directOpen ? (
              <Alert tone="info" title="本机端口直接放行（未安装系统防火墙）">
                本机没有生效中的防火墙规则，所有端口在本机层面直接放行。
                {model.fw.cloud ? '' : '外部访问是否可达取决于上游网络策略。'}
                如需加强防护，可一键安装系统防火墙（启用前自动放行 SSH 与面板端口）。
                <div className="mt-3"><Button size="sm" loading={model.installing} onClick={() => void model.installFw()}>一键安装防火墙</Button></div>
                <p className="mt-2 text-xs text-muted">自动识别发行版：Debian/Ubuntu 安装 ufw，RHEL 系安装 firewalld。</p>
              </Alert>
            ) : (
              <Alert tone="warn" title={model.fw.cloud ? '未安装面板托管的系统防火墙' : '未检测到受支持的防火墙'}>
                {model.fw.message || '当前系统未检测到 ufw 或 firewalld。'}
                <div className="mt-3"><Button type="primary" loading={model.installing} onClick={() => void model.installFw()}>一键安装防火墙（默认安装）</Button></div>
                <p className="mt-2 text-xs text-muted">自动识别发行版：Debian/Ubuntu 安装 ufw，RHEL 系安装 firewalld。启用前会自动放行 SSH(22/tcp) 与面板端口，防止锁死远程访问。</p>
              </Alert>
            )}
          </>
        ) : (
          <>
            <Alert tone="warn">移除 SSH 或面板端口的放行规则可能导致失去远程访问，请谨慎操作。</Alert>
            <DataTable columns={columns} rows={model.rules} rowKey={(row) => String(row.id)} loading={model.loading} emptyTitle="暂无端口规则" emptyDescription="点击「添加端口规则」创建第一条规则；启用前会自动放行 SSH 与面板端口，防止锁死远程访问。" ariaLabel="防火墙规则" />
          </>
        )}
      </Panel>

      <Dialog open={model.addOpen} onOpenChange={model.setAddOpen} title="添加端口规则" width={680} okText="确定" onOk={() => void model.submitAdd()}>
        <div className="flex flex-col gap-4">
          <FormField label="协议"><Segmented options={protocolOptions} value={model.form.protocol} onChange={(value) => model.updateForm('protocol', value)} /></FormField>
          <FormField label="端口" required error={model.errors.ports}><Input value={model.form.ports} onChange={(value) => model.updateForm('ports', value)} placeholder="请输入端口，如 80 或 80,88,90-99" error={!!model.errors.ports} /></FormField>
          <FormField label="来源" error={model.errors.source}>
            <SelectField options={sourceModeOptions} value={model.form.sourceMode} onChange={(value) => model.updateForm('sourceMode', Array.isArray(value) ? '' : value)} />
            {model.form.sourceMode === 'custom' ? <Input className="mt-2" value={model.form.source} onChange={(value) => model.updateForm('source', value)} placeholder="如 10.0.0.1 或 192.168.1.0/24" error={!!model.errors.source} /> : null}
          </FormField>
          <FormField label="策略"><Segmented options={actionOptions} value={model.form.action} onChange={(value) => model.updateForm('action', value)} /></FormField>
          <FormField label="方向"><SelectField options={directionOptions} value={model.form.direction} onChange={(value) => model.updateForm('direction', Array.isArray(value) ? '' : value)} /></FormField>
          <FormField label="备注"><Input value={model.form.remark} onChange={(value) => model.updateForm('remark', value)} placeholder="请填写备注，可为空" /></FormField>
          <div className="text-xs text-muted">
            <p>支持添加多个端口，如 80,88</p>
            <p>支持添加多个端口范围，如 80,88,90-99,110-120</p>
            <p>默认配置下防火墙无法管理 Docker 容器端口</p>
            <p>此操作将重载防火墙，未持久化的 iptables 规则会清空，请先备份保存</p>
          </div>
        </div>
      </Dialog>

      <Dialog open={model.importOpen} onOpenChange={model.setImportOpen} title="导入规则（JSON）" width={680} okText="导入" onOk={() => void model.doImport()}>
        <p className="mb-2 text-xs text-muted">粘贴「导出规则」生成的 JSON 数组，或自行按字段构造：protocol / ports / source / action(accept|deny) / direction(in|out) / remark。</p>
        <TextArea value={model.importText} onChange={(event) => model.setImportText(event.target.value)} rows={10} className="font-mono" placeholder='[{"protocol":"tcp","ports":"80,443","source":"","action":"accept","direction":"in","remark":"web"}]' />
      </Dialog>
    </div>
  )
}
