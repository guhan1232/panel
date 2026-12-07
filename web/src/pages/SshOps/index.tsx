import { Copy, Download, KeyRound, Plus, Server, Upload } from 'lucide-react'
import { FilePick } from '../Setting/FilePick'
import { Alert, Button, DataTable, Dialog, Drawer, FormField, Input, PageHeader, Panel, PasswordInput, RadioGroup, StatusPill, TextAreaField, type DataTableColumn } from '../../components/kit'
import type { HostInfo } from '../Terminal/term-session'
import { useSshOpsModel, type Keypair } from './useSshOpsModel'

// KeypairPanel 生成结果展示：公钥/私钥只读 + 复制/下载（私钥仅此一次展示机会）。
function KeypairPanel({ pair, copyText, downloadKey }: { pair: Keypair; copyText: (text: string, what: string) => void; downloadKey: (pem: string, filename: string) => void }) {
  return (
    <>
      <FormField label="公钥（authorized_keys 一行）">
        <TextAreaField readOnly rows={2} className="font-mono" value={pair.public_key} onChange={() => {}} />
        <div className="mt-1"><Button size="sm" type="text" icon={Copy} onClick={() => copyText(pair.public_key, '公钥')}>复制公钥</Button></div>
      </FormField>
      <FormField label="私钥（OpenSSH PEM）" help="私钥仅生成时展示一次，面板不落库保存，请立即下载或复制保存到本机 ~/.ssh/。">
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

export default function SshOpsPage() {
  const model = useSshOpsModel()

  const columns: DataTableColumn<HostInfo>[] = [
    {
      key: 'host', header: '主机', width: 320, cell: (row) => (
        <div className="flex min-w-0 flex-col gap-1.5">
          <span className="truncate font-semibold text-foreground">{row.name || row.host}</span>
          <span className="truncate font-mono text-xs text-muted">{row.username}@{row.host}:{row.port}</span>
        </div>
      )
    },
    {
      key: 'auth', header: '认证方式', width: 140, cell: (row) => (
        <StatusPill label={row.auth_type === 'key' ? '密钥' : '密码'} tone={row.auth_type === 'key' ? 'ok' : 'info'} />
      )
    },
    {
      key: 'actions', header: '操作', width: 340, align: 'end', cell: (row) => (
        <div className="flex justify-end gap-1">
          <Button type="text" size="sm" onClick={() => model.openPassword(row)}>修改密码</Button>
          {row.auth_type === 'password'
            ? <Button type="text" size="sm" onClick={() => model.openSwitch(row)}>切换为密钥</Button>
            : <Button type="text" size="sm" disabled={!row.has_password} title={row.has_password ? '' : '请先修改密码，再切回密码认证'} onClick={() => void model.switchToPassword(row)}>切回密码</Button>}
          <Button type="text" size="sm" onClick={() => model.openConfig(row)}>连接配置</Button>
        </div>
      )
    }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="SSH 管理"
        description="在线修改服务器 SSH 登录密码、生成密钥对并部署公钥、在密码与密钥认证之间自由切换，生成 ssh 客户端连接配置。"
        actions={<Button size="sm" type="primary" icon={Plus} onClick={() => void model.openGenStandalone()}>生成密钥对</Button>}
      />

      <Panel title="SSH 主机" description={`已收藏 ${model.hosts.length} 台 · 凭据云端 AES 加密存储；密码/密钥随时互切，操作全程审计`} icon={Server}>
        <DataTable columns={columns} rows={model.hosts} rowKey={(row) => String(row.id)} emptyTitle="暂无收藏主机" ariaLabel="SSH 主机列表" />
        {!model.hosts.length ? <p className="text-xs text-muted">还没有收藏主机：先到「终端」页新增 SSH 主机收藏，回到这里即可在线改密码与切换密钥登录。</p> : null}
      </Panel>

      {/* 修改密码 */}
      <Dialog open={model.pwOpen} title={`修改 SSH 密码 · ${model.pwHost?.name || model.pwHost?.host || ''}`} okText="确认修改" onOpenChange={model.setPwOpen} onOk={() => void model.submitPassword()}>
        <Alert tone="info" title="执行方式">面板将用现有凭据 SSH 连上目标机，经 chpasswd 修改用户登录密码；成功后自动同步更新收藏凭据。密码经 stdin 传入，不会出现在远程命令行与日志中。</Alert>
        <div className="mt-3">
          <FormField label="登录用户"><Input readOnly value={model.pwHost ? `${model.pwHost.username} @ ${model.pwHost.host}:${model.pwHost.port}` : ''} onChange={() => {}} /></FormField>
        </div>
        <FormField label="新密码" required><PasswordInput value={model.pwForm.password} onChange={(value) => model.setPwForm((cur) => ({ ...cur, password: value }))} placeholder="至少 6 位" /></FormField>
        <FormField label="确认新密码" required><PasswordInput value={model.pwForm.confirm} onChange={(value) => model.setPwForm((cur) => ({ ...cur, confirm: value }))} /></FormField>
      </Dialog>

      {/* 切换为密钥认证 */}
      <Drawer open={model.swOpen} title={`切换为密钥认证 · ${model.swHost?.name || model.swHost?.host || ''}`} width={680} onOpenChange={model.setSwOpen}
        footer={<><Button type="text" onClick={() => model.setSwOpen(false)}>取消</Button><Button type="primary" disabled={model.busy} onClick={() => void model.submitSwitch()}>部署公钥并切换</Button></>}>
        <Alert tone="info" title="切换流程">面板用现有凭据连接目标机 → 幂等追加公钥到 authorized_keys → 用新私钥重新登录验证 → 验证通过才切换收藏的认证方式；原密码保留，随时可切回。</Alert>
        <div className="mt-3">
          <FormField label="私钥来源">
            <RadioGroup label="私钥来源" value={model.swForm.mode} onChange={(value) => model.setSwForm((cur) => ({ ...cur, mode: value as 'gen' | 'paste' }))}
              options={[{ value: 'gen', label: '生成新密钥对（推荐）' }, { value: 'paste', label: '粘贴已有私钥' }]} />
          </FormField>
        </div>
        {model.swForm.mode === 'gen' ? (
          <>
            {!model.swForm.keypair
              ? <div className="flex items-center gap-2"><Button size="sm" icon={KeyRound} disabled={model.busy} onClick={() => void model.genPair(true)}>生成 ed25519 密钥对</Button><span className="text-xs text-muted">生成后自动部署公钥到目标机</span></div>
              : <KeypairPanel pair={model.swForm.keypair} copyText={model.copyText} downloadKey={model.downloadKey} />}
          </>
        ) : (
          <>
            <FormField label="私钥" help="支持选择本地私钥文件、粘贴 PEM 私钥、私钥链接（http(s):// 直链）或面板机路径（Windows 桌面版支持盘符路径）。">
              <FilePick size="sm" icon={Upload} ariaLabel="选择本地私钥文件" onSelect={model.pickPasteKeyFile}>选择私钥文件…</FilePick>
              <TextAreaField value={model.swForm.pasteKey} onChange={(value) => model.setSwForm((cur) => ({ ...cur, pasteKey: value }))} rows={5} className="mt-2 font-mono" placeholder="粘贴 PEM，或填私钥链接 / 面板机路径" />
            </FormField>
            <FormField label="私钥口令（可选）"><PasswordInput value={model.swForm.passphrase} onChange={(value) => model.setSwForm((cur) => ({ ...cur, passphrase: value }))} /></FormField>
          </>
        )}
      </Drawer>

      {/* 独立生成密钥对 */}
      <Dialog open={model.genOpen} title="生成 SSH 密钥对" okText="完成" onOpenChange={model.setGenOpen}>
        {model.genResult ? <KeypairPanel pair={model.genResult} copyText={model.copyText} downloadKey={model.downloadKey} /> : null}
        <p className="mt-2 text-xs text-muted">此入口仅生成密钥材料供外部工具使用；要在某台主机上启用密钥登录，请在主机行内点「切换为密钥」。</p>
      </Dialog>

      {/* 连接配置 */}
      <Drawer open={model.cfgOpen} title={`连接配置 · ${model.cfgHost?.name || model.cfgHost?.host || ''}`} width={640} onOpenChange={model.setCfgOpen}
        footer={<Button type="primary" icon={Copy} onClick={() => void model.copyText(model.cfgText, '配置')}>复制配置</Button>}>
        {model.cfgHost?.auth_type === 'key'
          ? (
            <>
              <FormField label="本机私钥路径" help="私钥保存到本机后填写其路径（如 ~/.ssh/id_ed25519_panel.pem），写入下方 IdentityFile。">
                <Input value={model.cfgIdentity} onChange={model.setCfgIdentity} placeholder="~/.ssh/id_ed25519_panel.pem" />
              </FormField>
              <Alert tone="info" title="私钥保存提示">切换密钥时下载的私钥请保存到本机并设置权限（chmod 600 / Windows 下限权），路径填入上方输入框。</Alert>
            </>
          )
          : <Alert tone="info" title="密码认证">当前主机使用密码认证，配置片段不包含 IdentityFile；如需密钥登录，请先在该主机行内切换为密钥。</Alert>}
        <div className="mt-2">
          <FormField label="~/.ssh/config 片段">
            <TextAreaField readOnly rows={10} className="font-mono" value={model.cfgText} onChange={() => {}} />
          </FormField>
        </div>
        <p className="text-xs text-muted">将片段追加到本机 ~/.ssh/config（无则新建并 chmod 600），随后可直接 ssh {model.cfgHost ? (model.cfgHost.name || model.cfgHost.host).replace(/\s+/g, '-') : ''} 连接。</p>
      </Drawer>
    </main>
  )
}