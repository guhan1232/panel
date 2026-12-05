import { Chip } from '@heroui/react/chip'
import { Switch } from '@heroui/react/switch'
import { Pencil, Plus, RefreshCw, Trash2 } from '../../app/icons'
import { Alert, Button, DataTable, Dialog, FormField, Input, PageHeader, Panel, PasswordInput, SelectField, StatusPill, type DataTableColumn } from '../../components/kit'
import { fmtTime } from '../../utils'
import { roleLabels, roleOptions, roleTones, useUsersModel, type UserRow } from './useUsersModel'

export default function UsersPage() {
  const model = useUsersModel()
  const columns: DataTableColumn<UserRow>[] = [
    { key: 'id', header: 'ID', width: 70, cell: (row) => <span className="font-mono">{row.id}</span> },
    {
      key: 'username', header: '用户名', cell: (row) => (
        <div className="flex items-center gap-2"><b>{row.username}</b>{row.username === model.auth.username ? <Chip color="accent" size="sm">当前账号</Chip> : null}</div>
      )
    },
    { key: 'role', header: '角色', width: 120, cell: (row) => <StatusPill label={roleLabels[row.role] || row.role} tone={roleTones[row.role] || 'neutral'} /> },
    { key: 'disabled', header: '状态', width: 110, cell: (row) => <StatusPill label={row.disabled ? '已禁用' : '正常'} tone={row.disabled ? 'danger' : 'ok'} /> },
    { key: 'created', header: '创建时间', width: 180, cell: (row) => <span className="font-mono">{fmtTime(row.created_at)}</span> },
    {
      key: 'actions', header: '操作', width: 150, align: 'end', cell: (row) => (
        <div className="flex justify-end gap-1">
          <Button type="text" size="sm" icon={Pencil} onClick={() => model.openEdit(row)}>编辑</Button>
          <Button type="danger-ghost" size="sm" icon={Trash2} disabled={row.username === model.auth.username} onClick={() => void model.del(row)}>删除</Button>
        </div>
      )
    }
  ]

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="用户列表"
        description="三角色 RBAC：admin 全部权限 · operator 可操作全部功能 · viewer 只读且禁用终端"
        actions={<><Button size="sm" icon={RefreshCw} onClick={model.reload}>刷新</Button><Button size="sm" type="primary" icon={Plus} onClick={model.openCreate}>新建用户</Button></>}
      />
      <Alert tone="neutral" title="防自锁保护">不能修改自身角色、禁用或删除自身，以保护最后一个可用管理员。</Alert>
      <Panel flush>
        <DataTable columns={columns} rows={model.users} rowKey={(row) => String(row.id)} loading={model.loading} emptyTitle="暂无用户" emptyDescription="新建用户后即可在此管理其角色与状态" ariaLabel="用户列表" />
      </Panel>

      <Dialog
        open={model.open}
        onOpenChange={model.setOpen}
        title={model.form.id ? `编辑 - ${model.form.username}` : '新建用户'}
        width={480}
        okText="保存"
        confirmLoading={model.saving}
        onOk={() => void model.save()}
      >
        <div className="flex flex-col gap-4">
          <FormField label="用户名" required error={model.errors.username}>
            <Input value={model.form.username} onChange={(value) => model.updateForm('username', value)} disabled={!!model.form.id} error={!!model.errors.username} placeholder="2-32 位字母/数字/下划线" />
          </FormField>
          <FormField label={model.form.id ? '重置密码' : '密码'} required={!model.form.id} error={model.errors.password} help={model.form.id ? '留空则保持原密码不变' : ''}>
            <PasswordInput value={model.form.password} onChange={(value) => model.updateForm('password', value)} error={!!model.errors.password} placeholder={model.form.id ? '留空则不修改' : '至少 8 位'} />
          </FormField>
          <FormField label="角色" help={model.form.username === model.auth.username ? '不能修改自身角色' : ''}>
            <SelectField options={roleOptions} value={model.form.role} onChange={(value) => model.updateForm('role', Array.isArray(value) ? '' : value)} disabled={model.form.username === model.auth.username} />
          </FormField>
          {model.form.id ? (
            <FormField label="禁用" help="禁用后该账号无法登录">
              <Switch isSelected={model.form.disabled} onChange={(value) => model.updateForm('disabled', value)} isDisabled={model.form.username === model.auth.username}>
                <Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>禁用账号</Switch.Content>
              </Switch>
            </FormField>
          ) : null}
        </div>
      </Dialog>
    </main>
  )
}
