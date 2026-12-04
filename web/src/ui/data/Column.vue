<script lang="ts">
import { defineComponent, type PropType } from 'vue'

/**
 * Declarative column descriptor.
 *
 * It renders nothing by itself: UiTable reads the props and the scoped default
 * slot straight from the parsed slot vnodes, so page templates stay declarative:
 *
 *   <UiTable :data="rows">
 *     <UiColumn label="名称" prop="name" min-width="160" />
 *     <UiColumn label="操作" align="right">
 *       <template #default="{ row }"><button class="ui-btn">编辑</button></template>
 *     </UiColumn>
 *   </UiTable>
 *
 * `key` is intentionally NOT declared as a prop — Vue reserves it and warns in
 * dev when a component declares it. UiTable reads `vnode.key` instead, so
 * `<UiColumn key="...">` keeps working exactly as before.
 */
export default defineComponent({
  name: 'UiColumn',
  inheritAttrs: false,
  props: {
    label: { type: String, default: '' },
    prop: { type: String, default: '' },
    dataIndex: { type: String, default: '' },
    width: { type: [Number, String] as PropType<number | string>, default: undefined },
    minWidth: { type: [Number, String] as PropType<number | string>, default: undefined },
    align: { type: String as PropType<'left' | 'right' | 'center'>, default: undefined },
    fixed: { type: String as PropType<'left' | 'right'>, default: undefined },
    type: { type: String as PropType<'selection'>, default: undefined },
    showOverflowTooltip: { type: Boolean, default: false }
  },
  setup: () => () => null
})
</script>
