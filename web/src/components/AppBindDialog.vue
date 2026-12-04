<template>
  <UiModal
    :open="open"
    title="绑定 APP"
    :width="460"
    :show-footer="false"
    @update:open="emit('update:open', $event)"
  >
    <div class="bind">
      <!-- 状态条：当前阶段 + 手动刷新 -->
      <div class="ui-row ui-row--between">
        <UiStatusPill :label="statusLabel" :tone="statusTone" :pulse="phase === 'pending'" />
        <UiButton size="sm" :loading="busy" @click="load">刷新状态</UiButton>
      </div>

      <!-- 未生成密钥 -->
      <template v-if="!st.enabled">
        <UiAlert tone="neutral">
          生成绑定密钥后，用 APP 扫码或手动输入即可绑定（免账号密码，直接登录）。
        </UiAlert>
        <UiButton type="primary" :loading="busy" @click="generate">生成绑定密钥</UiButton>
      </template>

      <!-- 重新绑定中：旧设备会话已吊销 -->
      <template v-else-if="st.bound && rebinding">
        <div class="bind-qr">
          <QrcodeVue v-if="qrText" :value="qrText" :width="200" error-correction-level="M" />
          <UiSpin v-else size="lg" />
        </div>
        <UiAlert tone="warn">已生成新密钥并吊销旧设备会话——用 APP 重新扫码即绑定到新设备。</UiAlert>
        <div class="ui-row ui-row--end">
          <UiButton size="sm" type="primary" :disabled="!qrText" @click="copyBind">复制绑定信息</UiButton>
        </div>
        <UiCodeBlock v-if="keyFull" :content="keyFull" label="绑定密钥" />
      </template>

      <!-- 已生成：显示二维码 + 轮询绑定状态 -->
      <template v-else>
        <div class="bind-qr">
          <QrcodeVue v-if="qrText" :value="qrText" :width="200" error-correction-level="M" />
          <UiSpin v-else size="lg" />
        </div>

        <template v-if="!st.bound">
          <p class="ui-hint">
            手机 APP：打开寒语馨面板 APP → 扫一扫，自动绑定并登录<br />（密钥长期有效，绑定后此码不再变化）
          </p>

          <!-- Windows 桌面客户端：无摄像头扫码，粘贴二维码文本内容导入 -->
          <div class="bind-pc">
            <p class="ui-hint">
              <b>Windows 桌面客户端：</b>打开客户端 → 添加面板 → 「导入」，粘贴下方内容自动填地址与安全入口
            </p>
            <UiButton size="sm" type="primary" :disabled="!qrText" @click="copyBind">复制绑定信息</UiButton>
          </div>
        </template>

        <!-- 已绑定：自动回调完成，不再刷新二维码 -->
        <template v-else>
          <UiAlert tone="ok" title="绑定成功">APP 已绑定本面板，打开 APP 即可免密使用</UiAlert>
          <UiDescriptions>
            <UiDescriptionsItem label="已绑定设备">{{ st.device_name || 'APP' }}</UiDescriptionsItem>
            <UiDescriptionsItem label="绑定时间">{{ st.bound_at || '—' }}</UiDescriptionsItem>
          </UiDescriptions>
          <div class="ui-row ui-row--end">
            <UiPopconfirm
              title="将解绑当前设备并吊销其会话，确定？"
              ok-text="解绑"
              cancel-text="取消"
              danger
              @confirm="doUnbind"
            >
              <UiButton type="danger" :loading="busy">取消绑定</UiButton>
            </UiPopconfirm>
            <UiButton :loading="busy" @click="startRebind">重新绑定设备</UiButton>
          </div>
          <p class="ui-hint">重新绑定会生成新密钥并吊销旧设备会话，用 APP 重新扫码即可切换到新设备。</p>
        </template>

        <div class="bind-key">
          <div class="ui-row ui-row--between">
            <span class="ui-hint">绑定密钥</span>
            <span class="ui-row ui-row--tight">
              <code class="ui-mono bind-key__mask">{{ keyMask }}</code>
              <UiButton v-if="!revealed" type="text" size="sm" @click="revealed = true">显示</UiButton>
              <UiButton v-else type="text" size="sm" @click="revealed = false">隐藏</UiButton>
            </span>
          </div>
          <UiCodeBlock v-if="revealed && keyFull" :content="keyFull" label="绑定密钥（完整）" />
        </div>
      </template>
    </div>
  </UiModal>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import QrcodeVue from 'vue-qrcode'
import api from '../api'
import { toast } from '../ui/feedback'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ (e: 'update:open', value: boolean): void }>()

const st = ref<any>({ enabled: false, bound: false })
const bindInfo = ref<any>(null)
const keyFull = ref('')
const rebinding = ref(false)
const revealed = ref(false)
const busy = ref(false)
let poll: ReturnType<typeof setInterval> | undefined

const qrText = computed(() => {
  if (!bindInfo.value || !keyFull.value) return ''
  return `hanyuxin://bind?v=1&host=${encodeURIComponent(bindInfo.value.host)}&entrance=${encodeURIComponent(bindInfo.value.entrance)}&key=${keyFull.value}&name=${encodeURIComponent(bindInfo.value.host)}`
})
const keyMask = computed(() => keyFull.value ? keyFull.value.slice(0, 8) + '••••••••' : '—')

type Phase = 'idle' | 'pending' | 'rebind' | 'bound'
const phase = computed<Phase>(() => {
  if (!st.value.enabled) return 'idle'
  if (st.value.bound) return rebinding.value ? 'rebind' : 'bound'
  return 'pending'
})
const PHASE_LABEL: Record<Phase, string> = {
  idle: '未生成密钥',
  pending: '等待扫码绑定',
  rebind: '等待重新绑定',
  bound: '已绑定'
}
const statusLabel = computed(() => PHASE_LABEL[phase.value])
const statusTone = computed<'ok' | 'warn' | 'neutral'>(() =>
  phase.value === 'bound' ? 'ok' : phase.value === 'idle' ? 'neutral' : 'warn'
)

// copyBind 复制绑定二维码文本（hanyuxin://bind?...），供 Windows 桌面客户端「导入」粘贴。
async function copyBind() {
  if (!qrText.value) return
  try {
    await navigator.clipboard.writeText(qrText.value)
    toast.success('已复制绑定信息，在 Windows 客户端「添加面板 → 导入」中粘贴即可')
  } catch {
    toast.error('复制失败，请改用「显示」绑定密钥手动录入')
  }
}

async function load() {
  try {
    st.value = (await api.get('/auth/bind/status')) as any
  } catch { /* 保持 */ }
}

async function loadBindInfo() {
  try {
    bindInfo.value = (await api.get('/auth/app-bind')) as any
  } catch { /* 保持 */ }
}

async function doUnbind() {
  busy.value = true
  try {
    await api.post('/auth/bind/unbind')
    keyFull.value = ''
    revealed.value = false
    await load()
  } finally {
    busy.value = false
  }
}

async function startRebind() {
  rebinding.value = true
  busy.value = true
  try {
    const d: any = await api.post('/auth/bind/generate')
    keyFull.value = d.key
    revealed.value = true
    await load()
  } finally {
    busy.value = false
  }
}

async function generate() {
  busy.value = true
  try {
    const d: any = await api.post('/auth/bind/generate')
    keyFull.value = d.key
    revealed.value = true
    await load()
    loadBindInfo()
  } finally {
    busy.value = false
  }
}

async function unbind() {
  busy.value = true
  try {
    await api.post('/auth/bind/unbind')
    keyFull.value = ''
    revealed.value = false
    await load()
  } finally {
    busy.value = false
  }
}

defineExpose({ generate, unbind })

function stopPoll() {
  if (poll) {
    clearInterval(poll)
    poll = undefined
  }
}

watch(() => props.open, (v) => {
  if (v) {
    load()
    loadBindInfo()
    // 绑定状态轮询（2s）：bound=true 时自动回调完成
    stopPoll()
    poll = setInterval(async () => {
      try {
        const d: any = await api.get('/auth/bind/status')
        st.value = d
        if (d.bound) {
          stopPoll()
          rebinding.value = false
        }
      } catch { /* 忽略瞬时错误 */ }
    }, 2000)
  } else {
    stopPoll()
  }
})
onUnmounted(stopPoll)
</script>

<style scoped>
.bind {
  display: flex;
  flex-direction: column;
  gap: var(--ui-s3);
  min-width: 0;
}
.bind-qr {
  align-self: center;
  display: grid;
  place-items: center;
  min-width: 224px;
  min-height: 224px;
  padding: 12px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-r-md);
  background: #fff;
  line-height: 0;
}
.bind-pc {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--ui-s2);
  padding-top: var(--ui-s3);
  border-top: 1px dashed var(--ui-line);
}
.bind-key {
  display: flex;
  flex-direction: column;
  gap: var(--ui-s2);
  padding-top: var(--ui-s3);
  border-top: 1px solid var(--ui-line);
}
.bind-key__mask {
  font-size: var(--ui-fs-12);
  color: var(--ui-ink-2);
}
</style>
