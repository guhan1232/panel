import type { ReactNode } from 'react'
import { I18nProvider } from '@heroui/react/rac'

export function AppProviders({ children }: { children: ReactNode }) {
  return <I18nProvider locale="zh-CN">{children}</I18nProvider>
}
