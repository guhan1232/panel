import { QRCodeSVG } from 'qrcode.react'
import { Lock, Menu, RefreshCw, Server, Settings, Shield, Sun, User } from 'lucide-react'
import {
  Alert, Button, DataTable, Descriptions, FormField, Input, PageHeader, Panel,
  PasswordInput, SelectField, StatusPill, type DataTableColumn
} from '../../components/kit'
import { FilePick } from './FilePick'
import { ipISPText, ipLocText } from '../../utils'
import { navToggleGroups, policyOptions, type SettingModel } from './useSettingModel'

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
        description="管理员凭据、二次验证、设备会话与面板外观。"
        actions={<StatusPill label="核心配置" tone="info" />}
      />

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Panel title="面板名称" description="自定义侧栏左上角与登录页显示的名称（1-40 字）；留空恢复默认「寒语馨面板」" icon={Settings}
          footer={<Button type="primary" loading={model.savingPanelName} disabled={!model.isAdmin} onClick={() => void model.savePanelName()}>保存名称</Button>}
        >
          <FormField label="面板名称">
            <Input value={model.panelName} placeholder="寒语馨面板" maxLength={40} disabled={!model.isAdmin} onChange={model.setPanelName} />
          </FormField>
          {!model.isAdmin ? <Alert tone="neutral">仅管理员可修改面板名称。</Alert> : null}
        </Panel>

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
      </div>

      <div className="grid items-start gap-4 lg:grid-cols-2">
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
            </>
          ) : (
            <Alert tone="neutral">尚未绑定或已解除。</Alert>
          )}
        </Panel>
      </div>

      <Panel title="背景设置" description="面板全局背景（登录页与内页共用）：上传图片或填外链地址，清除后恢复纯色底" icon={Sun}
        footer={<>
          {model.bgCfg.mode !== 'none' ? <Button type="danger" loading={model.bgSaving} disabled={!model.isAdmin} onClick={() => void model.clearBg()}>清除背景（恢复纯色底）</Button> : null}
          <Button size="sm" icon={RefreshCw} onClick={() => void model.loadBg()}>刷新</Button>
        </>}
      >
        <Descriptions
          items={[
            {
              label: '当前背景',
              value: model.bgCfg.mode === 'upload'
                ? <StatusPill label="已上传图片" tone="ok" />
                : model.bgCfg.mode === 'url'
                  ? <StatusPill label="外链图片" tone="info" />
                  : <StatusPill label="纯色底（未设置）" tone="neutral" />
            },
            ...(model.bgPreview ? [{
              label: '预览',
              value: <img src={model.bgPreview} alt="背景预览" className="block max-h-40 max-w-[320px] rounded-md border border-separator" />
            }] : [])
          ]}
        />

        <FormField label="上传背景图（≤8MB，jpg/png/webp/gif）" help="上传后立即生效，页面背景会切换为该图片。">
          <div>
            <FilePick
              accept=".jpg,.jpeg,.png,.webp,.gif"
              disabled={!model.isAdmin || model.bgUploading}
              beforeUpload={model.checkBgFile}
              onSelect={(picked) => void model.uploadBg(picked)}
              ariaLabel="选择背景图片"
            >
              选择图片上传…
            </FilePick>
          </div>
        </FormField>
        <FormField label="或填写图片外链地址">
          <div className="flex w-full flex-wrap gap-2">
            <Input
              value={model.bgUrl}
              placeholder="https://…/background.jpg"
              disabled={!model.isAdmin}
              className="min-w-0 flex-1"
              onChange={model.setBgUrl}
              onKeyDown={(event) => { if (event.key === 'Enter') void model.saveBgUrl() }}
            />
            <Button loading={model.bgSaving} disabled={!model.isAdmin} onClick={() => void model.saveBgUrl()}>应用外链</Button>
          </div>
        </FormField>
      </Panel>

      <Panel title="侧边栏功能开关" description="按需隐藏侧边栏中的功能模块，全局生效；仪表盘与系统设置始终显示" icon={Menu}
        actions={<Button size="sm" icon={RefreshCw} onClick={() => void model.loadNavHidden()}>刷新</Button>}
        footer={<>
          <Button type="primary" loading={model.navSaving} disabled={!model.isAdmin} onClick={() => void model.saveNavHidden()}>保存显示设置</Button>
          <Button disabled={!model.isAdmin} onClick={() => void model.resetNavHidden()}>全部显示</Button>
          {!model.isAdmin ? <StatusPill label="仅管理员可修改" tone="neutral" /> : null}
        </>}
      >
        <div className="flex flex-col gap-4">
          {navToggleGroups.map((group) => (
            <div key={group.label}>
              <div className="mb-1.5 text-xs font-semibold text-muted">{group.label}</div>
              <div className="grid gap-1.5 [grid-template-columns:repeat(auto-fill,minmax(200px,1fr))]">
                {group.items.map((item) => (
                  <div key={item.path} className="flex min-w-0 items-center justify-between gap-2.5 rounded-md border border-separator bg-surface-secondary px-2.5 py-1.5">
                    <span className="min-w-0 truncate text-xs text-muted">{item.label}</span>
                    <input
                      type="checkbox"
                      checked={!model.navHidden.includes(item.path)}
                      disabled={!model.isAdmin}
                      aria-label={`显示 ${item.label}`}
                      onChange={(event) => model.toggleNav(item.path, event.target.checked)}
                    />
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>

        <Alert tone="info">开关打开=显示，关闭=隐藏；隐藏仅收起侧边栏入口，不改变接口权限，直接输入网址仍可访问对应页面。</Alert>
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
