import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'

import NetworkTab from '../../src/pages/Setting/NetworkTab'

// vitest 未开 globals，testing-library 无自动 cleanup，必须显式清理避免 DOM 泄漏
afterEach(cleanup)

// NetworkTab 只依赖 model 的字段（点击才触发副作用），直接构造假 model 渲染。
const baseModel = {
  tls: { tls: true, cert_path: '/data/certs/panel/panel.crt', cert_subject: 'hanyuxin-panel', cert_not_after: '2027-01-01', ca_source: 'builtin', has_ca: true },
  certList: [],
  acmeForm: { domain: '', email: '' },
  acmeIsIP: false,
  caForm: { cert: '', key: '' },
  uploadForm: { cert: '', key: '' },
  extraIps: '',
  nginx: { installed: false, running: false },
  proxyForm: { domain: '', certSel: '', forceHttps: false },
  proxySite: null,
  updateAcmeForm: () => {},
  updateCaForm: () => {},
  updateUploadForm: () => {},
  updateProxyForm: () => {},
  setExtraIps: () => {},
  applyTls: () => {},
  openAcmeDlg: () => {},
  openCaDlg: () => {},
  openUploadDlg: () => {},
  setCaDlg: () => {},
  setUploadDlg: () => {},
  acmeApply: () => {},
  loadTls: () => {},
  loadProxy: () => {},
  installNginx: () => {},
  applyProxy: () => {},
  toggleProxy: () => {},
  removeProxy: () => {},
  viewProxyLog: () => {},
  readPemFile: () => {}
} as any

describe('设置页网络与证书（Let\'s Encrypt IP 签发）', () => {
  it('展示公共 CA 自动续期状态（acme_managed）', () => {
    render(<NetworkTab model={{ ...baseModel, tls: { ...baseModel.tls, acme_managed: { domain: '203.0.113.10', days_left: 4 } } }} />)
    expect(screen.getAllByText(/Let's Encrypt 自动续期/).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/203\.0\.113\.10/).length).toBeGreaterThan(0)
  })

  it('无托管证书时不展示续期状态行', () => {
    render(<NetworkTab model={baseModel} />)
    expect(screen.queryByText(/Let's Encrypt 自动续期/)).toBeNull()
  })

  it('上传现成证书：按钮与弹窗入口存在，cert_source=upload 时显示来源标签', () => {
    render(<NetworkTab model={baseModel} />)
    expect(screen.getAllByText('上传现成证书').length).toBeGreaterThan(0)
    // 默认（非 upload 模式）显示 CA 来源而非上传来源
    expect(screen.getAllByText(/内置面板 CA 可用/).length).toBeGreaterThan(0)
  })

  it('cert_source=upload 时证书来源行切换为自行上传', () => {
    render(<NetworkTab model={{ ...baseModel, tls: { ...baseModel.tls, cert_source: 'upload' } }} />)
    expect(screen.getAllByText(/自行上传的证书对/).length).toBeGreaterThan(0)
    expect(screen.queryByText(/内置面板 CA 可用/)).toBeNull()
  })
})