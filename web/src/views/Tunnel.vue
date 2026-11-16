<template>
  <div class="wm-page tunnel-page">
    <WmSectionCard title="隧道穿透" description="接管 FRP 等内网穿透工具：全系统扫描识别、配置文件在线编辑（工具语法校验、失败自动回滚）与服务重启。">
      <template #actions>
        <a-button size="small" type="primary" ghost :loading="scanning" @click="scan"><ReloadOutlined spin />重新扫描</a-button>
      </template>
      <WmToolbar>
        <a-segmented v-model:value="sourceFilter" size="small" :options="sourceOptions" />
        <template #end>
          <a-button v-if="!installed('frps')" size="small" type="primary" @click="openInstall('frps')"><PlusOutlined />安装 FRP 服务端</a-button>
          <a-button v-if="!installed('frpc')" size="small" @click="openInstall('frpc')"><PlusOutlined />安装 FRP 客户端</a-button>
        </template>
        <template #note>共 {{ items.length }} 个实例 · 上次扫描 {{ scannedAtStr }}</template>
      </WmToolbar>

      <WmTable :data="filtered" v-loading="scanning" size="small" max-height="640" empty-title="未发现隧道穿透工具" empty-description="安装 FRP 或在服务器上部署后点击重新扫描。">
        <WmColumn label="工具" min-width="170">
          <template #default="{ row }">
            <b>{{ row.tool_name }}</b>
          </template>
        </WmColumn>
        <WmColumn prop="name" label="实例" min-width="200"><template #default="{ row }"><span class="wm-mono">{{ row.name }}</span></template></WmColumn>
        <WmColumn label="来源" width="120">
          <template #default="{ row }"><WmStatusPill :label="sourceLabel(row.source)" :tone="sourceTone(row.source)" :dot="false" outline /></template>
        </WmColumn>
        <WmColumn label="状态" width="150">
          <template #default="{ row }"><WmStatusPill :label="row.status || '未知'" :tone="statusTone(row.status)" /></template>
        </WmColumn>
        <WmColumn label="配置文件" min-width="220">
          <template #default="{ row }">
            <span v-if="row.config_files.length" class="wm-mono wm-truncate">{{ row.config_files.join('、') }}</span>
            <span v-else class="wm-text-muted">未找到</span>
          </template>
        </WmColumn>
        <WmColumn label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <a-button type="link" size="small" :disabled="!row.config_files.length" @click="openEdit(row, row.config_files[0])">编辑配置</a-button>
            <a-button v-if="row.config_files.length > 1" type="link" size="small" @click="showFiles(row)">全部文件</a-button>
            <a-button type="link" size="small" :disabled="!row.restart_kind" @click="restart(row)">重启</a-button>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <!-- 多文件选择 -->
    <a-modal v-model:open="filesDlg" title="配置文件" width="680px" :footer="null">
      <div v-if="filesRow">
        <p class="wm-text-muted" style="margin-top:0">{{ filesRow.tool_name }} · {{ filesRow.name }}</p>
        <div v-for="f in filesRow.config_files" :key="f" class="tunnel-file-row">
          <span class="wm-mono wm-truncate">{{ f }}</span>
          <a-button type="link" size="small" @click="openEdit(filesRow, f)">编辑</a-button>
        </div>
      </div>
    </a-modal>

    <!-- 配置编辑 -->
    <a-modal v-model:open="editDlg" :title="'编辑配置 - ' + (editRow?.tool_name || '')" width="860px">
      <p v-if="editFile" class="wm-mono" style="margin-top:0;font-size:12px;color:var(--wm-ink-2,#595959)">{{ editFile }}</p>
      <a-alert v-if="editRow?.read_only" type="warning" show-icon style="margin-bottom:12px"
        message="该工具配置仅查看" description="配置由工具自身管理（如 tailscale），修改不会生效。" />
      <a-alert v-else type="info" show-icon style="margin-bottom:12px"
        message="保存时自动用工具自带命令校验语法" description="校验失败会自动回滚，不会影响运行中的服务；勾选保存并重启可让配置立即生效。" />
      <a-textarea v-model:value="editContent" :rows="24" class="wm-mono" style="font-size:12px" :disabled="editRow?.read_only" />
      <div v-if="saveError" class="tunnel-save-error">{{ saveError }}</div>
      <template #footer>
        <a-checkbox v-model:checked="editRestart" style="float:left;margin-top:6px" :disabled="!editRow?.restart_kind">
          保存并重启{{ editRow?.restart_kind ? '' : '（该实例无法重启）' }}
        </a-checkbox>
        <a-button @click="editDlg = false">取消</a-button>
        <a-button type="primary" :loading="saving" :disabled="editRow?.read_only" @click="saveConf(false)">仅保存（校验）</a-button>
        <a-button type="primary" :loading="saving" :disabled="editRow?.read_only" @click="saveConf(true)">保存并重启</a-button>
      </template>
    </a-modal>

    <!-- 安装抽屉 -->
    <a-drawer v-model:open="instDlg" :title="`安装 ${instTpl?.name || ''}`" :width="620">
      <a-form layout="vertical">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">基本信息</div>
          <a-form-item label="实例名称"><a-input v-model:value="instName" placeholder="如 frp-server" /></a-form-item>
          <a-form-item v-if="instVersions.length" label="版本" style="margin-bottom:0">
            <a-select v-model:value="instVer" style="width:100%">
              <a-select-option v-for="v in instVersions" :key="v.version" :value="v.version">
                {{ v.version }}<template v-if="v.note">（{{ v.note }}）</template>
              </a-select-option>
            </a-select>
          </a-form-item>
        </div>
        <div class="wm-form-sec" v-if="instParamsTpl.length">
          <div class="wm-form-sec__title">参数</div>
          <a-form-item v-for="p in instParamsTpl" :key="p.key" :label="p.label">
            <a-input v-model:value="instParams[p.key]" :placeholder="p.def"
              :type="p.key.includes('token') || p.key.includes('pass') || p.key === 'password' ? 'password' : 'text'" />
          </a-form-item>
        </div>
        <div class="hint">安装完成后自动出现在实例列表（来源=面板），配置文件可直接编辑。</div>
      </a-form>
      <template #footer>
        <a-button @click="instDlg = false">取消</a-button>
        <a-button type="primary" :loading="deploying" @click="deploy">安装（下载发行包可能较慢）</a-button>
      </template>
    </a-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import api from '../api'
import { ElMessage } from '../antd-compat'
import { ReloadOutlined, PlusOutlined } from '@ant-design/icons-vue'

const items = ref<any[]>([])
const scanning = ref(false)
const scannedAt = ref(0)
const sourceFilter = ref('all')

const sourceOptions = computed(() => [
  { value: 'all', label: `全部 ${items.value.length}` },
  { value: 'panel', label: `面板 ${items.value.filter((i) => i.source === 'panel').length}` },
  { value: 'system', label: `系统 ${items.value.filter((i) => i.source === 'system').length}` },
  { value: 'docker', label: `Docker ${items.value.filter((i) => i.source === 'docker').length}` },
  { value: 'process', label: `进程 ${items.value.filter((i) => i.source === 'process').length}` }
])

const filtered = computed(() => (sourceFilter.value === 'all' ? items.value : items.value.filter((i) => i.source === sourceFilter.value)))

const scannedAtStr = computed(() => (scannedAt.value ? new Date(scannedAt.value * 1000).toLocaleTimeString() : '—'))

function sourceLabel(s: string) {
  return { panel: '面板', system: '系统', docker: 'Docker', process: '进程' }[s] || s
}
function sourceTone(s: string) {
  return { panel: 'success', system: 'processing', docker: 'info', process: 'warning' }[s] || 'neutral'
}
function statusTone(s: string) {
  if (!s) return 'muted'
  if (s.startsWith('active') || s.startsWith('running') || s.includes('已安装')) return 'success'
  if (s.startsWith('inactive') || s.startsWith('exited')) return 'muted'
  if (s.startsWith('failed')) return 'error'
  return 'warning'
}

async function scan() {
  scanning.value = true
  try {
    const d: any = await api.get('/apps/tunnel/scan')
    items.value = d.items || []
    scannedAt.value = d.scanned_at || 0
  } finally {
    scanning.value = false
  }
}

function installed(key: string) {
  return items.value.some((i) => i.tool === key && i.source === 'panel')
}

// ---- 配置编辑 ----

const editDlg = ref(false)
const editRow = ref<any>(null)
const editFile = ref('')
const editContent = ref('')
const editRestart = ref(true)
const saving = ref(false)
const saveError = ref('')

function openEdit(row: any, file: string) {
  editRow.value = row
  editFile.value = file
  editContent.value = ''
  saveError.value = ''
  editRestart.value = !!row.restart_kind
  editDlg.value = true
  api.get('/apps/tunnel/config', { params: { id: row.id, file } }).then((d: any) => {
    editContent.value = d.content
    if (d.read_only) editRow.value = { ...editRow.value, read_only: true }
  })
}

const filesDlg = ref(false)
const filesRow = ref<any>(null)
function showFiles(row: any) {
  filesRow.value = row
  filesDlg.value = true
}

async function saveConf(restart: boolean) {
  if (!editRow.value) return
  saving.value = true
  saveError.value = ''
  try {
    const d: any = await api.post('/apps/tunnel/config', {
      id: editRow.value.id,
      file: editFile.value,
      content: editContent.value,
      restart: restart && !!editRow.value.restart_kind
    }, { timeout: 120000 })
    ElMessage.success('配置已保存' + (d?.restart || ''))
    editDlg.value = false
    scan()
  } catch (e: any) {
    saveError.value = e?.msg || e?.message || '保存失败'
  } finally {
    saving.value = false
  }
}

async function restart(row: any) {
  saving.value = true
  try {
    await api.post('/apps/tunnel/restart', { id: row.id }, { timeout: 300000 })
    ElMessage.success('已重启')
    scan()
  } finally {
    saving.value = false
  }
}

// ---- 一键安装（复用软件商店安装链路）----

const instDlg = ref(false)
const instTpl = ref<any>(null)
const instName = ref('')
const instVer = ref('')
const instVersions = ref<any[]>([])
const instParams = ref<Record<string, string>>({})
const deploying = ref(false)

const TEMPLATES: Record<string, { key: string; name: string; params: any[] }> = {
  frps: {
    key: 'frps',
    name: 'FRP 服务端',
    params: [
      { key: 'port', label: '绑定端口', def: '7000' },
      { key: 'token', label: '认证 Token' }
    ]
  },
  frpc: {
    key: 'frpc',
    name: 'FRP 客户端',
    params: [
      { key: 'server_addr', label: '服务端地址（IP 或域名）' },
      { key: 'server_port', label: '服务端端口', def: '7000' },
      { key: 'token', label: '认证 Token' }
    ]
  }
}

async function openInstall(key: string) {
  const t = TEMPLATES[key]
  if (!t) return
  instTpl.value = { key: t.key, name: t.name, params: t.params }
  instName.value = key === 'frps' ? 'frps' : 'frpc'
  instVer.value = ''
  instVersions.value = []
  instParams.value = {}
  for (const p of t.params) instParams.value[p.key] = p.def || ''
  instDlg.value = true
  try {
    const d: any = await api.get('/apps/versions', { params: { key } })
    instVersions.value = d.versions || []
    if (d.default && !instVer.value) instVer.value = d.default
  } catch { /* 版本拉取失败时可安装默认版本 */ }
}

async function deploy() {
  if (!instName.value) {
    ElMessage.warning('请填写实例名称')
    return
  }
  deploying.value = true
  try {
    const d: any = await api.post('/apps', {
      app_key: instTpl.value.key,
      name: instName.value,
      version: instVer.value,
      params: { ...instParams.value }
    }, { timeout: 1900000 })
    ElMessage.success(d?.status || '安装完成')
    instDlg.value = false
    scan()
  } finally {
    deploying.value = false
  }
}

onMounted(scan)
</script>

<style scoped>
.tunnel-file-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px dashed var(--wm-line, #eee);
}
.tunnel-file-row:last-child {
  border-bottom: none;
}
.tunnel-save-error {
  margin-top: 10px;
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--wm-red-soft, #fff1f0);
  color: var(--wm-red, #cf1322);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
