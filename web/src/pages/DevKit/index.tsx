import './gallery.css'
import { Button } from '@heroui/react/button'
import { themeStore, toggleTheme } from '../../app/stores/theme'
import { useStore } from '../../app/stores/react'
import { Controls } from './Controls'
import { DataDisplay } from './DataDisplay'
import { Feedback } from './Feedback'
import { Overlays } from './Overlays'

export default function DevKitPage() {
  const theme = useStore(themeStore)

  return (
    <main className="min-h-screen bg-background p-6 text-foreground">
      <header className="mb-6 flex items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold">HeroUI Kit Gallery</h1>
          <p className="text-sm text-muted">开发环境组件与亮/暗主题验收页</p>
        </div>
        <Button variant="secondary" onPress={toggleTheme}>
          {theme.dark ? '切换亮色' : '切换暗色'}
        </Button>
      </header>
      <div className="grid gap-5 xl:grid-cols-2">
        <Controls />
        <Feedback />
        <Overlays />
        <DataDisplay />
      </div>
    </main>
  )
}
