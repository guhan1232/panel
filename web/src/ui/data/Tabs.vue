<script lang="ts">
import { defineComponent, h, ref, type PropType, type VNode } from 'vue'
import UiTabPane from './TabPane.vue'

interface ParsedPane {
  rawKey: string | number
  tab: string
  count?: number | string
  disabled: boolean
  render: (() => any) | null
}

function isPaneNode(n: any): boolean {
  const t = n?.type
  if (t === UiTabPane) return true
  if (!t || typeof t !== 'object') return false
  if (t.name === 'UiTabPane' || t.__name === 'UiTabPane' || t.__name === 'TabPane') return true
  return (n.props || {}).tab !== undefined
}

/** Flatten fragments / v-for arrays so conditional panes still register. */
function flatten(nodes: any, out: VNode[] = []): VNode[] {
  if (Array.isArray(nodes)) {
    for (const n of nodes) flatten(n, out)
    return out
  }
  if (!nodes || typeof nodes !== 'object') return out
  if (isPaneNode(nodes)) {
    out.push(nodes as VNode)
    return out
  }
  const kids = (nodes as VNode).children
  if (Array.isArray(kids)) flatten(kids, out)
  return out
}

function parsePanes(nodes: VNode[]): ParsedPane[] {
  return nodes.map((node, i) => {
    const p = (node.props || {}) as Record<string, any>
    const children = node.children as any
    const raw = node.key ?? p.key ?? p.name
    return {
      rawKey: raw == null || raw === '' ? i : (raw as string | number),
      tab: String(p.tab ?? ''),
      count: p.count,
      disabled: p.disabled === '' ? true : !!p.disabled,
      render: children && typeof children.default === 'function' ? children.default : null
    }
  })
}

export default defineComponent({
  name: 'UiTabs',
  props: {
    activeKey: { type: [String, Number] as PropType<string | number>, default: undefined },
    tabPosition: { type: String as PropType<'top' | 'left'>, default: 'top' }
  },
  emits: ['update:activeKey', 'change'],
  setup(props, { slots, emit }) {
    const inner = ref<string | number | undefined>(undefined)

    return () => {
      const panes = parsePanes(flatten(slots.default?.()))
      const key = props.activeKey ?? inner.value
      let active = key == null ? undefined : panes.find((p) => String(p.rawKey) === String(key))
      if (!active) active = panes.find((p) => !p.disabled) ?? panes[0]

      function select(pane: ParsedPane) {
        if (pane.disabled || pane === active) return
        inner.value = pane.rawKey
        emit('update:activeKey', pane.rawKey)
        emit('change', pane.rawKey)
      }

      return h(
        'div',
        { class: ['ui-tabs', { 'ui-tabs--left': props.tabPosition === 'left' }] },
        [
          h(
            'div',
            { class: 'ui-tabs__nav', role: 'tablist' },
            panes.map((pane) =>
              h(
                'button',
                {
                  key: String(pane.rawKey),
                  type: 'button',
                  role: 'tab',
                  'aria-selected': pane === active ? 'true' : 'false',
                  class: ['ui-tab', { 'is-active': pane === active }],
                  disabled: pane.disabled,
                  onClick: () => select(pane)
                },
                [
                  h('span', { class: 'ui-tab__label' }, pane.tab),
                  pane.count == null || pane.count === ''
                    ? null
                    : h('span', { class: 'ui-tab__count' }, String(pane.count))
                ]
              )
            )
          ),
          h(
            'div',
            { class: 'ui-tabs__content', role: 'tabpanel' },
            active && active.render ? active.render() : []
          )
        ]
      )
    }
  }
})
</script>
