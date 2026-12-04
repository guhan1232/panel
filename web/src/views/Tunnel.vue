<template>
  <div class="ui-page">
    <UiPageHeader
      title="隧道穿透"
      description="ReTunnel 专属管理：本面板配套内网穿透工具（cnb.cool/hanyuxin/ReTunnel，mTLS + QUIC），一键安装、签发客户端（注册码/配对包）、隧道管理与配置编辑；同时兼容扫描 FRP 等第三方穿透工具。"
    >
      <template #actions>
        <a
          href="https://cnb.cool/hanyuxin/ReTunnel"
          target="_blank"
          rel="noopener"
          class="ui-link repo-link"
        >
          <LinkOutlined />仓库: cnb.cool/hanyuxin/ReTunnel
        </a>
        <UiButton size="sm" type="primary" :loading="scanning" :icon="ReloadOutlined" @click="scan">
          重新扫描
        </UiButton>
      </template>
    </UiPageHeader>

    <!-- ReTunnel 专属安装区 -->
    <UiPanel
      title="ReTunnel 内网穿透"
      description="服务端 rtps（桥接 :7000 / QUIC :7001 / Web 管理本机 :7500）· 客户端 rtcp（无身份时自动起 127.0.0.1:8800 引导页）"
      :icon="Tunnel"
      dense
    >
      <div class="ui-row ui-row--between">
        <div class="ui-row">
          <UiStatusPill
            :label="installed('retunnel-server') ? '服务端已安装' : '服务端未安装'"
            :tone="installed('retunnel-server') ? 'ok' : 'neutral'"
          />
          <UiStatusPill
            :label="installed('retunnel-client') ? '客户端已安装' : '客户端未安装'"
            :tone="installed('retunnel-client') ? 'ok' : 'neutral'"
          />
        </div>
        <div class="ui-row">
          <UiButton
            v-if="!installed('retunnel-server')"
            size="sm"
            type="primary"
            :icon="PlusOutlined"
            @click="openInstall('retunnel-server')"
          >
            安装服务端
          </UiButton>
          <UiButton
            v-if="!installed('retunnel-client')"
            size="sm"
            :icon="PlusOutlined"
            @click="openInstall('retunnel-client')"
          >
            安装客户端
          </UiButton>
        </div>
      </div>
      <p class="ui-hint">
        安装后首启自动生成 mTLS 证书与管理员一次性密码（在实例「管理」里查看）；签发客户端、隧道启停与配置编辑都在实例行内操作。
      </p>
    </UiPanel>

    <!-- 实例列表 -->
    <UiPanel
      title="实例"
      :description="`共 ${items.length} 个实例 · 上次扫描 ${scannedAtStr}`"
      :icon="CloudServerOutlined"
      flush
    >
      <template #actions>
        <UiSegmented v-model:value="sourceFilter" :options="sourceOptions" />
      </template>

      <UiTable
        :data="filtered"
        :loading="scanning"
        empty-title="未发现隧道穿透工具"
        empty-description="安装 ReTunnel 或 FRP 后点击重新扫描。"
      >
        <UiColumn label="工具" min-width="190">
          <template #default="{ row }">
            <span class="ui-row ui-row--tight">
              <b>{{ row.tool_name }}</b>
              <UiChip v-if="row.primary" tone="primary">专属</UiChip>
            </span>
          </template>
        </UiColumn>
        <UiColumn prop="name" label="实例" min-width="200">
          <template #default="{ row }"><span class="ui-mono">{{ row.name }}</span></template>
        </UiColumn>
        <UiColumn label="来源" width="110">
          <template #default="{ row }">
            <UiStatusPill :label="sourceLabel(row.source)" :tone="sourceTone(row.source)" :dot="false" />
          </template>
        </UiColumn>
        <UiColumn label="状态" width="140">
          <template #default="{ row }">
            <UiStatusPill :label="row.status || '未知'" :tone="statusTone(row.status)" />
          </template>
        </UiColumn>
        <UiColumn label="配置文件" min-width="220">
          <template #default="{ row }">
            <span v-if="row.config_files.length" class="ui-mono ui-truncate cell-block">{{ row.config_files.join('、') }}</span>
            <span v-else class="ui-muted">未找到</span>
          </template>
        </UiColumn>
        <UiColumn label="操作" width="300" align="right" fixed="right">
          <template #default="{ row }">
            <div class="ui-row ui-row--tight ui-row--end">
              <UiButton
                v-if="row.tool === 'retunnel-server' || row.tool === 'retunnel-client'"
                size="sm"
                type="text"
                @click="openManage(row)"
              >
                管理
              </UiButton>
              <UiButton
                size="sm"
                type="text"
                :disabled="!row.config_files.length"
                @click="openEdit(row, row.config_files[0])"
              >
                编辑配置
              </UiButton>
              <UiButton v-if="row.config_files.length > 1" size="sm" type="text" @click="showFiles(row)">
                全部文件
              </UiButton>
              <UiButton
                size="sm"
                type="text"
                :disabled="!row.restart_kind"
                :loading="restartingId === row.id"
                @click="restart(row)"
              >
                重启
              </UiButton>
              <UiButton
                v-if="row.source !== 'process'"
                size="sm"
                type="danger-ghost"
                @click="openUninstall(row)"
              >
                卸载
              </UiButton>
            </div>
          </template>
        </UiColumn>
      </UiTable>
    </UiPanel>

    <!-- 卸载确认 -->
    <UiModal
      v-model:open="uniDlg"
      title="卸载隧道实例"
      :width="520"
      ok-text="卸载"
      cancel-text="取消"
      :confirm-loading="uninstalling"
      @ok="doUninstall"
    >
      <template v-if="uniRow">
        <p class="ui-secondary">
          确定卸载 <b>{{ uniRow.tool_name }}</b> 实例 <span class="ui-mono">{{ uniRow.name }}</span>（来源：{{ sourceLabel(uniRow.source) }}）？
        </p>
        <UiAlert v-if="uniRow.source === 'panel'" tone="warn" title="面板安装实例">
          将停止并移除 systemd 服务与单元文件，并从软件商店实例列表中删除。
        </UiAlert>
        <UiCheckbox
          v-if="uniRow.source === 'panel' || uniRow.source === 'system'"
          v-model:checked="uniPurge"
        >
          同时删除配置与数据目录（证书/身份/隧道定义，不可恢复）
        </UiCheckbox>
        <UiAlert v-if="uniRow.source === 'docker'" tone="info" title="Docker 容器来源">
          将强制删除容器；宿主机挂载的配置文件保留，可稍后用文件管理清理。
        </UiAlert>
        <UiAlert v-if="uniRow.source === 'system' && uniPurge" tone="danger" title="已勾选删除数据">
          服务停用并移除后，将删除其配置目录与数据目录（仅限安全路径，系统关键目录受保护）。
        </UiAlert>
      </template>
    </UiModal>

    <!-- 多文件选择 -->
    <UiModal v-model:open="filesDlg" title="配置文件" :width="680" :show-footer="false">
      <template v-if="filesRow">
        <p class="ui-hint">{{ filesRow.tool_name }} · {{ filesRow.name }}</p>
        <div v-for="f in filesRow.config_files" :key="f" class="file-row">
          <span class="ui-mono ui-truncate ui-grow">{{ f }}</span>
          <UiButton size="sm" type="text" @click="openEditFromFiles(f)">编辑</UiButton>
        </div>
      </template>
    </UiModal>

    <!-- 配置编辑 -->
    <UiModal v-model:open="editDlg" :title="'编辑配置 - ' + (editRow?.tool_name || '')" :width="860">
      <p v-if="editFile" class="ui-mono ui-hint">{{ editFile }}</p>
      <UiAlert v-if="editRow?.read_only" tone="warn" title="该工具配置仅查看">
        配置由工具自身管理（如 tailscale），修改不会生效。
      </UiAlert>
      <UiAlert
        v-else-if="editRow?.tool?.startsWith('retunnel')"
        tone="info"
        title="保存时按 ReTunnel 规则校验（语法 + 必填字段 + 端口/隧道模式合法性）"
      >
        校验失败会自动回滚，不会影响运行中的服务；勾选保存并重启可让配置立即生效。
      </UiAlert>
      <UiAlert v-else tone="info" title="保存时自动用工具自带命令校验语法">
        校验失败会自动回滚，不会影响运行中的服务；勾选保存并重启可让配置立即生效。
      </UiAlert>
      <UiTextarea
        v-model="editContent"
        :rows="24"
        class="ui-mono"
        :disabled="editRow?.read_only || !editLoaded || saving"
      />
      <div v-if="saveError" class="save-error">{{ saveError }}</div>
      <template #footer>
        <div class="ui-row ui-row--between ui-grow">
          <UiCheckbox v-model:checked="editRestart" :disabled="!editRow?.restart_kind">
            保存并重启{{ editRow?.restart_kind ? '' : '（该实例无法重启）' }}
          </UiCheckbox>
          <div class="ui-row">
            <UiButton @click="editDlg = false">取消</UiButton>
            <UiButton
              type="primary"
              :loading="saving"
              :disabled="editRow?.read_only || !editLoaded || saving"
              @click="saveConf(false)"
            >
              仅保存（校验）
            </UiButton>
            <UiButton
              type="primary"
              :loading="saving"
              :disabled="editRow?.read_only || !editLoaded || saving"
              @click="saveConf(true)"
            >
              保存并重启
            </UiButton>
          </div>
        </div>
      </template>
    </UiModal>

    <!-- ReTunnel 管理抽屉 -->
    <UiDrawer v-model:open="mgrDlg" :title="mgrTitle" :width="760">
      <div v-loading="mgrLoading" class="ui-col mgr-col">
        <!-- ===== 服务端 ===== -->
        <template v-if="mgrData && mgrData.tool === 'retunnel-server'">
          <UiPanel title="概览" dense>
            <UiDescriptions>
              <UiDescriptionsItem label="Web 控制台">
                <span class="ui-mono">{{ mgrData.web_addr }}</span>
                <UiChip v-if="mgrData.web_tls" tone="ok" mono style="margin-left: 6px">TLS</UiChip>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="注册码接入">
                <UiStatusPill
                  :label="mgrData.enroll_enabled ? '已开启' : '已关闭'"
                  :tone="mgrData.enroll_enabled ? 'ok' : 'neutral'"
                />
              </UiDescriptionsItem>
              <UiDescriptionsItem label="数据目录">
                <span class="ui-mono">{{ mgrData.data_dir }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="控制台探活">
                <span class="ui-row ui-row--tight">
                  <UiButton size="sm" type="text" :loading="checkLoading" @click="doCheck">检测</UiButton>
                  <span v-if="checkResult" :class="checkResult.ok ? 'ui-ok-text' : 'ui-danger-text'">{{ checkResult.detail }}</span>
                </span>
              </UiDescriptionsItem>
            </UiDescriptions>

            <UiAlert
              v-if="mgrData.admin_one_time_password"
              tone="warn"
              title="管理员初始密码（仅显示一次，登录控制台后请立即修改）"
            >
              <div class="ui-row ui-row--tight">
                <span class="ui-mono">{{ mgrData.admin_one_time_password }}</span>
                <UiButton size="sm" type="text" @click="copyText(mgrData.admin_one_time_password)">复制</UiButton>
              </div>
              <p class="ui-hint">
                首次登录 Web 控制台后必须改密；改密后此提示不再出现。Web 控制台仅本机监听，远程访问用 SSH 隧道，或在配置中改公网监听 + TLS。
              </p>
            </UiAlert>
            <div v-else class="ui-hint">
              一次性密码文件已不存在（服务重启会清除）。若 Web 管理密码丢失，
              <UiPopconfirm
                title="将短暂停服并生成新的一次性管理员密码，确认？"
                ok-text="重置"
                @confirm="doResetPassword"
              >
                <UiButton size="sm" type="text">点此重置管理员密码</UiButton>
              </UiPopconfirm>
              <span v-if="resetPassword" class="ui-mono ui-danger-text" style="margin-left: 6px">{{ resetPassword }}</span>
            </div>
          </UiPanel>

          <UiPanel title="签发客户端（注册码 / 配对包）" dense>
            <div class="ui-row">
              <UiInput v-model="issueID" placeholder="客户端 ID（如 my-laptop）" style="width: 260px" />
              <UiButton type="primary" :loading="issuing" @click="doIssue">签发并生成注册码</UiButton>
            </div>
            <p class="ui-hint">
              已填 Web 管理密码时经控制台签发（无中断）；未填时自动短暂停服走 CLI 签发（秒级窗口，服务随后自动拉起）。
            </p>
            <UiAlert v-if="issueResult" tone="ok" :title="`已签发 ${issueResult.client_id}`">
              <div class="ui-row ui-row--tight">
                <span>注册码（24 小时有效，一次性）：</span>
                <b class="ui-mono">{{ issueResult.enroll_code }}</b>
                <UiButton size="sm" type="text" @click="copyText(issueResult.enroll_code)">复制</UiButton>
              </div>
              <div class="ui-row ui-mt-2">
                <a :href="pairingURL(issueResult.zip)" target="_blank" rel="noopener">
                  <UiButton size="sm">下载配对包 ZIP</UiButton>
                </a>
              </div>
              <p class="ui-hint">{{ issueResult.hint }}</p>
            </UiAlert>
          </UiPanel>

          <UiPanel :title="`客户端（${(mgrData.clients || []).length}）`" flush>
            <UiTable :data="mgrData.clients || []" :max-height="220" empty-title="还没有客户端">
              <UiColumn prop="id" label="ID" min-width="140" />
              <UiColumn prop="remark" label="备注" min-width="110">
                <template #default="{ row }">{{ row.remark || '—' }}</template>
              </UiColumn>
              <UiColumn label="状态" width="100">
                <template #default="{ row }">
                  <UiStatusPill :label="row.revoked ? '已吊销' : '正常'" :tone="row.revoked ? 'danger' : 'ok'" />
                </template>
              </UiColumn>
              <UiColumn label="注册码" width="120">
                <template #default="{ row }">
                  <span v-if="row.has_code" class="ui-ok-text">可用</span>
                  <span v-else class="ui-muted">无/过期</span>
                </template>
              </UiColumn>
              <UiColumn label="操作" width="190" align="right">
                <template #default="{ row }">
                  <div v-if="!row.revoked" class="ui-row ui-row--tight ui-row--end">
                    <UiButton size="sm" type="text" :disabled="!consolePwd" @click="regenCode(row.id)">
                      重生成注册码
                    </UiButton>
                    <UiPopconfirm
                      title="吊销后客户端立即断开且无法重连，确认？"
                      ok-text="吊销"
                      danger
                      @confirm="clientAction(row.id, 'revoke')"
                    >
                      <UiButton size="sm" type="danger-ghost" :disabled="!consolePwd">吊销</UiButton>
                    </UiPopconfirm>
                  </div>
                  <span v-else class="ui-hint">—</span>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <UiPanel :title="`隧道（${(mgrData.tunnels || []).length}）`" flush>
            <UiTable :data="mgrData.tunnels || []" :max-height="220" empty-title="还没有隧道">
              <UiColumn prop="id" label="ID" min-width="120" />
              <UiColumn prop="client_id" label="客户端" min-width="110" />
              <UiColumn prop="mode" label="模式" width="80" />
              <UiColumn label="公网入口" min-width="150">
                <template #default="{ row }">
                  <span v-if="row.shared" class="ui-mono">网关 · {{ row.host }}</span>
                  <span v-else class="ui-mono">:{{ row.port }}</span>
                </template>
              </UiColumn>
              <UiColumn label="状态" width="90">
                <template #default="{ row }">
                  <UiStatusPill :label="row.disabled ? '已停用' : '启用'" :tone="row.disabled ? 'neutral' : 'ok'" />
                </template>
              </UiColumn>
            </UiTable>
            <p class="ui-hint table-note">
              隧道的新建/启停/删除在 ReTunnel Web 控制台（{{ mgrData.web_addr }}）操作，功能更完整（监听设置/客户端绑定/热生效）。
            </p>
          </UiPanel>

          <UiPanel title="Web 控制台管理（可选）" dense>
            <p class="ui-hint">
              输入 ReTunnel Web 管理密码后，签发/重生成注册码/吊销等操作将经控制台执行（无停服窗口，密码不落盘）。首次使用（仍未改过初始密码）请先在下方设置正式密码。
            </p>
            <div class="ui-row">
              <UiInputPassword v-model="consolePwd" placeholder="ReTunnel Web 管理密码" style="width: 260px" />
              <UiButton :disabled="!consolePwd" @click="loadConsole">连接控制台</UiButton>
            </div>
            <div class="ui-row">
              <UiInputPassword v-model="newPwd" placeholder="设置新管理密码（首次使用/改密）" style="width: 260px" />
              <UiButton :disabled="!consolePwd || !newPwd" @click="doChangePassword">修改密码</UiButton>
            </div>
            <p v-if="consoleInfo" class="ui-hint">{{ consoleInfo }}</p>
          </UiPanel>
        </template>

        <!-- ===== 客户端 ===== -->
        <template v-else-if="mgrData && mgrData.tool === 'retunnel-client'">
          <UiPanel title="概览" dense>
            <UiDescriptions>
              <UiDescriptionsItem label="客户端 ID">
                <span class="ui-mono">{{ mgrData.client_id || '—' }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="服务端地址">
                <span class="ui-mono">{{ mgrData.server_addr || '—' }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="身份证书">
                <UiStatusPill
                  :label="mgrData.identity_ready ? '已配置' : '待配对'"
                  :tone="mgrData.identity_ready ? 'ok' : 'warn'"
                />
              </UiDescriptionsItem>
              <UiDescriptionsItem label="引导页">
                <span class="ui-mono">{{ mgrData.bootstrap_addr }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="连接检测">
                <span class="ui-row ui-row--tight">
                  <UiButton size="sm" type="text" :loading="checkLoading" @click="doCheck">检测</UiButton>
                  <span v-if="checkResult" :class="checkResult.ok ? 'ui-ok-text' : 'ui-danger-text'">{{ checkResult.detail }}</span>
                </span>
              </UiDescriptionsItem>
            </UiDescriptions>
            <UiAlert v-if="!mgrData.identity_ready" tone="info" title="客户端还没有身份证书">
              两种接入方式任选：① 在服务端签发客户端拿到注册码，本机浏览器打开 127.0.0.1:8800 引导页选「注册码」填服务端地址+注册码；② 在下方上传服务端下载的配对包 ZIP。
            </UiAlert>
          </UiPanel>

          <UiPanel title="导入配对包" dense>
            <UiForm layout="vertical">
              <UiFormItem label="客户端 ID">
                <UiInput v-model="importID" placeholder="客户端 ID（需与服务端签发时一致）" />
              </UiFormItem>
              <UiFormItem label="服务端指纹（可选）">
                <UiInput v-model="importFP" placeholder="用于校验 SPKI SHA-256" />
              </UiFormItem>
              <UiFormItem label="配对包 ZIP">
                <div class="ui-row">
                  <UiUpload accept=".zip" @select="onPickBundle">
                    <UiButton size="sm" :icon="UploadOutlined">选择文件</UiButton>
                  </UiUpload>
                  <span class="ui-hint ui-truncate">{{ bundleFile ? bundleFile.name : '未选择文件' }}</span>
                </div>
              </UiFormItem>
            </UiForm>
            <div class="ui-row ui-row--end">
              <UiButton type="primary" :loading="importing" :disabled="!bundleFile" @click="doImport">
                导入并重启服务
              </UiButton>
            </div>
          </UiPanel>
        </template>
      </div>
    </UiDrawer>

    <!-- 安装抽屉 -->
    <UiDrawer v-model:open="instDlg" :title="`安装 ${instTpl?.name || ''}`" :width="620">
      <UiForm layout="vertical">
        <UiFormItem label="实例名称" required>
          <UiInput v-model="instName" placeholder="如 retunnel-server" />
        </UiFormItem>
        <UiFormItem v-if="instVersions.length" label="版本">
          <UiSelect v-model="instVer" :options="instVersionOptions" />
        </UiFormItem>
        <UiAlert v-if="instTpl?.key === 'retunnel-server'" tone="info" title="服务端">
          安装后首启自动生成 mTLS 证书与管理员一次性密码（在实例「管理」里查看）。已默认开启注册码接入（enroll_enabled）：本机客户端可在 127.0.0.1:8800 引导页凭码接入；远程客户端需将 [web] 改为公网监听 + TLS。
        </UiAlert>
        <UiAlert v-if="instTpl?.key === 'retunnel-client'" tone="info" title="客户端">
          安装后客户端无身份会自动在 <span class="ui-kbd">127.0.0.1:8800</span> 起引导页：导入服务端 Web 面板签发的配对包或填注册码后开始转发。
        </UiAlert>
        <UiFormItem v-for="p in instParamsTpl" :key="p.key" :label="p.label">
          <UiInput
            v-model="instParams[p.key]"
            :placeholder="p.def"
            :type="isSecret(p.key) ? 'password' : 'text'"
          />
        </UiFormItem>
      </UiForm>
      <p class="ui-hint">安装完成后自动出现在实例列表（来源=面板），配置文件可直接编辑。</p>
      <template #footer>
        <UiButton @click="instDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="deploying" @click="deploy">安装（下载发行包可能较慢）</UiButton>
      </template>
    </UiDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import api from '../api'
import { toast } from '../ui/feedback'
import {
  CloudServerOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
  Tunnel,
  UploadOutlined
} from '../ui/icons'

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

const items = ref<any[]>([])
const scanning = ref(false)
const scannedAt = ref(0)
const sourceFilter = ref('all')

const sourceOptions = computed(() => [
  { value: 'all', label: `全部 ${items.value.length}` },
  { value: 'panel', label: `面板 ${items.value.filter((i) => i.source === 'panel').length}` },
  { value: 'system', label: `系统 ${items.value.filter((i) => i.source === 'system').length}` },
  { value: 'docker', label: `Docker ${items.value.filter((i) => i.source === 'docker').length}` },
  { value: 'process', label: `进程 ${items.value.filter((i) => i.source === 'process').length}` }
])

const filtered = computed(() => (sourceFilter.value === 'all' ? items.value : items.value.filter((i) => i.source === sourceFilter.value)))

const scannedAtStr = computed(() => (scannedAt.value ? new Date(scannedAt.value * 1000).toLocaleTimeString() : '—'))

function sourceLabel(s: string) {
  return { panel: '面板', system: '系统', docker: 'Docker', process: '进程' }[s] || s
}
function sourceTone(s: string): Tone {
  return ({ panel: 'ok', system: 'neutral', docker: 'info', process: 'warn' } as Record<string, Tone>)[s] || 'neutral'
}
function statusTone(s: string): Tone {
  if (!s) return 'neutral'
  if (s.startsWith('active') || s.startsWith('running') || s.includes('已安装')) return 'ok'
  if (s.startsWith('inactive') || s.startsWith('exited')) return 'neutral'
  if (s.startsWith('failed')) return 'danger'
  return 'warn'
}

async function scan() {
  scanning.value = true
  try {
    const d: any = await api.get('/apps/tunnel/scan')
    // 配置文件列表统一成数组：行内操作与多文件弹窗都直接读它
    items.value = (d.items || []).map((i: any) => ({ ...i, config_files: i.config_files || [] }))
    scannedAt.value = d.scanned_at || 0
  } finally {
    scanning.value = false
  }
}

function installed(key: string) {
  return items.value.some((i) => i.tool === key && i.source === 'panel')
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success('已复制')
  } catch {
    toast.warning('复制失败，请手动选择复制')
  }
}

// ---- 配置编辑 ----

const editDlg = ref(false)
const editRow = ref<any>(null)
const editFile = ref('')
const editContent = ref('')
const editRestart = ref(true)
const saving = ref(false)
const saveError = ref('')
const editLoaded = ref(false)
let editSequence = 0
let editAbort: AbortController | null = null

function disposeEditor() {
  editSequence++
  editAbort?.abort()
  editAbort = null
  editLoaded.value = false
  saving.value = false
}
watch(editDlg, (open) => { if (!open) disposeEditor() }, { flush: 'sync' })
onBeforeUnmount(disposeEditor)

async function openEdit(row: any, file: string) {
  disposeEditor()
  const sequence = editSequence
  const controller = new AbortController()
  editAbort = controller
  editRow.value = { ...row }
  editFile.value = file
  editContent.value = ''
  saveError.value = ''
  editRestart.value = !!row.restart_kind
  editDlg.value = true
  try {
    const d: any = await api.get('/apps/tunnel/config', {
      params: { id: row.id, file }, signal: controller.signal, silent: true
    })
    if (sequence !== editSequence || !editDlg.value) return
    editContent.value = d.content
    if (d.read_only) editRow.value = { ...editRow.value, read_only: true }
    editLoaded.value = true
  } catch (e: any) {
    if (sequence === editSequence && !controller.signal.aborted) {
      saveError.value = e?.message || '配置读取失败，请重新打开文件后再保存'
    }
  } finally {
    if (sequence === editSequence) editAbort = null
  }
}

const filesDlg = ref(false)
const filesRow = ref<any>(null)
function showFiles(row: any) {
  filesRow.value = row
  filesDlg.value = true
}
// 从「全部文件」进编辑：先收起文件列表，避免两层弹窗叠着
function openEditFromFiles(file: string) {
  const row = filesRow.value
  filesDlg.value = false
  if (row) openEdit(row, file)
}

async function saveConf(restart: boolean) {
  if (!editDlg.value || !editRow.value || !editLoaded.value || editRow.value.read_only || saving.value) return
  const sequence = editSequence
  // 保存目标与内容来自同一次成功读取，后续切文件不能改变本次请求。
  const snapshot = {
    id: editRow.value.id,
    file: editFile.value,
    content: editContent.value,
    restart: restart && !!editRow.value.restart_kind
  }
  saving.value = true
  saveError.value = ''
  try {
    const d: any = await api.post('/apps/tunnel/config', snapshot, { timeout: 120000 })
    if (sequence !== editSequence) return
    toast.success('配置已保存' + (d?.restart || ''))
    editDlg.value = false
    scan()
  } catch (e: any) {
    if (sequence === editSequence) saveError.value = e?.msg || e?.message || '保存失败'
  } finally {
    if (sequence === editSequence) saving.value = false
  }
}

const restartingId = ref<number | string | null>(null)
async function restart(row: any) {
  restartingId.value = row.id
  try {
    await api.post('/apps/tunnel/restart', { id: row.id }, { timeout: 300000 })
    toast.success('已重启')
    scan()
  } finally {
    restartingId.value = null
  }
}

// ---- 卸载 ----

const uniDlg = ref(false)
const uniRow = ref<any>(null)
const uniPurge = ref(false)
const uninstalling = ref(false)

function openUninstall(row: any) {
  uniRow.value = row
  uniPurge.value = false
  uniDlg.value = true
}

async function doUninstall() {
  if (!uniRow.value) return
  const row = uniRow.value
  uninstalling.value = true
  try {
    if (row.source === 'panel') {
      await api.post(`/apps/${encodeURIComponent(String(row.id).replace(/^panel:/, ''))}/uninstall`, { remove_data: uniPurge.value }, { timeout: 300000 })
    } else {
      const d: any = await api.post('/apps/tunnel/retunnel/uninstall', { id: row.id, purge: uniPurge.value }, { timeout: 300000 })
      toast.success(d?.detail || '已卸载')
    }
    toast.success('已卸载')
    uniDlg.value = false
    if (mgrDlg.value && mgrRow.value?.id === row.id) mgrDlg.value = false
    scan()
  } finally {
    uninstalling.value = false
  }
}

// ---- ReTunnel 管理抽屉 ----

const mgrDlg = ref(false)
const mgrRow = ref<any>(null)
const mgrData = ref<any>(null)
const mgrLoading = ref(false)
const mgrTitle = computed(() => mgrData.value ? `管理 - ${mgrData.value.name}（${mgrData.value.tool === 'retunnel-server' ? '服务端' : '客户端'}）` : '管理')

async function openManage(row: any) {
  mgrRow.value = row
  mgrDlg.value = true
  await loadMgr()
}

async function loadMgr() {
  if (!mgrRow.value) return
  mgrLoading.value = true
  try {
    mgrData.value = await api.get('/apps/tunnel/retunnel/overview', { params: { id: mgrRow.value.id } })
  } finally {
    mgrLoading.value = false
  }
}

// 签发客户端
const issueID = ref('')
const issuing = ref(false)
const issueResult = ref<any>(null)

function pairingURL(zip: string) {
  return `/api/apps/tunnel/retunnel/pairing?id=${encodeURIComponent(mgrData.value.id)}&zip=${encodeURIComponent(zip)}`
}

async function doIssue() {
  const id = issueID.value.trim()
  if (!id) { toast.warning('请填写客户端 ID'); return }
  issuing.value = true
  try {
    issueResult.value = await api.post('/apps/tunnel/retunnel/issue', { id: mgrData.value.id, client_id: id, password: consolePwd.value || '' })
    issueID.value = ''
    loadMgr()
  } catch { /* 错误提示由拦截器处理 */ } finally {
    issuing.value = false
  }
}

// 连接检测
const checkLoading = ref(false)
const checkResult = ref<any>(null)
async function doCheck() {
  checkLoading.value = true
  checkResult.value = null
  try {
    checkResult.value = await api.post('/apps/tunnel/retunnel/check', { id: mgrData.value.id })
  } finally {
    checkLoading.value = false
  }
}

// Web 控制台代理
const consolePwd = ref('')
const consoleInfo = ref('')
const resetPassword = ref('')
const newPwd = ref('')

async function doChangePassword() {
  if (!consolePwd.value || !newPwd.value) return
  const d: any = await consoleOp('change-password', { params: { old: consolePwd.value, new: newPwd.value } })
  if (d) {
    toast.success('管理密码已更新')
    consolePwd.value = newPwd.value
    newPwd.value = ''
    loadMgr()
  }
}

async function doResetPassword() {
  const d: any = await api.post('/apps/tunnel/retunnel/reset-password', { id: mgrData.value.id }, { timeout: 180000 })
  resetPassword.value = d?.password || ''
  if (resetPassword.value) {
    copyText(resetPassword.value)
    toast.success('新管理员密码已生成并复制')
  }
  loadMgr()
}

async function loadConsole() {
  if (!consolePwd.value) return
  const d: any = await api.post('/apps/tunnel/retunnel/console', { id: mgrData.value.id, password: consolePwd.value, op: 'clients' })
  const list = Array.isArray(d) ? d : d?.items || d?.clients || []
  consoleInfo.value = `控制台连接成功，当前 ${list.length} 个客户端（与本地列表一致时无需额外操作）`
}

async function consoleOp(op: string, extra: Record<string, any> = {}) {
  if (!consolePwd.value) { toast.warning('请先填写 Web 管理密码'); return null }
  return await api.post('/apps/tunnel/retunnel/console', { id: mgrData.value.id, password: consolePwd.value, op, ...extra })
}

async function regenCode(clientID: string) {
  const d: any = await consoleOp('regen-code', { client_id: clientID })
  if (d?.enroll_code) {
    toast.success('新注册码已生成')
    copyText(d.enroll_code)
  }
  loadMgr()
}

async function clientAction(clientID: string, action: string) {
  await consoleOp('client-action', { client_id: clientID, action })
  toast.success(action === 'revoke' ? '已吊销' : '已轮换')
  loadMgr()
}

// 客户端导入配对包
const importID = ref('')
const importFP = ref('')
const importing = ref(false)
const bundleFile = ref<File | null>(null)

function onPickBundle(file: File | File[]) {
  bundleFile.value = Array.isArray(file) ? file[0] || null : file
}

async function doImport() {
  if (!bundleFile.value || !importID.value.trim()) { toast.warning('请填写客户端 ID 并选择配对包 zip'); return }
  importing.value = true
  try {
    const fd = new FormData()
    fd.append('id', mgrData.value.id)
    fd.append('client_id', importID.value.trim())
    if (importFP.value.trim()) fd.append('fingerprint', importFP.value.trim())
    fd.append('bundle', bundleFile.value)
    const d: any = await api.post('/apps/tunnel/retunnel/import', fd, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 180000 })
    toast.success('配对包已导入' + (d?.restart || ''))
    mgrDlg.value = false
    scan()
  } finally {
    importing.value = false
  }
}

// ---- 一键安装（复用软件商店安装链路）----

const instDlg = ref(false)
const instTpl = ref<any>(null)
const instName = ref('')
const instVer = ref('')
const instVersions = ref<any[]>([])
const instParams = ref<Record<string, string>>({})
const deploying = ref(false)

const instParamsTpl = computed<any[]>(() => instTpl.value?.params || [])

const instVersionOptions = computed(() =>
  instVersions.value.map((v) => ({
    value: v.version,
    label: v.note ? `${v.version}（${v.note}）` : v.version
  }))
)

function isSecret(key: string): boolean {
  return key.includes('token') || key.includes('pass') || key === 'password'
}

const TEMPLATES: Record<string, { key: string; name: string; params: any[] }> = {
  'retunnel-server': {
    key: 'retunnel-server',
    name: 'ReTunnel 服务端',
    params: [
      { key: 'bridge_port', label: '桥接 TCP 端口', def: '7000' },
      { key: 'quic_port', label: 'QUIC UDP 端口（留空关闭）', def: '7001' },
      { key: 'web_port', label: 'Web 管理端口', def: '7500' }
    ]
  },
  'retunnel-client': {
    key: 'retunnel-client',
    name: 'ReTunnel 客户端',
    params: [
      { key: 'client_id', label: '客户端 ID（服务端面板签发时使用的 ID）' },
      { key: 'server_addr', label: '服务端地址（IP/域名:端口，如 tunnel.example.com:7000）' }
    ]
  }
}

async function openInstall(key: string) {
  const t = TEMPLATES[key]
  if (!t) return
  instTpl.value = { key: t.key, name: t.name, params: t.params }
  instName.value = key
  instVer.value = ''
  instVersions.value = []
  instParams.value = {}
  for (const p of t.params) instParams.value[p.key] = p.def || ''
  instDlg.value = true
  try {
    const d: any = await api.get('/apps/versions', { params: { key } })
    instVersions.value = d.versions || []
    if (d.default && !instVer.value) instVer.value = d.default
  } catch { /* 版本拉取失败时可安装默认版本 */ }
}

async function deploy() {
  if (!instName.value) {
    toast.warning('请填写实例名称')
    return
  }
  deploying.value = true
  try {
    const d: any = await api.post('/apps', {
      app_key: instTpl.value.key,
      name: instName.value,
      version: instVer.value,
      params: { ...instParams.value }
    }, { timeout: 1900000 })
    toast.success(d?.status || '安装完成')
    instDlg.value = false
    scan()
  } finally {
    deploying.value = false
  }
}

onMounted(scan)
</script>

<style scoped>
.repo-link {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--ui-fs-12);
}
.cell-block {
  display: block;
}
.mgr-col {
  gap: var(--ui-s4);
}
.table-note {
  padding: 8px var(--ui-s3);
  border-top: 1px solid var(--ui-line);
}
.file-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--ui-s3);
  padding: 8px 0;
  border-bottom: 1px solid var(--ui-line);
}
.file-row:last-child {
  border-bottom: 0;
}
.save-error {
  padding: 8px 12px;
  border: 1px solid color-mix(in srgb, var(--ui-danger) 32%, transparent);
  border-radius: var(--ui-r-sm);
  background: var(--ui-danger-soft);
  color: var(--ui-danger);
  font-size: var(--ui-fs-12);
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
