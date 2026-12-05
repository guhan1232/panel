import { createContext, useContext, type ReactNode } from 'react'

export type PageQuery = Record<string, string | string[]>

export interface PageRoute {
  path: string
  query: PageQuery
  params: Record<string, string>
}

export interface PageProps {
  route: PageRoute
  navigate: (to: string) => void | Promise<unknown>
  replaceQuery: (query: PageQuery) => void | Promise<unknown>
}

const PageContext = createContext<PageProps | null>(null)

export function PageProvider({ value, children }: { value: PageProps; children: ReactNode }) {
  return <PageContext.Provider value={value}>{children}</PageContext.Provider>
}

export function usePage(): PageProps {
  const value = useContext(PageContext)
  if (!value) throw new Error('usePage must be used inside PageProvider')
  return value
}
