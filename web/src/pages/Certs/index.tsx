import { ChevronDown, RefreshCw, Stamp } from 'lucide-react'
import { Switch } from '@heroui/react/switch'
import { Alert, Button, DataTable, Dialog, DropdownMenu, Drawer, FormField, Input, Panel, PasswordInput, RadioGroup, SelectField, StatusPill, TextAreaField, type DataTableColumn } from '../../components/kit'
import { PaidCertPanel } from '../../components/certs/PaidCertPanel'
import { sourceLabel, useCertsModel, type CertRow } from './useCertsModel'

export default function CertsPage() {
  const model = useCertsModel()
  const columns: DataTableColumn<CertRow>[] = [
    { key: 'domain', header: '主域名', width: 170, cell: (row) => <b className="font-mono">{row.domain}</b> },
    { key: 'domains', header: '包含域名', width: 250, cell: (row) => <div className="truncate font-mono" title={(row.domains || []).join(', ')}>{(row.domains || []).join(', ')}</div> },
    { key: 'expiry', header: '到期时间', width: 130, cell: (row) => <span className="font-mono">{row.not_after?.slice(0, 10)}</span> },
    { key: 'days', header: '剩余', width: 110, cell: (row) => <StatusPill label={`${row.days_left} 天`} tone={row.days_left < 15 ? 'danger' : row.days_left < 30 ? 'warn' : 'ok'} /> },
    { key: 'source', header: '来源', width: 100, cell: (row) => <StatusPill label={sourceLabel(row.source)} tone={row.source === 'upload' ? 'neutral' : 'info'} /> },
    {
      key: 'actions', header: '操作', width: 220, align: 'end', cell: (row) => (
        <div className="flex justify-end items-center gap-1">
          <Button type="text" size="sm" onClick={() => void model.openDeploy(row)}>部署</Button>
          {/* Dropdown.Trigger 自带默认按钮样式，与相邻 text 按钮不一致——
              triggerClassName 覆盖为同规格文字按钮（h-8/text-13/无边框），高度与间距对齐 */}
          <DropdownMenu
            triggerClassName="h-8 items-center gap-1 rounded-lg border-0 bg-transparent px-2 text-[13px] text-foreground shadow-none hover:bg-surface-tertiary hover:text-foreground"
            trigger={<>下载<ChevronDown className="size-3 text-muted" /></>}
            items={[
              { id: 'pem', label: '证书链 PEM' },
              { id: 'key', label: '私钥 KEY' },
              { id: 'crt', label: '单证书 CER' },
              { id: 'pfx', label: 'PFX（含私钥）' },
              { id: 'zip', label: 'ZIP 打包迁移' }
            ]}
            onAction={(id: string | number) => void model.download(row, String(id))}
          />
          <Button type="danger-ghost" size="sm" onClick={() => void model.del(row)}>删除</Button>
        </div>
      )
    }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <Panel
        title="证书列表"
        description="ACME 证书剩余 30 天内自动续期，到期前推送告警"
        icon={Stamp}
        flush
        actions={<div className="flex flex-wrap items-center gap-2">
          <StatusPill label={`${model.certs.length} 张证书`} tone="neutral" />
          <StatusPill label={`${model.expiringCount} 张即将到期`} tone={model.expiringCount ? 'warn' : 'ok'} />
          <Button size="sm" onClick={() => model.setUpDlg(true)}>上传证书</Button>
          <Button size="sm" type="primary" onClick={model.openIssue}>申请证书</Button>
          <Button size="sm" icon={RefreshCw} onClick={() => void model.load()}>刷新</Button>
        </div>}
      >
        <DataTable columns={columns} rows={model.certs} rowKey={(row) => row.domain} loading={model.loading} emptyTitle="还没有托管证书" emptyDescription="上传已有证书，或通过 Let's Encrypt 自动签发。" ariaLabel="证书列表" />
      </Panel>

      <PaidCertPanel onImported={() => void model.load()} />

      <Drawer
        open={model.issueDlg}
        title="申请免费证书（ACME）"
        width={720}
        busy={model.issuing}
        onOpenChange={model.setIssueDlg}
        footer={<><Button type="text" disabled={model.issuing} onClick={() => model.setIssueDlg(false)}>取消</Button><Button type="primary" loading={model.issuing} onClick={() => void model.doIssue()}>开始签发（最长 3 分钟）</Button></>}
      >
        <Panel title="基本信息" dense>
          <FormField label="证书 CA" help={model.curCA?.doc}>
            <SelectField options={model.options.ca} value={model.issue.ca} onChange={(value) => model.updateIssue('ca', String(value))} />
          </FormField>
          <FormField label="域名 / IP">
            <Input value={model.issue.domains} onChange={(value) => model.updateIssue('domains', value)} placeholder="example.com, www.example.com 或公网 IP（如 1.2.3.4）" className="font-mono text-xs" />
          </FormField>
          {model.isIPCert ? <Alert tone="warn">检测到 IP 地址：IP 证书仅 Let's Encrypt 支持，强制使用 shortlived 短有效期（约 6 天，自动续期）；仅支持 HTTP-01（80 端口）或 TLS-ALPN-01（443 端口），不支持 DNS 验证。签发期间对应端口必须可达且未被占用。</Alert> : null}
          <FormField label="邮箱"><Input value={model.issue.email} onChange={(value) => model.updateIssue('email', value)} placeholder="用于 ACME 账户注册" /></FormField>
        </Panel>
        {model.curCA?.eab ? <Panel title={`EAB 外部账户绑定${model.curCA.eab === 'required' ? '（必填）' : '（可选）'}`} dense>
          <FormField label="EAB KeyID"><Input value={model.issue.eab_kid} onChange={(value) => model.updateIssue('eab_kid', value)} className="font-mono text-xs" placeholder={model.curCA.eab === 'required' ? '必填' : '可选'} /></FormField>
          <FormField label="EAB HMAC Key"><PasswordInput value={model.issue.eab_hmac} onChange={(value) => model.updateIssue('eab_hmac', value)} className="font-mono text-xs" placeholder={model.curCA.eab === 'required' ? '必填（base64url 字符串）' : '可选'} /></FormField>
        </Panel> : null}
        <Panel title="校验方式" dense>
          <FormField label="挑战类型" help="HTTP-01 需 80 端口可达；TLS-ALPN-01 需 443 端口可达；泛域名必须使用 DNS-01。">
            <RadioGroup label="挑战类型" button options={model.challengeOptions} value={model.issue.challenge} onChange={(value) => model.updateIssue('challenge', value)} />
          </FormField>
          {model.issue.challenge === 'dns01' ? <>
            <FormField label="DNS 服务商"><SelectField filterable options={model.options.dns} value={model.issue.dns_provider} onChange={(value) => model.updateIssue('dns_provider', String(value))} /></FormField>
            {model.curDnsFields.map((field) => <FormField key={field.key} label={field.required || field.label.includes('可选') ? field.label : `${field.label}（可选）`}>
              {field.textarea ? <TextAreaField value={model.issue.dns_fields[field.key] || ''} onChange={(value) => model.updateDNSField(field.key, value)} rows={4} className="font-mono text-xs" placeholder={field.placeholder} /> : field.secret ? <PasswordInput value={model.issue.dns_fields[field.key] || ''} onChange={(value) => model.updateDNSField(field.key, value)} placeholder={field.placeholder} /> : <Input value={model.issue.dns_fields[field.key] || ''} onChange={(value) => model.updateDNSField(field.key, value)} placeholder={field.placeholder} />}
            </FormField>)}
          </> : null}
          <FormField label="测试环境" help={model.curCA?.has_staging ? 'staging 速率限制宽松，验证流程可用后再切正式' : '该 CA 无公开测试环境'}>
            <Switch isSelected={model.issue.staging} isDisabled={!model.curCA?.has_staging} onChange={(value) => model.updateIssue('staging', value)} aria-label="测试环境"><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content></Switch>
          </FormField>
        </Panel>
      </Drawer>

      <Dialog open={model.deployDlg} title={`部署 ${model.deployRow?.domain || ''} 到网站`} confirmLoading={model.deploying} okText="部署并启用 HTTPS" onOpenChange={model.setDeployDlg} onOk={() => void model.doDeploy()}>
        <FormField label="目标网站" help="部署后站点将启用 HTTPS 并强制跳转；证书域名需与站点域名匹配。">
          <SelectField options={model.options.sites} value={model.deploySite} onChange={(value) => model.setDeploySite(String(value))} placeholder="选择目标网站" />
        </FormField>
      </Dialog>

      <Dialog open={model.upDlg} title="上传证书" width={720} showCancel confirmLoading={model.uploading} okText="上传" onOpenChange={model.setUpDlg} onOk={() => void model.doUpload()}>
        <Alert tone="neutral">上传后将校验证书与私钥是否配对；fullchain 与私钥需同时提供。</Alert>
        <FormField label="证书 PEM"><TextAreaField value={model.up.cert} onChange={(cert) => model.setUp((current) => ({ ...current, cert }))} rows={7} className="font-mono text-xs" placeholder="-----BEGIN CERTIFICATE-----（fullchain）" /></FormField>
        <FormField label="私钥 PEM"><TextAreaField value={model.up.key} onChange={(key) => model.setUp((current) => ({ ...current, key }))} rows={5} className="font-mono text-xs" placeholder="-----BEGIN PRIVATE KEY-----" /></FormField>
      </Dialog>
    </main>
  )
}
