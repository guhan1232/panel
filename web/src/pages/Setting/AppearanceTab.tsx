import { Menu, RefreshCw, Settings, Sun } from 'lucide-react'
import {
  Alert, Button, Descriptions, FormField, Input, PageHeader, Panel, StatusPill
} from '../../components/kit'
import { FilePick } from './FilePick'
import { navToggleGroups, type SettingModel } from './useSettingModel'

export default function AppearanceTab({ model }: { model: SettingModel }) {
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="外观与导航"
        description="面板名称、全局背景图与侧边栏功能开关。"
      />

      <div className="grid items-start gap-4 lg:grid-cols-2">
        <Panel title="面板名称" description="自定义侧栏左上角与登录页显示的名称（1-40 字）；留空恢复默认「寒语馨面板」" icon={Settings}
          footer={<Button type="primary" loading={model.savingPanelName} disabled={!model.isAdmin} onClick={() => void model.savePanelName()}>保存名称</Button>}
        >
          <FormField label="面板名称">
            <Input value={model.panelName} placeholder="寒语馨面板" maxLength={40} disabled={!model.isAdmin} onChange={model.setPanelName} />
          </FormField>
          {!model.isAdmin ? <Alert tone="neutral">仅管理员可修改面板名称。</Alert> : null}
        </Panel>

        <Panel title="背景设置" description="面板全局背景（登录页与内页共用）：上传图片或填外链地址，清除后恢复纯色底" icon={Sun}
          footer={<>
            {model.bgCfg.mode !== 'none' ? <Button type="danger" loading={model.bgSaving} disabled={!model.isAdmin} onClick={() => void model.clearBg()}>清除背景（恢复纯色底）</Button> : null}
            <Button size="sm" icon={RefreshCw} onClick={() => void model.loadBg()}>刷新</Button>
          </>}
        >
          <Descriptions
            items={[
              {
                label: '当前背景',
                value: model.bgCfg.mode === 'upload'
                  ? <StatusPill label="已上传图片" tone="ok" />
                  : model.bgCfg.mode === 'url'
                    ? <StatusPill label="外链图片" tone="info" />
                    : <StatusPill label="纯色底（未设置）" tone="neutral" />
              },
              ...(model.bgPreview ? [{
                label: '预览',
                value: <img src={model.bgPreview} alt="背景预览" className="block max-h-40 max-w-[320px] rounded-md border border-separator" />
              }] : [])
            ]}
          />

          <FormField label="上传背景图（≤8MB，jpg/png/webp/gif）" help="上传后立即生效，页面背景会切换为该图片。">
            <div>
              <FilePick
                accept=".jpg,.jpeg,.png,.webp,.gif"
                disabled={!model.isAdmin || model.bgUploading}
                beforeUpload={model.checkBgFile}
                onSelect={(picked) => void model.uploadBg(picked)}
                ariaLabel="选择背景图片"
              >
                选择图片上传…
              </FilePick>
            </div>
          </FormField>
          <FormField label="或填写图片外链地址">
            <div className="flex w-full flex-wrap gap-2">
              <Input
                value={model.bgUrl}
                placeholder="https://…/background.jpg"
                disabled={!model.isAdmin}
                className="min-w-0 flex-1"
                onChange={model.setBgUrl}
                onKeyDown={(event) => { if (event.key === 'Enter') void model.saveBgUrl() }}
              />
              <Button loading={model.bgSaving} disabled={!model.isAdmin} onClick={() => void model.saveBgUrl()}>应用外链</Button>
            </div>
          </FormField>
        </Panel>
      </div>

      <Panel title="侧边栏功能开关" description="按需隐藏侧边栏中的功能模块，全局生效；仪表盘与系统设置始终显示" icon={Menu}
        actions={<Button size="sm" icon={RefreshCw} onClick={() => void model.loadNavHidden()}>刷新</Button>}
        footer={<>
          <Button type="primary" loading={model.navSaving} disabled={!model.isAdmin} onClick={() => void model.saveNavHidden()}>保存显示设置</Button>
          <Button disabled={!model.isAdmin} onClick={() => void model.resetNavHidden()}>全部显示</Button>
          {!model.isAdmin ? <StatusPill label="仅管理员可修改" tone="neutral" /> : null}
        </>}
      >
        <div className="flex flex-col gap-4">
          {navToggleGroups.map((group) => (
            <div key={group.label}>
              <div className="mb-1.5 text-xs font-semibold text-muted">{group.label}</div>
              <div className="grid gap-1.5 [grid-template-columns:repeat(auto-fill,minmax(200px,1fr))]">
                {group.items.map((item) => (
                  <div key={item.path} className="flex min-w-0 items-center justify-between gap-2.5 rounded-md border border-separator bg-surface-secondary px-2.5 py-1.5">
                    <span className="min-w-0 truncate text-xs text-muted">{item.label}</span>
                    <input
                      type="checkbox"
                      checked={!model.navHidden.includes(item.path)}
                      disabled={!model.isAdmin}
                      aria-label={`显示 ${item.label}`}
                      onChange={(event) => model.toggleNav(item.path, event.target.checked)}
                    />
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>

        <Alert tone="info">开关打开=显示，关闭=隐藏；隐藏仅收起侧边栏入口，不改变接口权限，直接输入网址仍可访问对应页面。</Alert>
      </Panel>
    </div>
  )
}