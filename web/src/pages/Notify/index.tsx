import { TextArea } from '@heroui/react/textarea'
import { Switch } from '@heroui/react/switch'
import { Bell, Cloud, Webhook } from '../../app/icons'
import { Button, FormField, Input, PageHeader, Panel, PasswordInput, SelectField } from '../../components/kit'
import { hookTypes, useNotifyModel } from './useNotifyModel'

export default function NotifyPage() {
  const model = useNotifyModel()

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader title="通知与备份存储" description="邮件 / IM Webhook 告警通道，以及计划任务备份的远端对象存储" />

      <Panel
        title="邮件通知 (SMTP)"
        description="计划任务失败、证书到期等告警通过邮件送达"
        icon={Bell}
        actions={<Switch isSelected={model.email.enabled} onChange={(value) => model.updateEmail('enabled', value)}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>启用</Switch.Content></Switch>}
        footer={<><Button loading={model.busy === 'email-test'} onClick={model.testEmail}>发送测试邮件</Button><Button type="primary" loading={model.busy === 'email'} onClick={model.saveEmail}>保存</Button></>}
      >
        <div className="grid gap-3 md:grid-cols-3">
          <FormField label="SMTP 服务器"><Input value={model.email.host} onChange={(value) => model.updateEmail('host', value)} placeholder="smtp.example.com" /></FormField>
          <FormField label="端口"><Input type="number" value={String(model.email.port)} onChange={(value) => model.updateEmail('port', Number(value))} /></FormField>
          <FormField label="SSL(465)"><Switch isSelected={model.email.ssl} onChange={(value) => model.updateEmail('ssl', value)}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>启用 SSL</Switch.Content></Switch></FormField>
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          <FormField label="账号"><Input value={model.email.user} onChange={(value) => model.updateEmail('user', value)} /></FormField>
          <FormField label="密码/授权码"><PasswordInput value={model.email.pass} onChange={(value) => model.updateEmail('pass', value)} placeholder="QQ邮箱请填授权码" /></FormField>
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          <FormField label="发件人"><Input value={model.email.from} onChange={(value) => model.updateEmail('from', value)} placeholder="留空则使用账号" /></FormField>
          <FormField label="收件人" help="多个用英文逗号分隔"><Input value={model.email.toStr} onChange={(value) => model.updateEmail('toStr', value)} placeholder="多个用英文逗号分隔" /></FormField>
        </div>
      </Panel>

      <Panel
        title="IM Webhook 通知"
        description="钉钉 / 企业微信 / 飞书 / 通用 JSON"
        icon={Webhook}
        actions={<Switch isSelected={model.hook.enabled} onChange={(value) => model.updateHook('enabled', value)}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>启用</Switch.Content></Switch>}
        footer={<><Button loading={model.busy === 'webhook-test'} onClick={model.testHook}>发送测试消息</Button><Button type="primary" loading={model.busy === 'webhook'} onClick={model.saveHook}>保存</Button></>}
      >
        <div className="grid gap-3 md:grid-cols-2">
          <FormField label="类型"><SelectField options={hookTypes} value={model.hook.type} onChange={(value) => model.updateHook('type', Array.isArray(value) ? '' : value)} /></FormField>
          {model.hook.type === 'telegram' ? <FormField label="Chat ID"><Input value={model.hook.chat_id} onChange={(value) => model.updateHook('chat_id', value)} placeholder="目标 chat_id（个人或群组）" /></FormField> : null}
        </div>
        <FormField label="Webhook URL"><TextArea value={model.hook.url} onChange={(event) => model.updateHook('url', event.target.value)} /></FormField>
      </Panel>

      <Panel
        title="S3 兼容对象存储"
        description="计划任务备份可同时归档到远端桶"
        icon={Cloud}
        actions={<Switch isSelected={model.s3.enabled} onChange={(value) => model.updateS3('enabled', value)}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>启用</Switch.Content></Switch>}
        footer={<><Button loading={model.busy === 's3-test'} onClick={model.testS3}>测试连通性</Button><Button type="primary" loading={model.busy === 's3'} onClick={model.saveS3}>保存</Button></>}
      >
        <div className="grid gap-3 md:grid-cols-2">
          <FormField label="Endpoint"><Input value={model.s3.endpoint} onChange={(value) => model.updateS3('endpoint', value)} placeholder="cos.ap-guangzhou.myqcloud.com" /></FormField>
          <FormField label="桶名"><Input value={model.s3.bucket} onChange={(value) => model.updateS3('bucket', value)} /></FormField>
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          <FormField label="AccessKey"><Input value={model.s3.access_key} onChange={(value) => model.updateS3('access_key', value)} /></FormField>
          <FormField label="SecretKey"><PasswordInput value={model.s3.secret_key} onChange={(value) => model.updateS3('secret_key', value)} /></FormField>
        </div>
        <div className="grid gap-3 md:grid-cols-2">
          <FormField label="HTTPS"><Switch isSelected={model.s3.use_ssl} onChange={(value) => model.updateS3('use_ssl', value)}><Switch.Content><Switch.Control><Switch.Thumb /></Switch.Control>启用 HTTPS</Switch.Content></Switch></FormField>
          <FormField label="前缀"><Input value={model.s3.prefix} onChange={(value) => model.updateS3('prefix', value)} placeholder="backups/" /></FormField>
        </div>
      </Panel>
    </main>
  )
}
