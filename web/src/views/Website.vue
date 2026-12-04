<template>
  <div class="ui-page">
    <!-- 运行状态条：Nginx 结论 + 全局动作 -->
    <section class="ui-panel">
      <div class="ui-panel__body ui-panel__body--dense">
        <div class="ui-row ui-row--between">
          <div class="ui-row">
            <UiStatusPill :label="nginxLabel" :tone="nginxTone" :pulse="!!nginx.running" />
            <span v-if="nginx.installed && nginx.version" class="ui-mono ui-muted">{{ nginx.version }}</span>
            <span class="ui-hint">Nginx 配置在写入前执行 nginx -t 校验，失败自动回滚</span>
          </div>
          <div class="ui-row ui-row--tight">
            <UiButton v-if="!nginx.installed" type="primary" size="sm" :loading="installing" @click="installNginx">
              安装 Nginx
            </UiButton>
            <template v-else>
              <UiButton size="sm" :loading="acting === 'reload'" @click="nginxDo('reload')">重载</UiButton>
              <UiDropdown placement="bottomRight">
                <UiButton size="sm">Nginx<ArrowDown /></UiButton>
                <template #overlay>
                  <UiMenu>
                    <UiMenuItem v-if="!nginx.running" @click="onNginxMenu('start')">启动 Nginx</UiMenuItem>
                    <UiMenuItem v-if="nginx.running" @click="onNginxMenu('restart')">重启 Nginx</UiMenuItem>
                    <UiMenuItem v-if="nginx.running" danger @click="onNginxMenu('stop')">停止 Nginx</UiMenuItem>
                    <UiMenuDivider />
                    <UiMenuItem @click="onNginxMenu('configs')">配置文件</UiMenuItem>
                    <UiMenuItem :disabled="importing" @click="onNginxMenu('import')">同步系统站点</UiMenuItem>
                  </UiMenu>
                </template>
              </UiDropdown>
            </template>
            <UiButton type="primary" size="sm" :icon="PlusOutlined" @click="openCreate()">创建站点</UiButton>
            <UiButton size="sm" :icon="Reload" :loading="loading" @click="load">刷新</UiButton>
          </div>
        </div>
      </div>
    </section>

    <div class="ui-grid ui-grid--4">
      <UiStatCard dense label="站点总数" :value="totalStats.total" :icon="Connection" tone="neutral">
        <template #sub>当前筛选 {{ filteredSites.length }} 个</template>
      </UiStatCard>
      <UiStatCard dense label="已启用" :value="totalStats.enabled" :icon="CircleCheckFilled" tone="ok">
        <template #sub>配置已生成且开关打开</template>
      </UiStatCard>
      <UiStatCard dense label="HTTPS" :value="totalStats.https" :icon="StampFill" tone="ok">
        <template #sub>已绑定 SSL 证书</template>
      </UiStatCard>
      <UiStatCard dense label="CDN 加速域名" :value="cdnTotal" :icon="Shield" tone="neutral">
        <template #sub>恒枢云已开通绑定</template>
      </UiStatCard>
    </div>

    <UiPanel title="站点列表" description="按类型筛选；HTML / PHP 为文件站，其余分类为反向代理到本机后端" :icon="Connection" flush>
      <div class="site-toolbar">
        <UiSegmented v-model:value="seg" :options="segOptions" />
        <UiSelect
          v-model="subFilter"
          size="sm"
          class="site-toolbar__sub"
          placeholder="后端项目类型"
          :clearable="!!subFilter"
        >
          <UiOption
            v-for="t in backendTypes"
            :key="t.id"
            :value="t.id"
            :label="`${t.name} 项目（${catCounts[t.id] || 0}）`"
          />
        </UiSelect>
        <span class="ui-grow" />
        <span class="ui-hint ui-mono">{{ filteredSites.length }} / {{ sites.length }}</span>
      </div>

      <UiTable :data="filteredSites" :loading="loading" row-key="id">
        <template #empty>
          <UiEmpty
            compact
            :title="typeFilter === 'all' ? '还没有站点' : CATE_NAME[typeFilter] + '分类下还没有站点'"
            :description="
              typeFilter === 'html' || typeFilter === 'php' || typeFilter === 'all'
                ? '创建后 Nginx 自动生成配置；HTML/PHP 为文件站。'
                : '创建后反向代理到本机端口，请先在「进程管理」启动对应后端服务。'
            "
          >
            <template #action>
              <UiButton type="primary" @click="openCreate(typeFilter === 'all' ? undefined : typeFilter)">
                {{ typeFilter === 'all' ? '创建站点' : '创建' + CATE_NAME[typeFilter] }}
              </UiButton>
            </template>
          </UiEmpty>
        </template>

        <UiColumn label="站点" min-width="150">
          <template #default="{ row }"><b>{{ row.name }}</b></template>
        </UiColumn>
        <UiColumn label="类型" width="110">
          <template #default="{ row }">
            <UiStatusPill :label="typeLabel(row)" tone="neutral" :dot="false" />
          </template>
        </UiColumn>
        <UiColumn label="域名 / 根目录" min-width="210">
          <template #default="{ row }">
            <span class="ui-mono">{{ row.domains }}</span>
            <div v-if="row.root" class="site-root">
              <a class="ui-link" title="在文件管理中打开" @click="openRoot(row)">{{ row.root }}</a>
            </div>
          </template>
        </UiColumn>
        <UiColumn label="SSL" width="90">
          <template #default="{ row }">
            <UiStatusPill v-if="row.ssl_cert" label="HTTPS" tone="ok" :dot="false" />
            <span v-else class="ui-muted">—</span>
          </template>
        </UiColumn>
        <UiColumn label="CDN" width="84">
          <template #default="{ row }">
            <UiStatusPill
              v-if="(cdnMap[row.id] || []).length"
              :label="`CDN×${(cdnMap[row.id] || []).length}`"
              tone="ok"
              :dot="false"
            />
            <span v-else class="ui-muted">—</span>
          </template>
        </UiColumn>
        <UiColumn label="启用" width="76">
          <template #default="{ row }">
            <UiSwitch
              :checked="row.enabled && row.conf_exists"
              :aria-label="`启用 ${row.name}`"
              @change="toggle(row)"
            />
          </template>
        </UiColumn>
        <UiColumn label="操作" width="300" align="right" fixed="right">
          <template #default="{ row }">
            <div class="site-actions">
              <UiButton type="text" size="sm" @click="openEdit(row)">编辑</UiButton>
              <UiButton type="text" size="sm" @click="openTraffic(row)">流量</UiButton>
              <UiDropdown placement="bottomRight">
                <UiButton type="text" size="sm">日志<ArrowDown /></UiButton>
                <template #overlay>
                  <UiMenu>
                    <UiMenuItem @click="viewLog(row, 'access')">访问日志</UiMenuItem>
                    <UiMenuItem @click="viewLog(row, 'error')">错误日志</UiMenuItem>
                  </UiMenu>
                </template>
              </UiDropdown>
              <UiButton type="text" size="sm" @click="openCdn(row)">CDN</UiButton>
              <UiDropdown placement="bottomRight">
                <UiButton type="text" size="sm">更多<ArrowDown /></UiButton>
                <template #overlay>
                  <UiMenu>
                    <UiMenuItem @click="openSiteBackup(row)">数据备份</UiMenuItem>
                    <UiMenuDivider />
                    <UiMenuItem danger @click="del(row)">删除站点</UiMenuItem>
                  </UiMenu>
                </template>
              </UiDropdown>
            </div>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <!-- 创建 / 编辑站点 -->
    <UiDrawer v-model:open="dlg" :title="dlgTitle" :width="720">
      <UiForm layout="vertical" @submit.prevent>
        <section class="form-sec">
          <div class="form-sec__title">基本信息</div>
          <UiFormItem label="站点标识">
            <UiInput
              v-model="form.name"
              placeholder="小写字母数字点短横线，如 myblog"
              :disabled="!!form.id"
            />
          </UiFormItem>
          <UiFormItem label="域名" help="多个域名用空格分隔">
            <UiInput v-model="form.domains" placeholder="example.com www.example.com（空格分隔多个）" />
          </UiFormItem>
        </section>

        <section class="form-sec">
          <div class="form-sec__title">类型与目标</div>
          <UiFormItem label="站点类型">
            <UiRadioGroup v-model:value="form.type" button :options="siteTypeOptions" />
          </UiFormItem>

          <UiFormItem
            v-if="form.type !== 'proxy'"
            label="网站根目录"
            help="统一存放在 /www/wwwroot 下：已按站点标识自动填充，可手动调整；保存时自动创建目录。"
          >
            <UiInput v-model="form.root" placeholder="/www/wwwroot/站点标识" />
          </UiFormItem>

          <UiFormItem v-if="form.type === 'php'" label="PHP 版本">
            <UiSelect
              v-if="phpOptions.length"
              v-model="phpChoice"
              placeholder="选择面板已安装的 PHP 版本"
              :clearable="!!phpChoice"
            >
              <UiOption
                v-for="p in phpOptions"
                :key="p.value"
                :value="p.value"
                :label="`PHP ${p.version} · ${p.value}`"
              />
              <UiOption :value="PHP_CUSTOM" label="手动输入 FPM 地址…" />
            </UiSelect>
            <UiInput
              v-if="!phpOptions.length || phpChoice === PHP_CUSTOM"
              v-model="form.php_socket"
              placeholder="/run/php/php8.2-fpm.sock 或 127.0.0.1:9000"
            />
            <UiAlert v-if="!phpOptions.length" tone="warn">
              未检测到面板安装的 PHP：请先到「软件商店」安装 PHP 后刷新，或直接填写 FPM 地址
            </UiAlert>
          </UiFormItem>

          <UiFormItem
            v-if="form.type === 'proxy'"
            label="项目分类"
            help="分类仅用于列表筛选展示；请先确保对应后端服务已在「进程管理」中启动。"
          >
            <UiSelect v-model="form.sub_type">
              <UiOption
                v-for="s in subTypeOptions"
                :key="s.value || 'none'"
                :value="s.value"
                :label="s.label"
              />
            </UiSelect>
          </UiFormItem>

          <UiFormItem v-if="form.type === 'proxy'" label="反代目标">
            <UiInput v-model="form.upstream" placeholder="http://127.0.0.1:3000" />
          </UiFormItem>

          <UiFormItem v-if="form.type === 'proxy'" label="附加路径规则">
            <div v-for="(loc, i) in form.extra" :key="i" class="loc-row">
              <UiInput v-model="loc.prefix" placeholder="/api" />
              <UiInput v-model="loc.target" placeholder="http://127.0.0.1:8000" />
              <UiButton
                type="danger-ghost"
                size="sm"
                :icon="Delete"
                title="删除规则"
                aria-label="删除规则"
                @click="form.extra.splice(i, 1)"
              />
            </div>
            <div>
              <UiButton size="sm" :icon="PlusOutlined" @click="form.extra.push({ prefix: '', target: '' })">
                添加规则
              </UiButton>
            </div>
          </UiFormItem>
        </section>

        <section class="form-sec">
          <div class="form-sec__title">HTTPS</div>
          <UiFormItem label="SSL 证书">
            <UiSelect
              v-model="sslCert"
              placeholder="选择已托管证书、自动申请或留空"
              :clearable="!!form.ssl_cert"
            >
              <UiOption
                :value="AUTO_CERT"
                label="自动申请证书（DNS 验证 · Let's Encrypt · 支持泛域名）"
              />
              <UiOption
                v-for="ct in certs"
                :key="ct.domain"
                :value="ct.domain"
                :label="`${ct.domain}（至 ${ct.not_after?.slice(0, 10)}）`"
              />
            </UiSelect>
            <UiAlert v-if="form.ssl_cert && form.ssl_cert !== AUTO_CERT" tone="neutral">
              将使用 <span class="ui-mono">{{ certBase }}</span> 路径下 fullchain.pem / privkey.pem
            </UiAlert>
          </UiFormItem>

          <UiFormItem
            v-if="form.ssl_cert === AUTO_CERT"
            label="通知邮箱（可选）"
            help="保存站点后将用「域名接入」所选 DNS 账户经 DNS-01 验证自动申请并绑定：不占 80/443（Nginx 不停机）、泛域名与 CDN 加速模式均可用、90 天到期自动续期。"
          >
            <UiInput v-model="certEmail" placeholder="ACME 账户邮箱，首次注册时使用，可留空" />
          </UiFormItem>

          <UiFormItem v-if="form.ssl_cert" label="强制 HTTPS">
            <UiSwitch v-model:checked="form.force_https" />
          </UiFormItem>
        </section>

        <section class="form-sec">
          <div class="form-sec__title">域名接入（保存站点后自动执行）</div>
          <UiFormItem label="接入方式" :help="accessModeHint">
            <UiRadioGroup v-model:value="form.access_mode" button :options="accessModeOptions" />
          </UiFormItem>

          <template v-if="form.access_mode !== 'none'">
            <UiFormItem
              label="DNS 账户"
              :help="
                dnsAccounts.length
                  ? '解析结果保存后逐域名同步反馈（弹窗），明细见「域名解析 → 解析日志」。'
                  : '还没有 DNS 账户：可到「域名解析」页添加，或选择「暂不解析」后手动到服务商配置。'
              "
            >
              <UiSelect
                v-model="dnsAccountId"
                placeholder="选择 DNS 账户"
                :clearable="!!form.dns_account_id"
              >
                <UiOption
                  v-for="a in dnsAccounts"
                  :key="a.id"
                  :value="a.id"
                  :label="`${a.name}（${dnsProviderName(a.provider)}）`"
                />
              </UiSelect>
            </UiFormItem>
          </template>

          <template v-if="form.access_mode === 'cdn'">
            <UiAlert v-if="!cdnStatus.valid" tone="warn">
              API 密钥未配置或已失效{{ cdnStatus.configured ? '（' + cdnStatus.error + '）' : '' }}——请先在「系统设置 → 接入与扩展 → CDN 加速（恒枢云）」手动配置密钥。
              <template #action>
                <UiButton type="text" size="sm" @click="goCdnSetting">去配置</UiButton>
              </template>
            </UiAlert>
            <template v-else>
              <UiFormItem label="CDN 套餐">
                <UiSelect
                  v-model="cdnPackageId"
                  placeholder="自动选取已购套餐（默认）"
                  :clearable="cdnCfg.package_id != null"
                >
                  <UiOption v-for="p in cdnPackages" :key="p.id" :value="p.package_id" :label="pkgLabel(p)" />
                </UiSelect>
              </UiFormItem>
              <UiFormItem label="回源地址">
                <UiInput
                  v-model="cdnCfg.origin_addr"
                  :placeholder="
                    cdnStatus.server_ip ? `默认本机公网 IPv4 ${cdnStatus.server_ip}` : '填写源站公网 IPv4 或域名'
                  "
                />
              </UiFormItem>
              <UiFormItem label="回源协议">
                <UiRadioGroup v-model:value="cdnCfg.origin_protocol" button :options="originProtocolOptions" />
              </UiFormItem>
              <UiFormItem label="CDN 强制 HTTPS 跳转">
                <UiSwitch v-model:checked="cdnCfg.force_https" />
              </UiFormItem>
            </template>
          </template>
        </section>
      </UiForm>

      <template #footer>
        <UiButton @click="dlg = false">取消</UiButton>
        <UiButton type="primary" :loading="saving" @click="save">保存（nginx -t 校验）</UiButton>
      </template>
    </UiDrawer>

    <!-- 站点日志 -->
    <UiModal v-model:open="logDlg" :title="`日志 - ${logSite} (${logType})`" :width="860" :show-footer="false">
      <UiCodeBlock :content="logContent" :label="`${logSite} / ${logType}.log`" empty-text="（日志为空）" />
    </UiModal>

    <!-- 站点数据备份 -->
    <UiModal
      v-model:open="bakDlg"
      :title="'数据备份 - ' + (bakSite?.name || '')"
      :width="720"
      :show-footer="false"
    >
      <UiToolbar>
        <UiButton type="primary" size="sm" :loading="bakCreating" @click="createSiteBackup">立即备份</UiButton>
        <UiButton size="sm" :icon="Reload" @click="loadSiteBackups">刷新</UiButton>
        <template #note>打包站点根目录与 Nginx 配置为 tar.gz，可下载导出、上传导入恢复。</template>
      </UiToolbar>
      <UiTable
        :data="siteBackups"
        :loading="bakLoading"
        row-key="file"
        empty-title="暂无备份"
        empty-description="点击「立即备份」生成第一个备份包。"
      >
        <UiColumn label="文件" min-width="300">
          <template #default="{ row }"><span class="ui-mono">{{ row.file }}</span></template>
        </UiColumn>
        <UiColumn label="大小" width="110" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ fmtSize(row.size) }}</span></template>
        </UiColumn>
        <UiColumn label="时间" width="170">
          <template #default="{ row }"><span class="ui-mono">{{ row.time }}</span></template>
        </UiColumn>
        <UiColumn label="操作" width="240" align="right">
          <template #default="{ row }">
            <div class="site-actions">
              <UiButton size="sm" @click="downloadSiteBackup(row)">下载</UiButton>
              <UiButton size="sm" @click="restoreSiteBackup(row)">恢复</UiButton>
              <UiButton type="danger-ghost" size="sm" @click="deleteSiteBackup(row)">删除</UiButton>
            </div>
          </template>
        </UiColumn>
      </UiTable>
      <p class="ui-hint">
        恢复前当前数据自动留存为 *.pre-restore-*.tar.gz 安全备份；也支持「上传恢复」导入外部 tar.gz。
      </p>
      <div class="bak-upload">
        <UiUpload accept=".tar.gz,.tgz" :before-upload="pickBakFile">
          <UiButton size="sm">选择备份包…</UiButton>
        </UiUpload>
        <span v-if="uploadBakFile" class="ui-mono ui-muted ui-truncate bak-upload__name">{{ uploadBakFile.name }}</span>
        <UiButton size="sm" type="primary" :disabled="!uploadBakFile" @click="uploadRestore">上传恢复</UiButton>
      </div>
    </UiModal>

    <!-- CDN 加速管理（恒枢云） -->
    <UiModal
      v-model:open="cdnDlg"
      :title="'CDN 加速 - ' + (cdnSite?.name || '')"
      :width="820"
      :show-footer="false"
    >
      <UiAlert v-if="!cdnStatus.configured" tone="warn">
        未配置恒枢云 API 密钥：请先在「系统设置 → 接入与扩展 → CDN 加速（恒枢云）」手动配置。
        <template #action>
          <UiButton type="text" size="sm" @click="goCdnSetting">去配置</UiButton>
        </template>
      </UiAlert>
      <UiAlert v-else-if="!cdnStatus.valid" tone="warn">
        API 密钥已失效：{{ cdnStatus.error }}，请在「系统设置 → 接入与扩展」重新保存密钥。
        <template #action>
          <UiButton type="text" size="sm" @click="goCdnSetting">去配置</UiButton>
        </template>
      </UiAlert>

      <template v-if="cdnStatus.valid">
        <section class="form-sec">
          <div class="form-sec__title">接入配置（幂等：已开通的域名自动跳过，仅补建新增域名）</div>
          <UiForm layout="vertical" @submit.prevent>
            <UiFormItem label="CDN 套餐">
              <UiSelect
                v-model="cdnPackageId"
                placeholder="自动选取已购套餐（默认）"
                :clearable="cdnCfg.package_id != null"
              >
                <UiOption v-for="p in cdnPackages" :key="p.id" :value="p.id" :label="pkgLabel(p)" />
              </UiSelect>
            </UiFormItem>
            <UiFormItem label="回源地址">
              <UiInput
                v-model="cdnCfg.origin_addr"
                :placeholder="
                  cdnStatus.server_ip ? `默认本机公网 IPv4 ${cdnStatus.server_ip}` : '填写源站公网 IPv4 或域名'
                "
              />
            </UiFormItem>
            <UiFormItem label="回源协议与边缘 HTTPS">
              <div class="ui-row">
                <UiRadioGroup v-model:value="cdnCfg.origin_protocol" button :options="originProtocolOptions" />
                <UiSwitch v-model:checked="cdnCfg.force_https" aria-label="强制 HTTPS" />
                <span class="ui-hint">强制 HTTPS</span>
              </div>
            </UiFormItem>
            <UiFormItem label="DNS 账户（自动 CNAME）">
              <UiSelect
                v-model="cdnDnsAccountId"
                placeholder="不自动解析"
                :clearable="!!cdnCfg.dns_account_id"
              >
                <UiOption
                  v-for="a in dnsAccounts"
                  :key="a.id"
                  :value="a.id"
                  :label="`${a.name}（${dnsProviderName(a.provider)}）`"
                />
              </UiSelect>
            </UiFormItem>
          </UiForm>
          <div>
            <UiButton type="primary" :loading="cdnApplying" @click="applyCdnCfg">应用配置</UiButton>
          </div>
        </section>

        <section class="form-sec">
          <div class="form-sec__title">已开通域名（{{ cdnBindings.length }}）</div>
          <UiTable
            :data="cdnBindings"
            row-key="domain"
            empty-title="尚未开通 CDN"
            empty-description="点击「应用配置」为站点绑定域名开通恒枢云 CDN 加速。"
          >
            <UiColumn label="域名" min-width="200">
              <template #default="{ row }"><span class="ui-mono">{{ row.domain }}</span></template>
            </UiColumn>
            <UiColumn label="CNAME" min-width="220">
              <template #default="{ row }"><span class="ui-mono ui-muted">{{ row.cname || '—' }}</span></template>
            </UiColumn>
            <UiColumn label="状态" width="90">
              <template #default="{ row }">
                <UiStatusPill :label="row.enabled ? '启用' : '停用'" :tone="row.enabled ? 'ok' : 'neutral'" :dot="false" />
              </template>
            </UiColumn>
          </UiTable>

          <div class="ui-row">
            <UiSelect
              v-model="cdnSyncAccount"
              size="sm"
              class="cdn-sync-account"
              placeholder="选择 DNS 账户"
              :clearable="!!cdnSyncAccount"
            >
              <UiOption
                v-for="a in dnsAccounts"
                :key="a.id"
                :value="a.id"
                :label="`${a.name}（${dnsProviderName(a.provider)}）`"
              />
            </UiSelect>
            <UiButton size="sm" :disabled="!cdnBindings.length" @click="syncCname">同步 CNAME 解析</UiButton>
            <UiButton size="sm" :disabled="!cdnBindings.length" :loading="cdnRefreshing" @click="refreshCdnCache">
              刷新缓存
            </UiButton>
            <UiButton v-if="cdnBindings.length" type="danger-ghost" size="sm" @click="destroyCdn">
              删除 CDN 站点
            </UiButton>
          </div>
          <p class="ui-hint">
            CNAME 指向 CDN 分配值后加速才生效；「同步 CNAME 解析」会同时移除同名 A/AAAA 记录，结果见「域名解析 → 解析日志」。
          </p>
        </section>
      </template>
    </UiModal>

    <!-- 域名接入结果（保存站点后的同步执行反馈） -->
    <UiModal v-model:open="arDlg" title="域名接入结果" :width="820" :show-footer="false">
      <UiAlert v-if="arCert" :tone="arCert.ok ? 'ok' : 'warn'">{{ arCert.text }}</UiAlert>
      <UiTable :data="arRows" row-key="domain" empty-title="没有执行任何接入操作">
        <UiColumn label="域名" min-width="170">
          <template #default="{ row }"><span class="ui-mono">{{ row.domain }}</span></template>
        </UiColumn>
        <UiColumn label="DNS 解析" min-width="220">
          <template #default="{ row }"><span class="ui-mono">{{ row.dns }}</span></template>
        </UiColumn>
        <UiColumn label="CDN" min-width="200">
          <template #default="{ row }">{{ row.cdn }}</template>
        </UiColumn>
        <UiColumn label="状态" width="90">
          <template #default="{ row }">
            <UiStatusPill :label="row.ok ? '成功' : '失败'" :tone="row.ok ? 'ok' : 'danger'" :dot="false" />
          </template>
        </UiColumn>
      </UiTable>
      <p class="ui-hint">
        执行顺序：创建站点（nginx -t 校验）→ 开通 CDN 站点（如选）→ 写 DNS 解析。失败项可在站点行「CDN」管理弹窗重试；解析明细见「域名解析 → 解析日志」。
      </p>
    </UiModal>

    <!-- NGINX 配置文件 -->
    <UiModal
      v-model:open="confDlg"
      title="Nginx 配置文件（conf.d / sites-enabled）"
      :width="720"
      :show-footer="false"
    >
      <UiTable :data="confList" row-key="file" empty-title="没有配置文件">
        <UiColumn label="文件" min-width="220">
          <template #default="{ row }"><span class="ui-mono">{{ row.file }}</span></template>
        </UiColumn>
        <UiColumn label="目录" min-width="200">
          <template #default="{ row }"><span class="ui-mono ui-muted">{{ row.dir }}</span></template>
        </UiColumn>
        <UiColumn label="面板托管" width="100">
          <template #default="{ row }">
            <UiStatusPill :label="row.managed ? '是' : '否'" :tone="row.managed ? 'ok' : 'neutral'" :dot="false" />
          </template>
        </UiColumn>
        <UiColumn label="操作" width="90" align="right">
          <template #default="{ row }">
            <UiButton size="sm" @click="editConf(row)">编辑</UiButton>
          </template>
        </UiColumn>
      </UiTable>
      <p class="ui-hint">编辑保存前自动执行 nginx -t 校验，失败自动回滚原文件。</p>
    </UiModal>

    <!-- 配置编辑器 -->
    <UiModal v-model:open="confEditDlg" :title="'编辑 - ' + (confEditFile.file || '')" :width="860">
      <UiTextarea v-model="confContent" :rows="22" class="ui-mono conf-editor" />
      <template #footer>
        <UiButton @click="confEditDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="confSaving" @click="saveConf">保存（nginx -t 校验并重载）</UiButton>
      </template>
    </UiModal>

    <!-- 站点访问流量（跟随站点：单站点视图） -->
    <UiDrawer v-model:open="trafficDlg" :title="'访问流量 - ' + traffic.site" :width="900">
      <UiPanel
        title="访问总览"
        description="PV=请求数、UV=独立 IP、流量=响应字节合计；每分钟增量解析站点日志，CDN 接入站点自动按 X-Forwarded-For 识别真实访客 IP"
        :icon="TrendFill"
      >
        <template #actions>
          <UiSelect v-model="traffic.days" size="sm" class="traffic-days" @change="refreshTraffic">
            <UiOption :value="7" label="近 7 天" />
            <UiOption :value="14" label="近 14 天" />
            <UiOption :value="30" label="近 30 天" />
          </UiSelect>
          <UiButton size="sm" :loading="traffic.refreshing" @click="runRefresh">立即解析</UiButton>
          <UiButton size="sm" :icon="Reload" @click="refreshTraffic">刷新</UiButton>
        </template>

        <div class="ui-grid ui-grid--3">
          <UiStatCard dense label="今日请求 PV" :value="fmtInt(traffic.today.pv)" :icon="TrendFill" />
          <UiStatCard dense label="今日访客 UV" :value="fmtInt(traffic.today.uv)" :icon="Avatar" />
          <UiStatCard dense label="今日流量" :value="fmtBytes(traffic.today.bytes)" :icon="CloudServerOutlined" />
          <UiStatCard dense label="累计独立 IP" :value="fmtInt(traffic.total.ips)" :icon="Aim" />
          <UiStatCard dense label="累计请求" :value="fmtInt(traffic.total.pv)" :icon="TrendFill" />
          <UiStatCard dense label="累计流量" :value="fmtBytes(traffic.total.bytes)" :icon="CloudServerOutlined" />
        </div>

        <div ref="trafficChartEl" class="traffic-chart" />

        <UiAlert v-if="!traffic.enabled" tone="warn">
          统计已停用：停用期间不再解析日志，已统计数据保留；重新开启后从上次进度继续。
        </UiAlert>

        <template #footer>
          <div class="ui-row ui-row--between">
            <span class="ui-hint">
              最近解析：{{ traffic.last_scan || '尚未解析' }} · IP 归属地由在线接口后台补全（内网 IP 直接标记）
            </span>
            <span class="ui-row ui-row--tight">
              <span class="ui-hint">流量统计</span>
              <UiSwitch
                size="sm"
                :checked="traffic.enabled"
                :disabled="auth.role !== 'admin'"
                aria-label="流量统计开关"
                @change="toggleTraffic"
              />
            </span>
          </div>
        </template>
      </UiPanel>

      <UiPanel title="访问 IP" description="按维度排序的来源 IP 列表：访问次数、累计流量与归属地" :icon="Aim">
        <template #actions>
          <UiSelect v-model="traffic.sort" size="sm" class="traffic-sort" @change="loadTrafficIPs">
            <UiOption value="hits" label="按访问次数" />
            <UiOption value="bytes" label="按累计流量" />
            <UiOption value="last_at" label="按最近访问" />
          </UiSelect>
          <div class="ui-input-group ip-search">
            <UiInput
              v-model="traffic.q"
              size="sm"
              clearable
              placeholder="搜索 IP"
              @press-enter="loadTrafficIPs"
            />
            <UiButton size="sm" type="primary" :icon="Search" @click="loadTrafficIPs">搜索</UiButton>
          </div>
        </template>

        <UiTable
          :data="traffic.ipItems"
          row-key="ip"
          empty-title="暂无访问记录"
          empty-description="站点收到访问后，来源 IP 会出现在这里"
        >
          <UiColumn label="IP / 归属地" min-width="230">
            <template #default="{ row }">
              <span class="ui-mono">{{ row.ip }}</span>
              <div v-if="ipLocText(row)" class="ui-muted ui-truncate ip-loc" :title="ipISPText(row)">
                {{ ipLocText(row) }}
              </div>
              <div v-else class="ui-muted ip-loc">归属地查询中…</div>
            </template>
          </UiColumn>
          <UiColumn label="访问次数" width="100" align="right">
            <template #default="{ row }"><b class="ui-mono">{{ fmtInt(row.hits) }}</b></template>
          </UiColumn>
          <UiColumn label="累计流量" width="110" align="right">
            <template #default="{ row }"><span class="ui-mono">{{ fmtBytes(row.bytes_sent) }}</span></template>
          </UiColumn>
          <UiColumn label="首次访问" width="150">
            <template #default="{ row }"><span class="ui-mono">{{ row.first_at }}</span></template>
          </UiColumn>
          <UiColumn label="最近访问" width="150">
            <template #default="{ row }"><span class="ui-mono">{{ row.last_at }}</span></template>
          </UiColumn>
        </UiTable>

        <template #footer>
          <div class="ui-row ui-row--between">
            <span class="ui-hint">共 {{ fmtInt(traffic.ipTotal) }} 个 IP</span>
            <UiPagination
              v-model:current="traffic.page"
              v-model:page-size="traffic.size"
              :total="traffic.ipTotal"
              :show-size-changer="false"
              @change="loadTrafficIPs"
            />
          </div>
        </template>
      </UiPanel>
    </UiDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])
import { useRouter } from 'vue-router'
import api from '../api'
import { chartPalette, fmtBytes, ipISPText, ipLocText } from '../utils'
import { useAuth } from '../stores/auth'
import { toast, confirmBox } from '../ui/feedback'
import {
  ArrowDown,
  Delete,
  PlusOutlined,
  Reload,
  Search,
  Connection,
  Shield,
  StampFill,
  TrendFill,
  CircleCheckFilled,
  CloudServerOutlined,
  Aim,
  Avatar
} from '../ui/icons'

const router = useRouter()
const auth = useAuth()

// 类型显示：subtype 优先（Java/Node/...），否则按 type
const typeLabel = (row: any) => {
  const st = row.sub_type || ''
  if (st) return ({ java: 'Java', node: 'Node', go: 'Go', python: 'Python', dotnet: '.Net', other: '其他' } as any)[st] || st
  return ({ static: 'HTML', php: 'PHP', proxy: '反代' } as any)[row.type] || row.type
}

const nginx = ref<any>({})
const sites = ref<any[]>([])
// 筛选：seg = 主分类分段器；subFilter = 后端项目子类（选中时优先）
const seg = ref('all')
const subFilter = ref<any>('')
const typeFilter = computed(() => subFilter.value || seg.value)
watch(seg, () => { subFilter.value = '' })

// 分类归一：proxy → proxy；static → html；php → php；proxy+sub_type → java/node/go/python/dotnet/other
function siteCategory(row: any): string {
  if (row.type === 'proxy') return 'proxy'
  if (row.type === 'php') return 'php'
  if (row.type === 'static') return 'html'
  const st = row.sub_type || ''
  if (['java', 'node', 'go', 'python', 'dotnet'].includes(st)) return st
  return 'other'
}

const filteredSites = computed(() => {
  if (typeFilter.value === 'all') return sites.value
  return sites.value.filter((r: any) => siteCategory(r) === typeFilter.value)
})

// 分段器与后端子类选项（带计数）
const segOptions = computed(() => [
  { value: 'all', label: `全部 ${catCounts.value.all || 0}` },
  { value: 'html', label: `HTML ${catCounts.value.html || 0}` },
  { value: 'php', label: `PHP ${catCounts.value.php || 0}` },
  { value: 'proxy', label: `反代 ${catCounts.value.proxy || 0}` }
])
const backendTypes = [
  { id: 'java', name: 'Java' },
  { id: 'node', name: 'Node' },
  { id: 'go', name: 'Go' },
  { id: 'python', name: 'Python' },
  { id: 'dotnet', name: '.Net' },
  { id: 'other', name: '其他' }
]
const subTypeOptions = [
  { value: '', label: '无（纯反代）' },
  { value: 'java', label: 'Java 项目' },
  { value: 'node', label: 'Node 项目' },
  { value: 'go', label: 'Go 项目' },
  { value: 'python', label: 'Python 项目' },
  { value: 'dotnet', label: '.Net 项目' },
  { value: 'other', label: '其他项目' }
]
const siteTypeOptions = [
  { value: 'static', label: '静态站' },
  { value: 'php', label: 'PHP 站' },
  { value: 'proxy', label: '反向代理' }
]
const accessModeOptions = [
  { value: 'direct', label: '直接接入' },
  { value: 'cdn', label: 'CDN 加速（恒枢云）' },
  { value: 'none', label: '暂不解析' }
]
const originProtocolOptions = [
  { value: 'follow', label: '跟随源站' },
  { value: 'http', label: 'HTTP' },
  { value: 'https', label: 'HTTPS' }
]

const catCounts = computed(() => {
  const m: Record<string, number> = { all: sites.value.length }
  for (const r of sites.value) {
    const c = siteCategory(r)
    m[c] = (m[c] || 0) + 1
  }
  return m
})

const totalStats = computed(() => {
  const list = sites.value
  return {
    total: list.length,
    enabled: list.filter((r: any) => r.enabled && r.conf_exists !== false).length,
    https: list.filter((r: any) => !!r.ssl_cert).length
  }
})

const cdnTotal = computed(() =>
  Object.values(cdnMap.value).reduce((n, list) => n + (Array.isArray(list) ? list.length : 0), 0)
)

const certs = ref<any[]>([])
const dnsAccounts = ref<any[]>([])
const dnsProviders = ref<any[]>([])
const dnsProviderName = (id: string) => dnsProviders.value.find((p: any) => p.id === id)?.name || id

// ---- 域名接入（直接解析 / CDN 加速）：密钥在「系统设置 → 接入与扩展」手动配置 ----
const cdnStatus = ref<any>({})
const cdnMap = ref<Record<number, any[]>>({})
const cdnCfg = reactive({ package_id: null as any, origin_addr: '', origin_protocol: 'follow', force_https: true, dns_account_id: 0 as any })
const cdnApplying = ref(false)
const cdnRefreshing = ref(false)

// ---- SSL 证书自动申请（DNS-01 验证，复用「域名接入」所选 DNS 账户） ----
const AUTO_CERT = '__auto__'
const certEmail = ref(localStorage.getItem('wm_acme_email') || '')
const arCert = ref<{ ok: boolean; text: string } | null>(null)

// 站点域名中可签发证书的部分（泛域名保留，纯 IP 跳过——DNS-01 不支持 IP）
function certDomains(domains = form.domains): string[] {
  const out: string[] = []
  for (const d of (domains || '').toLowerCase().split(/[ ,;\n]+/)) {
    const t = d.trim()
    if (!t || !t.includes('.')) continue
    if (/^\d{1,3}(\.\d{1,3}){3}$/.test(t) || t.includes(':')) continue
    if (!out.includes(t)) out.push(t)
  }
  return out
}

const accessModeHint = computed(() => ({
  direct: '保存站点后将把绑定域名（不含泛域名）的 A 记录指向服务器公网 IP；已存在的 CNAME 会自动移除以避免冲突。',
  cdn: '流程：保存站点 → 开通 CDN 站点（回源本机、自动绑定站点证书）→ 将加速域名 CNAME 到 CDN 分配值（自动移除同名 A 记录）。',
  none: '不自动写解析；稍后可在站点行「CDN」弹窗应用配置，或手动到 DNS 服务商添加解析。'
} as any)[form.access_mode] || '')

// 已购套餐下拉：按基础套餐 ID（package_id，开通接口认它）去重，过滤已过期，取到期最晚的一条
// 注意：响应里 id 是用户实例 ID（19/24/28...），传给开通接口会 403「非您拥有」
const cdnPackages = computed(() => {
  const byPid = new Map<number, any>()
  for (const p of ((cdnStatus.value as any).packages || []) as any[]) {
    if (!p || p.package_id == null) continue
    if (p.expires_at && new Date(p.expires_at) <= new Date()) continue
    const prev = byPid.get(p.package_id)
    if (!prev || String(p.expires_at || '') > String(prev.expires_at || '')) byPid.set(p.package_id, p)
  }
  return Array.from(byPid.values())
})
function pkgLabel(p: any) {
  const remain = p.traffic_remain_gb == null ? '' : Number(p.traffic_remain_gb) < 0 ? '流量不限' : `剩 ${p.traffic_remain_gb}GB`
  const exp = p.expires_at ? `，至 ${String(p.expires_at).slice(0, 10)}` : ''
  return `${p.package_name}（${remain}${exp}）`
}

async function loadCdnStatus() {
  try { cdnStatus.value = (await api.get('/cdn/status')) as any } catch { cdnStatus.value = {} }
}

async function loadCdnMap() {
  try {
    const list = (await api.get('/cdn/bindings')) as any[]
    const m: Record<number, any[]> = {}
    for (const b of list || []) (m[b.site_id] = m[b.site_id] || []).push(b)
    cdnMap.value = m
  } catch { cdnMap.value = {} }
}

// 跳设置页配置密钥（关闭当前弹层，配置完回来重开即可）
function goCdnSetting() {
  dlg.value = false
  cdnDlg.value = false
  router.push('/setting?tab=access')
}

function cdnPayload(config = cdnCfg) {
  return {
    package_id: config.package_id || 0,
    origin_addr: config.origin_addr.trim(),
    origin_protocol: config.origin_protocol,
    force_https: config.force_https,
    dns_account_id: config.dns_account_id || 0
  }
}

// ---- 域名接入结果弹窗 ----
const ACTION_CN: Record<string, string> = { create: '新建', update: '已更新', skip: '无变更', delete: '已删除', failed: '失败' }
const arDlg = ref(false)
const arRows = ref<any[]>([])

// 逐域名结果表：direct=A 记录结果；cdn=CDN 开通 + CNAME 解析合并展示（只填充，弹窗由流程末尾统一打开）
function buildAccessRows(kind: 'direct' | 'cdn', r: any) {
  const rows: any[] = []
  if (kind === 'direct') {
    for (const it of (r || []) as any[]) {
      rows.push({
        domain: it.domain,
        dns: it.status === 'success' ? `A → ${it.value}（${ACTION_CN[it.action] || it.action}）` : `失败：${it.message || '未知错误'}`,
        cdn: '—', ok: it.status === 'success', msg: ''
      })
    }
  } else {
    const items = (r?.items || []) as any[]
    const dns = (r?.dns || []) as any[]
    for (const it of items) {
      // 清理冲突的 delete 记录排在前，展示时优先取真正的解析行
      const d = dns.find((x: any) => x.domain === it.domain && x.action !== 'delete') || dns.find((x: any) => x.domain === it.domain)
      const cdnTxt = it.action === 'failed' ? `开通失败：${it.error}` : it.action === 'created' ? `已开通 → ${it.cname}` : it.action === 'exists' ? '已开通（此前已建）' : '—'
      let dnsTxt = '未执行（未选 DNS 账户，需手动配置 CNAME）'
      if (d) dnsTxt = d.status === 'success' ? `CNAME → ${d.value}（${ACTION_CN[d.action] || d.action}）` : `失败：${d.message || '未知错误'}`
      rows.push({ domain: it.domain, dns: dnsTxt, cdn: cdnTxt, ok: it.action !== 'failed' && (!d || d.status === 'success'), msg: (it.warnings || []).join('；') })
    }
  }
  return rows
}
const loading = ref(false)
const dlg = ref(false)
const saving = ref(false)
const installing = ref(false)

const emptyForm = () => ({ id: 0, name: '', type: 'static', sub_type: '', domains: '', root: '', php_socket: '', upstream: '', extra: [] as any[], ssl_cert: '', force_https: false, dns_account_id: 0 as any, access_mode: 'direct' })
const form = reactive(emptyForm())
let editorSequence = 0
function beginEditor() {
  editorSequence++
  saving.value = false
  arDlg.value = false
  arRows.value = []
  arCert.value = null
}
onBeforeUnmount(() => { editorSequence++ })

// 网站根目录：统一锚定 /www/wwwroot，按站点标识自动填充；用户手动改过即不再覆盖
const ROOT_BASE = '/www/wwwroot'
const rootAuto = ref('')
const rootTouched = ref(false)
watch(() => [form.name, form.type], ([n, t]: any) => {
  if (form.id || rootTouched.value) return
  if ((t === 'static' || t === 'php') && n) {
    form.root = `${ROOT_BASE}/${n}`
    rootAuto.value = form.root
  }
})
watch(() => form.root, (v) => {
  rootTouched.value = v !== rootAuto.value
})
const certBase = ref('')
const dlgTitle = computed(() => {
  const base = form.id ? '编辑站点' : '创建站点'
  const cate = form.type === 'proxy' && form.sub_type ? (CATE_NAME[form.sub_type] || form.sub_type) : ''
  return cate ? base + ' · ' + cate : base
})

// PHP 版本下拉：读取面板（运行时模块）已安装的 PHP，选中即得到对应 FPM socket
const PHP_CUSTOM = '__custom__'
const phpRt = ref<any[]>([])
const phpChoice = ref<any>('')

// 由 FPM systemd 单元名推导 socket：Debian/Ubuntu php8.2-fpm → /run/php/php8.2-fpm.sock；RHEL/Remi php-fpm → /run/php-fpm/www.sock
function phpSocketOf(inst: any) {
  if (inst.binary === 'php-fpm') return '/run/php-fpm/www.sock'
  if (inst.binary) return `/run/php/${inst.binary}.sock`
  return `/run/php/php${inst.version}-fpm.sock`
}

const phpOptions = computed(() => {
  const list = phpRt.value.map((inst) => ({ value: phpSocketOf(inst), version: String(inst.version || '') }))
  list.sort((a, b) => {
    const pa = a.version.split('.').map(Number)
    const pb = b.version.split('.').map(Number)
    for (let i = 0; i < 2; i++) {
      const d = (pb[i] || 0) - (pa[i] || 0)
      if (d) return d
    }
    return 0
  })
  return list
})

watch(phpChoice, (v) => {
  if (v !== PHP_CUSTOM) form.php_socket = v || ''
})

// UiSelect 清空时给 undefined：这里统一归一化回后端认的空值
const sslCert = computed<any>({
  get: () => form.ssl_cert || '',
  set: (v) => { form.ssl_cert = v || '' }
})
const dnsAccountId = computed<any>({
  get: () => (form.dns_account_id ? form.dns_account_id : undefined),
  set: (v) => { form.dns_account_id = v || 0 }
})
const cdnPackageId = computed<any>({
  get: () => (cdnCfg.package_id == null ? undefined : cdnCfg.package_id),
  set: (v) => { cdnCfg.package_id = v == null ? null : v }
})
const cdnDnsAccountId = computed<any>({
  get: () => (cdnCfg.dns_account_id ? cdnCfg.dns_account_id : undefined),
  set: (v) => { cdnCfg.dns_account_id = v || 0 }
})

async function load() {
  loading.value = true
  try {
    nginx.value = await api.get('/sites/nginx/status')
    // /api/sites 返回 {conf_exists, site} 包装（站点+vhost 状态）；扁平化为站点对象并合并 conf_exists，
    // 供行渲染（row.name/domains）与启停开关（row.conf_exists）直接取用，兼容旧扁平形态
    const raw = (await api.get('/sites')) as any
    sites.value = (raw || []).map((x: any) => (x && x.site) ? { ...x.site, conf_exists: x.conf_exists } : x)
    try {
      certs.value = (await api.get('/certs')) as any
    } catch {
      certs.value = []
    }
    try {
      const rts = (await api.get('/runtimes')) as any
      phpRt.value = rts.find((r: any) => r.key === 'php')?.installed || []
    } catch {
      phpRt.value = []
    }
    try {
      dnsAccounts.value = (await api.get('/dns/accounts')) as any
    } catch {
      dnsAccounts.value = []
    }
    try {
      dnsProviders.value = (await api.get('/dns/providers')) as any
    } catch {
      dnsProviders.value = []
    }
    loadCdnMap()
    loadCdnStatus()
  } finally {
    loading.value = false
  }
}

const CATE_NAME: Record<string, string> = { html: 'HTML项目', php: 'PHP项目', proxy: '反向代理', java: 'Java项目', node: 'Node项目', go: 'Go项目', python: 'Python项目', dotnet: '.Net项目', other: '其他项目' }

function openCreate(cate?: string) {
  beginEditor()
  Object.assign(form, emptyForm())
  form.extra = []
  rootTouched.value = false
  rootAuto.value = ''
  Object.assign(cdnCfg, { package_id: null, origin_addr: '', origin_protocol: 'follow', force_https: true, dns_account_id: 0 })
  form.access_mode = dnsAccounts.value.length ? 'direct' : 'none'
  loadCdnStatus()
  if (cate && cate !== 'all') {
    if (cate === 'html') form.type = 'static'
    else if (cate === 'php') form.type = 'php'
    else if (cate === 'proxy') { form.type = 'proxy'; form.sub_type = '' }
    else { form.type = 'proxy'; form.sub_type = cate }
  }
  phpChoice.value = phpOptions.value[0]?.value || ''
  form.php_socket = phpChoice.value
  dlg.value = true
}

function openEdit(row: any) {
  beginEditor()
  const s = row
  rootTouched.value = true // 编辑模式不自动覆盖已有根目录
  rootAuto.value = ''
  let extra: any[] = []
  try {
    extra = s.locations ? JSON.parse(s.locations) : []
  } catch {
    extra = []
  }
  Object.assign(form, emptyForm(), {
    id: s.id, name: s.name, type: s.type, sub_type: s.sub_type || '', domains: s.domains, root: s.root,
    php_socket: s.php_socket, upstream: s.upstream,
    ssl_cert: s.ssl_cert ? s.ssl_cert.replace(/.*certs-managed\//, '').replace(/\/fullchain\.pem$/, '') : '',
    force_https: s.force_https, extra, dns_account_id: s.dns_account_id || 0,
    // 接入方式回填：已有 CDN 绑定 → cdn；记过 DNS 账户 → direct；否则 none
    access_mode: s.access_mode || ((cdnMap.value[s.id] || []).length ? 'cdn' : (s.dns_account_id ? 'direct' : 'none'))
  })
  const known = phpOptions.value.find((p) => p.value === form.php_socket)
  phpChoice.value = known ? known.value : form.php_socket ? PHP_CUSTOM : ''
  dlg.value = true
}

function payload() {
  const locations = form.extra.filter((l) => l.prefix && l.target)
  // 自动申请选项先以 HTTP 站点落库，签发成功后再回填证书路径
  const certDomain = form.ssl_cert === AUTO_CERT ? '' : form.ssl_cert
  const certPath = certDomain ? `/opt/hanyuxin/data/certs-managed/${certDomain}/fullchain.pem` : ''
  const keyPath = certDomain ? `/opt/hanyuxin/data/certs-managed/${certDomain}/privkey.pem` : ''
  return {
    name: form.name, type: form.type, sub_type: form.type === 'proxy' ? form.sub_type : '', domains: form.domains, root: form.root,
    php_socket: form.php_socket, upstream: form.upstream,
    locations: JSON.stringify(locations),
    ssl_cert: certPath, ssl_key: keyPath, force_https: form.force_https,
    // 解析由「域名接入」流程在建站完成后同步执行（后端见 access_mode 兼容守卫）
    dns_account_id: form.access_mode === 'none' ? 0 : (form.dns_account_id || 0),
    access_mode: form.access_mode
  }
}

async function save() {
  if (saving.value) return
  // 第一个 await 前冻结整个工作流；签发期间允许打开别的站点，但不再读取共享表单。
  const sequence = editorSequence
  const current = () => sequence === editorSequence
  const snapshot = {
    id: form.id, body: payload(), autoCert: form.ssl_cert === AUTO_CERT,
    domains: certDomains(), email: certEmail.value.trim(), dnsAccountId: form.dns_account_id,
    cdn: cdnPayload({ ...cdnCfg, dns_account_id: form.dns_account_id || 0 }),
    hasCdn: !!(cdnMap.value[form.id] || []).length
  }
  const mode = snapshot.body.access_mode
  if (mode === 'direct' && !snapshot.dnsAccountId) {
    toast.warning('直接接入需要选择 DNS 账户，或改选其他接入方式')
    return
  }
  if (snapshot.autoCert && !snapshot.dnsAccountId) {
    toast.warning('自动申请证书需要 DNS 账户（DNS-01 验证）：请在「域名接入」处选择')
    return
  }
  if (mode === 'cdn' && !cdnStatus.value.valid) {
    toast.warning('CDN API 密钥未配置或已失效：请到「系统设置 → 接入与扩展」配置后再选择 CDN 加速')
    return
  }
  saving.value = true
  arCert.value = null
  arRows.value = []
  let accessRows: any[] = []
  let certResult: { ok: boolean; text: string } | null = null
  const warn = (message: string) => { if (current()) toast.warning(message) }
  try {
    let siteId = snapshot.id
    if (siteId) await api.put(`/sites/${siteId}`, snapshot.body)
    else siteId = ((await api.post('/sites', snapshot.body)) as any).id
    if (current()) {
      dlg.value = false
      toast.success('已保存并重载 Nginx')
      load()
    }
    // 保存 → 域名接入 → DNS-01 签发 → 绑定，始终使用同一站点的快照。
    if (mode === 'direct') {
      try {
        const r: any = await api.post('/dns/resolve-site', { site_id: siteId, dns_account_id: snapshot.dnsAccountId })
        accessRows = buildAccessRows('direct', r)
      } catch (e: any) {
        warn(`站点已保存，但解析执行失败：${e?.message || e}。可在站点行「CDN」弹窗或「域名解析」页重试`)
      }
    } else if (mode === 'cdn') {
      try {
        const r: any = await api.post(`/cdn/sites/${siteId}`, snapshot.cdn)
        accessRows = buildAccessRows('cdn', r)
      } catch (e: any) {
        warn(`站点已保存，但 CDN 接入失败：${e?.message || e}。可在站点行「CDN」弹窗重试`)
      }
    }
    if (snapshot.autoCert) {
      const cdoms = snapshot.domains
      if (!cdoms.length) {
        certResult = { ok: false, text: '证书自动签发跳过：站点没有可签发的域名（纯 IP 不支持 DNS 验证）' }
      } else {
        let issued: any = null
        try {
          issued = await api.post('/certs/issue-account', {
            domains: cdoms, email: snapshot.email, dns_account_id: snapshot.dnsAccountId
          }, { timeout: 360000 })
          if (current() && snapshot.email) localStorage.setItem('wm_acme_email', snapshot.email)
        } catch (e: any) {
          certResult = { ok: false, text: `证书自动签发失败：${e?.message || e}。站点仍可 HTTP 访问；可在「SSL 证书」页重试签发后到站点编辑绑定` }
        }
        if (issued?.dir) {
          try {
            const p2 = { ...snapshot.body, ssl_cert: (issued.dir as string) + '/fullchain.pem', ssl_key: (issued.dir as string) + '/privkey.pem' }
            await api.put(`/sites/${siteId}`, p2)
            certResult = { ok: true, text: `已为 ${cdoms.join('、')} 自动签发 Let's Encrypt 证书（DNS 验证 · 自动续期）并绑定站点` }
          } catch (e: any) {
            certResult = { ok: false, text: `证书已签发成功，但绑定站点失败：${e?.message || e}。证书已存于「SSL 证书」页，到站点编辑的 SSL 证书下拉选择后保存即可` }
          }
        }
      }
    }
    const certInUse = snapshot.autoCert ? !!certResult?.ok : !!snapshot.body.ssl_cert
    if (certInUse && (mode === 'cdn' || snapshot.hasCdn)) {
      try {
        const pr: any = await api.post(`/cdn/sites/${siteId}/push-cert`, {}, { timeout: 180000 })
        const fails = ((pr?.items || []) as any[]).filter((x: any) => x.ok === false)
        if (fails.length) {
          const msg = `CDN 边缘证书推送失败 ${fails.length} 个（${fails.map((x: any) => x.domain).join('、')}），可在站点行「CDN」弹窗重试`
          if (certResult) certResult.text += '；' + msg
          else warn(msg)
        }
      } catch (e: any) {
        const msg = `CDN 边缘证书推送失败：${e?.message || e}（可在站点行「CDN」弹窗重试）`
        if (certResult) certResult.text += '；' + msg
        else warn(msg)
      }
    }
    if (current()) {
      arRows.value = accessRows
      arCert.value = certResult
      if (accessRows.length || certResult) arDlg.value = true
      loadCdnMap()
    }
  } finally {
    if (current()) saving.value = false
  }
}

async function toggle(row: any) {
  await api.post(`/sites/${row.id}/toggle`)
  load()
}

async function del(row: any) {
  const root = String(row.root || '').replace(/\/+$/, '')
  const filesInBase = (row.type === 'static' || row.type === 'php') && root.startsWith('/www/wwwroot/') && root.length > '/www/wwwroot/'.length
  const msg = filesInBase
    ? `确认删除站点「${row.name}」？（将删除网站文件 ${root}、移除 Nginx 配置，并自动清理 DNS 解析记录与恒枢云 CDN 站点，不可恢复）`
    : `确认删除站点「${row.name}」？（移除 Nginx 配置，自动清理 DNS 解析记录与恒枢云 CDN 站点；根目录不在 /www/wwwroot 下，网站文件保持不动）`
  try {
    await confirmBox({ title: '删除站点', content: msg, okText: '删除', cancelText: '取消', danger: true })
  } catch {
    return
  }
  const r: any = await api.delete(`/sites/${row.id}`, { params: filesInBase ? { files: 1 } : {} })
  const warns: string[] = []
  if (r?.warn) warns.push(r.warn)
  if (r?.cdn_errors?.length) warns.push('恒枢云 CDN 清理：' + (r.cdn_errors as string[]).join('；'))
  if (warns.length) toast.warning(warns.join('；'))
  load()
  loadCdnMap()
}

const logDlg = ref(false)
const logSite = ref('')
const logType = ref('access')
const logContent = ref('')

async function viewLog(row: any, type: string) {
  // 先开弹窗占位再拉内容（后端已改为原生读文件尾，秒回）
  logSite.value = row.name
  logType.value = type
  logContent.value = '加载中…'
  logDlg.value = true
  try {
    const d: any = await api.get(`/sites/${row.id}/log`, { params: { type, lines: 300 } })
    logContent.value = d.content
  } catch {
    logDlg.value = false
  }
}

// 根目录跳转文件管理
function openRoot(row: any) {
  router.push('/files?path=' + encodeURIComponent(String(row.root || '')))
}

// Nginx 下拉菜单分发
function onNginxMenu(key: string) {
  if (key === 'configs') openConfigs()
  else if (key === 'import') importScan()
  else nginxDo(key)
}

const acting = ref('')
const nginxLabel = computed(() => {
  if (!nginx.value.installed) return 'Nginx 未安装'
  return nginx.value.running ? 'Nginx 运行中' : 'Nginx 已停止'
})
const nginxTone = computed<'ok' | 'warn' | 'danger'>(() =>
  nginx.value.installed ? (nginx.value.running ? 'ok' : 'warn') : 'danger'
)

async function nginxDo(action: string) {
  if (action === 'stop') {
    try {
      await confirmBox({
        title: '停止确认',
        content: '停止 Nginx 后所有网站将无法访问，继续？',
        okText: '停止',
        cancelText: '取消',
        danger: true
      })
    } catch { return }
  }
  acting.value = action
  try {
    await api.post('/sites/nginx/action', { action }, { timeout: 120000 })
    toast.success(action === 'start' ? '已启动' : action === 'stop' ? '已停止' : action === 'restart' ? '已重启' : '已重载')
    load()
  } finally {
    acting.value = ''
  }
}

// ---- 配置文件管理 ----
const confDlg = ref(false)
const confList = ref<any[]>([])
const confEditDlg = ref(false)
const confEditFile = ref<any>({})
const confContent = ref('')
const confSaving = ref(false)

async function openConfigs() {
  confDlg.value = true
  await loadConfigs()
}

async function loadConfigs() {
  try {
    confList.value = (await api.get('/sites/nginx/configs')) as any
  } catch {
    confList.value = []
  }
}

async function editConf(row: any) {
  const d: any = await api.get('/sites/nginx/config', { params: { file: row.file, dir: row.dir } })
  confEditFile.value = row
  confContent.value = d.content
  confEditDlg.value = true
}

async function saveConf() {
  confSaving.value = true
  try {
    const r: any = await api.post('/sites/nginx/config/save', {
      file: confEditFile.value.file, dir: confEditFile.value.dir,
      content: confContent.value, reload: true
    }, { timeout: 120000 })
    toast.success('已保存并重载')
    confEditDlg.value = false
    loadConfigs()
  } finally {
    confSaving.value = false
  }
}

// ---- 同步系统站点 ----
const importing = ref(false)

async function importScan() {
  try {
    await confirmBox({
      title: '同步系统站点',
      content: '扫描系统 Nginx 配置目录（conf.d / sites-enabled），把已有站点导入面板管理（面板自建配置跳过）。继续？',
      okText: '继续',
      cancelText: '取消'
    })
  } catch { return }
  importing.value = true
  try {
    const r: any = await api.post('/sites/import', {}, { timeout: 120000 })
    toast.success(`导入 ${r?.imported ?? 0} 个站点，已存在 ${r?.exists ?? 0} 个`)
    load()
  } finally {
    importing.value = false
  }
}

async function installNginx() {
  installing.value = true
  try {
    await api.post('/sites/nginx/install', {}, { timeout: 600000 })
    toast.success('安装完成')
    load()
  } finally {
    installing.value = false
  }
}

// 选择证书时展示提示基础路径（自动申请选项无固定路径）
watch(
  () => form.ssl_cert,
  (v) => {
    certBase.value = v && v !== AUTO_CERT ? `opt/hanyuxin/data/certs-managed/${v}` : ''
  }
)

onMounted(load)

// ---- CDN 加速管理（恒枢云） ----
const cdnDlg = ref(false)
const cdnSite = ref<any>(null)
const cdnBindings = ref<any[]>([])
const cdnSyncAccount = ref<any>(undefined)

function openCdn(row: any) {
  cdnSite.value = row
  cdnDlg.value = true
  cdnSyncAccount.value = undefined
  loadSiteCdnBindings()
  if (!cdnStatus.value.configured || !cdnStatus.value.valid) loadCdnStatus()
}

async function loadSiteCdnBindings() {
  const sid = cdnSite.value?.id
  if (!sid) return
  try { cdnBindings.value = (await api.get(`/cdn/sites/${sid}`)) as any[] } catch { cdnBindings.value = [] }
}

async function applyCdnCfg() {
  if (!cdnSite.value?.id) return
  cdnApplying.value = true
  try {
    const r: any = await api.post(`/cdn/sites/${cdnSite.value.id}`, cdnPayload())
    arRows.value = buildAccessRows('cdn', r)
    arDlg.value = true
    loadSiteCdnBindings()
    loadCdnMap()
  } finally { cdnApplying.value = false }
}

async function syncCname() {
  if (!cdnSyncAccount.value) { toast.warning('请先选择 DNS 账户'); return }
  const r: any = await api.post(`/cdn/sites/${cdnSite.value.id}/cname`, { dns_account_id: cdnSyncAccount.value })
  const failed = r?.failed || 0
  if (failed) {
    toast.warning(`已同步 ${r?.synced ?? 0} 个域名，其中失败 ${failed} 个（明细见「域名解析 → 解析日志」）`)
  } else {
    toast.success(`已同步 ${r?.synced ?? 0} 个域名的 CNAME 解析`)
  }
}

async function refreshCdnCache() {
  cdnRefreshing.value = true
  try {
    const r: any = await api.post(`/cdn/sites/${cdnSite.value.id}/refresh`, {})
    toast.success(`已提交 ${r?.count ?? 0} 条 URL 刷新请求`)
  } finally { cdnRefreshing.value = false }
}

async function destroyCdn() {
  try {
    await confirmBox({
      title: '删除 CDN 站点',
      content: '将删除恒枢云侧的 CDN 站点并清除绑定记录（不可撤销）。删除后请自行把域名解析改回 A 记录指向服务器 IP，否则域名无法访问。',
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch { return }
  const r: any = await api.delete(`/cdn/sites/${cdnSite.value.id}`)
  if (r?.errors?.length) toast.warning('部分删除失败：' + r.errors.join('；'))
  else toast.success('已删除 CDN 站点')
  loadSiteCdnBindings()
  loadCdnMap()
}

// ---- 站点数据备份 ----
const bakDlg = ref(false)
const bakSite = ref<any>(null)
const siteBackups = ref<any[]>([])
const bakLoading = ref(false)
const bakCreating = ref(false)
const uploadBakFile = ref<File | null>(null)

// UiUpload 手动模式：拦截文件，不走自动上传
function pickBakFile(f: File) {
  uploadBakFile.value = f
  return false
}

function fmtSize(n: number) {
  if (n < 1024) return n + ' B'
  if (n < 1048576) return (n / 1024).toFixed(1) + ' KB'
  return (n / 1048576).toFixed(1) + ' MB'
}

function openSiteBackup(row: any) {
  bakSite.value = row
  bakDlg.value = true
  loadSiteBackups()
}

async function loadSiteBackups() {
  bakLoading.value = true
  try {
    siteBackups.value = (await api.get('/sites/backups')) as any
  } catch {
    siteBackups.value = []
  } finally {
    bakLoading.value = false
  }
}

async function createSiteBackup() {
  if (!bakSite.value?.id) return
  bakCreating.value = true
  try {
    const r: any = await api.post('/sites/' + bakSite.value.id + '/backup', {}, { timeout: 1800000 })
    toast.success('备份完成：' + (r?.file || ''))
    loadSiteBackups()
  } finally {
    bakCreating.value = false
  }
}

function downloadSiteBackup(row: any) {
  window.open('/api/sites/backups/download?file=' + encodeURIComponent(row.file))
}

async function restoreSiteBackup(row: any) {
  try {
    await confirmBox({
      title: '恢复确认',
      content: '将用备份「' + row.file + '」覆盖站点数据并自动留存当前数据，继续？',
      okText: '恢复',
      cancelText: '取消',
      danger: true
    })
  } catch { return }
  const fd = new FormData()
  fd.append('id', String(bakSite.value.id))
  fd.append('file', row.file)
  const r: any = await api.post('/sites/backups/restore', fd, { timeout: 1800000, headers: { 'Content-Type': 'multipart/form-data' } })
  toast.success(r?.message || '恢复完成')
  loadSiteBackups()
}

async function deleteSiteBackup(row: any) {
  try {
    await confirmBox({
      title: '删除',
      content: '删除备份「' + row.file + '」？',
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch { return }
  await api.delete('/sites/backups', { params: { file: row.file } })
  loadSiteBackups()
}

async function uploadRestore() {
  if (!uploadBakFile.value || !bakSite.value?.id) return
  try {
    await confirmBox({
      title: '上传恢复',
      content: '上传的备份将覆盖站点数据并自动留存当前数据，继续？',
      okText: '恢复',
      cancelText: '取消',
      danger: true
    })
  } catch { return }
  const fd = new FormData()
  fd.append('id', String(bakSite.value.id))
  fd.append('file', uploadBakFile.value)
  const r: any = await api.post('/sites/backups/restore', fd, { timeout: 1800000, headers: { 'Content-Type': 'multipart/form-data' } })
  toast.success(r?.message || '恢复完成')
  uploadBakFile.value = null
  loadSiteBackups()
}

// ---- 站点访问流量（跟随站点：单站点视图）----
const trafficDlg = ref(false)
const traffic = reactive({
  site: '',
  days: 14,
  enabled: true,
  last_scan: '',
  today: { pv: 0, uv: 0, bytes: 0 } as any,
  total: { pv: 0, bytes: 0, ips: 0 } as any,
  ipItems: [] as any[],
  ipTotal: 0,
  page: 1,
  size: 10,
  sort: 'hits',
  q: '',
  refreshing: false
})
const trafficChartEl = ref<HTMLElement>()
let trafficChart: echarts.ECharts | null = null

function fmtInt(n?: number | null): string {
  if (n == null || isNaN(n)) return '-'
  return Number(n).toLocaleString('en-US')
}

function trafficFade(hex: string, alpha: number): string {
  const m = (hex || '').replace('#', '')
  if (m.length !== 6) return hex
  const n = parseInt(m, 16)
  return `rgba(${(n >> 16) & 255}, ${(n >> 8) & 255}, ${n & 255}, ${alpha})`
}

function openTraffic(row: any) {
  traffic.site = row.name
  traffic.q = ''
  traffic.page = 1
  trafficDlg.value = true
  loadTrafficSummary()
  loadTrafficIPs()
}

async function loadTrafficSummary() {
  try {
    const d: any = await api.get('/traffic/summary', { params: { site: traffic.site, days: traffic.days } })
    traffic.enabled = !!d.enabled
    traffic.last_scan = d.last_scan || ''
    traffic.today = d.today || { pv: 0, uv: 0, bytes: 0 }
    traffic.total = d.total || { pv: 0, bytes: 0, ips: 0 }
    await nextTick()
    renderTrafficChart(d.days || [], d.series || [])
  } catch { /* 静默 */ }
}

async function loadTrafficIPs() {
  try {
    const d: any = await api.get('/traffic/ips', {
      params: { site: traffic.site, page: traffic.page, size: traffic.size, sort: traffic.sort, q: traffic.q }
    })
    traffic.ipItems = d.items || []
    traffic.ipTotal = d.total || 0
  } catch { /* 静默 */ }
}

function refreshTraffic() {
  traffic.page = 1
  loadTrafficSummary()
  loadTrafficIPs()
}

async function runRefresh() {
  traffic.refreshing = true
  try {
    await api.post('/traffic/refresh', {})
    await loadTrafficSummary()
    await loadTrafficIPs()
  } finally {
    traffic.refreshing = false
  }
}

async function toggleTraffic(v: any) {
  try {
    await api.post('/traffic/enabled', { enabled: !!v })
    traffic.enabled = !!v
    toast.success(v ? '流量统计已开启' : '流量统计已停用')
  } catch { /* api 层已弹窗 */ }
}

function renderTrafficChart(days: string[], series: any[]) {
  if (!trafficChartEl.value) return
  const p = chartPalette()
  if (!trafficChart) trafficChart = echarts.init(trafficChartEl.value)
  const area = (color: string, alpha: number) => new echarts.graphic.LinearGradient(0, 0, 0, 1, [
    { offset: 0, color: trafficFade(color, alpha) },
    { offset: 1, color: trafficFade(color, 0.01) }
  ])
  trafficChart.setOption({
    tooltip: { trigger: 'axis' as const },
    legend: { data: ['请求 PV', '访客 UV'], textStyle: { color: p.muted, fontSize: 11 } },
    grid: { left: 44, right: 48, top: 32, bottom: 24 },
    xAxis: {
      type: 'category' as const, data: days,
      axisTick: { show: false },
      axisLine: { lineStyle: { color: p.line } },
      axisLabel: { color: p.muted, fontSize: 10 }
    },
    yAxis: [
      { type: 'value' as const, axisLabel: { color: p.muted, fontSize: 10 }, splitLine: { lineStyle: { color: p.line, type: 'dashed' as const } } },
      { type: 'value' as const, axisLabel: { color: p.muted, fontSize: 10, formatter: (v: number) => fmtBytes(v) }, splitLine: { show: false } }
    ],
    series: [
      {
        name: '请求 PV', type: 'line', smooth: true,
        lineStyle: { width: 2.2, color: p.accent }, itemStyle: { color: p.accent },
        areaStyle: { color: area(p.accent, 0.22) },
        data: series.map((s: any) => s.pv)
      },
      {
        name: '访客 UV', type: 'line', smooth: true, yAxisIndex: 1,
        lineStyle: { width: 2.2, color: p.success }, itemStyle: { color: p.success },
        areaStyle: { color: area(p.success, 0.16) },
        data: series.map((s: any) => s.uv)
      }
    ]
  } as any, true)
  // 抽屉有展开动画：初始化时容器宽度未定，动画结束后校准一次尺寸
  setTimeout(() => trafficChart?.resize(), 320)
}

function onTrafficResize() { trafficChart?.resize() }

onMounted(() => window.addEventListener('resize', onTrafficResize))
onBeforeUnmount(() => {
  window.removeEventListener('resize', onTrafficResize)
  trafficChart?.dispose()
  trafficChart = null
})
</script>

<style scoped>
/* 列表工具条：分段器 + 后端子类 + 结果计数 */
.site-toolbar {
  display: flex;
  align-items: center;
  gap: var(--ui-s2);
  flex-wrap: wrap;
  padding: 10px var(--ui-s4);
  border-bottom: 1px solid var(--ui-line);
}
.site-toolbar__sub { width: 176px; }

/* 行内操作：紧凑、不换行 */
.site-actions {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 2px;
  flex-wrap: nowrap;
}

/* 根目录跳转 */
.site-root { font-size: var(--ui-fs-12); line-height: 1.5; }
.site-root .ui-link { font-family: var(--ui-mono); word-break: break-all; }

/* 表单分组：发丝线 + 标题，不套卡片 */
.form-sec { display: flex; flex-direction: column; gap: var(--ui-s3); min-width: 0; }
.form-sec + .form-sec { padding-top: var(--ui-s4); border-top: 1px solid var(--ui-line); }
.form-sec__title { font-size: var(--ui-fs-13); font-weight: 600; color: var(--ui-ink); }

/* 附加路径规则 */
.loc-row {
  display: grid;
  grid-template-columns: 160px minmax(0, 1fr) auto;
  gap: var(--ui-s2);
  align-items: center;
}

/* 备份上传 */
.bak-upload { display: flex; align-items: center; gap: var(--ui-s2); flex-wrap: wrap; }
.bak-upload__name { max-width: 260px; }

/* CDN 弹窗内的同步账户选择 */
.cdn-sync-account { width: 200px; }

/* 流量抽屉 */
.traffic-days { width: 110px; }
.traffic-sort { width: 130px; }
.ip-search { width: 220px; }
.ip-loc { font-size: var(--ui-fs-12); line-height: 1.4; }
.traffic-chart { height: 260px; }

/* Nginx 配置编辑器：等宽、紧凑 */
.conf-editor :deep(.ui-textarea) {
  font-family: var(--ui-mono);
  font-size: var(--ui-fs-12);
  line-height: 1.6;
}
</style>
