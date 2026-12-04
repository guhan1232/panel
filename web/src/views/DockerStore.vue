<template>
  <div class="ui-page">
    <!-- 引擎状态条：安装结论 + 全局动作 -->
    <section class="ui-panel">
      <div class="ui-panel__body ui-panel__body--dense">
        <div class="ui-row ui-row--between">
          <div class="ui-row">
            <UiStatusPill
              :label="docker.installed ? '引擎 已安装' : '引擎 未安装'"
              :tone="docker.installed ? 'ok' : 'danger'"
              :pulse="!!docker.installed"
            />
            <UiStatusPill
              :label="docker.compose ? 'compose 就绪' : 'compose 缺失'"
              :tone="docker.compose ? 'ok' : 'warn'"
              :dot="false"
            />
            <span class="ui-hint">
              模板 {{ templates.length }} · 编排实例 {{ apps.length }}
              <template v-if="!docker.installed"> · 先安装 Docker 才能部署模板与编排</template>
            </span>
          </div>
          <div class="ui-row ui-row--tight">
            <UiButton
              v-if="!docker.installed"
              type="primary"
              size="sm"
              :loading="installing"
              @click="installDocker"
            >
              安装 Docker
            </UiButton>
            <UiButton
              v-if="docker.installed"
              type="danger-ghost"
              size="sm"
              :loading="uninstalling"
              @click="uninstallDocker"
            >
              卸载 Docker
            </UiButton>
            <UiButton size="sm" :icon="Reload" :loading="loading" @click="refreshCurrent">刷新</UiButton>
          </div>
        </div>
      </div>
    </section>

    <UiTabs v-model:active-key="activeTab">
      <!-- ================= 应用商店 ================= -->
      <UiTabPane key="apps" tab="应用商店" :count="templates.length">
        <UiPanel
          title="容器模板"
          description="预设账号密码一键部署，部署时可为镜像选择加速源。"
          :icon="Shop"
          flush
        >
          <template #actions>
            <UiInput v-model="keyword" size="sm" clearable placeholder="搜索容器模板" style="width: 200px">
              <template #prefix><Search /></template>
            </UiInput>
            <UiSegmented v-model:value="sourceFilter" :options="sourceOptions" />
            <UiButton size="sm" :disabled="!docker.installed || !docker.compose" @click="openCustom">
              自定义 Compose
            </UiButton>
          </template>

          <div v-if="filteredTemplates.length" class="ui-grid ui-grid--auto dk-store">
            <article v-for="t in filteredTemplates" :key="t.key" class="ui-panel">
              <div class="ui-panel__body ui-panel__body--dense">
                <div class="ui-row">
                  <UiAvatar :text="t.name || '?'" />
                  <div class="ui-col ui-col--tight ui-grow">
                    <div class="ui-row ui-row--tight">
                      <b class="ui-truncate">{{ t.name }}</b>
                      <UiChip v-if="t.version" mono>v{{ t.version }}</UiChip>
                    </div>
                    <span class="ui-hint ui-mono ui-truncate">{{ t.key }}</span>
                  </div>
                </div>
                <p class="ui-hint dk-store__desc">{{ t.desc }}</p>
                <div class="ui-row ui-row--between">
                  <UiStatusPill
                    :label="t.source === 'remote' ? '镜像源' : '内置'"
                    :tone="t.source === 'remote' ? 'warn' : 'neutral'"
                    :dot="false"
                  />
                  <UiButton
                    type="primary"
                    size="sm"
                    :disabled="!docker.installed || !docker.compose"
                    @click="openInstall(t)"
                  >
                    部署
                  </UiButton>
                </div>
              </div>
            </article>
          </div>
          <UiEmpty
            v-else
            compact
            title="没有匹配的模板"
            description="试试更换关键词，或把来源筛选切回「全部」。"
          />
        </UiPanel>
      </UiTabPane>

      <!-- ================= 总览 ================= -->
      <UiTabPane key="overview" tab="总览">
        <UiEmpty
          v-if="overview && overview.installed === false"
          compact
          title="Docker 未安装"
          description="到「应用商店」一键安装 Docker 后使用全部功能。"
        />
        <div v-else class="ui-col">
          <div class="ui-grid ui-grid--3">
            <UiStatCard dense label="运行中容器" :value="overview?.running ?? '-'" tone="ok" :icon="BoxFill" />
            <UiStatCard dense label="已停止容器" :value="overview?.stopped ?? '-'" tone="neutral" :icon="Box" />
            <UiStatCard dense label="本地镜像" :value="overview?.images ?? '-'" tone="primary" :icon="CoinFill" />
            <UiStatCard dense label="服务器版本" text :value="srvVersion" tone="neutral" :icon="CloudServerOutlined" />
            <UiStatCard dense label="存储驱动" text :value="overview?.info?.Driver || '-'" tone="neutral" :icon="Memo" />
            <UiStatCard
              dense
              label="容器根目录"
              text
              :value="overview?.info?.DockerRootDir || '-'"
              tone="neutral"
              :icon="Folder"
            />
          </div>

          <UiPanel title="容器资源快照" description="docker stats 实时采样" :icon="Odometer" flush>
            <template #actions>
              <UiButton size="sm" :icon="Reload" :loading="ovLoading" @click="loadOverview">刷新</UiButton>
            </template>
            <UiTable
              :data="statsRows"
              :loading="ovLoading"
              :row-key="statKey"
              empty-title="暂无采样数据"
              empty-description="容器全部停止时没有实时资源占用。"
            >
              <UiColumn label="容器" min-width="180">
                <template #default="{ row }"><b>{{ row.Name }}</b></template>
              </UiColumn>
              <UiColumn label="CPU" width="100" align="right">
                <template #default="{ row }"><span class="ui-mono">{{ row.CPUPerc }}</span></template>
              </UiColumn>
              <UiColumn label="内存" width="170">
                <template #default="{ row }">
                  <span class="ui-mono">{{ row.MemUsage }} / {{ row.MemPerc }}</span>
                </template>
              </UiColumn>
              <UiColumn label="网络 I/O" min-width="160">
                <template #default="{ row }"><span class="ui-mono">{{ row.NetIO }}</span></template>
              </UiColumn>
              <UiColumn label="磁盘 I/O" min-width="160">
                <template #default="{ row }"><span class="ui-mono">{{ row.BlockIO }}</span></template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <UiPanel title="容器拓扑" description="compose 依赖关系" :icon="Shop">
            <template #actions>
              <span class="ui-hint">共 {{ topology.length }} 个编排项目</span>
            </template>
            <div v-if="topology.length" class="dk-topo">
              <div v-for="g in topology" :key="g.app" class="dk-topo__group">
                <div class="dk-topo__head">
                  <b class="ui-truncate">{{ g.app }}</b>
                  <span class="ui-hint ui-mono ui-truncate">{{ g.app_key }}</span>
                  <span class="ui-grow"></span>
                  <UiStatusPill :label="`${g.containers.length} 个容器`" tone="neutral" :dot="false" />
                </div>
                <div class="dk-topo__rows">
                  <div v-for="c in g.containers" :key="c.name" class="dk-topo__row">
                    <UiStatusPill
                      :label="stateLabel(c.state)"
                      :tone="topoTone(c.state)"
                      :pulse="c.state === 'running'"
                    />
                    <b class="ui-mono ui-truncate">{{ c.name }}</b>
                    <span class="ui-muted ui-mono ui-truncate ui-grow">{{ c.image }}</span>
                    <span v-if="c.depends && c.depends.length" class="ui-hint">
                      → 依赖 {{ c.depends.join(', ') }}
                    </span>
                  </div>
                </div>
              </div>
            </div>
            <UiEmpty v-else compact title="没有编排项目" description="在「应用商店」部署模板后这里会出现依赖关系。" />
          </UiPanel>
        </div>
      </UiTabPane>

      <!-- ================= 容器 ================= -->
      <UiTabPane key="containers" tab="容器" :count="ctRows.length">
        <UiPanel
          title="容器列表"
          description="全量容器：启停/重启/终端/日志/删除；发布端口的容器即建站类应用"
          :icon="BoxFill"
          flush
        >
          <template #actions>
            <UiButton size="sm" :icon="Reload" :loading="ctLoading" @click="loadContainers">刷新</UiButton>
          </template>

          <UiEmpty
            v-if="containers && containers.installed === false"
            compact
            title="Docker 未安装"
            description="先安装 Docker。"
          />
          <template v-else>
            <UiTable
              :data="ctRows"
              :loading="ctLoading"
              row-key="Names"
              empty-title="没有容器"
              empty-description="先部署 Compose 应用或 docker run。"
            >
              <UiColumn label="名称" min-width="170">
                <template #default="{ row }">
                  <button type="button" class="ui-link dk-name" @click="openCtDetail(row)">{{ row.Names }}</button>
                </template>
              </UiColumn>
              <UiColumn label="镜像" min-width="200">
                <template #default="{ row }"><span class="ui-mono">{{ row.Image }}</span></template>
              </UiColumn>
              <UiColumn label="状态" width="110">
                <template #default="{ row }">
                  <UiStatusPill
                    :label="stateLabel(row.State)"
                    :tone="stateTone(row.State)"
                    :pulse="row.State === 'running'"
                  />
                </template>
              </UiColumn>
              <UiColumn label="端口（站点入口）" min-width="200">
                <template #default="{ row }">
                  <span class="ui-mono ui-truncate">{{ row.Ports || '-' }}</span>
                </template>
              </UiColumn>
              <UiColumn label="操作" width="270" align="right" fixed="right">
                <template #default="{ row }">
                  <UiButton type="text" size="sm" @click="openCtDetail(row)">详情</UiButton>
                  <UiButton
                    v-if="row.State !== 'running'"
                    type="text"
                    size="sm"
                    @click="ctAct(row, 'start')"
                  >
                    启动
                  </UiButton>
                  <UiButton v-else type="text" size="sm" @click="ctAct(row, 'stop')">停止</UiButton>
                  <UiButton type="text" size="sm" @click="ctAct(row, 'restart')">重启</UiButton>
                  <UiButton type="text" size="sm" @click="ctLogs(row)">日志</UiButton>
                  <UiDropdown placement="bottomRight">
                    <UiButton type="text" size="sm" :icon="MoreFilled" aria-label="更多操作" />
                    <template #overlay>
                      <UiMenu>
                        <UiMenuItem
                          v-if="row.State === 'running'"
                          :icon="CodeOutlined"
                          @click="ctTerm(row)"
                        >
                          容器终端
                        </UiMenuItem>
                        <UiMenuItem :icon="Download" @click="downloadLogs(row)">下载全量日志</UiMenuItem>
                        <UiMenuDivider />
                        <UiMenuItem danger :icon="Delete" @click="ctRemove(row)">删除容器</UiMenuItem>
                      </UiMenu>
                    </template>
                  </UiDropdown>
                </template>
              </UiColumn>
            </UiTable>
            <UiAlert tone="neutral" class="ui-mt-4">
              如需域名与 HTTPS，可在「网站」模块为容器端口创建反向代理站点；也可在容器详情里直接创建。
            </UiAlert>
          </template>
        </UiPanel>
      </UiTabPane>

      <!-- ================= 镜像 ================= -->
      <UiTabPane key="images" tab="镜像" :count="imgRows.length">
        <div class="ui-col">
          <UiPanel title="本地镜像" description="docker images 全量镜像与清理" :icon="CoinFill" flush>
            <template #actions>
              <UiButton size="sm" type="danger-ghost" :icon="Delete" @click="pruneImages">清理未使用</UiButton>
              <UiButton size="sm" :icon="Reload" :loading="imgLoading" @click="loadImages">刷新</UiButton>
            </template>
            <UiTable
              :data="imgRows"
              :loading="imgLoading"
              :row-key="imgKey"
              empty-title="没有镜像"
              empty-description="部署应用或从下方搜索拉取。"
            >
              <UiColumn label="仓库" min-width="240">
                <template #default="{ row }"><span class="ui-mono">{{ row.Repository }}</span></template>
              </UiColumn>
              <UiColumn label="标签" width="130">
                <template #default="{ row }"><span class="ui-mono">{{ row.Tag }}</span></template>
              </UiColumn>
              <UiColumn label="大小" width="110" align="right">
                <template #default="{ row }"><span class="ui-mono">{{ row.Size }}</span></template>
              </UiColumn>
              <UiColumn label="创建于" width="150">
                <template #default="{ row }">{{ row.CreatedSince }}</template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <UiPanel title="线上镜像搜索" description="Docker Hub 搜索，一键拉取到本地" :icon="CloudServerOutlined">
            <UiToolbar>
              <UiInputSearch
                v-model="searchTerm"
                size="sm"
                placeholder="如 nginx / redis / postgres"
                style="width: 280px"
                :loading="searchLoading"
                @search="doSearch"
              />
              <template #note>拉取过程会在弹窗中输出进度</template>
            </UiToolbar>
            <UiTable
              :data="searchRows"
              :loading="searchLoading"
              :row-key="searchKey"
              empty-title="输入关键词搜索线上镜像"
            >
              <UiColumn label="镜像" min-width="220">
                <template #default="{ row }">
                  <b class="ui-mono">{{ row.name }}</b>
                  <p class="ui-hint">{{ row.description }}</p>
                </template>
              </UiColumn>
              <UiColumn label="Stars" width="100" align="right">
                <template #default="{ row }"><span class="ui-mono">{{ row.star_count }}</span></template>
              </UiColumn>
              <UiColumn label="官方" width="90">
                <template #default="{ row }">
                  <UiStatusPill v-if="row.official" label="OFFICIAL" tone="ok" :dot="false" />
                </template>
              </UiColumn>
              <UiColumn label="操作" width="110" align="right">
                <template #default="{ row }">
                  <UiButton
                    size="sm"
                    type="primary"
                    :loading="pulling === row.name"
                    @click="pullImage(row.name)"
                  >
                    拉取
                  </UiButton>
                </template>
              </UiColumn>
            </UiTable>
          </UiPanel>
        </div>
      </UiTabPane>

      <!-- ================= 编排 ================= -->
      <UiTabPane key="compose" tab="编排" :count="apps.length">
        <UiPanel
          title="已部署编排"
          description="Compose 实例：凭证/更新/备份/历史/编排编辑"
          :icon="Monitor"
          flush
        >
          <template #actions>
            <UiButton
              size="sm"
              :disabled="!docker.installed || !docker.compose"
              @click="openCustom"
            >
              部署自定义 Compose
            </UiButton>
            <UiButton size="sm" :icon="Reload" :loading="loading" @click="load">刷新</UiButton>
          </template>

          <UiTable
            :data="apps"
            :loading="loading"
            :row-key="appKey"
            empty-title="还没有编排应用"
            empty-description="在「应用商店」部署模板，或部署自定义 Compose。"
          >
            <UiColumn label="实例名" min-width="130">
              <template #default="{ row }"><b>{{ row.app.name }}</b></template>
            </UiColumn>
            <UiColumn label="应用" width="110">
              <template #default="{ row }"><span class="ui-mono">{{ row.app.app_key }}</span></template>
            </UiColumn>
            <UiColumn label="账号密码" width="100">
              <template #default="{ row }">
                <UiButton
                  v-if="presetKeys.includes(row.app.app_key)"
                  type="text"
                  size="sm"
                  @click="openCreds(row)"
                >
                  查看
                </UiButton>
                <span v-else class="ui-muted">—</span>
              </template>
            </UiColumn>
            <UiColumn label="状态" min-width="170">
              <template #default="{ row }"><span class="ui-mono ui-truncate">{{ row.status }}</span></template>
            </UiColumn>
            <UiColumn label="部署时间" width="160">
              <template #default="{ row }"><span class="ui-mono">{{ fmtTime(row.app.created_at) }}</span></template>
            </UiColumn>
            <UiColumn label="操作" width="250" align="right" fixed="right">
              <template #default="{ row }">
                <UiButton type="text" size="sm" @click="editCompose(row)">编排</UiButton>
                <UiButton
                  type="text"
                  size="sm"
                  :loading="upgrading === row.app.name"
                  @click="checkUpdate(row)"
                >
                  检查更新
                </UiButton>
                <UiButton type="text" size="sm" @click="viewLogs(row)">日志</UiButton>
                <UiDropdown placement="bottomRight">
                  <UiButton type="text" size="sm" :icon="MoreFilled" aria-label="更多操作" />
                  <template #overlay>
                    <UiMenu>
                      <UiMenuItem :icon="SaveOutlined" @click="openBackup(row)">数据备份</UiMenuItem>
                      <UiMenuItem :icon="HistoryOutlined" @click="openHistory(row)">更新历史</UiMenuItem>
                      <UiMenuDivider />
                      <UiMenuItem danger :icon="Delete" @click="uninstall(row)">卸载应用</UiMenuItem>
                    </UiMenu>
                  </template>
                </UiDropdown>
              </template>
            </UiColumn>
          </UiTable>
        </UiPanel>
      </UiTabPane>

      <!-- ================= 网络 ================= -->
      <UiTabPane key="networks" tab="网络" :count="netRows.length">
        <UiPanel title="Docker 网络" description="bridge/host/none 为内置网络不可删除" :icon="Connection" flush>
          <template #actions>
            <UiButton size="sm" type="primary" @click="netDlg = true">创建网络</UiButton>
            <UiButton size="sm" :icon="Reload" :loading="netLoading" @click="loadNetworks">刷新</UiButton>
          </template>
          <UiTable :data="netRows" :loading="netLoading" row-key="Name" empty-title="没有网络">
            <UiColumn label="名称" min-width="180">
              <template #default="{ row }"><b class="ui-mono">{{ row.Name }}</b></template>
            </UiColumn>
            <UiColumn label="驱动" width="120">
              <template #default="{ row }">{{ row.Driver }}</template>
            </UiColumn>
            <UiColumn label="范围" width="110">
              <template #default="{ row }">{{ row.Scope }}</template>
            </UiColumn>
            <UiColumn label="操作" width="150" align="right">
              <template #default="{ row }">
                <UiButton type="text" size="sm" @click="openNetMembers(row.Name)">成员</UiButton>
                <UiButton
                  v-if="!['bridge', 'host', 'none'].includes(row.Name)"
                  type="text"
                  size="sm"
                  class="ui-danger-text"
                  @click="delNetwork(row.Name)"
                >
                  删除
                </UiButton>
              </template>
            </UiColumn>
          </UiTable>
        </UiPanel>
      </UiTabPane>

      <!-- ================= 存储卷 ================= -->
      <UiTabPane key="volumes" tab="存储卷" :count="volRows.length">
        <UiPanel
          title="Docker 存储卷"
          description="数据卷列表与删除（删除前确认容器未使用）"
          :icon="MemoFill"
          flush
        >
          <template #actions>
            <UiButton size="sm" :icon="Reload" :loading="volLoading" @click="loadVolumes">刷新</UiButton>
          </template>
          <UiTable :data="volRows" :loading="volLoading" row-key="Name" empty-title="没有存储卷">
            <UiColumn label="名称" min-width="240">
              <template #default="{ row }"><b class="ui-mono">{{ row.Name }}</b></template>
            </UiColumn>
            <UiColumn label="驱动" width="110">
              <template #default="{ row }">{{ row.Driver }}</template>
            </UiColumn>
            <UiColumn label="操作" width="130" align="right">
              <template #default="{ row }">
                <UiButton type="text" size="sm" @click="openVolDetail(row.Name)">详情</UiButton>
                <UiButton type="text" size="sm" class="ui-danger-text" @click="delVolume(row.Name)">
                  删除
                </UiButton>
              </template>
            </UiColumn>
          </UiTable>
        </UiPanel>
      </UiTabPane>

      <!-- ================= 镜像仓库 ================= -->
      <UiTabPane key="registry" tab="镜像仓库">
        <UiPanel
          title="镜像仓库登录"
          description="docker login 私有仓库；凭据由本机 credential store 保存，面板不落库"
          :icon="CloudServerOutlined"
        >
          <UiForm class="dk-form">
            <UiFormItem label="仓库地址">
              <UiInput v-model="regForm.registry" placeholder="如 registry.cn-hangzhou.aliyuncs.com" />
            </UiFormItem>
            <UiFormItem label="用户名">
              <UiInput v-model="regForm.username" autocomplete="username" />
            </UiFormItem>
            <UiFormItem label="密码">
              <UiInputPassword v-model="regForm.password" autocomplete="current-password" />
            </UiFormItem>
          </UiForm>
          <UiAlert tone="neutral" class="dk-form">
            登录成功后即可从该仓库拉取私有镜像（配合「镜像」页直接输入完整镜像地址拉取）。
          </UiAlert>
          <template #footer>
            <UiButton type="primary" :loading="regLogining" @click="doLogin">登录仓库</UiButton>
          </template>
        </UiPanel>
      </UiTabPane>

      <!-- ================= 镜像源设置 ================= -->
      <UiTabPane key="settings" tab="镜像源设置">
        <UiPanel
          title="镜像源配置（daemon.json）"
          description="加速镜像源与私有仓库白名单"
          :icon="Setting"
        >
          <UiForm class="dk-form">
            <UiFormItem label="加速镜像源" help="每行一个，保存后重启 Docker 生效">
              <UiTextarea
                v-model="mirrorForm.registry_mirrors"
                :rows="5"
                class="ui-mono"
                placeholder="每行一个，如 https://docker.m.daocloud.io"
              />
              <div class="ui-col ui-col--tight ui-mt-2">
                <span class="ui-hint">常用源（时效性强，按可用性自行取舍）</span>
                <div class="ui-row ui-row--tight">
                  <UiButton
                    v-for="m in mirrorPresets"
                    :key="m"
                    size="sm"
                    type="ghost"
                    class="ui-mono"
                    @click="addPreset(m)"
                  >
                    {{ m }}
                  </UiButton>
                </div>
              </div>
            </UiFormItem>
            <UiFormItem label="私有仓库白名单">
              <UiTextarea
                v-model="mirrorForm.insecure_registries"
                :rows="3"
                class="ui-mono"
                placeholder="每行一个 HTTP 私有仓库，如 192.168.1.10:5000"
              />
            </UiFormItem>
            <UiFormItem v-if="mirrorInfo.live_mirrors && mirrorInfo.live_mirrors.length" label="当前生效">
              <div class="ui-row ui-row--tight">
                <UiStatusPill
                  v-for="m in mirrorInfo.live_mirrors"
                  :key="m"
                  :label="m"
                  tone="ok"
                  :dot="false"
                  mono
                />
              </div>
            </UiFormItem>
            <UiFormItem label="配置文件" help="其余配置项保持不变，修改前自动备份">
              <span class="ui-mono ui-secondary">{{ mirrorInfo.path }}</span>
            </UiFormItem>
          </UiForm>
          <template #footer>
            <UiButton type="primary" :loading="mirrorSaving" @click="saveMirrors">保存并重启 Docker</UiButton>
          </template>
        </UiPanel>
      </UiTabPane>
    </UiTabs>

    <!-- ================= 部署抽屉（安装选项） ================= -->
    <UiDrawer v-model:open="dlg" :title="`部署 ${cur?.name || ''}`" :width="'min(680px, 94vw)'">
      <UiForm>
        <UiPanel title="基本信息" dense>
          <UiFormItem label="实例名称">
            <UiInput v-model="instName" placeholder="如 my-redis" />
          </UiFormItem>
          <UiFormItem
            label="镜像源"
            help="部署时将 YAML 中的镜像改写为所选代理仓库拉取；也可在「镜像源设置」里设置全局 daemon.json 加速"
          >
            <UiSelect v-model="instMirror" :options="mirrorOptions" />
          </UiFormItem>
        </UiPanel>

        <UiPanel title="资源限制（可选）" description="对应用内每个容器生效（compose mem_limit/cpus）；留空不限制" dense>
          <div class="ui-grid ui-grid--2">
            <UiFormItem label="CPU 限额">
              <UiSelect v-model="instCpu" clearable placeholder="不限" :options="cpuSelectOptions" />
            </UiFormItem>
            <UiFormItem label="内存限额">
              <UiSelect v-model="instMem" clearable placeholder="不限" :options="memSelectOptions" />
            </UiFormItem>
          </div>
        </UiPanel>

        <UiCollapse>
          <UiCollapsePanel key="adv" title="高级选项">
            <div class="ui-grid ui-grid--2">
              <UiFormItem label="重启策略">
                <UiSelect v-model="instRestart" :options="restartOptions" />
              </UiFormItem>
              <UiFormItem label="网络模式">
                <UiSelect v-model="instNetwork" :options="networkModeOptions" />
              </UiFormItem>
            </div>
            <p class="ui-hint">
              host 模式下端口映射会被忽略（容器直接监听宿主端口）；其余按模板默认。
            </p>
          </UiCollapsePanel>
        </UiCollapse>

        <UiPanel v-if="(cur?.params || []).length" title="参数" dense>
          <UiFormItem v-for="p in cur?.params || []" :key="p.key" :label="p.label" :required="!!p.required">
            <UiInputPassword
              v-if="isSecretKey(p.key)"
              v-model="instParams[p.key]"
              :placeholder="p.def"
            />
            <UiInput v-else v-model="instParams[p.key]" :placeholder="p.def" />
            <div v-if="isSecretKey(p.key)" class="ui-row ui-row--tight">
              <UiButton type="text" size="sm" @click="instParams[p.key] = genPass()">随机生成</UiButton>
              <span v-if="p.required" class="ui-hint">（必填，已自动生成，可修改）</span>
            </div>
          </UiFormItem>
        </UiPanel>
      </UiForm>
      <template #footer>
        <UiButton @click="dlg = false">取消</UiButton>
        <UiButton type="primary" :loading="deploying" @click="deploy">部署（拉取镜像可能较慢）</UiButton>
      </template>
    </UiDrawer>

    <!-- ================= 日志弹窗 ================= -->
    <UiModal v-model:open="logDlg" :title="`日志 - ${logName}`" :width="860">
      <UiCodeBlock :content="logContent" :label="`${logName} / logs`" />
    </UiModal>

    <!-- ================= 拉取输出 ================= -->
    <UiModal v-model:open="pullDlg" :title="`拉取镜像 - ${pullImageName}`" :width="720" :show-footer="false">
      <UiCodeBlock :content="pullOutput" :label="`${pullImageName} / pull`" />
    </UiModal>

    <!-- ================= 编排编辑 ================= -->
    <UiModal v-model:open="composeDlg" :title="`编排编辑 - ${composeName}`" :width="860">
      <UiAlert tone="warn">保存后立即执行 docker compose up -d 应用变更，可能重建容器。</UiAlert>
      <UiTextarea v-model="composeContent" :rows="20" class="ui-mono" />
      <template #footer>
        <UiButton @click="composeDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="composeSaving" @click="saveCompose">保存并应用</UiButton>
      </template>
    </UiModal>

    <!-- ================= 账号密码 ================= -->
    <UiModal v-model:open="credDlg" :title="`账号密码 - ${credName}`" :width="640" :show-footer="false">
      <UiAlert tone="neutral">
        部署时预设的账号密码。修改密码会同步到应用内并写回面板记录；数据库密码仅更新面板记录与 compose，需重启容器生效。
      </UiAlert>
      <div class="ui-kv">
        <div v-for="it in credItems" :key="it.key" class="ui-kv__row">
          <span class="ui-kv__k">
            {{ it.label }}<span v-if="it.sensitive" class="ui-muted">（敏感）</span>
          </span>
          <span class="ui-kv__v ui-row ui-row--end">
            <span class="ui-mono">{{ it.sensitive && !credRevealed ? '••••••••••••' : it.value }}</span>
            <UiButton type="text" size="sm" @click="copyCred(it.value)">复制</UiButton>
            <UiButton type="text" size="sm" @click="openEditCred(it)">修改</UiButton>
          </span>
        </div>
        <div class="ui-kv__row">
          <span class="ui-kv__k">整体显示</span>
          <span class="ui-kv__v ui-row ui-row--end">
            <span class="ui-hint">{{ credRevealed ? '明文' : '打码' }}</span>
            <UiSwitch v-model:checked="credRevealed" size="sm" aria-label="明文显示敏感凭据" />
          </span>
        </div>
      </div>
    </UiModal>

    <!-- ================= 修改密码 ================= -->
    <UiModal
      v-model:open="credEditDlg"
      title="修改密码"
      ok-text="确定"
      cancel-text="取消"
      @ok="saveCred"
    >
      <UiForm>
        <UiFormItem :label="`${credEditItem.label}（新值）`">
          <UiInputPassword v-model="credEditValue" placeholder="输入新密码" />
          <div class="ui-row ui-row--tight ui-mt-2">
            <UiButton type="text" size="sm" @click="credEditValue = genPass()">随机生成</UiButton>
          </div>
        </UiFormItem>
      </UiForm>
    </UiModal>

    <!-- ================= 数据备份 ================= -->
    <UiModal v-model:open="backupDlg" :title="`数据备份 - ${backupName}`" :width="760" :show-footer="false">
      <UiToolbar>
        <span class="ui-hint">备份数据目录与存储卷；恢复前自动留存当前数据为回滚点。</span>
        <template #end>
          <UiButton type="primary" size="sm" :loading="backupCreating" @click="createBackup">
            立即备份
          </UiButton>
        </template>
      </UiToolbar>
      <UiTable
        :data="backupRows"
        :loading="backupLoading"
        row-key="file"
        empty-title="暂无备份"
        empty-description="点击「立即备份」创建第一个备份。"
      >
        <UiColumn label="文件" min-width="200">
          <template #default="{ row }"><span class="ui-mono">{{ row.file }}</span></template>
        </UiColumn>
        <UiColumn label="大小" width="100" align="right">
          <template #default="{ row }"><span class="ui-mono">{{ row.size_str }}</span></template>
        </UiColumn>
        <UiColumn label="时间" width="160">
          <template #default="{ row }"><span class="ui-mono">{{ row.time }}</span></template>
        </UiColumn>
        <UiColumn label="操作" width="230" align="right">
          <template #default="{ row }">
            <UiButton type="text" size="sm" @click="downloadBackup(row.file)">下载</UiButton>
            <UiButton
              v-if="s3Ready"
              type="text"
              size="sm"
              :loading="s3Uploading === row.file"
              @click="uploadBackup(row.file)"
            >
              上传 S3
            </UiButton>
            <UiButton type="text" size="sm" @click="restoreBackup(row)">恢复</UiButton>
            <UiButton type="text" size="sm" class="ui-danger-text" @click="deleteBackup(row.file)">
              删除
            </UiButton>
          </template>
        </UiColumn>
      </UiTable>
      <UiAlert tone="warn">恢复会停容器→替换数据→重启容器；恢复前自动留存当前数据（回滚点）。</UiAlert>
    </UiModal>

    <!-- ================= 检查更新输出 ================= -->
    <UiModal v-model:open="updateDlg" title="检查更新输出" :width="720" :show-footer="false">
      <UiCodeBlock :content="updateResult?.output || ''" :label="`${updateResult?.name} / upgrade`" />
    </UiModal>

    <!-- ================= 更新历史 ================= -->
    <UiModal v-model:open="historyDlg" :title="`更新历史 - ${historyName}`" :width="560" :show-footer="false">
      <UiTable
        :data="historyRows"
        :row-key="historyKey"
        empty-title="暂无更新记录"
        empty-description="点击「检查更新」后此处记录每次更新。"
      >
        <UiColumn label="时间" width="180">
          <template #default="{ row }"><span class="ui-mono">{{ row.at }}</span></template>
        </UiColumn>
        <UiColumn label="结果">
          <template #default="{ row }">
            <UiStatusPill :label="row.changed ? '已更新重建' : '已是最新'" :tone="row.changed ? 'ok' : 'neutral'" :dot="false" />
          </template>
        </UiColumn>
      </UiTable>
    </UiModal>

    <!-- ================= 自定义 Compose ================= -->
    <UiModal v-model:open="customDlg" title="部署自定义 Compose 应用" :width="860">
      <UiForm>
        <UiFormItem label="实例名称">
          <UiInput v-model="customName" placeholder="如 my-stack" />
        </UiFormItem>
        <UiFormItem label="Compose YAML">
          <UiTextarea
            v-model="customContent"
            :rows="16"
            class="ui-mono"
            placeholder='services:
  web:
    image: nginx:alpine
    ports:
      - "8080:80"'
          />
        </UiFormItem>
      </UiForm>
      <template #footer>
        <UiButton @click="customDlg = false">取消</UiButton>
        <UiButton type="primary" :loading="customDeploying" @click="deployCustom">部署</UiButton>
      </template>
    </UiModal>

    <!-- ================= 创建网络 ================= -->
    <UiModal
      v-model:open="netDlg"
      title="创建 Docker 网络"
      ok-text="创建"
      cancel-text="取消"
      @ok="createNetwork"
    >
      <UiForm>
        <UiFormItem label="网络名称" required>
          <UiInput v-model="netForm.name" placeholder="如 mynet" />
        </UiFormItem>
        <UiFormItem label="驱动">
          <UiSelect v-model="netForm.driver" :options="netDriverOptions" />
        </UiFormItem>
      </UiForm>
    </UiModal>

    <!-- ================= 容器详情抽屉 ================= -->
    <UiDrawer
      v-model:open="ctDetailDlg"
      :title="ctDetailName"
      :width="'min(980px, 96vw)'"
      wide
    >
      <UiTabs v-model:active-key="ctSection" tab-position="left">
        <UiTabPane v-for="s in ctSections" :key="s.key" :tab="s.label">
          <!-- 容器状态 -->
          <UiPanel v-if="s.key === 'status'" title="容器状态" dense>
            <div class="ui-kv">
              <div class="ui-kv__row">
                <span class="ui-kv__k">当前状态</span>
                <span class="ui-kv__v">
                  <UiStatusPill
                    :label="stateLabel(ctDetail?.status || '')"
                    :tone="stateTone(ctDetail?.status || '')"
                    :pulse="ctDetail?.status === 'running'"
                  />
                </span>
              </div>
              <div class="ui-kv__row">
                <span class="ui-kv__k">容器编排</span>
                <span class="ui-kv__v">
                  {{
                    ctDetail?.project
                      ? `${ctDetail.project}（该容器来自编排，如需管理请前往「编排」界面）`
                      : '独立容器'
                  }}
                </span>
              </div>
            </div>
            <div class="ui-row">
              <UiButton v-if="ctDetail?.status !== 'running'" @click="detailAct('start')">启动</UiButton>
              <UiButton v-else @click="detailAct('stop')">停止</UiButton>
              <UiButton @click="detailAct('restart')">重启</UiButton>
              <UiButton :icon="CodeOutlined" @click="ctTerm({ Names: ctDetailName })">容器终端</UiButton>
            </div>
          </UiPanel>

          <!-- 容器详情 -->
          <UiPanel v-else-if="s.key === 'info'" title="容器详情" dense>
            <UiDescriptions>
              <UiDescriptionsItem label="容器编排">{{ ctDetail?.project || '独立容器' }}</UiDescriptionsItem>
              <UiDescriptionsItem label="容器名称">
                <span class="ui-mono">{{ ctDetail?.name }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="容器 ID">
                <span class="ui-mono">{{ (ctDetail?.id || '').slice(0, 12) }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="使用的镜像">
                <span class="ui-mono">{{ ctDetail?.image }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="创建时间">
                <span class="ui-mono">{{ fmtTime(ctDetail?.created) }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="启动时间">
                <span class="ui-mono">{{ fmtTime(ctDetail?.started_at) }}</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="重启策略">{{ ctDetail?.restart_policy || '-' }}</UiDescriptionsItem>
              <UiDescriptionsItem label="端口">
                <span class="ui-row ui-row--tight">
                  <UiChip
                    v-for="p in ctDetail?.ports || []"
                    :key="`${p.container_port}-${p.host_port}`"
                    tone="ok"
                    mono
                  >
                    {{ p.host_port }} -&gt; {{ p.container_port }}
                  </UiChip>
                  <span v-if="!(ctDetail?.ports || []).length" class="ui-muted">--</span>
                </span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="IP">
                <UiChip v-if="ctDetail?.ip" tone="ok" mono>{{ ctDetail.ip }}</UiChip>
                <span v-else class="ui-muted">--</span>
              </UiDescriptionsItem>
              <UiDescriptionsItem label="IPv6">
                <span class="ui-mono">{{ ctDetail?.ip6 || '--' }}</span>
              </UiDescriptionsItem>
            </UiDescriptions>
          </UiPanel>

          <!-- 数据存储卷 -->
          <UiPanel v-else-if="s.key === 'mounts'" title="数据存储卷" flush>
            <UiTable
              :data="ctMounts"
              :loading="ctMountsLoading"
              :row-key="mountKey"
              empty-title="没有挂载"
              empty-description="该容器未声明任何数据卷挂载。"
            >
              <UiColumn label="类型" width="90">
                <template #default="{ row }">
                  <UiStatusPill :label="row.type" tone="info" :dot="false" />
                </template>
              </UiColumn>
              <UiColumn label="宿主源" min-width="220">
                <template #default="{ row }"><span class="ui-mono">{{ row.source }}</span></template>
              </UiColumn>
              <UiColumn label="容器目标" min-width="180">
                <template #default="{ row }"><span class="ui-mono">{{ row.destination }}</span></template>
              </UiColumn>
            </UiTable>
          </UiPanel>

          <!-- 实时监控 -->
          <UiPanel v-else-if="s.key === 'stats'" title="实时监控" description="容器资源快照（单次采样）" dense>
            <template #actions>
              <UiButton size="sm" :icon="Reload" @click="loadCtStats">刷新快照</UiButton>
            </template>
            <div v-if="ctStats && ctStats.Name" class="ui-grid ui-grid--3">
              <UiStatCard dense label="CPU" :value="ctStats.CPUPerc" tone="primary" />
              <UiStatCard dense label="内存" :value="ctStats.MemUsage" tone="ok" />
              <UiStatCard dense label="内存占比" :value="ctStats.MemPerc" tone="neutral" />
              <UiStatCard dense label="网络 I/O" :value="ctStats.NetIO" tone="primary" />
              <UiStatCard dense label="磁盘 I/O" :value="ctStats.BlockIO" tone="neutral" />
              <UiStatCard dense label="进程数" :value="ctStats.PIDs" tone="warn" />
            </div>
            <UiEmpty v-else compact title="暂无监控数据" description="点击刷新获取容器资源快照。" />
          </UiPanel>

          <!-- 容器日志 -->
          <UiPanel v-else-if="s.key === 'logs'" title="容器日志" flush>
            <template #actions>
              <UiButton size="sm" @click="loadCtLogs(100)">最近 100 行</UiButton>
              <UiButton size="sm" @click="loadCtLogs(500)">最近 500 行</UiButton>
              <UiButton size="sm" :icon="Download" @click="downloadLogs({ Names: ctDetailName })">
                下载全量
              </UiButton>
            </template>
            <UiCodeBlock :content="ctLogContent || '暂无日志'" :label="`${ctDetailName} / logs`" />
          </UiPanel>

          <!-- 反向代理 -->
          <UiPanel v-else-if="s.key === 'proxy'" title="反向代理" dense>
            <UiAlert tone="neutral">
              为该容器发布端口创建域名反代站点（自动在「网站」模块生成 proxy 站点，绑定域名即可访问）。
            </UiAlert>
            <UiForm layout="inline">
              <UiFormItem label="域名" class="ui-grow">
                <UiInput v-model="rpDomain" placeholder="域名，如 halo.example.com" />
              </UiFormItem>
              <UiFormItem label="端口">
                <UiSelect v-model="rpPort" :options="rpPortOptions" placeholder="端口" style="width: 140px" />
              </UiFormItem>
              <UiFormItem label="&nbsp;">
                <UiButton type="primary" :loading="rpCreating" @click="createReverseProxy">创建反代</UiButton>
              </UiFormItem>
            </UiForm>
            <p v-if="rpUpstream" class="ui-hint">目标：<span class="ui-mono">{{ rpUpstream }}</span></p>
            <p class="ui-hint">创建后可在「网站」模块管理该站点（HTTPS/证书/域名）。</p>
          </UiPanel>

          <!-- 容器终端 -->
          <UiPanel v-else title="容器终端" dense>
            <UiAlert tone="neutral">容器终端在「终端」页面打开（独立标签，支持多容器并行）。</UiAlert>
            <div class="ui-row">
              <UiButton type="primary" :icon="CodeOutlined" @click="ctTerm({ Names: ctDetailName })">
                打开容器终端
              </UiButton>
            </div>
          </UiPanel>
        </UiTabPane>
      </UiTabs>
    </UiDrawer>

    <!-- ================= 网络成员 ================= -->
    <UiModal
      v-model:open="netMembersDlg"
      :title="`网络成员 - ${netMembersName}`"
      :width="640"
      :show-footer="false"
    >
      <UiTable
        :data="netMembers"
        :loading="netMembersLoading"
        row-key="name"
        empty-title="该网络没有运行中的成员容器"
      >
        <UiColumn label="容器" min-width="180">
          <template #default="{ row }"><b class="ui-mono">{{ row.name }}</b></template>
        </UiColumn>
        <UiColumn label="IP" width="160">
          <template #default="{ row }"><span class="ui-mono">{{ row.ip || '-' }}</span></template>
        </UiColumn>
      </UiTable>
    </UiModal>

    <!-- ================= 存储卷详情 ================= -->
    <UiModal
      v-model:open="volDetailDlg"
      :title="`存储卷 - ${volDetailName}`"
      :width="720"
      :show-footer="false"
    >
      <UiDescriptions v-if="volDetail">
        <UiDescriptionsItem label="挂载点">
          <span class="ui-mono">{{ volDetail.mountpoint }}</span>
        </UiDescriptionsItem>
        <UiDescriptionsItem label="驱动">{{ volDetail.driver }}</UiDescriptionsItem>
        <UiDescriptionsItem label="占用容器">
          <span class="ui-row ui-row--tight">
            <UiChip v-for="c in volDetail.containers || []" :key="c" mono>{{ c }}</UiChip>
            <span v-if="!(volDetail.containers || []).length" class="ui-muted">无（可安全删除）</span>
          </span>
        </UiDescriptionsItem>
      </UiDescriptions>
      <UiEmpty v-else compact title="暂无存储卷详情" description="读取失败或该存储卷已被移除。" />
    </UiModal>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { toast, confirmBox } from '../ui/feedback'
import {
  Box,
  BoxFill,
  CloudServerOutlined,
  CodeOutlined,
  CoinFill,
  Connection,
  Delete,
  Download,
  Folder,
  HistoryOutlined,
  Memo,
  MemoFill,
  Monitor,
  MoreFilled,
  Odometer,
  Reload,
  SaveOutlined,
  Search,
  Setting,
  Shop
} from '../ui/icons'
import api from '../api'
import { fmtTime } from '../utils'

const router = useRouter()

type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral'

const docker = ref<any>({})
const templates = ref<any[]>([])
const apps = ref<any[]>([])
const loading = ref(false)
const installing = ref(false)
const dlg = ref(false)
const deploying = ref(false)
const cur = ref<any>(null)
const instName = ref('')
const instMirror = ref('auto')
const instParams = reactive<Record<string, string>>({})
const instCpu = ref<string | undefined>(undefined)
const instMem = ref<string | undefined>(undefined)
const instRestart = ref('')
const instNetwork = ref('')
const cpuOptions = ['0.5', '1', '2', '4']
const memOptions = ['64m', '128m', '256m', '512m', '1g', '2g']
const logDlg = ref(false)
const logName = ref('')
const logContent = ref('')

const activeTab = ref('apps')

const containers = ref<any>({})
const images = ref<any>({})
const ctLoading = ref(false)
const imgLoading = ref(false)
const composeDlg = ref(false)
const composeName = ref('')
const composeContent = ref('')
const composeSaving = ref(false)
const customDlg = ref(false)
const customName = ref('')
const customContent = ref('')
const customDeploying = ref(false)
const overview = ref<any>(null)
const netRows = ref<any[]>([])
const netLoading = ref(false)
const netDlg = ref(false)
const netForm = reactive({ name: '', driver: 'bridge' })
const volRows = ref<any[]>([])
const volLoading = ref(false)
const searchTerm = ref('')
const searchRows = ref<any[]>([])
const searchLoading = ref(false)
const pulling = ref('')
const pullDlg = ref(false)
const pullImageName = ref('')
const pullOutput = ref('')
const regForm = reactive({ registry: '', username: '', password: '' })
const regLogining = ref(false)

// ---- 预设凭证 ----
const presetKeys = ['wordpress', 'halo', 'typecho', 'new-api', 'sub2api', 'discuz', 'flarum']
const credDlg = ref(false)
const credName = ref('')
const credItems = ref<any[]>([])
const credRevealed = ref(false)
const credEditDlg = ref(false)
const credEditItem = ref<any>({})
const credEditValue = ref('')

// genPass 随机强密码（16 位字母数字，与后端 GenPass 字符集一致）。
function genPass() {
  const chars = 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789'
  let s = ''
  const arr = new Uint8Array(16)
  crypto.getRandomValues(arr)
  for (let i = 0; i < 16; i++) s += chars[arr[i] % chars.length]
  return s
}

async function openCreds(row: any) {
  credName.value = row.app.name
  credRevealed.value = false
  try {
    const d: any = await api.get('/apps/docker/credentials', { params: { name: row.app.name, reveal: '1' } })
    credItems.value = d.items || []
    credDlg.value = true
  } catch {
    toast.warning('该实例暂无预设凭证记录')
  }
}

function openEditCred(it: any) {
  credEditItem.value = it
  credEditValue.value = ''
  credEditDlg.value = true
}

async function saveCred() {
  const v = credEditValue.value
  if (!v) {
    toast.warning('请输入新密码')
    return
  }
  try {
    await api.put(
      '/apps/docker/credentials',
      { name: credName.value, key: credEditItem.value.key, value: v },
      { timeout: 120000 }
    )
    toast.success('密码已修改并生效')
    credEditDlg.value = false
    // 刷新凭证显示
    const d: any = await api.get('/apps/docker/credentials', { params: { name: credName.value, reveal: '1' } })
    credItems.value = d.items || []
  } catch (e: any) {
    toast.error(e?.message || '修改失败')
  }
}

function copyCred(v: string) {
  navigator.clipboard.writeText(v).then(() => toast.success('已复制'))
}

/* ---- 表格行键：后端返回的行没有统一 id，显式给键避免重复 key 警告 ---- */
const statKey = (r: any, i: number) => r?.Name ?? i
const imgKey = (r: any, i: number) => `${r?.Repository ?? ''}:${r?.Tag ?? ''}:${i}`
const searchKey = (r: any, i: number) => r?.name ?? i
const appKey = (r: any, i: number) => r?.app?.id ?? r?.app?.name ?? i
const historyKey = (r: any, i: number) => `${r?.at ?? ''}:${i}`
const mountKey = (r: any, i: number) => `${r?.source ?? ''}:${r?.destination ?? ''}:${i}`

const ctRows = computed<any[]>(() => (Array.isArray(containers.value) ? containers.value : []))
const imgRows = computed<any[]>(() => (Array.isArray(images.value) ? images.value : []))
const srvVersion = computed(() => {
  try {
    return overview.value?.version?.Server?.Version || overview.value?.info?.ServerVersion || '-'
  } catch {
    return '-'
  }
})

const STATE_LABEL: Record<string, string> = {
  running: '运行中',
  exited: '已退出',
  paused: '已暂停',
  created: '已创建',
  restarting: '重启中',
  dead: '异常'
}

function stateLabel(st: string) {
  return STATE_LABEL[st] || st
}

function stateTone(st: string): Tone {
  if (st === 'running') return 'ok'
  if (st === 'exited' || st === 'dead') return 'danger'
  if (st === 'paused' || st === 'created' || st === 'restarting') return 'warn'
  return 'neutral'
}

// 拓扑沿用旧语义：running=正常，unknown=中性，其余=异常
function topoTone(st: string): Tone {
  if (st === 'running') return 'ok'
  if (st === 'unknown') return 'neutral'
  return 'danger'
}

async function loadContainers() {
  ctLoading.value = true
  try {
    containers.value = (await api.get('/apps/docker/containers')) as any
  } catch {
    containers.value = []
  } finally {
    ctLoading.value = false
  }
}

async function loadImages() {
  imgLoading.value = true
  try {
    images.value = (await api.get('/apps/docker/images')) as any
  } catch {
    images.value = []
  } finally {
    imgLoading.value = false
  }
}

const topology = ref<any[]>([])
const statsRows = ref<any[]>([])
const ovLoading = ref(false)

async function loadOverview() {
  ovLoading.value = true
  overview.value = null
  try {
    overview.value = await api.get('/apps/docker/overview')
    topology.value = overview.value?.topology || []
  } catch {
    overview.value = { installed: false }
    topology.value = []
  }
  try {
    statsRows.value = (await api.get('/apps/docker/stats')) as any
  } catch {
    statsRows.value = []
  } finally {
    ovLoading.value = false
  }
}

async function loadNetworks() {
  netLoading.value = true
  try {
    netRows.value = (await api.get('/apps/docker/networks')) as any
  } catch {
    netRows.value = []
  } finally {
    netLoading.value = false
  }
}

async function createNetwork() {
  if (!netForm.name) {
    toast.warning('请填写网络名称')
    return
  }
  await api.post('/apps/docker/networks', { name: netForm.name, driver: netForm.driver })
  toast.success('网络已创建')
  netDlg.value = false
  netForm.name = ''
  loadNetworks()
}

async function delNetwork(name: string) {
  try {
    await confirmBox({ title: '删除网络', content: `确认删除网络「${name}」？`, okText: '删除', danger: true })
  } catch {
    return
  }
  await api.delete(`/apps/docker/networks/${encodeURIComponent(name)}`)
  toast.success('已删除')
  loadNetworks()
}

async function loadVolumes() {
  volLoading.value = true
  try {
    volRows.value = (await api.get('/apps/docker/volumes')) as any
  } catch {
    volRows.value = []
  } finally {
    volLoading.value = false
  }
}

async function delVolume(name: string) {
  try {
    await confirmBox({
      title: '删除存储卷',
      content: `确认删除存储卷「${name}」？数据不可恢复！`,
      okText: '删除',
      danger: true
    })
  } catch {
    return
  }
  await api.delete(`/apps/docker/volumes/${encodeURIComponent(name)}`)
  toast.success('已删除')
  loadVolumes()
}

async function doSearch() {
  if (!searchTerm.value.trim()) return
  searchLoading.value = true
  try {
    searchRows.value = (await api.get('/apps/docker/search', { params: { term: searchTerm.value.trim() } })) as any
  } catch {
    searchRows.value = []
  } finally {
    searchLoading.value = false
  }
}

async function pullImage(name: string) {
  pullImageName.value = name
  pullOutput.value = '开始拉取…'
  pullDlg.value = true
  pulling.value = name
  try {
    const d: any = await api.post('/apps/docker/pull', { image: name }, { timeout: 920000 })
    pullOutput.value = d.output || '拉取完成'
    toast.success('拉取完成')
  } catch (e: any) {
    pullOutput.value = e?.message || '拉取失败'
  } finally {
    pulling.value = ''
    loadImages()
  }
}

async function doLogin() {
  if (!regForm.registry || !regForm.username || !regForm.password) {
    toast.warning('请填写完整')
    return
  }
  regLogining.value = true
  try {
    await api.post('/apps/docker/login', { ...regForm }, { timeout: 90000 })
    toast.success('仓库登录成功')
    regForm.password = ''
  } finally {
    regLogining.value = false
  }
}

async function switchTab(k: string | number) {
  if (k === 'containers') await loadContainers()
  else if (k === 'images') await loadImages()
  else if (k === 'overview') await loadOverview()
  else if (k === 'networks') await loadNetworks()
  else if (k === 'volumes') await loadVolumes()
}

async function ctAct(row: any, action: string) {
  await api.post(`/apps/docker/containers/${encodeURIComponent(row.Names)}/${action}`)
  toast.success('已' + (action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'))
  loadContainers()
}

async function ctRemove(row: any) {
  try {
    await confirmBox({
      title: '删除容器',
      content: `确认删除容器「${row.Names}」？（数据卷不受影响）`,
      okText: '删除',
      danger: true
    })
  } catch {
    return
  }
  await api.post(`/apps/docker/containers/${encodeURIComponent(row.Names)}/remove?force=1`)
  toast.success('已删除')
  loadContainers()
}

async function ctLogs(row: any) {
  const d: any = await api.get(`/apps/docker/containers/${encodeURIComponent(row.Names)}/logs`, { params: { tail: 300 } })
  logName.value = row.Names
  logContent.value = d.logs
  logDlg.value = true
}

// ctTerm 跳转终端页并自动开容器终端标签
function ctTerm(row: any) {
  router.push({ path: '/terminal', query: { container: row.Names } })
}

// ---- 容器详情抽屉（左侧分区导航 + 右侧内容） ----
const ctDetailDlg = ref(false)
const ctDetailName = ref('')
const ctSection = ref('status')
const ctSections = [
  { key: 'status', label: '容器状态' },
  { key: 'info', label: '容器详情' },
  { key: 'mounts', label: '数据存储卷' },
  { key: 'stats', label: '实时监控' },
  { key: 'logs', label: '容器日志' },
  { key: 'proxy', label: '反向代理' },
  { key: 'term', label: '容器终端' }
]
const ctDetail = ref<any>(null)
const ctMounts = ref<any[]>([])
const ctMountsLoading = ref(false)
const ctStats = ref<any>(null)
const ctLogContent = ref('')
const rpDomain = ref('')
const rpPort = ref<number | undefined>(undefined)
const rpPorts = ref<number[]>([])
const rpUpstream = ref('')
const rpCreating = ref(false)

const rpPortOptions = computed(() => rpPorts.value.map((p) => ({ label: String(p), value: p })))

async function openCtDetail(row: any) {
  ctDetailName.value = row.Names
  ctSection.value = 'status'
  ctDetail.value = null
  ctMounts.value = []
  ctStats.value = null
  ctLogContent.value = ''
  rpDomain.value = ''
  rpPort.value = undefined
  rpPorts.value = []
  rpUpstream.value = ''
  ctDetailDlg.value = true
  // 详情 + 反代端口预览并行拉
  try {
    ctDetail.value = (await api.get(`/apps/docker/containers/${encodeURIComponent(row.Names)}/detail`)) as any
  } catch { /* 详情失败不阻断 */ }
  try {
    const pv: any = await api.get(`/apps/docker/containers/${encodeURIComponent(row.Names)}/reverse-proxy/preview`)
    rpPorts.value = pv.ports || []
    rpUpstream.value = pv.upstream || ''
    if (rpPorts.value.length) rpPort.value = rpPorts.value[0]
  } catch { /* 未发布端口 */ }
}

async function detailAct(action: string) {
  await api.post(`/apps/docker/containers/${encodeURIComponent(ctDetailName.value)}/${action}`)
  toast.success('已' + (action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'))
  try {
    ctDetail.value = (await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName.value)}/detail`)) as any
  } catch { /* ignore */ }
  loadContainers()
}

watch(() => ctSection.value, async (s) => {
  if (s === 'mounts') {
    ctMountsLoading.value = true
    try {
      ctMounts.value = (await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName.value)}/mounts`)) as any[]
    } catch {
      ctMounts.value = []
    } finally {
      ctMountsLoading.value = false
    }
  } else if (s === 'stats') {
    loadCtStats()
  } else if (s === 'logs' && !ctLogContent.value) {
    loadCtLogs(300)
  }
})

async function loadCtStats() {
  try {
    ctStats.value = (await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName.value)}/stats`)) as any
  } catch {
    ctStats.value = null
  }
}

async function loadCtLogs(tail: number) {
  try {
    const d: any = await api.get(`/apps/docker/containers/${encodeURIComponent(ctDetailName.value)}/logs`, { params: { tail } })
    ctLogContent.value = d.logs
  } catch {
    ctLogContent.value = ''
  }
}

async function createReverseProxy() {
  if (!rpDomain.value.trim()) {
    toast.warning('请填写域名')
    return
  }
  if (!rpPort.value) {
    toast.warning('容器未发布端口，无法反代')
    return
  }
  rpCreating.value = true
  try {
    const d: any = await api.post(
      `/apps/docker/containers/${encodeURIComponent(ctDetailName.value)}/reverse-proxy`,
      { domain: rpDomain.value.trim(), port: rpPort.value },
      { timeout: 60000 }
    )
    toast.success(d.message || '反代站点已创建')
    rpDomain.value = ''
  } finally {
    rpCreating.value = false
  }
}

// ---- 网络成员 ----
const netMembersDlg = ref(false)
const netMembersName = ref('')
const netMembers = ref<any[]>([])
const netMembersLoading = ref(false)

async function openNetMembers(name: string) {
  netMembersName.value = name
  netMembersDlg.value = true
  netMembersLoading.value = true
  try {
    netMembers.value = (await api.get(`/apps/docker/networks/${encodeURIComponent(name)}/members`)) as any[]
  } catch {
    netMembers.value = []
  } finally {
    netMembersLoading.value = false
  }
}

// ---- 存储卷详情 ----
const volDetailDlg = ref(false)
const volDetailName = ref('')
const volDetail = ref<any>(null)

async function openVolDetail(name: string) {
  volDetailName.value = name
  volDetailDlg.value = true
  volDetail.value = null
  try {
    volDetail.value = (await api.get(`/apps/docker/volumes/${encodeURIComponent(name)}/detail`)) as any
  } catch { /* ignore */ }
}

// ---- 日志下载 ----
function downloadLogs(row: any) {
  const proto = location.protocol === 'https:' ? 'https' : 'http'
  window.open(`${proto}://${location.host}/api/apps/docker/containers/${encodeURIComponent(row.Names)}/logs/download`, '_blank')
}

// ---- 数据备份 ----
const backupDlg = ref(false)
const backupName = ref('')
const backupRows = ref<any[]>([])
const backupLoading = ref(false)
const backupCreating = ref(false)
const s3Ready = ref(false)
const s3Uploading = ref('')

async function openBackup(row: any) {
  backupName.value = row.app.name
  backupDlg.value = true
  loadBackups()
  try {
    const s: any = await api.get('/s3/config')
    s3Ready.value = !!s?.bucket
  } catch {
    s3Ready.value = false
  }
}

async function loadBackups() {
  backupLoading.value = true
  try {
    const all: any = await api.get('/apps/docker/backups')
    backupRows.value = (Array.isArray(all) ? all : []).filter(
      (b: any) => b.app === backupName.value || b.file.startsWith(backupName.value + '-')
    )
  } catch {
    backupRows.value = []
  } finally {
    backupLoading.value = false
  }
}

async function createBackup() {
  backupCreating.value = true
  try {
    await api.post(`/apps/docker/compose/${encodeURIComponent(backupName.value)}/backup`, {}, { timeout: 920000 })
    toast.success('备份完成')
    loadBackups()
  } finally {
    backupCreating.value = false
  }
}

function downloadBackup(file: string) {
  const proto = location.protocol === 'https:' ? 'https' : 'http'
  window.open(`${proto}://${location.host}/api/apps/docker/backups/${encodeURIComponent(file)}/download`, '_blank')
}

async function uploadBackup(file: string) {
  s3Uploading.value = file
  try {
    await api.post(`/apps/docker/backups/${encodeURIComponent(file)}/upload`, {}, { timeout: 920000 })
    toast.success('已上传到对象存储')
  } finally {
    s3Uploading.value = ''
  }
}

async function restoreBackup(row: any) {
  try {
    await confirmBox({
      title: '恢复备份',
      content: `用「${row.file}」恢复「${backupName.value}」？容器将停止→替换数据→重启（当前数据自动留存为回滚点）。`,
      okText: '恢复',
      danger: true
    })
  } catch { return }
  await api.post(`/apps/docker/backups/${encodeURIComponent(row.file)}/restore`, {}, { timeout: 920000 })
  toast.success('恢复完成')
  load()
}

async function deleteBackup(file: string) {
  try {
    await confirmBox({ title: '删除备份', content: `删除备份「${file}」？不可恢复。`, okText: '删除', danger: true })
  } catch { return }
  await api.delete(`/apps/docker/backups/${encodeURIComponent(file)}?force=1`)
  toast.success('已删除')
  loadBackups()
}

// ---- 一键检查更新 ----
const upgrading = ref('')
const updateResult = ref<{ name: string; changed: boolean; output: string } | null>(null)
const updateDlg = ref(false)

// ---- 更新历史 ----
const historyDlg = ref(false)
const historyName = ref('')
const historyRows = ref<any[]>([])

async function openHistory(row: any) {
  historyName.value = row.app.name
  historyDlg.value = true
  try {
    historyRows.value = (await api.get(`/apps/docker/compose/${encodeURIComponent(row.app.name)}/history`)) as any[]
  } catch {
    historyRows.value = []
  }
}

async function checkUpdate(row: any) {
  const name = row.app.name
  upgrading.value = name
  try {
    const d: any = await api.post(`/apps/docker/compose/${encodeURIComponent(name)}/upgrade`, {}, { timeout: 920000 })
    updateResult.value = { name, changed: !!d.changed, output: d.output || '' }
    updateDlg.value = true
    if (d.changed) toast.success(`${name} 已更新到最新镜像并重建`)
    else toast.info(`${name} 已是最新版本`)
    load()
  } finally {
    upgrading.value = ''
  }
}

async function pruneImages() {
  try {
    await confirmBox({ title: '清理镜像', content: '清理所有未被容器引用的镜像？不可恢复。', okText: '清理', danger: true })
  } catch {
    return
  }
  await api.post('/apps/docker/images/prune?force=1')
  toast.success('已清理')
  loadImages()
}

async function editCompose(row: any) {
  const d: any = await api.get('/apps/docker/compose', { params: { name: row.app.name } })
  composeName.value = d.name
  composeContent.value = d.content
  composeDlg.value = true
}

async function saveCompose() {
  composeSaving.value = true
  try {
    await api.post('/apps/docker/compose', { name: composeName.value, content: composeContent.value }, { timeout: 900000 })
    toast.success('已保存并应用')
    composeDlg.value = false
  } finally {
    composeSaving.value = false
  }
}

function openCustom() {
  customName.value = ''
  customContent.value = 'services:\n  web:\n    image: nginx:alpine\n    ports:\n      - "8080:80"'
  customDlg.value = true
}

async function deployCustom() {
  if (!customName.value) {
    toast.warning('请填写实例名称')
    return
  }
  customDeploying.value = true
  try {
    await api.post('/apps/docker/compose-deploy', { name: customName.value, content: customContent.value }, { timeout: 900000 })
    toast.success('部署完成')
    customDlg.value = false
    load()
    activeTab.value = 'compose'
  } finally {
    customDeploying.value = false
  }
}

const keyword = ref('')
const sourceFilter = ref<'all' | 'builtin' | 'remote'>('all')
const sourceOptions = [
  { value: 'all', label: '全部' },
  { value: 'builtin', label: '内置' },
  { value: 'remote', label: '镜像源' }
]
const filteredTemplates = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return templates.value.filter((t) => {
    if (sourceFilter.value === 'builtin' && t.source === 'remote') return false
    if (sourceFilter.value === 'remote' && t.source !== 'remote') return false
    if (!q) return true
    return [t.name, t.key, t.desc].some((v: any) => String(v || '').toLowerCase().includes(q))
  })
})

const mirrorPresets = [
  'https://docker.m.daocloud.io',
  'https://docker.1ms.run',
  'https://hub.rat.dev',
  'https://docker.nju.edu.cn',
  'https://docker.mirrors.ustc.edu.cn',
  'https://hub-mirror.c.163.com'
]
const mirrorSaving = ref(false)
const mirrorInfo = ref<any>({})
const mirrorForm = reactive({ registry_mirrors: '', insecure_registries: '' })

const mirrorsList = ref<any[]>([])
const dockerMirrors = computed(() => [
  { id: 'auto', name: '自动（优先加速源）' },
  { id: 'off', name: '官方直连' },
  ...mirrorsList.value.filter((m: any) => m.docker)
])
const mirrorOptions = computed(() => dockerMirrors.value.map((m) => ({ label: m.name, value: m.id })))

const cpuSelectOptions = cpuOptions.map((v) => ({ label: `${v} 核`, value: v }))
const memSelectOptions = memOptions.map((v) => ({ label: v, value: v }))
const restartOptions = [
  { label: '模板默认', value: '' },
  { label: 'always', value: 'always' },
  { label: 'unless-stopped', value: 'unless-stopped' },
  { label: 'on-failure:3', value: 'on-failure:3' },
  { label: 'no（不自动重启）', value: 'no' }
]
const networkModeOptions = [
  { label: 'bridge（默认）', value: '' },
  { label: 'host（直接共享宿主网络，IPv6 友好）', value: 'host' }
]
const netDriverOptions = [
  { label: 'bridge（默认）', value: 'bridge' },
  { label: 'macvlan', value: 'macvlan' },
  { label: 'overlay（集群）', value: 'overlay' }
]

async function load() {
  loading.value = true
  try {
    docker.value = await api.get('/apps/docker/status')
    templates.value = ((await api.get('/apps/templates')) as any).filter((t: any) => t.kind === 'compose')
    apps.value = ((await api.get('/apps')) as any).filter((a: any) => a.app.kind === 'compose')
    try {
      mirrorsList.value = (await api.get('/apps/mirrors')) as any
    } catch {
      mirrorsList.value = []
    }
  } finally {
    loading.value = false
  }
}

async function refreshCurrent() {
  await load()
  await switchTab(activeTab.value)
}

async function openMirrors() {
  mirrorInfo.value = await api.get('/apps/docker/mirrors')
  mirrorForm.registry_mirrors = (mirrorInfo.value.registry_mirrors || []).join('\n')
  mirrorForm.insecure_registries = (mirrorInfo.value.insecure_registries || []).join('\n')
}

function addPreset(m: string) {
  const lines = mirrorForm.registry_mirrors.split('\n').map((s: string) => s.trim()).filter(Boolean)
  if (!lines.includes(m)) lines.push(m)
  mirrorForm.registry_mirrors = lines.join('\n')
}

async function saveMirrors() {
  try {
    await confirmBox({
      title: '重启确认',
      content: '保存需要重启 Docker 服务，运行中的容器会短暂中断（restart=always 的容器会自动恢复），继续？',
      okText: '保存并重启'
    })
  } catch {
    return
  }
  mirrorSaving.value = true
  try {
    const d: any = await api.post('/apps/docker/mirrors', {
      registry_mirrors: mirrorForm.registry_mirrors.split('\n').map((s: string) => s.trim()).filter(Boolean),
      insecure_registries: mirrorForm.insecure_registries.split('\n').map((s: string) => s.trim()).filter(Boolean),
      restart: true
    }, { timeout: 180000 })
    toast.success(d.restarted ? '已保存并重启 Docker' : '已保存（未重启，下次启动 Docker 生效）')
    mirrorInfo.value.live_mirrors = d.live_mirrors
  } finally {
    mirrorSaving.value = false
  }
}

// 密码/密钥类参数：输入框掩码 + 提供随机生成
function isSecretKey(key: string) {
  return /pass|password|secret|token/i.test(key)
}

function openInstall(t: any) {
  cur.value = t
  instName.value = t.key
  instMirror.value = 'auto'
  instCpu.value = undefined
  instMem.value = undefined
  instRestart.value = ''
  instNetwork.value = ''
  Object.keys(instParams).forEach((k) => delete instParams[k])
  for (const p of t.params || []) {
    // 密码类参数默认自动生成随机强密码（可手动改）
    instParams[p.key] = isSecretKey(p.key) ? genPass() : (p.def || '')
  }
  dlg.value = true
}

async function deploy() {
  if (!instName.value) {
    toast.warning('请填写实例名称')
    return
  }
  deploying.value = true
  try {
    await api.post('/apps', {
      app_key: cur.value.key,
      name: instName.value,
      mirror: instMirror.value,
      params: {
        ...instParams,
        ...(instCpu.value ? { cpu_limit: instCpu.value } : {}),
        ...(instMem.value ? { mem_limit: instMem.value } : {}),
        ...(instRestart.value ? { restart: instRestart.value } : {}),
        ...(instNetwork.value ? { network: instNetwork.value } : {})
      }
    }, { timeout: 900000 })
    toast.success('部署完成')
    dlg.value = false
    load()
  } finally {
    deploying.value = false
  }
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
    await confirmBox({ title: '卸载', content: `确认卸载应用「${row.app.name}」？`, okText: '卸载', danger: true })
  } catch {
    return
  }
  try {
    await confirmBox({
      title: '删除数据',
      content: '是否同时删除数据目录（数据库文件等，不可恢复）？',
      okText: '删除数据',
      cancelText: '保留数据',
      danger: true
    })
    removeData = true
  } catch {
    removeData = false
  }
  await api.post(`/apps/${row.app.id}/uninstall`, { remove_data: removeData })
  toast.success('已卸载')
  load()
}

async function installDocker() {
  try {
    await confirmBox({
      title: '安装 Docker',
      content: '将通过官方脚本安装 Docker（需要外网，耗时数分钟），继续？',
      okText: '安装'
    })
  } catch {
    return
  }
  installing.value = true
  try {
    await api.post('/apps/docker/install', {}, { timeout: 1800000 })
    toast.success('Docker 安装完成')
    load()
  } finally {
    installing.value = false
  }
}

const uninstalling = ref(false)

async function uninstallDocker() {
  try {
    await confirmBox({
      title: '卸载 Docker',
      content: '将停止 Docker 服务并卸载引擎软件包，全部容器应用（编排实例）将不可用，继续？',
      okText: '卸载',
      danger: true
    })
  } catch {
    return
  }
  let removeData = false
  try {
    await confirmBox({
      title: '删除 Docker 数据',
      content: '是否同时删除数据目录 /var/lib/docker（全部镜像、容器、存储卷，不可恢复）？',
      okText: '删除数据',
      cancelText: '保留数据',
      danger: true
    })
    removeData = true
  } catch {
    removeData = false
  }
  uninstalling.value = true
  try {
    await api.post('/apps/docker/uninstall', { remove_data: removeData }, { timeout: 920000 })
    toast.success(removeData ? 'Docker 与数据已卸载' : 'Docker 已卸载（数据已保留）')
    load()
  } finally {
    uninstalling.value = false
  }
}

onMounted(() => {
  load()
  openMirrors()
})
watch(activeTab, switchTab)
</script>

<style scoped>
/* 表单收一档到可读行宽，textarea 不随宽屏拉到上千像素 */
.dk-form { max-width: 760px; }

/* 应用商店卡片：仅补齐描述行等高与名称链接的排版，其余全部走 ui.css */
.dk-store {
  padding: var(--ui-s4);
}
.dk-store__desc {
  min-height: 3.3em;
}
.dk-name {
  border: 0;
  background: transparent;
  padding: 0;
  font: inherit;
  font-weight: 600;
  text-align: left;
}

/* 拓扑分组：扁平块，避免面板套面板 */
.dk-topo { display: grid; gap: var(--ui-s3); }
.dk-topo__group { border: 1px solid var(--ui-line); border-radius: var(--ui-r-sm); overflow: hidden; }
.dk-topo__head {
  display: flex; align-items: center; gap: var(--ui-s2);
  padding: 8px var(--ui-s3); background: var(--ui-sunken); border-bottom: 1px solid var(--ui-line);
}
.dk-topo__rows { padding: 2px var(--ui-s3); }
.dk-topo__row { display: flex; align-items: center; gap: var(--ui-s2); padding: 7px 0; min-width: 0; }
.dk-topo__row + .dk-topo__row { border-top: 1px dashed var(--ui-line); }
</style>
