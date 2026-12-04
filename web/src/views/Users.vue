<template>
  <div class="ui-page">
    <header class="ui-page__head">
      <div>
        <h1 class="ui-page__title">用户列表</h1>
        <p class="ui-page__desc">
          三角色 RBAC：admin 全部权限 · operator 可操作全部功能 · viewer 只读且禁用终端
        </p>
      </div>
      <div class="ui-page__actions">
        <UiButton size="sm" :icon="Reload" @click="load">刷新</UiButton>
        <UiButton size="sm" type="primary" :icon="PlusOutlined" @click="openCreate">新建用户</UiButton>
      </div>
    </header>

    <UiAlert tone="neutral" title="防自锁保护">
      不能修改自身角色、禁用或删除自身，以保护最后一个可用管理员。
    </UiAlert>

    <UiPanel flush>
      <UiTable
        :data="users"
        :loading="loading"
        empty-title="暂无用户"
        empty-description="新建用户后即可在此管理其角色与状态"
      >
        <UiColumn prop="id" label="ID" :width="70">
          <template #default="{ row }"><span class="ui-mono">{{ row.id }}</span></template>
        </UiColumn>
        <UiColumn prop="username" label="用户名" :min-width="180">
          <template #default="{ row }">
            <span class="ui-row ui-row--tight">
              <b>{{ row.username }}</b>
              <UiChip v-if="row.username === auth.username" tone="primary">当前账号</UiChip>
            </span>
          </template>
        </UiColumn>
        <UiColumn label="角色" :width="120">
          <template #default="{ row }">
            <UiStatusPill :label="roleLabel(row.role)" :tone="roleTone(row.role)" :dot="false" />
          </template>
        </UiColumn>
        <UiColumn label="状态" :width="110">
          <template #default="{ row }">
            <UiStatusPill :label="row.disabled ? '已禁用' : '正常'" :tone="row.disabled ? 'danger' : 'ok'" />
          </template>
        </UiColumn>
        <UiColumn label="创建时间" :width="180">
          <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.created_at) }}</span></template>
        </UiColumn>
        <UiColumn label="操作" :width="150" align="right">
          <template #default="{ row }">
            <span class="ui-row ui-row--tight" style="justify-content: flex-end">
              <UiButton type="text" size="sm" @click="openEdit(row)">编辑</UiButton>
              <UiButton
                type="danger-ghost"
                size="sm"
                :disabled="row.username === auth.username"
                @click="del(row)"
              >
                删除
              </UiButton>
            </span>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <UiModal
      v-model:open="dlg"
      :title="form.id ? `编辑 - ${form.username}` : '新建用户'"
      :width="480"
      ok-text="保存"
      cancel-text="取消"
      :confirm-loading="saving"
      @ok="save"
    >
      <UiForm>
        <UiFormItem label="用户名" required :error="errors.username">
          <UiInput
            v-model="form.username"
            :disabled="!!form.id"
            :error="!!errors.username"
            placeholder="2-32 位字母/数字/下划线"
          />
        </UiFormItem>
        <UiFormItem
          :label="form.id ? '重置密码' : '密码'"
          :required="!form.id"
          :error="errors.password"
          :help="form.id ? '留空则保持原密码不变' : ''"
        >
          <UiInputPassword
            v-model="form.password"
            :error="!!errors.password"
            :placeholder="form.id ? '留空则不修改' : '至少 8 位'"
          />
        </UiFormItem>
        <UiFormItem
          label="角色"
          :help="form.username === auth.username ? '不能修改自身角色' : ''"
        >
          <UiSelect
            v-model="form.role"
            style="width: 100%"
            :options="ROLE_OPTIONS"
            :disabled="form.username === auth.username"
          />
        </UiFormItem>
        <UiFormItem v-if="form.id" label="禁用" help="禁用后该账号无法登录">
          <UiSwitch v-model:checked="form.disabled" :disabled="form.username === auth.username" />
        </UiFormItem>
      </UiForm>
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { toast, confirmBox } from '../ui/feedback'
import { Reload, PlusOutlined } from '../ui/icons'
import api from '../api'
import { fmtTime } from '../utils'
import { useAuth } from '../stores/auth'

const auth = useAuth()
const users = ref<any[]>([])
const loading = ref(false)
const dlg = ref(false)
const saving = ref(false)

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

const roleMap: Record<string, string> = { admin: '管理员', operator: '操作员', viewer: '只读' }
const roleLabel = (r: string) => roleMap[r] || r
const ROLE_TONE: Record<string, Tone> = { admin: 'danger', operator: 'info', viewer: 'neutral' }
const roleTone = (r: string): Tone => ROLE_TONE[r] || 'neutral'

const ROLE_OPTIONS = [
  { label: 'admin — 全部权限', value: 'admin' },
  { label: 'operator — 可操作全部功能', value: 'operator' },
  { label: 'viewer — 只读', value: 'viewer' }
]

const emptyForm = () => ({ id: 0, username: '', password: '', role: 'operator', disabled: false })
const form = reactive(emptyForm())
const errors = reactive({ username: '', password: '' })

async function load() {
  loading.value = true
  try {
    users.value = (await api.get('/users')) as any
  } finally {
    loading.value = false
  }
}

function clearErrors() {
  errors.username = ''
  errors.password = ''
}

function openCreate() {
  Object.assign(form, emptyForm())
  clearErrors()
  dlg.value = true
}

function openEdit(row: any) {
  Object.assign(form, emptyForm(), {
    id: row.id, username: row.username, role: row.role, disabled: !!row.disabled, password: ''
  })
  clearErrors()
  dlg.value = true
}

/** 只拦必填（不做长度/字符集校验），其余交给后端校验 */
function validate(): boolean {
  errors.username = !form.id && !form.username.trim() ? '请输入用户名' : ''
  errors.password = !form.id && !form.password ? '请输入密码' : ''
  return !errors.username && !errors.password
}

async function save() {
  if (!validate()) return
  saving.value = true
  try {
    if (form.id) {
      const payload: any = { role: form.role, disabled: form.disabled }
      if (form.password) payload.password = form.password
      await api.put(`/users/${form.id}`, payload)
    } else {
      await api.post('/users', { username: form.username, password: form.password, role: form.role })
    }
    dlg.value = false
    toast.success('已保存')
    load()
  } finally {
    saving.value = false
  }
}

async function del(row: any) {
  try {
    await confirmBox({
      title: '删除用户',
      content: `确认删除用户「${row.username}」？其会话将立即失效`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/users/${row.id}`)
  toast.success('已删除')
  load()
}

onMounted(load)
</script>
