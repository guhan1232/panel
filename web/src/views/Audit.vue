<template>
  <div class="wm-page">
    <WmSectionCard
      title="审计日志"
      description="全局写操作与登录事件留痕，可按方法、路径与用户筛选"
      flush
      :icon="DocumentFill"
      :palette="C.indigo"
    >
      <template #actions>
        <a-button size="small" @click="reload"><Reload />&nbsp;刷新</a-button>
        <a-button v-if="auth.role === 'admin'" size="small" @click="exportCSV"><Download />&nbsp;导出 CSV</a-button>
      </template>

      <WmToolbar>
        <a-select v-model:value="filters.method" size="small" style="width: 118px" placeholder="全部方法" allow-clear>
          <a-select-option value="GET">GET</a-select-option>
          <a-select-option value="POST">POST</a-select-option>
          <a-select-option value="PUT">PUT</a-select-option>
          <a-select-option value="DELETE">DELETE</a-select-option>
        </a-select>
        <a-input v-model:value="filters.q" size="small" style="width: 200px" allow-clear placeholder="路径关键字，如 /api/apps" @press-enter="search" />
        <a-input v-model:value="filters.username" size="small" style="width: 130px" allow-clear placeholder="用户名" @press-enter="search" />
        <a-button size="small" type="primary" @click="search"><Search />&nbsp;查询</a-button>
        <a-button size="small" @click="reset">重置</a-button>
        <template #end><span class="wm-row-stats">共 {{ total }} 条记录</span></template>
      </WmToolbar>

      <WmTable :data="items" :loading="loading" size="small" empty-title="暂无审计记录" empty-description="执行写操作或登录后会在全部保留期内留痕">
        <WmColumn prop="time" label="时间" width="160">
          <template #default="{ row }"><span class="wm-mono">{{ row.time || row.created_at || '-' }}</span></template>
        </WmColumn>
        <WmColumn label="用户" width="130">
          <template #default="{ row }">
            <div class="wm-truncate" style="font-weight: 550">{{ row.username || '-' }}</div>
            <WmStatusPill v-if="row.role" :label="roleLabel(row.role)" :dot="false" />
          </template>
        </WmColumn>
        <WmColumn prop="action" label="动作" min-width="150" ellipsis />
        <WmColumn label="方法 / 路径" min-width="230">
          <template #default="{ row }">
            <WmStatusPill :label="row.method" :tone="METHOD_TONE[row.method] || 'neutral'" :dot="false" mono />
            <div class="wm-mono wm-truncate" style="margin-top: 2px" :title="row.path">{{ row.path }}</div>
          </template>
        </WmColumn>
        <WmColumn label="来源 IP" width="180">
          <template #default="{ row }">
            <span class="wm-mono">{{ row.ip || '-' }}</span>
            <div v-if="ipLocText(row)" class="wm-text-muted wm-truncate" style="font-size: 12px; line-height: 1.4" :title="ipISPText(row)">{{ ipLocText(row) }}</div>
          </template>
        </WmColumn>
        <WmColumn label="状态" width="84">
          <template #default="{ row }">
            <WmStatusPill :label="String(row.status || '-')" :tone="(row.status || 0) >= 400 ? 'danger' : 'success'" :dot="false" mono />
          </template>
        </WmColumn>
        <WmColumn label="耗时" width="84">
          <template #default="{ row }"><span class="wm-mono">{{ fmtCost(row.cost_ms) }}</span></template>
        </WmColumn>
        <WmColumn label="详情" width="72">
          <template #default="{ row }">
            <a-popover v-if="row.body" trigger="click" placement="left">
              <template #content>
                <pre style="max-width: 520px; max-height: 300px; overflow: auto; margin: 0; font-size: 12px; white-space: pre-wrap; word-break: break-all">{{ row.body }}</pre>
              </template>
              <a-button size="small" aria-label="查看请求体"><View /></a-button>
            </a-popover>
            <span v-else class="wm-text-muted">-</span>
          </template>
        </WmColumn>
      </WmTable>

      <div class="wm-pagination-pad" style="display: flex; justify-content: flex-end">
        <a-pagination
          v-model:current="page"
          v-model:page-size="size"
          size="small"
          :total="total"
          :page-size-options="['20', '50', '100']"
          show-size-changer
          show-less-items
          @change="load"
          @showSizeChange="onSizeChange"
        />
      </div>
    </WmSectionCard>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { DocumentFill, Reload, Download, Search, View } from '../antd-compat'
import api from '../api'
import { useAuth } from '../stores/auth'
import { fmtCost, ipISPText, ipLocText } from '../utils'

const auth = useAuth()

const C = {
  indigo: { color: 'var(--wm-p-indigo)', soft: 'var(--wm-p-indigo-soft)' }
}

const METHOD_TONE: Record<string, 'success' | 'info' | 'warning' | 'danger' | 'neutral'> = {
  GET: 'neutral',
  POST: 'info',
  PUT: 'warning',
  DELETE: 'danger'
}

const ROLE_LABEL: Record<string, string> = { admin: '管理员', operator: '操作员', viewer: '只读' }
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

function onSizeChange(_cur: number, ps: number) {
  size.value = ps
  page.value = 1
  load()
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
