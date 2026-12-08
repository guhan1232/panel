import { QRCodeSVG } from 'qrcode.react'
import { Lock, RefreshCw, Server, Shield, User } from 'lucide-react'
import {
  Alert, Button, DataTable, FormField, Input, PageHeader, Panel,
  PasswordInput, SelectField, StatusPill, type DataTableColumn
} from '../../components/kit'
import { ipISPText, ipLocText } from '../../utils'
import { policyOptions, type SettingModel } from './useSettingModel'

export default function AccountTab({ model }: { model: SettingModel }) {
  const sessionColumns: DataTableColumn<any>[] = [
    {
      key: 'ip',
      header: 'IP / 归属地',
      width: 190,
      cell: (row) => (
        <div className="min-w-0">
          <span className="font-mono">{row.ip}</span>
          {ipLocText(row) ? <div className="truncate text-xs leading-[1.4] text-muted" title={ipISPText(row)}>{ipLocText(row)}</div> : null}
        </div>
      )
    },
    {
      key: 'client',
      header: '客户端',
      width: 150,
      cell: (row) => row.client === 'app'
        ? <StatusPill label={'APP' + (row.device_name ? ' · ' + row.device_name : '')} tone="ok" />
        : <StatusPill label="Web" tone="info" />
    },
    {
      key: 'ua',
      header: '设备',
      width: 220,
      cell: (row) => <span className="block truncate text-muted" title={row.ua}>{row.ua}</span>
    },
    { key: 'last_active', header: '最近在线', width: 170, cell: (row) => <span className="font-mono">{row.last_active}</span> },
    { key: 'expires', header: '过期', width: 170, cell: (row) => <span className="font-mono">{row.expires}</span> },
    {
      key: 'actions',
      header: '操作',
      width: 90,
      align: 'end',
      cell: (row) => !row.current
        ? <Button type="text" size="sm" onClick={() => void model.revoke(row)}>踢出</Button>
        : <StatusPill label="本设备" tone="info" />
    }
  ]

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="账号与安全"
        description="登录用户名、密码、两因素验证与设备会话。"
        actions={<StatusPill label="核心配置" tone="info" />}
      />

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Panel title="账号信息" description="修改登录用户名；初始随机用户名建议尽快改为易记名称" icon={User}
          footer={<Button type="primary" loading={model.savingName} onClick={() => void model.saveUsername()}>保存用户名</Button>}
        >
          <FormField label="当前用户名">
            <span className="font-mono"><b>{model.auth.username}</b></span>
          </FormField>
          <FormField label="新用户名">
            <Input value={model.newUsername} placeholder="3-64 位，字母/数字/_/-" onChange={model.setNewUsername} />
          </FormField>
          <Alert tone="neutral">修改后需用新用户名重新登录；SSH 首次输出的初始凭据文件将在你首次修改密码后自动删除。</Alert>
        </Panel>

        <Panel title="修改管理员密码" description="新密码至少 8 位，修改后当前会话保持有效" icon={Lock}
          footer={<Button type="primary" loading={model.saving} onClick={() => void model.submit()}>修改密码</Button>}
        >
          <FormField label="原密码">
            <PasswordInput value={model.pwdForm.old} autoComplete="current-password" onChange={(value) => model.updatePwdForm({ old: value })} />
          </FormField>
          <FormField label="新密码">
            <PasswordInput value={model.pwdForm.n1} placeholder="至少 8 位" autoComplete="new-password" onChange={(value) => model.updatePwdForm({ n1: value })} />
          </FormField>
          <FormField label="确认密码">
            <PasswordInput
              value={model.pwdForm.n2}
              autoComplete="new-password"
              onChange={(value) => model.updatePwdForm({ n2: value })}
              onKeyDown={(event) => { if (event.key === 'Enter') void model.submit() }}
            />
          </FormField>
        </Panel>
      </div>

      <Panel
        title="两因素验证（TOTP）"
        description="启用后登录需输入验证器 App 的 6 位动态码"
        icon={Shield}
        actions={<>
          <Button size="sm" type="primary" onClick={() => void model.setup2fa()}>开始绑定</Button>
          <Button size="sm" type="danger-ghost" onClick={() => void model.disable2fa()}>解除绑定</Button>
        </>}
      >
        {model.faSecret ? (
          <>
            <p className="text-xs leading-6 text-muted">
              用寒语馨面板 APP「扫码绑定」扫描以下二维码（APP 即验证器，动态码在 APP 内查看）；也可手动录入密钥到其他验证器后输入动态码确认：
            </p>
            <div className="flex flex-wrap items-start gap-2">
              <div className="inline-flex shrink-0 rounded-md border border-separator bg-white p-2">
                <QRCodeSVG value={model.faURL} size={170} level="M" />
              </div>
              <div className="flex min-w-0 flex-1 flex-col gap-2">
                <div>
                  <div className="text-xs text-muted">密钥</div>
                  <div className="[overflow-wrap:anywhere] font-mono"><b>{model.faSecret}</b></div>
                </div>
                <div>
                  <div className="text-xs text-muted">otpauth 地址</div>
                  <div className="[overflow-wrap:anywhere] font-mono text-xs text-muted">{model.faURL}</div>
                </div>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {model.faReplacing ? (
                <Input
                  value={model.faOldCode}
                  placeholder="旧验证器 6 位动态码"
                  className="w-[210px] font-mono"
                  maxLength={6}
                  aria-label="旧两因素验证码"
                  onChange={model.setFaOldCode}
                />
              ) : null}
              <Input
                value={model.faCode}
                placeholder="6 位动态码"
                className="w-[180px] font-mono"
                maxLength={6}
                aria-label="6 位动态码"
                onChange={model.setFaCode}
              />
              <Button type="primary" loading={model.faSaving} onClick={() => void model.confirm2fa()}>确认启用</Button>
            </div>
            {model.faReplacing ? (
              <form className="contents" autoComplete="off" onSubmit={(e) => e.preventDefault()}>
                <div className="mt-2">
                  <Input
                    type="password"
                    value={model.faPassword}
                    placeholder="登录密码（更换 2FA 需要验证）"
                    className="w-[280px]"
                    autoComplete="current-password"
                    aria-label="登录密码"
                    onChange={model.setFaPassword}
                  />
                </div>
              </form>
            ) : null}
          </>
        ) : (
          <Alert tone="neutral">尚未绑定或已解除。</Alert>
        )}
      </Panel>

      <Panel title="在线会话" description="当前账号在其他设备的登录会话，可踢出；可配置超时自动踢出策略" icon={Server}
        actions={<>
          <Button
            size="sm"
            type="danger-ghost"
            loading={model.revokingOthers}
            disabled={!model.sessions.some((x: any) => !x.current)}
            onClick={() => void model.revokeOthers()}
          >退出其他设备</Button>
          <Button size="sm" icon={RefreshCw} onClick={() => void model.loadSessions()}>刷新</Button>
        </>}
      >
        <div className="flex flex-wrap items-end gap-3">
          <FormField label="不在线超过" help="距最后一次访问超时即自动踢出">
            <SelectField
              value={String(model.sessionPolicy.offline)}
              options={policyOptions}
              className="w-[140px]"
              ariaLabel="不在线超过"
              onChange={(value) => model.updateSessionPolicy({ offline: Number(value) })}
            />
          </FormField>
          <FormField label="不登录超过" help="距登录时间超时即自动踢出">
            <SelectField
              value={String(model.sessionPolicy.notLogin)}
              options={policyOptions}
              className="w-[140px]"
              ariaLabel="不登录超过"
              onChange={(value) => model.updateSessionPolicy({ notLogin: Number(value) })}
            />
          </FormField>
          <Button size="sm" type="primary" loading={model.policySaving} onClick={() => void model.savePolicy()}>保存策略</Button>
          {!model.isAdmin ? <StatusPill label="仅管理员可修改" tone="neutral" /> : null}
        </div>

        <DataTable
          columns={sessionColumns}
          rows={model.sessions}
          rowKey={(row) => String(row.id)}
          emptyTitle="没有在线会话"
          ariaLabel="在线会话"
        />
      </Panel>
    </div>
  )
}
