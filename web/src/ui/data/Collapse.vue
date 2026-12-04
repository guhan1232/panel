<script lang="ts">
import { defineComponent, h, ref, type PropType, type VNode } from 'vue'
import { RightOutlined } from '../icons'
import UiCollapsePanel from './CollapsePanel.vue'

type ActiveKey = string | number | Array<string | number>

interface ParsedPanel {
  rawKey: string | number
  title: string
  disabled: boolean
  render: (() => any) | null
}

function isPanelNode(n: any): boolean {
  const t = n?.type
  if (t === UiCollapsePanel) return true
  if (!t || typeof t !== 'object') return false
  if (
    t.name === 'UiCollapsePanel' ||
    t.__name === 'UiCollapsePanel' ||
    t.__name === 'CollapsePanel'
  ) {
    return true
  }
  return (n.props || {}).title !== undefined
}

/** Flatten fragments / v-for arrays so conditional panels still register. */
function flatten(nodes: any, out: VNode[] = []): VNode[] {
  if (Array.isArray(nodes)) {
    for (const n of nodes) flatten(n, out)
    return out
  }
  if (!nodes || typeof nodes !== 'object') return out
  if (isPanelNode(nodes)) {
    out.push(nodes as VNode)
    return out
  }
  const kids = (nodes as VNode).children
  if (Array.isArray(kids)) flatten(kids, out)
  return out
}

function parsePanels(nodes: VNode[]): ParsedPanel[] {
  return nodes.map((node, i) => {
    const p = (node.props || {}) as Record<string, any>
    const children = node.children as any
    const raw = node.key ?? p.key ?? p.name
    return {
      rawKey: raw == null || raw === '' ? i : (raw as string | number),
      title: String(p.title ?? ''),
      disabled: p.disabled === '' ? true : !!p.disabled,
      render: children && typeof children.default === 'function' ? children.default : null
    }
  })
}

export default defineComponent({
  name: 'UiCollapse',
  props: {
    activeKey: {
      type: [String, Number, Array] as PropType<ActiveKey>,
      default: undefined
    },
    accordion: { type: Boolean, default: false }
  },
  emits: ['update:activeKey', 'change'],
  setup(props, { slots, emit }) {
    const inner = ref<Array<string | number>>([])

    function activeList(): Array<string | number> {
      const v = props.activeKey ?? inner.value
      if (Array.isArray(v)) return v
      return v == null || v === '' ? [] : [v]
    }

    return () => {
      const panels = parsePanels(flatten(slots.default?.()))
      const open = activeList()

      function isOpen(key: string | number) {
        return open.some((k) => String(k) === String(key))
      }

      function toggle(panel: ParsedPanel) {
        if (panel.disabled) return
        let next: Array<string | number>
        if (props.accordion) {
          next = isOpen(panel.rawKey) ? [] : [panel.rawKey]
        } else {
          next = isOpen(panel.rawKey)
            ? open.filter((k) => String(k) !== String(panel.rawKey))
            : [...open, panel.rawKey]
        }
        inner.value = next
        const payload: ActiveKey = props.accordion ? next[0] ?? '' : next
        emit('update:activeKey', payload)
        emit('change', payload)
      }

      return h(
        'div',
        { class: 'ui-collapse' },
        panels.map((panel) => {
          const expanded = isOpen(panel.rawKey)
          return h('div', { key: String(panel.rawKey), class: 'ui-collapse__panel' }, [
            h(
              'button',
              {
                type: 'button',
                class: 'ui-collapse__head',
                'aria-expanded': expanded ? 'true' : 'false',
                disabled: panel.disabled,
                onClick: () => toggle(panel)
              },
              [
                h('span', null, panel.title),
                h(RightOutlined, {
                  style: {
                    display: 'inline-flex',
                    flex: '0 0 auto',
                    transform: expanded ? 'rotate(90deg)' : 'none',
                    transition: 'transform var(--ui-dur) var(--ui-ease)'
                  }
                })
              ]
            ),
            expanded
              ? h('div', { class: 'ui-collapse__body' }, panel.render ? panel.render() : [])
              : null
          ])
        })
      )
    }
  }
})
</script>
