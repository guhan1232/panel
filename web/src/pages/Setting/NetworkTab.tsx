import { ArrowLeftRight, RefreshCw, Stamp, Upload } from 'lucide-react'
import {
  Alert, Button, CodeBlock, Descriptions, Dialog, FormField, Input, PageHeader, Panel,
  SelectField, StatusPill, TextAreaField
} from '../../components/kit'
import { FilePick } from './FilePick'
import type { SettingModel } from './useSettingModel'

export default function NetworkTab({ model }: { model: SettingModel }) {
  const certSelOptions = [
    { value: '', label: '暂不启用 HTTPS（HTTP 反代）' },
    ...(model.tls.cert_path ? [{ value: 'panel', label: `面板自用证书（${model.tls.cert_subject || '面板 CA'}）` }] : []),
    ...model.certList.map((c: any) => ({ value: c.domain, label: `${c.domain}（${c.days_left} 天，${c.source}）` }))
  ]

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="网络与证书"
        description="加密访问、证书签发和域名反向代理。"
        actions={<StatusPill label={model.tls.tls ? 'HTTPS 已启用' : 'HTTP 明文'} tone={model.tls.tls ? 'ok' : 'warn'} />}
      />

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Panel title="HTTPS 加密连接" description="内置中间 CA / 自定义中间 CA / Let's Encrypt 公共免费 CA" icon={Stamp}
          actions={<Button size="sm" icon={RefreshCw} onClick={() => void model.loadTls()}>刷新</Button>}
            footer={(
              <>
                <Button type="primary" loading={model.tlsBusy === 'builtin'} onClick={() => void model.applyTls('builtin')}>用内置面板 CA 签发</Button>
                <Button loading={model.tlsBusy === 'ca'} onClick={model.openCaDlg}>上传自定义中间 CA</Button>
                <Button loading={model.tlsBusy === 'acme'} onClick={model.openAcmeDlg}>Let's Encrypt 免费签发</Button>
                <Button loading={model.tlsBusy === 'upload'} onClick={model.openUploadDlg}>上传现成证书</Button>
              </>
            )}
        >
          <Descriptions
            items={[
              { label: '当前模式', value: <StatusPill label={model.tls.tls ? 'HTTPS 加密' : 'HTTP 明文'} tone={model.tls.tls ? 'ok' : 'warn'} /> },
              { label: '证书主体', value: <span className="font-mono">{model.tls.cert_subject || '—'}</span> },
              { label: '有效期至', value: <span className="font-mono">{model.tls.cert_not_after || '—'}</span> },
              {
                label: model.tls.cert_source === 'upload' ? '证书来源' : '中间 CA',
                value: model.tls.cert_source === 'upload'
                  ? <StatusPill label="自行上传的证书对" tone="ok" />
                  : <StatusPill label={model.tls.ca_source === 'custom' ? '自定义 CA 已保存' : '内置面板 CA 可用'} tone={model.tls.has_ca ? 'ok' : 'neutral'} />
              },
              ...(model.tls.acme_managed ? [{
                label: '公共 CA 续期',
                value: (
                  <StatusPill
                    label={`Let's Encrypt 自动续期 · ${model.tls.acme_managed.domain}（剩 ${model.tls.acme_managed.days_left} 天）`}
                    tone="ok"
                  />
                )
              }] : [])
            ]}
          />

          <FormField label="访问 IP/域名（写入证书 SAN，逗号分隔）">
            <Input value={model.extraIps} placeholder="如 203.0.113.10, panel.example.com" className="font-mono" onChange={model.setExtraIps} />
          </FormField>

          <p className="text-xs leading-6 text-muted">
            默认使用内置面板中间 CA，证书有效期跟随 CA；旧自签证书会在升级后自动迁移并保留备份。云服务器 NAT 下公网 IP 不在网卡上，请在上方显式填写访问 IP 以保证证书 SAN 匹配。应用后面板自动重启为 HTTPS。
          </p>
          <Alert tone="info">
            内置 CA 使用 ML-DSA-65 后量子签名。Go 标准客户端暂不能验证该证书链；Agent/APP 指纹连接不受影响，桌面端与普通 API 客户端需使用支持 ML-DSA 的客户端或导入信任根。系统 OpenSSL 低于 3.5 时无法用内置 CA 签发，面板会自动降级为本地自签证书（功能不受影响），升级 OpenSSL 后重新签发即可回到内置 CA 链。
          </Alert>
        </Panel>

        <Panel title="域名反代访问（可选）" description="安装 NGINX 后可用自有域名反代面板并挂证书，域名 HTTPS 访问" icon={ArrowLeftRight}
          actions={<Button size="sm" icon={RefreshCw} onClick={() => void model.loadProxy()}>刷新</Button>}
          footer={(
            <>
              <Button
                type="primary"
                loading={model.proxySaving}
                disabled={!model.nginx.installed || !model.proxyForm.domain}
                onClick={() => void model.applyProxy()}
              >启用反代</Button>
              {model.proxySite ? <Button type="danger" onClick={() => void model.removeProxy()}>移除反代</Button> : null}
            </>
          )}
        >
          <Descriptions
            items={[
              {
                label: 'NGINX',
                value: (
                  <StatusPill
                    label={model.nginx.installed ? (model.nginx.running ? '已安装 · 运行中' : '已安装 · 未运行') : '未安装'}
                    tone={model.nginx.installed ? 'ok' : 'warn'}
                  />
                )
              },
              ...(model.proxySite ? [{
                label: '反代站点',
                value: (
                  <div className="flex flex-col gap-1">
                    <span className="font-mono">{model.proxySite.site?.domains} → {model.proxySite.site?.upstream}</span>
                    <div className="flex flex-wrap items-center gap-1">
                      <StatusPill label={model.proxySite.site?.enabled ? '启用中' : '已停用'} tone={model.proxySite.site?.enabled ? 'ok' : 'neutral'} />
                      <input
                        type="checkbox"
                        checked={!!model.proxySite.site?.enabled}
                        aria-label="切换反代站点"
                        onChange={() => void model.toggleProxy()}
                      />
                      <Button size="sm" onClick={() => void model.viewProxyLog('access')}>访问日志</Button>
                      <Button size="sm" onClick={() => void model.viewProxyLog('error')}>错误日志</Button>
                    </div>
                  </div>
                )
              }] : [])
            ]}
          />

          {!model.nginx.installed ? (
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" type="primary" loading={model.nginxInstalling} onClick={() => void model.installNginx()}>一键安装 NGINX</Button>
            </div>
          ) : null}

          <FormField label="反代域名（需先把域名 A 记录解析到服务器公网 IP）">
            <Input value={model.proxyForm.domain} placeholder="如 panel.example.com" className="font-mono" onChange={(value) => model.updateProxyForm({ domain: value })} />
          </FormField>
          <FormField label="证书（HTTPS 用）" help="证书在「SSL 证书」页上传；面板自用证书即当前 HTTPS 所用的 CA 签发证书（SAN 为 IP，浏览器对域名会提示不匹配，可上传域名证书消除）。">
            <SelectField
              value={model.proxyForm.certSel}
              options={certSelOptions}
              placeholder="暂不启用 HTTPS（HTTP 反代）"
              ariaLabel="反代证书"
              onChange={(value) => model.updateProxyForm({ certSel: String(value) })}
            />
          </FormField>
          <label className="flex min-w-0 items-center gap-2 text-[13px]">
            <input
              type="checkbox"
              checked={!!model.proxyForm.forceHttps}
              aria-label="HTTP 自动跳转 HTTPS"
              onChange={(event) => model.updateProxyForm({ forceHttps: event.target.checked })}
            />
            <span>HTTP 自动跳转 HTTPS</span>
          </label>

          <Alert tone="neutral">反代由 NGINX 承载：域名 → NGINX(80/443) → 面板端口。反代配置含 WebSocket 支持（终端/实时数据可用）。启用后可用 https://域名/s/安全入口 访问面板。</Alert>
        </Panel>
      </div>

      {/* Let's Encrypt 签发 */}
      <Dialog
        open={model.acmeDlg}
        title="Let's Encrypt 免费签发（公共 CA）"
        okText="签发并启用 HTTPS"
        cancelText="取消"
        onOpenChange={model.setAcmeDlg}
        onOk={() => void model.acmeApply()}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <FormField label="域名或公网 IP" required>
            <Input
              value={model.acmeForm.domain}
              placeholder="如 panel.example.com（需已解析到本服务器）或 203.0.113.10"
              className="font-mono"
              onChange={(value) => model.updateAcmeForm({ domain: value })}
            />
          </FormField>
          <FormField label="联系邮箱（可选，到期提醒用）">
            <Input value={model.acmeForm.email} placeholder="admin@example.com" onChange={(value) => model.updateAcmeForm({ email: value })} />
          </FormField>
          <Alert tone="warn">
            {model.acmeIsIP
              ? '填 IP 将签发 Let\'s Encrypt 短期证书（约 6 天有效），签发后面板自动续期、免重启热生效。签发走 HTTP-01 验证：本服务器需占用 80 端口约 10 秒，且 80 端口需外网可达。'
              : '签发通过 HTTP-01 挑战：本服务器需占用 80 端口约 10 秒，且域名必须已解析到本服务器公网 IP。证书 90 天有效，面板自动续期。'}
          </Alert>
        </div>
      </Dialog>

      {/* 反代日志 */}
      <Dialog open={model.proxyLogDlg} title={model.proxyLogName} showFooter={false} width={760} onOpenChange={model.setProxyLogDlg}>
        <CodeBlock code={model.proxyLogContent} language={model.proxyLogName} />
      </Dialog>

      {/* 中间 CA 上传 */}
      <Dialog
        open={model.caDlg}
        title="上传自定义中间 CA（签发叶子证书，有效期跟随 CA）"
        okText="签发并启用 HTTPS"
        cancelText="取消"
        onOpenChange={model.setCaDlg}
        onOk={() => void model.applyTls('ca')}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <FormField label="CA 证书（PEM，如 mianban.crt）">
            <FilePick accept=".crt,.pem,.cer" size="sm" icon={Upload} ariaLabel="选择 CA 证书文件" onSelect={(picked) => model.readPemFile(picked, 'cert')}>
              选择证书文件…
            </FilePick>
            <TextAreaField
              value={model.caForm.cert}
              rows={5}
              placeholder="-----BEGIN CERTIFICATE-----"
              className="mt-2 font-mono"
              aria-label="CA 证书内容"
              onChange={(value) => model.updateCaForm({ cert: value })}
            />
          </FormField>
          <FormField label="CA 私钥（PEM，如 mianban.key）">
            <FilePick accept=".key,.pem" size="sm" icon={Upload} ariaLabel="选择 CA 私钥文件" onSelect={(picked) => model.readPemFile(picked, 'key')}>
              选择私钥文件…
            </FilePick>
            <TextAreaField
              value={model.caForm.key}
              rows={4}
              placeholder="-----BEGIN PRIVATE KEY-----"
              className="mt-2 font-mono"
              aria-label="CA 私钥内容"
              onChange={(value) => model.updateCaForm({ key: value })}
            />
          </FormField>
          <Alert tone="warn">CA 私钥仅保存在面板服务器本地（data/certs/ca，权限 600）。若已上传过，此处留空直接确认即可复用。</Alert>
        </div>
      </Dialog>

      {/* 上传现成证书对（商业证书 / 自有 CA 签发的叶子证书 + 私钥） */}
      <Dialog
        open={model.uploadDlg}
        title="上传面板证书（现成证书对，立即生效）"
        okText="应用并启用 HTTPS"
        cancelText="取消"
        onOpenChange={model.setUploadDlg}
        onOk={() => void model.applyTls('upload')}
      >
        <div className="flex min-w-0 flex-col gap-3">
          <FormField label="证书（PEM，含完整链 fullchain 更佳）">
            <FilePick accept=".crt,.pem,.cer" size="sm" icon={Upload} ariaLabel="选择面板证书文件" onSelect={(picked) => model.readPemFile(picked, 'cert', 'upload')}>
              选择证书文件…
            </FilePick>
            <TextAreaField
              value={model.uploadForm.cert}
              rows={5}
              placeholder="-----BEGIN CERTIFICATE-----"
              className="mt-2 font-mono"
              aria-label="面板证书内容"
              onChange={(value) => model.updateUploadForm({ cert: value })}
            />
          </FormField>
          <FormField label="私钥（PEM）">
            <FilePick accept=".key,.pem" size="sm" icon={Upload} ariaLabel="选择面板私钥文件" onSelect={(picked) => model.readPemFile(picked, 'key', 'upload')}>
              选择私钥文件…
            </FilePick>
            <TextAreaField
              value={model.uploadForm.key}
              rows={4}
              placeholder="-----BEGIN PRIVATE KEY-----"
              className="mt-2 font-mono"
              aria-label="面板私钥内容"
              onChange={(value) => model.updateUploadForm({ key: value })}
            />
          </FormField>
          <Alert tone="info">适配场景：商业证书 / 已有域名证书 / 其他工具签发的证书。上传时校验证书与私钥配对，失配将被拒绝；应用后面板自动重启为 HTTPS，证书仅保存在面板服务器本地（权限 600）。</Alert>
        </div>
      </Dialog>
    </div>
  )
}
