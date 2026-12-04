<template>
  <a-modal
    :open="open"
    title="回收站"
    width="880px"
    :footer="null"
    destroy-on-close
    @update:open="(v: boolean) => emit('update:open', v)"
  >
    <div class="fx-bin">
      <div class="fx-bin__bar">
        <span class="fx-bin__count">共 {{ items.length }} 项 · 还原后回到删除前的原路径</span>
        <div class="fx-bin__actions">
          <button type="button" class="fx-btn" :disabled="loading" @click="load">
            <ReloadOutlined /> 刷新
          </button>
          <button type="button" class="fx-btn fx-btn--danger" :disabled="!items.length" @click="clearAll">
            <ClearOutlined /> 清空回收站
          </button>
        </div>
      </div>

      <div v-if="loading" class="fx-bin__empty">正在读取回收站…</div>
      <div v-else-if="!items.length" class="fx-bin__empty">
        <RestOutlined class="fx-bin__empty-ico" />
        <p>回收站是空的</p>
        <span>在文件列表中删除的文件会先移到这里，可随时还原。</span>
      </div>
      <div v-else class="fx-bin__list">
        <div v-for="item in items" :key="item.id" class="fx-bin__row">
          <FileIcon :name="item.name" :is-dir="item.is_dir" size="md" />
          <div class="fx-bin__meta">
            <b :title="item.name">{{ item.name }}</b>
            <span :title="item.path || '未知原路径'">{{ item.path || '未知原路径（早期删除的条目）' }}</span>
          </div>
          <span class="fx-bin__time wm-mono">{{ fmtTime(item.deleted_at) }}</span>
          <span class="fx-bin__size wm-mono">{{ item.is_dir ? '-' : fmtBytes(item.size) }}</span>
          <div class="fx-bin__ops">
            <button
              type="button"
              class="fx-btn fx-btn--ghost"
              :disabled="!item.restorable || busy === item.id"
              :title="item.restorable ? '还原到原路径' : '缺少还原信息，无法还原'"
              @click="restore(item)"
            >
              <RollbackOutlined /> 还原
            </button>
            <button
              type="button"
              class="fx-btn fx-btn--ghost fx-btn--danger"
              :disabled="busy === item.id"
              @click="purge(item)"
            >
              <DeleteOutlined /> 彻底删除
            </button>
          </div>
        </div>
      </div>
    </div>
  </a-modal>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { ClearOutlined, DeleteOutlined, ReloadOutlined, RestOutlined, RollbackOutlined } from '@ant-design/icons-vue'
import api from '../../api'
import { ElMessage, ElMessageBox } from '../../antd-compat'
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
    if (failed.length) ElMessage.warning(failed[0].error || '还原失败')
    else ElMessage.success('已还原 ' + item.name)
    await load()
    emit('changed')
  } finally {
    busy.value = ''
  }
}

async function purge(item: any) {
  try {
    await ElMessageBox.confirm(`彻底删除「${item.name}」？此操作不可恢复。`, '彻底删除', { type: 'error' })
  } catch {
    return
  }
  busy.value = item.id
  try {
    await api.post('/files/recycle-clear', { ids: [item.id] })
    ElMessage.success('已彻底删除')
    await load()
  } finally {
    busy.value = ''
  }
}

async function clearAll() {
  try {
    await ElMessageBox.confirm(`清空回收站中的 ${items.value.length} 项？此操作不可恢复。`, '清空回收站', { type: 'error' })
  } catch {
    return
  }
  loading.value = true
  try {
    await api.post('/files/recycle-clear', { all: true })
    ElMessage.success('回收站已清空')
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
.fx-bin { display: flex; flex-direction: column; gap: 12px; }
.fx-bin__bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.fx-bin__count { font-size: 12px; color: var(--wm-ink-3); }
.fx-bin__actions { display: flex; align-items: center; gap: 8px; }
.fx-bin__empty {
  display: flex; flex-direction: column; align-items: center; gap: 4px;
  padding: 40px 16px; color: var(--wm-ink-3); font-size: 12px; text-align: center;
}
.fx-bin__empty p { margin: 0; font-size: 14px; color: var(--wm-ink); }
.fx-bin__empty-ico { font-size: 26px; margin-bottom: 6px; }
.fx-bin__list { border: 1px solid var(--wm-line); border-radius: var(--wm-r-md); overflow: hidden; }
.fx-bin__row {
  display: grid; grid-template-columns: 22px minmax(0, 1fr) 150px 90px auto;
  align-items: center; gap: 12px; padding: 9px 12px;
  border-bottom: 1px solid var(--wm-line); background: var(--wm-surface);
}
.fx-bin__row:last-child { border-bottom: 0; }
.fx-bin__row:hover { background: var(--wm-surface-2); }
.fx-bin__meta { min-width: 0; display: flex; flex-direction: column; gap: 1px; }
.fx-bin__meta b { font-size: 13px; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-bin__meta span { font-size: 11px; color: var(--wm-ink-3); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fx-bin__time, .fx-bin__size { font-size: 12px; color: var(--wm-ink-2); white-space: nowrap; }
.fx-bin__size { text-align: right; }
.fx-bin__ops { display: flex; align-items: center; gap: 6px; justify-content: flex-end; }
@media (max-width: 780px) {
  .fx-bin__row { grid-template-columns: 22px minmax(0, 1fr); }
  .fx-bin__time, .fx-bin__size { display: none; }
  .fx-bin__ops { grid-column: 2; justify-content: flex-start; }
}
</style>
