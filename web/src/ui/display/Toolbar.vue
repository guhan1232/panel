<template>
  <div class="ui-row ui-row--between">
    <div class="ui-row">
      <slot />
    </div>
    <div class="ui-row ui-row--end">
      <slot name="end" />
      <span v-if="$slots.note" class="ui-hint"><slot name="note" /></span>
    </div>
  </div>
</template>
