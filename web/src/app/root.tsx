import type { ReactNode } from 'react'
import { BrowserRouter } from 'react-router'
import { AppProviders } from './providers'
import { ErrorBoundary } from './ErrorBoundary'
import { AppRoutes } from './router'

export function AppRoot({ children }: { children?: ReactNode }) {
  return (
    <ErrorBoundary>
      <AppProviders>
        <BrowserRouter>
          {children ?? <AppRoutes />}
        </BrowserRouter>
      </AppProviders>
    </ErrorBoundary>
  )
}
