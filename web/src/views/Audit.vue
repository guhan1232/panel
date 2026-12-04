<template>
  <div class="ui-page">
    <header class="ui-page__head">
      <div>
        <h1 class="ui-page__title">审计日志</h1>
        <p class="ui-page__desc">全局写操作与登录事件留痕，可按方法、路径与用户筛选</p>
      </div>
      <div class="ui-page__actions">
        <UiButton size="sm" :icon="Reload" @click="reload">刷新</UiButton>
        <UiButton v-if="auth.role === 'admin'" size="sm" :icon="Download" @click="exportCSV">导出 CSV</UiButton>
      </div>
    </header>

    <UiPanel dense>
      <UiToolbar>
        <UiSelect
          v-model="filters.method"
          size="sm"
          style="width: 124px"
          placeholder="全部方法"
          clearable
          :options="METHOD_OPTIONS"
        />
        <UiInput
          v-model="filters.q"
          size="sm"
          style="width: 220px"
          clearable
          placeholder="路径关键字，如 /api/apps"
          @press-enter="search"
        />
        <UiInput
          v-model="filters.username"
          size="sm"
          style="width: 150px"
          clearable
          placeholder="用户名"
          @press-enter="search"
        />
        <UiButton size="sm" type="primary" :icon="Search" @click="search">查询</UiButton>
        <UiButton size="sm" @click="reset">重置</UiButton>
        <template #note>共 {{ total }} 条记录</template>
      </UiToolbar>
    </UiPanel>

    <UiPanel flush>
      <UiTable
        :data="items"
        :loading="loading"
        empty-title="暂无审计记录"
        empty-description="执行写操作或登录后会在全部保留期内留痕"
      >
        <UiColumn prop="time" label="时间" :width="165">
          <template #default="{ row }">
            <span class="ui-mono">{{ row.time || row.created_at || '-' }}</span>
          </template>
        </UiColumn>
        <UiColumn label="用户" :width="140">
          <template #default="{ row }">
            <div class="ui-truncate" style="font-weight: 600">{{ row.username || '-' }}</div>
            <UiStatusPill
              v-if="row.role"
              :label="roleLabel(row.role)"
              :tone="ROLE_TONE[row.role] || 'neutral'"
              :dot="false"
            />
          </template>
        </UiColumn>
        <UiColumn prop="action" label="动作" :width="200" show-overflow-tooltip />
        <UiColumn label="方法 / 路径" :min-width="230">
          <template #default="{ row }">
            <UiStatusPill :label="row.method" :tone="METHOD_TONE[row.method] || 'neutral'" :dot="false" mono />
            <div class="ui-mono ui-truncate" style="margin-top: 2px" :title="row.path">{{ row.path }}</div>
          </template>
        </UiColumn>
        <UiColumn label="来源 IP" :width="190">
          <template #default="{ row }">
            <span class="ui-mono">{{ row.ip || '-' }}</span>
            <div
              v-if="ipLocText(row)"
              class="ui-muted ui-truncate"
              style="font-size: var(--ui-fs-12); line-height: 1.4"
              :title="ipISPText(row)"
            >
              {{ ipLocText(row) }}
            </div>
          </template>
        </UiColumn>
        <UiColumn label="状态" :width="90">
          <template #default="{ row }">
            <UiStatusPill
              :label="String(row.status || '-')"
              :tone="(row.status || 0) >= 400 ? 'danger' : 'ok'"
              :dot="false"
              mono
            />
          </template>
        </UiColumn>
        <UiColumn label="耗时" :width="90">
          <template #default="{ row }"><span class="ui-mono">{{ fmtCost(row.cost_ms) }}</span></template>
        </UiColumn>
        <UiColumn label="详情" :width="72" align="center">
          <template #default="{ row }">
            <UiPopover v-if="row.body" placement="left" title="请求体">
              <template #content>
                <pre class="ui-mono" style="max-width: 520px; max-height: 300px; overflow: auto; margin: 0; font-size: var(--ui-fs-12); line-height: 1.6; white-space: pre-wrap; word-break: break-all">{{ row.body }}</pre>
              </template>
              <UiButton size="sm" :icon="View" aria-label="查看请求体" />
            </UiPopover>
            <span v-else class="ui-muted">-</span>
          </template>
        </UiColumn>
      </UiTable>

      <template #footer>
        <UiPagination
          v-model:current="page"
          v-model:page-size="size"
          :total="total"
          :page-size-options="[20, 50, 100]"
          show-size-changer
          @change="load"
        />
      </template>
    </UiPanel>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { Reload, Download, Search, View } from '../ui/icons'
import api from '../api'
import { useAuth } from '../stores/auth'
import { fmtCost, ipISPText, ipLocText } from '../utils'

const auth = useAuth()

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

const METHOD_OPTIONS = [
  { label: 'GET', value: 'GET' },
  { label: 'POST', value: 'POST' },
  { label: 'PUT', value: 'PUT' },
  { label: 'DELETE', value: 'DELETE' }
]

const METHOD_TONE: Record<string, Tone> = {
  GET: 'neutral',
  POST: 'info',
  PUT: 'warn',
  DELETE: 'danger'
}

const ROLE_LABEL: Record<string, string> = { admin: '管理员', operator: '操作员', viewer: '只读' }
const ROLE_TONE: Record<string, Tone> = { admin: 'danger', operator: 'info', viewer: 'neutral' }
function roleLabel(r: string) { return ROLE_LABEL[r] || r }

const items = ref<any[]>([])
const total = ref(0)
const page = ref(1)
const size = ref(20)
const loading = ref(false)
const filters = reactive({ method: undefined as string | undefined, q: '', username: '' })

async function load() {
  loading.value = true
  try {
    const d: any = await api.get('/audit/list', {
      params: {
        page: page.value,
        size: size.value,
        method: filters.method || '',
        q: filters.q || '',
        username: filters.username || ''
      }
    })
    items.value = d.items || []
    total.value = Number(d.total) || 0
  } catch {
    items.value = []
    total.value = 0
  } finally {
    loading.value = false
  }
}

function search() {
  page.value = 1
  load()
}

function reset() {
  filters.method = undefined
  filters.q = ''
  filters.username = ''
  search()
}

function reload() {
  load()
}

async function exportCSV() {
  try {
    const blob: any = await api.get('/audit/export', { responseType: 'blob' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `audit-${new Date().toISOString().slice(0, 10)}.csv`
    a.click()
    URL.revokeObjectURL(url)
  } catch {
    /* 错误弹窗由 axios 拦截器统一处理 */
  }
}

onMounted(load)
</script>
