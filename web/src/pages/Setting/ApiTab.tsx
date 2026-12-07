import { Copy, GitBranch, Lock, Plug, RefreshCw } from 'lucide-react'
import {
  Alert, Button, CodeBlock, Descriptions, FormField, Input, PageHeader, Panel,
  Segmented, StatusPill
} from '../../components/kit'
import { permModeOptions, scopeOptions, type SettingModel } from './useSettingModel'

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

export default function ApiTab({ model }: { model: SettingModel }) {
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="API 与 MCP"
        description="面向外部脚本与 AI 客户端的机器接入，两个 Token 相互独立、密钥与权限各自配置。"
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
    </div>
  )
}