import { Copy, Link2, Plus, RefreshCw, Server, Upload, Waypoints } from 'lucide-react'
import { Alert, Button, DataTable, Descriptions, Dialog, Drawer, FormField, Input, PageHeader, Panel, PasswordInput, Segmented, SelectField, StatusPill, TextAreaField, type DataTableColumn } from '../../components/kit'
import { sourceLabel, sourceTone, statusTone, useTunnelModel, type TunnelItem } from './useTunnelModel'

export default function TunnelPage() {
  const model = useTunnelModel()
  const columns: DataTableColumn<TunnelItem>[] = [
    { key: 'tool', header: '工具', cell: (row) => <div className="flex items-center gap-2"><b>{row.tool_name}</b>{row.primary ? <span className="rounded bg-accent-soft px-1.5 py-0.5 text-xs text-accent">专属</span> : null}</div> },
    { key: 'name', header: '实例', cell: (row) => <span className="font-mono">{row.name}</span> },
    { key: 'source', header: '来源', width: 110, cell: (row) => <StatusPill label={sourceLabel(row.source)} tone={sourceTone(row.source)} /> },
    { key: 'status', header: '状态', width: 140, cell: (row) => <StatusPill label={row.status || '未知'} tone={statusTone(row.status || '')} /> },
    { key: 'config_files', header: '配置文件', cell: (row) => row.config_files?.length ? <span className="block truncate font-mono text-xs" title={row.config_files.join('、')}>{row.config_files.join('、')}</span> : <span className="text-xs text-muted">未找到</span> },
    { key: 'actions', header: '操作', width: 320, align: 'end', cell: (row) => (
      <div className="flex flex-wrap justify-end gap-1">
        {row.tool === 'retunnel-server' || row.tool === 'retunnel-client' ? <Button type="text" size="sm" onClick={() => model.openManage(row)}>管理</Button> : null}
        <Button type="text" size="sm" disabled={!row.config_files?.length} onClick={() => { if (row.config_files?.length) void model.openEdit(row, row.config_files[0]) }}>编辑配置</Button>
        {(row.config_files?.length || 0) > 1 ? <Button type="text" size="sm" onClick={() => model.showFiles(row)}>全部文件</Button> : null}
        <Button type="text" size="sm" disabled={!row.restart_kind} loading={model.restartingId === row.id} onClick={() => void model.restart(row)}>重启</Button>
        {row.source !== 'process' ? <Button type="danger-ghost" size="sm" onClick={() => model.openUninstall(row)}>卸载</Button> : null}
      </div>
    ) }
  ]
  const clientColumns: DataTableColumn<any>[] = [
    { key: 'id', header: 'ID', width: 140, cell: (row) => <span className="font-mono">{row.id}</span> },
    { key: 'remark', header: '备注', width: 110, cell: (row) => row.remark || '—' },
    { key: 'status', header: '状态', width: 100, cell: (row) => <StatusPill label={row.revoked ? '已吊销' : '正常'} tone={row.revoked ? 'danger' : 'ok'} /> },
    { key: 'code', header: '注册码', width: 120, cell: (row) => row.has_code ? <span className="text-success">可用</span> : <span className="text-muted">无/过期</span> },
    { key: 'actions', header: '操作', width: 190, align: 'end', cell: (row) => row.revoked ? <span className="text-xs text-muted">—</span> : <div className="flex justify-end gap-1"><Button type="text" size="sm" disabled={!model.consolePwd} onClick={() => void model.regenCode(row.id)}>重生成注册码</Button><Button type="danger-ghost" size="sm" disabled={!model.consolePwd} onClick={() => void model.clientAction(row.id, 'revoke')}>吊销</Button></div> }
  ]
  const tunnelColumns: DataTableColumn<any>[] = [
    { key: 'id', header: 'ID', width: 120, cell: (row) => row.id },
    { key: 'client_id', header: '客户端', width: 110, cell: (row) => row.client_id },
    { key: 'mode', header: '模式', width: 80, cell: (row) => row.mode },
    { key: 'entry', header: '公网入口', cell: (row) => <span className="font-mono">{row.shared ? `网关 · ${row.host}` : `:${row.port}`}</span> },
    { key: 'status', header: '状态', width: 90, cell: (row) => <StatusPill label={row.disabled ? '已停用' : '启用'} tone={row.disabled ? 'neutral' : 'ok'} /> }
  ]
  const saveDisabled = !!model.editRow?.read_only || !model.editLoaded || model.saving

  return (
    <main className="flex min-w-0 flex-col gap-4">
      <PageHeader
        title="隧道穿透"
        description="ReTunnel 专属管理：本面板配套内网穿透工具（cnb.cool/hanyuxin/ReTunnel，mTLS + QUIC），一键安装、签发客户端（注册码/配对包）、隧道管理与配置编辑；同时兼容扫描 FRP 等第三方穿透工具。"
        actions={<>
          <a href="https://cnb.cool/hanyuxin/ReTunnel" target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 text-sm text-accent hover:underline">
            <Link2 className="size-4" />仓库: cnb.cool/hanyuxin/ReTunnel
          </a>
          <Button size="sm" type="primary" icon={RefreshCw} loading={model.scanning} onClick={() => void model.scan()}>重新扫描</Button>
        </>}
      />

      <Panel title="ReTunnel 内网穿透" description="服务端 rtps（桥接 :7000 / QUIC :7001 / Web 管理本机 :7500）· 客户端 rtcp（无身份时自动起 127.0.0.1:8800 引导页）" icon={Waypoints} dense>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <StatusPill label={model.installed('retunnel-server') ? '服务端已安装' : '服务端未安装'} tone={model.installed('retunnel-server') ? 'ok' : 'neutral'} />
            <StatusPill label={model.installed('retunnel-client') ? '客户端已安装' : '客户端未安装'} tone={model.installed('retunnel-client') ? 'ok' : 'neutral'} />
          </div>
          <div className="flex items-center gap-2">
            {!model.installed('retunnel-server') ? <Button size="sm" type="primary" icon={Plus} onClick={() => void model.openInstall('retunnel-server')}>安装服务端</Button> : null}
            {!model.installed('retunnel-client') ? <Button size="sm" icon={Plus} onClick={() => void model.openInstall('retunnel-client')}>安装客户端</Button> : null}
          </div>
        </div>
        <p className="text-xs text-muted">安装后首启自动生成 mTLS 证书与管理员一次性密码（在实例「管理」里查看）；签发客户端、隧道启停与配置编辑都在实例行内操作。</p>
      </Panel>

      <Panel title="实例" description={`共 ${model.items.length} 个实例 · 上次扫描 ${model.scannedAtStr}`} icon={Server} flush actions={<Segmented value={model.sourceFilter} onChange={(value) => model.setSourceFilter(String(value))} options={model.sourceOptions} />}>
        <DataTable columns={columns} rows={model.filtered} rowKey={(row) => String(row.id)} loading={model.scanning} emptyTitle="未发现隧道穿透工具" emptyDescription="安装 ReTunnel 或 FRP 后点击重新扫描。" ariaLabel="隧道实例" />
      </Panel>

      <Dialog open={model.uniDlg} title="卸载隧道实例" width={520} okText="卸载" confirmLoading={model.uninstalling} onOpenChange={model.setUniDlg} onOk={() => void model.doUninstall()}>
        {model.uniRow ? <>
          <p className="text-sm text-muted">确定卸载 <b>{model.uniRow.tool_name}</b> 实例 <span className="font-mono">{model.uniRow.name}</span>（来源：{sourceLabel(model.uniRow.source)}）？</p>
          {model.uniRow.source === 'panel' ? <Alert tone="warn" title="面板安装实例">将停止并移除 systemd 服务与单元文件，并从软件商店实例列表中删除。</Alert> : null}
          {model.uniRow.source === 'panel' || model.uniRow.source === 'system' ? (
            <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={model.uniPurge} onChange={(event) => model.setUniPurge(event.target.checked)} />同时删除配置与数据目录（证书/身份/隧道定义，不可恢复）</label>
          ) : null}
          {model.uniRow.source === 'docker' ? <Alert tone="info" title="Docker 容器来源">将强制删除容器；宿主机挂载的配置文件保留，可稍后用文件管理清理。</Alert> : null}
          {model.uniRow.source === 'system' && model.uniPurge ? <Alert tone="danger" title="已勾选删除数据">服务停用并移除后，将删除其配置目录与数据目录（仅限安全路径，系统关键目录受保护）。</Alert> : null}
        </> : null}
      </Dialog>

      <Dialog open={model.filesDlg} title="配置文件" width={680} showFooter={false} onOpenChange={model.setFilesDlg}>
        {model.filesRow ? <>
          <p className="text-xs text-muted">{model.filesRow.tool_name} · {model.filesRow.name}</p>
          {(model.filesRow.config_files || []).map((file) => (
            <div key={file} className="flex items-center justify-between gap-3 border-b border-separator py-2 last:border-b-0">
              <span className="min-w-0 flex-1 truncate font-mono text-sm">{file}</span>
              <Button size="sm" type="text" onClick={() => model.openEditFromFiles(file)}>编辑</Button>
            </div>
          ))}
        </> : null}
      </Dialog>

      <Dialog open={model.editDlg} title={`编辑配置 - ${model.editRow?.tool_name || ''}`} width={860} showFooter={false} onOpenChange={model.closeEditor}>
        {model.editFile ? <p className="font-mono text-xs text-muted">{model.editFile}</p> : null}
        {model.editRow?.read_only ? (
          <Alert tone="warn" title="该工具配置仅查看">配置由工具自身管理（如 tailscale），修改不会生效。</Alert>
        ) : model.editRow?.tool?.startsWith('retunnel') ? (
          <Alert tone="info" title="保存时按 ReTunnel 规则校验（语法 + 必填字段 + 端口/隧道模式合法性）">校验失败会自动回滚，不会影响运行中的服务；勾选保存并重启可让配置立即生效。</Alert>
        ) : (
          <Alert tone="info" title="保存时自动用工具自带命令校验语法">校验失败会自动回滚，不会影响运行中的服务；勾选保存并重启可让配置立即生效。</Alert>
        )}
        <TextAreaField value={model.editContent} onChange={model.setEditContent} rows={24} className="font-mono" disabled={model.editRow?.read_only || !model.editLoaded || model.saving} />
        {model.saveError ? <Alert tone="danger">{model.saveError}</Alert> : null}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-separator pt-3">
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={model.editRestart} disabled={!model.editRow?.restart_kind} onChange={(event) => model.setEditRestart(event.target.checked)} />
            保存并重启{model.editRow?.restart_kind ? '' : '（该实例无法重启）'}
          </label>
          <div className="flex gap-2">
            <Button type="text" disabled={model.saving} onClick={() => model.closeEditor(false)}>取消</Button>
            <Button type="primary" loading={model.saving} disabled={saveDisabled} onClick={() => void model.saveConf(false)}>仅保存（校验）</Button>
            <Button type="primary" loading={model.saving} disabled={saveDisabled} onClick={() => void model.saveConf(true)}>保存并重启</Button>
          </div>
        </div>
      </Dialog>

      <Drawer open={model.mgrDlg} title={model.mgrTitle} width={760} busy={model.mgrLoading} onOpenChange={model.setMgrDlg}>
        {model.mgrData?.tool === 'retunnel-server' ? <>
          <Panel title="概览" dense>
            <Descriptions items={[
              { label: 'Web 控制台', value: <div className="flex items-center gap-2"><span className="font-mono">{model.mgrData.web_addr}</span>{model.mgrData.web_tls ? <StatusPill label="TLS" tone="ok" /> : null}</div> },
              { label: '注册码接入', value: <StatusPill label={model.mgrData.enroll_enabled ? '已开启' : '已关闭'} tone={model.mgrData.enroll_enabled ? 'ok' : 'neutral'} /> },
              { label: '数据目录', value: <span className="font-mono">{model.mgrData.data_dir}</span> },
              { label: '控制台探活', value: <div className="flex items-center gap-2"><Button size="sm" type="text" loading={model.checkLoading} onClick={() => void model.doCheck()}>检测</Button>{model.checkResult ? <span className={model.checkResult.ok ? 'text-success' : 'text-danger'}>{model.checkResult.detail}</span> : null}</div> }
            ]} />
            {model.mgrData.admin_one_time_password ? (
              <Alert tone="warn" title="管理员初始密码（仅显示一次，登录控制台后请立即修改）">
                <div className="flex items-center gap-2"><span className="font-mono">{model.mgrData.admin_one_time_password}</span><Button size="sm" type="text" icon={Copy} onClick={() => void model.copyText(model.mgrData.admin_one_time_password)}>复制</Button></div>
                <p className="mt-2 text-xs">首次登录 Web 控制台后必须改密；改密后此提示不再出现。Web 控制台仅本机监听，远程访问用 SSH 隧道，或在配置中改公网监听 + TLS。</p>
              </Alert>
            ) : (
              <p className="text-xs text-muted">
                一次性密码文件已不存在（服务重启会清除）。若 Web 管理密码丢失，
                <Button size="sm" type="text" onClick={() => void model.doResetPassword()}>点此重置管理员密码</Button>
                {model.resetPassword ? <span className="ml-2 font-mono text-danger">{model.resetPassword}</span> : null}
              </p>
            )}
          </Panel>

          <Panel title="签发客户端（注册码 / 配对包）" dense>
            <div className="flex flex-wrap items-center gap-2">
              <Input className="w-full sm:w-[260px]" value={model.issueID} onChange={model.setIssueID} placeholder="客户端 ID（如 my-laptop）" />
              <Button type="primary" loading={model.issuing} onClick={() => void model.doIssue()}>签发并生成注册码</Button>
            </div>
            <p className="text-xs text-muted">已填 Web 管理密码时经控制台签发（无中断）；未填时自动短暂停服走 CLI 签发（秒级窗口，服务随后自动拉起）。</p>
            {model.issueResult ? (
              <Alert tone="ok" title={`已签发 ${model.issueResult.client_id}`}>
                <div className="flex flex-wrap items-center gap-2"><span>注册码（24 小时有效，一次性）：</span><b className="font-mono">{model.issueResult.enroll_code}</b><Button size="sm" type="text" icon={Copy} onClick={() => void model.copyText(model.issueResult.enroll_code)}>复制</Button></div>
                <div className="mt-2"><a href={model.pairingURL(model.issueResult.zip)} target="_blank" rel="noreferrer"><Button size="sm">下载配对包 ZIP</Button></a></div>
                <p className="mt-2 text-xs">{model.issueResult.hint}</p>
              </Alert>
            ) : null}
          </Panel>

          <Panel title={`客户端（${(model.mgrData.clients || []).length}）`} flush>
            <DataTable columns={clientColumns} rows={model.mgrData.clients || []} rowKey={(row) => row.id} emptyTitle="还没有客户端" ariaLabel="ReTunnel 客户端" />
          </Panel>

          <Panel title={`隧道（${(model.mgrData.tunnels || []).length}）`} flush>
            <DataTable columns={tunnelColumns} rows={model.mgrData.tunnels || []} rowKey={(row) => row.id} emptyTitle="还没有隧道" ariaLabel="ReTunnel 隧道" />
            <p className="border-t border-separator p-3 text-xs text-muted">隧道的新建/启停/删除在 ReTunnel Web 控制台（{model.mgrData.web_addr}）操作，功能更完整（监听设置/客户端绑定/热生效）。</p>
          </Panel>

          <Panel title="Web 控制台管理（可选）" dense>
            <p className="text-xs text-muted">输入 ReTunnel Web 管理密码后，签发/重生成注册码/吊销等操作将经控制台执行（无停服窗口，密码不落盘）。首次使用（仍未改过初始密码）请先在下方设置正式密码。</p>
            <div className="flex flex-wrap items-center gap-2">
              <PasswordInput className="w-full sm:w-[260px]" value={model.consolePwd} onChange={model.setConsolePwd} placeholder="ReTunnel Web 管理密码" />
              <Button size="sm" disabled={!model.consolePwd} onClick={() => void model.loadConsole()}>连接控制台</Button>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <PasswordInput className="w-full sm:w-[260px]" value={model.newPwd} onChange={model.setNewPwd} placeholder="设置新管理密码（首次使用/改密）" />
              <Button size="sm" disabled={!model.consolePwd || !model.newPwd} onClick={() => void model.doChangePassword()}>修改密码</Button>
            </div>
            {model.consoleInfo ? <p className="text-xs text-muted">{model.consoleInfo}</p> : null}
          </Panel>
        </> : null}

        {model.mgrData?.tool === 'retunnel-client' ? <>
          <Panel title="概览" dense>
            <Descriptions items={[
              { label: '客户端 ID', value: <span className="font-mono">{model.mgrData.client_id || '—'}</span> },
              { label: '服务端地址', value: <span className="font-mono">{model.mgrData.server_addr || '—'}</span> },
              { label: '身份证书', value: <StatusPill label={model.mgrData.identity_ready ? '已配置' : '待配对'} tone={model.mgrData.identity_ready ? 'ok' : 'warn'} /> },
              { label: '引导页', value: <span className="font-mono">{model.mgrData.bootstrap_addr}</span> },
              { label: '连接检测', value: <div className="flex items-center gap-2"><Button size="sm" type="text" loading={model.checkLoading} onClick={() => void model.doCheck()}>检测</Button>{model.checkResult ? <span className={model.checkResult.ok ? 'text-success' : 'text-danger'}>{model.checkResult.detail}</span> : null}</div> }
            ]} />
            {!model.mgrData.identity_ready ? (
              <Alert tone="info" title="客户端还没有身份证书">两种接入方式任选：① 在服务端签发客户端拿到注册码，本机浏览器打开 127.0.0.1:8800 引导页选「注册码」填服务端地址+注册码；② 在下方上传服务端下载的配对包 ZIP。</Alert>
            ) : null}
          </Panel>

          <Panel title="导入配对包" dense>
            <div className="flex flex-col gap-3">
              <FormField label="客户端 ID"><Input value={model.importID} onChange={model.setImportID} placeholder="客户端 ID（需与服务端签发时一致）" /></FormField>
              <FormField label="服务端指纹（可选）"><Input value={model.importFP} onChange={model.setImportFP} placeholder="用于校验 SPKI SHA-256" /></FormField>
              <FormField label="配对包 ZIP">
                <div className="flex items-center gap-2">
                  <label className="inline-flex cursor-pointer items-center gap-2 text-sm text-accent">
                    <Upload className="size-4" />选择文件
                    <input type="file" accept=".zip" className="hidden" onChange={(event) => model.setBundleFile(event.target.files?.[0] || null)} />
                  </label>
                  <span className="min-w-0 flex-1 truncate text-xs text-muted">{model.bundleFile ? model.bundleFile.name : '未选择文件'}</span>
                </div>
              </FormField>
            </div>
            <div className="flex justify-end"><Button type="primary" loading={model.importing} disabled={!model.bundleFile} onClick={() => void model.doImport()}>导入并重启服务</Button></div>
          </Panel>
        </> : null}
      </Drawer>

      <Drawer open={model.instDlg} title={`安装 ${model.instTpl?.name || ''}`} width={620} busy={model.deploying} onOpenChange={model.setInstDlg} footer={<>
        <Button type="text" disabled={model.deploying} onClick={() => model.setInstDlg(false)}>取消</Button>
        <Button type="primary" loading={model.deploying} onClick={() => void model.deploy()}>安装（下载发行包可能较慢）</Button>
      </>}>
        <FormField label="实例名称" required><Input value={model.instName} onChange={model.setInstName} placeholder="如 retunnel-server" /></FormField>
        {model.instVersions.length ? <FormField label="版本"><SelectField value={model.instVer} onChange={(value) => model.setInstVer(String(value))} options={model.instVersionOptions} /></FormField> : null}
        {model.instTpl?.key === 'retunnel-server' ? <Alert tone="info" title="服务端">安装后首启自动生成 mTLS 证书与管理员一次性密码（在实例「管理」里查看）。已默认开启注册码接入（enroll_enabled）：本机客户端可在 127.0.0.1:8800 引导页凭码接入；远程客户端需将 [web] 改为公网监听 + TLS。</Alert> : null}
        {model.instTpl?.key === 'retunnel-client' ? <Alert tone="info" title="客户端">安装后客户端无身份会自动在 127.0.0.1:8800 起引导页：导入服务端 Web 面板签发的配对包或填注册码后开始转发。</Alert> : null}
        {(model.instTpl?.params || []).map((param: { key: string; label: string; def?: string }) => (
          <FormField key={param.key} label={param.label}>
            {param.key.includes('pass') || param.key.includes('token')
              ? <PasswordInput value={model.instParams[param.key] || ''} onChange={(value) => model.setInstParams((current) => ({ ...current, [param.key]: value }))} placeholder={param.def} />
              : <Input value={model.instParams[param.key] || ''} onChange={(value) => model.setInstParams((current) => ({ ...current, [param.key]: value }))} placeholder={param.def} />}
          </FormField>
        ))}
        <p className="text-xs text-muted">安装完成后自动出现在实例列表（来源=面板），配置文件可直接编辑。</p>
      </Drawer>
    </main>
  )
}
