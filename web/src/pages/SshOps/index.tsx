import { Copy, Download, KeyRound, Lock, Plus, RefreshCw, Server, ShieldCheck } from 'lucide-react'
import { Alert, Button, FormField, Input, PageHeader, Panel, PasswordInput, SelectField, StatusPill, TextAreaField } from '../../components/kit'
import { useSshOpsModel, type Keypair } from './useSshOpsModel'

// KeypairPanel 密钥对展示：公钥/私钥只读 + 复制/下载（私钥仅此一次展示机会）。
function KeypairPanel({ pair, copyText, downloadKey }: { pair: Keypair; copyText: (text: string, what: string) => void; downloadKey: (pem: string, filename: string) => void }) {
  return (
    <>
      <FormField label="公钥（authorized_keys 一行）">
        <TextAreaField readOnly rows={2} className="font-mono" value={pair.public_key} onChange={() => {}} />
        <div className="mt-1"><Button size="sm" type="text" icon={Copy} onClick={() => copyText(pair.public_key, '公钥')}>复制公钥</Button></div>
      </FormField>
      <FormField label="私钥（OpenSSH PEM）" help="私钥仅生成时展示一次，面板不落库保存；下载保存到你的电脑 ~/.ssh/ 后用于连接本机。">
        <TextAreaField readOnly rows={6} className="font-mono" value={pair.private_key} onChange={() => {}} />
        <div className="mt-1 flex gap-2">
          <Button size="sm" type="text" icon={Copy} onClick={() => copyText(pair.private_key, '私钥')}>复制私钥</Button>
          <Button size="sm" type="text" icon={Download} onClick={() => downloadKey(pair.private_key, `id_${pair.key_type}_panel.pem`)}>下载私钥</Button>
        </div>
      </FormField>
      <p className="font-mono text-xs text-muted">指纹 {pair.fingerprint} · 类型 {pair.key_type}</p>
    </>
  )
}

function StatusRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center gap-3 py-1.5">
      <span className="w-36 shrink-0 text-sm text-muted">{label}</span>
      <div className="min-w-0 flex-1 text-sm text-foreground">{children}</div>
    </div>
  )
}

export default function SshOpsPage() {
  const model = useSshOpsModel()
  const st = model.status

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="SSH 管理"
        description="管理面板所在服务器的 SSH：修改登录密码、生成并部署密钥、切换密码/密钥登录（防自锁保护）、生成客户端连接配置。"
        actions={<Button size="sm" icon={RefreshCw} disabled={model.loading} onClick={() => void model.loadStatus()}>刷新状态</Button>}
      />

      {!st.supported ? (
        <Alert tone="warn" title="本机不支持 SSH 管理">本机 SSH 服务管理仅支持 Linux 服务器；面板 Windows 桌面版上此页不可用。</Alert>
      ) : (
        <>
          <Panel title="SSH 服务状态" description={st.running ? `sshd (${st.service_name}) 运行中 · 配置 ${st.config_path}` : 'sshd 服务未运行，请先启动 OpenSSH Server'} icon={Server}>
            <div className="flex flex-col">
              <StatusRow label="服务状态"><StatusPill label={st.running ? `运行中 · ${st.service_name}` : '未运行'} tone={st.running ? 'ok' : 'warn'} /></StatusRow>
              <StatusRow label="监听端口"><span className="font-mono">{st.port}</span></StatusRow>
              <StatusRow label="密码登录"><StatusPill label={st.password_auth ? '开启' : '关闭'} tone={st.password_auth ? 'info' : 'ok'} /></StatusRow>
              <StatusRow label="公钥登录"><StatusPill label={st.pubkey_auth ? '开启' : '关闭'} tone={st.pubkey_auth ? 'ok' : 'warn'} /></StatusRow>
              <StatusRow label="root 登录策略"><span className="font-mono">{st.permit_root_login || '—'}</span></StatusRow>
              <StatusRow label="管理对象"><span className="font-mono">{st.current_user || '—'} · {st.home_dir || '—'}/.ssh/authorized_keys</span></StatusRow>
              <StatusRow label="已部署公钥">
                {st.auth_keys && st.auth_keys.length
                  ? <div className="flex flex-col gap-1">{st.auth_keys.map((k, i) => <span key={i} className="font-mono text-xs text-muted">{k.type} · {k.fingerprint}{k.comment ? ` · ${k.comment}` : ''}</span>)}</div>
                  : <span className="text-xs text-muted">尚无公钥——密钥登录不可用，禁用密码登录将被拒绝</span>}
              </StatusRow>
            </div>
          </Panel>

          <Panel title="登录密码" description="修改本机用户登录密码：chpasswd 经 stdin 传入，不进命令行、不落日志" icon={Lock}>
            <div className="flex flex-wrap items-end gap-3">
              <FormField label="登录用户" help="默认 root；可填其他系统用户">
                <Input className="w-48" value={model.pwUser} onChange={model.setPwUser} placeholder="root" />
              </FormField>
              <FormField label="新密码" required>
                <PasswordInput className="w-56" value={model.pwForm.password} onChange={(value) => model.setPwForm((cur) => ({ ...cur, password: value }))} placeholder="至少 6 位" />
              </FormField>
              <FormField label="确认新密码" required>
                <PasswordInput className="w-56" value={model.pwForm.confirm} onChange={(value) => model.setPwForm((cur) => ({ ...cur, confirm: value }))} />
              </FormField>
              <Button type="primary" icon={ShieldCheck} disabled={model.busy} onClick={() => void model.submitPassword()}>修改密码</Button>
            </div>
          </Panel>

          <Panel title="密钥登录" description="部署公钥到本机 authorized_keys 并确保 sshd 开启公钥认证；sshd -t 校验通过才重载，失败自动回滚" icon={KeyRound}
            actions={<Button size="sm" icon={Plus} disabled={model.busy} onClick={() => void model.genPair()}>生成密钥对</Button>}>
            {model.keypair ? <KeypairPanel pair={model.keypair} copyText={model.copyText} downloadKey={model.downloadKey} /> : (
              <p className="text-sm text-muted">尚未生成密钥对。点右上角「生成密钥对」，或直接粘贴已有私钥（面板将从中导出公钥部署，私钥本身不落库）。</p>
            )}
            <div className="mt-3 flex flex-col gap-3">
              <FormField label="粘贴已有私钥（可选）" help="粘贴 PEM 私钥、私钥链接（http(s)://）或面板机路径（Windows 桌面版支持盘符路径），部署时只提取公钥部分。粘贴后以该私钥为部署来源（覆盖已生成的密钥对）。">
                <TextAreaField rows={4} className="font-mono" value={model.pasteKey} onChange={model.updatePasteKey} placeholder="-----BEGIN OPENSSH PRIVATE KEY----- 或私钥链接 / 路径" />
              </FormField>
              <FormField label="私钥口令（可选）"><PasswordInput className="w-56" value={model.passphrase} onChange={model.setPassphrase} /></FormField>
              <div><Button type="primary" icon={KeyRound} disabled={model.busy} onClick={() => void model.enableKey()}>部署公钥并启用密钥登录</Button></div>
              {st.pubkey_auth && st.password_auth ? <Alert tone="info" title="建议">当前密码与密钥登录均开启。确认用新私钥能登录后，再到下方「密码登录」关闭密码认证完成加固。</Alert> : null}
            </div>
          </Panel>

          <Panel title="密码登录" description="切换本机 sshd 的 PasswordAuthentication；禁用前强制校验密钥登录已就绪（防自锁）" icon={ShieldCheck}>
            <div className="flex flex-wrap items-center gap-3">
              <StatusPill label={st.password_auth ? '当前：密码登录开启' : '当前：密码登录已禁用'} tone={st.password_auth ? 'info' : 'ok'} />
              {st.password_auth
                ? <Button type="danger-ghost" disabled={model.busy || !(st.pubkey_auth && st.auth_keys && st.auth_keys.length)} title={st.pubkey_auth && st.auth_keys && st.auth_keys.length ? '' : '需先部署公钥并开启公钥认证'} onClick={() => void model.togglePasswordAuth(false)}>禁用密码登录</Button>
                : <Button type="primary" disabled={model.busy} onClick={() => void model.togglePasswordAuth(true)}>启用密码登录</Button>}
            </div>
            {!st.password_auth ? <Alert tone="ok" title="已加固">密码登录已禁用，仅密钥可登录。请妥善保管已部署私钥；指纹重置/私钥丢失时需从服务器控制台恢复。</Alert> : null}
          </Panel>

          <Panel title="连接配置" description="在你的电脑上连接本机服务器的 ~/.ssh/config 片段" icon={Server}
            actions={<Button size="sm" onClick={() => void model.loadConfigInfo()} disabled={model.busy}>加载本机信息</Button>}>
            {model.cfgInfo ? (
              <div className="flex flex-col gap-3">
                <FormField label="本机地址" help="公网地址来自云实例元数据（腾讯云/阿里云/AWS 等，NAT/EIP 映射的真实入站 IP）或出站探测；云主机网卡上通常只有内网 IP。NAT 网关场景入站与出站可能不同，如连接不通请直填弹性公网 IP。">
                  <SelectField className="w-80" ariaLabel="本机地址" value={model.cfgIp || undefined}
                    options={model.cfgOptions}
                    onChange={(value) => model.setCfgIp(String(value))} />
                </FormField>
                <FormField label="本机私钥路径（密钥认证时）">
                  <Input className="w-96" value={model.cfgIdentity} onChange={model.setCfgIdentity} />
                </FormField>
                <FormField label="~/.ssh/config 片段">
                  <TextAreaField readOnly rows={8} className="font-mono" value={model.cfgText} onChange={() => {}} />
                </FormField>
                <div><Button type="primary" icon={Copy} onClick={() => void model.copyText(model.cfgText, '配置')}>复制配置</Button></div>
              </div>
            ) : <p className="text-sm text-muted">点右上角「加载本机信息」获取本机地址 / 端口并生成连接配置。</p>}
          </Panel>
        </>
      )}
    </main>
  )
}