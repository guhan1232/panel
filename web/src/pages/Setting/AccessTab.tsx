import { Cloud, Copy, GitBranch, Link2, Lock, Plug, Plus, RefreshCw, Smartphone, User } from 'lucide-react'
import { AppBindDialog } from '../../components/AppBindDialog'
import {
  Alert, Button, CodeBlock, Descriptions, EmptyState, FormField, Input, PageHeader, Panel,
  PasswordInput, Segmented, SelectField, StatusPill, TextAreaField
} from '../../components/kit'
import { oauthRoleOptions, permModeOptions, scopeOptions, type SettingModel } from './useSettingModel'

function ScopeGrid({ model, target }: { model: SettingModel; target: 'api' | 'mcp' }) {
  const t = target === 'api' ? model.apiToken : model.mcpToken
  const value = target === 'api' ? model.apiPermForm.scopes : model.mcpPermForm.scopes
  const toggle = (scope: string, checked: boolean) => {
    const next = checked
      ? [...value, scope]
      : value.filter((item) => item !== scope)
    if (target === 'api') model.updateApiPermForm({ scopes: next })
    else model.updateMcpPermForm({ scopes: next })
  }
  return (
    <div className="grid w-full gap-x-3 gap-y-1.5 [grid-template-columns:repeat(auto-fill,minmax(150px,1fr))]">
      {scopeOptions(t).map((option) => (
        <label key={option.value} className="flex min-w-0 items-center gap-2 text-[13px]">
          <input type="checkbox" checked={value.includes(option.value)} onChange={(event) => toggle(option.value, event.target.checked)} aria-label={option.label} />
          <span className="truncate">{option.label}</span>
        </label>
      ))}
    </div>
  )
}

function TokenPermForm({ model, target }: { model: SettingModel; target: 'api' | 'mcp' }) {
  const form = target === 'api' ? model.apiPermForm : model.mcpPermForm
  const update = target === 'api' ? model.updateApiPermForm : model.updateMcpPermForm
  const readonlyLabel = target === 'api' ? '只读模式（仅允许查询类请求，所有写操作将被拒绝）' : '只读模式（MCP 工具内仅执行查询类操作）'
  return (
    <>
      <FormField label="权限模式">
        <Segmented value={form.mode} options={permModeOptions} onChange={(value) => update({ mode: String(value) })} />
      </FormField>
      {form.mode === 'custom' ? (
        <FormField label="按模块授权">
          <ScopeGrid model={model} target={target} />
        </FormField>
      ) : null}
      <label className="flex min-w-0 items-center gap-2 text-[13px]">
        <input type="checkbox" checked={!!form.readonly} onChange={(event) => update({ readonly: event.target.checked })} aria-label="只读模式" />
        <span>{readonlyLabel}</span>
      </label>
    </>
  )
}

export default function AccessTab({ model }: { model: SettingModel }) {
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="接入与扩展"
        description="面向脚本、AI 客户端与移动端的连接配置。"
        actions={<StatusPill label={model.apiToken.enabled ? 'API 已启用' : 'API 未启用'} tone={model.apiToken.enabled ? 'ok' : 'neutral'} />}
      />

      <Panel
        title="开放 API Token"
        description="供外部脚本直调面板 API（Authorization: Bearer），与 MCP Token 相互独立、密钥与权限各自配置"
        icon={Plug}
        actions={<Button size="sm" icon={RefreshCw} onClick={() => void model.loadTokens()}>刷新</Button>}
        footer={model.apiToken.enabled ? (
          <>
            <span className="flex-1 text-xs text-muted">保存立即生效，Token 值不变，客户端无需重新配置</span>
            <Button size="sm" type="primary" loading={model.permSaving} onClick={() => void model.savePerm('api')}>保存权限</Button>
          </>
        ) : undefined}
      >
        <Descriptions
          items={[
            { label: '状态', value: <StatusPill label={model.apiToken.enabled ? '已启用' : '未启用'} tone={model.apiToken.enabled ? 'ok' : 'warn'} /> },
            {
              label: 'Token',
              value: (
                <div className="flex flex-wrap items-center gap-1">
                  <span className="[overflow-wrap:anywhere] font-mono">
                    {model.apiToken.token
                      ? (model.apiRevealed ? model.apiToken.token : model.apiToken.token.slice(0, 8) + '••••••••')
                      : model.apiToken.hashed ? '已保存（仅生成时展示一次，如需查看请重置）' : '—'}
                  </span>
                  {model.apiToken.token ? <Button type="text" size="sm" onClick={() => model.setApiRevealed(!model.apiRevealed)}>{model.apiRevealed ? '隐藏' : '显示'}</Button> : null}
                </div>
              )
            },
            { label: '权限', value: <StatusPill label={model.apiPermLabel} tone={model.apiToken.readonly ? 'warn' : 'neutral'} /> }
          ]}
        />

        <div className="flex flex-wrap items-center gap-2">
          <Button type="primary" loading={model.tokenBusy} onClick={() => void model.genToken('api')}>{model.apiToken.enabled ? '重置 Token' : '生成 Token 启用'}</Button>
          {model.apiToken.enabled ? <Button type="danger" loading={model.tokenBusy} onClick={() => void model.clearToken('api')}>禁用开放 API</Button> : null}
        </div>

        {model.apiToken.enabled ? <TokenPermForm model={model} target="api" /> : null}
        <Alert tone="warn">
          Token 等效管理员权限：仅经 HTTPS 调用，泄露后立即重置。REST 示例：<span className="font-mono">curl -H "Authorization: Bearer &lt;token&gt;" {model.panelOrigin}/api/sites</span>
        </Alert>
      </Panel>

      <Panel
        title="MCP 服务"
        description="连接常用 AI 工具（Trae / Claude / Cursor 等），用自然语言管理面板"
        icon={GitBranch}
        actions={(
          <Button
            size="sm"
            type={model.mcpToken.enabled ? 'danger-ghost' : 'primary'}
            loading={model.tokenBusy}
            onClick={() => void (model.mcpToken.enabled ? model.clearToken('mcp') : model.genToken('mcp'))}
          >
            {model.mcpToken.enabled ? '停止服务' : '启用服务'}
          </Button>
        )}
      >
        <Descriptions
          items={[
            { label: 'MCP 服务', value: <StatusPill label={model.mcpToken.enabled ? '运行正常' : '未启用'} tone={model.mcpToken.enabled ? 'ok' : 'neutral'} /> },
            { label: '防火墙', value: <StatusPill label={model.fwLabel} tone={model.fwOk ? 'ok' : 'warn'} /> },
            { label: 'HTTPS', value: <StatusPill label={model.tlsEnabled ? '正常' : '未启用'} tone={model.tlsEnabled ? 'ok' : 'warn'} /> },
            { label: '今日调用', value: <span><span className="font-mono"><b>{model.mcpToken.today_calls ?? 0}</b></span> 次</span> }
          ]}
        />

        <Panel
          dense
          title="步骤一：设置当前 MCP 访问权限"
          icon={Lock}
          actions={<StatusPill label={model.mcpPermLabel === '—' ? '未配置' : model.mcpPermLabel} tone={model.mcpToken.readonly ? 'warn' : 'neutral'} />}
        >
          <p className="text-xs leading-6 text-muted">为 MCP Token 配置权限模式与模块授权（与开放 API Token 相互独立；自定义权限需包含「MCP 工具」模块）。</p>
          {model.mcpToken.enabled ? (
            <>
              <TokenPermForm model={model} target="mcp" />
              <div className="flex flex-wrap items-center gap-2">
                <Button size="sm" type="primary" loading={model.permSaving} onClick={() => void model.savePerm('mcp')}>保存权限</Button>
              </div>
            </>
          ) : null}
        </Panel>

        <Panel dense title="步骤二：复制 MCP 安装提示词文档" icon={Copy}>
          <p className="text-xs leading-6 text-muted">
            获取安装提示词并粘贴至 AI 工具执行，Agent 将按文档自行完成接入（读取信息 → 处理证书 → 写入配置 → 验证）。提示词包含 Token 等敏感信息，请勿转发或泄露。
          </p>
          <div>
            {!model.promptShown ? (
              <Button disabled={!model.mcpToken.enabled} loading={model.guideLoading} type="primary" onClick={() => void model.loadAgentGuide()}>获取安装提示词</Button>
            ) : (
              <>
                <CodeBlock code={model.mcpPrompt} language="MCP 安装提示词（整篇复制，粘贴至 AI 工具执行）" />
                <div className="mt-2 flex flex-wrap items-center gap-2">
                  <Button size="sm" onClick={() => void model.copyPrompt()}>复制提示词</Button>
                  <Button size="sm" type="text" onClick={() => model.setPromptShown(false)}>隐藏</Button>
                </div>
              </>
            )}
          </div>
        </Panel>
      </Panel>

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Panel title="移动 APP" description="安卓 APP 连接与自更新：对外地址用于扫码登录二维码；APK 地址供 APP 检查更新与下载" icon={Smartphone}
          footer={<>
            <Button size="sm" type="primary" onClick={() => model.setBindDlg(true)}>绑定移动 APP</Button>
            <Button size="sm" type="primary" loading={model.appSaving} onClick={() => void model.saveAppConfig()}>保存 APP 配置</Button>
          </>}
        >
          <FormField label="面板对外地址">
            <Input value={model.appForm.public_url} placeholder="留空按反代头/请求头自动推导，如 https://panel.hanyuxin.cn" onChange={(value) => model.updateAppForm({ public_url: value })} />
          </FormField>
          <FormField label="APK 下载地址">
            <Input value={model.appForm.apk_url} placeholder="https://…/hanyuxin-panel.apk" onChange={(value) => model.updateAppForm({ apk_url: value })} />
          </FormField>
          <FormField label="APP 最新版本">
            <Input value={model.appForm.latest_version} placeholder="如 1.0.0（APP 启动时比对提示更新）" onChange={(value) => model.updateAppForm({ latest_version: value })} />
          </FormField>
          <FormField label="更新说明">
            <TextAreaField value={model.appForm.release_notes} rows={3} placeholder="本版更新内容" onChange={(value) => model.updateAppForm({ release_notes: value })} />
          </FormField>
        </Panel>

        <Panel title="CDN 加速（恒枢云 SCDN）" description="网站创建时可一键接入恒枢云 CDN：自动建 CDN 站点、上传绑定证书、自动配置 CNAME 解析。先在此手动保存 API 密钥。" icon={Cloud}
          actions={<Button size="sm" icon={RefreshCw} onClick={() => void model.loadCdnStatus()}>刷新</Button>}
          footer={<>
            <Button type="primary" loading={model.cdnKeySaving} onClick={() => void model.saveCdnKey()}>保存并验证</Button>
            {model.cdnStatus.configured ? <Button type="danger" loading={model.cdnKeySaving} onClick={() => void model.clearCdnKey()}>清除密钥</Button> : null}
          </>}
        >
          <Descriptions
            items={[
              {
                label: 'API 密钥',
                value: model.cdnStatus.configured && model.cdnStatus.valid
                  ? <StatusPill label="已配置 · 有效" tone="ok" />
                  : model.cdnStatus.configured
                    ? <StatusPill label="已配置 · 已失效" tone="danger" />
                    : <StatusPill label="未配置" tone="neutral" />
              },
              ...(model.cdnStatus.username ? [{ label: '绑定账号', value: <span className="font-mono">{model.cdnStatus.username}</span> }] : []),
              ...(model.cdnStatus.configured && !model.cdnStatus.valid ? [{ label: '失效原因', value: <span className="text-muted">{model.cdnStatus.error}</span> }] : []),
              ...(model.cdnPackages.length ? [{ label: '已购套餐', value: <span className="font-mono">{model.cdnPackages.map(model.pkgLabel).join('；')}</span> }] : []),
              ...(model.cdnStatus.server_ip ? [{ label: '服务器公网 IP', value: <span className="font-mono">{model.cdnStatus.server_ip}</span> }] : [])
            ]}
          />

          <FormField label="API 密钥" help="保存时即到恒枢云校验有效性，密钥加密存储于面板数据库；接入需账户已购买 CDN 套餐且流量未超限。">
            <PasswordInput
              value={model.cdnKeyForm.key}
              placeholder="恒枢云控制台 →「API 密钥」复制（64 位十六进制）"
              autoComplete="off"
              onChange={(value) => model.updateCdnKeyForm({ key: value })}
            />
          </FormField>
        </Panel>
      </div>

      <Panel
        title="第三方登录（OAuth）"
        description="自定义 OAuth/OIDC 提供商（Keycloak / Authentik / Auth0 / Okta / Casdoor 等均可），可添加多个；启用后用户可在登录页用第三方账号登录面板，首次登录需绑定面板账号，也可开启自动注册直接建号"
        icon={Link2}
        actions={<Button size="sm" icon={RefreshCw} loading={model.oauthLoading} onClick={() => void model.loadOAuth()}>刷新</Button>}
        footer={(
          <>
            <span className="flex-1 text-xs text-muted">保存立即生效；已配置的 Secret 留空则保持不变</span>
            <Button size="sm" type="primary" loading={model.oauthSaving} onClick={() => void model.saveOAuth()}>保存 OAuth 配置</Button>
          </>
        )}
      >
        <Alert tone="info">
          回调地址需与提供商控制台中所填完全一致；三端点地址可从 IdP 的 <span className="font-mono">{model.panelOrigin}/.well-known/openid-configuration</span> 发现文档复制。密钥加密存储于面板数据库。
        </Alert>

        <FormField label="全局策略" help="自动注册的账号无密码（仅可经第三方登录），可在「用户管理」重置密码。">
          <div className="flex flex-wrap items-center gap-2">
            <label className="flex min-w-0 items-center gap-2 text-[13px]">
              <input
                type="checkbox"
                checked={!!model.oauthGlobal.auto_register}
                aria-label="自动注册"
                onChange={(event) => model.updateOAuthGlobal({ auto_register: event.target.checked })}
              />
              <span>自动注册（未绑定用户首次登录自动创建账号，默认关闭）</span>
            </label>
            {model.oauthGlobal.auto_register ? (
              <SelectField
                value={String(model.oauthGlobal.auto_role)}
                options={oauthRoleOptions}
                className="w-[190px]"
                ariaLabel="自动注册默认角色"
                onChange={(value) => model.updateOAuthGlobal({ auto_role: String(value) })}
              />
            ) : null}
          </div>
        </FormField>

        {!model.oauthProvs.length ? <EmptyState compact title="暂无提供商" description="点击下方「添加提供商」开始配置。" /> : null}

        {model.oauthProvs.map((p: any, idx: number) => (
          <Panel
            key={p.id}
            dense
            title={p.label || '未命名提供商'}
            icon={Link2}
            actions={(
              <div className="flex items-center gap-2">
                <StatusPill label={p.enabled ? '启用' : '停用'} tone={p.enabled ? 'ok' : 'neutral'} />
                <input
                  type="checkbox"
                  checked={!!p.enabled}
                  aria-label={`启用 ${p.label || p.id}`}
                  onChange={(event) => model.updateOAuthProv(idx, { enabled: event.target.checked })}
                />
                <Button type="text" size="sm" onClick={() => void model.removeOAuthProv(idx)}>删除</Button>
              </div>
            )}
          >
            <div className="grid gap-3 lg:grid-cols-2">
              <FormField label="显示名称（登录页按钮）">
                <Input value={p.label} placeholder="如 公司统一登录 / Authentik" onChange={(value) => model.updateOAuthProv(idx, { label: value })} />
              </FormField>
              <FormField label="Client ID">
                <Input value={p.client_id} placeholder={p.client_id ? '' : '提供商控制台获取'} onChange={(value) => model.updateOAuthProv(idx, { client_id: value })} />
              </FormField>
            </div>
            <FormField label="Client Secret">
              <PasswordInput
                value={model.oauthSecrets[p.id] || ''}
                placeholder={p.has_secret ? '已配置，留空保持不变' : '提供商控制台获取'}
                autoComplete="new-password"
                onChange={(value) => model.updateOAuthSecret(p.id, value)}
              />
            </FormField>
            <div className="grid gap-3 lg:grid-cols-2">
              <FormField label="授权地址（Authorization URL）">
                <Input value={p.auth_url} placeholder="如 https://sso.example.com/realms/main/protocol/openid-connect/auth" onChange={(value) => model.updateOAuthProv(idx, { auth_url: value })} />
              </FormField>
              <FormField label="令牌地址（Token URL）">
                <Input value={p.token_url} placeholder="如 https://sso.example.com/.../protocol/openid-connect/token" onChange={(value) => model.updateOAuthProv(idx, { token_url: value })} />
              </FormField>
            </div>
            <div className="grid gap-3 lg:grid-cols-2">
              <FormField label="用户信息地址（UserInfo URL）">
                <Input value={p.user_info_url} placeholder="如 https://sso.example.com/.../protocol/openid-connect/userinfo" onChange={(value) => model.updateOAuthProv(idx, { user_info_url: value })} />
              </FormField>
              <FormField label="授权范围（Scope）">
                <Input value={p.scopes} placeholder="留空默认 openid profile email" onChange={(value) => model.updateOAuthProv(idx, { scopes: value })} />
              </FormField>
            </div>
            <FormField label="唯一 ID 字段 / 显示名字段">
              <div className="flex flex-wrap items-center gap-2">
                <Input value={p.sub_field} placeholder="sub（默认）" className="w-[220px]" onChange={(value) => model.updateOAuthProv(idx, { sub_field: value })} />
                <Input value={p.name_field} placeholder="preferred_username（默认）" className="w-[220px]" onChange={(value) => model.updateOAuthProv(idx, { name_field: value })} />
              </div>
            </FormField>
            <FormField label="回调地址（提供商控制台需填写此值）" help="反代后与面板对外地址不一致时，可在下方填写覆盖地址。">
              <div className="flex w-full flex-wrap gap-2">
                <Input value={model.oauthCallbackURL(p.id)} readOnly className="min-w-0 flex-1 font-mono" aria-label="回调地址" onChange={() => {}} />
                <Button size="sm" onClick={() => void model.copyText(model.oauthCallbackURL(p.id))}>复制</Button>
              </div>
            </FormField>
            <FormField label="回调地址覆盖（Base URL，可选）">
              <Input value={p.base_url} placeholder="留空使用面板对外地址，如 https://panel.example.com" onChange={(value) => model.updateOAuthProv(idx, { base_url: value })} />
            </FormField>
          </Panel>
        ))}

        <div className="flex flex-wrap items-center gap-2">
          <Button icon={Plus} disabled={model.oauthProvs.length >= 10} onClick={model.addOAuthProv}>添加提供商</Button>
        </div>

        <Panel dense title="我的第三方账号绑定" icon={User}>
          <p className="text-xs leading-6 text-muted">为当前登录账号绑定第三方身份：绑定后可在登录页直接用第三方账号登录本面板（绑定流程需在提供商处授权一次）。</p>
          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-center gap-2">
              {model.oauthBinds.map((b: any) => (
                <Button key={b.provider} type="text" size="sm" onClick={() => void model.oauthUnbindNow(b.provider)}>
                  解绑 {b.label}{b.username ? `（${b.username}）` : ''}
                </Button>
              ))}
              {!model.oauthBinds.length ? <span className="text-xs text-muted">当前账号尚未绑定任何第三方身份</span> : null}
            </div>
            <div className="text-xs text-muted">已绑定 {model.oauthBinds.length} 个第三方账号</div>
            <div className="flex flex-wrap items-center gap-2">
              {model.oauthEnabled.map((p) => (
                <Button
                  key={'link-' + p.id}
                  size="sm"
                  disabled={model.oauthBinds.some((b: any) => b.provider === p.id)}
                  onClick={() => model.oauthLinkNow(p.id)}
                >{model.oauthBinds.some((b: any) => b.provider === p.id) ? `${p.label} 已绑定` : `绑定 ${p.label}`}</Button>
              ))}
              {!model.oauthEnabled.length ? <span className="text-xs text-muted">暂无已启用的第三方登录</span> : null}
            </div>
          </div>
        </Panel>
      </Panel>

      <AppBindDialog open={model.bindDlg} onOpenChange={model.setBindDlg} />
    </div>
  )
}
