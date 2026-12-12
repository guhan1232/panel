import { RefreshCw, Stamp } from 'lucide-react'
import { Switch } from '@heroui/react/switch'
import { Alert, Button, DataTable, Dialog, Drawer, FormField, Input, Panel, PasswordInput, RadioGroup, SelectField, StatusPill, TextAreaField, type DataTableColumn } from '../../components/kit'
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
          {/* 三按钮均为 HeroButton 同规格（tertiary/tertiary/danger-soft），视觉完全统一；
              下载经 Dialog 选格式，避开表格行内 DropdownMenu 的样式覆盖与溢出问题 */}
          <Button type="text" size="sm" onClick={() => void model.openDeploy(row)}>部署</Button>
          <Button type="text" size="sm" onClick={() => model.openDownloadDlg(row)}>下载</Button>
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
            <FormField label="凭据来源" help="引用「域名解析」模块已配置的账户：签发与自动续期均运行时读取账户当前凭据，账户更换密钥后无需在证书侧重新配置。">
              <RadioGroup label="凭据来源" button options={[{ label: '域名解析账户', value: 'account' }, { label: '手动填写', value: 'manual' }]} value={model.issue.dns_mode} onChange={(value) => model.updateIssue('dns_mode', value)} />
            </FormField>
            {model.issue.dns_mode === 'account' ? <>
              {!model.dnsAccounts.length ? <Alert tone="warn">还没有域名解析账户：请到「域名解析 → 解析账户」添加（如华为云 DNS），或将凭据来源切换为手动填写。</Alert> : null}
              <FormField label="DNS 账户">
                <SelectField filterable options={model.options.dnsAccounts} value={model.issue.dns_account_id} onChange={(value) => model.updateIssue('dns_account_id', String(value))} placeholder="选择域名解析账户" />
              </FormField>
            </> : <>
              <FormField label="DNS 服务商"><SelectField filterable options={model.options.dns} value={model.issue.dns_provider} onChange={(value) => model.updateIssue('dns_provider', String(value))} /></FormField>
              {model.curDnsFields.map((field) => <FormField key={field.key} label={field.required || field.label.includes('可选') ? field.label : `${field.label}（可选）`}>
                {field.textarea ? <TextAreaField value={model.issue.dns_fields[field.key] || ''} onChange={(value) => model.updateDNSField(field.key, value)} rows={4} className="font-mono text-xs" placeholder={field.placeholder} /> : field.secret ? <PasswordInput value={model.issue.dns_fields[field.key] || ''} onChange={(value) => model.updateDNSField(field.key, value)} placeholder={field.placeholder} /> : <Input value={model.issue.dns_fields[field.key] || ''} onChange={(value) => model.updateDNSField(field.key, value)} placeholder={field.placeholder} />}
              </FormField>)}
            </>}
          </> : null}
          <FormField label="测试环境" help={model.curCA?.has_staging ? 'staging 速率限制宽松，验证流程可用后再切正式' : '该 CA 无公开测试环境'}>
            <Switch isSelected={model.issue.staging} isDisabled={!model.curCA?.has_staging} onChange={(value) => model.updateIssue('staging', value)} aria-label="测试环境"><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control></Switch.Content></Switch>
          </FormField>
        </Panel>
      </Drawer>

      <Dialog open={model.deployDlg} title={`部署 ${model.deployRow?.domain || ''} 到网站`} confirmLoading={model.deploying} okText="部署并启用 HTTPS" onOpenChange={model.setDeployDlg} onOk={() => void model.doDeploy()}>
        <FormField label="目标网站" help="仅列出证书域名可覆盖的站点（精确或泛域名匹配）；已按域名匹配自动选中。部署写入 nginx 配置并 reload 生效。">
          <SelectField options={model.options.sites} value={model.deploySite} onChange={(value) => model.setDeploySite(String(value))} placeholder="选择目标网站" />
        </FormField>
        {!model.options.sites.length ? <Alert tone="warn">没有域名匹配的站点：站点需绑定证书的域名（或其子域名，泛域名证书覆盖单层子域名）。可先到「网站管理」修改站点域名后重试。</Alert> : null}
        <FormField label="强制 HTTPS" help="开启后站点 80 端口访问自动 301 跳转到 HTTPS。">
          <Switch isSelected={model.deployForceHTTPS} onChange={(value) => model.setDeployForceHTTPS(value)} aria-label="强制 HTTPS"><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>{model.deployForceHTTPS ? '开启' : '关闭'}</Switch.Content></Switch>
        </FormField>
      </Dialog>

      <Dialog open={model.upDlg} title="上传证书" width={720} showCancel confirmLoading={model.uploading} okText="上传" onOpenChange={model.setUpDlg} onOk={() => void model.doUpload()}>
        <Alert tone="neutral">上传后将校验证书与私钥是否配对；fullchain 与私钥需同时提供。</Alert>
        <FormField label="证书 PEM"><TextAreaField value={model.up.cert} onChange={(cert) => model.setUp((current) => ({ ...current, cert }))} rows={7} className="font-mono text-xs" placeholder="-----BEGIN CERTIFICATE-----（fullchain）" /></FormField>
        <FormField label="私钥 PEM"><TextAreaField value={model.up.key} onChange={(key) => model.setUp((current) => ({ ...current, key }))} rows={5} className="font-mono text-xs" placeholder="-----BEGIN PRIVATE KEY-----" /></FormField>
      </Dialog>

      <Dialog
        open={model.downDlg}
        title={`下载证书（${model.downRow?.domain || ''}）`}
        width={560}
        showCancel
        confirmLoading={model.downBusy}
        okText="下载"
        onOpenChange={model.setDownDlg}
        onOk={() => void model.doDownload()}
      >
        <Alert tone="neutral">后端自动转换格式：Tomcat 用 PFX/JKS，IIS 用 PFX，Apache 打包 crt+key，Nginx/其他打包含 pem+crt+key，CER 用于 Windows 信任库，ZIP 打包整体迁移；根证书可单独下载用于客户端信任。Tomcat/JKS/PFX 密码留空使用默认密码 clupanel。</Alert>
        <FormField label="导出格式">
          <SelectField
            value={model.downFormat}
            onChange={(value) => model.setDownFormat(String(value))}
            options={[
              { value: 'zip', label: 'ZIP 打包（证书 + 私钥 + 说明，推荐迁移用）' },
              { value: 'pfx', label: 'Tomcat（PFX 格式）' },
              { value: 'jks', label: 'Tomcat（JKS 格式）' },
              { value: 'apache', label: 'Apache（crt + key）' },
              { value: 'nginx', label: 'Nginx（pem + crt + key，适用大部分场景）' },
              { value: 'iis', label: 'IIS（PFX）' },
              { value: 'other', label: '其他（pem + crt + key）' },
              { value: 'root', label: '根证书下载（crt）' },
              { value: 'pem', label: '证书链 PEM（fullchain.pem）' },
              { value: 'key', label: '私钥 KEY（privkey.pem）' },
              { value: 'crt', label: '单证书 CER（DER，Windows 信任库）' }
            ]}
          />
        </FormField>
        {['pfx', 'iis', 'jks'].includes(model.downFormat) ? (
          <FormField label="导出密码" help="导入 Tomcat/IIS 时需要输入此密码；留空使用默认密码 clupanel。">
            <PasswordInput value={model.downPass} onChange={model.setDownPass} autoComplete="new-password" placeholder="留空则使用默认密码" />
          </FormField>
        ) : null}
      </Dialog>
    </main>
  )
}
