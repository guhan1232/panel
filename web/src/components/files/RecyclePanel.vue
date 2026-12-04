<template>
  <UiModal
    :open="open"
    title="回收站"
    wide
    :show-footer="false"
    @update:open="(v: boolean) => emit('update:open', v)"
  >
    <div class="fx-bin">
      <div class="ui-row ui-row--between">
        <span class="ui-hint">共 {{ items.length }} 项 · 还原后回到删除前的原路径</span>
        <div class="ui-row ui-row--tight">
          <UiButton size="sm" :icon="Reload" :disabled="loading" @click="load">刷新</UiButton>
          <UiButton
            size="sm"
            type="danger-ghost"
            :icon="Delete"
            :disabled="!items.length || loading"
            @click="clearAll"
          >
            清空回收站
          </UiButton>
        </div>
      </div>

      <UiTable
        :data="items"
        row-key="id"
        :loading="loading"
        empty-title="回收站是空的"
        empty-description="在文件列表中删除的文件会先移到这里，可随时还原。"
      >
        <UiColumn label="名称" min-width="200">
          <template #default="{ row }">
            <div class="fx-bin__name">
              <FileIcon :name="row.name" :is-dir="row.is_dir" size="sm" />
              <span class="ui-truncate" :title="row.name">{{ row.name }}</span>
            </div>
          </template>
        </UiColumn>
        <UiColumn label="原路径" min-width="240">
          <template #default="{ row }">
            <span class="ui-mono ui-truncate fx-bin__path" :title="row.path || '未知原路径'">
              {{ row.path || '未知原路径（早期删除的条目）' }}
            </span>
          </template>
        </UiColumn>
        <UiColumn label="删除时间" width="160" align="right">
          <template #default="{ row }">
            <span class="ui-mono">{{ fmtTime(row.deleted_at) }}</span>
          </template>
        </UiColumn>
        <UiColumn label="大小" width="100" align="right">
          <template #default="{ row }">
            <span class="ui-mono">{{ row.is_dir ? '-' : fmtBytes(row.size) }}</span>
          </template>
        </UiColumn>
        <UiColumn label="操作" align="right">
          <template #default="{ row }">
            <div class="fx-bin__ops">
              <UiButton
                size="sm"
                :icon="HistoryOutlined"
                :disabled="!row.restorable || busy === row.id"
                :title="row.restorable ? '还原到原路径' : '缺少还原信息，无法还原'"
                @click="restore(row)"
              >
                还原
              </UiButton>
              <UiButton
                size="sm"
                type="danger-ghost"
                :icon="Delete"
                :disabled="busy === row.id"
                @click="purge(row)"
              >
                彻底删除
              </UiButton>
            </div>
          </template>
        </UiColumn>
      </UiTable>
    </div>
  </UiModal>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { Delete, HistoryOutlined, Reload } from '../../ui/icons'
import { confirmBox, toast } from '../../ui/feedback'
import api from '../../api'
import { fmtBytes, fmtTime } from '../../utils'
import FileIcon from './FileIcon.vue'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ (e: 'update:open', value: boolean): void; (e: 'changed'): void }>()

const items = ref<any[]>([])
const loading = ref(false)
const busy = ref('')

async function load() {
  loading.value = true
  try {
    const d: any = await api.get('/files/recycle')
    items.value = Array.isArray(d?.items) ? d.items : []
  } finally {
    loading.value = false
  }
}

async function restore(item: any) {
  busy.value = item.id
  try {
    const r: any = await api.post('/files/restore', { ids: [item.id] })
    const failed = Array.isArray(r?.failed) ? r.failed : []
    if (failed.length) toast.warning(failed[0].error || '还原失败')
    else toast.success('已还原 ' + item.name)
    await load()
    emit('changed')
  } finally {
    busy.value = ''
  }
}

async function purge(item: any) {
  try {
    await confirmBox({
      title: '彻底删除',
      content: `彻底删除「${item.name}」？此操作不可恢复。`,
      okText: '彻底删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  busy.value = item.id
  try {
    await api.post('/files/recycle-clear', { ids: [item.id] })
    toast.success('已彻底删除')
    await load()
  } finally {
    busy.value = ''
  }
}

async function clearAll() {
  try {
    await confirmBox({
      title: '清空回收站',
      content: `清空回收站中的 ${items.value.length} 项？此操作不可恢复。`,
      okText: '清空',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  loading.value = true
  try {
    await api.post('/files/recycle-clear', { all: true })
    toast.success('回收站已清空')
    await load()
  } finally {
    loading.value = false
  }
}

watch(
  () => props.open,
  open => {
    if (open) load()
  },
  { immediate: true }
)
</script>

<style scoped>
.fx-bin { display: flex; flex-direction: column; gap: var(--ui-s3); min-width: 0; }
.fx-bin__name { display: flex; align-items: center; gap: 8px; min-width: 0; }
.fx-bin__path {
  display: block;
  max-width: 100%;
  font-size: var(--ui-fs-12);
  color: var(--ui-ink-3);
}
.fx-bin__ops { display: inline-flex; align-items: center; justify-content: flex-end; gap: 6px; }
</style>
