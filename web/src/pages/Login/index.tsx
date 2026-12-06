import { QRCodeSVG } from 'qrcode.react'
import { InputOTP } from '@heroui/react/input-otp'
import { Spinner } from '@heroui/react/spinner'
import { t } from '../../app/i18n'
import { CheckCircle2, Connection, Lock, RefreshCw, Shield, Smartphone, User } from '../../app/icons'
import { Alert, Button, EmptyState, FormField, Input, PasswordInput, Segmented, StatusPill } from '../../components/kit'
import { useLoginModel } from './useLoginModel'

export default function LoginPage() {
  const model = useLoginModel()

  return (
    <main
      className="min-h-screen bg-background"
      style={model.hasBg ? { backgroundImage: 'var(--app-bg)', backgroundSize: 'cover', backgroundPosition: 'center' } : undefined}
    >
      <div className="grid min-h-screen grid-cols-1 lg:grid-cols-[1.15fr_0.85fr]">
        <aside className="hidden flex-col justify-between gap-6 bg-surface-secondary p-8 lg:flex xl:p-14">
          <div>
            <div className="flex items-center gap-2">
              <span className="grid size-7 place-items-center rounded bg-accent text-sm font-bold text-accent-foreground">{model.brandMark}</span>
              <span className="truncate text-base font-semibold">{model.brandName}</span>
            </div>
            <h1 className="mt-12 text-2xl font-semibold leading-tight tracking-tight xl:text-3xl">
              服务器管理，<br />从一个清晰的入口开始。
            </h1>
            <p className="mt-3 max-w-md text-sm leading-7 text-muted">
              站点、任务、证书、进程与节点集中管理。观察、操作、留痕，都在同一处完成。
            </p>
            <ul className="mt-8 grid gap-3 text-sm text-muted">
              <li className="flex items-center gap-2"><CheckCircle2 className="size-4" />安全入口保护</li>
              <li className="flex items-center gap-2"><CheckCircle2 className="size-4" />会话鉴权与登录锁定</li>
              <li className="flex items-center gap-2"><CheckCircle2 className="size-4" />全量写操作审计</li>
            </ul>
          </div>
          <div className="font-mono text-xs text-muted">{model.brandName} / Hanyuxin Panel</div>
        </aside>

        <section className="flex items-center justify-center border-separator bg-surface p-6 sm:p-10 lg:border-l xl:p-14">
          <div className="flex w-full max-w-md flex-col gap-5">
            <header>
              <div className="flex items-center justify-between gap-3">
                <h2 className="text-xl font-semibold">{t('登录面板')}</h2>
                <StatusPill label="安全入口保护已启用" tone="ok" />
              </div>
              <p className="mt-1 text-sm text-muted">{t('使用管理员分配的账号继续')}</p>
            </header>

            {model.alertMsg ? <Alert tone={model.alertMsg.tone}>{model.alertMsg.text}</Alert> : null}

            {model.oauthBindMode ? (
              <form className="flex flex-col gap-4" onSubmit={(event) => { event.preventDefault(); void model.oauthBind() }}>
                <Alert tone="info">
                  第三方账号 <b>{model.oauthBindMode.providerUser || model.oauthBindMode.provider}</b> 验证成功，请绑定面板账号后自动登录
                </Alert>
                <FormField label={<span className="flex items-center gap-1"><User className="size-3" />{t('用户名')}</span>} required error={model.bindErr.username}>
                  <Input id="bind-username" name="bind-username" autoComplete="username" placeholder={t('用户名')} value={model.bindUsername} onChange={(value) => model.updateBindField('username', value)} error={!!model.bindErr.username} />
                </FormField>
                <FormField label={<span className="flex items-center gap-1"><Lock className="size-3" />{t('密码')}</span>} required error={model.bindErr.password}>
                  <PasswordInput id="bind-password" name="bind-password" autoComplete="current-password" placeholder={t('密码')} value={model.bindPassword} onChange={(value) => model.updateBindField('password', value)} error={!!model.bindErr.password} />
                </FormField>
                {model.bind2fa ? (
                  <FormField label={<span className="flex items-center gap-1"><Shield className="size-3" />{t('两因素验证码')}</span>} required error={model.bindErr.code}>
                    <InputOTP maxLength={6} value={model.bindCode} onChange={(value) => model.updateBindField('code', value)} autoComplete="one-time-code" name="bind-totp" isInvalid={!!model.bindErr.code}>
                      <InputOTP.Group>{[0, 1, 2].map((index) => <InputOTP.Slot key={index} index={index} />)}</InputOTP.Group>
                      <InputOTP.Separator />
                      <InputOTP.Group>{[3, 4, 5].map((index) => <InputOTP.Slot key={index} index={index} />)}</InputOTP.Group>
                    </InputOTP>
                  </FormField>
                ) : null}
                <Button type="primary" block htmlType="submit" loading={model.bindLoading}>{t('绑定并登录')}</Button>
                <Button block onClick={model.cancelOauthBind}>{t('返回登录')}</Button>
              </form>
            ) : (
              <>
                <Segmented<'pwd' | 'qr'> options={model.tabOptions} value={model.tab} onChange={model.changeTab} block />

                {model.tab === 'pwd' ? (
                  <form className="flex flex-col gap-4" onSubmit={(event) => { event.preventDefault(); void model.submit() }}>
                    <FormField label={<span className="flex items-center gap-1"><User className="size-3" />{t('用户名')}</span>} required error={model.fieldErr.username}>
                      <Input id="username" name="username" autoComplete="username" placeholder={t('用户名')} value={model.username} onChange={(value) => model.updateField('username', value)} error={!!model.fieldErr.username} />
                    </FormField>
                    <FormField label={<span className="flex items-center gap-1"><Lock className="size-3" />{t('密码')}</span>} required error={model.fieldErr.password}>
                      <PasswordInput id="password" name="password" autoComplete="current-password" placeholder={t('密码')} value={model.password} onChange={(value) => model.updateField('password', value)} error={!!model.fieldErr.password} />
                    </FormField>
                    <FormField label={<span className="flex items-center gap-1"><Shield className="size-3" />{t('图形验证码')}</span>} required error={model.fieldErr.captcha}>
                      <div className="flex gap-2">
                        <Input
                          id="captcha"
                          name="captcha"
                          className="flex-1"
                          maxLength={4}
                          autoComplete="off"
                          placeholder={t('输入右侧字符，不区分大小写')}
                          value={model.captchaCode}
                          onChange={(value) => model.updateField('captchaCode', value)}
                          error={!!model.fieldErr.captcha}
                        />
                        <button
                          type="button"
                          onClick={model.loadCaptcha}
                          title={t('看不清？点击换一张')}
                          aria-label={t('换一张图形验证码')}
                          className="grid h-10 w-[132px] shrink-0 place-items-center overflow-hidden rounded-md border border-separator bg-surface-secondary transition-opacity hover:opacity-80"
                        >
                          {model.captchaSvg ? <span className="block" dangerouslySetInnerHTML={{ __html: model.captchaSvg }} /> : <Spinner size="sm" color="accent" />}
                        </button>
                      </div>
                    </FormField>
                    {model.need2fa ? (
                      <FormField label={<span className="flex items-center gap-1"><Shield className="size-3" />{t('两因素验证码')}</span>} required error={model.fieldErr.code}>
                        <InputOTP maxLength={6} value={model.totpCode} onChange={(value) => model.updateField('totpCode', value)} autoComplete="one-time-code" name="totp" isInvalid={!!model.fieldErr.code}>
                          <InputOTP.Group>{[0, 1, 2].map((index) => <InputOTP.Slot key={index} index={index} />)}</InputOTP.Group>
                          <InputOTP.Separator />
                          <InputOTP.Group>{[3, 4, 5].map((index) => <InputOTP.Slot key={index} index={index} />)}</InputOTP.Group>
                        </InputOTP>
                      </FormField>
                    ) : null}
                    <Button type="primary" block htmlType="submit" loading={model.loading}>{t('登录')}</Button>
                  </form>
                ) : (
                  <div className="flex flex-col items-center gap-3">
                    {model.qrState !== 'expired' ? (
                      <>
                        <div className="relative grid min-h-52 min-w-52 place-items-center rounded-md border border-separator bg-white p-3">
                          {model.qrText ? <QRCodeSVG value={model.qrText} size={188} level="M" /> : <Spinner size="lg" color="accent" />}
                          {model.qrState === 'scanned' ? (
                            <div className="absolute inset-0 flex flex-col items-center justify-center gap-1 text-sm font-semibold text-black">
                              <Smartphone className="size-7" />已扫码 · 请在手机上确认
                            </div>
                          ) : null}
                        </div>
                        <p className="text-center text-xs text-muted">
                          {model.qrState === 'pending' ? '打开寒语馨面板 APP，使用「扫一扫」扫码登录' : model.qrState === 'scanned' ? '扫码成功，等待手机端确认登录…' : '正在生成二维码…'}
                        </p>
                      </>
                    ) : (
                      <EmptyState compact title="二维码已过期" description="二维码有效期已过，请重新获取" action={<Button type="primary" icon={RefreshCw} onClick={model.startQr}>刷新二维码</Button>} />
                    )}
                  </div>
                )}
              </>
            )}

            {!model.oauthBindMode && model.oauths.length ? (
              <div className="flex flex-col gap-3 border-t border-separator pt-4">
                <div className="text-xs text-muted">{t('或使用第三方账号登录')}</div>
                <div className="flex flex-wrap gap-2">
                  {model.oauths.map((provider) => <Button key={provider.id} block icon={Connection} onClick={() => model.oauthStart(provider.id)}>{provider.label}</Button>)}
                </div>
              </div>
            ) : null}

            <footer className="flex flex-col gap-1 border-t border-separator pt-4 text-xs leading-6 text-muted">
              <strong className="font-semibold text-foreground">安全入口保护已启用</strong>
              <span>连续登录失败会触发锁定，全部写操作可在审计日志中查证。</span>
            </footer>
          </div>
        </section>
      </div>
    </main>
  )
}
