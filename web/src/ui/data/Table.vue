<script lang="ts">
import { computed, defineComponent, h, type PropType, type VNode } from 'vue'
import UiColumn from './Column.vue'

type Align = 'left' | 'right' | 'center'

interface ParsedColumn {
  key: string
  label: string
  property: string
  align?: Align
  width?: string
  minWidth?: string
  fixed?: 'left' | 'right'
  ellipsis: boolean
  render: ((scope: { row: any; $index: number; column: { property: string } }) => any) | null
}

function toCss(v: any): string | undefined {
  if (v == null || v === '') return undefined
  return typeof v === 'number' ? `${v}px` : String(v)
}

function isColumnNode(n: any): boolean {
  const t = n?.type
  if (t === UiColumn) return true
  if (!t || typeof t !== 'object') return false
  if (t.name === 'UiColumn' || t.__name === 'UiColumn') return true
  const p = n.props || {}
  return (
    p.label !== undefined ||
    p.prop !== undefined ||
    p.dataIndex !== undefined ||
    p['data-index'] !== undefined ||
    p.type !== undefined ||
    p.width !== undefined ||
    p.minWidth !== undefined ||
    p['min-width'] !== undefined
  )
}

/** Flatten fragments / v-for arrays so conditional columns still register. */
function flatten(nodes: any, out: VNode[] = []): VNode[] {
  if (Array.isArray(nodes)) {
    for (const n of nodes) flatten(n, out)
    return out
  }
  if (!nodes || typeof nodes !== 'object') return out
  if (isColumnNode(nodes)) {
    out.push(nodes as VNode)
    return out
  }
  const kids = (nodes as VNode).children
  if (Array.isArray(kids)) flatten(kids, out)
  return out
}

function parseColumns(nodes: VNode[]): ParsedColumn[] {
  const out: ParsedColumn[] = []
  nodes.forEach((node, i) => {
    const p = (node.props || {}) as Record<string, any>
    if (p.type === 'selection') return
    const children = node.children as any
    const render =
      children && typeof children.default === 'function' ? children.default : null
    const property = String(p.prop ?? p.dataIndex ?? p['data-index'] ?? '')
    out.push({
      key: String(node.key ?? property ?? `col-${i}`),
      label: String(p.label ?? p.title ?? ''),
      property,
      align: p.align as Align | undefined,
      width: toCss(p.width),
      minWidth: toCss(p.minWidth ?? p['min-width']),
      fixed: p.fixed === 'left' || p.fixed === 'right' ? p.fixed : undefined,
      ellipsis: p.showOverflowTooltip === '' ? true : !!p.showOverflowTooltip,
      render
    })
  })
  return out
}

function readPath(row: any, path: string): any {
  if (!row || !path) return undefined
  if (!path.includes('.')) return row[path]
  return path.split('.').reduce((acc: any, k: string) => (acc == null ? acc : acc[k]), row)
}

function cellText(v: any): string | number {
  if (v == null) return ''
  if (typeof v === 'string' || typeof v === 'number') return v
  return String(v)
}

export default defineComponent({
  name: 'UiTable',
  props: {
    data: { type: Array as PropType<any[]>, default: undefined },
    dataSource: { type: Array as PropType<any[]>, default: undefined },
    rowKey: {
      type: [String, Function] as PropType<string | ((row: any, index: number) => string | number)>,
      default: undefined
    },
    loading: { type: Boolean, default: false },
    emptyTitle: { type: String, default: '暂无数据' },
    emptyDescription: { type: String, default: '' },
    maxHeight: { type: [Number, String] as PropType<number | string>, default: undefined },
    size: { type: String as PropType<'sm' | 'md'>, default: 'sm' }
  },
  emits: ['rowClick'],
  setup(props, { slots, emit }) {
    const rows = computed<any[]>(() => {
      const d = props.data ?? props.dataSource
      return Array.isArray(d) ? d : []
    })

    function rowKeyOf(row: any, index: number): string | number {
      if (typeof props.rowKey === 'function') return props.rowKey(row, index)
      if (props.rowKey) return row?.[props.rowKey] ?? index
      return row?.id ?? row?.key ?? row?.path ?? index
    }

    function sticky(fixed: 'left' | 'right', background: string) {
      return { position: 'sticky', [fixed]: '0', zIndex: '1', background }
    }

    return () => {
      const cols = parseColumns(flatten(slots.default?.()))
      const list = rows.value
      const md = props.size === 'md'
      const pad = md ? { padding: '11px var(--ui-s4)' } : {}

      const head = h('thead', null, [
        h(
          'tr',
          null,
          cols.map((col) =>
            h(
              'th',
              {
                key: col.key,
                scope: 'col',
                class: { 'is-num': col.align === 'right' },
                style: {
                  ...pad,
                  ...(col.width ? { width: col.width } : null),
                  ...(col.minWidth ? { minWidth: col.minWidth } : null),
                  ...(col.align === 'center' ? { textAlign: 'center' } : null),
                  ...(col.fixed ? sticky(col.fixed, 'var(--ui-raised)') : null)
                }
              },
              col.label
            )
          )
        )
      ])

      const body = h(
        'tbody',
        null,
        list.map((row, index) =>
          h(
            'tr',
            { key: rowKeyOf(row, index), onClick: () => emit('rowClick', row) },
            cols.map((col) => {
              const raw = col.render ? null : readPath(row, col.property)
              const classes: Record<string, boolean> = {}
              if (col.align === 'right') classes['is-num'] = true
              if (col.align === 'right' && !col.property) classes['is-actions'] = true
              const style: Record<string, string> = { ...pad }
              if (col.align === 'center') style.textAlign = 'center'
              if (col.fixed) Object.assign(style, sticky(col.fixed, 'var(--ui-panel)'))
              if (col.ellipsis && col.width) {
                style.whiteSpace = 'nowrap'
                style.overflow = 'hidden'
                style.textOverflow = 'ellipsis'
                style.maxWidth = col.width
              }
              return h(
                'td',
                {
                  key: col.key,
                  class: classes,
                  style,
                  title:
                    col.ellipsis && !col.render && typeof raw === 'string' && raw
                      ? raw
                      : undefined
                },
                col.render
                  ? col.render({ row, $index: index, column: { property: col.property } })
                  : cellText(raw)
              )
            })
          )
        )
      )

      const empty =
        list.length === 0
          ? h('div', { class: 'ui-table__empty' }, [
              slots.empty
                ? slots.empty()
                : [
                    h(
                      'div',
                      { style: { fontWeight: '500', color: 'var(--ui-ink-2)' } },
                      props.emptyTitle
                    ),
                    props.emptyDescription
                      ? h(
                          'div',
                          {
                            style: {
                              marginTop: '2px',
                              fontSize: 'var(--ui-fs-12)',
                              color: 'var(--ui-ink-4)'
                            }
                          },
                          props.emptyDescription
                        )
                      : null
                  ]
            ])
          : null

      const maxHeight = toCss(props.maxHeight)
      return h(
        'div',
        {
          class: ['ui-table-wrap', { 'ui-table__loading': props.loading }],
          style: maxHeight ? { maxHeight, overflow: 'auto' } : undefined,
          'aria-busy': props.loading ? 'true' : undefined
        },
        [
          h(
            'table',
            { class: ['ui-table', { 'ui-table--md': md }], style: md ? { fontSize: 'var(--ui-fs-14)' } : undefined },
            [head, body]
          ),
          empty
        ]
      )
    }
  }
})
</script>
