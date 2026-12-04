<template>
  <div class="ui-page">
    <header class="ui-page__head">
      <div>
        <h1 class="ui-page__title">通知与备份存储</h1>
        <p class="ui-page__desc">邮件 / IM Webhook 告警通道，以及计划任务备份的远端对象存储</p>
      </div>
    </header>

    <UiPanel title="邮件通知 (SMTP)" description="计划任务失败、证书到期等告警通过邮件送达" :icon="Bell">
      <template #actions>
        <span class="ui-row ui-row--tight">
          <UiSwitch v-model:checked="email.enabled" size="sm" aria-label="启用邮件通知" />
          <span class="ui-hint">启用</span>
        </span>
      </template>

      <UiForm>
        <div class="ui-grid ui-grid--3">
          <UiFormItem label="SMTP 服务器">
            <UiInput v-model="email.host" placeholder="smtp.example.com" />
          </UiFormItem>
          <UiFormItem label="端口">
            <UiInputNumber v-model="email.port" :min="1" />
          </UiFormItem>
          <UiFormItem label="SSL(465)">
            <UiSwitch v-model:checked="email.ssl" aria-label="SSL" />
          </UiFormItem>
        </div>
        <div class="ui-grid ui-grid--2">
          <UiFormItem label="账号">
            <UiInput v-model="email.user" />
          </UiFormItem>
          <UiFormItem label="密码/授权码">
            <UiInputPassword v-model="email.pass" placeholder="QQ邮箱请填授权码" />
          </UiFormItem>
        </div>
        <div class="ui-grid ui-grid--2">
          <UiFormItem label="发件人">
            <UiInput v-model="email.from" placeholder="留空则使用账号" />
          </UiFormItem>
          <UiFormItem label="收件人" help="多个用英文逗号分隔">
            <UiInput v-model="email.toStr" placeholder="多个用英文逗号分隔" />
          </UiFormItem>
        </div>
      </UiForm>

      <template #footer>
        <div class="ui-row ui-row--end ui-grow">
          <UiButton :loading="busy === 'email-test'" @click="test('email')">发送测试邮件</UiButton>
          <UiButton type="primary" :loading="busy === 'email'" @click="saveEmail">保存</UiButton>
        </div>
      </template>
    </UiPanel>

    <UiPanel title="IM Webhook 通知" description="钉钉 / 企业微信 / 飞书 / 通用 JSON" :icon="ApiOutlined">
      <template #actions>
        <span class="ui-row ui-row--tight">
          <UiSwitch v-model:checked="hook.enabled" size="sm" aria-label="启用 Webhook 通知" />
          <span class="ui-hint">启用</span>
        </span>
      </template>

      <UiForm>
        <div class="ui-grid ui-grid--2">
          <UiFormItem label="类型">
            <UiSelect v-model="hook.type" style="width: 100%" :options="HOOK_TYPES" />
          </UiFormItem>
          <UiFormItem v-if="hook.type === 'telegram'" label="Chat ID">
            <UiInput v-model="hook.chat_id" placeholder="目标 chat_id（个人或群组）" />
          </UiFormItem>
        </div>
        <UiFormItem label="Webhook URL">
          <UiTextarea v-model="hook.url" :rows="2" />
        </UiFormItem>
      </UiForm>

      <template #footer>
        <div class="ui-row ui-row--end ui-grow">
          <UiButton :loading="busy === 'webhook-test'" @click="test('webhook')">发送测试消息</UiButton>
          <UiButton type="primary" :loading="busy === 'webhook'" @click="saveHook">保存</UiButton>
        </div>
      </template>
    </UiPanel>

    <UiPanel title="S3 兼容对象存储" description="计划任务备份可同时归档到远端桶" :icon="CloudServerOutlined">
      <template #actions>
        <span class="ui-row ui-row--tight">
          <UiSwitch v-model:checked="s3.enabled" size="sm" aria-label="启用对象存储" />
          <span class="ui-hint">启用</span>
        </span>
      </template>

      <UiForm>
        <div class="ui-grid ui-grid--2">
          <UiFormItem label="Endpoint">
            <UiInput v-model="s3.endpoint" placeholder="cos.ap-guangzhou.myqcloud.com" />
          </UiFormItem>
          <UiFormItem label="桶名">
            <UiInput v-model="s3.bucket" />
          </UiFormItem>
        </div>
        <div class="ui-grid ui-grid--2">
          <UiFormItem label="AccessKey">
            <UiInput v-model="s3.access_key" />
          </UiFormItem>
          <UiFormItem label="SecretKey">
            <UiInputPassword v-model="s3.secret_key" />
          </UiFormItem>
        </div>
        <div class="ui-grid ui-grid--2">
          <UiFormItem label="HTTPS">
            <UiSwitch v-model:checked="s3.use_ssl" aria-label="HTTPS" />
          </UiFormItem>
          <UiFormItem label="前缀">
            <UiInput v-model="s3.prefix" placeholder="backups/" />
          </UiFormItem>
        </div>
      </UiForm>

      <template #footer>
        <div class="ui-row ui-row--end ui-grow">
          <UiButton :loading="busy === 's3-test'" @click="testS3">测试连通性</UiButton>
          <UiButton type="primary" :loading="busy === 's3'" @click="saveS3">保存</UiButton>
        </div>
      </template>
    </UiPanel>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { toast } from '../ui/feedback'
import { Bell, ApiOutlined, CloudServerOutlined } from '../ui/icons'
import api from '../api'

const email = reactive<any>({ enabled: false, host: '', port: 465, ssl: true, user: '', pass: '', from: '', toStr: '' })
const hook = reactive<any>({ enabled: false, type: 'dingtalk', url: '', chat_id: '' })
const s3 = reactive<any>({ enabled: false, endpoint: '', access_key: '', secret_key: '', bucket: '', use_ssl: true, prefix: 'backups/' })

const HOOK_TYPES = [
  { label: '钉钉', value: 'dingtalk' },
  { label: '企业微信', value: 'wecom' },
  { label: '飞书', value: 'feishu' },
  { label: '通用 JSON', value: 'generic' },
  { label: 'Server酱（URL 填 SendKey 接口地址）', value: 'serverchan' },
  { label: 'Bark（URL 填 API 前缀，如 https://api.day.app/你的Key）', value: 'bark' },
  { label: 'Telegram Bot', value: 'telegram' }
]

/** 同一时刻只允许一个保存/测试在途，避免重复提交 */
const busy = ref('')

async function run(key: string, fn: () => Promise<void>) {
  if (busy.value) return
  busy.value = key
  try {
    await fn()
  } finally {
    busy.value = ''
  }
}

async function load() {
  const cfg: any = await api.get('/notify/config')
  Object.assign(email, cfg.email, { toStr: (cfg.email.to || []).join(',') })
  Object.assign(hook, cfg.webhook)
  const s: any = await api.get('/s3/config')
  Object.assign(s3, s)
}

async function doSaveEmail() {
  const { toStr, ...rest } = email
  await api.post('/notify/email', { ...rest, to: toStr.split(/[,;\s]+/).filter(Boolean) })
  toast.success('已保存')
}

async function doSaveHook() {
  await api.post('/notify/webhook', { ...hook })
  toast.success('已保存')
}

async function doSaveS3() {
  await api.post('/s3/config', { ...s3 })
  toast.success('已保存')
}

function saveEmail() {
  return run('email', doSaveEmail)
}

function saveHook() {
  return run('webhook', doSaveHook)
}

function saveS3() {
  return run('s3', doSaveS3)
}

function test(channel: 'email' | 'webhook') {
  return run(`${channel}-test`, async () => {
    // 测试前先落盘对应通道的配置，保证测的是当前表单内容
    if (channel === 'email') await doSaveEmail()
    else await doSaveHook()
    await api.post('/notify/test', { channel })
    toast.success('发送成功，请查收')
  })
}

function testS3() {
  return run('s3-test', async () => {
    await doSaveS3()
    await api.post('/s3/test')
    toast.success('桶连接正常')
  })
}

onMounted(load)
</script>
