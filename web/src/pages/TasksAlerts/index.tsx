import { usePage } from '../../app/page'
import { Segmented } from '../../components/kit'
import AlertsPage from '../Alerts'
import CronPage from '../Cron'

const tabs = [
  { label: '计划任务', value: 'cron' as const },
  { label: '告警策略', value: 'alerts' as const }
]

export default function TasksAlertsPage() {
  const { route, replaceQuery } = usePage()
  const tab = route.query.tab === 'alerts' ? 'alerts' : 'cron'

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <Segmented options={tabs} value={tab} onChange={(value) => void replaceQuery(value === 'cron' ? {} : { tab: value })} />
      {tab === 'cron' ? <CronPage /> : <AlertsPage />}
    </main>
  )
}
