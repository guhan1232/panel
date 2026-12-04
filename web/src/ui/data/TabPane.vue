<script lang="ts">
import { defineComponent, type PropType } from 'vue'

/**
 * Declarative tab pane descriptor. Renders nothing by itself — UiTabs reads the
 * props and the default slot from the parsed slot vnodes.
 *
 * `key` is intentionally NOT declared as a prop (Vue reserves it and warns in
 * dev); UiTabs reads `vnode.key`, and `name` is accepted as an alias.
 */
export default defineComponent({
  name: 'UiTabPane',
  inheritAttrs: false,
  props: {
    name: { type: [String, Number] as PropType<string | number>, default: undefined },
    tab: { type: String, default: '' },
    count: { type: [Number, String] as PropType<number | string>, default: undefined },
    disabled: { type: Boolean, default: false }
  },
  setup: () => () => null
})
</script>
