<template>
  <div class="ui-page" v-loading="loading && !booted">
    <!-- 顶部命令栏：搜索 + 分类/来源过滤 + 全局动作 -->
    <section class="ui-panel">
      <div class="ui-panel__body ui-panel__body--dense">
        <div class="ui-row ui-row--between">
          <div class="ui-row">
            <UiInput v-model="keyword" placeholder="搜索软件、脚本或运行时" clearable style="width: 260px">
              <template #prefix><Search /></template>
            </UiInput>
            <template v-if="storeTab === 'apps'">
              <UiSegmented v-model:value="catFilter" :options="catOptions" />
              <UiSegmented v-model:value="sourceFilter" :options="sourceFilterOptions" />
            </template>
          </div>
          <div class="ui-row ui-row--tight">
            <UiButton v-if="storeTab === 'apps'" size="sm" type="ghost" @click="openScriptDlg()">上传脚本</UiButton>
            <UiButton v-if="storeTab === 'sources'" size="sm" type="primary" @click="openSrcDlg()">添加仓库源</UiButton>
            <UiButton size="sm" :loading="refreshing" :icon="Reload" @click="refreshAllSources">刷新</UiButton>
          </div>
        </div>
      </div>
    </section>

    <UiTabs v-model:activeKey="storeTab">
      <!-- ============ Tab 1 应用商店 ============ -->
      <UiTabPane key="apps" tab="应用商店" :count="templates.length">
        <UiPanel
          title="软件目录"
          description="内置应用、仓库托管脚本与本地三方脚本包一键安装；容器类见 Docker 页，系统包可选镜像源。"
          :icon="Shop"
        >
          <template #actions>
            <UiStatusPill :label="`显示 ${filteredTemplates.length} / ${templates.length}`" tone="neutral" :dot="false" />
          </template>

          <div v-if="filteredTemplates.length" class="ui-grid ui-grid--auto">
            <article v-for="t in filteredTemplates" :key="t.key" class="store-card">
              <div class="store-card__top">
                <span class="store-card__avatar">{{ t.icon || (t.name || '?').slice(0, 1) }}</span>
                <UiChip>{{ sourceLabel(t) }}</UiChip>
              </div>
              <div class="store-card__title">
                <b class="ui-truncate">{{ t.name }}</b>
                <span v-if="t.version" class="ui-mono store-card__ver">v{{ t.version }}</span>
              </div>
              <div class="ui-row ui-row--tight">
                <UiChip>{{ kindLabel(t.kind) }}</UiChip>
                <UiChip v-if="t.category">{{ t.category }}</UiChip>
              </div>
              <p class="store-card__desc">{{ t.desc || '（暂无描述）' }}</p>
              <div class="store-card__foot">
                <UiButton type="primary" block @click="openInstall(t)">安装</UiButton>
                <UiButton v-if="t.source === 'local'" @click="editScript(String(t.key).replace('custom:', ''))">编辑</UiButton>
              </div>
            </article>
          </div>
          <UiEmpty
            v-else
            compact
            title="没有匹配的软件"
            description="试试更换关键词、切换分类，或到「脚本管理」上传自己的脚本包。"
          />
        </UiPanel>
      </UiTabPane>

      <!-- ============ Tab 2 脚本管理 ============ -->
      <UiTabPane key="scripts" tab="脚本管理" :count="customScripts.length">
        <UiPanel
          title="三方脚本包"
          description="上传自带元数据与参数声明的 bash 脚本包，出现在「应用商店」可直接安装；直接运行会留痕可查日志。"
          :icon="Document"
        >
          <template #actions>
            <UiButton size="sm" type="primary" @click="openScriptDlg()">上传脚本包</UiButton>
          </template>

          <div v-if="customScripts.length" class="ui-grid ui-grid--auto">
            <article v-for="s in customScripts" :key="s.name" class="store-card">
              <div class="store-card__top">
                <span class="store-card__avatar">{{ s.icon || (s.title || s.name).slice(0, 1) }}</span>
                <UiChip mono>{{ s.name }}</UiChip>
              </div>
              <div class="store-card__title">
                <b class="ui-truncate">{{ s.title || s.name }}</b>
                <span v-if="s.version" class="ui-mono store-card__ver">v{{ s.version }}</span>
              </div>
              <div class="ui-row ui-row--tight">
                <UiChip v-if="s.category">{{ s.category }}</UiChip>
                <UiChip>{{ `${(s.params || []).length} 个参数` }}</UiChip>
              </div>
              <p class="store-card__desc">{{ s.desc || s.head || 'bash 脚本' }}</p>
              <div class="store-card__foot store-card__foot--wrap">
                <UiButton size="sm" type="primary" @click="openInstall({ key: 'custom:' + s.name, name: s.title || s.name, desc: s.desc, kind: 'script', params: s.params })">安装</UiButton>
                <UiButton size="sm" @click="editScript(s.name)">编辑</UiButton>
                <UiButton size="sm" type="text" @click="viewScriptLog(s.name)">日志</UiButton>
                <UiButton size="sm" type="danger-ghost" @click="delScript(s.name)">删除</UiButton>
              </div>
            </article>
          </div>
          <UiEmpty
            v-else
            compact
            title="还没有脚本包"
            description="点击右上角「上传脚本包」：填写名称、描述、参数声明并粘贴 bash 内容。"
          />

          <UiAlert tone="neutral">
            脚本以 bash 在面板服务器执行（限时 30 分钟，环境变量注入 PANEL_APP_NAME）；参数以「双花括号包裹参数名」占位符替换进脚本，安装时按声明生成表单。
          </UiAlert>
        </UiPanel>
      </UiTabPane>

      <!-- ============ Tab 3 应用源 ============ -->
      <UiTabPane key="sources" tab="应用源" :count="appSources.length">
        <UiPanel
          title="仓库源"
          description="从 git 仓库清单（catalog.json）获取软件安装脚本与源码声明；支持添加任意 http(s) 清单地址，启用后合并进「应用商店」。"
          :icon="CloudServerOutlined"
          flush
        >
          <template #actions>
            <UiButton size="sm" type="primary" @click="openSrcDlg()">添加仓库源</UiButton>
          </template>

          <UiTable
            :data="appSources"
            empty-title="暂无仓库源"
            empty-description="添加仓库源后，清单中的软件会出现在「应用商店」。"
          >
            <UiColumn label="源" min-width="220">
              <template #default="{ row }">
                <div class="ui-col ui-col--tight">
                  <div class="ui-row ui-row--tight">
                    <b>{{ row.name }}</b>
                    <UiStatusPill v-if="row.builtin" label="内置" tone="neutral" :dot="false" />
                    <UiStatusPill :label="row.enabled ? '已启用' : '已停用'" :tone="row.enabled ? 'ok' : 'neutral'" />
                    <UiStatusPill v-if="row.err" label="刷新失败" tone="danger" />
                  </div>
                  <span v-if="row.err" class="ui-hint ui-danger-text">{{ row.err }}</span>
                </div>
              </template>
            </UiColumn>
            <UiColumn label="清单地址" min-width="240">
              <template #default="{ row }">
                <span class="ui-mono ui-truncate store-url">{{ row.url }}</span>
              </template>
            </UiColumn>
            <UiColumn label="应用" width="80" align="right">
              <template #default="{ row }"><span class="ui-mono">{{ row.count }}</span></template>
            </UiColumn>
            <UiColumn label="更新于" width="170">
              <template #default="{ row }"><span class="ui-mono">{{ row.updated || '从未' }}</span></template>
            </UiColumn>
            <UiColumn label="操作" width="270" align="right">
              <template #default="{ row }">
                <div class="ui-row ui-row--tight ui-row--end">
                  <UiSwitch
                    :checked="!!row.enabled"
                    size="sm"
                    :aria-label="`启用 ${row.name}`"
                    @change="(v: boolean) => toggleSource(row, v)"
                  />
                  <UiButton size="sm" :loading="refreshingId === row.id" @click="refreshSource(row)">刷新</UiButton>
                  <UiButton size="sm" @click="openSrcDlg(row)">编辑</UiButton>
                  <UiButton v-if="!row.builtin" size="sm" type="danger-ghost" @click="delSource(row)">删除</UiButton>
                </div>
              </template>
            </UiColumn>
          </UiTable>

          <div class="ui-panel__body">
            <UiAlert tone="info">
              清单格式：JSON 裸数组或 {"apps":[...]}；应用声明支持 script（bash 内容或 http(s) 脚本地址）/ native（二进制发行包）/ compose 三类，字段与示例见仓库 docs/catalog.example.json。同名 key 按源顺序先注册者优先。
            </UiAlert>
          </div>
        </UiPanel>

        <UiPanel
          title="GitHub 加速"
          description="国内服务器直连 GitHub Release 下载常失败；配置 ghproxy 风格加速前缀后，安装 GitHub 类应用（frp / MinIO 等）自动拼接加速。「自动」模式优先使用此处配置；留空 = 不启用，回退内置公共加速源。"
        >
          <div class="ui-row">
            <UiInput
              v-model="ghAccel"
              class="ui-grow"
              placeholder="https://your-gh-proxy.example"
              clearable
              @press-enter="saveGhAccel"
            />
            <UiButton type="primary" :loading="ghSaving" @click="saveGhAccel">保存</UiButton>
          </div>
          <p class="ui-hint">
            格式：加速前缀（如 https://ghfast.top），实际下载 = 前缀 + / + 原始 GitHub 地址；保存即生效，无需重启。
          </p>
        </UiPanel>
      </UiTabPane>

      <!-- ============ Tab 4 运行环境 ============ -->
      <UiTabPane key="runtime" tab="运行环境" :count="runtimes.length">
        <UiPanel
          title="运行时环境"
          description="编程语言多版本共存，安装后可切换默认版本并软链到系统路径。"
          :icon="Monitor"
        >
          <template #actions>
            <UiStatusPill :label="`${filteredRuntimes.length} 个运行时`" tone="neutral" :dot="false" />
          </template>

          <div v-if="filteredRuntimes.length" class="ui-grid ui-grid--auto">
            <article v-for="r in filteredRuntimes" :key="r.key" class="store-card">
              <div class="store-card__top">
                <span class="store-card__avatar">{{ (r.name || '?').slice(0, 1) }}</span>
                <UiStatusPill :label="`${r.installed.length} 个版本`" tone="neutral" :dot="false" />
              </div>
              <div class="store-card__title">
                <b class="ui-truncate">{{ r.name }}</b>
                <span class="ui-mono store-card__ver">{{ r.key }}</span>
              </div>
              <p class="store-card__desc">{{ r.desc }}</p>
              <div v-if="r.installed.length" class="ui-row ui-row--tight">
                <UiChip
                  v-for="i in r.installed"
                  :key="i.id"
                  :tone="i.is_default ? 'ok' : 'default'"
                  mono
                >{{ i.version }}{{ i.is_default ? '（默认）' : '' }}</UiChip>
              </div>
              <div class="store-card__foot">
                <UiButton size="sm" block @click="openRt(r)">安装 / 管理版本</UiButton>
              </div>
            </article>
          </div>
          <UiEmpty v-else compact title="没有匹配的运行时" description="更换关键词后再试。" />
        </UiPanel>
      </UiTabPane>

      <!-- ============ Tab 5 已安装 ============ -->
      <UiTabPane key="installed" tab="已安装" :count="apps.length">
        <UiPanel
          title="实例管理"
          description="启动、停止、重启、升级、查看日志或卸载已安装软件"
          :icon="Download"
          flush
        >
          <template #actions>
            <UiStatusPill :label="`${apps.length} 个实例`" tone="neutral" :dot="false" />
          </template>

          <div v-loading="loading">
            <UiTable
              :data="apps"
              empty-title="还没有安装软件"
              empty-description="从「应用商店」选择软件，选择下载源即可安装。"
            >
              <UiColumn label="实例名" min-width="140">
                <template #default="{ row }"><b>{{ row.app.name }}</b></template>
              </UiColumn>
              <UiColumn label="软件" width="140">
                <template #default="{ row }"><span class="ui-mono">{{ row.app.app_key }}</span></template>
              </UiColumn>
              <UiColumn label="形态" width="90">
                <template #default="{ row }"><UiChip>{{ kindLabel(row.app.kind) }}</UiChip></template>
              </UiColumn>
              <UiColumn label="版本" width="110">
                <template #default="{ row }"><span class="ui-mono">{{ row.app.version || '-' }}</span></template>
              </UiColumn>
              <UiColumn label="状态" min-width="180">
                <template #default="{ row }"><span class="ui-mono">{{ row.status }}</span></template>
              </UiColumn>
              <UiColumn label="登录" width="92">
                <template #default="{ row }">
                  <UiButton v-if="row.app.login_url" type="text" size="sm" @click="showLogin(row)">登录信息</UiButton>
                  <span v-else class="ui-muted">—</span>
                </template>
              </UiColumn>
              <UiColumn label="安装时间" width="170">
                <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.app.created_at) }}</span></template>
              </UiColumn>
              <UiColumn label="操作" width="250" align="right">
                <template #default="{ row }">
                  <div class="ui-row ui-row--tight ui-row--end">
                    <UiDropdown v-if="!row.app.tool" placement="bottomRight">
                      <UiButton type="text" size="sm">进程<ArrowDown /></UiButton>
                      <template #overlay>
                        <UiMenu>
                          <UiMenuItem @click="act(row, 'start')">启动</UiMenuItem>
                          <UiMenuItem @click="act(row, 'stop')">停止</UiMenuItem>
                          <UiMenuItem @click="act(row, 'restart')">重启</UiMenuItem>
                        </UiMenu>
                      </template>
                    </UiDropdown>
                    <UiButton type="text" size="sm" @click="openUpgrade(row)">升级</UiButton>
                    <UiButton type="text" size="sm" @click="viewLogs(row)">日志</UiButton>
                    <UiButton type="danger-ghost" size="sm" @click="uninstall(row)">卸载</UiButton>
                  </div>
                </template>
              </UiColumn>
            </UiTable>
          </div>
        </UiPanel>
      </UiTabPane>
    </UiTabs>

    <!-- 安装抽屉 -->
    <UiDrawer v-model:open="dlg" :title="`安装 ${cur?.name || ''}`" :width="680">
      <UiForm @submit.prevent>
        <div class="store-sec">
          <div class="store-sec__title">基本信息</div>
          <UiFormItem label="实例名称">
            <UiInput v-model="instName" placeholder="如 prod-node" />
          </UiFormItem>
          <UiFormItem v-if="cur?.versions?.length && cur?.kind !== 'package'" label="版本" :help="versionHelp">
            <UiSelect v-model="instVer" :options="curVersionOptions" />
          </UiFormItem>
          <UiFormItem>
            <UiCheckbox v-model:checked="openFw">
              在防火墙放行该应用的端口（默认仅本机回环可达；云服务器另需在安全组放行）
            </UiCheckbox>
          </UiFormItem>
        </div>

        <div v-if="cur?.kind === 'native'" class="store-sec">
          <div class="store-sec__title">下载与安装</div>
          <UiFormItem label="下载源" :help="sourceHelp">
            <UiSelect v-model="instSource" :options="downloadSourceOptions" />
          </UiFormItem>
        </div>

        <div v-if="cur?.kind === 'package'" class="store-sec">
          <div class="store-sec__title">安装方式</div>
          <UiFormItem
            v-if="cur?.versions?.length"
            label="版本（系统镜像源内可用）"
            help="版本列表来自系统镜像源实时查询；默认使用系统推荐版本，也可指定具体版本（apt/dnf 按版本号安装）。"
          >
            <UiSelect v-model="instVer" :options="curVersionOptions" />
          </UiFormItem>
          <p v-else class="ui-hint">
            经系统镜像源安装（apt/dnf 当前配置的源；系统设置可一键更换国内镜像），由 systemd 托管服务。
          </p>
        </div>

        <div v-if="visibleParams.length" class="store-sec">
          <div class="store-sec__title">参数</div>
          <UiFormItem v-for="p in visibleParams" :key="p.key" :label="p.label">
            <UiSelect v-if="(p.options || []).length" v-model="instParams[p.key]" :options="paramOptions(p)" />
            <UiInputPassword v-else-if="isSecretParam(p.key)" v-model="instParams[p.key]" :placeholder="p.def" />
            <UiInput v-else v-model="instParams[p.key]" :placeholder="p.def" />
          </UiFormItem>
        </div>
      </UiForm>
      <template #footer>
        <UiButton @click="dlg = false">取消</UiButton>
        <UiButton type="primary" :loading="deploying" @click="deploy">安装（下载发行包可能较慢）</UiButton>
      </template>
    </UiDrawer>

    <!-- 升级 -->
    <UiModal
      v-model:open="upDlg"
      :title="`升级 ${upRow?.app?.name || ''}`"
      :width="520"
      ok-text="开始升级"
      cancel-text="取消"
      :confirm-loading="upRunning"
      @ok="doUpgrade"
    >
      <UiForm @submit.prevent>
        <UiFormItem label="当前版本">
          <span class="ui-mono">{{ upRow?.app?.version || '未记录' }}</span>
        </UiFormItem>
        <UiFormItem label="目标版本">
          <UiSelect v-model="upVer" :options="upVersionOptions" placeholder="请选择目标版本" />
        </UiFormItem>
      </UiForm>
      <UiAlert tone="warn">升级会按所选版本重新安装并重启服务；仓库中不存在该版本时会失败。</UiAlert>
    </UiModal>

    <!-- 实例日志 -->
    <UiModal v-model:open="logDlg" :title="`日志 - ${logName}`" :width="860" :show-footer="false">
      <UiCodeBlock :content="logContent" :label="`${logName} / logs`" />
    </UiModal>

    <!-- 登录信息（脚本应用 PANEL_INFO_* 回显） -->
    <UiModal v-model:open="loginDlg" title="登录信息" :width="560" :show-footer="false">
      <div class="ui-kv">
        <div class="ui-kv__row">
          <span class="ui-kv__k">登录地址</span>
          <span class="ui-kv__v ui-row ui-row--end ui-row--tight">
            <a :href="loginRow?.login_url" target="_blank" rel="noopener" class="ui-link ui-mono">{{ loginRow?.login_url }}</a>
            <UiButton size="sm" :icon="CopyOutlined" aria-label="复制地址" @click="copyLogin(loginRow?.login_url, '地址')" />
          </span>
        </div>
        <div class="ui-kv__row">
          <span class="ui-kv__k">用户名</span>
          <span class="ui-kv__v ui-row ui-row--end ui-row--tight">
            <span class="ui-mono">{{ loginRow?.login_user }}</span>
            <UiButton size="sm" :icon="CopyOutlined" aria-label="复制用户名" @click="copyLogin(loginRow?.login_user, '用户名')" />
          </span>
        </div>
        <div class="ui-kv__row">
          <span class="ui-kv__k">密码</span>
          <span class="ui-kv__v ui-row ui-row--end ui-row--tight">
            <span class="ui-mono">{{ loginRow?.login_pass }}</span>
            <UiButton size="sm" :icon="CopyOutlined" aria-label="复制密码" @click="copyLogin(loginRow?.login_pass, '密码')" />
          </span>
        </div>
      </div>
      <UiAlert tone="info">凭据由安装脚本回显并保存于面板；在应用内修改密码后此处不会自动同步。</UiAlert>
    </UiModal>

    <!-- 上传/编辑脚本包 -->
    <UiModal
      v-model:open="scriptDlg"
      :title="scriptEditing ? `编辑脚本包 - ${scriptForm.name}` : '上传脚本包（bash）'"
      :width="760"
      ok-text="保存"
      cancel-text="取消"
      :confirm-loading="scriptSaving"
      @ok="saveScript"
    >
      <UiForm @submit.prevent>
        <div class="store-sec">
          <div class="store-sec__title">从仓库获取</div>
          <div class="ui-row">
            <UiInput
              v-model="scriptForm.fetchUrl"
              class="ui-grow"
              placeholder="脚本 raw 地址，如 https://cnb.cool/xxx/-/raw/main/scripts/foo.sh"
              @press-enter="fetchScript"
            />
            <UiButton :loading="scriptFetching" @click="fetchScript">获取内容</UiButton>
          </div>
          <p class="ui-hint">从 git 仓库 raw 链接拉取脚本内容自动填入下方（由面板服务器代理请求，绕过浏览器跨域）。</p>
        </div>

        <div class="store-sec">
          <div class="store-sec__title">元数据</div>
          <div class="ui-grid ui-grid--2">
            <UiFormItem label="脚本名（key）" required>
              <UiInput v-model="scriptForm.name" :disabled="scriptEditing" placeholder="如 init-blog（小写字母数字_-）" />
            </UiFormItem>
            <UiFormItem label="显示名">
              <UiInput v-model="scriptForm.title" placeholder="默认与脚本名一致" />
            </UiFormItem>
            <UiFormItem label="版本">
              <UiInput v-model="scriptForm.version" placeholder="1.0.0" />
            </UiFormItem>
            <UiFormItem label="分类">
              <UiInput v-model="scriptForm.category" placeholder="如 系统工具 / 网站" />
            </UiFormItem>
            <UiFormItem label="图标（emoji 或单字）">
              <UiInput v-model="scriptForm.icon" placeholder="如 🚀" />
            </UiFormItem>
            <UiFormItem label="描述">
              <UiInput v-model="scriptForm.desc" placeholder="脚本用途说明，显示在商店卡片" />
            </UiFormItem>
          </div>
        </div>

        <div class="store-sec">
          <div class="store-sec__title ui-row ui-row--between">
            <span>参数声明</span>
            <UiButton type="text" size="sm" :icon="PlusOutlined" @click="scriptForm.params.push({ key: '', label: '', def: '' })">添加参数</UiButton>
          </div>
          <div v-for="(p, idx) in scriptForm.params" :key="idx" class="ui-row">
            <UiInput v-model="p.key" placeholder="key（如 db_pass）" style="width: 180px" />
            <UiInput v-model="p.label" placeholder="表单标签" style="width: 220px" />
            <UiInput v-model="p.def" placeholder="默认值" style="width: 160px" />
            <UiButton type="danger-ghost" size="sm" @click="scriptForm.params.splice(idx, 1)">移除</UiButton>
          </div>
          <p class="ui-hint">安装时按声明生成表单；值以「双花括号包裹 key」占位符替换进脚本内容。</p>
        </div>

        <div class="store-sec">
          <div class="store-sec__title">脚本内容</div>
          <UiTextarea v-model="scriptForm.content" :rows="12" placeholder="#!/bin/bash&#10;echo hello" class="ui-mono" />
        </div>

        <UiAlert tone="warn">
          脚本将以 bash 在面板服务器执行；保存后即出现在「应用商店」（来源=本地脚本），可带参数一键安装。
        </UiAlert>
      </UiForm>
    </UiModal>

    <!-- 脚本日志 -->
    <UiModal v-model:open="scriptLogDlg" :title="`脚本日志 - ${scriptLogName}`" :width="860" :show-footer="false">
      <UiCodeBlock :content="scriptLogContent" :label="`${scriptLogName} / script log`" />
    </UiModal>

    <!-- 添加/编辑仓库源 -->
    <UiModal
      v-model:open="srcDlg"
      :title="srcEditing ? `编辑仓库源 - ${srcForm.name}` : '添加仓库源'"
      :width="640"
      ok-text="保存"
      cancel-text="取消"
      :confirm-loading="srcSaving"
      @ok="saveSource"
    >
      <UiForm @submit.prevent>
        <UiFormItem label="源名称" required>
          <UiInput v-model="srcForm.name" placeholder="如 我的应用仓库" />
        </UiFormItem>
        <UiFormItem
          label="仓库地址或清单 URL"
          required
          help="可直接填 git 仓库地址：面板按 CNB/GitLab/GitHub 的 raw 路径约定自动发现 catalog.json；也可填完整清单 URL。保存时立即拉取校验，应用声明支持 script/native/compose 三类。"
        >
          <UiInput v-model="srcForm.url" placeholder="https://cnb.cool/xxx/yyy（git 仓库，自动发现 catalog.json）或完整清单 URL" />
        </UiFormItem>
      </UiForm>
    </UiModal>

    <!-- 运行时抽屉 -->
    <UiDrawer v-model:open="rtDlg" :width="860" :title="`运行时版本 - ${rtLang?.name || ''}`">
      <UiToolbar>
        <UiSelect v-model="rtSource" :options="rtSourceOptions" style="width: 200px" @change="loadVersions" />
        <UiSegmented v-model:value="rtFilterMode" :options="rtModeOptions" />
        <UiInput v-model="rtFilter" placeholder="版本过滤" clearable style="width: 150px" />
        <UiButton size="sm" :icon="Reload" @click="loadVersions">更新版本列表</UiButton>
      </UiToolbar>

      <div class="ui-row">
        <template v-if="rtLang?.key === 'nodejs'">
          <span class="ui-hint">registry 源</span>
          <UiSelect
            v-model="npmRegistry"
            :options="registrySelectOptions"
            placeholder="未设置"
            :loading="regLoading"
            style="width: 220px"
            @change="saveRegistry"
          />
          <template v-if="rtInstalled.length">
            <span class="ui-hint">命令行版本</span>
            <UiSelect
              :model-value="defaultInstId"
              :options="rtInstalledOptions"
              style="width: 170px"
              @change="setDefaultById"
            />
          </template>
        </template>
        <template v-if="rtLang?.key === 'python'">
          <span class="ui-hint">pypi 源</span>
          <UiSelect
            v-model="pypiIndex"
            :options="pypiSelectOptions"
            placeholder="未设置"
            :loading="pypiLoading"
            style="width: 260px"
            @change="savePypi"
          />
        </template>
        <template v-if="rtLang?.key === 'php'">
          <span class="ui-hint">Composer 源</span>
          <UiSelect
            v-model="composerUrl"
            :options="composerSelectOptions"
            placeholder="未设置"
            :loading="composerLoading"
            style="width: 220px"
            @change="saveComposer"
          />
          <UiButton
            v-if="!composerInstalled"
            size="sm"
            type="primary"
            :loading="composerInstalling"
            @click="installComposer"
          >安装 Composer</UiButton>
          <span class="ui-hint">PECL 源</span>
          <UiSelect
            v-model="peclMirror"
            :options="peclSelectOptions"
            placeholder="未设置"
            style="width: 200px"
            @change="savePecl"
          />
        </template>
      </div>

      <div v-loading="rtLoading">
        <UiTable :data="filteredVersions" :max-height="380" empty-title="没有匹配的版本">
          <UiColumn label="版本" width="150">
            <template #default="{ row }">
              <b class="ui-mono">{{ row.version }}</b>
              <UiChip v-if="row.lts" mono style="margin-left: 6px">LTS</UiChip>
            </template>
          </UiColumn>
          <UiColumn v-if="rtLang?.key === 'nodejs'" label="NPM" width="90">
            <template #default="{ row }"><span class="ui-mono">{{ row.npm || '-' }}</span></template>
          </UiColumn>
          <UiColumn v-if="rtLang?.key === 'nodejs'" label="V8" width="110">
            <template #default="{ row }"><span class="ui-mono">{{ row.v8 || '-' }}</span></template>
          </UiColumn>
          <UiColumn label="发布日期" width="120">
            <template #default="{ row }"><span class="ui-mono">{{ row.date || '-' }}</span></template>
          </UiColumn>
          <UiColumn label="操作" width="110" align="right">
            <template #default="{ row }">
              <UiButton size="sm" type="primary" :loading="installingVer === row.version" @click="installVer(row)">安装</UiButton>
            </template>
          </UiColumn>
        </UiTable>
      </div>

      <div class="store-subhead">已安装</div>
      <UiTable :data="rtInstalled" empty-title="尚未安装任何版本">
        <UiColumn prop="version" label="版本" width="150" />
        <UiColumn label="默认" width="80">
          <template #default="{ row }">
            <UiChip v-if="row.is_default" tone="ok">默认</UiChip>
            <span v-else class="ui-muted">-</span>
          </template>
        </UiColumn>
        <UiColumn label="软件路径" min-width="220">
          <template #default="{ row }"><span class="ui-mono">{{ row.dir }}</span></template>
        </UiColumn>
        <UiColumn label="安装时间" width="170">
          <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.created_at) }}</span></template>
        </UiColumn>
        <UiColumn label="操作" width="170" align="right">
          <template #default="{ row }">
            <div class="ui-row ui-row--tight ui-row--end">
              <UiButton
                type="text"
                size="sm"
                :disabled="row.is_default || rtLang?.key === 'php'"
                @click="setDefault(row)"
              >设为默认</UiButton>
              <UiButton type="danger-ghost" size="sm" @click="rmRuntime(row)">卸载</UiButton>
            </div>
          </template>
        </UiColumn>
      </UiTable>
    </UiDrawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import {
  ArrowDown,
  CloudServerOutlined,
  CopyOutlined,
  Document,
  Download,
  Monitor,
  PlusOutlined,
  Reload,
  Search,
  Shop
} from '../ui/icons'
import { confirmBox, toast } from '../ui/feedback'
import api from '../api'
import { fmtTime } from '../utils'

const storeTab = ref('apps')
const keyword = ref('')
const loading = ref(false)
const booted = ref(false)

const kindLabel = (k: string) => ({ native: '二进制', package: '系统包', compose: '容器', script: '脚本' } as any)[k] || k
const sourceLabel = (t: any) => (t.source === 'builtin' ? '内置' : t.source === 'local' ? '本地脚本' : t.source_name || '仓库')
const isSecretParam = (k: string) => String(k || '').includes('pass') || k === 'password'

// ---- 商店目录 ----
const templates = ref<any[]>([])
const catFilter = ref('all')
const sourceFilter = ref<'all' | 'builtin' | 'remote' | 'local'>('all')
const builtinCount = computed(() => templates.value.filter((t) => t.source === 'builtin').length)
const remoteCount = computed(() => templates.value.filter((t) => t.source === 'remote').length)
const localCount = computed(() => templates.value.filter((t) => t.source === 'local').length)
const catOptions = computed(() => {
  const cats = new Set<string>()
  for (const t of templates.value) if (t.category) cats.add(t.category)
  return [{ value: 'all', label: '全部分类' }, ...[...cats].sort().map((c) => ({ value: c, label: c }))]
})
const sourceFilterOptions = computed(() => [
  { value: 'all', label: `全部 ${templates.value.length}` },
  { value: 'builtin', label: `内置 ${builtinCount.value}` },
  { value: 'remote', label: `仓库 ${remoteCount.value}` },
  { value: 'local', label: `本地 ${localCount.value}` }
])
const filteredTemplates = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return templates.value.filter((t) => {
    if (sourceFilter.value !== 'all' && t.source !== sourceFilter.value) return false
    if (catFilter.value !== 'all' && t.category !== catFilter.value) return false
    if (!q) return true
    return [t.name, t.key, t.desc, t.category, kindLabel(t.kind)].some((v: any) => String(v || '').toLowerCase().includes(q))
  })
})

// ---- 脚本包 ----
const customScripts = ref<any[]>([])
const scriptDlg = ref(false)
const scriptEditing = ref(false)
const scriptSaving = ref(false)
const scriptForm = reactive({ name: '', title: '', desc: '', version: '', category: '', icon: '', params: [] as any[], content: '', fetchUrl: '' })
const scriptFetching = ref(false)
const scriptLogDlg = ref(false)
const scriptLogName = ref('')
const scriptLogContent = ref('')

function openScriptDlg() {
  scriptEditing.value = false
  Object.assign(scriptForm, { name: '', title: '', desc: '', version: '', category: '', icon: '', content: '', fetchUrl: '' })
  scriptForm.params = []
  scriptDlg.value = true
}

async function fetchScript() {
  const u = scriptForm.fetchUrl.trim()
  if (!/^https?:\/\//.test(u)) {
    toast.warning('请填写 http(s) 脚本地址')
    return
  }
  scriptFetching.value = true
  try {
    const d: any = await api.post('/apps/scripts/fetch', { url: u })
    scriptForm.content = d.content || ''
    // 脚本名为空时按 URL 文件名自动填充
    if (!scriptForm.name.trim()) {
      const base = u.split('?')[0].split('#')[0].split('/').pop() || ''
      if (base.endsWith('.sh')) scriptForm.name = base.slice(0, -3).toLowerCase().replace(/[^a-z0-9_-]/g, '-')
    }
    toast.success('脚本内容已获取')
  } catch {
    /* 拉取失败提示由全局错误处理展示 */
  } finally {
    scriptFetching.value = false
  }
}

async function editScript(name: string) {
  try {
    const d: any = await api.get(`/apps/scripts/${name}`)
    scriptEditing.value = true
    Object.assign(scriptForm, { name: d.name, title: d.title, desc: d.desc, version: d.version, category: d.category, icon: d.icon || '', content: d.content })
    scriptForm.params = (d.params || []).map((p: any) => ({ ...p }))
    scriptDlg.value = true
  } catch {
    toast.warning('脚本读取失败')
  }
}

async function saveScript() {
  const name = scriptForm.name.trim()
  if (!/^[a-z0-9][a-z0-9_-]{1,62}$/.test(name)) {
    toast.warning('脚本名仅允许小写字母数字_-（2-64 位）')
    return
  }
  if (!scriptForm.content.trim()) {
    toast.warning('脚本内容不能为空')
    return
  }
  for (const p of scriptForm.params) {
    if (p.key && !/^[a-z][a-z0-9_]{0,31}$/.test(p.key)) {
      toast.warning(`参数 key 非法：${p.key}（小写字母开头，字母数字下划线）`)
      return
    }
  }
  scriptSaving.value = true
  try {
    await api.post('/apps/scripts', {
      name, title: scriptForm.title, desc: scriptForm.desc, version: scriptForm.version,
      category: scriptForm.category, icon: scriptForm.icon, params: scriptForm.params.filter((p) => p.key), content: scriptForm.content
    })
    toast.success('脚本包已保存，可在「应用商店」安装')
    scriptDlg.value = false
    loadAll()
  } finally {
    scriptSaving.value = false
  }
}

async function delScript(name: string) {
  try {
    await confirmBox({ title: '删除', content: `确认删除脚本包「${name}」？`, okText: '删除', cancelText: '取消', danger: true })
  } catch {
    return
  }
  await api.delete(`/apps/scripts/${name}`)
  toast.success('已删除')
  loadAll()
}

async function viewScriptLog(name: string) {
  try {
    const d: any = await api.get(`/apps/scripts/${name}/log`)
    scriptLogName.value = name
    scriptLogContent.value = d.log || '（暂无日志）'
    scriptLogDlg.value = true
  } catch {
    toast.warning('暂无日志')
  }
}

// ---- 仓库源 ----
const appSources = ref<any[]>([])
const srcDlg = ref(false)
const srcEditing = ref(false)
const srcSaving = ref(false)
const srcForm = reactive({ id: '', name: '', url: '' })
const refreshingId = ref('')
const refreshing = ref(false) // 顶部「刷新」：从仓库更新全部脚本期间显示加载态

function openSrcDlg(s?: any) {
  srcEditing.value = !!s
  Object.assign(srcForm, { id: s?.id || '', name: s?.name || '', url: s?.url || '' })
  srcDlg.value = true
}

async function saveSource() {
  if (!srcForm.name.trim() || !srcForm.url.trim()) {
    toast.warning('请填写源名称与清单地址')
    return
  }
  srcSaving.value = true
  try {
    if (srcEditing.value) {
      await api.put(`/apps/sources/${srcForm.id}`, { name: srcForm.name, url: srcForm.url })
      toast.success('仓库源已更新')
    } else {
      await api.post('/apps/sources', { name: srcForm.name, url: srcForm.url })
      toast.success('仓库源已添加')
    }
    srcDlg.value = false
    loadAll()
  } finally {
    srcSaving.value = false
  }
}

async function toggleSource(s: any, enabled: boolean) {
  await api.put(`/apps/sources/${s.id}`, { enabled })
  s.enabled = enabled
  loadAll()
}

async function refreshSource(s: any) {
  refreshingId.value = s.id
  try {
    await api.post(`/apps/sources/${s.id}/refresh`)
    toast.success('已刷新')
    loadAll()
  } finally {
    refreshingId.value = ''
  }
}

// 顶部「刷新」：一次点击即从全部启用仓库源重新拉取清单并更新脚本，再回读界面数据。
async function refreshAllSources() {
  refreshing.value = true
  try {
    const r: any = (await api.post('/apps/refresh-sources', {}, { timeout: 120000 })) || {}
    if (r?.errors?.length) {
      toast.warning(`刷新完成，但 ${r.errors.length} 个源失败：${r.errors[0]}`)
    } else {
      toast.success(`已从仓库更新 ${r.sources} 个源、${r.apps} 个应用脚本${r.changed ? `（${r.changed} 个源清单有变化）` : ''}`)
    }
  } catch {
    /* 失败提示由 api 拦截器统一展示 */
  } finally {
    refreshing.value = false
    loadAll()
  }
}

async function delSource(s: any) {
  try {
    await confirmBox({
      title: '删除',
      content: `确认删除仓库源「${s.name}」？其应用将从商店移除（已安装实例不受影响）。`,
      okText: '删除',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/apps/sources/${s.id}`)
  toast.success('已删除')
  loadAll()
}

// ---- 安装/实例管理（沿用安装引擎）----
const apps = ref<any[]>([])
const sources = ref<any[]>([])
const ghAccel = ref('')
const ghSaving = ref(false)
const loginDlg = ref(false)
const loginRow = ref<any>(null)

async function showLogin(row: any) {
  // N4：列表不再内联 login_pass，凭据按需从 /apps/:id/login 拉取
  try {
    loginRow.value = await api.get(`/apps/${row.app.id}/login`)
    loginDlg.value = true
  } catch { /* 错误已由拦截器提示 */ }
}

async function copyLogin(v: string, label: string) {
  try {
    await navigator.clipboard.writeText(String(v || ''))
    toast.success(label + '已复制')
  } catch {
    toast.error('复制失败，请手动选择复制')
  }
}
const dlg = ref(false)
const deploying = ref(false)
const cur = ref<any>(null)
const instName = ref('')
const instSource = ref('auto')
const instVer = ref('')

// 下载源置灰时显示原因（nginx.org/packages.redis.io 官方仓库无通用镜像站收录，如实标注）
const sourceHint = computed(() => {
  if (!cur.value || !instVer.value || instVer.value === 'distro') return ''
  if (cur.value.key === 'nginx-pkg' || cur.value.key === 'redis-pkg') return '该历史版本无通用镜像站收录，仅官方直连（auto/official）可选'
  if (cur.value.key === 'mariadb') return '该历史版本仅官方直连与阿里云镜像可选'
  if (cur.value.key === 'postgresql-pkg') return '该历史版本仅官方直连与阿里云/腾讯镜像可选'
  return ''
})
const sourceHelp = computed(() =>
  [
    sourceHint.value,
    '镜像站仅收录部分软件（未收录的源会置灰）；GitHub 类发布走加速通道，直连失败可在「应用源 → GitHub 加速」配置自定义加速地址'
  ]
    .filter(Boolean)
    .join('；')
)
const versionHelp = computed(() =>
  cur.value?.dynamic_versions
    ? '版本清单实时取自应用源声明的镜像站目录（仅展示镜像站实际收录的版本）。'
    : '版本清单来自官方源和镜像目录，与面板运行在 Windows 还是 Linux 无关。'
)
const curVersionOptions = computed(() =>
  (cur.value?.versions || []).map((v: any) => ({
    label: v.note ? `${v.version}（${v.note}）` : String(v.version),
    value: v.version
  }))
)
const downloadSourceOptions = computed(() =>
  sources.value.map((s: any) => ({ label: s.name, value: s.id, disabled: sourceDisabled(s.id) }))
)
// 动态版本场景下，versions_param 声明的参数由版本下拉接管，不再重复渲染输入框
const visibleParams = computed<any[]>(() => {
  const list = cur.value?.params || []
  if (cur.value?.dynamic_versions && cur.value?.versions?.length) {
    return list.filter((p: any) => p.key !== cur.value?.versions_param)
  }
  return list
})
function paramOptions(p: any) {
  return (p.options || []).map((o: any) => ({ label: o.label, value: o.value }))
}

const instParams = reactive<Record<string, string>>({})
const logDlg = ref(false)
const logName = ref('')
const logContent = ref('')

const filteredRuntimes = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  if (!q) return runtimes.value
  return runtimes.value.filter((r) => [r.name, r.key, r.desc].some((v: any) => String(v || '').toLowerCase().includes(q)))
})

async function load() {
  loading.value = true
  try {
    const raw: any = await api.get('/apps/templates')
    templates.value = raw.filter((t: any) => t.kind !== 'compose')
    apps.value = ((await api.get('/apps')) as any).filter((a: any) => a.app.kind !== 'compose')
    sources.value = (await api.get('/apps/soft-sources')) as any
  } finally {
    loading.value = false
    booted.value = true
  }
}

async function loadAll() {
  load()
  loadGhAccel()
  loadScripts()
  loadSourcesList()
  loadRuntimes()
}

async function loadGhAccel() {
  try {
    const d: any = await api.get('/apps/github-accel')
    ghAccel.value = d.url || ''
  } catch { /* 回读失败保持空 */ }
}

async function saveGhAccel() {
  ghSaving.value = true
  try {
    const d: any = await api.put('/apps/github-accel', { url: ghAccel.value })
    ghAccel.value = d.url || ''
    toast.success(ghAccel.value ? 'GitHub 加速已保存' : 'GitHub 加速已清除')
    load() // 刷新下载源列表（自定义条目显隐随配置变化）
  } finally {
    ghSaving.value = false
  }
}

async function loadScripts() {
  try {
    customScripts.value = (await api.get('/apps/scripts')) as any
  } catch {
    customScripts.value = []
  }
}

async function loadSourcesList() {
  try {
    appSources.value = (await api.get('/apps/sources')) as any
  } catch {
    appSources.value = []
  }
}

const upDlg = ref(false)
const upRow = ref<any>(null)
const upVer = ref('')
const upVersions = ref<any[]>([])
const upRunning = ref(false)
const upVersionOptions = computed(() =>
  upVersions.value.map((v: any) => ({
    label: v.note ? `${v.version}（${v.note}）` : String(v.version),
    value: v.version
  }))
)

async function openUpgrade(row: any) {
  upRow.value = row
  upVer.value = ''
  upVersions.value = []
  upDlg.value = true
  try {
    const d: any = await api.get('/apps/versions', { params: { key: row.app.app_key } })
    upVersions.value = d.versions || []
    if (d.default && !upVer.value) upVer.value = d.default
  } catch { /* 清单拉取失败时保持空 */ }
}

async function doUpgrade() {
  if (!upVer.value) {
    toast.warning('请选择目标版本')
    return
  }
  upRunning.value = true
  try {
    await api.post(`/apps/${upRow.value.app.id}/upgrade`, { version: upVer.value }, { timeout: 900000 })
    toast.success('已升级到 ' + upVer.value)
    upDlg.value = false
    load()
  } finally {
    upRunning.value = false
  }
}

async function openInstall(t: any) {
  cur.value = t
  instName.value = String(t.key || '').replace('custom:', '')
  instSource.value = 'auto'
  instVer.value = t.default_version || ''
  Object.keys(instParams).forEach((k) => delete instParams[k])
  for (const p of t.params || []) instParams[p.key] = p.def || ''
  dlg.value = true
  // native 拉官方发行版本清单；package 拉系统镜像源内可用版本（可 pin 指定版本）；
  // 脚本应用声明 versions_url（dynamic_versions）时拉镜像站实时版本目录
  if (t.kind === 'native' || t.kind === 'package' || t.dynamic_versions) {
    try {
      const d: any = await api.get('/apps/versions', { params: { key: t.key } })
      cur.value = { ...t, versions: d.versions || [] }
      if (d.default && !instVer.value) instVer.value = d.default
    } catch { /* 拉取失败时无版本选择（脚本应用回落版本参数静态 options） */ }
  }
}

function sourceDisabled(id: string) {
  if (!cur.value) return false
  if (cur.value.soft_sources && !cur.value.soft_sources.includes(id)) return true
  // nginx.org 与 packages.redis.io 的历史版本没有对应的通用 apt 镜像，避免提交后才失败。
  if (cur.value.key === 'nginx-pkg' && instVer.value && instVer.value !== 'distro') return !['auto', 'official'].includes(id)
  if (cur.value.key === 'redis-pkg' && instVer.value && instVer.value !== 'distro') return !['auto', 'official'].includes(id)
  if (cur.value.key === 'mariadb' && instVer.value && instVer.value !== 'distro') return !['auto', 'official', 'aliyun'].includes(id)
  if (cur.value.key === 'postgresql-pkg' && instVer.value && instVer.value !== 'distro') return !['auto', 'official', 'aliyun', 'tencent'].includes(id)
  return false
}

// G5：安装时是否在防火墙放行端口（默认不勾选——仅本机回环可达，公网访问需显式放行）
const openFw = ref(false)

async function deploy() {
  if (!instName.value) {
    toast.warning('请填写实例名称')
    return
  }
  // E3：脚本以 root 执行，安装前强制二次确认（内容可在脚本页核对）
  if (cur.value.kind === 'script') {
    try {
      await confirmBox({
        title: '脚本执行确认',
        content: '脚本将以 root 权限执行。请确认脚本来源可信（仅允许 HTTPS 地址、内容已在脚本页核对），继续安装？',
        okText: '继续安装',
        cancelText: '取消',
        danger: true
      })
    } catch { return }
  }
  deploying.value = true
  try {
    // package 走系统镜像源（可指定源内版本 pin 安装），无下载源选择
    // G5：防火墙放行改为安装时可选（默认不自动放行公网入站）
    const payload = cur.value.kind === 'package'
      ? { app_key: cur.value.key, name: instName.value, version: instVer.value, params: { ...instParams }, open_firewall: openFw.value }
      : { app_key: cur.value.key, name: instName.value, version: instVer.value, mirror: instSource.value, params: { ...instParams }, open_firewall: openFw.value }
    const d: any = await api.post('/apps', payload, { timeout: 1900000 })
    toast.success(d?.status || '安装完成')
    dlg.value = false
    // 脚本回显了登录信息 → 安装完成即弹出展示（N4：凭据按需拉取）
    if (d?.app?.login_url) {
      try {
        loginRow.value = await api.get(`/apps/${d.app.id}/login`)
      } catch {
        loginRow.value = d.app
      }
      loginDlg.value = true
    }
    loadAll()
  } finally {
    deploying.value = false
  }
}

async function act(row: any, action: string) {
  await api.post(`/apps/${row.app.id}/${action}`, {}, { timeout: 900000 })
  toast.success('已执行 ' + action)
  load()
}

async function viewLogs(row: any) {
  const d: any = await api.get(`/apps/${row.app.id}/logs`)
  logName.value = row.app.name
  logContent.value = d.content
  logDlg.value = true
}

async function uninstall(row: any) {
  let removeData = false
  try {
    await confirmBox({ title: '卸载', content: `确认卸载「${row.app.name}」？`, okText: '卸载', cancelText: '取消', danger: true })
  } catch {
    return
  }
  try {
    await confirmBox({
      title: '删除文件',
      content: '是否同时删除安装目录（不可恢复）？',
      okText: '删除文件',
      cancelText: '保留文件',
      danger: true
    })
    removeData = true
  } catch {
    removeData = false
  }
  // 面板依赖保护：nginx 等被面板反代/网站占用的系统包需二次确认强卸
  let force = false
  try {
    await api.post(`/apps/${row.app.id}/uninstall`, { remove_data: removeData, force })
  } catch (e: any) {
    const msg = String(e?.msg || e?.message || '')
    if (!msg.includes('面板正在使用')) throw e
    try {
      await confirmBox({ title: '面板依赖警告', content: msg, okText: '仍要强制卸载', cancelText: '取消', danger: true })
    } catch {
      return
    }
    force = true
    await api.post(`/apps/${row.app.id}/uninstall`, { remove_data: removeData, force })
  }
  toast.success('已卸载')
  loadAll()
}

// ---- 运行环境（功能保留）----
const runtimes = ref<any[]>([])
const rtDlg = ref(false)
const rtLang = ref<any>(null)
const rtSource = ref('')
const rtVersions = ref<any[]>([])
const rtFilter = ref('')
const rtLoading = ref(false)
const installingVer = ref('')
const rtFilterMode = ref('common')
const npmRegistry = ref('')
const regLoading = ref(false)
const registryOptions = [
  { id: 'https://registry.npmmirror.com', name: 'npmmirror 中国镜像' },
  { id: 'https://registry.npmjs.org', name: 'npm 官方' },
  { id: 'https://mirrors.cloud.tencent.com/npm/', name: '腾讯云镜像' },
  { id: 'https://mirrors.huaweicloud.com/repository/npm/', name: '华为云镜像' }
]
const pypiOptions = [
  { id: 'https://pypi.tuna.tsinghua.edu.cn/simple/', name: '清华大学镜像（社区首选）' },
  { id: 'https://mirrors.aliyun.com/pypi/simple/', name: '阿里云镜像' },
  { id: 'https://pypi.mirrors.ustc.edu.cn/simple/', name: '中科大镜像' },
  { id: 'https://repo.huaweicloud.com/repository/pypi/simple/', name: '华为云镜像' },
  { id: 'https://mirrors.cloud.tencent.com/pypi/simple/', name: '腾讯云镜像' },
  { id: 'https://pypi.doubanio.com/simple/', name: '豆瓣镜像' },
  { id: 'https://pypi.org/simple/', name: 'PyPI 官方' }
]
const pypiIndex = ref('')
const pypiLoading = ref(false)
const composerUrl = ref('')
const composerLoading = ref(false)
const composerInstalling = ref(false)
const composerInstalled = ref(false)
const peclMirror = ref('')
const composerMirrorOptions = [
  { id: 'https://mirrors.aliyun.com/composer/', name: '阿里云镜像（首选）' },
  { id: 'https://mirrors.cloud.tencent.com/composer/', name: '腾讯云镜像' },
  { id: 'https://repo.huaweicloud.com/repository/php/', name: '华为云镜像' },
  { id: 'https://packagist.cn', name: 'Packagist CN' },
  { id: 'https://packagist.org', name: 'Packagist 官方' }
]
const peclOptions = [
  { id: 'https://pecl.php.net', name: 'PECL 官方' },
  { id: 'https://mirrors.aliyun.com/pecl/', name: '阿里云镜像' },
  { id: 'https://mirrors.tuna.tsinghua.edu.cn/pecl/', name: '清华 TUNA' }
]

const toSelectOptions = (list: Array<{ id: string; name: string }>) =>
  list.map((o) => ({ label: o.name, value: o.id }))
const registrySelectOptions = toSelectOptions(registryOptions)
const pypiSelectOptions = toSelectOptions(pypiOptions)
const composerSelectOptions = toSelectOptions(composerMirrorOptions)
const peclSelectOptions = toSelectOptions(peclOptions)
const rtModeOptions = [
  { value: 'common', label: '常用版本' },
  { value: 'lts', label: '仅 LTS' },
  { value: 'all', label: '全部版本' }
]
const rtSourceOptions = computed(() =>
  (rtLang.value?.sources || []).map((s: any) => ({ label: s.name, value: s.id }))
)
const rtInstalledOptions = computed(() =>
  rtInstalled.value.map((i: any) => ({ label: i.version, value: i.id }))
)

const defaultInstId = computed(() => {
  const d = rtInstalled.value.find((i) => i.is_default)
  return d ? d.id : undefined
})
const rtInstalled = computed(() => rtLang.value?.installed || [])
const filteredVersions = computed(() => {
  let list = rtVersions.value
  if (rtFilterMode.value === 'lts') list = list.filter((v) => v.lts)
  else if (rtFilterMode.value === 'common') {
    const newest = list[0]?.version
    list = list.filter((v) => v.lts || v.version === newest)
  }
  const f = rtFilter.value.trim().toLowerCase()
  if (!f) return list
  return list.filter((v) => v.version.toLowerCase().includes(f))
})

async function loadRuntimes() {
  try {
    runtimes.value = (await api.get('/runtimes')) as any
  } catch {
    runtimes.value = []
  }
}

// 抽屉打开期间刷新运行时列表后回填 rtLang，让「已安装」表跟着更新
async function reloadRuntimes() {
  await loadRuntimes()
  if (!rtDlg.value || !rtLang.value) return
  const fresh = runtimes.value.find((r: any) => r.key === rtLang.value.key)
  if (fresh) rtLang.value = fresh
}

function openRt(r: any) {
  rtLang.value = r
  rtSource.value = r.sources?.[0]?.id || ''
  rtVersions.value = []
  rtFilter.value = ''
  rtFilterMode.value = r.key === 'nodejs' ? 'common' : 'all'
  npmRegistry.value = ''
  rtDlg.value = true
  loadVersions()
  if (r.key === 'nodejs') loadRegistry()
  if (r.key === 'python') loadPypi()
  if (r.key === 'php') { loadComposerInfo(); loadPecl() }
}

async function loadRegistry() {
  regLoading.value = true
  try {
    const d: any = await api.get('/runtimes/nodejs/registry')
    npmRegistry.value = d.registry || ''
  } finally {
    regLoading.value = false
  }
}

async function saveRegistry(val: string) {
  await api.post('/runtimes/nodejs/registry', { registry: val })
  toast.success('npm registry 已设置')
}

async function loadPypi() {
  pypiLoading.value = true
  try {
    const d: any = await api.get('/runtimes/python/pypi')
    pypiIndex.value = d.index_url || ''
  } finally {
    pypiLoading.value = false
  }
}

async function savePypi(val: string) {
  await api.post('/runtimes/python/pypi', { index_url: val })
  toast.success('pip 源已设置，pip install 将走该镜像')
}

async function setDefaultById(id: number) {
  await setDefault({ id })
}

async function loadVersions() {
  if (!rtLang.value) return
  rtLoading.value = true
  try {
    rtVersions.value = (await api.get(`/runtimes/${rtLang.value.key}/versions`, { params: { source: rtSource.value }, timeout: 60000 })) as any
  } finally {
    rtLoading.value = false
  }
}

async function installVer(row: any) {
  installingVer.value = row.version
  try {
    // PHP 经发行版仓库安装（含仓库配置与 apt-get update），服务端上限 30 分钟
    const timeout = rtLang.value.key === 'php' ? 1800000 : 900000
    const d: any = await api.post(`/runtimes/${rtLang.value.key}/install`, { version: row.version, source: rtSource.value }, { timeout })
    toast.success('安装完成，软链: ' + (d.links || []).join(', '))
    await reloadRuntimes()
  } finally {
    installingVer.value = ''
  }
}

async function setDefault(row: any) {
  await api.post(`/runtimes/${rtLang.value.key}/set-default`, { instance_id: row.id })
  toast.success('已设为默认')
  await reloadRuntimes()
}

async function rmRuntime(row: any) {
  try {
    await confirmBox({
      title: '卸载运行时',
      content: `确认卸载 ${rtLang.value?.name || ''} ${row.version}？对应软链将移除。`,
      okText: '卸载',
      cancelText: '取消',
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/runtimes/${row.id}`)
  toast.success('已卸载')
  await reloadRuntimes()
}

async function loadComposerInfo() {
  composerLoading.value = true
  try {
    const d: any = await api.get('/runtimes/php/composer')
    composerInstalled.value = !!d.installed
    composerUrl.value = d.url || ''
  } finally {
    composerLoading.value = false
  }
}

async function saveComposer(val: string) {
  await api.post('/runtimes/php/composer', { url: val })
  toast.success('Composer 源已设置')
}

async function installComposer() {
  composerInstalling.value = true
  try {
    await api.post('/runtimes/php/composer/install', {}, { timeout: 900000 })
    toast.success('Composer 已安装')
    composerInstalled.value = true
  } finally {
    composerInstalling.value = false
  }
}

async function loadPecl() {
  try {
    const d: any = await api.get('/runtimes/php/pecl')
    peclMirror.value = d.mirror || ''
  } catch {
    peclMirror.value = ''
  }
}

async function savePecl(val: string) {
  await api.post('/runtimes/php/pecl', { mirror: val })
  toast.success('PECL 镜像已设置')
}

onMounted(() => loadAll())
</script>

<style scoped>
/* 目录卡片：发丝线 + 色调阶梯，不加阴影；主色只出现在按钮上 */
.store-card {
  display: flex;
  flex-direction: column;
  gap: var(--ui-s2);
  min-width: 0;
  padding: var(--ui-s3);
  border: 1px solid var(--ui-line);
  border-radius: var(--ui-r-md);
  background: var(--ui-panel);
}
.store-card:hover { border-color: var(--ui-line-strong); }
.store-card__top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--ui-s2);
}
.store-card__avatar {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: grid;
  place-items: center;
  border-radius: var(--ui-r-sm);
  background: var(--ui-sunken);
  color: var(--ui-ink-2);
  font-size: var(--ui-fs-16);
  font-weight: 600;
  line-height: 1;
}
.store-card__title {
  display: flex;
  align-items: baseline;
  gap: 6px;
  min-width: 0;
}
.store-card__title b {
  min-width: 0;
  font-size: var(--ui-fs-14);
  font-weight: 600;
}
.store-card__ver {
  flex: 0 0 auto;
  font-size: var(--ui-fs-11);
  color: var(--ui-ink-3);
}
.store-card__desc {
  margin: 0;
  min-height: 38px;
  font-size: var(--ui-fs-12);
  line-height: 1.6;
  color: var(--ui-ink-2);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.store-card__foot {
  display: flex;
  align-items: center;
  gap: var(--ui-s2);
  margin-top: auto;
  padding-top: var(--ui-s1);
}
.store-card__foot > :first-child { flex: 1 1 0; min-width: 0; }
.store-card__foot--wrap { flex-wrap: wrap; }
.store-card__foot--wrap > :first-child { flex: 0 0 auto; }

/* 表单分区标题 */
.store-sec {
  display: flex;
  flex-direction: column;
  gap: var(--ui-s3);
  min-width: 0;
}
.store-sec__title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--ui-s2);
  padding-bottom: 6px;
  border-bottom: 1px solid var(--ui-line);
  font-size: var(--ui-fs-12);
  font-weight: 600;
  color: var(--ui-ink-3);
}
.store-subhead {
  font-size: var(--ui-fs-12);
  font-weight: 600;
  color: var(--ui-ink-3);
  padding-bottom: 6px;
  border-bottom: 1px solid var(--ui-line);
}
.store-url { display: block; max-width: 100%; }
</style>
