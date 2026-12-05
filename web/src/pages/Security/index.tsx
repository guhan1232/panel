import { useRef } from 'react'
import { Box, Bug, CircleAlert, FileText, History, RefreshCw, Search, Settings, Shield, TriangleAlert } from '../../app/icons'
import {
  Alert, Button, CodeBlock, DataTable, Descriptions, Dialog, Drawer, EmptyState, FormField, Input,
  NumberField, PageHeader, Panel, PasswordInput, RadioGroup, Segmented, SelectField, StatCard, StatusPill,
  type DataTableColumn
} from '../../components/kit'
import { Switch as HeroSwitch } from '@heroui/react/switch'
import { fmtTime } from '../../utils'
import {
  cveCount, cveList, freqOptions, kindLabel, openCve, sevLabel, sevOptions, sevTone,
  useSecurityModel, weekdayOptions, type VulnFinding
} from './useSecurityModel'

const severityChip = 'rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 font-mono text-xs'

export default function SecurityPage() {
  const model = useSecurityModel()
  const scan = model.scan
  const settingsRef = useRef<HTMLDivElement | null>(null)
  const goSettings = () => {
    settingsRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }

  const findingColumns: DataTableColumn<VulnFinding>[] = [
    {
      key: 'component', header: '组件', cell: (row) => (
        <div className="min-w-0">
          <b className="block truncate">{row.component}</b>
          <div className="mt-1 flex flex-wrap items-center gap-1.5">
            {row.kind ? <StatusPill label={kindLabel(row.kind)} tone="neutral" /> : null}
            <span className="font-mono text-xs text-muted">{row.version || '-'}</span>
          </div>
        </div>
      )
    },
    {
      key: 'severity', header: '严重度', width: 110, cell: (row) => (
        <div>
          <StatusPill label={sevLabel(row.severity)} tone={sevTone(row.severity)} />
          {row.cvss ? <div className="mt-1 font-mono text-xs text-muted">CVSS {row.cvss}</div> : null}
        </div>
      )
    },
    {
      key: 'cve', header: 'CVE', cell: (row) => (
        <div className="flex flex-wrap items-center gap-1.5">
          {cveList(row.cve_ids, 3).map((cve) => (
            <button key={cve} type="button" className={`${severityChip} hover:text-accent`} onClick={() => openCve(cve)}>{cve}</button>
          ))}
          {cveCount(row.cve_ids) > 3 ? <span className="text-xs text-muted">+{cveCount(row.cve_ids) - 3}</span> : null}
          {!cveCount(row.cve_ids) ? <span className="text-xs text-muted">-</span> : null}
        </div>
      )
    },
    {
      key: 'title', header: '概述', cell: (row) => (
        <div className="min-w-0">
          <div className="line-clamp-2">{row.title}</div>
          {row.note ? <div className="mt-1 line-clamp-2 text-xs text-muted">{row.note}</div> : null}
        </div>
      )
    },
    { key: 'source', header: '来源', width: 90, cell: (row) => <span className={severityChip}>{row.source === 'osv' ? 'OSV' : 'AI'}</span> },
    ...(model.auth.role !== 'viewer' ? [{
      key: 'actions', header: '操作', width: model.auth.role === 'admin' ? 190 : 140, align: 'end' as const, cell: (row: VulnFinding) => (
        <div className="flex justify-end gap-1">
          <Button type="text" size="sm" onClick={() => model.openDetail(row)}>详情</Button>
          <Button type="text" size="sm" onClick={() => void model.toggleIgnore(row)}>{row.ignored ? '恢复' : '忽略'}</Button>
          {model.auth.role === 'admin' && row.kind === 'system_pkg'
            ? <Button type="text" size="sm" className="text-danger" onClick={() => void model.confirmFix([row.component])}>升级</Button>
            : null}
        </div>
      )
    }] : [])
  ]

  const historyColumns: DataTableColumn<typeof model.historyRows[number]>[] = [
    { key: 'time', header: '时间', width: 180, cell: (row) => <span className="font-mono">{fmtTime(row.started_at)}</span> },
    {
      key: 'status', header: '状态', width: 110, cell: (row) => (
        <StatusPill
          label={row.status === 'done' ? '完成' : row.status === 'failed' ? '失败' : '进行中'}
          tone={row.status === 'done' ? 'ok' : row.status === 'failed' ? 'danger' : 'info'}
        />
      )
    },
    { key: 'components', header: '组件', width: 80, align: 'end', cell: (row) => <span className="font-mono">{row.component_count}</span> },
    { key: 'high', header: '高危', width: 80, align: 'end', cell: (row) => <span className={`font-mono ${row.high_count > 0 ? 'text-danger' : ''}`}>{row.high_count}</span> },
    { key: 'med', header: '中危', width: 80, align: 'end', cell: (row) => <span className="font-mono">{row.med_count}</span> },
    { key: 'low', header: '低危', width: 80, align: 'end', cell: (row) => <span className="font-mono">{row.low_count}</span> },
    {
      key: 'source', header: '数据源', cell: (row) => (
        <div className="flex flex-wrap items-center gap-1.5">
          {row.osv_ok ? <span className={severityChip}>OSV</span>
            : row.osv_attempted ? <StatusPill label="OSV 不可用" tone="warn" />
              : <span className={severityChip}>未匹配</span>}
          {row.summary && !row.summary.startsWith('本轮共盘点') ? <span className={severityChip}>AI 报告</span> : null}
        </div>
      )
    }
  ]

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <PageHeader title="安全盘点" description="自动盘点本机组件，联网匹配 OSV CVE 数据库，AI 补全深度风险分析" />

      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        <StatCard title="组件总数" value={scan ? scan.component_count ?? '-' : '-'} hint="系统包 / Docker / 应用 / 运行时" icon={Box} tone="default" />
        <StatCard title="高危发现" value={scan ? scan.high_count ?? '-' : '-'} hint="含 Critical（CVSS ≥ 7）" icon={TriangleAlert} tone={scan && (scan.high_count ?? 0) > 0 ? 'danger' : 'success'} />
        <StatCard title="中危发现" value={scan ? scan.med_count ?? '-' : '-'} hint="CVSS 4 - 6.9 或中等影响" icon={CircleAlert} tone="warning" />
        <StatCard title="低危发现" value={scan ? scan.low_count ?? '-' : '-'} hint="影响有限，建议例行升级" icon={Shield} tone="default" />
      </div>

      <Panel
        title="漏洞扫描"
        description="自动盘点本机组件，联网匹配 OSV CVE 数据库，AI 补全深度风险分析"
        icon={Search}
        dense
        actions={
          <>
            {model.scanning ? <StatusPill label="扫描中" tone="info" /> : null}
            {model.auth.role !== 'viewer'
              ? <Button type="primary" size="sm" loading={model.scanning} onClick={() => void model.runScan()}>{model.scanning ? '扫描中…' : '立即扫描'}</Button>
              : null}
            <Button size="sm" icon={RefreshCw} onClick={model.loadAll}>刷新</Button>
          </>
        }
      >
        <p className="text-xs text-muted">
          {model.scanning
            ? <>当前步骤：{model.scanStep || '准备中'}…（每 2 秒自动刷新）</>
            : scan?.finished_at
              ? <>上次扫描 {fmtTime(scan.started_at)}{scan.status === 'failed' ? <> · <span className="text-danger">{scan.error}</span></> : null}</>
              : '还没有扫描记录'}
        </p>

        {scan?.osv_attempted && !scan.osv_ok ? (
          <Alert tone="warn" title="OSV 数据源本轮不可用">
            系统包的确定性 CVE 匹配未完成（多为 api.osv.dev 访问受限），可在下方「扫描设置」点击「测试 CVE 数据源」排查，或依赖 AI 分析结果。
          </Alert>
        ) : null}

        {scan && !model.aiReady ? (
          <Alert tone="info" title="未接入 AI">
            接入 AI 后可补全内核、OpenSSH、Docker 镜像等 OSV 覆盖不到的风险分析，并生成中文修复建议报告。
            <div className="mt-2"><Button type="text" size="sm" onClick={goSettings}>去配置</Button></div>
          </Alert>
        ) : null}
      </Panel>

      {scan?.summary ? (
        <Panel title="风险分析报告" description="由 AI 生成；未配置 AI 时为确定性摘要" icon={FileText} flush>
          <div className="whitespace-pre-wrap p-4 text-[13px] leading-relaxed">{scan.summary}</div>
        </Panel>
      ) : null}

      <Panel
        title="漏洞发现"
        description="按组件聚合展示，严重度排序；点击详情查看利用条件与修复建议。组件已是仓库最新版时仍有发现，多为发行版对低优先级 CVE 不回补丁（策略性保留），一键升级会将此类组件标记为「无修复版本」。"
        icon={Bug}
        flush
      >
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-separator p-4">
          <div className="flex flex-wrap items-center gap-3">
            <Segmented options={sevOptions} value={model.sevFilter} onChange={(value) => model.changeSevFilter(value)} />
            <label className="flex items-center gap-1.5 text-sm">
              <input
                type="checkbox"
                className="size-4 accent-[var(--accent)]"
                checked={model.showIgnored}
                onChange={(event) => model.changeShowIgnored(event.target.checked)}
              />
              显示已忽略
            </label>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {model.auth.role === 'admin' && model.fixableCount > 0
              ? <Button type="danger" size="sm" loading={model.fixJob.running} onClick={() => void model.confirmFix([])}>一键升级修复（{model.fixableCount} 个系统包）</Button>
              : null}
            {model.auth.role === 'admin' ? <Button size="sm" onClick={() => void model.openFixLog()}>升级日志</Button> : null}
          </div>
        </div>
        <DataTable
          columns={findingColumns}
          rows={model.rows}
          rowKey={(row) => String(row.id)}
          loading={model.loadingRows}
          emptyTitle="暂无发现"
          emptyDescription="扫描完成后，存在已知漏洞的组件会展示在这里。"
          ariaLabel="漏洞发现"
        />
      </Panel>

      <Panel title="扫描历史" description="最近 20 次扫描记录" icon={History} flush>
        <DataTable
          columns={historyColumns}
          rows={model.historyRows}
          rowKey={(row, index) => String(row.started_at ?? index)}
          emptyTitle="暂无扫描记录"
          ariaLabel="扫描历史"
        />
      </Panel>

      {model.auth.role === 'admin' ? (
        <div ref={settingsRef}>
          <Panel
            title="扫描设置"
            description="AI 大模型（OpenAI 兼容协议）与自动扫描节奏"
            icon={Settings}
            footer={<Button type="primary" loading={model.savingCfg} onClick={() => void model.saveCfg()}>保存设置</Button>}
          >
            <div className="grid gap-4 lg:grid-cols-2">
              <Panel title="AI 大模型" dense>
                <div className="flex flex-col gap-4">
                  <FormField label="启用 AI 分析">
                    <div className="flex items-center gap-3">
                      <HeroSwitch isSelected={model.aiForm.enabled} onChange={(value) => model.updateAiForm('enabled', value)} aria-label="启用 AI 分析"><HeroSwitch.Content><HeroSwitch.Control><HeroSwitch.Thumb /></HeroSwitch.Control></HeroSwitch.Content></HeroSwitch>
                      <span className="text-xs text-muted">关闭时仅做 OSV 确定性匹配</span>
                    </div>
                  </FormField>
                  <FormField label="厂商预置">
                    <SelectField
                      className="w-64"
                      ariaLabel="厂商预置"
                      options={[{ label: '自定义', value: 'custom' }, ...model.presets.map((p: any) => ({ label: p.name, value: p.key }))]}
                      value={model.aiForm.preset}
                      onChange={(value) => { model.updateAiForm('preset', Array.isArray(value) ? '' : value); model.applyPreset() }}
                    />
                  </FormField>
                  <FormField label="接口地址（Base URL）">
                    <Input value={model.aiForm.base_url} onChange={(value) => model.updateAiForm('base_url', value)} placeholder="https://api.deepseek.com" />
                  </FormField>
                  <FormField label="API Key">
                    <PasswordInput
                      value={model.aiForm.api_key}
                      onChange={(value) => model.updateAiForm('api_key', value)}
                      placeholder={model.aiMasked ? `已保存：${model.aiMasked}（留空不变更）` : 'sk-...'}
                      autoComplete="new-password"
                    />
                  </FormField>
                  <FormField label="模型名称">
                    <Input value={model.aiForm.model} onChange={(value) => model.updateAiForm('model', value)} placeholder="deepseek-chat" />
                  </FormField>
                  <FormField label="请求超时（秒）" help="非流式调用需等模型完整生成；部分思维链模型对长输入较慢，建议 300-600 秒">
                    <NumberField value={model.aiForm.timeout_sec} onChange={(value) => model.updateAiForm('timeout_sec', value)} min={10} max={900} />
                  </FormField>
                  <div className="flex items-center gap-2">
                    <Button size="sm" loading={model.testingAI} onClick={() => void model.testAI()}>测试 AI 连接</Button>
                    <Button size="sm" loading={model.testingOSV} onClick={() => void model.testOSV()}>测试 CVE 数据源</Button>
                  </div>
                </div>
              </Panel>

              <Panel title="自动扫描" dense>
                <div className="flex flex-col gap-4">
                  <FormField label="定时自动扫描">
                    <div className="flex items-center gap-3">
                      <HeroSwitch isSelected={model.autoForm.enabled} onChange={(value) => model.updateAutoForm('enabled', value)} aria-label="定时自动扫描"><HeroSwitch.Content><HeroSwitch.Control><HeroSwitch.Thumb /></HeroSwitch.Control></HeroSwitch.Content></HeroSwitch>
                      {model.autoForm.last_auto ? <span className="text-xs text-muted">上次自动扫描 {fmtTime(model.autoForm.last_auto)}</span> : null}
                    </div>
                  </FormField>
                  <FormField label="频率">
                    <div className="flex flex-wrap items-center gap-2">
                      <RadioGroup options={freqOptions} value={model.autoForm.freq} onChange={(value) => model.updateAutoForm('freq', value)} label="扫描频率" />
                      {model.autoForm.freq === 'weekly'
                        ? <SelectField className="w-32" ariaLabel="选择星期" options={weekdayOptions} value={String(model.autoForm.weekday)} onChange={(value) => model.updateAutoForm('weekday', Number(Array.isArray(value) ? 0 : value))} />
                        : null}
                    </div>
                  </FormField>
                  <FormField label="扫描时间（0-23 点）">
                    <NumberField value={model.autoForm.hour} onChange={(value) => model.updateAutoForm('hour', value)} min={0} max={23} />
                  </FormField>
                </div>
              </Panel>
            </div>
          </Panel>
        </div>
      ) : null}

      <Drawer open={model.detailOpen} title={model.detail?.component || '漏洞详情'} width={560} onOpenChange={model.setDetailOpen} footer={
        <>
          <Button onClick={() => model.setDetailOpen(false)}>关闭</Button>
          {model.auth.role !== 'viewer' && model.detail ? (
            <Button type="primary" onClick={() => { void model.toggleIgnore(model.detail!); model.setDetailOpen(false) }}>
              {model.detail.ignored ? '恢复该条' : '忽略该条'}
            </Button>
          ) : null}
        </>
      }>
        {model.detail ? (
          <div className="flex flex-col gap-4">
            <Descriptions items={[
              { label: '组件', value: <b>{model.detail.component}</b> },
              { label: '版本', value: <span className="font-mono">{model.detail.version || '-'}</span> },
              { label: '类型', value: kindLabel(model.detail.kind || '') },
              { label: '来源', value: model.detail.source === 'osv' ? 'OSV 数据库（确定性匹配）' : 'AI 分析（仅供参考）' },
              {
                label: '严重度', value: (
                  <span className="flex items-center gap-2">
                    <StatusPill label={sevLabel(model.detail.severity)} tone={sevTone(model.detail.severity)} />
                    {model.detail.cvss ? <span className="font-mono">CVSS {model.detail.cvss}</span> : null}
                  </span>
                )
              },
              { label: '生态', value: model.detail.ecosystem ? <span className="font-mono">{model.detail.ecosystem}</span> : '-' }
            ]} />

            <Panel title="概述" dense><div>{model.detail.title || '-'}</div></Panel>

            <Panel title="关联 CVE" dense>
              <div className="flex flex-wrap items-center gap-1.5">
                {cveList(model.detail.cve_ids).map((cve) => (
                  <button key={cve} type="button" className={`${severityChip} hover:text-accent`} onClick={() => openCve(cve)}>{cve}</button>
                ))}
                {!cveCount(model.detail.cve_ids) ? <span className="text-xs text-muted">无关联 CVE</span> : null}
              </div>
              <p className="mt-2 text-xs text-muted">点击 CVE 编号可在 NVD 查看完整详情。</p>
            </Panel>

            <Panel title="利用条件 / 暴露面" dense><div>{model.detail.note || '-'}</div></Panel>

            <Panel title="修复建议" dense><div className="whitespace-pre-wrap leading-relaxed">{model.detail.fix || '建议将该组件升级到官方已修复的版本。'}</div></Panel>
          </div>
        ) : <EmptyState title="暂无详情" />}
      </Drawer>

      <Dialog
        open={model.fixOpen}
        onOpenChange={model.setFixOpen}
        title="漏洞组件升级任务"
        width={640}
        showFooter={!model.fixJob.running && model.fixJob.finished}
        okText="重新扫描验证"
        cancelText="关闭"
        onOk={() => { model.setFixOpen(false); void model.runScan() }}
        onCancel={() => model.setFixOpen(false)}
      >
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            {model.fixJob.running ? <StatusPill label="进行中" tone="info" /> : model.fixJob.finished ? <StatusPill label="已完成" tone="ok" /> : null}
            {model.fixJob.step ? <span className="text-xs text-muted">{model.fixJob.step}</span> : null}
          </div>
          <span className="font-mono text-xs text-muted">
            升级 {model.fixJob.upgraded}/{model.fixJob.total}
            {model.fixJob.no_fix ? <>，无修复版本 {model.fixJob.no_fix}</> : null}
            {model.fixJob.failed ? <>，失败 {model.fixJob.failed}</> : null}
          </span>
        </div>
        <CodeBlock code={model.fixJob.lines.join('\n')} language="upgrade.log" />
        {model.fixJob.summary ? <div className="mt-3"><Alert tone="ok" title="结果摘要">{model.fixJob.summary}</Alert></div> : null}
      </Dialog>
    </div>
  )
}
