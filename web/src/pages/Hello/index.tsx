import { Button } from '@heroui/react/button'
import { useLocale } from '@heroui/react/rac'
import { usePage } from '../../app/page'

export default function HelloPage() {
  const { route, navigate, replaceQuery } = usePage()
  const locale = useLocale()

  return (
    <main className="flex min-h-screen flex-col items-start gap-4 p-6">
      <h1 className="text-2xl font-semibold">React Hello</h1>
      <p>locale: {locale.locale}</p>
      <p>path: {route.path}</p>
      <pre className="rounded-md bg-surface-secondary p-3 text-sm">{JSON.stringify(route.query)}</pre>
      <div className="flex gap-2">
        <Button onPress={() => navigate('/login')}>去登录</Button>
        <Button variant="secondary" onPress={() => replaceQuery({ ...route.query, hello: 'world' })}>
          替换 query
        </Button>
      </div>
    </main>
  )
}
