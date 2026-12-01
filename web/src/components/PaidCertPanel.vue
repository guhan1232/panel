<template>
  <div>
    <WmSectionCard title="付费证书 · XinSSL 账户" description="配置密钥后可购买商业 SSL 证书（扣减 XinSSL 账户余额，需先完成实名认证）" flush>
      <template #actions>
        <span v-if="balanceText" class="wm-text-muted wm-row-stats">余额：{{ balanceText }}</span>
        <a-button size="small" @click="loadBalance">查余额</a-button>
      </template>
      <div style="padding: 16px 20px; max-width: 720px">
        <a-form layout="vertical">
          <a-form-item label="站点地址">
            <a-input v-model:value="cfg.base_url" placeholder="https://www.xinssl.com" />
            <div class="hint">XinSSL 站点根地址，默认 https://www.xinssl.com</div>
          </a-form-item>
          <a-form-item label="API Key（SecretKey，xssl_ 开头）" style="margin-bottom: 12px">
            <a-input-password v-model:value="cfg.api_key" class="wm-mono" :placeholder="cfgHint" />
            <div class="hint">在 XinSSL「开放接口」处创建；保存后自动加密落库并验证可用性。同一套密钥也可用于免费证书接口。</div>
          </a-form-item>
          <a-button type="primary" size="small" :loading="savingCfg" @click="saveCfg">保存并验证</a-button>
        </a-form>
      </div>
    </WmSectionCard>

    <WmSectionCard title="付费证书订单" description="下单即扣余额；未签发订单取消后余额退回；签发后可一键导入上方证书库并部署到网站" flush>
      <template #actions>
        <span class="wm-text-muted wm-row-stats">{{ orders.length }} 笔订单</span>
      </template>
      <WmToolbar>
        <template #end>
          <a-button type="primary" size="small" @click="openProducts">申请付费证书</a-button>
          <a-button size="small" @click="loadOrders">刷新</a-button>
        </template>
        <template #note>商业证书：DV / OV / EV，支持泛域名（仅 DNS 验证）。验证完成后点「触发验证」由 CA 复核签发。</template>
      </WmToolbar>
      <WmTable :data="orders" v-loading="loading" empty-title="还没有付费证书订单" empty-description="点「申请付费证书」从产品目录选择套餐开始。">
        <WmColumn prop="order_id" label="订单号" width="130"><template #default="{ row }"><b class="wm-mono">{{ row.order_id }}</b></template></WmColumn>
        <WmColumn label="产品" min-width="150">
          <template #default="{ row }">
            <span>{{ row.product_name || row.product_id }}</span>
            <WmStatusPill v-if="row.audit_type" :label="row.audit_type" tone="info" :dot="false" mono style="margin-left: 6px" />
          </template>
        </WmColumn>
        <WmColumn label="域名" min-width="200"><template #default="{ row }"><span class="wm-mono">{{ parseDomains(row).join(', ') }}</span></template></WmColumn>
        <WmColumn label="验证" width="80"><template #default="{ row }"><WmStatusPill :label="row.validate" tone="neutral" :dot="false" mono /></template></WmColumn>
        <WmColumn label="状态" width="120"><template #default="{ row }"><WmStatusPill :label="row.status" :tone="statusTone(row.status)" /></template></WmColumn>
        <WmColumn label="金额" width="90"><template #default="{ row }"><span class="wm-mono">{{ row.amount || '-' }}</span></template></WmColumn>
        <WmColumn label="已导入" width="80">
          <template #default="{ row }"><WmStatusPill v-if="row.cert_dir" label="已导入" tone="success" /><span v-else class="wm-text-muted">-</span></template>
        </WmColumn>
        <WmColumn label="操作" width="270" fixed="right">
          <template #default="{ row }">
            <a-button type="link" size="small" @click="openChallenge(row)">验证</a-button>
            <a-button type="link" size="small" @click="syncOrder(row)">同步</a-button>
            <a-button v-if="!row.cert_dir" type="link" size="small" @click="importCert(row)">导入证书</a-button>
            <a-button v-if="row.cert_dir" type="link" size="small" @click="downloadZip(row)">下载</a-button>
            <a-button v-if="!isFinal(row.status)" type="link" size="small" danger @click="cancelOrder(row)">取消</a-button>
            <a-button type="link" size="small" danger @click="removeLocal(row)">删除</a-button>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <!-- 产品目录 -->
    <a-drawer v-model:open="prodDlg" title="XinSSL 证书产品目录" :width="760">
      <a-form layout="inline" style="margin-bottom: 12px">
        <a-form-item label="类型">
          <a-select v-model:value="prodFilter" style="width: 120px" @change="loadProducts">
            <a-select-option value="">全部</a-select-option>
            <a-select-option value="DV">DV（域名型）</a-select-option>
            <a-select-option value="OV">OV（企业型）</a-select-option>
            <a-select-option value="EV">EV（增强型）</a-select-option>
          </a-select>
        </a-form-item>
        <a-button size="small" :loading="loadingProducts" @click="loadProducts">刷新产品</a-button>
      </a-form>
      <WmTable :data="products" v-loading="loadingProducts" empty-title="没有产品数据" empty-description="请确认账户已配置且已完成 XinSSL 实名认证。">
        <WmColumn prop="id" label="ID" width="70"><template #default="{ row }"><span class="wm-mono">{{ row.id }}</span></template></WmColumn>
        <WmColumn label="名称" min-width="180"><template #default="{ row }"><b>{{ prodField(row, 'name') }}</b></template></WmColumn>
        <WmColumn label="品牌" width="110"><template #default="{ row }">{{ prodField(row, 'brand') || prodField(row, 'brand_key') }}</template></WmColumn>
        <WmColumn label="类型" width="80"><template #default="{ row }"><WmStatusPill :label="prodField(row, 'audit_type') || '-'" tone="info" :dot="false" mono /></template></WmColumn>
        <WmColumn label="价格" width="120"><template #default="{ row }"><span class="wm-mono">{{ prodField(row, 'price') || '-' }}</span></template></WmColumn>
        <WmColumn label="操作" width="170" fixed="right">
          <template #default="{ row }">
            <a-button type="link" size="small" @click="quoteProduct(row)">询价</a-button>
            <a-button type="link" size="small" @click="startOrder(row)">申请</a-button>
          </template>
        </WmColumn>
      </WmTable>
      <div v-if="quoteText" class="hint wm-mt-2">最近询价：{{ quoteText }}</div>
    </a-drawer>

    <!-- 申请付费证书 -->
    <a-drawer v-model:open="orderDlg" :title="`申请付费证书${curProdName ? ' · ' + curProdName : ''}`" :width="680">
      <a-form layout="vertical">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">产品与域名</div>
          <a-form-item label="产品">
            <a-input :value="curProdName || '请从产品目录选择'" disabled />
          </a-form-item>
          <a-form-item label="域名（每行一个或逗号分隔，泛域名写 *.example.com）">
            <a-textarea v-model:value="orderForm.domains" :rows="3" class="wm-mono" placeholder="example.com&#10;www.example.com" />
            <div class="hint">通配符仅支持 DNS 验证；多域名需产品支持（SAN 数量见产品说明）。</div>
          </a-form-item>
          <a-form-item label="有效期（月）">
            <a-select v-model:value="orderForm.months" style="width: 160px">
              <a-select-option v-for="mo in [1, 3, 6, 12, 24, 36]" :key="mo" :value="mo">{{ mo }} 个月</a-select-option>
            </a-select>
          </a-form-item>
          <a-form-item label="验证方式">
            <a-radio-group v-model:value="orderForm.validate" option-type="button" button-style="solid">
              <a-radio-button value="dns">DNS</a-radio-button>
              <a-radio-button value="file">文件</a-radio-button>
              <a-radio-button value="email">邮箱</a-radio-button>
            </a-radio-group>
            <div class="hint">DNS：添加 TXT 记录（面板可一键写入托管解析账户）；文件：上传验证文件到网站；邮箱：接收 CA 确认邮件。泛域名必须 DNS。</div>
          </a-form-item>
        </div>
        <div class="wm-form-sec" v-if="curAuditType && curAuditType !== 'DV'">
          <div class="wm-form-sec__title">OV / EV 联系人与公司信息（必填）</div>
          <div style="display: grid; grid-template-columns: 1fr 1fr; gap: 0 16px">
            <a-form-item label="联系人姓名"><a-input v-model:value="extra.contact_name" placeholder="张三" /></a-form-item>
            <a-form-item label="联系人电话"><a-input v-model:value="extra.contact_phone" placeholder="手机号" /></a-form-item>
            <a-form-item label="联系人邮箱"><a-input v-model:value="extra.contact_email" placeholder="name@company.com" /></a-form-item>
            <a-form-item label="公司名称"><a-input v-model:value="extra.org_name" placeholder="营业执照企业全称" /></a-form-item>
            <a-form-item label="部门"><a-input v-model:value="extra.org_unit" /></a-form-item>
            <a-form-item label="公司电话"><a-input v-model:value="extra.org_phone" /></a-form-item>
            <a-form-item label="公司地址"><a-input v-model:value="extra.org_address" /></a-form-item>
            <a-form-item label="城市"><a-input v-model:value="extra.org_city" /></a-form-item>
            <a-form-item label="省份"><a-input v-model:value="extra.org_province" /></a-form-item>
            <a-form-item label="国家"><a-input v-model:value="extra.org_country" placeholder="CN" /></a-form-item>
            <a-form-item label="邮编"><a-input v-model:value="extra.org_postal_code" /></a-form-item>
          </div>
        </div>
        <div v-else class="wm-form-sec">
          <div class="wm-form-sec__title">DV 证书</div>
          <div class="hint">DV 证书仅需完成域名控制权验证，无需企业信息。</div>
        </div>
        <div class="hint" v-if="quoteText" style="margin-top: 8px">询价：{{ quoteText }}</div>
      </a-form>
      <template #footer>
        <a-button @click="doQuote" :loading="quoting">询价</a-button>
        <a-button @click="orderDlg = false">取消</a-button>
        <a-button type="primary" :loading="submitting" @click="submitOrder">提交订单（扣余额）</a-button>
      </template>
    </a-drawer>

    <!-- 验证详情 -->
    <a-drawer v-model:open="chalDlg" :title="`验证详情 · ${chalRow?.order_id || ''}`" :width="720">
      <template v-if="chalRow">
        <div style="margin-bottom: 12px">
          <WmStatusPill :label="chalRow.status" :tone="statusTone(chalRow.status)" />
          <span class="hint" style="margin-left: 8px">{{ validateLabel(chalRow.validate) }} · {{ parseDomains(chalRow).join(', ') }}</span>
        </div>

        <template v-if="chalRow.validate === 'dns'">
          <div class="wm-form-sec">
            <div class="wm-form-sec__title">DNS 记录（到域名解析处添加 TXT）</div>
            <WmTable :data="dnsRecords" v-loading="chalLoading" empty-title="暂无 DNS 验证记录" empty-description="点「刷新挑战」从 XinSSL 获取最新验证数据。">
              <WmColumn label="主机记录" min-width="220"><template #default="{ row }"><span class="wm-mono">{{ row.host }}</span></template></WmColumn>
              <WmColumn label="记录值" min-width="260"><template #default="{ row }"><span class="wm-mono wm-break">{{ row.value }}</span></template></WmColumn>
              <WmColumn label="操作" width="130" fixed="right">
                <template #default="{ row }">
                  <a-button type="link" size="small" :loading="writing === row.host" @click="writeDNS(row)">写入 DNS</a-button>
                </template>
              </WmColumn>
            </WmTable>
            <div class="hint">「写入 DNS」自动匹配「域名解析」模块中托管该域名的账户并创建 TXT 记录（TTL 600）；也可自行到服务商控制台添加。</div>
          </div>
        </template>

        <template v-else-if="chalRow.validate === 'email'">
          <div class="wm-form-sec">
            <div class="wm-form-sec__title">邮箱验证</div>
            <a-form layout="inline" style="margin-bottom: 8px">
              <a-form-item label="主域名">
                <a-input v-model:value="emailDomain" style="width: 220px" placeholder="example.com" />
              </a-form-item>
              <a-button size="small" @click="loadEmails">查可用邮箱</a-button>
            </a-form>
            <div class="hint" v-if="emailList.length">CA 认可的管理员邮箱后缀：{{ emailList.join('、') }}</div>
            <a-form layout="inline" style="margin-top: 8px">
              <a-form-item label="邮箱后缀">
                <a-select v-model:value="emailSuffix" style="width: 240px" allow-clear placeholder="选择或输入">
                  <a-select-option v-for="e in emailList" :key="e" :value="e">{{ e }}</a-select-option>
                </a-select>
              </a-form-item>
              <a-button size="small" :loading="resending" @click="resendEmail">重发邮件</a-button>
              <a-button size="small" @click="changeWay('dns')">改为 DNS 验证</a-button>
              <a-button size="small" @click="changeWay('file')">改为文件验证</a-button>
            </a-form>
            <div class="hint">CA 会向 admin@/administrator@/webmaster@ 等管理员邮箱发送确认邮件，点击邮件内链接完成验证。</div>
          </div>
        </template>

        <template v-else>
          <div class="wm-form-sec">
            <div class="wm-form-sec__title">文件验证</div>
            <WmNotice tone="info">将 CA 给定的验证文件上传到站点指定路径（通常为 <code>/.well-known/pki-validation/</code> 目录），保证可通过 HTTP 访问后点「触发验证」。</WmNotice>
            <pre class="wm-mono" style="background: var(--wm-code-bg, #f5f5f5); padding: 12px; border-radius: 8px; overflow: auto; max-height: 300px; white-space: pre-wrap; word-break: break-all">{{ JSON.stringify(chalData, null, 2) }}</pre>
          </div>
        </template>

        <div class="wm-form-sec" v-if="chalRow.validate !== 'file' && rawChal">
          <div class="wm-form-sec__title">原始挑战数据</div>
          <pre class="wm-mono" style="background: var(--wm-code-bg, #f5f5f5); padding: 12px; border-radius: 8px; overflow: auto; max-height: 240px; white-space: pre-wrap; word-break: break-all">{{ rawChal }}</pre>
        </div>

        <div style="margin-top: 16px; display: flex; gap: 8px">
          <a-button size="small" :loading="chalLoading" @click="refreshChallenge">刷新挑战</a-button>
          <a-button size="small" :loading="syncing" @click="syncOrder(chalRow, true)">同步状态</a-button>
          <a-button type="primary" size="small" :loading="verifying" @click="verifyOrder">验证完成，触发签发</a-button>
        </div>
      </template>
    </a-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from '../antd-compat'
import api from '../api'

// ---- 配置 ----
const cfg = reactive({ base_url: '', api_key: '' })
const cfgHint = ref('未配置')
const savingCfg = ref(false)
const balanceText = ref('')

async function loadCfg() {
  try {
    const d: any = await api.get('/paidcert/config')
    cfg.base_url = d.base_url || ''
    cfgHint.value = d.api_key_masked || '未配置'
  } catch { /* ignore */ }
}

async function saveCfg() {
  savingCfg.value = true
  try {
    const d: any = await api.post('/paidcert/config', { api_key: cfg.api_key, base_url: cfg.base_url })
    cfg.api_key = ''
    await loadCfg()
    if (d?.check === 'ok') ElMessage.success('已保存，密钥验证通过')
    else if (d?.check === 'failed') ElMessage.warning('已保存，但验证失败：' + (d.check_msg || '未知原因'))
    else ElMessage.success('已保存')
    loadBalance()
  } finally {
    savingCfg.value = false
  }
}

async function loadBalance() {
  try {
    const d: any = await api.get('/paidcert/balance')
    balanceText.value = extractBalance(d)
  } catch { balanceText.value = '' }
}

function extractBalance(d: any): string {
  if (d == null) return ''
  if (typeof d === 'number') return String(d)
  if (typeof d === 'string') return d
  if (typeof d === 'object') {
    for (const k of ['balance', 'available', 'amount', 'money', 'credit', 'total']) {
      if (d[k] != null && typeof d[k] !== 'object') return `${d[k]}${d.currency ? ' ' + d.currency : ''}`
    }
    return JSON.stringify(d)
  }
  return ''
}

// ---- 订单列表 ----
const orders = ref<any[]>([])
const loading = ref(false)

async function loadOrders() {
  loading.value = true
  try {
    orders.value = (await api.get('/paidcert/orders')) as any
  } finally {
    loading.value = false
  }
}

function parseDomains(row: any): string[] {
  try {
    const arr = JSON.parse(row.domains || '[]')
    return Array.isArray(arr) ? arr : []
  } catch { return [] }
}

function statusTone(status: string): 'success' | 'danger' | 'warning' | 'info' | 'neutral' {
  const s = (status || '').toLowerCase()
  if (['issued', 'complete', 'completed', 'active', 'success'].includes(s)) return 'success'
  if (['failed', 'rejected', 'expired', 'cancelled', 'canceled', 'refund', 'refunded'].includes(s)) return 'danger'
  if (['pending', 'pending_validation', 'validating', 'processing', 'paid'].includes(s)) return 'warning'
  return 'info'
}

function isFinal(status: string): boolean {
  const s = (status || '').toLowerCase()
  return ['issued', 'complete', 'completed', 'active', 'success', 'failed', 'rejected', 'expired', 'cancelled', 'canceled', 'refund', 'refunded'].includes(s)
}

function validateLabel(v: string): string {
  return { dns: 'DNS 验证', file: '文件验证', email: '邮箱验证' }[v] || v
}

async function syncOrder(row: any, inDrawer = false) {
  syncing.value = true
  try {
    const d: any = await api.post(`/paidcert/orders/${row.id}/sync`)
    Object.assign(row, d.order)
    if (inDrawer && chalRow.value?.id === row.id) chalRow.value = { ...chalRow.value, ...d.order }
    if (isIssued(row.status)) ElMessage.success(`订单 ${row.order_id} 已签发` + (row.cert_dir ? '，证书已导入托管库' : '，可点「导入证书」入库'))
  } finally {
    syncing.value = false
  }
}

function isIssued(status: string): boolean {
  return ['issued', 'complete', 'completed', 'active', 'success'].includes((status || '').toLowerCase())
}

async function importCert(row: any) {
  const d: any = await api.post(`/paidcert/orders/${row.id}/import`)
  Object.assign(row, d.order)
  ElMessage.success(`证书已导入托管库（${d.dir}），可在上方证书列表部署到网站`)
  loadOrders()
}

async function downloadZip(row: any) {
  try {
    const blob: any = await api.get(`/paidcert/orders/${row.id}/download`, { responseType: 'blob' })
    if (blob instanceof Blob && blob.type.includes('json')) {
      const text = await blob.text()
      ElMessage.error('下载失败：' + (text.slice(0, 120) || '响应异常'))
      return
    }
    const b = blob instanceof Blob ? blob : new Blob([blob], { type: 'application/zip' })
    const url = URL.createObjectURL(b)
    const a = document.createElement('a')
    a.href = url
    a.download = `xinssl-${row.order_id}.zip`
    a.click()
    URL.revokeObjectURL(url)
  } catch {
    ElMessage.error('下载失败')
  }
}

async function cancelOrder(row: any) {
  try {
    await ElMessageBox.confirm(`确认取消订单「${row.order_id}」？未签发订单取消后余额退回`, '取消订单', { type: 'warning' })
  } catch { return }
  await api.post(`/paidcert/orders/${row.id}/cancel`)
  ElMessage.success('已提交取消')
  loadOrders()
}

async function removeLocal(row: any) {
  try {
    await ElMessageBox.confirm(`仅删除本地订单记录「${row.order_id}」，不影响 XinSSL 账户`, '删除记录', { type: 'warning' })
  } catch { return }
  await api.delete(`/paidcert/orders/${row.id}`)
  loadOrders()
}

// ---- 产品目录 ----
const prodDlg = ref(false)
const prodFilter = ref('')
const products = ref<any[]>([])
const loadingProducts = ref(false)
const quoteText = ref('')

function openProducts() {
  prodDlg.value = true
  if (!products.value.length) loadProducts()
}

async function loadProducts() {
  loadingProducts.value = true
  try {
    const q: any = { page: 1, page_size: 100 }
    if (prodFilter.value) q.audit_type = prodFilter.value
    const d: any = await api.get('/paidcert/products', { params: q })
    products.value = extractList(d)
  } catch {
    products.value = []
  } finally {
    loadingProducts.value = false
  }
}

function extractList(d: any): any[] {
  if (Array.isArray(d)) return d
  if (d && typeof d === 'object') {
    for (const k of ['list', 'items', 'data', 'products', 'rows']) {
      if (Array.isArray(d[k])) return d[k]
    }
  }
  return []
}

function prodField(row: any, kind: string): string {
  const keys: Record<string, string[]> = {
    name: ['name', 'title', 'product_name', 'brand_name'],
    brand: ['brand', 'brand_name'],
    brand_key: ['brand_key'],
    audit_type: ['audit_type', 'type', 'dv_type'],
    price: ['price', 'sale_price', 'amount', 'current_price'],
  }
  for (const k of keys[kind] || []) {
    if (row[k] != null && typeof row[k] !== 'object') return String(row[k])
  }
  return ''
}

async function quoteProduct(row: any) {
  const domains = parseDomainsOfInput(orderForm.domains)
  if (!domains.length) {
    ElMessage.warning('请先在申请抽屉填写域名，或直接点「申请」')
    prodDlg.value = false
    startOrder(row)
    return
  }
  const d: any = await api.post('/paidcert/quote', { product_id: row.id, domains, months: orderForm.months })
  quoteText.value = summarizeQuote(row, d)
}

function summarizeQuote(row: any, d: any): string {
  const base = `${row.name || row.id} · ${orderForm.months} 个月`
  if (d == null) return base
  if (typeof d === 'object' && !Array.isArray(d)) {
    for (const k of ['amount', 'total', 'price', 'total_price', 'pay']) {
      if (d[k] != null && typeof d[k] !== 'object') return `${base} = ${d[k]}${d.currency ? ' ' + d.currency : ''}`
    }
  }
  return `${base} → ${JSON.stringify(d)}`
}

// ---- 申请付费证书 ----
const orderDlg = ref(false)
const submitting = ref(false)
const quoting = ref(false)
const curProd = ref<any>(null)
const orderForm = reactive({ domains: '', months: 12, validate: 'dns' })
const extra = reactive<Record<string, string>>({
  contact_name: '', contact_phone: '', contact_email: '',
  org_name: '', org_unit: '', org_phone: '', org_address: '', org_city: '', org_province: '', org_country: 'CN', org_postal_code: '',
})
const curProdName = computed(() => (curProd.value ? prodField(curProd.value, 'name') || `#${curProd.value.id}` : ''))
const curAuditType = computed(() => (prodField(curProd.value || {}, 'audit_type') || 'DV').toUpperCase())

function startOrder(row: any) {
  curProd.value = row
  orderDlg.value = true
}

function parseDomainsOfInput(s: string): string[] {
  return s.split(/[,;\n\s]+/).map((x) => x.trim()).filter(Boolean)
}

async function doQuote() {
  if (!curProd.value) { ElMessage.warning('请先选择产品'); return }
  const domains = parseDomainsOfInput(orderForm.domains)
  if (!domains.length) { ElMessage.warning('请填写域名'); return }
  quoting.value = true
  try {
    const d: any = await api.post('/paidcert/quote', { product_id: curProd.value.id, domains, months: orderForm.months })
    quoteText.value = summarizeQuote(curProd.value, d)
  } finally {
    quoting.value = false
  }
}

async function submitOrder() {
  if (!curProd.value) { ElMessage.warning('请先选择产品'); return }
  const domains = parseDomainsOfInput(orderForm.domains)
  if (!domains.length) { ElMessage.warning('请填写域名'); return }
  if (domains.some((d) => d.startsWith('*')) && orderForm.validate !== 'dns') {
    ElMessage.warning('泛域名仅支持 DNS 验证')
    return
  }
  if (curAuditType.value !== 'DV') {
    const missing: string[] = []
    if (!extra.contact_name) missing.push('联系人姓名')
    if (!extra.contact_phone) missing.push('联系人电话')
    if (!extra.contact_email) missing.push('联系人邮箱')
    if (!extra.org_name) missing.push('公司名称')
    if (missing.length) {
      ElMessage.warning('OV/EV 证书需要填写：' + missing.join('、'))
      return
    }
  }
  submitting.value = true
  try {
    const ex: Record<string, any> = { ...extra }
    for (const k of Object.keys(ex)) if (!ex[k]) delete ex[k]
    const d: any = await api.post('/paidcert/orders', {
      product_id: curProd.value.id,
      product_name: prodField(curProd.value, 'name'),
      brand: prodField(curProd.value, 'brand'),
      audit_type: curAuditType.value,
      domains, validate: orderForm.validate, months: orderForm.months, extra: ex,
    }, { timeout: 60000 })
    ElMessage.success(`下单成功：${d.order?.order_id || ''}，请在订单列表完成验证`)
    orderDlg.value = false
    loadOrders()
  } finally {
    submitting.value = false
  }
}

// ---- 验证详情 ----
const chalDlg = ref(false)
const chalRow = ref<any>(null)
const chalData = ref<any>(null)
const rawChal = ref('')
const chalLoading = ref(false)
const verifying = ref(false)
const syncing = ref(false)
const writing = ref('')
const emailDomain = ref('')
const emailList = ref<string[]>([])
const emailSuffix = ref('')
const resending = ref(false)
const dnsRecords = ref<{ host: string; value: string }[]>([])

async function openChallenge(row: any) {
  chalRow.value = row
  chalDlg.value = true
  await refreshChallenge()
}

async function refreshChallenge() {
  if (!chalRow.value) return
  chalLoading.value = true
  try {
    const d: any = await api.get(`/paidcert/orders/${chalRow.value.id}/challenge`)
    chalData.value = d
    rawChal.value = JSON.stringify(d, null, 2)
    dnsRecords.value = walkRecords(d)
    const doms = parseDomains(chalRow.value)
    if (!emailDomain.value && doms.length) emailDomain.value = doms[0].replace('*.', '')
  } finally {
    chalLoading.value = false
  }
}

// 从任意结构的挑战数据中提取 DNS 验证记录（host/value）
function walkRecords(node: any, out: { host: string; value: string }[] = [], depth = 0): { host: string; value: string }[] {
  if (!node || depth > 6 || typeof node !== 'object') return out
  if (Array.isArray(node)) {
    node.forEach((n) => walkRecords(n, out, depth + 1))
    return out
  }
  const host = node.host || node.dns_host || node.record_host || node.record || node.name || node.sub_domain || node.subdomain
  const value = node.value || node.dns_value || node.record_value || node.txt_value || node.txt
  if (typeof host === 'string' && typeof value === 'string' && host && value && value.length < 400) {
    out.push({ host, value })
    return out
  }
  Object.values(node).forEach((n) => walkRecords(n, out, depth + 1))
  return out
}

async function writeDNS(rec: { host: string; value: string }) {
  writing.value = rec.host
  try {
    const d: any = await api.post(`/paidcert/orders/${chalRow.value.id}/dns-record`, { host: rec.host, value: rec.value })
    ElMessage.success(`已写入 TXT：${d.host} → ${d.zone}${d.sub ? '（子域 ' + d.sub + '）' : ''}，等待生效后点「触发验证」`)
  } finally {
    writing.value = ''
  }
}

async function verifyOrder() {
  if (!chalRow.value) return
  verifying.value = true
  try {
    const d: any = await api.post(`/paidcert/orders/${chalRow.value.id}/verify`)
    if (d.order) Object.assign(chalRow.value, d.order)
    ElMessage.success('已提交 CA 复核，请稍后点「同步状态」查看签发结果')
    loadOrders()
  } finally {
    verifying.value = false
  }
}

async function loadEmails() {
  if (!emailDomain.value) { ElMessage.warning('请填写主域名'); return }
  const d: any = await api.get('/paidcert/domain-emails', { params: { domain: emailDomain.value } })
  emailList.value = extractEmails(d)
  if (!emailList.value.length) ElMessage.info('上游未返回可用邮箱列表，请参考原始数据')
}

function extractEmails(d: any): string[] {
  const out: string[] = []
  const walk = (n: any, depth: number) => {
    if (!n || depth > 6) return
    if (typeof n === 'string') {
      if (n.includes('@') && n.includes('.')) out.push(n)
      return
    }
    if (Array.isArray(n)) { n.forEach((x) => walk(x, depth + 1)); return }
    if (typeof n === 'object') {
      for (const k of ['emails', 'email_suffix', 'suffixes', 'suffix', 'list', 'items', 'data']) {
        if (n[k] != null) walk(n[k], depth + 1)
      }
      Object.values(n).forEach((x) => walk(x, depth + 1))
    }
  }
  walk(d, 0)
  return [...new Set(out)]
}

async function resendEmail() {
  resending.value = true
  try {
    await api.post(`/paidcert/orders/${chalRow.value.id}/resend-email`, { email_suffix: emailSuffix.value || '' })
    ElMessage.success('已请求重发验证邮件')
  } finally {
    resending.value = false
  }
}

async function changeWay(v: string) {
  await api.post(`/paidcert/orders/${chalRow.value.id}/check-way`, { validate: v })
  ElMessage.success(`已切换为${validateLabel(v)}，请刷新挑战获取新验证数据`)
  chalRow.value.validate = v
  refreshChallenge()
}

onMounted(() => {
  loadCfg()
  loadOrders()
  loadBalance()
})
</script>
