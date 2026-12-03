<template>
  <div class="login-bg">
    <div class="login-shell">
      <div class="login-aside">
        <div>
          <div class="login-brand"><span class="login-brand__mark">寒</span><span>{{ brand.name }}</span></div>
          <h1>服务器管理，<br />从一个清晰的入口开始。</h1>
          <p>站点、任务、证书、进程与节点集中管理。观察、操作、留痕，都在同一处完成。</p>
          <div class="login-facts">
            <div><CheckCircleFilled />安全入口保护</div>
            <div><CheckCircleFilled />会话鉴权与登录锁定</div>
            <div><CheckCircleFilled />全量写操作审计</div>
          </div>
        </div>
        <div class="login-aside__foot">{{ brand.name }} / Hanyuxin Panel</div>
      </div>

      <section class="login-panel">
        <div class="login-panel__head">
          <h2>{{ tr('登录面板') }}</h2>
          <p>{{ tr('使用管理员分配的账号继续') }}</p>
        </div>

        <a-alert v-if="errorMsg" type="error" :message="errorMsg" show-icon class="login-error" />

        <!-- 第三方 OAuth 绑定模式：第三方身份已验证，需出示面板账密完成绑定并登录 -->
        <template v-if="oauthBindMode">
          <a-alert type="info" class="login-error">
            <template #message>
              第三方账号 <b>{{ oauthBindMode.providerUser || oauthBindMode.provider }}</b> 验证成功，请绑定面板账号后自动登录
            </template>
          </a-alert>
          <a-form layout="vertical" @submit.prevent="oauthBind">
            <a-form-item :label="tr('用户名')">
              <a-input v-model:value="bindUsername" size="large" :placeholder="tr('用户名')" autocomplete="username" @input="errorMsg = ''">
                <template #prefix><UserOutlined /></template>
              </a-input>
            </a-form-item>
            <a-form-item :label="tr('密码')">
              <a-input-password v-model:value="bindPassword" size="large" :placeholder="tr('密码')" autocomplete="current-password" @input="errorMsg = ''">
                <template #prefix><LockOutlined /></template>
              </a-input-password>
            </a-form-item>
            <a-form-item v-if="bind2fa" :label="tr('两因素验证码')">
              <a-input v-model:value="bindCode" size="large" :placeholder="tr('6 位动态码')" inputmode="numeric" maxlength="6" @input="errorMsg = ''">
                <template #prefix><SafetyOutlined /></template>
              </a-input>
            </a-form-item>
            <a-button type="primary" size="large" html-type="submit" block :loading="bindLoading" class="login-submit">{{ tr('绑定并登录') }}</a-button>
            <a-button block size="large" class="oauth-cancel" @click="cancelOauthBind">{{ tr('返回登录') }}</a-button>
          </a-form>
        </template>

        <a-tabs v-else v-model:activeKey="tab" centered>
          <a-tab-pane key="pwd" :tab="tr('账密登录')">
            <a-form layout="vertical" @submit.prevent="submit">
              <a-form-item :label="tr('用户名')">
                <a-input v-model:value="username" size="large" :placeholder="tr('用户名')" autocomplete="username" @input="errorMsg = ''">
                  <template #prefix><UserOutlined /></template>
                </a-input>
              </a-form-item>
              <a-form-item :label="tr('密码')">
                <a-input-password v-model:value="password" size="large" :placeholder="tr('密码')" autocomplete="current-password" @input="errorMsg = ''">
                  <template #prefix><LockOutlined /></template>
                </a-input-password>
              </a-form-item>
              <a-form-item v-if="need2fa" :label="tr('两因素验证码')">
                <a-input v-model:value="totpCode" size="large" :placeholder="tr('6 位动态码')" inputmode="numeric" maxlength="6" @input="errorMsg = ''">
                  <template #prefix><SafetyOutlined /></template>
                </a-input>
              </a-form-item>
              <a-button type="primary" size="large" html-type="submit" block :loading="loading" class="login-submit">{{ tr('登录') }}</a-button>
            </a-form>
          </a-tab-pane>
          <a-tab-pane key="qr" :tab="tr('扫码登录')">
            <div class="qr-wrap">
              <template v-if="qrState !== 'expired'">
                <div class="qr-box" :class="{ 'qr-box--scanned': qrState === 'scanned' }">
                  <QrcodeVue v-if="qrText" :value="qrText" :width="188" error-correction-level="M" />
                  <div v-if="qrState === 'scanned'" class="qr-scan-mask">
                    <MobileOutlined class="qr-scan-mask__icon" />
                    <span>已扫码 · 请在手机上确认</span>
                  </div>
                </div>
                <p class="qr-tip">
                  <template v-if="qrState === 'pending'">打开寒语馨面板 APP，使用「扫一扫」扫码登录</template>
                  <template v-else-if="qrState === 'scanned'">扫码成功，等待手机端确认登录…</template>
                  <template v-else>正在生成二维码…</template>
                </p>
              </template>
              <template v-else>
                <div class="qr-expired">
                  <p>二维码已过期</p>
                  <a-button type="primary" @click="startQr">刷新二维码</a-button>
                </div>
              </template>
            </div>
          </a-tab-pane>
        </a-tabs>

        <!-- 第三方 OAuth 登录入口：仅展示后台已启用且配置完整的提供商 -->
        <div v-if="!oauthBindMode && oauths.length" class="oauth-row">
          <div class="oauth-row__label">{{ tr('或使用第三方账号登录') }}</div>
          <div class="oauth-row__btns">
            <a-button v-for="o in oauths" :key="o.id" block size="large" @click="oauthStart(o.id)">
              <template #icon><GlobalOutlined /></template>{{ o.label }}
            </a-button>
          </div>
        </div>

        <div class="login-panel__foot"><strong>安全入口保护已启用</strong><br />连续登录失败会触发锁定，全部写操作可在审计日志中查证。</div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { UserOutlined, LockOutlined, CheckCircleFilled, SafetyOutlined, MobileOutlined, GlobalOutlined } from '@ant-design/icons-vue'
import QrcodeVue from 'vue-qrcode'
import { useAuth } from '../stores/auth'
import { useBrand } from '../stores/brand'
import api from '../api'
import { t as tr } from '../i18n'

const auth = useAuth()
const brand = useBrand()
const router = useRouter()
const route = useRoute()
const username = ref('')
const password = ref('')
const loading = ref(false)
const errorMsg = ref('')
const need2fa = ref(false)
const totpCode = ref('')

async function submit() {
  if (!username.value || !password.value) {
    errorMsg.value = '请输入用户名和密码后重试'
    return
  }
  if (need2fa.value && !totpCode.value) {
    errorMsg.value = '请输入两因素验证码'
    return
  }
  errorMsg.value = ''
  loading.value = true
  try {
    await auth.login(username.value, password.value, totpCode.value)
    router.push('/')
  } catch (e: any) {
    if (e?.need_2fa) {
      need2fa.value = true
      errorMsg.value = '该账号已启用两因素验证，请输入验证码'
    } else {
      // 网络失败 / 密码错误等：给出可见错误，避免静默无响应
      errorMsg.value = e?.msg || e?.response?.data?.msg || (e?.message === 'Network Error' ? '网络错误，请稍后重试' : '') || '登录失败，请检查用户名与密码'
    }
  } finally {
    loading.value = false
  }
}

// ---- 扫码登录（docs/APP.md §5）：create → 展示二维码 → 2s 轮询 → exchange 兑换 Cookie ----
const tab = ref('pwd')
const qrText = ref('')
const qrKey = ref('')
const qrState = ref<'' | 'pending' | 'scanned' | 'confirmed' | 'expired'>('')
let pollTimer: ReturnType<typeof setInterval> | undefined

async function startQr() {
  stopQr()
  qrText.value = ''
  qrState.value = ''
  try {
    const d: any = await api.post('/auth/qr/create', { ua: navigator.userAgent })
    qrKey.value = d.key
    qrText.value = d.qr_text
    qrState.value = 'pending'
    pollTimer = setInterval(poll, 2000)
  } catch {
    qrState.value = 'expired'
  }
}

function stopQr() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = undefined
  }
}

async function poll() {
  if (!qrKey.value) return
  try {
    const d: any = await api.get('/auth/qr/state', { params: { key: qrKey.value } })
    qrState.value = d.state
    if (d.state === 'confirmed' && d.ticket) {
      stopQr()
      await api.post('/auth/qr/exchange', { key: qrKey.value, ticket: d.ticket })
      await auth.fetchMe()
      router.push('/')
    }
  } catch {
    /* 瞬时网络错误：继续轮询 */
  }
}

watch(tab, v => (v === 'qr' ? startQr() : stopQr()))
onUnmounted(stopQr)

// ---- 第三方 OAuth 登录（授权码流程）----
// /auth/oauth/:id/start 302 到提供商；回调由后端处理后 302 回本页：
//   已绑定/自动注册 → 直接落会话 Cookie 回 /；
//   未绑定 → 回跳携带 oauth_bind=<票据>&p=<提供商>&u=<第三方显示名>，展示绑定表单；
//   失败 → 回跳携带 oauth_err=<原因>。
const oauths = ref<{ id: string; label: string }[]>([])
const oauthBindMode = ref<null | { ticket: string; provider: string; providerUser: string }>(null)
const bindUsername = ref('')
const bindPassword = ref('')
const bindCode = ref('')
const bindLoading = ref(false)
const bind2fa = ref(false)

async function loadOauthProviders() {
  try {
    const d: any = await api.get('/auth/oauth/providers')
    oauths.value = Array.isArray(d) ? d : []
  } catch {
    oauths.value = []
  }
}

function handleOauthQuery() {
  const q: any = route.query
  if (q.oauth_err) errorMsg.value = String(q.oauth_err)
  if (q.oauth_bind) {
    oauthBindMode.value = { ticket: String(q.oauth_bind), provider: String(q.p || ''), providerUser: String(q.u || '') }
  }
  if (q.oauth_err || q.oauth_bind) {
    // 清掉一次性参数，避免刷新重放
    router.replace({ query: { ...route.query, oauth_err: undefined, oauth_bind: undefined, p: undefined, u: undefined } })
  }
}

function oauthStart(id: string) {
  window.location.href = `/api/auth/oauth/${id}/start`
}

function cancelOauthBind() {
  oauthBindMode.value = null
  bindUsername.value = ''
  bindPassword.value = ''
  bindCode.value = ''
  bind2fa.value = false
  errorMsg.value = ''
}

async function oauthBind() {
  if (!bindUsername.value || !bindPassword.value) {
    errorMsg.value = '请输入用户名和密码后重试'
    return
  }
  if (bind2fa.value && !bindCode.value) {
    errorMsg.value = '请输入两因素验证码'
    return
  }
  errorMsg.value = ''
  bindLoading.value = true
  try {
    // need_2fa 为 code=0 的正常返回（同账密登录约定），不进 catch
    const d: any = await api.post('/auth/oauth/bind', {
      ticket: oauthBindMode.value?.ticket,
      username: bindUsername.value,
      password: bindPassword.value,
      code: bindCode.value
    })
    if (d && d.need_2fa) {
      bind2fa.value = true
      errorMsg.value = '该账号已启用两因素验证，请输入验证码'
      return
    }
    await auth.fetchMe()
    router.push('/')
  } catch (e: any) {
    errorMsg.value = e?.message || '绑定失败，请检查用户名与密码'
  } finally {
    bindLoading.value = false
  }
}

onMounted(() => {
  brand.load()
  handleOauthQuery()
  loadOauthProviders()
})
</script>

<style scoped>
.oauth-row {
  margin-top: 16px;
  padding-top: 14px;
  border-top: 1px solid var(--wm-line);
}
.oauth-row__label {
  text-align: center;
  font-size: 12px;
  color: var(--wm-ink-3);
  margin-bottom: 10px;
}
.oauth-row__btns {
  display: flex;
  gap: 8px;
}
.oauth-cancel {
  margin-top: 10px;
}
.qr-wrap {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 8px 0 4px;
}
.qr-box {
  position: relative;
  padding: 12px;
  border: 1px solid var(--wm-line);
  border-radius: 12px;
  background: #fff;
  line-height: 0;
}
.qr-box--scanned svg {
  filter: blur(4px) opacity(0.35);
}
.qr-scan-mask {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--wm-accent);
  font-weight: 600;
}
.qr-scan-mask__icon {
  font-size: 28px;
}
.qr-tip {
  margin: 12px 0 0;
  font-size: 13px;
  color: var(--wm-ink-3);
  text-align: center;
}
.qr-expired {
  padding: 24px 0;
  text-align: center;
  color: var(--wm-ink-3);
}
.qr-expired p {
  margin-bottom: 12px;
}
</style>
