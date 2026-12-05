import {
  Alert, Button, CodeBlock, DataTable, Descriptions, Dialog, EmptyState, FormField, Input, PasswordInput,
  SelectField, StatusPill, TextAreaField, type DataTableColumn
} from '../../components/kit'
import { genPass, netDriverOptions, type DockerStoreModel } from './useDockerStoreModel'
import { Chip } from './bits'

export function LogDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.logDlg}
      title={`日志 - ${model.logName}`}
      width={860}
      showFooter={false}
      onOpenChange={model.setLogDlg}
    >
      <CodeBlock code={model.logContent} language={`${model.logName} / logs`} className="max-h-[60vh]" />
    </Dialog>
  )
}

export function PullDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.pullDlg}
      title={`拉取镜像 - ${model.pullImageName}`}
      width={720}
      showFooter={false}
      onOpenChange={model.setPullDlg}
    >
      <CodeBlock code={model.pullOutput} language={`${model.pullImageName} / pull`} className="max-h-[60vh]" />
    </Dialog>
  )
}

export function ComposeDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.composeDlg}
      title={`编排编辑 - ${model.composeName}`}
      width={860}
      okText="保存并应用"
      confirmLoading={model.composeSaving}
      onOpenChange={model.setComposeDlg}
      onOk={() => void model.saveCompose()}
    >
      <div className="flex min-w-0 flex-col gap-3">
        <Alert tone="warn">保存后立即执行 docker compose up -d 应用变更，可能重建容器。</Alert>
        <TextAreaField value={model.composeContent} onChange={model.setComposeContent} rows={20} className="font-mono text-xs" />
      </div>
    </Dialog>
  )
}

export function CredDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.credDlg}
      title={`账号密码 - ${model.credName}`}
      width={640}
      showFooter={false}
      onOpenChange={model.setCredDlg}
    >
      <div className="flex min-w-0 flex-col gap-3">
        <Alert tone="neutral">
          部署时预设的账号密码。修改密码会同步到应用内并写回面板记录；数据库密码仅更新面板记录与 compose，需重启容器生效。
        </Alert>
        <div className="flex flex-col">
          {model.credItems.map((it: any) => (
            <div key={it.key} className="flex items-baseline justify-between gap-4 border-b border-separator py-2 text-sm last:border-b-0">
              <span className="shrink-0 text-xs text-muted">
                {it.label}
                {it.sensitive ? <span className="text-muted">（敏感）</span> : null}
              </span>
              <span className="flex items-center justify-end gap-2">
                <span className="font-mono text-sm [overflow-wrap:anywhere]">
                  {it.sensitive && !model.credRevealed ? '••••••••••••' : it.value}
                </span>
                <Button type="text" size="sm" onClick={() => model.copyCred(it.value)}>复制</Button>
                <Button type="text" size="sm" onClick={() => model.openEditCred(it)}>修改</Button>
              </span>
            </div>
          ))}
          <div className="flex items-baseline justify-between gap-4 py-2 text-sm">
            <span className="shrink-0 text-xs text-muted">整体显示</span>
            <span className="flex items-center justify-end gap-2">
              <span className="text-xs text-muted">{model.credRevealed ? '明文' : '打码'}</span>
              <input
                type="checkbox"
                checked={model.credRevealed}
                aria-label="明文显示敏感凭据"
                onChange={(event) => model.setCredRevealed(event.target.checked)}
              />
            </span>
          </div>
        </div>
      </div>
    </Dialog>
  )
}

export function CredEditDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.credEditDlg}
      title="修改密码"
      okText="确定"
      cancelText="取消"
      onOpenChange={model.setCredEditDlg}
      onOk={() => void model.saveCred()}
    >
      <FormField label={`${model.credEditItem.label}（新值）`}>
        <PasswordInput value={model.credEditValue} onChange={model.setCredEditValue} placeholder="输入新密码" />
        <div className="flex items-center gap-2 pt-2">
          <Button type="text" size="sm" onClick={() => model.setCredEditValue(genPass())}>随机生成</Button>
        </div>
      </FormField>
    </Dialog>
  )
}

export function BackupDialog({ model }: { model: DockerStoreModel }) {
  const columns: DataTableColumn<any>[] = [
    { key: 'file', header: '文件', cell: (row) => <span className="font-mono">{row.file}</span> },
    { key: 'size_str', header: '大小', width: 100, align: 'end', cell: (row) => <span className="font-mono tabular-nums">{row.size_str}</span> },
    { key: 'time', header: '时间', width: 160, cell: (row) => <span className="font-mono tabular-nums">{row.time}</span> },
    {
      key: 'actions', header: '操作', width: 230, align: 'end', cell: (row) => (
        <div className="flex items-center justify-end gap-1">
          <Button type="text" size="sm" onClick={() => model.downloadBackup(row.file)}>下载</Button>
          {model.s3Ready ? (
            <Button type="text" size="sm" loading={model.s3Uploading === row.file} onClick={() => void model.uploadBackup(row.file)}>
              上传 S3
            </Button>
          ) : null}
          <Button type="text" size="sm" onClick={() => void model.restoreBackup(row)}>恢复</Button>
          <span className="text-danger">
            <Button type="text" size="sm" onClick={() => void model.deleteBackup(row.file)}>删除</Button>
          </span>
        </div>
      )
    }
  ]
  return (
    <Dialog
      open={model.backupDlg}
      title={`数据备份 - ${model.backupName}`}
      width={760}
      showFooter={false}
      onOpenChange={model.setBackupDlg}
    >
      <div className="flex min-w-0 flex-col gap-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs text-muted">备份数据目录与存储卷；恢复前自动留存当前数据为回滚点。</span>
          <Button type="primary" size="sm" loading={model.backupCreating} onClick={() => void model.createBackup()}>
            立即备份
          </Button>
        </div>
        <DataTable
          ariaLabel="数据备份"
          columns={columns}
          rows={model.backupRows}
          rowKey={(row) => String(row.file)}
          loading={model.backupLoading}
          emptyTitle="暂无备份"
          emptyDescription="点击「立即备份」创建第一个备份。"
        />
        <Alert tone="warn">恢复会停容器→替换数据→重启容器；恢复前自动留存当前数据（回滚点）。</Alert>
      </div>
    </Dialog>
  )
}

export function UpdateDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.updateDlg}
      title="检查更新输出"
      width={720}
      showFooter={false}
      onOpenChange={model.setUpdateDlg}
    >
      <CodeBlock
        code={model.updateResult?.output || ''}
        language={`${model.updateResult?.name ?? ''} / upgrade`}
        className="max-h-[60vh]"
      />
    </Dialog>
  )
}

export function HistoryDialog({ model }: { model: DockerStoreModel }) {
  const columns: DataTableColumn<any>[] = [
    { key: 'at', header: '时间', width: 180, cell: (row) => <span className="font-mono tabular-nums">{row.at}</span> },
    {
      key: 'changed', header: '结果', cell: (row) => (
        <StatusPill label={row.changed ? '已更新重建' : '已是最新'} tone={row.changed ? 'ok' : 'neutral'} />
      )
    }
  ]
  return (
    <Dialog
      open={model.historyDlg}
      title={`更新历史 - ${model.historyName}`}
      width={560}
      showFooter={false}
      onOpenChange={model.setHistoryDlg}
    >
      <DataTable
        ariaLabel="更新历史"
        columns={columns}
        rows={model.historyRows}
        rowKey={(row, index) => `${row?.at ?? ''}:${index}`}
        emptyTitle="暂无更新记录"
        emptyDescription="点击「检查更新」后此处记录每次更新。"
      />
    </Dialog>
  )
}

export function CustomDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.customDlg}
      title="部署自定义 Compose 应用"
      width={860}
      okText="部署"
      confirmLoading={model.customDeploying}
      onOpenChange={model.setCustomDlg}
      onOk={() => void model.deployCustom()}
    >
      <div className="flex min-w-0 flex-col gap-3">
        <FormField label="实例名称">
          <Input value={model.customName} onChange={model.setCustomName} placeholder="如 my-stack" />
        </FormField>
        <FormField label="Compose YAML">
          <TextAreaField
            value={model.customContent}
            onChange={model.setCustomContent}
            rows={16}
            className="font-mono text-xs"
            placeholder={'services:\n  web:\n    image: nginx:alpine\n    ports:\n      - "8080:80"'}
          />
        </FormField>
      </div>
    </Dialog>
  )
}

export function NetDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.netDlg}
      title="创建 Docker 网络"
      okText="创建"
      cancelText="取消"
      onOpenChange={model.setNetDlg}
      onOk={() => void model.createNetwork()}
    >
      <div className="flex min-w-0 flex-col gap-3">
        <FormField label="网络名称" required>
          <Input value={model.netForm.name} onChange={(value) => model.updateNetForm({ name: value })} placeholder="如 mynet" aria-label="网络名称" />
        </FormField>
        <FormField label="驱动">
          <SelectField
            value={model.netForm.driver}
            options={netDriverOptions}
            ariaLabel="驱动"
            onChange={(value) => model.updateNetForm({ driver: String(value) })}
          />
        </FormField>
      </div>
    </Dialog>
  )
}

export function NetMembersDialog({ model }: { model: DockerStoreModel }) {
  const columns: DataTableColumn<any>[] = [
    { key: 'name', header: '容器', cell: (row) => <b className="font-mono">{row.name}</b> },
    { key: 'ip', header: 'IP', width: 160, cell: (row) => <span className="font-mono">{row.ip || '-'}</span> }
  ]
  return (
    <Dialog
      open={model.netMembersDlg}
      title={`网络成员 - ${model.netMembersName}`}
      width={640}
      showFooter={false}
      onOpenChange={model.setNetMembersDlg}
    >
      <DataTable
        ariaLabel="网络成员"
        columns={columns}
        rows={model.netMembers}
        rowKey={(row) => String(row.name)}
        loading={model.netMembersLoading}
        emptyTitle="该网络没有运行中的成员容器"
      />
    </Dialog>
  )
}

export function VolDetailDialog({ model }: { model: DockerStoreModel }) {
  return (
    <Dialog
      open={model.volDetailDlg}
      title={`存储卷 - ${model.volDetailName}`}
      width={720}
      showFooter={false}
      onOpenChange={model.setVolDetailDlg}
    >
      {model.volDetail ? (
        <Descriptions
          columns={1}
          items={[
            { label: '挂载点', value: <span className="font-mono">{model.volDetail.mountpoint}</span> },
            { label: '驱动', value: model.volDetail.driver },
            {
              label: '占用容器',
              value: (
                <span className="flex flex-wrap items-center gap-1">
                  {(model.volDetail.containers || []).map((c: string) => <Chip key={c}>{c}</Chip>)}
                  {!(model.volDetail.containers || []).length ? <span className="text-muted">无（可安全删除）</span> : null}
                </span>
              )
            }
          ]}
        />
      ) : (
        <EmptyState compact title="暂无存储卷详情" description="读取失败或该存储卷已被移除。" />
      )}
    </Dialog>
  )
}
