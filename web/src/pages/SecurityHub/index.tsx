import { usePage } from '../../app/page'
import { Segmented } from '../../components/kit'
import FirewallPage from '../Firewall'
import SecurityPage from '../Security'

const tabs = [
  { label: '防火墙', value: 'firewall' as const },
  { label: '安全盘点', value: 'scan' as const }
]

export default function SecurityHubPage() {
  const { route, replaceQuery } = usePage()
  const tab = route.query.tab === 'scan' ? 'scan' : 'firewall'

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <Segmented options={tabs} value={tab} onChange={(value) => void replaceQuery(value === 'firewall' ? {} : { tab: value })} />
      {tab === 'firewall' ? <FirewallPage /> : <SecurityPage />}
    </main>
  )
}
