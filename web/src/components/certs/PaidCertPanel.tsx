import { RefreshCw } from 'lucide-react'
import { Alert, Button, CodeBlock, DataTable, Drawer, FormField, Input, Panel, RadioGroup, SelectField, StatusPill, TextAreaField, type DataTableColumn } from '../kit'
import { isFinal, parseDomains, statusTone, usePaidCertModel, validateLabel, type DNSRecord, type PaidOrder, type PaidProduct } from './usePaidCertModel'

export function PaidCertPanel({ onImported }: { onImported?: () => void }) {
  const model = usePaidCertModel(onImported)
  const orderColumns: DataTableColumn<PaidOrder>[] = [
    { key: 'order_id', header: '订单号', width: 130, cell: (row) => <b className="font-mono">{row.order_id}</b> },
    { key: 'product', header: '产品', width: 150, cell: (row) => <span>{row.product_name || row.product_id}{row.audit_type ? <StatusPill label={row.audit_type} tone="info" /> : null}</span> },
    { key: 'domains', header: '域名', width: 200, cell: (row) => <div className="truncate font-mono" title={parseDomains(row).join(', ')}>{parseDomains(row).join(', ')}</div> },
    { key: 'validate', header: '验证', width: 80, cell: (row) => <StatusPill label={row.validate} tone="neutral" /> },
    { key: 'status', header: '状态', width: 120, cell: (row) => <StatusPill label={row.status} tone={statusTone(row.status)} /> },
    { key: 'amount', header: '金额', width: 90, align: 'end', cell: (row) => <span className="font-mono">{row.amount || '-'}</span> },
    { key: 'imported', header: '已导入', width: 80, cell: (row) => row.cert_dir ? <StatusPill label="已导入" tone="ok" /> : <span className="text-muted">-</span> },
    { key: 'actions', header: '操作', width: 270, align: 'end', cell: (row) => <div className="flex flex-wrap justify-end gap-1">
      <Button type="text" size="sm" onClick={() => model.openChallenge(row)}>验证</Button>
      <Button type="text" size="sm" loading={model.syncing} onClick={() => void model.syncOrder(row)}>同步</Button>
      {!row.cert_dir ? <Button type="text" size="sm" onClick={() => void model.importCert(row)}>导入证书</Button> : <Button type="text" size="sm" onClick={() => void model.downloadZip(row)}>下载</Button>}
      {!isFinal(row.status) ? <Button type="danger-ghost" size="sm" onClick={() => void model.cancelOrder(row)}>取消</Button> : null}
      <Button type="danger-ghost" size="sm" onClick={() => void model.removeLocal(row)}>删除</Button>
    </div> }
  ]
  const productColumns: DataTableColumn<PaidProduct>[] = [
    { key: 'id', header: 'ID', width: 70, cell: (row) => <span className="font-mono">{row.id}</span> },
    { key: 'name', header: '名称', width: 180, cell: (row) => <b>{model.productField(row, 'name')}</b> },
    { key: 'brand', header: '品牌', width: 110, cell: (row) => model.productField(row, 'brand') || model.productField(row, 'brand_key') },
    { key: 'type', header: '类型', width: 80, cell: (row) => <StatusPill label={model.productField(row, 'audit_type') || '-'} tone="info" /> },
    { key: 'price', header: '价格', width: 120, align: 'end', cell: (row) => <span className="font-mono">{model.productField(row, 'price') || '-'}</span> },
    { key: 'actions', header: '操作', width: 150, align: 'end', cell: (row) => <div className="flex justify-end gap-1"><Button type="text" size="sm" onClick={() => void model.quoteProduct(row)}>询价</Button><Button type="text" size="sm" onClick={() => model.startOrder(row)}>申请</Button></div> }
  ]
  const dnsColumns: DataTableColumn<DNSRecord>[] = [
    { key: 'host', header: '主机记录', width: 220, cell: (row) => <span className="font-mono">{row.host}</span> },
    { key: 'value', header: '记录值', width: 260, cell: (row) => <div className="truncate font-mono" title={row.value}>{row.value}</div> },
    { key: 'actions', header: '操作', width: 130, align: 'end', cell: (row) => <Button type="text" size="sm" loading={model.writing === row.host} onClick={() => void model.writeDNS(row)}>写入 DNS</Button> }
  ]
  const extraFields: Array<[keyof typeof model.extra, string, string?]> = [
    ['contact_name', '联系人姓名', '张三'], ['contact_phone', '联系人电话', '手机号'], ['contact_email', '联系人邮箱', 'name@company.com'], ['org_name', '公司名称', '营业执照企业全称'],
    ['org_unit', '部门'], ['org_phone', '公司电话'], ['org_address', '公司地址'], ['org_city', '城市'], ['org_province', '省份'], ['org_country', '国家', 'CN'], ['org_postal_code', '邮编']
  ]

  return (
    <section className="flex min-w-0 flex-col rounded-2xl bg-surface shadow-[var(--card-shadow)]">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-separator px-4 py-3">
        <div><h2 className="text-sm font-semibold">付费证书</h2><p className="text-xs text-muted">购买商业 SSL 证书（DV / OV / EV），下单扣减付费接口账户余额；签发后一键导入证书库并部署到网站。</p></div>
        <div className="flex flex-wrap items-center gap-2">
          {model.balanceText ? <StatusPill label={`余额 ${model.balanceText}`} tone="info" /> : null}
          <StatusPill label={`${model.orders.length} 笔订单`} tone="neutral" />
          <Button size="sm" onClick={() => void model.loadBalance()}>查余额</Button>
          <Button size="sm" type="primary" onClick={model.openProducts}>申请付费证书</Button>
          <Button size="sm" icon={RefreshCw} onClick={() => void model.loadOrders()}>刷新</Button>
        </div>
      </header>
      <p className="border-b border-separator px-4 py-2 text-xs leading-5 text-muted">商业证书支持泛域名（仅 DNS 验证）；验证完成后点「触发验证」由 CA 复核签发；未签发订单取消后余额退回。</p>
      <DataTable columns={orderColumns} rows={model.orders} rowKey={(row) => String(row.id)} loading={model.loading} emptyTitle="还没有付费证书订单" emptyDescription="点「申请付费证书」从产品目录选择套餐开始。" ariaLabel="付费证书订单" />

      <Drawer open={model.prodDlg} title="付费证书产品目录" width={960} busy={model.loadingProducts} onOpenChange={model.setProdDlg}>
        <div className="flex flex-wrap items-end gap-3"><FormField label="类型"><SelectField className="w-40" options={model.productFilterOptions} value={model.prodFilter} onChange={(value) => { model.setProdFilter(String(value)); void model.loadProducts(String(value)) }} /></FormField><Button size="sm" loading={model.loadingProducts} onClick={() => void model.loadProducts()}>刷新产品</Button></div>
        <DataTable columns={productColumns} rows={model.products} rowKey={(row) => String(row.id)} loading={model.loadingProducts} emptyTitle="没有产品数据" emptyDescription="付费接口暂时不可用，请稍后重试。" ariaLabel="付费证书产品" />
        {model.quoteText ? <p className="text-xs text-muted">最近询价：{model.quoteText}</p> : null}
      </Drawer>

      <Drawer open={model.orderDlg} title={`申请付费证书${model.curProdName ? ' · ' + model.curProdName : ''}`} width={860} busy={model.submitting || model.quoting} onOpenChange={model.setOrderDlg} footer={<><Button loading={model.quoting} disabled={model.submitting} onClick={() => void model.doQuote()}>询价</Button><Button type="text" disabled={model.submitting || model.quoting} onClick={() => model.setOrderDlg(false)}>取消</Button><Button type="primary" loading={model.submitting} disabled={model.quoting} onClick={() => void model.submitOrder()}>提交订单（扣余额）</Button></>}>
        <Panel title="产品与域名" dense>
          <FormField label="产品"><Input value={model.curProdName || '请从产品目录选择'} onChange={() => {}} disabled /></FormField>
          <FormField label="域名（每行一个或逗号分隔，泛域名写 *.example.com）" help="通配符仅支持 DNS 验证；多域名需产品支持（SAN 数量见产品说明）。"><TextAreaField value={model.orderForm.domains} onChange={(value) => model.updateOrderForm('domains', value)} rows={3} className="font-mono text-xs" placeholder={'example.com\nwww.example.com'} /></FormField>
          <FormField label="有效期（月）"><SelectField className="w-44" options={model.monthOptions} value={model.orderForm.months} onChange={(value) => model.updateOrderForm('months', String(value))} /></FormField>
          <FormField label="验证方式" help="DNS：添加 TXT 记录；文件：上传验证文件到网站；邮箱：接收 CA 确认邮件。泛域名必须 DNS。"><RadioGroup label="验证方式" button value={model.orderForm.validate} onChange={(value) => model.updateOrderForm('validate', value)} options={[{ value: 'dns', label: 'DNS' }, { value: 'file', label: '文件' }, { value: 'email', label: '邮箱' }]} /></FormField>
        </Panel>
        {model.curAuditType && model.curAuditType !== 'DV' ? <Panel title="OV / EV 联系人与公司信息（必填）" dense><div className="grid gap-3 sm:grid-cols-2">{extraFields.map(([key, label, placeholder]) => <FormField key={key} label={label}><Input value={model.extra[key]} onChange={(value) => model.setExtra((current) => ({ ...current, [key]: value }))} placeholder={placeholder} /></FormField>)}</div></Panel> : <Alert tone="neutral" title="DV 证书">DV 证书仅需完成域名控制权验证，无需企业信息。</Alert>}
        {model.quoteText ? <p className="text-xs text-muted">询价：{model.quoteText}</p> : null}
      </Drawer>

      <Drawer open={model.chalDlg} title={`验证详情 · ${model.chalRow?.order_id || ''}`} width={960} busy={model.chalLoading || model.verifying || model.syncing} onOpenChange={model.closeChallenge} footer={model.chalRow ? <><Button size="sm" loading={model.chalLoading} onClick={() => void model.refreshChallenge()}>刷新挑战</Button><Button size="sm" loading={model.syncing} onClick={() => void model.syncOrder(model.chalRow!)}>同步状态</Button><Button size="sm" type="primary" loading={model.verifying} onClick={() => void model.verifyOrder()}>验证完成，触发签发</Button></> : undefined}>
        {model.chalRow ? <>
          <div className="flex flex-wrap items-center gap-3"><StatusPill label={model.chalRow.status} tone={statusTone(model.chalRow.status)} /><span className="text-xs text-muted">{validateLabel(model.chalRow.validate)} · {parseDomains(model.chalRow).join(', ')}</span></div>
          {model.chalRow.validate === 'dns' ? <Panel title="DNS 记录（到域名解析处添加 TXT）" flush footer={<span className="text-xs text-muted">「写入 DNS」自动匹配托管该域名的账户并创建 TXT 记录（TTL 600）；也可自行到服务商控制台添加。</span>}><DataTable columns={dnsColumns} rows={model.dnsRecords} rowKey={(row) => `${row.host}-${row.value}`} loading={model.chalLoading} emptyTitle="暂无 DNS 验证记录" emptyDescription="点「刷新挑战」从 XinSSL 获取最新验证数据。" ariaLabel="DNS 验证记录" /></Panel> : null}
          {model.chalRow.validate === 'email' ? <Panel title="邮箱验证" dense>
            <div className="flex flex-wrap items-end gap-2"><FormField label="主域名"><Input className="w-56" value={model.emailDomain} onChange={model.setEmailDomain} placeholder="example.com" /></FormField><Button size="sm" onClick={() => void model.loadEmails()}>查可用邮箱</Button></div>
            {model.emailList.length ? <p className="text-xs text-muted">CA 认可的管理员邮箱后缀：{model.emailList.join('、')}</p> : null}
            <div className="flex flex-wrap items-end gap-2"><FormField label="邮箱后缀"><SelectField className="w-60" options={model.emailOptions} value={model.emailSuffix} onChange={(value) => model.setEmailSuffix(String(value))} placeholder="选择或输入" /></FormField><Button size="sm" loading={model.resending} onClick={() => void model.resendEmail()}>重发邮件</Button><Button size="sm" onClick={() => void model.changeWay('dns')}>改为 DNS 验证</Button><Button size="sm" onClick={() => void model.changeWay('file')}>改为文件验证</Button></div>
            <p className="text-xs text-muted">CA 会向 admin@/administrator@/webmaster@ 等管理员邮箱发送确认邮件，点击邮件内链接完成验证。</p>
          </Panel> : null}
          {model.chalRow.validate === 'file' ? <Panel title="文件验证" dense><Alert tone="info">将 CA 给定的验证文件上传到站点指定路径（通常为 /.well-known/pki-validation/ 目录），保证可通过 HTTP 访问后点「触发验证」。</Alert><CodeBlock code={JSON.stringify(model.chalData, null, 2)} /></Panel> : null}
          {model.chalRow.validate !== 'file' && model.rawChal ? <Panel title="原始挑战数据" dense><CodeBlock code={model.rawChal} /></Panel> : null}
        </> : null}
      </Drawer>
    </section>
  )
}
