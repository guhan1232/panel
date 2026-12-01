<template>
  <div class="wm-page">
    <WmSectionCard title="证书列表" description="ACME 证书剩余 30 天内自动续期，到期前推送告警" flush>
      <template #actions>
        <span class="wm-text-muted wm-row-stats">{{ certs.length }} 张证书 · {{ expiringCount }} 张即将到期</span>
      </template>
      <WmToolbar>
        <template #end>
          <a-button size="small" @click="upDlg = true">上传证书</a-button>
          <a-button type="primary" size="small" @click="openIssue">申请证书</a-button>
          <a-button size="small" @click="load">刷新</a-button>
        </template>
        <template #note>签发使用 HTTP-01 校验，需 80 端口可达本服务器。</template>
      </WmToolbar>
      <WmTable :data="certs" v-loading="loading" empty-title="还没有托管证书" empty-description="上传已有证书，或通过 Let's Encrypt 自动签发。">
        <template #empty>
          <WmEmptyState compact title="还没有托管证书" description="上传已有证书，或通过 Let's Encrypt 自动签发；ACME 证书剩余 30 天内自动续期。">
            <template #action>
              <a-button type="primary" @click="openIssue">申请证书</a-button>
            </template>
          </WmEmptyState>
        </template>
        <WmColumn prop="domain" label="主域名" min-width="170"><template #default="{ row }"><b class="wm-mono">{{ row.domain }}</b></template></WmColumn>
        <WmColumn label="包含域名" min-width="250"><template #default="{ row }"><span class="wm-mono">{{ (row.domains || []).join(', ') }}</span></template></WmColumn>
        <WmColumn label="到期时间" width="130"><template #default="{ row }"><span class="wm-mono">{{ row.not_after?.slice(0, 10) }}</span></template></WmColumn>
        <WmColumn label="剩余" width="110">
          <template #default="{ row }">
            <WmStatusPill :label="`${row.days_left} 天`" :tone="row.days_left < 15 ? 'danger' : row.days_left < 30 ? 'warning' : 'success'" />
          </template>
        </WmColumn>
        <WmColumn label="来源" width="100">
          <template #default="{ row }"><WmStatusPill :label="sourceLabel(row.source)" :tone="row.source === 'upload' ? 'neutral' : 'info'" :dot="false" mono /></template>
        </WmColumn>
        <WmColumn label="操作" width="130" fixed="right">
          <template #default="{ row }">
            <a-button type="link" size="small" @click="openDeploy(row)">部署</a-button>
            <a-button type="link" size="small" danger @click="del(row)">删除</a-button>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <!-- 付费证书（XinSSL 商业 SSL）：账户配置 / 产品下单 / 验证 / 导入 -->
    <PaidCertPanel />

    <a-drawer v-model:open="issueDlg" title="申请免费证书（ACME）" :width="680">
      <a-form layout="vertical">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">基本信息</div>
          <a-form-item label="证书 CA">
            <a-select v-model:value="issue.ca" style="width: 100%" option-label-prop="label">
              <a-select-option v-for="ca in cas" :key="ca.id" :value="ca.id" :label="ca.name">{{ ca.name }}</a-select-option>
            </a-select>
            <div v-if="curCA && curCA.doc" class="hint">{{ curCA.doc }}</div>
          </a-form-item>
          <a-form-item label="域名 / IP"><a-input v-model:value="issue.domains" placeholder="example.com, www.example.com 或公网 IP（如 1.2.3.4）" /></a-form-item>
          <WmNotice v-if="isIPCert" tone="warning" class="wm-mt-2">
            检测到 IP 地址：IP 证书仅 Let's Encrypt 支持，强制使用 shortlived 短有效期（约 6 天，自动续期）；仅支持 HTTP-01（占用 80 端口）或 TLS-ALPN-01（占用 443 端口）验证，不支持 DNS 验证；签发期间对应端口必须可达且未被占用（如 nginx 正占用请临时停用）。
          </WmNotice>
          <a-form-item label="邮箱" style="margin-bottom: 0"><a-input v-model:value="issue.email" placeholder="用于 ACME 账户注册" /></a-form-item>
        </div>
        <div class="wm-form-sec" v-if="curCA && curCA.eab">
          <div class="wm-form-sec__title">EAB 外部账户绑定{{ curCA.eab === 'required' ? '（必填）' : '（可选）' }}</div>
          <a-form-item label="EAB KeyID">
            <a-input v-model:value="issue.eab_kid" class="wm-mono" :placeholder="curCA.eab === 'required' ? '必填' : '可选'" />
          </a-form-item>
          <a-form-item label="EAB HMAC Key" style="margin-bottom: 0">
            <a-input-password v-model:value="issue.eab_hmac" class="wm-mono" :placeholder="curCA.eab === 'required' ? '必填（base64url 字符串）' : '可选'" />
          </a-form-item>
        </div>
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">校验方式</div>
          <a-form-item label="挑战类型">
            <a-radio-group v-model:value="issue.challenge" option-type="button" button-style="solid">
              <a-radio-button value="http01">HTTP-01</a-radio-button>
              <a-radio-button value="tlsalpn01">TLS-ALPN-01</a-radio-button>
              <a-radio-button value="dns01" :disabled="isIPCert">DNS-01</a-radio-button>
            </a-radio-group>
            <div class="hint">
              HTTP-01 需 80 端口可达；TLS-ALPN-01 需 443 端口可达（临时占用）；泛域名（*.example.com）必须使用 DNS-01
            </div>
          </a-form-item>
          <template v-if="issue.challenge === 'dns01'">
            <a-form-item label="DNS 服务商">
              <a-select v-model:value="issue.dns_provider" style="width: 100%" show-search>
                <a-select-option v-for="sp in dnsProviders" :key="sp.id" :value="sp.id">{{ sp.name }}</a-select-option>
              </a-select>
            </a-form-item>
            <a-form-item v-for="f in curDnsFields" :key="f.key" :label="f.required ? f.label : (f.label.includes('可选') ? f.label : f.label + '（可选）')">
              <a-textarea v-if="f.textarea" v-model:value="issue.dns_fields[f.key]" :rows="4" class="wm-mono" :placeholder="f.placeholder" />
              <a-input-password v-else-if="f.secret" v-model:value="issue.dns_fields[f.key]" :placeholder="f.placeholder" />
              <a-input v-else v-model:value="issue.dns_fields[f.key]" :placeholder="f.placeholder" />
            </a-form-item>
          </template>
          <a-form-item label="测试环境" style="margin-bottom: 0">
            <div><a-switch v-model:checked="issue.staging" :disabled="!curCA || !curCA.has_staging" /></div>
            <div class="hint">{{ curCA && curCA.has_staging ? 'staging 速率限制宽松，验证流程可用后再切正式' : '该 CA 无公开测试环境' }}</div>
          </a-form-item>
        </div>
      </a-form>
      <template #footer>
        <a-button @click="issueDlg = false">取消</a-button>
        <a-button type="primary" :loading="issuing" @click="doIssue">开始签发（最长 3 分钟）</a-button>
      </template>
    </a-drawer>

    <a-modal v-model:open="deployDlg" :title="`部署 ${deployRow?.domain || ''} 到网站`" width="520px">
      <a-form :label-col="{ style: { width: '110px' } }">
        <a-form-item label="目标网站">
          <a-select v-model:value="deploySite" style="width: 100%">
            <a-select-option v-for="st in sites" :key="st.id" :value="st.id">{{ st.name }}（{{ st.domains }}）</a-select-option>
          </a-select>
          <span class="hint">部署后站点将启用 HTTPS 并强制跳转；证书域名需与站点域名匹配。</span>
        </a-form-item>
      </a-form>
      <template #footer>
        <a-button @click="deployDlg = false">取消</a-button>
        <a-button type="primary" :loading="deploying" @click="doDeploy">部署并启用 HTTPS</a-button>
      </template>
    </a-modal>

    <a-modal v-model:open="upDlg" title="上传证书" width="680px">
      <WmNotice tone="neutral" class="wm-mb-4">上传后将校验证书与私钥是否配对；fullchain 与私钥需同时提供。</WmNotice>
      <a-form :label-col="{ style: { width: '90px' } }">
        <a-form-item label="证书 PEM"><a-textarea v-model:value="up.cert"  :rows="7" placeholder="-----BEGIN CERTIFICATE-----（fullchain）" /></a-form-item>
        <a-form-item label="私钥 PEM"><a-textarea v-model:value="up.key"  :rows="5" placeholder="-----BEGIN PRIVATE KEY-----" /></a-form-item>
      </a-form>
      <template #footer>
        <a-button @click="upDlg = false">取消</a-button>
        <a-button type="primary" @click="doUpload">上传</a-button>
      </template>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, watch, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox, Stamp } from '../antd-compat'
import api from '../api'
import PaidCertPanel from '../components/PaidCertPanel.vue'

// 来源列显示：upload（上传）/ acme（免费签发）/ xinssl（付费证书导入）
function sourceLabel(s: string): string {
  return { upload: '上传', acme: 'ACME', xinssl: '付费' }[s] || s
}

const certs = ref<any[]>([])
const loading = ref(false)
const issueDlg = ref(false)
const issuing = ref(false)
const upDlg = ref(false)
const expiringCount = computed(() => certs.value.filter((c: any) => (c.days_left ?? 999) < 30).length)

const issue = reactive({ domains: '', email: '', staging: true, ca: 'letsencrypt', eab_kid: '', eab_hmac: '', challenge: 'http01', dns_provider: 'alidns', dns_api_key: '', dns_api_secret: '', dns_fields: {} as Record<string, string> })
const dnsProviders = ref<any[]>([])
const curDnsFields = computed(() => dnsProviders.value.find((sp: any) => sp.id === issue.dns_provider)?.fields || [])

// ACME CA 列表（/certs/cas）
const cas = ref<any[]>([])
const curCA = computed(() => cas.value.find((c: any) => c.id === issue.ca))
// IP 检测：IPv4（每段 ≤255）或 IPv6（含冒号的十六进制串）
const isIPStr = (s: string) => {
  const t = s.trim()
  if (!t) return false
  const m = t.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/)
  if (m) return m.slice(1).every((o) => Number(o) <= 255)
  return t.includes(':') && /^[0-9a-fA-F:]+$/.test(t) && t.length >= 2
}
// 标识中包含 IP（IP 证书：仅 LE、短有效期、仅 http01/tlsalpn01）
const isIPCert = computed(() => issue.domains.split(/[,;\s]+/).filter(Boolean).some(isIPStr))

// 域名/IP 输入含 IP 时：强制 LE，禁用 DNS 验证
watch(isIPCert, (v) => {
  if (v) {
    issue.ca = 'letsencrypt'
    if (issue.challenge === 'dns01') issue.challenge = 'http01'
  }
})

async function loadCAs() {
  try {
    cas.value = (await api.get('/certs/cas')) as any
  } catch {
    cas.value = []
  }
}

// CA 切换：无测试环境的 CA 关闭 staging；EAB 必填 CA 清空占位
watch(() => issue.ca, () => {
  issue.dns_fields = {}
  const ca = curCA.value
  if (ca && !ca.has_staging) issue.staging = false
})

async function loadDnsProviders() {
  try {
    dnsProviders.value = (await api.get('/certs/dns-providers')) as any
  } catch {
    dnsProviders.value = []
  }
}
watch(() => issue.dns_provider, () => { issue.dns_fields = {} })

function openIssue() {
  if (!dnsProviders.value.length) loadDnsProviders()
  if (!cas.value.length) loadCAs()
  issueDlg.value = true
}

const deployDlg = ref(false)
const deployRow = ref<any>(null)
const deploySite = ref<number | null>(null)
const sites = ref<any[]>([])
const deploying = ref(false)

async function openDeploy(row: any) {
  deployRow.value = row
  deploySite.value = null
  try {
    sites.value = (await api.get('/sites')) as any
  } catch {
    sites.value = []
  }
  deployDlg.value = true
}

async function doDeploy() {
  if (!deploySite.value) {
    ElMessage.warning('请选择目标网站')
    return
  }
  deploying.value = true
  try {
    const d: any = await api.post('/sites/apply-cert', { site_id: deploySite.value, cert_domain: deployRow.value.domain })
    ElMessage.success('已部署到站点 ' + (d.site || '') + ' 并启用 HTTPS')
    deployDlg.value = false
  } finally {
    deploying.value = false
  }
}
const up = reactive({ cert: '', key: '' })

async function load() {
  loading.value = true
  try {
    certs.value = (await api.get('/certs')) as any
  } finally {
    loading.value = false
  }
}

async function doIssue() {
  if (!issue.domains || !issue.email) {
    ElMessage.warning('请填写域名与邮箱')
    return
  }
  issuing.value = true
  try {
    await api.post('/certs/issue', {
      domains: issue.domains.split(/[,;\s]+/).filter(Boolean), email: issue.email, staging: issue.staging,
      ca: issue.ca, eab_kid: issue.eab_kid || '', eab_hmac: issue.eab_hmac || '',
      challenge: isIPCert.value && issue.challenge === 'dns01' ? 'http01' : issue.challenge
    }, { timeout: 200000 })
    ElMessage.success('签发成功')
    issueDlg.value = false
    load()
  } finally {
    issuing.value = false
  }
}

async function doUpload() {
  if (!up.cert || !up.key) {
    ElMessage.warning('请填写证书与私钥')
    return
  }
  await api.post('/certs/upload', { cert_pem: up.cert, key_pem: up.key })
  ElMessage.success('已上传')
  upDlg.value = false
  up.cert = up.key = ''
  load()
}

async function del(row: any) {
  try {
    await ElMessageBox.confirm(`确认删除证书「${row.domain}」？引用它的站点需手动更换证书`, '删除证书', { type: 'warning' })
  } catch {
    return
  }
  await api.delete(`/certs/${row.domain}`)
  load()
}

onMounted(load)
</script>
