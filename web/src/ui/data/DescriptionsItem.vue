<script lang="ts">
import { defineComponent, type PropType } from 'vue'

/**
 * Declarative descriptions item. Renders nothing by itself — UiDescriptions
 * reads `label` and the default slot (the value) from the parsed slot vnodes.
 *
 * `key` is intentionally NOT declared as a prop (Vue reserves it and warns in
 * dev); UiDescriptions reads `vnode.key`.
 */
export default defineComponent({
  name: 'UiDescriptionsItem',
  inheritAttrs: false,
  props: {
    label: { type: String, default: '' }
  },
  setup: () => () => null
})
</script>
