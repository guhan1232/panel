import { Plug, Rocket, Stamp, User } from 'lucide-react'
import { PageHeader, Segmented, StatCard } from '../../components/kit'
import AccountTab from './AccountTab'
import AccessTab from './AccessTab'
import NetworkTab from './NetworkTab'
import OpsTab from './OpsTab'
import { TAB_OPTIONS, useSettingModel } from './useSettingModel'

export default function SettingPage() {
  const model = useSettingModel()

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader title="系统设置" description="集中配置账号安全、外部接入、证书、反向代理与面板维护。" />

      {/* 顶部概览：账号 / 开放 API / 传输安全 / 版本 */}
      <div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-4">
        <StatCard
          title="当前账号"
          value={model.auth.username || '未登录'}
          hint={`${model.sessions.length} 个在线会话`}
          icon={User}
        />
        <StatCard
          title="开放 API"
          value={model.apiToken.enabled ? '已启用' : '未启用'}
          hint={model.apiToken.enabled ? (model.apiToken.readonly ? '只读权限' : '按 Token 控制') : '可在「接入与扩展」生成 Token'}
          icon={Plug}
          tone={model.apiToken.enabled ? 'success' : 'default'}
        />
        <StatCard
          title="传输安全"
          value={model.tls.tls ? 'HTTPS' : 'HTTP'}
          hint={model.tls.has_ca ? '中间 CA 已保存' : '暂无托管 CA'}
          icon={Stamp}
          tone={model.tls.tls ? 'success' : 'warning'}
        />
        <StatCard
          title="面板版本"
          value={model.upInfo.has_update ? '可升级' : model.upInfo.current || '检查中'}
          hint={model.upInfo.has_update ? `最新 ${model.upInfo.remote || '—'}` : '升级通道已连接'}
          icon={Rocket}
          tone={model.upInfo.has_update ? 'warning' : 'success'}
        />
      </div>

      <Segmented options={TAB_OPTIONS} value={model.tab} onChange={model.onTab} />

      {model.tab === 'account' ? <AccountTab model={model} /> : null}
      {model.tab === 'access' ? <AccessTab model={model} /> : null}
      {model.tab === 'network' ? <NetworkTab model={model} /> : null}
      {model.tab === 'ops' ? <OpsTab model={model} /> : null}
    </main>
  )
}
