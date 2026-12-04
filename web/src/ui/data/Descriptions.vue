<script lang="ts">
import { defineComponent, h, type PropType, type VNode } from 'vue'
import UiDescriptionsItem from './DescriptionsItem.vue'

interface DescItem {
  label: string
  value?: any
}

function isItemNode(n: any): boolean {
  const t = n?.type
  if (t === UiDescriptionsItem) return true
  if (!t || typeof t !== 'object') return false
  if (
    t.name === 'UiDescriptionsItem' ||
    t.__name === 'UiDescriptionsItem' ||
    t.__name === 'DescriptionsItem'
  ) {
    return true
  }
  return (n.props || {}).label !== undefined
}

/** Flatten fragments / v-for arrays so conditional items still register. */
function flatten(nodes: any, out: VNode[] = []): VNode[] {
  if (Array.isArray(nodes)) {
    for (const n of nodes) flatten(n, out)
    return out
  }
  if (!nodes || typeof nodes !== 'object') return out
  if (isItemNode(nodes)) {
    out.push(nodes as VNode)
    return out
  }
  const kids = (nodes as VNode).children
  if (Array.isArray(kids)) flatten(kids, out)
  return out
}

export default defineComponent({
  name: 'UiDescriptions',
  props: {
    items: { type: Array as PropType<DescItem[]>, default: undefined },
    /** Informational only — the layout is a fixed key/value grid. */
    column: { type: Number, default: 1 }
  },
  setup(props, { slots }) {
    return () => {
      const entries: Array<{ key: string; label: string; value: any }> = []

      ;(props.items || []).forEach((item, i) => {
        entries.push({
          key: `item-${i}`,
          label: item?.label ?? '',
          value: item?.value
        })
      })

      flatten(slots.default?.()).forEach((node, i) => {
        const p = (node.props || {}) as Record<string, any>
        const children = node.children as any
        const render = children && typeof children.default === 'function' ? children.default : null
        entries.push({
          key: String(node.key ?? `slot-${i}`),
          label: String(p.label ?? ''),
          value: render ? render() : undefined
        })
      })

      return h(
        'div',
        { class: 'ui-desc' },
        entries.flatMap((entry) => [
          h('div', { key: `${entry.key}-k`, class: 'ui-desc__k' }, entry.label),
          h('div', { key: `${entry.key}-v`, class: 'ui-desc__v' }, entry.value)
        ])
      )
    }
  }
})
</script>
