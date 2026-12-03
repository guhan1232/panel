<template>
  <div class="wm-page">
    <WmSectionCard title="站点列表" description="Nginx 配置在写入前执行 nginx -t 校验，失败自动回滚" flush>
      <template #actions>
        <WmStatusPill :label="nginxLabel" :tone="nginx.installed ? (nginx.running ? 'success' : 'warning') : 'danger'" :pulse="nginx.running" />
        <span v-if="nginx.installed && nginx.version" class="wm-mono wm-text-muted">{{ nginx.version }}</span>
        <span class="wm-text-muted wm-row-stats">{{ totalStats.total }} 站点 · {{ totalStats.enabled }} 启用 · {{ totalStats.https }} HTTPS</span>
      </template>

      <WmToolbar>
        <a-segmented v-model:value="seg" :options="segOptions" size="small" />
        <a-select v-model:value="subFilter" class="sub-filter" size="small" allow-clear placeholder="后端项目类型">
          <a-select-option v-for="t in backendTypes" :key="t.id" :value="t.id">{{ t.name }}项目（{{ catCounts[t.id] || 0 }}）</a-select-option>
        </a-select>
        <template #end>
          <a-button v-if="!nginx.installed" size="small" type="primary" :loading="installing" @click="installNginx">安装 Nginx</a-button>
          <template v-else>
            <a-button size="small" :loading="acting === 'reload'" @click="nginxDo('reload')">重载</a-button>
            <a-dropdown>
              <a-button size="small">Nginx<span class="wm-icon wm-dd-icon"><ArrowDown /></span></a-button>
              <template #overlay>
                <a-menu @click="onNginxMenu">
                  <a-menu-item v-if="!nginx.running" key="start">启动 Nginx</a-menu-item>
                  <a-menu-item v-if="nginx.running" key="restart">重启 Nginx</a-menu-item>
                  <a-menu-item v-if="nginx.running" key="stop">停止 Nginx</a-menu-item>
                  <a-menu-divider />
                  <a-menu-item key="configs">配置文件</a-menu-item>
                  <a-menu-item key="import">同步系统站点</a-menu-item>
                </a-menu>
              </template>
            </a-dropdown>
          </template>
          <a-button type="primary" size="small" @click="openCreate()">创建站点</a-button>
          <a-button size="small" @click="load">刷新</a-button>
        </template>
      </WmToolbar>

      <WmTable :data="filteredSites" v-loading="loading" empty-title="该分类下还没有站点" empty-description="点击「创建站点」，按类型创建；HTML/PHP 为文件站，其余分类为反向代理到本机后端。">
        <template #empty>
          <WmEmptyState compact :title="typeFilter === 'all' ? '还没有站点' : CATE_NAME[typeFilter] + '分类下还没有站点'" :description="typeFilter === 'html' || typeFilter === 'php' || typeFilter === 'all' ? '创建后 Nginx 自动生成配置；HTML/PHP 为文件站。' : '创建后反向代理到本机端口，请先在「进程管理」启动对应后端服务。'">
            <template #action>
              <a-button type="primary" @click="openCreate(typeFilter === 'all' ? undefined : typeFilter)">
                {{ typeFilter === 'all' ? '创建站点' : '创建' + CATE_NAME[typeFilter] }}
              </a-button>
            </template>
          </WmEmptyState>
        </template>
        <WmColumn label="站点" min-width="150"><template #default="{ row }"><b>{{ row.name }}</b></template></WmColumn>
        <WmColumn label="类型" width="110">
          <template #default="{ row }"><WmStatusPill :label="typeLabel(row)" tone="neutral" :dot="false" outline /></template>
        </WmColumn>
        <WmColumn label="域名" min-width="210">
          <template #default="{ row }">
            <span class="wm-mono">{{ row.domains }}</span>
            <div v-if="row.root" class="wm-row-stats">
              <a class="root-link" title="在文件管理中打开" @click="openRoot(row)">{{ row.root }}</a>
            </div>
          </template>
        </WmColumn>
        <WmColumn label="SSL" width="90">
          <template #default="{ row }">
            <WmStatusPill v-if="row.ssl_cert" label="HTTPS" tone="success" :dot="false" />
            <span v-else class="wm-text-muted">—</span>
          </template>
        </WmColumn>
        <WmColumn label="CDN" width="80">
          <template #default="{ row }">
            <WmStatusPill v-if="(cdnMap[row.id] || []).length" :label="`CDN×${(cdnMap[row.id] as any[]).length}`" tone="success" :dot="false" />
            <span v-else class="wm-text-muted">—</span>
          </template>
        </WmColumn>
        <WmColumn label="启用" width="80">
          <template #default="{ row }"><a-switch :checked="row.enabled && row.conf_exists" @change="toggle(row)" /></template>
        </WmColumn>
        <WmColumn label="操作" width="310" fixed="right">
          <template #default="{ row }">
            <a-button type="link" size="small" @click="openEdit(row)">编辑</a-button>
            <a-button type="link" size="small" @click="openTraffic(row)">流量</a-button>
            <a-dropdown>
              <a-button type="link" size="small">日志<span class="wm-icon wm-dd-icon"><ArrowDown /></span></a-button>
              <template #overlay>
                <a-menu>
                  <a-menu-item key="access" @click="viewLog(row, 'access')">访问日志</a-menu-item>
                  <a-menu-item key="error" @click="viewLog(row, 'error')">错误日志</a-menu-item>
                </a-menu>
              </template>
            </a-dropdown>
            <a-button type="link" size="small" @click="openSiteBackup(row)">备份</a-button>
            <a-button type="link" size="small" @click="openCdn(row)">CDN</a-button>
            <a-button type="link" size="small" danger @click="del(row)">删除</a-button>
          </template>
        </WmColumn>
      </WmTable>
    </WmSectionCard>

    <a-drawer v-model:open="dlg" :title="dlgTitle" :width="680">
      <a-form layout="vertical" class="site-form">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">基本信息</div>
          <a-form-item label="站点标识"><a-input v-model:value="form.name" placeholder="小写字母数字点短横线，如 myblog" :disabled="!!form.id" /></a-form-item>
          <a-form-item label="域名" style="margin-bottom: 0"><a-input v-model:value="form.domains" placeholder="example.com www.example.com（空格分隔多个）" /></a-form-item>
        </div>
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">类型与目标</div>
          <a-form-item label="站点类型">
            <a-radio-group v-model:value="form.type" option-type="button" button-style="solid">
              <a-radio-button value="static">静态站</a-radio-button>
              <a-radio-button value="php">PHP 站</a-radio-button>
              <a-radio-button value="proxy">反向代理</a-radio-button>
            </a-radio-group>
          </a-form-item>
          <a-form-item v-if="form.type !== 'proxy'" label="网站根目录">
            <a-input v-model:value="form.root" placeholder="/www/wwwroot/站点标识" />
            <div class="hint">统一存放在 /www/wwwroot 下：已按站点标识自动填充，可手动调整；保存时自动创建目录。</div>
          </a-form-item>
          <a-form-item v-if="form.type === 'php'" label="PHP 版本">
            <a-select v-if="phpOptions.length" v-model:value="phpChoice" option-label-prop="label" style="width: 100%" allow-clear placeholder="选择面板已安装的 PHP 版本">
              <a-select-option v-for="p in phpOptions" :key="p.value" :value="p.value" :label="`PHP ${p.version}`">
                PHP {{ p.version }}<span class="wm-mono wm-text-muted" style="font-size: 12px; margin-left: 8px">{{ p.value }}</span>
              </a-select-option>
              <a-select-option :value="PHP_CUSTOM" label="手动输入 FPM 地址…">手动输入 FPM 地址…</a-select-option>
            </a-select>
            <a-input v-if="!phpOptions.length || phpChoice === PHP_CUSTOM" v-model:value="form.php_socket" placeholder="/run/php/php8.2-fpm.sock 或 127.0.0.1:9000" :class="{ 'wm-mt-2': phpOptions.length }" />
            <WmNotice v-if="!phpOptions.length" tone="warning" class="wm-mt-2">未检测到面板安装的 PHP：请先到「软件商店」安装 PHP 后刷新，或直接填写 FPM 地址</WmNotice>
          </a-form-item>
          <a-form-item v-if="form.type === 'proxy'" label="项目分类">
            <a-select v-model:value="form.sub_type" style="width: 100%">
              <a-select-option value="">无（纯反代）</a-select-option>
              <a-select-option value="java">Java 项目</a-select-option>
              <a-select-option value="node">Node 项目</a-select-option>
              <a-select-option value="go">Go 项目</a-select-option>
              <a-select-option value="python">Python 项目</a-select-option>
              <a-select-option value="dotnet">.Net 项目</a-select-option>
              <a-select-option value="other">其他项目</a-select-option>
            </a-select>
            <div class="hint">分类仅用于列表筛选展示；请先确保对应后端服务已在「进程管理」中启动。</div>
          </a-form-item>
          <a-form-item v-if="form.type === 'proxy'" label="反代目标"><a-input v-model:value="form.upstream" placeholder="http://127.0.0.1:3000" /></a-form-item>
          <a-form-item v-if="form.type === 'proxy'" label="附加路径规则" style="margin-bottom: 0">
            <div v-for="(loc, i) in form.extra" :key="i" class="loc-row">
              <a-input v-model:value="loc.prefix" placeholder="/api" style="width: 160px" />
              <a-input v-model:value="loc.target" placeholder="http://127.0.0.1:8000" style="width: 300px" />
              <a-button size="small" shape="circle" danger @click="form.extra.splice(i, 1)"><span class="wm-icon"><Delete /></span></a-button>
            </div>
            <a-button size="small" @click="form.extra.push({ prefix: '', target: '' })">添加规则</a-button>
          </a-form-item>
        </div>
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">HTTPS</div>
          <a-form-item label="SSL 证书">
            <a-select v-model:value="form.ssl_cert" placeholder="选择已托管证书、自动申请或留空" style="width: 100%" allow-clear>
              <a-select-option :value="AUTO_CERT">自动申请证书（DNS 验证 · Let's Encrypt · 支持泛域名）</a-select-option>
              <a-select-option v-for="ct in certs" :key="ct.domain" :value="ct.domain">{{ `${ct.domain}（至 ${ct.not_after?.slice(0, 10)}）` }}</a-select-option>
            </a-select>
            <WmNotice v-if="form.ssl_cert && form.ssl_cert !== AUTO_CERT" tone="neutral" class="wm-mt-2">将使用 <span class="wm-mono">{{ certBase }}</span> 路径下 fullchain.pem / privkey.pem</WmNotice>
          </a-form-item>
          <a-form-item v-if="form.ssl_cert === AUTO_CERT" label="通知邮箱（可选）" style="margin-bottom: 0">
            <a-input v-model:value="certEmail" placeholder="ACME 账户邮箱，首次注册时使用，可留空" />
            <div class="hint">保存站点后将用「域名接入」所选 DNS 账户经 DNS-01 验证自动申请并绑定：不占 80/443（Nginx 不停机）、泛域名与 CDN 加速模式均可用、90 天到期自动续期。</div>
          </a-form-item>
          <a-form-item v-if="form.ssl_cert" label="强制 HTTPS" style="margin-bottom: 0"><a-switch v-model:checked="form.force_https" /></a-form-item>
        </div>
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">域名接入（保存站点后自动执行）</div>
          <a-form-item label="接入方式">
            <a-radio-group v-model:value="form.access_mode" option-type="button" button-style="solid">
              <a-radio-button value="direct">直接接入</a-radio-button>
              <a-radio-button value="cdn">CDN 加速（恒枢云）</a-radio-button>
              <a-radio-button value="none">暂不解析</a-radio-button>
            </a-radio-group>
            <div class="hint">{{ accessModeHint }}</div>
          </a-form-item>
          <template v-if="form.access_mode !== 'none'">
            <a-form-item label="DNS 账户">
              <a-select v-model:value="form.dns_account_id" allow-clear placeholder="选择 DNS 账户" style="width: 100%">
                <a-select-option v-for="a in dnsAccounts" :key="a.id" :value="a.id">{{ a.name }}（{{ dnsProviderName(a.provider) }}）</a-select-option>
              </a-select>
              <div v-if="!dnsAccounts.length" class="hint">还没有 DNS 账户：可到「域名解析」页添加，或选择「暂不解析」后手动到服务商配置。</div>
              <div v-else class="hint">解析结果保存后逐域名同步反馈（弹窗），明细见「域名解析 → 解析日志」。</div>
            </a-form-item>
          </template>
          <template v-if="form.access_mode === 'cdn'">
            <WmNotice v-if="!cdnStatus.valid" tone="warning">
              API 密钥未配置或已失效{{ cdnStatus.configured ? '（' + cdnStatus.error + '）' : '' }}——请先在「系统设置 → 接入与扩展 → CDN 加速（恒枢云）」手动配置密钥。
              <a-button type="link" size="small" style="padding: 0 4px" @click="goCdnSetting">去配置</a-button>
            </WmNotice>
            <template v-else>
              <a-form-item label="CDN 套餐">
                <a-select v-model:value="cdnCfg.package_id" allow-clear placeholder="自动选取已购套餐（默认）" style="width: 100%">
                  <a-select-option v-for="p in cdnPackages" :key="p.id" :value="p.package_id">{{ pkgLabel(p) }}</a-select-option>
                </a-select>
              </a-form-item>
              <a-form-item label="回源地址">
                <a-input v-model:value="cdnCfg.origin_addr" :placeholder="cdnStatus.server_ip ? `默认本机公网 IPv4 ${cdnStatus.server_ip}` : '填写源站公网 IPv4 或域名'" />
              </a-form-item>
              <a-form-item label="回源协议">
                <a-radio-group v-model:value="cdnCfg.origin_protocol" option-type="button" button-style="solid">
                  <a-radio-button value="follow">跟随源站</a-radio-button>
                  <a-radio-button value="http">HTTP</a-radio-button>
                  <a-radio-button value="https">HTTPS</a-radio-button>
                </a-radio-group>
              </a-form-item>
              <a-form-item label="CDN 强制 HTTPS 跳转" style="margin-bottom: 0"><a-switch v-model:checked="cdnCfg.force_https" /></a-form-item>
            </template>
          </template>
        </div>
      </a-form>
      <template #footer>
        <a-button @click="dlg = false">取消</a-button>
        <a-button type="primary" :loading="saving" @click="save">保存（nginx -t 校验）</a-button>
      </template>
    </a-drawer>

    <a-modal v-model:open="logDlg" :title="`日志 - ${logSite} (${logType})`" width="860px">
      <WmCodeBlock :content="logContent" :label="`${logSite} / ${logType}.log`" empty-text="（日志为空）" />
    </a-modal>

    <!-- 站点数据备份 -->
    <a-modal v-model:open="bakDlg" :title="'数据备份 - ' + (bakSite?.name || '')" width="680px" :footer="null">
      <WmToolbar>
        <a-button type="primary" size="small" :loading="bakCreating" @click="createSiteBackup">立即备份</a-button>
        <a-button size="small" @click="loadSiteBackups">刷新</a-button>
        <template #note>打包站点根目录与 Nginx 配置为 tar.gz，可下载导出、上传导入恢复。</template>
      </WmToolbar>
      <WmTable :data="siteBackups" size="small" v-loading="bakLoading" empty-title="暂无备份" empty-description="点击「立即备份」生成第一个备份包。">
        <WmColumn label="文件" min-width="300"><template #default="{ row }"><span class="wm-mono">{{ row.file }}</span></template></WmColumn>
        <WmColumn label="大小" width="110"><template #default="{ row }">{{ fmtSize(row.size) }}</template></WmColumn>
        <WmColumn label="时间" width="170"><template #default="{ row }">{{ row.time }}</template></WmColumn>
        <WmColumn label="操作" width="240" fixed="right">
          <template #default="{ row }">
            <a-button size="small" @click="downloadSiteBackup(row)">下载</a-button>
            <a-button size="small" @click="restoreSiteBackup(row)">恢复</a-button>
            <a-button size="small" danger @click="deleteSiteBackup(row)">删除</a-button>
          </template>
        </WmColumn>
      </WmTable>
      <p class="hint" style="margin-top:8px">恢复前当前数据自动留存为 *.pre-restore-*.tar.gz 安全备份；也支持「上传恢复」导入外部 tar.gz。</p>
      <div class="bak-upload">
        <a-upload accept=".tar.gz,.tgz" :show-upload-list="false" :before-upload="pickBakFile">
          <a-button size="small">选择备份包…</a-button>
        </a-upload>
        <span v-if="uploadBakFile" class="wm-mono wm-text-muted bak-upload__name">{{ (uploadBakFile as any).name }}</span>
        <a-button size="small" type="primary" :disabled="!uploadBakFile" @click="uploadRestore">上传恢复</a-button>
      </div>
    </a-modal>
    <!-- CDN 加速管理（恒枢云） -->
    <a-modal v-model:open="cdnDlg" :title="'CDN 加速 - ' + (cdnSite?.name || '')" width="780px" :footer="null">
      <WmNotice v-if="!cdnStatus.configured" tone="warning" class="wm-mb-2">未配置恒枢云 API 密钥：请先在「系统设置 → 接入与扩展 → CDN 加速（恒枢云）」手动配置。<a-button type="link" size="small" style="padding: 0 4px" @click="goCdnSetting">去配置</a-button></WmNotice>
      <WmNotice v-else-if="!cdnStatus.valid" tone="warning" class="wm-mb-2">API 密钥已失效：{{ cdnStatus.error }}，请在「系统设置 → 接入与扩展」重新保存密钥。<a-button type="link" size="small" style="padding: 0 4px" @click="goCdnSetting">去配置</a-button></WmNotice>
      <template v-if="cdnStatus.valid">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">接入配置（幂等：已开通的域名自动跳过，仅补建新增域名）</div>
          <a-form-item label="CDN 套餐">
            <a-select v-model:value="cdnCfg.package_id" allow-clear placeholder="自动选取已购套餐（默认）" style="width: 100%">
              <a-select-option v-for="p in cdnPackages" :key="p.id" :value="p.id">{{ pkgLabel(p) }}</a-select-option>
            </a-select>
          </a-form-item>
          <a-form-item label="回源地址">
            <a-input v-model:value="cdnCfg.origin_addr" :placeholder="cdnStatus.server_ip ? `默认本机公网 IPv4 ${cdnStatus.server_ip}` : '填写源站公网 IPv4 或域名'" />
          </a-form-item>
          <a-form-item label="回源协议与边缘 HTTPS">
            <a-radio-group v-model:value="cdnCfg.origin_protocol" option-type="button" button-style="solid">
              <a-radio-button value="follow">跟随源站</a-radio-button>
              <a-radio-button value="http">HTTP</a-radio-button>
              <a-radio-button value="https">HTTPS</a-radio-button>
            </a-radio-group>
            <a-switch v-model:checked="cdnCfg.force_https" style="margin-left: 12px" />
            <span class="hint" style="margin-left: 8px">强制 HTTPS</span>
          </a-form-item>
          <a-form-item label="DNS 账户（自动 CNAME）">
            <a-select v-model:value="cdnCfg.dns_account_id" allow-clear placeholder="不自动解析" style="width: 100%">
              <a-select-option v-for="a in dnsAccounts" :key="a.id" :value="a.id">{{ a.name }}（{{ dnsProviderName(a.provider) }}）</a-select-option>
            </a-select>
          </a-form-item>
          <a-button type="primary" :loading="cdnApplying" @click="applyCdnCfg">应用配置</a-button>
        </div>
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">已开通域名（{{ cdnBindings.length }}）</div>
          <WmTable :data="cdnBindings" size="small" empty-title="尚未开通 CDN" empty-description="点击「应用配置」为站点绑定域名开通恒枢云 CDN 加速。">
            <WmColumn label="域名" min-width="200"><template #default="{ row }"><span class="wm-mono">{{ row.domain }}</span></template></WmColumn>
            <WmColumn label="CNAME" min-width="220"><template #default="{ row }"><span class="wm-mono">{{ row.cname || '—' }}</span></template></WmColumn>
            <WmColumn label="状态" width="90">
              <template #default="{ row }"><WmStatusPill :label="row.enabled ? '启用' : '停用'" :tone="row.enabled ? 'success' : 'neutral'" :dot="false" /></template>
            </WmColumn>
          </WmTable>
          <div style="display: flex; align-items: center; gap: 8px; margin-top: 10px; flex-wrap: wrap">
            <a-select v-model:value="cdnSyncAccount" allow-clear placeholder="选择 DNS 账户" style="width: 200px" size="small">
              <a-select-option v-for="a in dnsAccounts" :key="a.id" :value="a.id">{{ a.name }}（{{ dnsProviderName(a.provider) }}）</a-select-option>
            </a-select>
            <a-button size="small" :disabled="!cdnBindings.length" @click="syncCname">同步 CNAME 解析</a-button>
            <a-button size="small" :disabled="!cdnBindings.length" :loading="cdnRefreshing" @click="refreshCdnCache">刷新缓存</a-button>
            <a-button v-if="cdnBindings.length" size="small" danger @click="destroyCdn">删除 CDN 站点</a-button>
          </div>
          <p class="hint" style="margin-top: 8px">CNAME 指向 CDN 分配值后加速才生效；「同步 CNAME 解析」会同时移除同名 A/AAAA 记录，结果见「域名解析 → 解析日志」。</p>
        </div>
      </template>
    </a-modal>

    <!-- 域名接入结果（保存站点后的同步执行反馈） -->
    <a-modal v-model:open="arDlg" title="域名接入结果" width="780px" :footer="null">
      <WmNotice v-if="arCert" :tone="arCert.ok ? 'success' : 'warning'" class="wm-mb-2">{{ arCert.text }}</WmNotice>
      <WmTable :data="arRows" size="small" empty-title="没有执行任何接入操作">
        <WmColumn label="域名" min-width="170"><template #default="{ row }"><span class="wm-mono">{{ row.domain }}</span></template></WmColumn>
        <WmColumn label="DNS 解析" min-width="220"><template #default="{ row }"><span class="wm-mono">{{ row.dns }}</span></template></WmColumn>
        <WmColumn label="CDN" min-width="200"><template #default="{ row }">{{ row.cdn }}</template></WmColumn>
        <WmColumn label="状态" width="90">
          <template #default="{ row }"><WmStatusPill :label="row.ok ? '成功' : '失败'" :tone="row.ok ? 'success' : 'danger'" :dot="false" /></template>
        </WmColumn>
      </WmTable>
      <p class="hint" style="margin-top: 8px">执行顺序：创建站点（nginx -t 校验）→ 开通 CDN 站点（如选）→ 写 DNS 解析。失败项可在站点行「CDN」管理弹窗重试；解析明细见「域名解析 → 解析日志」。</p>
    </a-modal>

    <!-- NGINX 配置文件 -->
    <a-modal v-model:open="confDlg" title="Nginx 配置文件（conf.d / sites-enabled）" width="680px" :footer="null">
      <WmTable :data="confList" size="small" empty-title="没有配置文件">
        <WmColumn label="文件" min-width="220"><template #default="{ row }"><span class="wm-mono">{{ row.file }}</span></template></WmColumn>
        <WmColumn label="目录" min-width="200"><template #default="{ row }"><span class="wm-mono wm-text-muted">{{ row.dir }}</span></template></WmColumn>
        <WmColumn label="面板托管" width="100"><template #default="{ row }"><WmStatusPill :label="row.managed ? '是' : '否'" :tone="row.managed ? 'success' : 'neutral'" :dot="false" /></template></WmColumn>
        <WmColumn label="操作" width="90" fixed="right"><template #default="{ row }"><a-button size="small" @click="editConf(row)">编辑</a-button></template></WmColumn>
      </WmTable>
      <p class="hint" style="margin-top:8px">编辑保存前自动执行 nginx -t 校验，失败自动回滚原文件。</p>
    </a-modal>

    <!-- 配置编辑器 -->
    <a-modal v-model:open="confEditDlg" :title="'编辑 - ' + (confEditFile.file || '')" width="860px">
      <a-textarea v-model:value="confContent" :rows="22" class="wm-mono" style="font-size:12px" />
      <template #footer>
        <a-button @click="confEditDlg = false">取消</a-button>
        <a-button type="primary" :loading="confSaving" @click="saveConf">保存（nginx -t 校验并重载）</a-button>
      </template>
    </a-modal>

    <!-- 站点访问流量（跟随站点：单站点视图） -->
    <a-drawer v-model:open="trafficDlg" :title="'访问流量 - ' + traffic.site" :width="860">
      <WmSectionCard title="访问总览" description="PV=请求数、UV=独立 IP、流量=响应字节合计；每分钟增量解析站点日志，CDN 接入站点自动按 X-Forwarded-For 识别真实访客 IP">
        <template #actions>
          <a-select v-model:value="traffic.days" size="small" style="width: 110px" @change="refreshTraffic">
            <a-select-option :value="7">近 7 天</a-select-option>
            <a-select-option :value="14">近 14 天</a-select-option>
            <a-select-option :value="30">近 30 天</a-select-option>
          </a-select>
          <a-button size="small" :loading="traffic.refreshing" @click="runRefresh">立即解析</a-button>
          <a-button size="small" @click="refreshTraffic">刷新</a-button>
        </template>
        <div class="traffic-stats">
          <div class="traffic-stat"><span class="traffic-stat__k">今日请求 PV</span><b class="traffic-stat__v">{{ fmtInt(traffic.today.pv) }}</b></div>
          <div class="traffic-stat"><span class="traffic-stat__k">今日访客 UV</span><b class="traffic-stat__v">{{ fmtInt(traffic.today.uv) }}</b></div>
          <div class="traffic-stat"><span class="traffic-stat__k">今日流量</span><b class="traffic-stat__v">{{ fmtBytes(traffic.today.bytes) }}</b></div>
          <div class="traffic-stat"><span class="traffic-stat__k">累计独立 IP</span><b class="traffic-stat__v">{{ fmtInt(traffic.total.ips) }}</b></div>
          <div class="traffic-stat"><span class="traffic-stat__k">累计请求</span><b class="traffic-stat__v">{{ fmtInt(traffic.total.pv) }}</b></div>
          <div class="traffic-stat"><span class="traffic-stat__k">累计流量</span><b class="traffic-stat__v">{{ fmtBytes(traffic.total.bytes) }}</b></div>
        </div>
        <div ref="trafficChartEl" class="traffic-chart"></div>
        <WmNotice v-if="!traffic.enabled" tone="warning" class="wm-mt-4">统计已停用：停用期间不再解析日志，已统计数据保留；重新开启后从上次进度继续。</WmNotice>
        <template #footer>
          <div class="traffic-footer">
            <span class="wm-text-muted">最近解析：{{ traffic.last_scan || '尚未解析' }} · IP 归属地由在线接口后台补全（内网 IP 直接标记）</span>
            <span style="display: inline-flex; align-items: center; gap: 8px">
              <span class="wm-text-muted">流量统计</span>
              <a-switch size="small" checked-children="开" un-checked-children="关" :checked="traffic.enabled" :disabled="auth.role !== 'admin'" @change="toggleTraffic" />
            </span>
          </div>
        </template>
      </WmSectionCard>
      <WmSectionCard class="wm-mt-4" title="访问 IP" description="按维度排序的来源 IP 列表：访问次数、累计流量与归属地">
        <template #actions>
          <a-select v-model:value="traffic.sort" size="small" style="width: 130px" @change="loadTrafficIPs">
            <a-select-option value="hits">按访问次数</a-select-option>
            <a-select-option value="bytes">按累计流量</a-select-option>
            <a-select-option value="last_at">按最近访问</a-select-option>
          </a-select>
          <a-input-search v-model:value="traffic.q" placeholder="搜索 IP" size="small" style="width: 200px" allow-clear @search="loadTrafficIPs" />
        </template>
        <WmTable :data="traffic.ipItems" size="small" empty-title="暂无访问记录" empty-description="站点收到访问后，来源 IP 会出现在这里">
          <WmColumn label="IP / 归属地" min-width="230">
            <template #default="{ row }">
              <span class="wm-mono">{{ row.ip }}</span>
              <div v-if="ipLocText(row)" class="wm-text-muted wm-truncate" style="font-size: 12px; line-height: 1.4" :title="ipISPText(row)">{{ ipLocText(row) }}</div>
              <div v-else class="wm-text-muted" style="font-size: 12px">归属地查询中…</div>
            </template>
          </WmColumn>
          <WmColumn label="访问次数" width="100"><template #default="{ row }"><b>{{ fmtInt(row.hits) }}</b></template></WmColumn>
          <WmColumn label="累计流量" width="100"><template #default="{ row }"><span class="wm-mono">{{ fmtBytes(row.bytes_sent) }}</span></template></WmColumn>
          <WmColumn label="首次访问" width="150"><template #default="{ row }"><span class="wm-mono">{{ row.first_at }}</span></template></WmColumn>
          <WmColumn label="最近访问" width="150"><template #default="{ row }"><span class="wm-mono">{{ row.last_at }}</span></template></WmColumn>
        </WmTable>
        <div class="traffic-footer wm-mt-2">
          <span class="wm-text-muted">共 {{ fmtInt(traffic.ipTotal) }} 个 IP</span>
          <a-pagination v-model:current="traffic.page" :page-size="traffic.size" :total="traffic.ipTotal" size="small" :show-size-changer="false" @change="loadTrafficIPs" />
        </div>
      </WmSectionCard>
    </a-drawer>

  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from '../antd-compat'
import { Delete, ArrowDown, Box } from '../antd-compat'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

echarts.use([LineChart, GridComponent, LegendComponent, TooltipComponent, CanvasRenderer])
import { useRouter } from 'vue-router'
import api from '../api'
import { chartPalette, fmtBytes, ipISPText, ipLocText } from '../utils'
import { useAuth } from '../stores/auth'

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
const subFilter = ref('')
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
const phpChoice = ref('')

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
    ElMessage.warning('直接接入需要选择 DNS 账户，或改选其他接入方式')
    return
  }
  if (snapshot.autoCert && !snapshot.dnsAccountId) {
    ElMessage.warning('自动申请证书需要 DNS 账户（DNS-01 验证）：请在「域名接入」处选择')
    return
  }
  if (mode === 'cdn' && !cdnStatus.value.valid) {
    ElMessage.warning('CDN API 密钥未配置或已失效：请到「系统设置 → 接入与扩展」配置后再选择 CDN 加速')
    return
  }
  saving.value = true
  arCert.value = null
  arRows.value = []
  let accessRows: any[] = []
  let certResult: { ok: boolean; text: string } | null = null
  const warn = (message: string) => { if (current()) ElMessage.warning(message) }
  try {
    let siteId = snapshot.id
    if (siteId) await api.put(`/sites/${siteId}`, snapshot.body)
    else siteId = ((await api.post('/sites', snapshot.body)) as any).id
    if (current()) {
      dlg.value = false
      ElMessage.success('已保存并重载 Nginx')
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
    await ElMessageBox.confirm(msg, '删除站点', { type: 'warning' })
  } catch {
    return
  }
  const r: any = await api.delete(`/sites/${row.id}`, { params: filesInBase ? { files: 1 } : {} })
  const warns: string[] = []
  if (r?.warn) warns.push(r.warn)
  if (r?.cdn_errors?.length) warns.push('恒枢云 CDN 清理：' + (r.cdn_errors as string[]).join('；'))
  if (warns.length) ElMessage.warning(warns.join('；'))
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

async function reloadNginx() {
  await api.post('/sites/nginx/reload')
  ElMessage.success('已重载')
}

// Nginx 下拉菜单分发
function onNginxMenu({ key }: any) {
  if (key === 'configs') openConfigs()
  else if (key === 'import') importScan()
  else nginxDo(key)
}

const acting = ref('')
const nginxLabel = computed(() => {
  if (!nginx.value.installed) return 'Nginx 未安装'
  return nginx.value.running ? 'Nginx 运行中' : 'Nginx 已停止'
})

async function nginxDo(action: string) {
  if (action === 'stop') {
    try {
      await ElMessageBox.confirm('停止 Nginx 后所有网站将无法访问，继续？', '停止确认', { type: 'error' })
    } catch { return }
  }
  acting.value = action
  try {
    await api.post('/sites/nginx/action', { action }, { timeout: 120000 })
    ElMessage.success(action === 'start' ? '已启动' : action === 'stop' ? '已停止' : action === 'restart' ? '已重启' : '已重载')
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
    ElMessage.success('已保存并重载')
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
    await ElMessageBox.confirm('扫描系统 Nginx 配置目录（conf.d / sites-enabled），把已有站点导入面板管理（面板自建配置跳过）。继续？', '同步系统站点', { type: 'warning' })
  } catch { return }
  importing.value = true
  try {
    const r: any = await api.post('/sites/import', {}, { timeout: 120000 })
    ElMessage.success(`导入 ${r?.imported ?? 0} 个站点，已存在 ${r?.exists ?? 0} 个`)
    load()
  } finally {
    importing.value = false
  }
}

async function installNginx() {
  installing.value = true
  try {
    await api.post('/sites/nginx/install', {}, { timeout: 600000 })
    ElMessage.success('安装完成')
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
const cdnSyncAccount = ref(0 as any)

function openCdn(row: any) {
  cdnSite.value = row
  cdnDlg.value = true
  cdnSyncAccount.value = 0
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
  if (!cdnSyncAccount.value) { ElMessage.warning('请先选择 DNS 账户'); return }
  const r: any = await api.post(`/cdn/sites/${cdnSite.value.id}/cname`, { dns_account_id: cdnSyncAccount.value })
  const failed = r?.failed || 0
  if (failed) {
    ElMessage.warning(`已同步 ${r?.synced ?? 0} 个域名，其中失败 ${failed} 个（明细见「域名解析 → 解析日志」）`)
  } else {
    ElMessage.success(`已同步 ${r?.synced ?? 0} 个域名的 CNAME 解析`)
  }
}

async function refreshCdnCache() {
  cdnRefreshing.value = true
  try {
    const r: any = await api.post(`/cdn/sites/${cdnSite.value.id}/refresh`, {})
    ElMessage.success(`已提交 ${r?.count ?? 0} 条 URL 刷新请求`)
  } finally { cdnRefreshing.value = false }
}

async function destroyCdn() {
  try {
    await ElMessageBox.confirm('将删除恒枢云侧的 CDN 站点并清除绑定记录（不可撤销）。删除后请自行把域名解析改回 A 记录指向服务器 IP，否则域名无法访问。', '删除 CDN 站点', { type: 'warning' })
  } catch { return }
  const r: any = await api.delete(`/cdn/sites/${cdnSite.value.id}`)
  if (r?.errors?.length) ElMessage.warning('部分删除失败：' + r.errors.join('；'))
  else ElMessage.success('已删除 CDN 站点')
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

// a-upload 手动模式：拦截文件，不走自动上传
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
    ElMessage.success('备份完成：' + (r?.file || ''))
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
    await ElMessageBox.confirm('将用备份「' + row.file + '」覆盖站点数据并自动留存当前数据，继续？', '恢复确认', { type: 'warning' })
  } catch { return }
  const fd = new FormData()
  fd.append('id', String(bakSite.value.id))
  fd.append('file', row.file)
  const r: any = await api.post('/sites/backups/restore', fd, { timeout: 1800000, headers: { 'Content-Type': 'multipart/form-data' } })
  ElMessage.success(r?.message || '恢复完成')
  loadSiteBackups()
}

async function deleteSiteBackup(row: any) {
  try {
    await ElMessageBox.confirm('删除备份「' + row.file + '」？', '删除', { type: 'warning' })
  } catch { return }
  await api.delete('/sites/backups', { params: { file: row.file } })
  loadSiteBackups()
}

async function uploadRestore() {
  if (!uploadBakFile.value || !bakSite.value?.id) return
  try {
    await ElMessageBox.confirm('上传的备份将覆盖站点数据并自动留存当前数据，继续？', '上传恢复', { type: 'warning' })
  } catch { return }
  const fd = new FormData()
  fd.append('id', String(bakSite.value.id))
  fd.append('file', uploadBakFile.value)
  const r: any = await api.post('/sites/backups/restore', fd, { timeout: 1800000, headers: { 'Content-Type': 'multipart/form-data' } })
  ElMessage.success(r?.message || '恢复完成')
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
    ElMessage.success(v ? '流量统计已开启' : '流量统计已停用')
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
.sub-filter { width: 168px; }

/* 根目录跳转链接 */
.root-link { cursor: pointer; color: var(--wm-ink-3, #8a8f99); text-decoration: none; }
.root-link:hover { color: var(--wm-primary, #1668dc); }

/* 备份上传 */
.bak-upload { display: flex; align-items: center; gap: 10px; margin-top: 10px; flex-wrap: wrap; }
.bak-upload__name { font-size: 12px; max-width: 260px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

/* 站点访问流量 */
.traffic-stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 10px;
}
.traffic-stat {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 14px;
  border: 1px solid var(--wm-line);
  border-radius: 10px;
  background: var(--wm-surface-2);
}
.traffic-stat__k { font-size: 11px; color: var(--wm-ink-3); }
.traffic-stat__v { font-size: 20px; line-height: 1.2; font-variant-numeric: tabular-nums; }
.traffic-chart { height: 260px; margin-top: var(--wm-s3); }
.traffic-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
</style>
