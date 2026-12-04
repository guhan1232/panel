<script lang="ts">
import { defineComponent, type PropType } from 'vue'

/**
 * Declarative collapse panel descriptor. Renders nothing by itself — UiCollapse
 * reads the props and the default slot from the parsed slot vnodes.
 *
 * `key` is intentionally NOT declared as a prop (Vue reserves it and warns in
 * dev); UiCollapse reads `vnode.key`, and `name` is accepted as an alias.
 */
export default defineComponent({
  name: 'UiCollapsePanel',
  inheritAttrs: false,
  props: {
    name: { type: [String, Number] as PropType<string | number>, default: undefined },
    title: { type: String, default: '' },
    disabled: { type: Boolean, default: false }
  },
  setup: () => () => null
})
</script>
