<template>
  <div class="lg-root" :class="{ 'lg-root--bg': hasBg }">
    <div class="lg-shell">
      <!-- 左侧：品牌与面板事实（纯色底 + 发丝线，无装饰阴影） -->
      <aside class="lg-aside">
        <div class="lg-aside__body">
          <div class="lg-brand">
            <span class="lg-brand__mark">{{ brandMark }}</span>
            <span class="lg-brand__name">{{ brandName }}</span>
          </div>
          <h1 class="lg-headline">服务器管理，<br />从一个清晰的入口开始。</h1>
          <p class="lg-lede">站点、任务、证书、进程与节点集中管理。观察、操作、留痕，都在同一处完成。</p>
          <ul class="lg-facts">
            <li><CircleCheckFilled /><span>安全入口保护</span></li>
            <li><CircleCheckFilled /><span>会话鉴权与登录锁定</span></li>
            <li><CircleCheckFilled /><span>全量写操作审计</span></li>
          </ul>
        </div>
        <div class="lg-aside__foot ui-mono">{{ brandName }} / Hanyuxin Panel</div>
      </aside>

      <!-- 右侧：登录面板，全宽流式 -->
      <section class="lg-main">
        <div class="lg-main__inner">
          <header class="lg-head">
            <div class="ui-row ui-row--between">
              <h2 class="lg-head__title">{{ tr('登录面板') }}</h2>
              <UiStatusPill label="安全入口保护已启用" tone="ok" />
            </div>
            <p class="lg-head__desc">{{ tr('使用管理员分配的账号继续') }}</p>
          </header>

          <UiAlert v-if="alertMsg" :tone="alertMsg.tone">{{ alertMsg.text }}</UiAlert>

          <!-- 第三方 OAuth 绑定模式：第三方身份已验证，需出示面板账密完成绑定并登录 -->
          <template v-if="oauthBindMode">
            <UiAlert tone="info">
              第三方账号 <b>{{ oauthBindMode.providerUser || oauthBindMode.provider }}</b> 验证成功，请绑定面板账号后自动登录
            </UiAlert>

            <UiForm @submit.prevent="oauthBind">
              <UiFormItem :error="bindErr.username" required>
                <template #label><span class="lg-label"><User />{{ tr('用户名') }}</span></template>
                <UiInput
                  v-model="bindUsername"
                  :placeholder="tr('用户名')"
                  autocomplete="username"
                  name="bind-username"
                  :error="!!bindErr.username"
                />
              </UiFormItem>
              <UiFormItem :error="bindErr.password" required>
                <template #label><span class="lg-label"><Lock />{{ tr('密码') }}</span></template>
                <UiInputPassword
                  v-model="bindPassword"
                  :placeholder="tr('密码')"
                  autocomplete="current-password"
                  name="bind-password"
                  :error="!!bindErr.password"
                />
              </UiFormItem>
              <UiFormItem v-if="bind2fa" :error="bindErr.code" required>
                <template #label><span class="lg-label"><Shield />{{ tr('两因素验证码') }}</span></template>
                <UiInput
                  v-model="bindCode"
                  :placeholder="tr('6 位动态码')"
                  inputmode="numeric"
                  :maxlength="6"
                  autocomplete="one-time-code"
                  name="bind-totp"
                  :error="!!bindErr.code"
                />
              </UiFormItem>
              <UiButton type="primary" block html-type="submit" :loading="bindLoading">{{ tr('绑定并登录') }}</UiButton>
              <UiButton block @click="cancelOauthBind">{{ tr('返回登录') }}</UiButton>
            </UiForm>
          </template>

          <template v-else>
            <UiSegmented v-model:value="tab" block :options="tabOptions" />

            <!-- 账密登录 -->
            <UiForm v-if="tab === 'pwd'" @submit.prevent="submit">
              <UiFormItem :error="fieldErr.username" required>
                <template #label><span class="lg-label"><User />{{ tr('用户名') }}</span></template>
                <UiInput
                  v-model="username"
                  :placeholder="tr('用户名')"
                  autocomplete="username"
                  name="username"
                  :error="!!fieldErr.username"
                />
              </UiFormItem>
              <UiFormItem :error="fieldErr.password" required>
                <template #label><span class="lg-label"><Lock />{{ tr('密码') }}</span></template>
                <UiInputPassword
                  v-model="password"
                  :placeholder="tr('密码')"
                  autocomplete="current-password"
                  name="password"
                  :error="!!fieldErr.password"
                />
              </UiFormItem>
              <UiFormItem v-if="need2fa" :error="fieldErr.code" required>
                <template #label><span class="lg-label"><Shield />{{ tr('两因素验证码') }}</span></template>
                <UiInput
                  v-model="totpCode"
                  :placeholder="tr('6 位动态码')"
                  inputmode="numeric"
                  :maxlength="6"
                  autocomplete="one-time-code"
                  name="totp"
                  :error="!!fieldErr.code"
                />
              </UiFormItem>
              <UiButton type="primary" block html-type="submit" :loading="loading">{{ tr('登录') }}</UiButton>
            </UiForm>

            <!-- 扫码登录 -->
            <div v-else class="lg-qr">
              <template v-if="qrState !== 'expired'">
                <div class="lg-qr__box">
                  <div class="lg-qr__code" :class="{ 'is-scanned': qrState === 'scanned' }">
                    <QrcodeVue v-if="qrText" :value="qrText" :width="188" error-correction-level="M" />
                    <UiSpin v-else size="lg" />
                  </div>
                  <div v-if="qrState === 'scanned'" class="lg-qr__mask">
                    <Iphone class="lg-qr__mask-icon" />
                    <span>已扫码 · 请在手机上确认</span>
                  </div>
                </div>
                <p class="ui-hint lg-qr__tip">
                  <template v-if="qrState === 'pending'">打开寒语馨面板 APP，使用「扫一扫」扫码登录</template>
                  <template v-else-if="qrState === 'scanned'">扫码成功，等待手机端确认登录…</template>
                  <template v-else>正在生成二维码…</template>
                </p>
              </template>
              <UiEmpty v-else compact title="二维码已过期" description="二维码有效期已过，请重新获取">
                <template #action>
                  <UiButton type="primary" :icon="Reload" @click="startQr">刷新二维码</UiButton>
                </template>
              </UiEmpty>
            </div>
          </template>

          <!-- 第三方 OAuth 登录入口：仅展示后台已启用且配置完整的提供商 -->
          <div v-if="!oauthBindMode && oauths.length" class="lg-oauth">
            <div class="lg-oauth__label">{{ tr('或使用第三方账号登录') }}</div>
            <div class="lg-oauth__btns">
              <UiButton v-for="o in oauths" :key="o.id" block :icon="Connection" @click="oauthStart(o.id)">{{ o.label }}</UiButton>
            </div>
          </div>

          <footer class="lg-foot">
            <strong>安全入口保护已启用</strong>
            <span>连续登录失败会触发锁定，全部写操作可在审计日志中查证。</span>
          </footer>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import QrcodeVue from 'vue-qrcode'
import { CircleCheckFilled, Connection, Iphone, Lock, Reload, Shield, User } from '../ui/icons'
import { useAuth } from '../stores/auth'
import { useBrand } from '../stores/brand'
import api from '../api'
import { t as tr } from '../i18n'

const auth = useAuth()
const brand = useBrand()
const router = useRouter()
const route = useRoute()

const brandName = computed(() => brand.name.value || '寒语馨面板')
const brandMark = computed(() => brandName.value.slice(0, 1))
const hasBg = brand.hasBg

/* ---------- 提示条：danger = 失败，info = 流程提示 ---------- */
type AlertTone = 'danger' | 'info' | 'warn'
const alertMsg = ref<{ tone: AlertTone; text: string } | null>(null)

/* ---------- 字段级校验（脚本内自校验，不依赖组件库 rules） ---------- */
interface FieldErrors {
  username: string
  password: string
  code: string
}
const fieldErr = reactive<FieldErrors>({ username: '', password: '', code: '' })
const bindErr = reactive<FieldErrors>({ username: '', password: '', code: '' })

function clearErr(target: FieldErrors): void {
  target.username = ''
  target.password = ''
  target.code = ''
}

function check(target: FieldErrors, u: string, p: string, need2fa: boolean, code: string): boolean {
  clearErr(target)
  if (!u) target.username = '请输入用户名'
  if (!p) target.password = '请输入密码'
  if (need2fa && !code) target.code = '请输入两因素验证码'
  return !target.username && !target.password && !target.code
}

function loginErrorText(e: any): string {
  return (
    e?.msg ||
    e?.response?.data?.msg ||
    (e?.message === 'Network Error' ? '网络错误，请稍后重试' : '') ||
    '登录失败，请检查用户名与密码'
  )
}

/* ---------- 账密登录（含两因素验证码步骤） ---------- */
const username = ref('')
const password = ref('')
const loading = ref(false)
const need2fa = ref(false)
const totpCode = ref('')

async function submit() {
  if (!check(fieldErr, username.value, password.value, need2fa.value, totpCode.value)) return
  alertMsg.value = null
  loading.value = true
  try {
    await auth.login(username.value, password.value, totpCode.value)
    router.push('/')
  } catch (e: any) {
    if (e?.need_2fa) {
      need2fa.value = true
      alertMsg.value = { tone: 'info', text: '该账号已启用两因素验证，请输入验证码' }
    } else {
      // 网络失败 / 密码错误等：给出可见错误，避免静默无响应
      alertMsg.value = { tone: 'danger', text: loginErrorText(e) }
    }
  } finally {
    loading.value = false
  }
}

// ---- 扫码登录（docs/APP.md §5）：create → 展示二维码 → 2s 轮询 → exchange 兑换 Cookie ----
const tab = ref<'pwd' | 'qr'>('pwd')
const tabOptions = computed(() => [
  { label: tr('账密登录'), value: 'pwd' },
  { label: tr('扫码登录'), value: 'qr' }
])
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
  if (q.oauth_err) alertMsg.value = { tone: 'danger', text: String(q.oauth_err) }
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
  clearErr(bindErr)
  alertMsg.value = null
}

async function oauthBind() {
  if (!check(bindErr, bindUsername.value, bindPassword.value, bind2fa.value, bindCode.value)) return
  alertMsg.value = null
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
      alertMsg.value = { tone: 'info', text: '该账号已启用两因素验证，请输入验证码' }
      return
    }
    await auth.fetchMe()
    router.push('/')
  } catch (e: any) {
    alertMsg.value = { tone: 'danger', text: e?.message || '绑定失败，请检查用户名与密码' }
  } finally {
    bindLoading.value = false
  }
}

// 输入即清错：与旧实现 @input="errorMsg = ''" 等价
watch([username, password, totpCode], () => {
  clearErr(fieldErr)
  alertMsg.value = null
})
watch([bindUsername, bindPassword, bindCode], () => {
  clearErr(bindErr)
  alertMsg.value = null
})

onMounted(() => {
  brand.load()
  handleOauthQuery()
  loadOauthProviders()
})
</script>

<style scoped>
/* 页面底：默认纯色（--ui-bg）；仅当后台配置了自定义背景（--ui-app-bg + .lg-root--bg）才铺图 */
.lg-root {
  min-height: 100dvh;
  display: flex;
  background: var(--ui-app-bg, var(--ui-bg));
  background-attachment: fixed;
}
.lg-root--bg {
  background-size: cover;
  background-position: center;
}

/* 全宽流式：两栏按比例分配，无定宽容器、无居中卡片 */
.lg-shell {
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(380px, 0.85fr);
}

/* ---------- 左栏：品牌与事实 ---------- */
.lg-aside {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  gap: var(--ui-s6);
  min-width: 0;
  padding: clamp(24px, 4vw, 56px);
  background: var(--ui-raised);
}
.lg-aside__body { min-width: 0; }

.lg-brand { display: flex; align-items: center; gap: var(--ui-s2); min-width: 0; }
.lg-brand__mark {
  width: 28px;
  height: 28px;
  flex: 0 0 28px;
  display: grid;
  place-items: center;
  border-radius: var(--ui-r-sm);
  background: var(--ui-primary);
  color: var(--ui-on-primary);
  font-size: var(--ui-fs-14);
  font-weight: 700;
}
.lg-brand__name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: var(--ui-fs-16);
  font-weight: 600;
  letter-spacing: -0.01em;
}

.lg-headline {
  margin-top: clamp(24px, 5vh, 56px);
  font-size: clamp(22px, 2.6vw, 30px);
  font-weight: 600;
  line-height: 1.35;
  letter-spacing: -0.02em;
  text-wrap: pretty;
}
.lg-lede {
  margin-top: var(--ui-s3);
  max-width: 42ch;
  font-size: var(--ui-fs-13);
  line-height: 1.9;
  color: var(--ui-ink-2);
}

.lg-facts {
  list-style: none;
  margin: clamp(20px, 4vh, 40px) 0 0;
  padding: 0;
  display: grid;
  gap: var(--ui-s3);
}
.lg-facts li {
  display: flex;
  align-items: center;
  gap: var(--ui-s2);
  font-size: var(--ui-fs-13);
  color: var(--ui-ink-2);
}
.lg-facts :deep(svg) { flex: 0 0 auto; font-size: 14px; color: var(--ui-ink-3); }

.lg-aside__foot { font-size: var(--ui-fs-11); color: var(--ui-ink-4); }

/* ---------- 右栏：登录面板 ---------- */
.lg-main {
  display: flex;
  flex-direction: column;
  justify-content: center;
  min-width: 0;
  padding: clamp(24px, 4vw, 56px);
  background: var(--ui-panel);
  border-left: 1px solid var(--ui-line);
}
.lg-main__inner {
  width: 100%;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--ui-s5);
}

.lg-head__title { font-size: var(--ui-fs-20); font-weight: 600; letter-spacing: -0.01em; }
.lg-head__desc { margin-top: 4px; font-size: var(--ui-fs-13); color: var(--ui-ink-3); }

.lg-label { display: inline-flex; align-items: center; gap: 5px; }
.lg-label :deep(svg) { font-size: 12px; color: var(--ui-ink-3); }

/* ---------- 扫码登录 ---------- */
.lg-qr {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--ui-s3);
}
.lg-qr__box {
  position: relative;
  display: grid;
  place-items: center;
  min-width: 212px;
  min-height: 212px;
  padding: 12px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-r-md);
  background: #fff;
  line-height: 0;
}
.lg-qr__code { display: grid; place-items: center; }
.lg-qr__code.is-scanned { filter: blur(4px); opacity: 0.35; }
.lg-qr__mask {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: #11151c;
  font-size: var(--ui-fs-13);
  font-weight: 600;
  line-height: 1.4;
}
.lg-qr__mask-icon { font-size: 26px; }
.lg-qr__tip { text-align: center; }

/* ---------- 第三方登录 ---------- */
.lg-oauth {
  display: flex;
  flex-direction: column;
  gap: var(--ui-s3);
  padding-top: var(--ui-s4);
  border-top: 1px solid var(--ui-line);
}
.lg-oauth__label { font-size: var(--ui-fs-12); color: var(--ui-ink-3); }
.lg-oauth__btns { display: flex; flex-wrap: wrap; gap: var(--ui-s2); }
.lg-oauth__btns > * { flex: 1 1 160px; }

.lg-foot {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-top: var(--ui-s4);
  border-top: 1px solid var(--ui-line);
  font-size: var(--ui-fs-12);
  line-height: 1.7;
  color: var(--ui-ink-3);
}
.lg-foot strong { color: var(--ui-ink-2); font-weight: 600; }

@media (max-width: 900px) {
  .lg-shell { grid-template-columns: minmax(0, 1fr); }
  .lg-aside { display: none; }
  .lg-main { border-left: 0; }
}
</style>
