import { Ban, CheckCircle2, Copy, CreditCard, Download, KeyRound, RefreshCw, Search, Ticket, TrendingUp } from 'lucide-react'
import { useStore } from '../../app/stores/react'
import { authStore } from '../../app/stores/auth'
import { Alert, Button, CardPager, CodeBlock, DataTable, Dialog, Drawer, EmptyState, FormField, Input, Panel, PasswordInput, RadioGroup, Segmented, SelectField, StatusPill, TextAreaField, useCardPager, type DataTableColumn } from '../kit'
import { fmtSyncedAt, isFinal, isIssuedStatus, orderStage, parseDomains, statusLabel, statusTone, usePaidCertModel, validateLabel, type DNSRecord, type OrderFilter, type PaidOrder, type PaidProduct } from './usePaidCertModel'

const STEP_LABELS = ['提交订单', '域名验证', 'CA 签发', '导入托管']

function OrderSteps({ row }: { row: Pick<PaidOrder, 'status' | 'cert_dir'> }) {
  const { done, halted } = orderStage(row)
  return (
    <div className="flex flex-wrap items-center gap-x-1 gap-y-1">
      {STEP_LABELS.map((label, index) => {
        const isDone = index < done
        const isHalted = index === done && halted
        const isCurrent = index === done && !halted
        return (
          <div key={label} className="flex items-center gap-1">
            {index > 0 ? <span className={`mx-0.5 h-px w-3.5 ${index <= done && !halted ? 'bg-accent/50' : 'bg-separator'}`} /> : null}
            <span className={`inline-flex items-center gap-1 text-xs ${isDone ? 'text-accent' : isHalted ? 'text-danger' : isCurrent ? 'font-medium text-foreground' : 'text-muted'}`}>
              {isDone ? <CheckCircle2 className="size-3.5" /> : isHalted ? <Ban className="size-3.5" /> : isCurrent ? <span className="size-2.5 rounded-full border-2 border-accent" /> : <span className="size-2 rounded-full bg-surface-tertiary ring-1 ring-separator" />}
              {label}
            </span>
          </div>
        )
      })}
    </div>
  )
}

function BrandAvatar({ text }: { text: string }) {
  return <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-accent-soft text-[11px] font-semibold text-accent">{text.slice(0, 2).toUpperCase() || '?'}</span>
}

// PriceCompare 官方价 vs 售价对比（售价大字 + 官方价划线 + 服务费说明）。
function PriceCompare({ sale, official }: { sale: string; official: string }) {
  if (!sale) return <p className="text-xs text-muted">价格以下单询价为准</p>
  return (
    <div className="flex flex-col gap-0.5">
      <div className="flex items-baseline gap-1.5">
        <span className="font-mono text-lg font-semibold text-foreground">¥{sale}</span>
        <span className="text-xs text-muted">面板售价</span>
        {official ? <span className="text-xs text-muted line-through">官方 ¥{official}</span> : null}
      </div>
      {official ? <p className="text-[11px] text-muted">官方参考价 ¥{official}，以下单询价为准</p> : null}
    </div>
  )
}

function ProductCard({ row, model }: { row: PaidProduct; model: ReturnType<typeof usePaidCertModel> }) {
  const name = model.productField(row, 'name')
  const brand = model.productField(row, 'brand') || model.productField(row, 'brand_key')
  const audit = (model.productField(row, 'audit_type') || 'DV').toUpperCase()
  const sale = model.salePriceFor(row)
  const official = model.officialPriceFor(row)
  const metas: string[] = []
  for (const key of ['wildcard']) if (row[key]) metas.push('支持泛域名')
  for (const [key, label] of [['domain_count', '域名数'], ['san_count', 'SAN 数'], ['max_domains', '域名上限'], ['period', '有效期'], ['validity', '有效期']] as const) {
    if (row[key] != null && typeof row[key] !== 'object' && String(row[key]).trim()) metas.push(`${label} ${row[key]}`)
  }
  return (
    <article className="flex min-w-0 flex-col gap-2 rounded-xl bg-surface-secondary p-3">
      <div className="flex items-center gap-2">
        <BrandAvatar text={brand || name || String(row.id)} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-medium text-foreground">{name || `产品 #${row.id}`}</p>
          <p className="truncate text-xs text-muted">{brand || '未知品牌'}</p>
        </div>
        <StatusPill label={audit} tone="info" />
      </div>
      <PriceCompare sale={sale} official={official} />
      {metas.length ? <div className="flex flex-wrap gap-1">{metas.slice(0, 3).map((meta) => <span key={meta} className="rounded-md bg-surface px-1.5 py-0.5 text-xs text-muted">{meta}</span>)}</div> : null}
      <div className="mt-auto flex justify-end gap-1 pt-1">
        <Button size="sm" type="text" onClick={() => void model.quoteProduct(row)}>询价</Button>
        <Button size="sm" type="primary" onClick={() => model.startOrder(row)}>申请</Button>
      </div>
    </article>
  )
}

function OrderCard({ row, model }: { row: PaidOrder; model: ReturnType<typeof usePaidCertModel> }) {
  const domains = parseDomains(row)
  return (
    <article className="flex min-w-0 flex-col gap-2.5 rounded-xl bg-surface-secondary p-3">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <StatusPill label={statusLabel(row.status)} tone={statusTone(row.status)} />
        {row.audit_type ? <StatusPill label={row.audit_type} tone="info" /> : null}
        <b className="text-sm text-foreground">{row.product_name || `产品 #${row.product_id}`}</b>
        {row.brand ? <span className="text-xs text-muted">{row.brand}</span> : null}
        <span className="ml-auto font-mono text-xs text-muted">{row.order_id}</span>
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        {domains.length ? domains.map((domain) => <span key={domain} className="break-all rounded-md bg-surface px-2 py-0.5 font-mono text-xs text-foreground">{domain}</span>) : <span className="text-xs text-muted">（无域名记录）</span>}
      </div>
      <OrderSteps row={row} />
      <div className="flex flex-wrap items-end justify-between gap-x-3 gap-y-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
          <span>{validateLabel(row.validate)}</span>
          {row.months ? <span>{row.months} 个月</span> : null}
          {row.sale_amount || row.amount ? (
            <span className="font-mono">
              成交 ¥{row.sale_amount || row.amount}
              {row.amount && row.sale_amount && row.sale_amount !== row.amount ? <span className="ml-1 text-muted line-through">官方 ¥{row.amount}</span> : null}
            </span>
          ) : null}
          {row.cert_dir ? <span className="truncate font-mono text-success">已入库 {row.cert_dir}</span> : null}
          {row.created_at ? <span>{row.created_at.slice(0, 10)}</span> : null}
        </div>
        <div className="flex flex-wrap justify-end gap-1">
          <Button type="text" size="sm" onClick={() => model.openChallenge(row)}>验证详情</Button>
          <Button type="text" size="sm" loading={model.syncing} onClick={() => void model.syncOrder(row)}>同步</Button>
          {!row.cert_dir && isIssuedStatus(row.status) ? <Button type="text" size="sm" onClick={() => void model.importCert(row)}>导入证书</Button> : null}
          {row.cert_dir ? <Button type="text" size="sm" icon={Download} onClick={() => void model.downloadZip(row)}>下载</Button> : null}
          {!isFinal(row.status) ? <Button type="danger-ghost" size="sm" onClick={() => void model.cancelOrder(row)}>取消</Button> : null}
          <Button type="danger-ghost" size="sm" onClick={() => void model.removeLocal(row)}>删除</Button>
        </div>
      </div>
    </article>
  )
}

const orderFilterOptions: Array<{ value: OrderFilter; label: string }> = [
  { value: '', label: '全部' }, { value: 'progress', label: '进行中' }, { value: 'issued', label: '已签发' }, { value: 'closed', label: '取消/失败' }
]
const prodFilterOptions = [{ value: '', label: '全部' }, { value: 'DV', label: 'DV' }, { value: 'OV', label: 'OV' }, { value: 'EV', label: 'EV' }]

export function PaidCertPanel({ onImported }: { onImported?: () => void }) {
  const model = usePaidCertModel(onImported)
  const auth = useStore(authStore)
  const isAdmin = auth.role === 'admin'
  const dnsColumns: DataTableColumn<DNSRecord>[] = [
    { key: 'host', header: '主机记录', width: 190, cell: (row) => <div className="flex items-center gap-1"><span className="truncate font-mono" title={row.host}>{row.host}</span><Button type="text" size="sm" ariaLabel="复制主机记录" icon={Copy} onClick={() => void model.copyText(row.host)} /></div> },
    { key: 'value', header: '记录值（TXT）', width: 230, cell: (row) => <div className="flex items-center gap-1"><span className="truncate font-mono" title={row.value}>{row.value}</span><Button type="text" size="sm" ariaLabel="复制记录值" icon={Copy} onClick={() => void model.copyText(row.value)} /></div> },
    { key: 'actions', header: '操作', width: 110, align: 'end', cell: (row) => <Button type="text" size="sm" loading={model.writing === row.host} onClick={() => void model.writeDNS(row)}>写入 DNS</Button> }
  ]
  const extraFields: Array<[keyof typeof model.extra, string, string?]> = [
    ['contact_name', '联系人姓名', '张三'], ['contact_phone', '联系人电话', '手机号'], ['contact_email', '联系人邮箱', 'name@company.com'], ['org_name', '公司名称', '营业执照企业全称'],
    ['org_unit', '部门'], ['org_phone', '公司电话'], ['org_address', '公司地址'], ['org_city', '城市'], ['org_province', '省份'], ['org_country', '国家', 'CN'], ['org_postal_code', '邮编']
  ]
  const curProdSale = model.curProd ? model.salePriceFor(model.curProd) : ''
  const curProdOfficial = model.curProd ? model.officialPriceFor(model.curProd) : ''
  const curProdBrand = model.curProd ? model.productField(model.curProd, 'brand') || model.productField(model.curProd, 'brand_key') : ''
  const eligible = model.inviteStatus?.eligible === true
  // 产品目录卡片分页：一页 18 个，筛选/搜索/品牌切换回第 1 页
  const prodPager = useCardPager(model.filteredProducts.length)

  return (
    <Panel
      title="付费证书"
      description="购买商业 SSL 证书（DV / OV / EV）：官方价同步作参考基准；验证兑换码后即可下单签发，签发后自动导入证书库"
      icon={CreditCard}
      flush
      actions={<div className="flex flex-wrap items-center gap-2">
        {model.balanceText ? <StatusPill label={`余额 ${model.balanceText}`} tone="info" /> : null}
        {model.inviteStatus ? <StatusPill label={eligible ? (model.inviteStatus.expires_in_days ? `签发资格 · 剩余 ${model.inviteStatus.expires_in_days} 天` : '签发资格 · 长期有效') : model.inviteStatus.expired ? '签发资格已过期' : '未验证兑换码'} tone={eligible ? 'ok' : 'warn'} /> : null}

        <Button size="sm" icon={Ticket} onClick={model.openInvite} title="验证兑换码">兑换码</Button>
        {isAdmin ? <Button size="sm" icon={KeyRound} onClick={() => void model.openInviteKey()} title="配置离线兑换码密钥">兑换码密钥</Button> : null}
        <Button size="sm" type="primary" onClick={() => model.switchTab('catalog')}>申请付费证书</Button>
        <Button size="sm" icon={RefreshCw} onClick={() => { void model.loadOrders(); void model.loadBalance(); void model.loadInviteStatus(); void model.loadPricing() }}>刷新</Button>
      </div>}
    >
      {model.inviteStatus && !eligible ? (
        <div className="border-b border-separator">
          <Alert tone="warn" title="签发前请先验证兑换码">
            本站付费 SSL 证书需先验证有效兑换码获得签发资格（一码一次，激活 7 天窗口）。
            <Button size="sm" type="primary" className="ml-2" icon={Ticket} onClick={model.openInvite}>立即验证</Button>
          </Alert>
        </div>
      ) : null}

      <div className="border-b border-separator px-3.5 py-2">
        <Segmented
          options={[
            { value: 'orders', label: `我的订单 · ${model.orders.length}` },
            { value: 'catalog', label: '产品目录' }
          ]}
          value={model.tab}
          onChange={(value) => model.switchTab(value)}
        />
      </div>

      {model.tab === 'orders' ? (
        <div className="flex min-w-0 flex-col gap-3 p-3.5">
          {model.orders.length ? (
            <div className="flex flex-wrap items-center gap-2">
              <Segmented options={orderFilterOptions} value={model.orderFilter} onChange={(value) => model.setOrderFilter(value)} />
              {model.orderFilter ? <span className="text-xs text-muted">筛选出 {model.filteredOrders.length} 笔</span> : null}
            </div>
          ) : null}
          {model.loading && !model.orders.length ? <p className="py-6 text-center text-sm text-muted">订单加载中…</p> : model.filteredOrders.length ? (
            <div className="flex flex-col gap-2.5">{model.filteredOrders.map((row) => <OrderCard key={row.id} row={row} model={model} />)}</div>
          ) : (
            <EmptyState
              title={model.orders.length ? '该筛选下没有订单' : '还没有付费证书订单'}
              description={model.orders.length ? '换一个筛选条件试试。' : '商业证书（DV / OV / EV）从产品目录选择套餐，兑换邀请码后即可下单，签发后自动入库托管。'}
              action={<Button size="sm" type="primary" onClick={() => model.switchTab('catalog')}>浏览产品目录</Button>}
            />
          )}
          <p className="text-xs leading-5 text-muted">商业证书支持泛域名（仅 DNS 验证）；验证完成后点「触发验证」由 CA 复核签发；未签发订单取消后余额退回。面板每 10 分钟自动同步未完成订单。</p>
        </div>
      ) : (
        <div className="flex min-w-0 flex-col gap-3 p-3.5">
          <div className="flex flex-wrap items-center gap-2">
            <Segmented options={prodFilterOptions} value={model.prodFilter} onChange={(value) => { model.changeProdFilter(String(value)); prodPager.reset() }} />
            <Input value={model.prodKeyword} onChange={(value) => { model.setProdKeyword(value); prodPager.reset() }} placeholder="搜索产品 / 品牌" className="w-48" aria-label="搜索产品" />
            <Button size="sm" icon={Search} loading={model.loadingProducts} onClick={() => void model.loadProducts()}>刷新产品</Button>
            {isAdmin ? (
              <span className="ml-auto flex items-center gap-2">
                <span className="flex items-center gap-1 text-xs text-muted" title="售价 = 官方价 + 服务费 10 元">
                  <TrendingUp className="size-3.5" />
                  {fmtSyncedAt(model.pricingSyncedAt)}
                </span>
                <Button size="sm" icon={RefreshCw} loading={model.syncingPricing} onClick={() => void model.syncPricing()}>同步官方价格</Button>
              </span>
            ) : null}
          </div>
          {model.brandOptions.length > 1 ? (
            <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="按品牌筛选">
              {[{ label: '全部品牌', count: model.products.length }, ...model.brandOptions].map((brand) => {
                const active = brand.label === '全部品牌' ? model.prodBrand === '' : model.prodBrand === brand.label
                return (
                  <button
                    key={brand.label}
                    type="button"
                    aria-pressed={active}
                    onClick={() => { model.setProdBrand(brand.label === '全部品牌' ? '' : brand.label); prodPager.reset() }}
                    className={`inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs transition-colors ${active ? 'bg-accent-soft font-medium text-accent ring-1 ring-accent/30' : 'bg-surface-tertiary text-muted hover:text-foreground'}`}
                  >
                    {brand.label}
                    <span className="font-mono text-[10px] opacity-70">{brand.count}</span>
                  </button>
                )
              })}
            </div>
          ) : null}
          {model.filteredProducts.length ? (
            <div className="grid gap-2.5 sm:grid-cols-2 xl:grid-cols-3">{prodPager.slice(model.filteredProducts).map((row) => <ProductCard key={row.id} row={row} model={model} />)}</div>
          ) : (
            <EmptyState
              title={model.loadingProducts ? '产品加载中…' : model.products.length ? '没有匹配的产品' : '没有产品数据'}
              description={model.products.length ? '当前类型 / 品牌 / 关键字下没有产品，调整筛选后重试。' : '付费接口暂时不可用，或该类型下暂无产品；可切换类型或稍后重试。'}
              action={<Button size="sm" onClick={() => void model.loadProducts()}>重新加载</Button>}
            />
          )}
          <CardPager pager={prodPager} />
        </div>
      )}

      <Drawer open={model.orderDlg} title={`申请付费证书${model.curProdName ? ' · ' + model.curProdName : ''}`} width={860} busy={model.submitting || model.quoting} onOpenChange={model.setOrderDlg} footer={<>
        {model.balanceText ? <span className="mr-auto text-xs text-muted">当前余额 <b className="font-mono text-foreground">{model.balanceText}</b></span> : <span className="mr-auto" />}
        <Button loading={model.quoting} disabled={model.submitting} onClick={() => void model.doQuote()}>询价</Button>
        <Button type="text" disabled={model.submitting || model.quoting} onClick={() => model.setOrderDlg(false)}>取消</Button>
        {eligible || !model.inviteStatus ? (
          <Button type="primary" loading={model.submitting} disabled={model.quoting} onClick={() => void model.submitOrder()}>提交订单（扣余额）</Button>
        ) : (
          <Button type="primary" icon={Ticket} onClick={model.openInvite}>先验证兑换码</Button>
        )}
      </>}>
        <Panel title="产品与价格" dense>
          <div className="flex items-center gap-2.5">
            <BrandAvatar text={curProdBrand || model.curProdName || String(model.curProd?.id || '')} />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium text-foreground">{model.curProdName || '未选择产品'}</p>
              <p className="text-xs text-muted">{curProdBrand || '—'}</p>
            </div>
            <StatusPill label={model.curAuditType} tone="info" />
          </div>
          <div className="mt-2 flex items-baseline gap-2 border-t border-separator pt-2">
            {curProdSale ? <>
              <span className="font-mono text-xl font-semibold text-foreground">¥{curProdSale}</span>
              <span className="text-xs text-muted">面板售价</span>
              {curProdOfficial ? <span className="text-xs text-muted line-through">官方价 ¥{curProdOfficial}</span> : null}
              {curProdOfficial ? <span className="text-xs text-muted">（最终以下单询价为准）</span> : null}
            </> : <span className="text-xs text-muted">价格以下单询价为准</span>}
          </div>
        </Panel>
        <Panel title="域名与有效期" dense>
          <FormField label="域名（每行一个或逗号分隔，泛域名写 *.example.com）" help="通配符仅支持 DNS 验证；多域名需产品支持（SAN 数量见产品说明）。">
            <TextAreaField value={model.orderForm.domains} onChange={model.setDomainsInput} rows={3} className="font-mono text-xs" placeholder={'example.com\nwww.example.com'} />
          </FormField>
          <div className="grid gap-3 sm:grid-cols-2">
            <FormField label="有效期"><SelectField options={model.monthOptions} value={model.orderForm.months} onChange={(value) => model.updateOrderForm('months', String(value))} /></FormField>
            <FormField label="验证方式" help="DNS：添加 TXT 记录；文件：上传验证文件到网站；邮箱：接收 CA 确认邮件。泛域名必须 DNS。">
              <RadioGroup label="验证方式" button value={model.orderForm.validate} onChange={(value) => model.updateOrderForm('validate', value)} options={[{ value: 'dns', label: 'DNS' }, { value: 'file', label: '文件' }, { value: 'email', label: '邮箱' }]} />
            </FormField>
          </div>
        </Panel>
        {model.curAuditType && model.curAuditType !== 'DV' ? (
          <Panel title="OV / EV 联系人与公司信息（必填）" dense>
            <div className="grid gap-3 sm:grid-cols-2">
              {extraFields.map(([key, label, placeholder]) => <FormField key={key} label={label}><Input value={model.extra[key]} onChange={(value) => model.setExtra((current) => ({ ...current, [key]: value }))} placeholder={placeholder} /></FormField>)}
            </div>
          </Panel>
        ) : <Alert tone="neutral" title="DV 证书">DV 证书仅需完成域名控制权验证，无需企业信息。</Alert>}
        {model.quoteText ? <Alert tone="info" title="询价结果">{model.quoteText}</Alert> : null}
        {!eligible && model.inviteStatus ? <Alert tone="warn" title="需要签发资格">尚未验证兑换码：验证有效兑换码（一码一次，激活 7 天窗口）后即可提交订单。</Alert> : null}
      </Drawer>

      <Drawer open={model.chalDlg} title={`验证详情 · ${model.chalRow?.order_id || ''}`} width={860} busy={model.chalLoading || model.verifying || model.syncing} onOpenChange={model.closeChallenge} footer={model.chalRow ? <>
        <Button size="sm" loading={model.chalLoading} onClick={() => void model.refreshChallenge()}>刷新挑战</Button>
        <Button size="sm" loading={model.syncing} onClick={() => void model.syncOrder(model.chalRow!)}>同步状态</Button>
        <Button size="sm" type="primary" loading={model.verifying} disabled={isFinal(model.chalRow.status)} onClick={() => void model.verifyOrder()}>验证完成，触发签发</Button>
      </> : undefined}>
        {model.chalRow ? <>
          <div className="flex flex-col gap-2.5 rounded-xl bg-surface-secondary p-3">
            <div className="flex flex-wrap items-center gap-2">
              <StatusPill label={statusLabel(model.chalRow.status)} tone={statusTone(model.chalRow.status)} />
              <span className="text-xs text-muted">{validateLabel(model.chalRow.validate)}</span>
              <span className="ml-auto font-mono text-xs text-muted">{parseDomains(model.chalRow).join('、')}</span>
            </div>
            <OrderSteps row={model.chalRow} />
          </div>
          {model.chalRow.validate === 'dns' ? <Panel title="DNS 记录（到域名解析处添加 TXT）" flush footer={<span className="text-xs text-muted">「写入 DNS」自动匹配托管该域名的账户并创建 TXT 记录（TTL 600）；也可复制记录值自行到服务商控制台添加。</span>}>
            <DataTable columns={dnsColumns} rows={model.dnsRecords} rowKey={(row) => `${row.host}-${row.value}`} loading={model.chalLoading} emptyTitle="暂无 DNS 验证记录" emptyDescription="点「刷新挑战」从 XinSSL 获取最新验证数据。" ariaLabel="DNS 验证记录" />
          </Panel> : null}
          {model.chalRow.validate === 'email' ? <Panel title="邮箱验证" dense>
            <div className="flex flex-wrap items-end gap-2">
              <FormField label="主域名"><Input className="w-56" value={model.emailDomain} onChange={model.setEmailDomain} placeholder="example.com" /></FormField>
              <Button size="sm" onClick={() => void model.loadEmails()}>查可用邮箱</Button>
            </div>
            {model.emailList.length ? <p className="text-xs text-muted">CA 认可的管理员邮箱后缀：{model.emailList.join('、')}</p> : null}
            <div className="flex flex-wrap items-end gap-2">
              <FormField label="邮箱后缀"><SelectField className="w-60" options={model.emailOptions} value={model.emailSuffix} onChange={(value) => model.setEmailSuffix(String(value))} placeholder="选择或输入" /></FormField>
              <Button size="sm" loading={model.resending} onClick={() => void model.resendEmail()}>重发邮件</Button>
              <Button size="sm" onClick={() => void model.changeWay('dns')}>改为 DNS 验证</Button>
              <Button size="sm" onClick={() => void model.changeWay('file')}>改为文件验证</Button>
            </div>
            <p className="text-xs text-muted">CA 会向 admin@/administrator@/webmaster@ 等管理员邮箱发送确认邮件，点击邮件内链接完成验证。</p>
          </Panel> : null}
          {model.chalRow.validate === 'file' ? <Panel title="文件验证" dense>
            <Alert tone="info" title="文件验证">将 CA 给定的验证文件上传到站点指定路径（通常为 /.well-known/pki-validation/ 目录），保证可通过 HTTP 访问后点「触发验证」。</Alert>
            <CodeBlock code={JSON.stringify(model.chalData, null, 2)} />
          </Panel> : null}
          {model.chalRow.validate !== 'file' && model.rawChal ? (
            <details className="rounded-xl bg-surface-secondary px-3 py-2">
              <summary className="cursor-pointer select-none text-xs text-muted">原始挑战数据</summary>
              <CodeBlock code={model.rawChal} className="mt-2 max-h-72" />
            </details>
          ) : null}
        </> : null}
      </Drawer>

      <Dialog open={model.inviteDlg} title="验证兑换码" width={480} confirmLoading={model.redeeming} okText="验证" onOpenChange={model.setInviteDlg} onOk={() => void model.redeemInvite()}>
        <Alert tone="neutral" title="签发资格">
          签发付费 SSL 证书前需验证一个有效兑换码；每个兑换码仅可使用一次，验证成功即激活签发资格窗口（默认 7 天），到期后可验证新码开启新窗口。
          {model.inviteStatus?.code_formatted ? <>你当前使用的兑换码：<b className="font-mono">{model.inviteStatus.code_formatted}</b>{model.inviteStatus.expires_at ? <>（{new Date(model.inviteStatus.expires_at).toLocaleString()} 到期）</> : null}</> : null}
        </Alert>
        <FormField label="兑换码（48 位）" help="12 组四位字符，如 XXXX-XXXX-…-XXXX（大小写与连字符可省略）">
          <Input value={model.inviteInput} onChange={model.updateInviteInput} className="font-mono text-sm uppercase" placeholder="XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX-XXXX" aria-label="兑换码" />
        </FormField>
      </Dialog>

      <Dialog open={model.inviteKeyDlg} title="兑换码密钥" width={560} confirmLoading={model.inviteKeySaving} okText="保存" onOpenChange={model.setInviteKeyDlg} onOk={() => void model.saveInviteKey()}>
        <Alert tone="neutral" title="离线兑换码">
          兑换码由配套签发工具离线生成，面板只负责解析验真。此处录入工具生成的 HMAC 密钥（64 位 hex），与工具保持一致即可验证码真伪；更换密钥后旧码全部失效。
          {model.inviteKeyInfo?.key_masked ? <>当前密钥 <b className="font-mono">{model.inviteKeyInfo.key_masked}</b>。</> : '尚未配置：配置前兑换码无法验证。'}
        </Alert>
        <FormField label="密钥（64 位 hex）" help="在签发工具「密钥」页复制">
          <PasswordInput value={model.inviteKeyInput} onChange={model.updateInviteKeyInput} className="font-mono text-xs" placeholder="由签发工具复制" />
        </FormField>
      </Dialog>
    </Panel>
  )
}
