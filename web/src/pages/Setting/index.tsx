import { Gauge, Rocket } from 'lucide-react'
import type { ReactNode } from 'react'
import { PageHeader, Panel, Segmented, StatusPill } from '../../components/kit'
import AppearanceTab from './AppearanceTab'
import AccountTab from './AccountTab'
import ApiTab from './ApiTab'
import IntegrationsTab from './IntegrationsTab'
import NetworkTab from './NetworkTab'
import OpsTab from './OpsTab'
import { SETTING_SECTIONS, TAB_OPTIONS, useSettingModel } from './useSettingModel'

/* 面板速览行（原顶部概览 4 张 StatCard 合并为紧凑列表，去掉与「系统运维」运行参数的重复展示） */
function QuickRow({ label, mono, children }: { label: string; mono?: boolean; children: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3 border-b border-separator py-1.5 text-xs last:border-b-0">
      <span className="shrink-0 text-muted">{label}</span>
      <span className={`min-w-0 truncate text-right font-medium [overflow-wrap:anywhere] ${mono ? 'font-mono' : ''}`}>{children}</span>
    </div>
  )
}

export default function SettingPage() {
  const model = useSettingModel()

  const body = (() => {
    switch (model.tab) {
      case 'appearance': return <AppearanceTab model={model} />
      case 'account': return <AccountTab model={model} />
      case 'api': return <ApiTab model={model} />
      case 'integrations': return <IntegrationsTab model={model} />
      case 'network': return <NetworkTab model={model} />
      case 'ops': return <OpsTab model={model} />
      default: return null
    }
  })()

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader title="系统设置" description="外观、账号安全、外部接入、网络证书与面板维护，集中在此配置。" />

      <div className="flex min-w-0 items-start gap-5">
        {/* 桌面：左侧 sticky 分组导航 + 面板速览（≤900px 时隐藏，改用内容区顶部 Segmented） */}
        <aside className="sticky top-0 hidden w-60 shrink-0 flex-col gap-3 min-[901px]:flex">
          <nav aria-label="设置分组" className="flex flex-col gap-1 rounded-2xl bg-surface p-2 shadow-[var(--card-shadow)]">
            {SETTING_SECTIONS.map((section) => {
              const Icon = section.icon
              const active = model.tab === section.key
              return (
                <button
                  key={section.key}
                  type="button"
                  aria-current={active ? 'true' : undefined}
                  onClick={() => model.onTab(section.key)}
                  className={`flex items-start gap-2.5 rounded-xl px-2.5 py-2 text-left transition-colors ${
                    active ? 'bg-accent-soft text-accent' : 'text-foreground/80 hover:bg-surface-tertiary hover:text-foreground'
                  }`}
                >
                  <Icon className={`mt-0.5 size-4 shrink-0 ${active ? 'text-accent' : 'text-muted'}`} />
                  <span className="min-w-0 flex-1">
                    <span className={`block truncate text-[13px] leading-5 ${active ? 'font-semibold' : 'font-medium'}`}>{section.label}</span>
                    <span className={`block truncate text-xs leading-4 ${active ? 'text-accent/75' : 'text-muted'}`}>{section.description}</span>
                  </span>
                  {section.key === 'api' && model.apiToken.enabled ? (
                    <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-success" aria-label="API 已启用" />
                  ) : null}
                  {section.key === 'ops' && model.upInfo.has_update ? (
                    <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-warning" aria-label="有新版本" />
                  ) : null}
                </button>
              )
            })}
          </nav>

          <Panel dense title="面板速览" icon={Gauge}>
            <div className="flex min-w-0 flex-col">
              <QuickRow label="当前账号">{model.auth.username || '未登录'}</QuickRow>
              <QuickRow label="传输安全">
                <StatusPill label={model.tls.tls ? 'HTTPS' : 'HTTP'} tone={model.tls.tls ? 'ok' : 'warn'} />
              </QuickRow>
              <QuickRow label="开放 API">
                <StatusPill label={model.apiToken.enabled ? '已启用' : '未启用'} tone={model.apiToken.enabled ? 'ok' : 'neutral'} />
              </QuickRow>
              <QuickRow label="面板版本" mono>
                {model.upInfo.has_update ? (
                  <button
                    type="button"
                    className="inline-flex items-center gap-1 font-semibold text-warning hover:underline"
                    onClick={() => model.onTab('ops')}
                  >
                    可升级 <Rocket className="size-3" />
                  </button>
                ) : (
                  <span>v{model.upInfo.current || '…'}</span>
                )}
              </QuickRow>
            </div>
          </Panel>
        </aside>

        {/* 内容区 */}
        <div className="flex min-w-0 flex-1 flex-col gap-4">
          <div className="min-[901px]:hidden">
            <Segmented options={TAB_OPTIONS} value={model.tab} onChange={model.onTab} block />
          </div>
          {body}
        </div>
      </div>
    </main>
  )
}
