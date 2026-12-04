<template>
  <div class="ui-page">
    <!-- 顶部概览：账号 / 开放 API / 传输安全 / 版本 -->
    <div class="ui-grid ui-grid--4">
      <UiStatCard
        dense
        label="当前账号"
        text
        :value="auth.username || '未登录'"
        :sub="`${sessions.length} 个在线会话`"
        :icon="User"
      />
      <UiStatCard
        dense
        label="开放 API"
        text
        :value="apiToken.enabled ? '已启用' : '未启用'"
        :tone="apiToken.enabled ? 'ok' : 'neutral'"
        :sub="apiToken.enabled ? (apiToken.readonly ? '只读权限' : '按 Token 控制') : '可在「接入与扩展」生成 Token'"
        :icon="ApiOutlined"
      />
      <UiStatCard
        dense
        label="传输安全"
        text
        :value="tls.tls ? 'HTTPS' : 'HTTP'"
        :tone="tls.tls ? 'ok' : 'warn'"
        :sub="tls.has_ca ? '中间 CA 已保存' : '暂无托管 CA'"
        :icon="Stamp"
      />
      <UiStatCard
        dense
        label="面板版本"
        text
        :value="upInfo.has_update ? '可升级' : upInfo.current || '检查中'"
        :tone="upInfo.has_update ? 'warn' : 'ok'"
        :sub="upInfo.has_update ? `最新 ${upInfo.remote || '—'}` : '升级通道已连接'"
        :icon="Rocket"
      />
    </div>

    <UiTabs v-model:active-key="activeTab">
      <!-- ================= 账号与安全 ================= -->
      <UiTabPane key="account" tab="账号与安全">
        <div class="setting-group">
          <div class="ui-page__head">
            <div>
              <div class="ui-page__title">账号与安全</div>
              <div class="ui-page__desc">管理员凭据、二次验证、设备会话与面板外观。</div>
            </div>
            <div class="ui-page__actions">
              <UiStatusPill label="核心配置" tone="info" :dot="false" />
            </div>
          </div>

          <div class="ui-grid ui-grid--2 ui-grid--top">
            <UiPanel title="面板名称" description="自定义侧栏左上角与登录页显示的名称（1-40 字）；留空恢复默认「寒语馨面板」" :icon="Setting">
              <UiForm>
                <UiFormItem label="面板名称">
                  <UiInput v-model="panelNameForm" placeholder="寒语馨面板" :maxlength="40" :disabled="!isAdmin" />
                </UiFormItem>
              </UiForm>
              <UiAlert v-if="!isAdmin" tone="neutral">仅管理员可修改面板名称。</UiAlert>
              <template #footer>
                <UiButton type="primary" :loading="savingPanelName" :disabled="!isAdmin" @click="savePanelName">保存名称</UiButton>
              </template>
            </UiPanel>

            <UiPanel title="账号信息" description="修改登录用户名；初始随机用户名建议尽快改为易记名称" :icon="User">
              <UiForm>
                <UiFormItem label="当前用户名">
                  <span class="ui-mono"><b>{{ auth.username }}</b></span>
                </UiFormItem>
                <UiFormItem label="新用户名">
                  <UiInput v-model="newUsername" placeholder="3-64 位，字母/数字/_/-" />
                </UiFormItem>
              </UiForm>
              <UiAlert tone="neutral">修改后需用新用户名重新登录；SSH 首次输出的初始凭据文件将在你首次修改密码后自动删除。</UiAlert>
              <template #footer>
                <UiButton type="primary" :loading="savingName" @click="saveUsername">保存用户名</UiButton>
              </template>
            </UiPanel>
          </div>

          <div class="ui-grid ui-grid--2 ui-grid--top">
            <UiPanel title="修改管理员密码" description="新密码至少 8 位，修改后当前会话保持有效" :icon="Lock">
              <UiForm>
                <UiFormItem label="原密码">
                  <UiInputPassword v-model="form.old" autocomplete="current-password" />
                </UiFormItem>
                <UiFormItem label="新密码">
                  <UiInputPassword v-model="form.n1" placeholder="至少 8 位" autocomplete="new-password" />
                </UiFormItem>
                <UiFormItem label="确认密码">
                  <UiInputPassword v-model="form.n2" autocomplete="new-password" @press-enter="submit" />
                </UiFormItem>
              </UiForm>
              <template #footer>
                <UiButton type="primary" :loading="saving" @click="submit">修改密码</UiButton>
              </template>
            </UiPanel>

            <UiPanel title="两因素验证（TOTP）" description="启用后登录需输入验证器 App 的 6 位动态码" :icon="Shield">
              <template #actions>
                <UiButton size="sm" type="primary" @click="setup2fa">开始绑定</UiButton>
                <UiButton size="sm" type="danger-ghost" @click="disable2fa">解除绑定</UiButton>
              </template>

              <template v-if="faSecret">
                <p class="ui-hint">
                  用寒语馨面板 APP「扫码绑定」扫描以下二维码（APP 即验证器，动态码在 APP 内查看）；也可手动录入密钥到其他验证器后输入动态码确认：
                </p>
                <div class="ui-row ui-row--top">
                  <div class="qr-box">
                    <QrcodeVue :value="faURL" :width="170" error-correction-level="M" />
                  </div>
                  <div class="ui-col ui-grow">
                    <div>
                      <div class="ui-field__label">密钥</div>
                      <div class="ui-mono mono-wrap"><b>{{ faSecret }}</b></div>
                    </div>
                    <div>
                      <div class="ui-field__label">otpauth 地址</div>
                      <div class="ui-hint ui-mono mono-wrap">{{ faURL }}</div>
                    </div>
                  </div>
                </div>
                <div class="ui-row">
                  <UiInput v-model="faCode" placeholder="6 位动态码" class="ui-mono" style="width: 180px" maxlength="6" />
                  <UiButton type="primary" :loading="faSaving" @click="confirm2fa">确认启用</UiButton>
                </div>
              </template>
              <UiAlert v-else tone="neutral">尚未绑定或已解除。</UiAlert>
            </UiPanel>
          </div>

          <UiPanel title="背景设置" description="面板全局背景（登录页与内页共用）：上传图片或填外链地址，清除后恢复纯色底" :icon="Sunny">
            <UiDescriptions>
              <UiDescriptionsItem label="当前背景">
                <UiStatusPill v-if="bgCfg.mode === 'upload'" label="已上传图片" tone="ok" :dot="false" />
                <UiStatusPill v-else-if="bgCfg.mode === 'url'" label="外链图片" tone="info" :dot="false" />
                <UiStatusPill v-else label="纯色底（未设置）" tone="neutral" :dot="false" />
              </UiDescriptionsItem>
              <UiDescriptionsItem v-if="bgPreview" label="预览">
                <img :src="bgPreview" alt="背景预览" class="bg-preview" />
              </UiDescriptionsItem>
            </UiDescriptions>

            <UiForm>
              <UiFormItem label="上传背景图（≤8MB，jpg/png/webp/gif）" help="上传后立即生效，页面背景会切换为该图片。">
                <UiUpload accept=".jpg,.jpeg,.png,.webp,.gif" :disabled="!isAdmin || bgUploading" :before-upload="checkBgFile" @select="uploadBg">
                  <UiButton :loading="bgUploading" :disabled="!isAdmin">选择图片上传…</UiButton>
                </UiUpload>
              </UiFormItem>
              <UiFormItem label="或填写图片外链地址">
                <div class="ui-input-group">
                  <UiInput v-model="bgUrl" placeholder="https://…/background.jpg" :disabled="!isAdmin" @press-enter="saveBgUrl" />
                  <UiButton :loading="bgSaving" :disabled="!isAdmin" @click="saveBgUrl">应用外链</UiButton>
                </div>
              </UiFormItem>
            </UiForm>

            <template #footer>
              <UiButton v-if="bgCfg.mode !== 'none'" type="danger" :loading="bgSaving" :disabled="!isAdmin" @click="clearBg">清除背景（恢复纯色底）</UiButton>
              <UiButton size="sm" :icon="Reload" @click="loadBg">刷新</UiButton>
            </template>
          </UiPanel>

          <UiPanel title="侧边栏功能开关" description="按需隐藏侧边栏中的功能模块，全局生效；仪表盘与系统设置始终显示" :icon="Menu">
            <template #actions>
              <UiButton size="sm" :icon="Reload" @click="loadNavHidden">刷新</UiButton>
            </template>

            <div class="nav-groups">
              <div v-for="g in navToggleGroups" :key="g.label">
                <div class="nav-group__label">{{ g.label }}</div>
                <div class="nav-grid">
                  <div v-for="it in g.items" :key="it.path" class="nav-item">
                    <span class="nav-item__name">{{ it.label }}</span>
                    <UiSwitch
                      size="sm"
                      :checked="!navHidden.includes(it.path)"
                      :disabled="!isAdmin"
                      :aria-label="`显示 ${it.label}`"
                      @change="(v: boolean) => toggleNav(it.path, !!v)"
                    />
                  </div>
                </div>
              </div>
            </div>

            <UiAlert tone="info">开关打开=显示，关闭=隐藏；隐藏仅收起侧边栏入口，不改变接口权限，直接输入网址仍可访问对应页面。</UiAlert>

            <template #footer>
              <UiButton type="primary" :loading="navSaving" :disabled="!isAdmin" @click="saveNavHidden">保存显示设置</UiButton>
              <UiButton :disabled="!isAdmin" @click="resetNavHidden">全部显示</UiButton>
              <UiStatusPill v-if="!isAdmin" label="仅管理员可修改" tone="neutral" :dot="false" />
            </template>
          </UiPanel>

          <UiPanel title="在线会话" description="当前账号在其他设备的登录会话，可踢出；可配置超时自动踢出策略" :icon="Platform">
            <template #actions>
              <UiButton
                size="sm"
                type="danger-ghost"
                :loading="revokingOthers"
                :disabled="!sessions.some((x: any) => !x.current)"
                @click="revokeOthers"
              >退出其他设备</UiButton>
              <UiButton size="sm" :icon="Reload" @click="loadSessions">刷新</UiButton>
            </template>

            <UiForm layout="inline">
              <UiFormItem label="不在线超过" help="距最后一次访问超时即自动踢出">
                <UiSelect v-model="sessionPolicy.offline" size="sm" :options="policyOptions" style="width: 140px" />
              </UiFormItem>
              <UiFormItem label="不登录超过" help="距登录时间超时即自动踢出">
                <UiSelect v-model="sessionPolicy.notLogin" size="sm" :options="policyOptions" style="width: 140px" />
              </UiFormItem>
              <UiFormItem>
                <UiButton size="sm" type="primary" :loading="policySaving" @click="savePolicy">保存策略</UiButton>
              </UiFormItem>
              <UiFormItem v-if="!isAdmin">
                <UiStatusPill label="仅管理员可修改" tone="neutral" :dot="false" />
              </UiFormItem>
            </UiForm>

            <UiTable :data="sessions" empty-title="没有在线会话">
              <UiColumn label="IP / 归属地" width="190">
                <template #default="{ row }">
                  <span class="ui-mono">{{ row.ip }}</span>
                  <div v-if="ipLocText(row)" class="ui-muted ui-truncate" style="font-size: 12px; line-height: 1.4" :title="ipISPText(row)">{{ ipLocText(row) }}</div>
                </template>
              </UiColumn>
              <UiColumn label="客户端" width="150">
                <template #default="{ row }">
                  <UiStatusPill v-if="row.client === 'app'" :label="'APP' + (row.device_name ? ' · ' + row.device_name : '')" tone="ok" :dot="false" />
                  <UiStatusPill v-else label="Web" tone="info" :dot="false" />
                </template>
              </UiColumn>
              <UiColumn label="设备" min-width="220">
                <template #default="{ row }">
                  <span class="ui-muted ui-truncate" :title="row.ua">{{ row.ua }}</span>
                </template>
              </UiColumn>
              <UiColumn label="最近在线" width="170">
                <template #default="{ row }"><span class="ui-mono">{{ row.last_active }}</span></template>
              </UiColumn>
              <UiColumn label="过期" width="170">
                <template #default="{ row }"><span class="ui-mono">{{ row.expires }}</span></template>
              </UiColumn>
              <UiColumn label="操作" width="90" align="right">
                <template #default="{ row }">
                  <UiButton v-if="!row.current" type="text" size="sm" @click="revoke(row)">踢出</UiButton>
                  <UiStatusPill v-else label="本设备" tone="info" :dot="false" />
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>
        </div>
      </UiTabPane>

      <!-- ================= 接入与扩展 ================= -->
      <UiTabPane key="access" tab="接入与扩展">
        <div class="setting-group">
          <div class="ui-page__head">
            <div>
              <div class="ui-page__title">接入与扩展</div>
              <div class="ui-page__desc">面向脚本、AI 客户端与移动端的连接配置。</div>
            </div>
            <div class="ui-page__actions">
              <UiStatusPill :label="apiToken.enabled ? 'API 已启用' : 'API 未启用'" :tone="apiToken.enabled ? 'ok' : 'neutral'" :dot="false" />
            </div>
          </div>

          <UiPanel title="开放 API Token" description="供外部脚本直调面板 API（Authorization: Bearer），与 MCP Token 相互独立、密钥与权限各自配置" :icon="ApiOutlined">
            <template #actions>
              <UiButton size="sm" :icon="Reload" @click="loadTokens">刷新</UiButton>
            </template>

            <UiDescriptions>
              <UiDescriptionsItem label="状态">
                <UiStatusPill :label="apiToken.enabled ? '已启用' : '未启用'" :tone="apiToken.enabled ? 'ok' : 'warn'" :dot="false" />
              </UiDescriptionsItem>
              <UiDescriptionsItem label="Token">
                <div class="ui-row ui-row--tight">
                  <span class="ui-mono mono-wrap">{{
                    apiToken.token
                      ? apiRevealed ? apiToken.token : apiToken.token.slice(0, 8) + '••••••••'
                      : apiToken.hashed ? '已保存（仅生成时展示一次，如需查看请重置）' : '—'
                  }}</span>
                  <UiButton v-if="apiToken.token" type="text" size="sm" @click="apiRevealed = !apiRevealed">{{ apiRevealed ? '隐藏' : '显示' }}</UiButton>
                </div>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="权限">
                <UiStatusPill :label="apiPermLabel" :tone="apiToken.readonly ? 'warn' : 'neutral'" :dot="false" />
              </UiDescriptionsItem>
            </UiDescriptions>

            <div class="ui-row">
              <UiButton type="primary" :loading="tokenBusy" @click="genToken('api')">{{ apiToken.enabled ? '重置 Token' : '生成 Token 启用' }}</UiButton>
              <UiButton v-if="apiToken.enabled" type="danger" :loading="tokenBusy" @click="clearToken('api')">禁用开放 API</UiButton>
            </div>

            <UiForm v-if="apiToken.enabled">
              <UiFormItem label="权限模式">
                <UiSegmented v-model:value="apiPermForm.mode" :options="permModeOptions" />
              </UiFormItem>
              <UiFormItem v-if="apiPermForm.mode === 'custom'" label="按模块授权">
                <UiCheckboxGroup v-model:value="apiPermForm.scopes" class="scope-grid" :options="scopeOptions(apiToken)" />
              </UiFormItem>
              <UiFormItem>
                <UiCheckbox v-model:checked="apiPermForm.readonly">只读模式（仅允许查询类请求，所有写操作将被拒绝）</UiCheckbox>
              </UiFormItem>
            </UiForm>

            <UiAlert tone="warn">
              Token 等效管理员权限：仅经 HTTPS 调用，泄露后立即重置。REST 示例：<span class="ui-mono">curl -H "Authorization: Bearer &lt;token&gt;" {{ panelOrigin }}/api/sites</span>
            </UiAlert>

            <template v-if="apiToken.enabled" #footer>
              <span class="ui-hint ui-grow">保存立即生效，Token 值不变，客户端无需重新配置</span>
              <UiButton size="sm" type="primary" :loading="permSaving" @click="savePerm('api')">保存权限</UiButton>
            </template>
          </UiPanel>

          <UiPanel title="MCP 服务" description="连接常用 AI 工具（Trae / Claude / Cursor 等），用自然语言管理面板" :icon="BranchesOutlined">
            <template #actions>
              <UiButton size="sm" :type="mcpToken.enabled ? 'danger-ghost' : 'primary'" :loading="tokenBusy" @click="mcpToken.enabled ? clearToken('mcp') : genToken('mcp')">
                {{ mcpToken.enabled ? '停止服务' : '启用服务' }}
              </UiButton>
            </template>

            <UiDescriptions>
              <UiDescriptionsItem label="MCP 服务">
                <UiStatusPill :label="mcpToken.enabled ? '运行正常' : '未启用'" :tone="mcpToken.enabled ? 'ok' : 'neutral'" />
              </UiDescriptionsItem>
              <UiDescriptionsItem label="防火墙">
                <UiStatusPill :label="fwLabel" :tone="fwOk ? 'ok' : 'warn'" :dot="false" />
              </UiDescriptionsItem>
              <UiDescriptionsItem label="HTTPS">
                <UiStatusPill :label="tlsEnabled ? '正常' : '未启用'" :tone="tlsEnabled ? 'ok' : 'warn'" :dot="false" />
              </UiDescriptionsItem>
              <UiDescriptionsItem label="今日调用">
                <span class="ui-mono"><b>{{ mcpToken.today_calls ?? 0 }}</b></span> 次
              </UiDescriptionsItem>
            </UiDescriptions>

            <UiPanel dense title="步骤一：设置当前 MCP 访问权限" :icon="Lock">
              <template #actions>
                <UiStatusPill :label="mcpPermLabel === '—' ? '未配置' : mcpPermLabel" :tone="mcpToken.readonly ? 'warn' : 'neutral'" :dot="false" />
              </template>
              <p class="ui-hint">为 MCP Token 配置权限模式与模块授权（与开放 API Token 相互独立；自定义权限需包含「MCP 工具」模块）。</p>
              <template v-if="mcpToken.enabled">
                <UiForm>
                  <UiFormItem label="权限模式">
                    <UiSegmented v-model:value="mcpPermForm.mode" :options="permModeOptions" />
                  </UiFormItem>
                  <UiFormItem v-if="mcpPermForm.mode === 'custom'" label="按模块授权">
                    <UiCheckboxGroup v-model:value="mcpPermForm.scopes" class="scope-grid" :options="scopeOptions(mcpToken)" />
                  </UiFormItem>
                  <UiFormItem>
                    <UiCheckbox v-model:checked="mcpPermForm.readonly">只读模式（MCP 工具内仅执行查询类操作）</UiCheckbox>
                  </UiFormItem>
                </UiForm>
                <div class="ui-row">
                  <UiButton size="sm" type="primary" :loading="permSaving" @click="savePerm('mcp')">保存权限</UiButton>
                </div>
              </template>
            </UiPanel>

            <UiPanel dense title="步骤二：复制 MCP 安装提示词文档" :icon="CopyOutlined">
              <p class="ui-hint">
                获取安装提示词并粘贴至 AI 工具执行，Agent 将按文档自行完成接入（读取信息 → 处理证书 → 写入配置 → 验证）。提示词包含 Token 等敏感信息，请勿转发或泄露。
              </p>
              <div>
                <UiButton v-if="!promptShown" :disabled="!mcpToken.enabled" :loading="guideLoading" type="primary" @click="loadAgentGuide">获取安装提示词</UiButton>
                <template v-else>
                  <UiCodeBlock :content="mcpPrompt" label="MCP 安装提示词（整篇复制，粘贴至 AI 工具执行）" />
                  <div class="ui-row ui-mt-2">
                    <UiButton size="sm" @click="copyPrompt">复制提示词</UiButton>
                    <UiButton size="sm" type="text" @click="promptShown = false">隐藏</UiButton>
                  </div>
                </template>
              </div>
            </UiPanel>
          </UiPanel>

          <div class="ui-grid ui-grid--2 ui-grid--top">
            <UiPanel title="移动 APP" description="安卓 APP 连接与自更新：对外地址用于扫码登录二维码；APK 地址供 APP 检查更新与下载" :icon="Iphone">
              <UiForm>
                <UiFormItem label="面板对外地址">
                  <UiInput v-model="appForm.public_url" placeholder="留空按反代头/请求头自动推导，如 https://panel.hanyuxin.cn" />
                </UiFormItem>
                <UiFormItem label="APK 下载地址">
                  <UiInput v-model="appForm.apk_url" placeholder="https://…/hanyuxin-panel.apk" />
                </UiFormItem>
                <UiFormItem label="APP 最新版本">
                  <UiInput v-model="appForm.latest_version" placeholder="如 1.0.0（APP 启动时比对提示更新）" />
                </UiFormItem>
                <UiFormItem label="更新说明">
                  <UiTextarea v-model="appForm.release_notes" :rows="3" placeholder="本版更新内容" />
                </UiFormItem>
              </UiForm>
              <template #footer>
                <UiButton size="sm" type="primary" @click="bindDlg = true">绑定移动 APP</UiButton>
                <UiButton size="sm" type="primary" :loading="appSaving" @click="saveAppConfig">保存 APP 配置</UiButton>
              </template>
            </UiPanel>

            <UiPanel title="CDN 加速（恒枢云 SCDN）" description="网站创建时可一键接入恒枢云 CDN：自动建 CDN 站点、上传绑定证书、自动配置 CNAME 解析。先在此手动保存 API 密钥。" :icon="CloudServerOutlined">
              <template #actions>
                <UiButton size="sm" :icon="Reload" @click="loadCdnStatus">刷新</UiButton>
              </template>

              <UiDescriptions>
                <UiDescriptionsItem label="API 密钥">
                  <UiStatusPill v-if="cdnStatus.configured && cdnStatus.valid" label="已配置 · 有效" tone="ok" :dot="false" />
                  <UiStatusPill v-else-if="cdnStatus.configured" label="已配置 · 已失效" tone="danger" :dot="false" />
                  <UiStatusPill v-else label="未配置" tone="neutral" :dot="false" />
                </UiDescriptionsItem>
                <UiDescriptionsItem v-if="cdnStatus.username" label="绑定账号">
                  <span class="ui-mono">{{ cdnStatus.username }}</span>
                </UiDescriptionsItem>
                <UiDescriptionsItem v-if="cdnStatus.configured && !cdnStatus.valid" label="失效原因">
                  <span class="ui-muted">{{ cdnStatus.error }}</span>
                </UiDescriptionsItem>
                <UiDescriptionsItem v-if="cdnPackages.length" label="已购套餐">
                  <span class="ui-mono">{{ cdnPackages.map(pkgLabel).join('；') }}</span>
                </UiDescriptionsItem>
                <UiDescriptionsItem v-if="cdnStatus.server_ip" label="服务器公网 IP">
                  <span class="ui-mono">{{ cdnStatus.server_ip }}</span>
                </UiDescriptionsItem>
              </UiDescriptions>

              <UiForm>
                <UiFormItem label="API 密钥" help="保存时即到恒枢云校验有效性，密钥加密存储于面板数据库；接入需账户已购买 CDN 套餐且流量未超限。">
                  <UiInputPassword v-model="cdnKeyForm.key" placeholder="恒枢云控制台 →「API 密钥」复制（64 位十六进制）" autocomplete="off" />
                </UiFormItem>
              </UiForm>

              <template #footer>
                <UiButton type="primary" :loading="cdnKeySaving" @click="saveCdnKey">保存并验证</UiButton>
                <UiButton v-if="cdnStatus.configured" type="danger" :loading="cdnKeySaving" @click="clearCdnKey">清除密钥</UiButton>
              </template>
            </UiPanel>
          </div>

          <UiPanel title="第三方登录（OAuth）" description="自定义 OAuth/OIDC 提供商（Keycloak / Authentik / Auth0 / Okta / Casdoor 等均可），可添加多个；启用后用户可在登录页用第三方账号登录面板，首次登录需绑定面板账号，也可开启自动注册直接建号" :icon="LinkOutlined">
            <template #actions>
              <UiButton size="sm" :icon="Reload" :loading="oauthLoading" @click="loadOAuth">刷新</UiButton>
            </template>

            <UiAlert tone="info">
              回调地址需与提供商控制台中所填完全一致；三端点地址可从 IdP 的 <span class="ui-mono">{{ panelOrigin }}/.well-known/openid-configuration</span> 发现文档复制。密钥加密存储于面板数据库。
            </UiAlert>

            <UiForm>
              <UiFormItem label="全局策略" help="自动注册的账号无密码（仅可经第三方登录），可在「用户管理」重置密码。">
                <div class="ui-row">
                  <UiCheckbox v-model:checked="oauthGlobal.auto_register">自动注册（未绑定用户首次登录自动创建账号，默认关闭）</UiCheckbox>
                  <UiSelect v-if="oauthGlobal.auto_register" v-model="oauthGlobal.auto_role" :options="oauthRoleOptions" style="width: 190px" />
                </div>
              </UiFormItem>
            </UiForm>

            <UiEmpty v-if="!oauthProvs.length" compact title="暂无提供商" description="点击下方「添加提供商」开始配置。" />

            <UiPanel
              v-for="(p, idx) in oauthProvs"
              :key="p.id"
              dense
              :title="p.label || '未命名提供商'"
              :icon="LinkOutlined"
            >
              <template #actions>
                <UiStatusPill :label="p.enabled ? '启用' : '停用'" :tone="p.enabled ? 'ok' : 'neutral'" :dot="false" />
                <UiSwitch v-model:checked="p.enabled" :aria-label="`启用 ${p.label || p.id}`" />
                <UiButton type="text" size="sm" @click="removeOAuthProv(idx)">删除</UiButton>
              </template>

              <UiForm>
                <div class="ui-grid ui-grid--2">
                  <UiFormItem label="显示名称（登录页按钮）">
                    <UiInput v-model="p.label" placeholder="如 公司统一登录 / Authentik" />
                  </UiFormItem>
                  <UiFormItem label="Client ID">
                    <UiInput v-model="p.client_id" :placeholder="p.client_id ? '' : '提供商控制台获取'" />
                  </UiFormItem>
                </div>
                <UiFormItem label="Client Secret">
                  <UiInputPassword v-model="oauthSecrets[p.id]" :placeholder="p.has_secret ? '已配置，留空保持不变' : '提供商控制台获取'" autocomplete="new-password" />
                </UiFormItem>
                <div class="ui-grid ui-grid--2">
                  <UiFormItem label="授权地址（Authorization URL）">
                    <UiInput v-model="p.auth_url" placeholder="如 https://sso.example.com/realms/main/protocol/openid-connect/auth" />
                  </UiFormItem>
                  <UiFormItem label="令牌地址（Token URL）">
                    <UiInput v-model="p.token_url" placeholder="如 https://sso.example.com/.../protocol/openid-connect/token" />
                  </UiFormItem>
                </div>
                <div class="ui-grid ui-grid--2">
                  <UiFormItem label="用户信息地址（UserInfo URL）">
                    <UiInput v-model="p.user_info_url" placeholder="如 https://sso.example.com/.../protocol/openid-connect/userinfo" />
                  </UiFormItem>
                  <UiFormItem label="授权范围（Scope）">
                    <UiInput v-model="p.scopes" placeholder="留空默认 openid profile email" />
                  </UiFormItem>
                </div>
                <UiFormItem label="唯一 ID 字段 / 显示名字段">
                  <div class="ui-row">
                    <UiInput v-model="p.sub_field" placeholder="sub（默认）" style="width: 220px" />
                    <UiInput v-model="p.name_field" placeholder="preferred_username（默认）" style="width: 220px" />
                  </div>
                </UiFormItem>
                <UiFormItem label="回调地址（提供商控制台需填写此值）" help="反代后与面板对外地址不一致时，可在下方填写覆盖地址。">
                  <div class="ui-input-group">
                    <UiInput :model-value="oauthCallbackURL(p.id)" readonly class="ui-mono" />
                    <UiButton size="sm" @click="copyText(oauthCallbackURL(p.id))">复制</UiButton>
                  </div>
                </UiFormItem>
                <UiFormItem label="回调地址覆盖（Base URL，可选）">
                  <UiInput v-model="p.base_url" placeholder="留空使用面板对外地址，如 https://panel.example.com" />
                </UiFormItem>
              </UiForm>
            </UiPanel>

            <div class="ui-row">
              <UiButton :icon="PlusOutlined" :disabled="oauthProvs.length >= 10" @click="addOAuthProv">添加提供商</UiButton>
            </div>

            <UiPanel dense title="我的第三方账号绑定" :icon="User">
              <p class="ui-hint">为当前登录账号绑定第三方身份：绑定后可在登录页直接用第三方账号登录本面板（绑定流程需在提供商处授权一次）。</p>
              <div class="ui-col">
                <div class="ui-row">
                  <UiButton
                    v-for="b in oauthBinds"
                    :key="b.provider"
                    type="text"
                    size="sm"
                    @click="oauthUnbindNow(b.provider)"
                  >解绑 {{ b.label }}{{ b.username ? `（${b.username}）` : '' }}</UiButton>
                  <span v-if="!oauthBinds.length" class="ui-hint">当前账号尚未绑定任何第三方身份</span>
                </div>
                <div class="ui-hint">已绑定 {{ oauthBinds.length }} 个第三方账号</div>
                <div class="ui-row">
                  <UiButton
                    v-for="p in oauthEnabled"
                    :key="'link-' + p.id"
                    size="sm"
                    :disabled="oauthBinds.some((b: any) => b.provider === p.id)"
                    @click="oauthLinkNow(p.id)"
                  >{{ oauthBinds.some((b: any) => b.provider === p.id) ? `${p.label} 已绑定` : `绑定 ${p.label}` }}</UiButton>
                  <span v-if="!oauthEnabled.length" class="ui-hint">暂无已启用的第三方登录</span>
                </div>
              </div>
            </UiPanel>

            <template #footer>
              <span class="ui-hint ui-grow">保存立即生效；已配置的 Secret 留空则保持不变</span>
              <UiButton size="sm" type="primary" :loading="oauthSaving" @click="saveOAuth">保存 OAuth 配置</UiButton>
            </template>
          </UiPanel>
        </div>
      </UiTabPane>

      <!-- ================= 网络与证书 ================= -->
      <UiTabPane key="network" tab="网络与证书">
        <div class="setting-group">
          <div class="ui-page__head">
            <div>
              <div class="ui-page__title">网络与证书</div>
              <div class="ui-page__desc">加密访问、证书签发和域名反向代理。</div>
            </div>
            <div class="ui-page__actions">
              <UiStatusPill :label="tls.tls ? 'HTTPS 已启用' : 'HTTP 明文'" :tone="tls.tls ? 'ok' : 'warn'" :dot="false" />
            </div>
          </div>

          <div class="ui-grid ui-grid--2 ui-grid--top">
            <UiPanel title="HTTPS 加密连接" description="内置中间 CA / 自定义中间 CA / Let's Encrypt 公共免费 CA" :icon="Stamp">
              <template #actions>
                <UiButton size="sm" :icon="Reload" @click="loadTls">刷新</UiButton>
              </template>

              <UiDescriptions>
                <UiDescriptionsItem label="当前模式">
                  <UiStatusPill :label="tls.tls ? 'HTTPS 加密' : 'HTTP 明文'" :tone="tls.tls ? 'ok' : 'warn'" />
                </UiDescriptionsItem>
                <UiDescriptionsItem label="证书主体">
                  <span class="ui-mono">{{ tls.cert_subject || '—' }}</span>
                </UiDescriptionsItem>
                <UiDescriptionsItem label="有效期至">
                  <span class="ui-mono">{{ tls.cert_not_after || '—' }}</span>
                </UiDescriptionsItem>
                <UiDescriptionsItem label="中间 CA">
                  <UiStatusPill :label="tls.ca_source === 'custom' ? '自定义 CA 已保存' : '内置面板 CA 可用'" :tone="tls.has_ca ? 'ok' : 'neutral'" :dot="false" />
                </UiDescriptionsItem>
              </UiDescriptions>

              <UiForm>
                <UiFormItem label="访问 IP/域名（写入证书 SAN，逗号分隔）">
                  <UiInput v-model="extraIps" placeholder="如 203.0.113.10, panel.example.com" class="ui-mono" />
                </UiFormItem>
              </UiForm>

              <p class="ui-hint">
                默认使用内置面板中间 CA，证书有效期跟随 CA；旧自签证书会在升级后自动迁移并保留备份。云服务器 NAT 下公网 IP 不在网卡上，请在上方显式填写访问 IP 以保证证书 SAN 匹配。应用后面板自动重启为 HTTPS。
              </p>
              <UiAlert tone="info">
                内置 CA 使用 ML-DSA-65 后量子签名。Go 标准客户端暂不能验证该证书链；Agent/APP 指纹连接不受影响，桌面端与普通 API 客户端需使用支持 ML-DSA 的客户端或导入信任根。
              </UiAlert>

              <template #footer>
                <UiButton type="primary" :loading="tlsBusy === 'builtin'" @click="applyTls('builtin')">用内置面板 CA 签发</UiButton>
                <UiButton :loading="tlsBusy === 'ca'" @click="openCaDlg">上传自定义中间 CA</UiButton>
                <UiButton :loading="tlsBusy === 'acme'" @click="openAcmeDlg">Let's Encrypt 免费签发</UiButton>
              </template>
            </UiPanel>

            <UiPanel title="域名反代访问（可选）" description="安装 NGINX 后可用自有域名反代面板并挂证书，域名 HTTPS 访问" :icon="Tunnel">
              <template #actions>
                <UiButton size="sm" :icon="Reload" @click="loadProxy">刷新</UiButton>
              </template>

              <UiDescriptions>
                <UiDescriptionsItem label="NGINX">
                  <UiStatusPill
                    :label="nginx.installed ? (nginx.running ? '已安装 · 运行中' : '已安装 · 未运行') : '未安装'"
                    :tone="nginx.installed ? 'ok' : 'warn'"
                    :dot="false"
                  />
                </UiDescriptionsItem>
                <UiDescriptionsItem v-if="proxySite" label="反代站点">
                  <div class="ui-col ui-col--tight">
                    <span class="ui-mono">{{ proxySite.site?.domains }} → {{ proxySite.site?.upstream }}</span>
                    <div class="ui-row ui-row--tight">
                      <UiStatusPill :label="proxySite.site?.enabled ? '启用中' : '已停用'" :tone="proxySite.site?.enabled ? 'ok' : 'neutral'" :dot="false" />
                      <UiSwitch :checked="!!proxySite.site?.enabled" size="sm" aria-label="切换反代站点" @change="toggleProxy" />
                      <UiButton size="sm" @click="viewProxyLog('access')">访问日志</UiButton>
                      <UiButton size="sm" @click="viewProxyLog('error')">错误日志</UiButton>
                    </div>
                  </div>
                </UiDescriptionsItem>
              </UiDescriptions>

              <div v-if="!nginx.installed" class="ui-row">
                <UiButton size="sm" type="primary" :loading="nginxInstalling" @click="installNginx">一键安装 NGINX</UiButton>
              </div>

              <UiForm>
                <UiFormItem label="反代域名（需先把域名 A 记录解析到服务器公网 IP）">
                  <UiInput v-model="proxyForm.domain" placeholder="如 panel.example.com" class="ui-mono" />
                </UiFormItem>
                <UiFormItem label="证书（HTTPS 用）" help="证书在「SSL 证书」页上传；面板自用证书即当前 HTTPS 所用的 CA 签发证书（SAN 为 IP，浏览器对域名会提示不匹配，可上传域名证书消除）。">
                  <UiSelect v-model="proxyForm.certSel">
                    <UiOption value="" label="暂不启用 HTTPS（HTTP 反代）" />
                    <UiOption v-if="tls.cert_path" value="panel" :label="`面板自用证书（${tls.cert_subject || '面板 CA'}）`" />
                    <UiOption v-for="c in certList" :key="c.domain" :value="c.domain" :label="`${c.domain}（${c.days_left} 天，${c.source}）`" />
                  </UiSelect>
                </UiFormItem>
                <UiFormItem>
                  <UiCheckbox v-model:checked="proxyForm.forceHttps">HTTP 自动跳转 HTTPS</UiCheckbox>
                </UiFormItem>
              </UiForm>

              <UiAlert tone="neutral">反代由 NGINX 承载：域名 → NGINX(80/443) → 面板端口。反代配置含 WebSocket 支持（终端/实时数据可用）。启用后可用 https://域名/s/安全入口 访问面板。</UiAlert>

              <template #footer>
                <UiButton type="primary" :loading="proxySaving" :disabled="!nginx.installed || !proxyForm.domain" @click="applyProxy">启用反代</UiButton>
                <UiButton v-if="proxySite" type="danger" @click="removeProxy">移除反代</UiButton>
              </template>
            </UiPanel>
          </div>
        </div>
      </UiTabPane>

      <!-- ================= 系统运维 ================= -->
      <UiTabPane key="ops" tab="系统运维">
        <div class="setting-group">
          <div class="ui-page__head">
            <div>
              <div class="ui-page__title">系统运维</div>
              <div class="ui-page__desc">面板运行参数、软件源、版本升级与面板数据保全。</div>
            </div>
            <div class="ui-page__actions">
              <UiStatusPill :label="upInfo.has_update ? '有新版本' : '维护工具'" :tone="upInfo.has_update ? 'warn' : 'neutral'" :dot="false" />
            </div>
          </div>

          <UiPanel title="面板运行参数" description="面板当前监听、入口与运行环境（只读）" :icon="Platform" dense>
            <template #actions>
              <UiButton size="sm" :icon="Reload" @click="loadInfo">刷新</UiButton>
            </template>
            <div class="ui-kv">
              <div class="ui-kv__row"><span class="ui-kv__k">面板名称</span><span class="ui-kv__v">{{ panelInfo.panel_name || brand.name.value }}</span></div>
              <div class="ui-kv__row"><span class="ui-kv__k">面板版本</span><span class="ui-kv__v ui-kv__v--mono">{{ panelInfo.version || '—' }}</span></div>
              <div class="ui-kv__row"><span class="ui-kv__k">监听地址</span><span class="ui-kv__v ui-kv__v--mono">{{ panelInfo.listen || '—' }}</span></div>
              <div class="ui-kv__row">
                <span class="ui-kv__k">安全入口</span>
                <span class="ui-kv__v">
                  <UiStatusPill :label="panelInfo.entrance_on ? '已启用' : '未启用'" :tone="panelInfo.entrance_on ? 'ok' : 'warn'" :dot="false" />
                </span>
              </div>
              <div class="ui-kv__row">
                <span class="ui-kv__k">传输</span>
                <span class="ui-kv__v">
                  <UiStatusPill :label="panelInfo.tls ? 'HTTPS' : 'HTTP'" :tone="panelInfo.tls ? 'ok' : 'warn'" :dot="false" />
                </span>
              </div>
              <div class="ui-kv__row"><span class="ui-kv__k">数据目录</span><span class="ui-kv__v ui-kv__v--mono">{{ panelInfo.data_dir || '—' }}</span></div>
              <div class="ui-kv__row"><span class="ui-kv__k">Go 版本</span><span class="ui-kv__v ui-kv__v--mono">{{ panelInfo.go_version || '—' }}</span></div>
              <div class="ui-kv__row"><span class="ui-kv__k">平台 / 架构</span><span class="ui-kv__v ui-kv__v--mono">{{ panelInfo.os || '—' }} / {{ panelInfo.arch || '—' }}</span></div>
            </div>
          </UiPanel>

          <div class="ui-grid ui-grid--2 ui-grid--top">
            <UiPanel title="系统软件源" description="一键把操作系统 apt/dnf 软件源换成国内镜像站并持久生效（自动备份原文件，可恢复）" :icon="DatabaseOutlined">
              <template #actions>
                <UiButton size="sm" :icon="Reload" @click="loadSysSrc">刷新</UiButton>
              </template>

              <UiDescriptions>
                <UiDescriptionsItem label="系统"><span class="ui-mono">{{ sysSrc.os_id }} {{ sysSrc.os_ver }}</span></UiDescriptionsItem>
                <UiDescriptionsItem label="包管理"><span class="ui-mono">{{ sysSrc.pkg }}</span></UiDescriptionsItem>
                <UiDescriptionsItem label="当前源"><span class="ui-mono">{{ sysSrc.current || '—' }}</span></UiDescriptionsItem>
                <UiDescriptionsItem label="原始备份">
                  <UiStatusPill :label="sysSrc.backup ? '已保存（可恢复）' : '未更换过'" :tone="sysSrc.backup ? 'ok' : 'neutral'" :dot="false" />
                </UiDescriptionsItem>
              </UiDescriptions>

              <UiForm>
                <UiFormItem label="目标镜像站" help="改写系统源文件（sources.list / DEB822），保留 suite 与组件结构；换源后自动 apt-get update 验证。第三方源（Docker/MySQL/PHP 等 .d 仓库）不受影响。">
                  <UiSelect v-model="sysTarget" :options="sysTargetOptions" />
                </UiFormItem>
              </UiForm>

              <UiCodeBlock v-if="sysSrcOut" :content="sysSrcOut" label="update 输出尾部" />

              <template #footer>
                <UiButton type="primary" size="sm" :loading="sysSrcBusy" @click="applySysSrc">一键更换</UiButton>
                <UiButton size="sm" :disabled="!sysSrc.backup" :loading="sysSrcBusy" @click="restoreSysSrc">恢复原始源</UiButton>
              </template>
            </UiPanel>

            <UiPanel title="面板在线升级" description="从 CNB Release 清单检查新版本：下载 → SHA256 校验 → 备份并原子替换 → 自动重启" :icon="Rocket">
              <template #actions>
                <UiButton size="sm" :loading="upChecking" @click="checkUpgrade">检查更新</UiButton>
                <UiButton v-if="upInfo.has_update" size="sm" type="primary" :loading="upApplying" @click="applyUpgrade">升级到 {{ upInfo.remote }}</UiButton>
              </template>

              <UiDescriptions>
                <UiDescriptionsItem label="当前版本">
                  <UiStatusPill :label="'v' + (upInfo.current || '—')" :tone="upInfo.has_update ? 'warn' : 'ok'" />
                </UiDescriptionsItem>
                <UiDescriptionsItem label="升级渠道">
                  <UiStatusPill label="CNB Release" tone="neutral" :dot="false" />
                </UiDescriptionsItem>
                <UiDescriptionsItem label="架构"><span class="ui-mono">{{ upInfo.arch || '-' }}</span></UiDescriptionsItem>
                <UiDescriptionsItem label="清单版本"><span class="ui-mono">{{ upInfo.remote || '—' }}</span></UiDescriptionsItem>
              </UiDescriptions>

              <div class="ui-row">
                <UiStatusPill v-if="upInfo.has_update" label="发现新版本，可升级" tone="warn" />
                <UiStatusPill v-else-if="upInfo.reachable" label="已是最新版本" tone="ok" :dot="false" />
                <UiStatusPill v-else-if="upInfo.reachable === false" label="清单不可达" tone="warn" :dot="false" />
              </div>

              <p v-if="upInfo.notes" class="ui-hint">{{ upInfo.notes }}</p>
              <p v-if="upInfo.err" class="ui-hint">清单不可达：{{ upInfo.err }}（可在配置 upgrade_manifest_url 更换升级源）</p>

              <UiAlert v-if="upgrading" tone="warn">正在下载校验并替换二进制，面板将自动重启（约 10~30 秒不可访问），页面会在恢复后自动刷新…</UiAlert>
              <UiAlert tone="warn">升级前自动备份当前二进制为 *.bak；SHA256 不符的包将被拒绝安装。</UiAlert>
            </UiPanel>
          </div>

          <UiPanel title="面板数据备份 / 恢复" description="导出：打包数据库快照、config.yaml 与托管证书；导入：上传备份包一键恢复（自动留存回滚点）" :icon="SaveOutlined">
            <template #actions>
              <UiButton size="sm" type="primary" @click="downloadBackup">导出备份包</UiButton>
              <UiButton size="sm" @click="openRestoreDlg">导入恢复</UiButton>
              <UiButton v-if="hasRollback" size="sm" type="danger" :loading="rollbackBusy" @click="doRollback">回滚上次恢复前数据</UiButton>
            </template>
            <p class="ui-hint">
              导出包含 panel.db（一致性快照）、config.yaml（含安全入口/TLS）与 certs-managed 目录。导入恢复支持按项勾选（数据库 / 配置 / 证书），恢复前自动把当前数据留存为回滚点，面板自动重启；恢复配置项会改变端口/入口/TLS，请留意提示。
            </p>
          </UiPanel>
        </div>
      </UiTabPane>
    </UiTabs>

    <!-- Let's Encrypt 签发 -->
    <UiModal v-model:open="acmeDlg" title="Let's Encrypt 免费签发（公共 CA）" ok-text="签发并启用 HTTPS" cancel-text="取消" @ok="acmeApply">
      <UiForm>
        <UiFormItem label="域名" required>
          <UiInput v-model="acmeForm.domain" placeholder="如 panel.example.com（需已解析到本服务器公网 IP）" class="ui-mono" />
        </UiFormItem>
        <UiFormItem label="联系邮箱（可选，到期提醒用）">
          <UiInput v-model="acmeForm.email" placeholder="admin@example.com" />
        </UiFormItem>
      </UiForm>
      <UiAlert tone="warn">签发通过 HTTP-01 挑战：本服务器需占用 80 端口约 10 秒，且域名必须已解析到本服务器公网 IP。证书 90 天有效，面板自动续期。</UiAlert>
    </UiModal>

    <!-- 反代日志 -->
    <UiModal v-model:open="proxyLogDlg" :title="proxyLogName" :show-footer="false" wide>
      <UiCodeBlock :content="proxyLogContent" :label="proxyLogName" />
    </UiModal>

    <!-- 面板备份导入恢复 -->
    <UiModal v-model:open="restoreDlg" title="导入备份包恢复面板" ok-text="开始恢复" cancel-text="取消" :confirm-loading="restoring" @ok="doRestore">
      <UiForm>
        <UiFormItem label="备份包（zip）" required help="选择此前通过「导出备份包」下载的 zip 文件。">
          <UiUpload accept=".zip" @select="onRestoreSelect">
            <UiButton size="sm" :icon="UploadOutlined">选择备份包…</UiButton>
          </UiUpload>
          <div class="ui-hint ui-mono">{{ restoreFile ? `${restoreFile.name}（${(restoreFile.size / 1048576).toFixed(2)} MB）` : '尚未选择文件' }}</div>
        </UiFormItem>
        <UiFormItem label="恢复项" required>
          <UiCheckboxGroup v-model:value="restoreItems" :options="restoreItemOptions" />
        </UiFormItem>
      </UiForm>
      <UiAlert tone="warn">恢复会用上传的备份覆盖面板数据并自动重启（约数秒不可访问）；恢复前当前数据自动留存为回滚点，可随时回滚。恢复「配置」后端口/入口可能变化，请按提示的新地址访问。</UiAlert>
    </UiModal>

    <!-- 中间 CA 上传 -->
    <UiModal v-model:open="caDlg" title="上传自定义中间 CA（签发叶子证书，有效期跟随 CA）" ok-text="签发并启用 HTTPS" cancel-text="取消" @ok="applyTls('ca')">
      <UiForm>
        <UiFormItem label="CA 证书（PEM，如 mianban.crt）">
          <UiUpload accept=".crt,.pem,.cer" @select="(f) => readPemFile(f, 'cert')">
            <UiButton size="sm" :icon="UploadOutlined">选择证书文件…</UiButton>
          </UiUpload>
          <UiTextarea v-model="caForm.cert" :rows="5" placeholder="-----BEGIN CERTIFICATE-----" class="ui-mono ui-mt-2" />
        </UiFormItem>
        <UiFormItem label="CA 私钥（PEM，如 mianban.key）">
          <UiUpload accept=".key,.pem" @select="(f) => readPemFile(f, 'key')">
            <UiButton size="sm" :icon="UploadOutlined">选择私钥文件…</UiButton>
          </UiUpload>
          <UiTextarea v-model="caForm.key" :rows="4" placeholder="-----BEGIN PRIVATE KEY-----" class="ui-mono ui-mt-2" />
        </UiFormItem>
      </UiForm>
      <UiAlert tone="warn">CA 私钥仅保存在面板服务器本地（data/certs/ca，权限 600）。若已上传过，此处留空直接确认即可复用。</UiAlert>
    </UiModal>

    <AppBindDialog v-model:open="bindDlg" />
  </div>
</template>

<script setup lang="ts">
import QrcodeVue from 'vue-qrcode'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppBindDialog from '../components/AppBindDialog.vue'
import api from '../api'
import { ipISPText, ipLocText } from '../utils'
import { useAuth } from '../stores/auth'
import { useBrand } from '../stores/brand'
import { toast, confirmBox, promptBox } from '../ui/feedback'
import {
  Setting, Sunny, Menu, User, Lock, Shield, Platform, Iphone, Tunnel, Stamp, Rocket,
  ApiOutlined, BranchesOutlined, LinkOutlined, CloudServerOutlined, DatabaseOutlined,
  SaveOutlined, Reload, CopyOutlined, PlusOutlined, UploadOutlined
} from '../ui/icons'

const auth = useAuth()
const brand = useBrand()
const route = useRoute()
const router = useRouter()

const isAdmin = computed(() => auth.role === 'admin')

/* ---- 设置页分组标签（?tab= 深链：account / access / network / ops） ---- */
const TAB_KEYS = ['account', 'access', 'network', 'ops']
const activeTab = ref<string>(TAB_KEYS.includes(String(route.query.tab ?? '')) ? String(route.query.tab) : 'account')
watch(activeTab, (t) => {
  router.replace({ query: { ...route.query, tab: t } })
})

/* ---- 面板运行参数（/setting/info） ---- */
const panelInfo = reactive<any>({})

async function loadInfo() {
  try {
    Object.assign(panelInfo, (await api.get('/setting/info')) as any)
  } catch {
    /* 忽略：保留已读取到的字段 */
  }
}

const form = reactive<any>({ old: '', n1: '', n2: '' })
const saving = ref(false)

const sessions = ref<any[]>([])
const newUsername = ref('')
const savingName = ref(false)
const faSecret = ref('')
const faURL = ref('')
const faCode = ref('')
const faSaving = ref(false)
const upInfo = ref<any>({ current: '', remote: '', arch: '', binary_url: '', sha256: '', notes: '', has_update: false, reachable: undefined, err: '' })
const upApplying = ref(false)

async function loadSessions() {
  try {
    sessions.value = (await api.get('/auth/sessions')) as any
  } catch {
    sessions.value = []
  }
}

/* ---- 在线会话自动踢出策略（10 分钟 ~ 48 小时，0=不启用） ---- */
const policyOptions = [
  { value: 0, label: '不启用' },
  { value: 10, label: '10 分钟' },
  { value: 30, label: '30 分钟' },
  { value: 60, label: '1 小时' },
  { value: 120, label: '2 小时' },
  { value: 360, label: '6 小时' },
  { value: 720, label: '12 小时' },
  { value: 1440, label: '24 小时' },
  { value: 2880, label: '48 小时' }
]
const sessionPolicy = reactive({ offline: 0, notLogin: 0 })
const policySaving = ref(false)

async function loadPolicy() {
  try {
    const d: any = await api.get('/auth/session-policy')
    sessionPolicy.offline = d.offline_minutes || 0
    sessionPolicy.notLogin = d.not_login_minutes || 0
  } catch {
    sessionPolicy.offline = 0
    sessionPolicy.notLogin = 0
  }
}

async function savePolicy() {
  policySaving.value = true
  try {
    await api.put('/auth/session-policy', { offline_minutes: sessionPolicy.offline, not_login_minutes: sessionPolicy.notLogin })
    toast.success('自动踢出策略已保存，超时会话将在下次访问时被拒绝并清理')
    loadSessions()
  } finally {
    policySaving.value = false
  }
}

/* ---- 移动 APP 配置（docs/APP.md §7 F3） ---- */
const appForm = reactive<any>({ public_url: '', apk_url: '', latest_version: '', release_notes: '' })
const appSaving = ref(false)
const bindDlg = ref(false)

async function loadAppConfig() {
  try {
    Object.assign(appForm, (await api.get('/setting/app-config')) as any)
  } catch {
    /* 保持空值 */
  }
}

/* ---- 系统软件源（apt/dnf 持久化换源） ---- */
const sysSrc = reactive<any>({ pkg: 'apt', os_id: '', os_ver: '', current: '', backup: false, targets: [] })
const sysTarget = ref('aliyun')
const sysSrcBusy = ref(false)
const sysSrcOut = ref('')

const sysTargetOptions = computed(() =>
  (sysSrc.targets || []).map((t: any) => ({ label: t.name, value: t.id }))
)

async function loadSysSrc() {
  try {
    Object.assign(sysSrc, (await api.get('/apps/sys-source')) as any)
  } catch {
    /* 保持空值 */
  }
}

async function applySysSrc() {
  sysSrcBusy.value = true
  try {
    const d: any = await api.post('/apps/sys-source', { target: sysTarget.value }, { timeout: 200000 })
    sysSrcOut.value = d?.update || ''
    toast.success('已切换到 ' + (d?.name || sysTarget.value) + ' 源')
    loadSysSrc()
  } finally {
    sysSrcBusy.value = false
  }
}

async function restoreSysSrc() {
  try {
    await confirmBox({ title: '恢复原始源', content: '将把系统软件源恢复为最初备份的原始源文件，继续？', danger: true })
  } catch {
    return
  }
  sysSrcBusy.value = true
  try {
    const d: any = await api.post('/apps/sys-source/restore', {}, { timeout: 200000 })
    sysSrcOut.value = d?.update || ''
    toast.success('已恢复原始系统源')
    loadSysSrc()
  } finally {
    sysSrcBusy.value = false
  }
}

async function saveAppConfig() {
  if (!isAdmin.value) {
    toast.warning('仅管理员可修改 APP 配置')
    return
  }
  appSaving.value = true
  try {
    await api.post('/setting/app-config', { ...appForm })
    toast.success('APP 配置已保存')
  } finally {
    appSaving.value = false
  }
}

/* ---- 面板名称（自定义品牌名） ---- */
const panelNameForm = ref(brand.name.value)
const savingPanelName = ref(false)

/* ---- 背景设置（全局背景图：上传/外链/清除；mode=none 即纯色底） ---- */
const bgCfg = ref<any>({ mode: 'none' })
const bgUrl = ref('')
const bgUploading = ref(false)
const bgSaving = ref(false)

const bgPreview = computed(() => {
  if (bgCfg.value.mode === 'upload' && bgCfg.value.url) return `${bgCfg.value.url}?v=${encodeURIComponent(bgCfg.value.v || '')}`
  if (bgCfg.value.mode === 'url' && bgCfg.value.url) return bgCfg.value.url
  return ''
})

async function loadBg() {
  try {
    bgCfg.value = (await api.get('/setting/bg')) as any
  } catch {
    bgCfg.value = { mode: 'none' }
  }
}

const BG_MAX_BYTES = 8 * 1024 * 1024

function checkBgFile(f: File): boolean {
  if (f.size > BG_MAX_BYTES) {
    toast.warning('背景图不能超过 8MB')
    return false
  }
  return true
}

function uploadBg(picked: File | File[]) {
  const f = Array.isArray(picked) ? picked[0] : picked
  if (!f) return
  bgUploading.value = true
  const fd = new FormData()
  fd.append('file', f)
  api
    .post('/setting/bg-upload', fd, { timeout: 120000, headers: { 'Content-Type': 'multipart/form-data' } })
    .then(() => {
      toast.success('背景已更新')
      return Promise.all([loadBg(), brand.load()])
    })
    .catch(() => {
      /* 失败提示已由 api 拦截器统一给出 */
    })
    .finally(() => {
      bgUploading.value = false
    })
}

async function saveBgUrl() {
  bgSaving.value = true
  try {
    await api.post('/setting/bg', { url: bgUrl.value.trim() })
    toast.success('背景已更新')
    await Promise.all([loadBg(), brand.load()])
  } finally {
    bgSaving.value = false
  }
}

async function clearBg() {
  try {
    await confirmBox({ title: '清除背景', content: '清除后恢复纯色底，继续？', danger: true })
  } catch {
    return
  }
  bgSaving.value = true
  try {
    await api.delete('/setting/bg')
    toast.success('已恢复纯色底')
    bgUrl.value = ''
    await Promise.all([loadBg(), brand.load()])
  } finally {
    bgSaving.value = false
  }
}

/* ---- 侧边栏功能开关（隐藏导航项，全局设置；仪表盘/系统设置由后端强制保留） ---- */
type NavToggleItem = { path: string; label: string }
const navToggleGroups: { label: string; items: NavToggleItem[] }[] = [
  {
    label: '站点与服务',
    items: [
      { path: '/website', label: '网站' },
      { path: '/dns', label: '域名解析' },
      { path: '/databases', label: '数据库' },
      { path: '/softstore', label: '软件商店' },
      { path: '/dockerstore', label: 'Docker 容器管理' },
      { path: '/terminal', label: '终端' }
    ]
  },
  {
    label: '系统运维',
    items: [
      { path: '/tasks', label: '任务告警' },
      { path: '/files', label: '文件管理' },
      { path: '/proc', label: '进程管理' },
      { path: '/tunnel', label: '隧道穿透' },
      { path: '/nodes', label: '节点管理' },
      { path: '/security', label: '安全中心' },
      { path: '/certs', label: 'SSL 证书' }
    ]
  },
  {
    label: '面板',
    items: [
      { path: '/audit', label: '审计日志' },
      { path: '/notify', label: '通知与存储' },
      { path: '/users', label: '用户管理' }
    ]
  }
]
const navHidden = ref<string[]>([])
const navSaving = ref(false)

async function loadNavHidden() {
  try {
    const d: any = await api.get('/setting/nav')
    navHidden.value = d.hidden || []
  } catch {
    navHidden.value = []
  }
}

function toggleNav(path: string, show: boolean) {
  if (show) navHidden.value = navHidden.value.filter((p) => p !== path)
  else if (!navHidden.value.includes(path)) navHidden.value = [...navHidden.value, path]
}

async function saveNavHidden() {
  navSaving.value = true
  try {
    const d: any = await api.post('/setting/nav', { hidden: navHidden.value })
    navHidden.value = d.hidden || []
    toast.success('侧边栏显示设置已保存，刷新导航后生效')
  } finally {
    navSaving.value = false
  }
}

async function resetNavHidden() {
  navHidden.value = []
  await saveNavHidden()
}

async function savePanelName() {
  savingPanelName.value = true
  try {
    const d: any = await api.post('/setting/name', { name: panelNameForm.value })
    brand.name.value = (d.name || '').trim() || brand.DEFAULT_PANEL_NAME
    localStorage.setItem('wm_panel_name', brand.name.value)
    document.title = brand.name.value + ' · 服务器管理面板'
    toast.success('面板名称已保存')
  } finally {
    savingPanelName.value = false
  }
}

const revokingOthers = ref(false)

async function revokeOthers() {
  try {
    await confirmBox({
      title: '退出其他设备',
      content: '将退出除当前设备外的全部登录会话（包括其它浏览器/终端/脚本），继续？',
      danger: true
    })
  } catch {
    return
  }
  revokingOthers.value = true
  try {
    const r: any = await api.post('/auth/sessions/revoke-others')
    toast.success('已退出 ' + (r?.revoked ?? 0) + ' 个其他会话')
    loadSessions()
  } finally {
    revokingOthers.value = false
  }
}

async function revoke(row: any) {
  try {
    await confirmBox({ title: '踢出', content: '确认踢出该会话？', danger: true })
  } catch {
    return
  }
  await api.delete('/auth/sessions/' + row.id)
  toast.success('已踢出')
  loadSessions()
}

async function saveUsername() {
  const name = newUsername.value.trim()
  if (name.length < 3) {
    toast.warning('用户名至少 3 位')
    return
  }
  savingName.value = true
  try {
    await api.post('/setting/profile', { username: name })
    toast.success('用户名已改为 ' + name + '，下次登录使用新用户名')
    auth.username = name
    newUsername.value = ''
  } finally {
    savingName.value = false
  }
}

async function setup2fa() {
  const d: any = await api.post('/setting/2fa/setup')
  faSecret.value = d.secret
  faURL.value = d.url
  faCode.value = ''
}

async function confirm2fa() {
  faSaving.value = true
  try {
    await api.post('/setting/2fa/enable', { secret: faSecret.value, code: faCode.value })
    toast.success('两因素验证已启用，下次登录需输入动态码')
    faSecret.value = ''
  } finally {
    faSaving.value = false
  }
}

async function disable2fa() {
  try {
    await confirmBox({ title: '解除绑定', content: '确认解除两因素验证？需要输入登录密码', danger: true })
  } catch {
    return
  }
  try {
    const r = await promptBox({ title: '密码确认', content: '输入登录密码确认解除', type: 'password' })
    await api.post('/setting/2fa/disable', { password: r.value })
    toast.success('已解除')
  } catch {
    /* 取消或密码错误 */
  }
}

/* ---- 在线升级 ---- */
const upChecking = ref(false)
const upgrading = ref(false)
let settingAlive = true // N23：升级等待轮询不随卸载停止的修复
onBeforeUnmount(() => {
  settingAlive = false
})

async function checkUpgrade() {
  // 升级检查会发起外部请求（拉取清单），按审查要求改 POST（viewer 已被非 GET 拦截）
  upChecking.value = true
  try {
    upInfo.value = (await api.post('/setting/upgrade/check', {})) as any
  } finally {
    upChecking.value = false
  }
}

async function applyUpgrade() {
  try {
    await confirmBox({
      title: '在线升级',
      content: '升级会替换面板二进制并自动重启（约 10~30 秒不可访问），继续？',
      danger: true
    })
  } catch {
    return
  }
  upApplying.value = true
  try {
    await api.post('/setting/upgrade/apply', {
      binary_url: upInfo.value.binary_url,
      urls: upInfo.value.urls && upInfo.value.urls.length ? upInfo.value.urls : [upInfo.value.binary_url],
      sha256: upInfo.value.sha256 || '',
      encoding: upInfo.value.encoding || ''
    }, { timeout: 900000 })
    // 面板正在替换重启：轮询恢复后自动刷新（silent：重启期间的失败不逐次弹窗）
    upApplying.value = false
    upgrading.value = true
    toast.info('面板正在重启，恢复后自动刷新页面…')
    for (let i = 0; i < 40 && settingAlive; i++) {
      await new Promise((r) => setTimeout(r, 3000))
      if (!settingAlive) return
      try {
        await api.get('/setting/brand', { silent: true } as any)
        toast.success('面板已升级至 v' + (upInfo.value.remote || '') + ' 并重启完成')
        setTimeout(() => location.reload(), 1200)
        return
      } catch {
        /* 尚未恢复，继续等 */
      }
    }
    toast.warning('面板重启时间较长，请稍后手动刷新页面核对版本')
  } finally {
    upApplying.value = false
  }
}

/* ---- 面板备份导入恢复 ---- */
const restoreDlg = ref(false)
const restoring = ref(false)
const restoreFile = ref<File | null>(null)
const restoreItems = ref<string[]>(['db', 'config', 'certs'])
const restoreItemOptions = [
  { label: '数据库（账号/设置/站点等）', value: 'db' },
  { label: '配置（端口/入口/TLS）', value: 'config' },
  { label: '托管证书', value: 'certs' }
]
const rollbackBusy = ref(false)
const hasRollback = ref(false)

function openRestoreDlg() {
  restoreFile.value = null
  restoreDlg.value = true
}

function onRestoreSelect(picked: File | File[]) {
  restoreFile.value = Array.isArray(picked) ? picked[0] || null : picked
}

async function checkRollback() {
  try {
    const info: any = await api.get('/setting/tls/status')
    hasRollback.value = !!info.data_dir
  } catch {
    /* 忽略 */
  }
}

async function doRestore() {
  if (!restoreFile.value) {
    toast.warning('请选择备份 zip 文件')
    return
  }
  if (!restoreItems.value.length) {
    toast.warning('请至少勾选一个恢复项')
    return
  }
  restoring.value = true
  try {
    const fd = new FormData()
    fd.append('file', restoreFile.value)
    restoreItems.value.forEach((i) => fd.append('items', i))
    const r: any = await api.post('/setting/panel-restore', fd, { timeout: 600000, headers: { 'Content-Type': 'multipart/form-data' } })
    toast.success(r?.message || '恢复任务已执行')
    restoreDlg.value = false
  } finally {
    restoring.value = false
  }
}

async function doRollback() {
  try {
    await confirmBox({
      title: '回滚确认',
      content: '将用最近一次恢复前的回滚点覆盖当前面板数据并重启，继续？',
      danger: true
    })
  } catch {
    return
  }
  rollbackBusy.value = true
  try {
    const r: any = await api.post('/setting/panel-restore/rollback', {}, { timeout: 300000 })
    toast.success(r?.message || '回滚任务已执行')
  } finally {
    rollbackBusy.value = false
  }
}

async function downloadBackup() {
  // 备份接口为 POST + 仅 admin：改用 fetch 下载（window.open 的 GET 方式已废弃）
  try {
    const r = await fetch('/api/setting/panel-backup', { method: 'POST' })
    if (!r.ok) {
      const data = await r.json().catch(() => null)
      toast.error(data?.msg || `备份下载失败（${r.status}）`)
      return
    }
    const blob = await r.blob()
    const cd = r.headers.get('Content-Disposition') || ''
    const name = decodeURIComponent(cd.match(/filename\*?=(?:UTF-8'')?"?([^";]+)"?/)?.[1] || 'hanyuxin-panel-backup.zip')
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = name
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
  } catch (e: any) {
    toast.error(e?.message || '备份下载失败')
  }
}

async function submit() {
  if (!form.old || !form.n1 || !form.n2) {
    toast.warning('请填写完整')
    return
  }
  if (form.n1 !== form.n2) {
    toast.warning('两次输入的新密码不一致')
    return
  }
  if (form.n1.length < 8) {
    toast.warning('新密码至少 8 位')
    return
  }
  saving.value = true
  try {
    await api.post('/setting/password', { old: form.old, new: form.n1 })
    toast.success('密码已修改')
    form.old = ''
    form.n1 = ''
    form.n2 = ''
  } finally {
    saving.value = false
  }
}

/* ---- 域名反代（复用 website 模块 NGINX 能力） ---- */
const nginx = ref<any>({})
const nginxInstalling = ref(false)
const proxySite = ref<any>(null)
const certList = ref<any[]>([])
const proxyForm = reactive({ domain: '', certSel: '', forceHttps: true })
const proxySaving = ref(false)

async function loadProxy() {
  try {
    nginx.value = await api.get('/sites/nginx/status')
  } catch {
    nginx.value = { installed: false }
  }
  try {
    proxySite.value = (await api.get('/sites/panel-proxy')) as any
  } catch {
    proxySite.value = null
  }
  try {
    certList.value = (await api.get('/certs')) as any
  } catch {
    certList.value = []
  }
}

async function installNginx() {
  nginxInstalling.value = true
  try {
    await api.post('/sites/nginx/install', {}, { timeout: 700000 })
    toast.success('NGINX 安装完成')
    loadProxy()
  } finally {
    nginxInstalling.value = false
  }
}

async function applyProxy() {
  const domain = proxyForm.domain.trim().toLowerCase()
  if (!domain) {
    toast.warning('请填写反代域名')
    return
  }
  proxySaving.value = true
  try {
    let certPath = ''
    let keyPath = ''
    if (proxyForm.certSel === 'panel' && tls.value.cert_path) {
      certPath = tls.value.cert_path
      keyPath = tls.value.key_path || ''
    } else if (proxyForm.certSel && proxyForm.certSel !== 'panel') {
      const c: any = certList.value.find((x: any) => x.domain === proxyForm.certSel)
      if (!c?.cert_path) {
        toast.warning('所选证书缺少路径信息')
        return
      }
      certPath = c.cert_path
      keyPath = c.key_path
    }
    // 已存在则先删除旧配置再重建（幂等）
    if (proxySite.value) {
      await api.delete('/website/' + proxySite.value.site?.id)
      proxySite.value = null
    }
    await api.post('/sites', {
      name: 'panel-proxy',
      type: 'proxy',
      system: true,
      upstream: (tls.value.tls ? 'https' : 'http') + '://127.0.0.1:' + String(tls.value.listen || '').replace(':', ''),
      domains: domain,
      ssl_cert: certPath,
      ssl_key: keyPath,
      force_https: !!proxyForm.forceHttps && !!certPath,
      enabled: true
    }, { timeout: 120000 })
    toast.success('反代已启用：请确认域名 A 记录已指向服务器公网 IP，然后用 https://' + domain + '/s/入口 访问')
    loadProxy()
  } finally {
    proxySaving.value = false
  }
}

async function toggleProxy() {
  try {
    await api.post('/sites/panel-proxy/toggle')
    toast.success('已切换')
    loadProxy()
  } catch (e: any) {
    toast.error(e?.message || '切换失败')
  }
}

const proxyLogDlg = ref(false)
const proxyLogName = ref('')
const proxyLogContent = ref('')

async function viewProxyLog(type: string) {
  if (!proxySite.value?.site?.id) return
  const d: any = await api.get('/sites/' + proxySite.value.site.id + '/log', { params: { type, lines: 200 } })
  proxyLogName.value = (proxySite.value.site?.domains || 'panel-proxy') + ' / ' + (type === 'error' ? '错误日志' : '访问日志')
  proxyLogContent.value = d.content || d.logs || '（暂无日志）'
  proxyLogDlg.value = true
}

async function removeProxy() {
  try {
    await confirmBox({ title: '移除反代', content: '移除反代站点后，域名将不再指向面板。继续？', danger: true })
  } catch {
    return
  }
  if (proxySite.value) await api.delete('/website/' + proxySite.value.site?.id)
  toast.success('反代已移除')
  loadProxy()
}

/* ---- HTTPS 证书 ---- */
const tls = ref<any>({})
const tlsBusy = ref('')
const caDlg = ref(false)
const extraIps = ref('')
const acmeDlg = ref(false)
const acmeForm = reactive({ domain: '', email: '' })

function openAcmeDlg() {
  acmeDlg.value = true
}

async function acmeApply() {
  if (!acmeForm.domain.trim()) {
    toast.warning('请填写域名（需已解析到本服务器公网 IP）')
    return
  }
  acmeDlg.value = false
  applyTls('acme')
}

const caForm = reactive({ cert: '', key: '' })

async function loadTls() {
  try {
    tls.value = await api.get('/setting/tls/status')
  } catch {
    /* ignore */
  }
}

async function applyTls(mode: 'builtin' | 'ca' | 'acme') {
  if (mode === 'ca' && (!caForm.cert || !caForm.key) && tls.value.ca_source !== 'custom') {
    caDlg.value = true
    return
  }
  tlsBusy.value = mode
  try {
    await api.post('/setting/tls/apply', {
      mode,
      ca_cert: caForm.cert,
      ca_key: caForm.key,
      extra_ips: extraIps.value.split(',').map((s: string) => s.trim()).filter(Boolean),
      extra_dns: [],
      acme_domain: acmeForm.domain,
      acme_email: acmeForm.email
    }, { timeout: mode === 'acme' ? 240000 : 60000 })
    toast.success('证书已签发，面板正在重启为 HTTPS…约 3 秒后用 https://IP:端口/s/入口 重新打开')
  } finally {
    tlsBusy.value = ''
    caDlg.value = false
  }
}

function openCaDlg() {
  caDlg.value = true
}

function readPemFile(picked: File | File[], which: 'cert' | 'key') {
  const f = Array.isArray(picked) ? picked[0] : picked
  if (!f) return
  const r = new FileReader()
  r.onload = () => {
    caForm[which] = String(r.result || '')
  }
  r.readAsText(f)
}

onMounted(async () => {
  await loadInfo()
  loadSessions()
  loadPolicy()
  loadTls()
  loadProxy()
  loadAppConfig()
  loadSysSrc()
  loadCdnStatus()
  loadBg()
  loadNavHidden()
  checkRollback()
  if (isAdmin.value) loadTokens()
  loadOAuth()
  handleOauthBoundQuery()
  checkUpgrade().catch(() => {})
  try {
    await brand.load()
    panelNameForm.value = brand.name.value
  } catch {
    /* 保持本地缓存 */
  }
})

/* ---- 第三方登录（OAuth）：提供商配置、全局策略与当前用户绑定 ---- */
const oauthLoading = ref(false)
const oauthSaving = ref(false)
const oauthProvs = ref<any[]>([])
const oauthEnabled = ref<{ id: string; label: string }[]>([]) // 匿名可读，供非 admin 用户的绑定按钮
const oauthGlobal = reactive({ auto_register: false, auto_role: 'viewer' })
const oauthSecrets = reactive<Record<string, string>>({})
const oauthBinds = ref<any[]>([])
const oauthRoleOptions = [
  { label: '默认角色：只读', value: 'viewer' },
  { label: '默认角色：操作员', value: 'operator' },
  { label: '默认角色：管理员', value: 'admin' }
]

async function loadOAuth() {
  oauthLoading.value = true
  try {
    const d: any = await api.get('/auth/oauth/config')
    oauthProvs.value = (d.providers || []).map((p: any) => ({ ...p }))
    oauthGlobal.auto_register = !!d.global?.auto_register
    oauthGlobal.auto_role = d.global?.auto_role || 'viewer'
  } catch {
    /* 非 admin 忽略 */
  }
  try {
    oauthEnabled.value = (await api.get('/auth/oauth/providers')) as any
  } catch {
    oauthEnabled.value = []
  }
  try {
    oauthBinds.value = (await api.get('/auth/oauth/binds')) as any
  } catch {
    oauthBinds.value = []
  }
  oauthLoading.value = false
}

// 新增一个自定义 OIDC 提供商（稳定 ID 前端生成，进回调 URL：仅字母/数字/中划线）
function addOAuthProv() {
  if (oauthProvs.value.length >= 10) {
    toast.warning('最多配置 10 个第三方登录提供商')
    return
  }
  const id = 'c-' + Math.random().toString(36).slice(2, 10)
  oauthProvs.value.push({
    id,
    label: '',
    enabled: false,
    client_id: '',
    scopes: '',
    auth_url: '',
    token_url: '',
    user_info_url: '',
    sub_field: '',
    name_field: '',
    base_url: '',
    has_secret: false
  })
}

async function removeOAuthProv(idx: number) {
  const p: any = oauthProvs.value[idx]
  if (!p) return
  try {
    await confirmBox({
      title: '删除提供商',
      content: `删除「${p.label || p.id}」后，已绑定该提供商的第三方账号将无法登录，继续？`,
      danger: true
    })
  } catch {
    return
  }
  oauthProvs.value.splice(idx, 1)
  delete oauthSecrets[p.id]
  // 直接保存，删除立即生效
  oauthSaving.value = true
  try {
    await api.put('/auth/oauth/config', {
      providers: oauthProvs.value,
      secrets: { ...oauthSecrets },
      global: { auto_register: oauthGlobal.auto_register, auto_role: oauthGlobal.auto_role }
    })
    toast.success('已删除')
    loadOAuth()
  } finally {
    oauthSaving.value = false
  }
}

async function saveOAuth() {
  const unnamed = oauthProvs.value.find((p) => !String(p.label || '').trim() && p.enabled)
  if (unnamed) {
    toast.warning('已启用的提供商需填写显示名称')
    return
  }
  oauthSaving.value = true
  try {
    await api.put('/auth/oauth/config', {
      providers: oauthProvs.value,
      secrets: { ...oauthSecrets },
      global: { auto_register: oauthGlobal.auto_register, auto_role: oauthGlobal.auto_role }
    })
    Object.keys(oauthSecrets).forEach((k) => delete oauthSecrets[k])
    toast.success('OAuth 配置已保存')
    loadOAuth()
  } finally {
    oauthSaving.value = false
  }
}

function oauthCallbackURL(id: string) {
  const p: any = oauthProvs.value.find((x) => x.id === id)
  const base = p?.base_url ? String(p.base_url).replace(/\/+$/, '') : panelOrigin
  return `${base}/api/auth/oauth/${id}/callback`
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success('已复制')
  } catch {
    toast.warning('复制失败，请手动选择复制')
  }
}

// 发起绑定：带当前会话跳提供商授权页，回调后绑定当前用户并回设置页
function oauthLinkNow(id: string) {
  window.location.href = `/api/auth/oauth/${id}/link`
}

async function oauthUnbindNow(provider: string) {
  try {
    await confirmBox({ title: '解绑确认', content: '解绑后该第三方账号将无法登录面板，继续？', danger: true })
  } catch {
    return
  }
  await api.post(`/auth/oauth/unbind/${provider}`)
  toast.success('已解绑')
  loadOAuth()
}

// link 回调成功后的提示（/setting?oauth_bound=1）：仅移除该参数，保留 ?tab= 等其余深链
function handleOauthBoundQuery() {
  const q = new URLSearchParams(window.location.search)
  if (!q.get('oauth_bound')) return
  toast.success('第三方账号绑定成功')
  q.delete('oauth_bound')
  const rest = q.toString()
  window.history.replaceState({}, '', window.location.pathname + (rest ? `?${rest}` : ''))
}

/* ---- CDN 加速（恒枢云 SCDN）：API 密钥手动配置 ---- */
const cdnStatus = ref<any>({})
const cdnKeyForm = reactive({ key: '' })
const cdnKeySaving = ref(false)

// 已购套餐里可指定 package_id 的项（-1 = 不限流量）
const cdnPackages = computed(() => ((cdnStatus.value as any).packages || []).filter((p: any) => p && p.id != null))
function pkgLabel(p: any) {
  const remain = p.traffic_remain_gb == null ? '' : Number(p.traffic_remain_gb) < 0 ? '流量不限' : `剩 ${p.traffic_remain_gb}GB`
  const exp = p.expires_at ? `，至 ${String(p.expires_at).slice(0, 10)}` : ''
  return `${p.package_name || p.id}（${remain}${exp}）`
}

async function loadCdnStatus() {
  try {
    cdnStatus.value = (await api.get('/cdn/status')) as any
  } catch {
    cdnStatus.value = {}
  }
}

async function saveCdnKey() {
  const key = cdnKeyForm.key.trim()
  if (!key) {
    toast.warning('请填写 API 密钥')
    return
  }
  cdnKeySaving.value = true
  try {
    const r: any = await api.post('/cdn/key', { key })
    cdnKeyForm.key = ''
    toast.success('API 密钥已保存并验证通过' + (r?.username ? `（账号 ${r.username}）` : ''))
    loadCdnStatus()
  } finally {
    cdnKeySaving.value = false
  }
}

async function clearCdnKey() {
  try {
    await confirmBox({
      title: '清除 CDN 密钥',
      content: '清除后网站将无法新接入 CDN（已开通的恒枢云站点不受影响，可在其控制台管理），继续？',
      danger: true
    })
  } catch {
    return
  }
  cdnKeySaving.value = true
  try {
    await api.delete('/cdn/key')
    toast.success('已清除 CDN API 密钥')
    loadCdnStatus()
  } finally {
    cdnKeySaving.value = false
  }
}

/* ---- 开放 API Token 与 MCP Token（相互独立：密钥、权限、生命周期各自配置） ---- */
const panelOrigin = location.origin
const apiToken = ref<any>({ enabled: false, token: '', mode: 'full', scopes: [], readonly: false, scopes_known: [] })
const mcpToken = ref<any>({ enabled: false, token: '', mode: 'full', scopes: [], readonly: false, scopes_known: [] })
const apiRevealed = ref(false)
const mcpRevealed = ref(false)
const tokenBusy = ref(false)
const permSaving = ref(false)

const scopeNames: Record<string, string> = {
  status: '总览仪表盘', sites: '网站', runtimes: '运行时', nodes: '节点', certs: 'SSL 证书',
  firewall: '防火墙', dbmgr: '数据库', apps: '应用商店', tasks: '计划任务', files: '文件管理',
  term: '终端', proc: '进程', notify: '通知', alerts: '告警', audit: '审计日志',
  s3: '对象存储', setting: '面板设置', auth: '账号会话', mcp: 'MCP 工具'
}
const scopeLabel = (s: string) => scopeNames[s] || s
const scopeOptions = (t: any) => (t?.scopes_known || []).map((s: string) => ({ label: scopeLabel(s), value: s }))

const permModeOptions = [
  { label: '完整权限（等效管理员）', value: 'full' },
  { label: '按模块授权', value: 'custom' }
]

const apiPermForm = reactive({ mode: 'full', scopes: [] as string[], readonly: false })
const mcpPermForm = reactive({ mode: 'full', scopes: [] as string[], readonly: false })

const permLabelOf = (t: any) => {
  if (!t.enabled) return '—'
  const mode = t.mode === 'custom' ? `自定义 ${t.scopes.length} 个模块` : '完整权限'
  return t.readonly ? `${mode} · 只读` : mode
}
const apiPermLabel = computed(() => permLabelOf(apiToken.value))
const mcpPermLabel = computed(() => permLabelOf(mcpToken.value))

function syncForm(form: { mode: string; scopes: string[]; readonly: boolean }, t: any) {
  form.mode = t.mode || 'full'
  form.scopes = [...(t.scopes || [])]
  form.readonly = !!t.readonly
}

const fwStatus = ref<any>({ tool: 'none', enabled: false })
const tlsEnabled = ref(false)
const fwOk = computed(() => fwStatus.value.tool !== 'none' && fwStatus.value.enabled)
const fwLabel = computed(() => (fwStatus.value.tool === 'none' ? '未检测（不拦截）' : fwOk.value ? '已放行' : '未放行'))
const promptShown = ref(false)

const mcpPrompt = ref('')
const guideLoading = ref(false)

async function loadAgentGuide() {
  guideLoading.value = true
  try {
    const r: any = await api.get('/mcp/agent-guide')
    mcpPrompt.value = r?.markdown || ''
    promptShown.value = true
    if (!mcpPrompt.value) toast.warning('提示词生成失败，请重试')
  } catch {
    toast.error('获取安装提示词失败（需 admin 会话且已启用 MCP Token）')
  } finally {
    guideLoading.value = false
  }
}

async function copyPrompt() {
  try {
    await navigator.clipboard.writeText(mcpPrompt.value)
    toast.success('提示词已复制，请整篇粘贴至 AI 工具执行')
  } catch {
    toast.warning('复制失败，请手动选择文本复制')
  }
}

async function loadMcpEnv() {
  try {
    fwStatus.value = await api.get('/firewall/status')
  } catch {
    /* 忽略 */
  }
  try {
    tlsEnabled.value = !!(await api.get('/setting/tls/status') as any)?.tls?.enabled
  } catch {
    /* 忽略 */
  }
}

async function loadTokens() {
  try {
    apiToken.value = (await api.get('/setting/api-token')) as any
    syncForm(apiPermForm, apiToken.value)
  } catch {
    /* 非 admin 忽略 */
  }
  try {
    mcpToken.value = (await api.get('/mcp/token')) as any
    syncForm(mcpPermForm, mcpToken.value)
    promptShown.value = false
  } catch {
    /* 非 admin 忽略 */
  }
  loadMcpEnv()
}

async function genToken(target: 'api' | 'mcp') {
  const st = target === 'api' ? apiToken : mcpToken
  const form = target === 'api' ? apiPermForm : mcpPermForm
  if (st.value.enabled) {
    try {
      await confirmBox({
        title: '重置 Token',
        content: `重置后已配置的 ${target === 'api' ? 'API' : 'MCP'} 客户端将立即失效，需更新 Token，继续？`,
        danger: true
      })
    } catch {
      return
    }
  }
  tokenBusy.value = true
  try {
    const path = target === 'api' ? '/setting/api-token' : '/mcp/token'
    const r: any = await api.post(path, { mode: form.mode, scopes: form.scopes, readonly: form.readonly })
    if (target === 'api') {
      apiToken.value = r
      apiRevealed.value = true
    } else {
      mcpToken.value = r
      promptShown.value = false
    }
    syncForm(form, st.value)
    toast.success('Token 已生成')
  } finally {
    tokenBusy.value = false
  }
}

async function savePerm(target: 'api' | 'mcp') {
  const st = target === 'api' ? apiToken : mcpToken
  const form = target === 'api' ? apiPermForm : mcpPermForm
  if (form.mode === 'custom' && form.scopes.length === 0) {
    toast.warning('请至少勾选一个模块，或改用完整权限')
    return
  }
  permSaving.value = true
  try {
    const path = target === 'api' ? '/setting/api-token' : '/mcp/token'
    const r: any = await api.put(path, { mode: form.mode, scopes: form.scopes, readonly: form.readonly })
    if (target === 'api') apiToken.value = r
    else mcpToken.value = r
    syncForm(form, st.value)
    toast.success('权限已更新并立即生效')
  } finally {
    permSaving.value = false
  }
}

async function clearToken(target: 'api' | 'mcp') {
  const isApi = target === 'api'
  try {
    await confirmBox({
      title: isApi ? '禁用开放 API' : '禁用 MCP Server',
      content: isApi ? '禁用后所有 API 客户端立即失效，继续？' : '禁用后所有已配置的 MCP 客户端立即失效，继续？',
      danger: true
    })
  } catch {
    return
  }
  tokenBusy.value = true
  try {
    const path = isApi ? '/setting/api-token' : '/mcp/token'
    const r: any = await api.delete(path)
    if (isApi) {
      apiToken.value = r
      apiRevealed.value = false
    } else {
      mcpToken.value = r
      mcpRevealed.value = false
    }
    toast.success('已禁用')
  } finally {
    tokenBusy.value = false
  }
}
</script>

<style scoped>
/* 分组内容：全宽单列流式，无定宽容器 */
.setting-group {
  display: flex;
  flex-direction: column;
  gap: var(--ui-s4);
  min-width: 0;
}

/* 并排面板按自然高度对齐，避免被拉伸出空白 */
.ui-grid--top { align-items: start; }

/* 侧边栏功能开关：分组网格 + 每项名称/开关 */
.nav-groups { display: flex; flex-direction: column; gap: var(--ui-s4); }
.nav-group__label {
  margin-bottom: 6px;
  font-size: var(--ui-fs-12);
  font-weight: 600;
  color: var(--ui-ink-3);
}
.nav-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: 6px;
}
.nav-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-width: 0;
  padding: 6px 10px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-r-sm);
  background: var(--ui-raised);
}
.nav-item__name {
  min-width: 0;
  font-size: var(--ui-fs-12);
  color: var(--ui-ink-2);
}

/* 按模块授权：覆盖 UiCheckboxGroup 默认的 flex 行 */
.scope-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 6px 12px;
  width: 100%;
}

/* 二维码：白底保证暗色主题下可扫描 */
.qr-box {
  display: inline-flex;
  flex: 0 0 auto;
  padding: 8px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-r-sm);
  background: #fff;
}

.bg-preview {
  display: block;
  max-width: 320px;
  max-height: 160px;
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-r-sm);
}

.mono-wrap { overflow-wrap: anywhere; }
</style>
