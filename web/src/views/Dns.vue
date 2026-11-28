<template>
  <div class="wm-page">
    <a-tabs v-model:activeKey="tab" class="dns-tabs">
      <!-- 解析账户 -->
      <a-tab-pane key="accounts" tab="解析账户">
        <WmSectionCard title="云服务商解析账户" description="托管 DNS API 凭据（AES-GCM 加密落库），供手动解析与建站自动解析使用" flush>
          <template #actions>
            <span class="wm-text-muted wm-row-stats">{{ accounts.length }} 个账户</span>
          </template>
          <WmToolbar>
            <template #end>
              <a-button size="small" @click="openCdnCfg">CDN 配置</a-button>
              <a-button type="primary" size="small" @click="openAddAccount">添加账户</a-button>
              <a-button size="small" @click="loadAccounts">刷新</a-button>
            </template>
            <template #note>阿里云 / 腾讯云 DNSPod / 华为云 / 百度云 / 火山引擎 / 京东云 / Azure / AWS Route 53 / Cloudflare，均走官方 SDK。</template>
          </WmToolbar>
          <WmTable :data="accounts" v-loading="accLoading" empty-title="还没有解析账户" empty-description="添加一个云服务商账户后即可管理解析记录、建站自动解析。">
            <template #empty>
              <WmEmptyState compact title="还没有解析账户" description="添加阿里云、腾讯云、Cloudflare 等云服务商的 API 凭据，即可在面板内直接管理域名解析。">
                <template #action><a-button type="primary" @click="openAddAccount">添加账户</a-button></template>
              </WmEmptyState>
            </template>
            <WmColumn label="名称" min-width="160"><template #default="{ row }"><b>{{ row.name }}</b></template></WmColumn>
            <WmColumn label="服务商" min-width="180">
              <template #default="{ row }">
                <WmStatusPill :label="providerName(row.provider)" tone="info" :dot="false" />
              </template>
            </WmColumn>
            <WmColumn label="添加时间" width="170"><template #default="{ row }"><span class="wm-mono wm-text-muted">{{ fmtTime(row.created_at) }}</span></template></WmColumn>
            <WmColumn label="操作" width="200" fixed="right">
              <template #default="{ row }">
                <a-button type="link" size="small" :loading="testing === row.id" @click="testAccount(row)">测试</a-button>
                <a-button type="link" size="small" @click="openEditAccount(row)">编辑</a-button>
                <a-button type="link" size="small" danger @click="delAccount(row)">删除</a-button>
              </template>
            </WmColumn>
          </WmTable>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 解析记录 -->
      <a-tab-pane key="records" tab="解析记录">
        <WmSectionCard title="解析记录管理" description="按账户与主域名查看/新增/修改/删除解析记录" flush>
          <template #actions>
            <a-select v-model:value="recAccountId" style="width: 220px" placeholder="选择解析账户" size="small" @change="loadZones">
              <a-select-option v-for="a in accounts" :key="a.id" :value="a.id">{{ a.name }}（{{ providerName(a.provider) }}）</a-select-option>
            </a-select>
            <a-select v-model:value="recZone" style="width: 220px" placeholder="选择主域名" size="small" :disabled="!recAccountId" :loading="zoneLoading" @change="loadRecords">
              <a-select-option v-for="z in zones" :key="z.id" :value="z.name">{{ z.name }}</a-select-option>
            </a-select>
          </template>
          <WmToolbar>
            <template #end>
              <a-button type="primary" size="small" :disabled="!recAccountId || !recZone" @click="openAddRecord">添加记录</a-button>
              <a-button size="small" :disabled="!recAccountId || !recZone" @click="loadRecords">刷新</a-button>
            </template>
            <template #note>支持 A / AAAA / CNAME / TXT / MX / NS；服务商侧需已添加主域名。</template>
          </WmToolbar>
          <WmTable :data="records" v-loading="recLoading" empty-title="暂无解析记录" empty-description="选择账户与主域名后查看记录，或直接添加。">
            <WmColumn label="主机记录" min-width="200">
              <template #default="{ row }">
                <b class="wm-mono">{{ row.name }}</b>
              </template>
            </WmColumn>
            <WmColumn label="类型" width="90">
              <template #default="{ row }"><WmStatusPill :label="row.type" tone="info" :dot="false" mono /></template>
            </WmColumn>
            <WmColumn label="记录值" min-width="220"><template #default="{ row }"><span class="wm-mono">{{ row.value }}</span></template></WmColumn>
            <WmColumn label="TTL" width="90"><template #default="{ row }">{{ row.ttl }}</template></WmColumn>
            <WmColumn label="线路" width="100"><template #default="{ row }"><span class="wm-text-muted">{{ row.line || '默认' }}</span></template></WmColumn>
            <WmColumn label="操作" width="130" fixed="right">
              <template #default="{ row }">
                <a-button type="link" size="small" @click="openEditRecord(row)">编辑</a-button>
                <a-button type="link" size="small" danger @click="delRecord(row)">删除</a-button>
              </template>
            </WmColumn>
          </WmTable>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 解析日志 -->
      <a-tab-pane key="logs" tab="解析日志">
        <WmSectionCard title="解析操作日志" description="建站自动解析与手动操作留痕，失败自动记录原因" flush>
          <template #actions>
            <span class="wm-text-muted wm-row-stats">{{ logs.length }} 条记录</span>
          </template>
          <WmToolbar>
            <template #end>
              <a-button size="small" @click="loadLogs">刷新</a-button>
              <a-button size="small" danger :disabled="!logs.length" @click="clearLogs">清空日志</a-button>
            </template>
            <template #note>建站时开启「自动解析」后，绑定域名会自动写入 A 记录指向服务器公网 IP。</template>
          </WmToolbar>
          <WmTable :data="logs" v-loading="logLoading" empty-title="暂无解析日志" empty-description="建站自动解析与手动解析操作会记录在此。">
            <WmColumn label="时间" width="170"><template #default="{ row }"><span class="wm-mono wm-text-muted">{{ fmtTime(row.created_at) }}</span></template></WmColumn>
            <WmColumn label="来源" width="110">
              <template #default="{ row }"><WmStatusPill v-if="row.site" :label="row.site" tone="neutral" :dot="false" mono /><span v-else class="wm-text-muted">手动</span></template>
            </WmColumn>
            <WmColumn label="域名" min-width="200"><template #default="{ row }"><b class="wm-mono">{{ row.domain }}</b></template></WmColumn>
            <WmColumn label="类型" width="80"><template #default="{ row }">{{ row.record_type }}</template></WmColumn>
            <WmColumn label="记录值" min-width="160"><template #default="{ row }"><span class="wm-mono">{{ row.value }}</span></template></WmColumn>
            <WmColumn label="动作" width="90">
              <template #default="{ row }">
                <WmStatusPill :label="ACTION_NAME[row.action] || row.action" :tone="row.action === 'skip' ? 'neutral' : 'info'" :dot="false" />
              </template>
            </WmColumn>
            <WmColumn label="状态" width="100">
              <template #default="{ row }"><WmStatusPill :label="row.status === 'success' ? '成功' : '失败'" :tone="row.status === 'success' ? 'success' : 'danger'" /></template>
            </WmColumn>
            <WmColumn label="说明" min-width="180"><template #default="{ row }"><span class="wm-text-muted">{{ row.message }}</span></template></WmColumn>
          </WmTable>
        </WmSectionCard>
      </a-tab-pane>
    </a-tabs>

    <!-- 添加/编辑账户 -->
    <a-drawer v-model:open="accDlg" :title="accForm.id ? '编辑解析账户' : '添加解析账户'" :width="560">
      <a-form layout="vertical">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">服务商</div>
          <a-form-item label="DNS 服务商">
            <a-select v-model:value="accForm.provider" style="width: 100%" :disabled="!!accForm.id" @change="accForm.fields = {}">
              <a-select-option v-for="p in providers" :key="p.id" :value="p.id" :disabled="!p.supported">
                {{ p.name }}{{ p.supported ? '' : '（暂不支持）' }}
              </a-select-option>
            </a-select>
            <WmNotice v-if="curProvider && !curProvider.supported" tone="warning" class="wm-mt-2">{{ curProvider.doc }}</WmNotice>
            <div v-else-if="curProvider" class="hint">官方 SDK：{{ curProvider.sdk }}</div>
          </a-form-item>
          <a-form-item label="备注名"><a-input v-model:value="accForm.name" placeholder="如：阿里云主账号" /></a-form-item>
        </div>
        <div v-if="curProvider?.supported" class="wm-form-sec">
          <div class="wm-form-sec__title">API 凭据</div>
          <a-form-item v-for="f in curProvider.fields" :key="f.key" :label="f.label + (f.required ? '' : '（可选）')">
            <a-input-password v-if="f.secret" v-model:value="accForm.fields[f.key]" :placeholder="f.placeholder" />
            <a-input v-else v-model:value="accForm.fields[f.key]" :placeholder="f.placeholder" />
          </a-form-item>
          <WmNotice tone="neutral">凭据仅用于调用对应云厂商解析 API，AES-GCM 加密存储，不回传前端。</WmNotice>
        </div>
      </a-form>
      <template #footer>
        <a-button @click="accDlg = false">取消</a-button>
        <a-button type="primary" :loading="accSaving" :disabled="!curProvider?.supported" @click="saveAccount">保存</a-button>
      </template>
    </a-drawer>

    <!-- 添加/编辑记录 -->
    <a-modal v-model:open="recDlg" :title="recForm.id ? '编辑记录' : '添加记录'" width="520px">
      <a-form :label-col="{ style: { width: '90px' } }">
        <a-form-item label="主机记录">
          <a-input v-model:value="recForm.sub" class="wm-mono" placeholder="留空或 @ 表示根域名；如 www、api" />
          <div class="hint">完整记录名：<span class="wm-mono">{{ recFullName }}</span></div>
        </a-form-item>
        <a-form-item label="类型">
          <a-select v-model:value="recForm.type" style="width: 160px">
            <a-select-option v-for="t in REC_TYPES" :key="t" :value="t">{{ t }}</a-select-option>
          </a-select>
        </a-form-item>
        <a-form-item label="记录值"><a-input v-model:value="recForm.value" class="wm-mono" :placeholder="recValueHint" /></a-form-item>
        <a-form-item label="TTL"><a-input-number v-model:value="recForm.ttl" :min="60" :max="604800" style="width: 160px" /></a-form-item>
      </a-form>
      <template #footer>
        <a-button @click="recDlg = false">取消</a-button>
        <a-button type="primary" :loading="recSaving" @click="saveRecord">保存</a-button>
      </template>
    </a-modal>

    <!-- CDN 配置（恒枢云 SCDN） -->
    <a-modal v-model:open="cdnDlg" title="CDN 配置（恒枢云 SCDN）" width="620px" :footer="null">
      <a-descriptions :column="1" bordered size="small">
        <a-descriptions-item label="API 密钥">
          <WmStatusPill v-if="cdnStatus.configured && cdnStatus.valid" label="已配置 · 有效" tone="success" :dot="false" />
          <WmStatusPill v-else-if="cdnStatus.configured" label="已配置 · 已失效" tone="danger" :dot="false" />
          <WmStatusPill v-else label="未配置" tone="neutral" :dot="false" />
        </a-descriptions-item>
        <a-descriptions-item v-if="cdnStatus.username" label="绑定账号"><span class="wm-mono">{{ cdnStatus.username }}</span></a-descriptions-item>
        <a-descriptions-item v-if="cdnStatus.configured && !cdnStatus.valid" label="失效原因"><span class="wm-text-muted">{{ cdnStatus.error }}</span></a-descriptions-item>
        <a-descriptions-item v-if="cdnStatus.server_ip" label="服务器公网 IPv4"><span class="wm-mono">{{ cdnStatus.server_ip }}</span></a-descriptions-item>
      </a-descriptions>
      <a-form layout="vertical" class="wm-mt-4">
        <a-form-item label="API 密钥" style="margin-bottom: 0">
          <a-input-password v-model:value="cdnKeyForm.key" placeholder="恒枢云控制台 →「API 密钥」复制（64 位十六进制）" />
          <div class="hint">保存时即到恒枢云校验有效性；用于网站创建/编辑时一键接入 CDN 加速。完整状态另见「系统设置 → 接入与扩展」。</div>
        </a-form-item>
      </a-form>
      <div style="display: flex; gap: 8px; margin-top: 12px">
        <a-button type="primary" :loading="cdnKeySaving" @click="saveCdnKey">保存并验证</a-button>
        <a-button v-if="cdnStatus.configured" danger :loading="cdnKeySaving" @click="clearCdnKey">清除密钥</a-button>
      </div>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from '../antd-compat'
import api from '../api'

const tab = ref('accounts')
const ACTION_NAME: Record<string, string> = { create: '新建', update: '更新', skip: '已一致', delete: '删除' }
const REC_TYPES = ['A', 'AAAA', 'CNAME', 'TXT', 'MX', 'NS']

const fmtTime = (t?: string) => (t ? String(t).replace('T', ' ').slice(0, 19) : '')

// ---- CDN 配置（恒枢云 SCDN）：查看/保存/清理 API 密钥 ----
const cdnDlg = ref(false)
const cdnStatus = ref<any>({})
const cdnKeyForm = reactive({ key: '' })
const cdnKeySaving = ref(false)

function openCdnCfg() {
  cdnDlg.value = true
  loadCdnStatus()
}

async function loadCdnStatus() {
  try { cdnStatus.value = (await api.get('/cdn/status')) as any } catch { cdnStatus.value = {} }
}

async function saveCdnKey() {
  const key = cdnKeyForm.key.trim()
  if (!key) { ElMessage.warning('请填写 API 密钥'); return }
  cdnKeySaving.value = true
  try {
    await api.post('/cdn/key', { key })
    cdnKeyForm.key = ''
    ElMessage.success('API 密钥已保存并验证通过')
    loadCdnStatus()
  } finally { cdnKeySaving.value = false }
}

async function clearCdnKey() {
  try {
    await ElMessageBox.confirm('清除后网站将无法新接入 CDN（已开通的恒枢云站点不受影响），继续？', '清除 CDN 密钥', { type: 'warning' })
  } catch { return }
  cdnKeySaving.value = true
  try {
    await api.delete('/cdn/key')
    ElMessage.success('已清除 CDN API 密钥')
    loadCdnStatus()
  } finally { cdnKeySaving.value = false }
}

// ---- 服务商元数据 ----
const providers = ref<any[]>([])
const providerName = (id: string) => providers.value.find((p: any) => p.id === id)?.name || id

async function loadProviders() {
  try {
    providers.value = (await api.get('/dns/providers')) as any
  } catch {
    providers.value = []
  }
}

// ---- 账户 ----
const accounts = ref<any[]>([])
const accLoading = ref(false)
const testing = ref<number | null>(null)

async function loadAccounts() {
  accLoading.value = true
  try {
    accounts.value = (await api.get('/dns/accounts')) as any
  } finally {
    accLoading.value = false
  }
}

const accDlg = ref(false)
const accSaving = ref(false)
const accForm = reactive({ id: 0, name: '', provider: 'aliyun', fields: {} as Record<string, string> })
const curProvider = computed(() => providers.value.find((p: any) => p.id === accForm.provider))

function openAddAccount() {
  accForm.id = 0
  accForm.name = ''
  accForm.provider = 'aliyun'
  accForm.fields = {}
  accDlg.value = true
}

function openEditAccount(row: any) {
  accForm.id = row.id
  accForm.name = row.name
  accForm.provider = row.provider
  accForm.fields = {}
  accDlg.value = true
}

async function saveAccount() {
  if (!accForm.name.trim()) {
    ElMessage.warning('请填写备注名')
    return
  }
  accSaving.value = true
  try {
    if (accForm.id) {
      await api.put(`/dns/accounts/${accForm.id}`, { name: accForm.name, fields: accForm.fields })
      ElMessage.success('已保存（编辑时重新填写凭据将覆盖旧值）')
    } else {
      await api.post('/dns/accounts', { name: accForm.name, provider: accForm.provider, fields: accForm.fields })
      ElMessage.success('已添加账户')
    }
    accDlg.value = false
    loadAccounts()
  } finally {
    accSaving.value = false
  }
}

async function testAccount(row: any) {
  testing.value = row.id
  try {
    const d: any = await api.post(`/dns/accounts/${row.id}/test`, {}, { timeout: 60000 })
    ElMessage.success(`连接成功，账户内 ${d.count} 个主域名`)
    tab.value = 'records'
    recAccountId.value = row.id
    loadZones()
  } catch {
    // 错误已由 axios 拦截器提示
  } finally {
    testing.value = null
  }
}

async function delAccount(row: any) {
  try {
    await ElMessageBox.confirm(`确认删除账户「${row.name}」？（不影响云端已有解析记录）`, '删除账户', { type: 'warning' })
  } catch {
    return
  }
  await api.delete(`/dns/accounts/${row.id}`)
  loadAccounts()
}

// ---- 解析记录 ----
const recAccountId = ref<number | null>(null)
const recZone = ref('')
const zones = ref<any[]>([])
const zoneLoading = ref(false)
const records = ref<any[]>([])
const recLoading = ref(false)

async function loadZones() {
  recZone.value = ''
  records.value = []
  if (!recAccountId.value) return
  zoneLoading.value = true
  try {
    zones.value = (await api.get(`/dns/accounts/${recAccountId.value}/zones`, { timeout: 60000 })) as any
  } catch {
    zones.value = []
  } finally {
    zoneLoading.value = false
  }
}

async function loadRecords() {
  if (!recAccountId.value || !recZone.value) return
  recLoading.value = true
  try {
    records.value = (await api.get(`/dns/accounts/${recAccountId.value}/records`, { params: { zone: recZone.value }, timeout: 60000 })) as any
  } catch {
    records.value = []
  } finally {
    recLoading.value = false
  }
}

const recDlg = ref(false)
const recSaving = ref(false)
const recForm = reactive({ id: '', sub: '', type: 'A', value: '', ttl: 600 })
const recFullName = computed(() => {
  const sub = recForm.sub.trim().replace(/\.$/, '')
  if (!recZone.value) return '—'
  if (!sub || sub === '@') return recZone.value
  return sub + '.' + recZone.value
})
const recValueHint = computed(() => {
  switch (recForm.type) {
    case 'A': return '如 1.2.3.4'
    case 'AAAA': return '如 2001:db8::1'
    case 'CNAME': return '目标域名，如 example.com'
    case 'TXT': return '文本内容'
    case 'MX': return '邮件服务器域名'
    default: return '记录值'
  }
})

function openAddRecord() {
  recForm.id = ''
  recForm.sub = ''
  recForm.type = 'A'
  recForm.value = ''
  recForm.ttl = 600
  recDlg.value = true
}

function openEditRecord(row: any) {
  recForm.id = row.id
  recForm.sub = row.name === recZone.value ? '@' : row.name.replace(new RegExp('\\.' + recZone.value.replace(/\./g, '\\.') + '$'), '')
  recForm.type = row.type
  recForm.value = row.value
  recForm.ttl = row.ttl || 600
  recDlg.value = true
}

async function saveRecord() {
  if (!recForm.value.trim()) {
    ElMessage.warning('请填写记录值')
    return
  }
  recSaving.value = true
  try {
    const body = { zone: recZone.value, sub: recForm.sub, type: recForm.type, value: recForm.value, ttl: recForm.ttl }
    if (recForm.id) await api.put(`/dns/accounts/${recAccountId.value}/records/${encodeURIComponent(recForm.id)}`, body, { timeout: 60000 })
    else await api.post(`/dns/accounts/${recAccountId.value}/records`, body, { timeout: 60000 })
    ElMessage.success(recForm.id ? '已更新' : '已创建')
    recDlg.value = false
    loadRecords()
    loadLogs()
  } finally {
    recSaving.value = false
  }
}

async function delRecord(row: any) {
  try {
    await ElMessageBox.confirm(`确认删除记录 ${row.name}（${row.type} → ${row.value}）？`, '删除记录', { type: 'warning' })
  } catch {
    return
  }
  await api.delete(`/dns/accounts/${recAccountId.value}/records/${encodeURIComponent(row.id)}`, { params: { zone: recZone.value }, timeout: 60000 })
  loadRecords()
}

// ---- 日志 ----
const logs = ref<any[]>([])
const logLoading = ref(false)

async function loadLogs() {
  logLoading.value = true
  try {
    logs.value = (await api.get('/dns/logs')) as any
  } catch {
    logs.value = []
  } finally {
    logLoading.value = false
  }
}

async function clearLogs() {
  try {
    await ElMessageBox.confirm('确认清空全部解析日志？', '清空日志', { type: 'warning' })
  } catch {
    return
  }
  await api.delete('/dns/logs')
  loadLogs()
}

onMounted(() => {
  loadProviders()
  loadAccounts()
  loadLogs()
})
</script>

<style scoped>
.dns-tabs :deep(.ant-tabs-tab) { padding-top: 4px; }
.hint { color: var(--wm-ink-3); font-size: 12px; margin-top: 4px; }
</style>
