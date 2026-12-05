import type { ReactNode } from 'react'
import { Table } from '@heroui/react/table'
import { EmptyState } from './EmptyState'
import { LoadingMask } from './LoadingMask'

export interface DataTableColumn<T> {
  key: string
  header: ReactNode
  cell?: (row: T) => ReactNode
  width?: string | number
  align?: 'start' | 'center' | 'end'
  isRowHeader?: boolean
}

export interface DataTableProps<T> {
  columns: DataTableColumn<T>[]
  rows: T[]
  rowKey: (row: T, index: number) => string
  loading?: boolean
  emptyTitle?: string
  emptyDescription?: string
  ariaLabel?: string
}

export function DataTable<T>({ columns, rows, rowKey, loading, emptyTitle, emptyDescription, ariaLabel = 'Data table' }: DataTableProps<T>) {
  if (!loading && rows.length === 0) return <EmptyState title={emptyTitle} description={emptyDescription} />
  const rowHeaderKey = columns.find((column) => column.isRowHeader)?.key ?? columns[0]?.key
  return (
    <div className="relative overflow-hidden rounded-2xl bg-surface shadow-[var(--card-shadow)]">
      <Table>
        <Table.ScrollContainer>
          {/* HeroUI Table 根是纯 div；react-aria 的 useGrid 在 Table.Content（RAC Table）上校验可访问名 */}
          <Table.Content aria-label={ariaLabel}>
            <Table.Header>
              {columns.map((column) => (
                <Table.Column key={column.key} isRowHeader={column.isRowHeader ?? column.key === rowHeaderKey} style={{ width: column.width, textAlign: column.align }}>
                  {column.header}
                </Table.Column>
              ))}
            </Table.Header>
            <Table.Body>
              {rows.map((row, index) => (
                <Table.Row key={rowKey(row, index)}>
                  {columns.map((column) => <Table.Cell key={column.key}>{column.cell ? column.cell(row) : String((row as Record<string, unknown>)[column.key] ?? '')}</Table.Cell>)}
                </Table.Row>
              ))}
            </Table.Body>
          </Table.Content>
        </Table.ScrollContainer>
      </Table>
      <LoadingMask active={!!loading} />
    </div>
  )
}
