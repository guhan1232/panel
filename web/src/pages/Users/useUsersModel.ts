import { useEffect, useState } from 'react'
import api from '../../api'
import { authStore } from '../../app/stores/auth'
import { useStore } from '../../app/stores/react'
import { confirmBox, toast } from '../../feedback'

export interface UserRow {
  id: number
  username: string
  role: string
  disabled: boolean
  created_at: string
}

export interface UserForm {
  id: number
  username: string
  password: string
  role: string
  disabled: boolean
}

const emptyForm = (): UserForm => ({ id: 0, username: '', password: '', role: 'operator', disabled: false })

export const roleOptions = [
  { label: 'admin — 全部权限', value: 'admin' },
  { label: 'operator — 可操作全部功能', value: 'operator' },
  { label: 'viewer — 只读', value: 'viewer' }
]
export const roleLabels: Record<string, string> = { admin: '管理员', operator: '操作员', viewer: '只读' }
export const roleTones: Record<string, 'ok' | 'warn' | 'danger' | 'info' | 'neutral'> = { admin: 'danger', operator: 'info', viewer: 'neutral' }

export function useUsersModel() {
  const auth = useStore(authStore)
  const [users, setUsers] = useState<UserRow[]>([])
  const [loading, setLoading] = useState(false)
  const [open, setOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [form, setForm] = useState<UserForm>(emptyForm)
  const [errors, setErrors] = useState({ username: '', password: '' })

  const load = async () => {
    setLoading(true)
    try {
      setUsers(await api.get('/users') as UserRow[])
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    const timer = window.setTimeout(() => void load(), 0)
    return () => window.clearTimeout(timer)
  }, [])

  const updateForm = <K extends keyof UserForm>(key: K, value: UserForm[K]) => setForm((current) => ({ ...current, [key]: value }))

  const openCreate = () => {
    setForm(emptyForm())
    setErrors({ username: '', password: '' })
    setOpen(true)
  }

  const openEdit = (row: UserRow) => {
    setForm({ id: row.id, username: row.username, role: row.role, disabled: !!row.disabled, password: '' })
    setErrors({ username: '', password: '' })
    setOpen(true)
  }

  const save = async () => {
    const nextErrors = {
      username: !form.id && !form.username.trim() ? '请输入用户名' : '',
      password: !form.id && !form.password ? '请输入密码' : ''
    }
    setErrors(nextErrors)
    if (nextErrors.username || nextErrors.password) return
    setSaving(true)
    try {
      if (form.id) {
        const payload: any = { role: form.role, disabled: form.disabled }
        if (form.password) payload.password = form.password
        await api.put(`/users/${form.id}`, payload)
      } else {
        await api.post('/users', { username: form.username, password: form.password, role: form.role })
      }
      setOpen(false)
      toast.success('已保存')
      void load()
    } finally {
      setSaving(false)
    }
  }

  const del = async (row: UserRow) => {
    try {
      await confirmBox({ title: '删除用户', content: `确认删除用户「${row.username}」？其会话将立即失效`, okText: '删除', danger: true })
    } catch {
      return
    }
    await api.delete(`/users/${row.id}`)
    toast.success('已删除')
    void load()
  }

  return {
    auth,
    users,
    loading,
    open,
    saving,
    form,
    errors,
    setOpen,
    updateForm,
    openCreate,
    openEdit,
    save,
    del,
    reload: load
  }
}
