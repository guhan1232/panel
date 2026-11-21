<template>
  <div class="wm-page dockerstore-page">
    <WmSectionCard title="Docker 容器管理" description="统一管理容器模板、运行状态、镜像、网络、存储卷和 Compose 编排。" flush>
      <template #actions>
        <div class="dk-env">
          <WmStatusPill :label="docker.installed ? '引擎 已安装' : '引擎 未安装'" :tone="docker.installed ? 'success' : 'danger'" :dot="false" outline />
          <WmStatusPill :label="docker.compose ? 'compose 就绪' : 'compose 缺失'" :tone="docker.compose ? 'success' : 'warning'" :dot="false" outline />
          <a-button v-if="!docker.installed" size="small" type="primary" :loading="installing" @click="installDocker">安装 Docker</a-button>
          <a-button size="small" @click="refreshCurrent"><ReloadOutlined />刷新</a-button>
        </div>
      </template>
      <a-tabs v-model:activeKey="activeTab" class="dk-tabs">
        <template #tabBarExtraContent>
          <div class="dk-tools">
            <template v-if="activeTab === 'apps'">
              <a-input v-model:value="keyword" placeholder="搜索容器模板" allow-clear style="width: 180px">
                <template #prefix><SearchOutlined /></template>
              </a-input>
              <a-segmented v-model:value="sourceFilter" size="small" :options="[
                { value: 'all', label: '全部' },
                { value: 'builtin', label: '内置' },
                { value: 'remote', label: '镜像源' }
              ]" />
            </template>
            <a-button v-if="activeTab === 'apps' || activeTab === 'compose'" size="small" :disabled="!docker.installed || !docker.compose" @click="openCustom">自定义 Compose</a-button>
          </div>
        </template>
      <!-- 应用商店 -->
      <a-tab-pane key="apps">
        <template #tab>
          <span class="dk-tab"><span>应用商店</span><span class="dk-tab__count">{{ templates.length }}</span></span>
        </template>
        <WmSectionCard title="容器模板" description="预设账号密码一键部署，部署时可为镜像选择加速源。" flush>
          <div class="ops-panel__body">
            <div class="ops-card-grid apps-six" v-if="filteredTemplates.length">
              <article v-for="t in filteredTemplates" :key="t.key" class="store-card">
                <div class="store-card__head">
                  <span class="store-card__avatar store-card__avatar--docker">{{ (t.name || '?').slice(0, 1) }}</span>
                  <div class="store-card__title">
                    <b class="wm-truncate">{{ t.name }}</b>
                    <span v-if="t.version" class="store-card__ver">v{{ t.version }}</span>
                  </div>
                </div>
                <p class="store-card__desc">{{ t.desc }}</p>
                <div class="store-card__foot store-card__foot--split">
                  <WmStatusPill :label="t.source === 'remote' ? '镜像源' : '内置'" :tone="t.source === 'remote' ? 'danger' : 'success'" :dot="false" outline />
                  <a-button type="primary" size="small" :disabled="!docker.installed || !docker.compose" @click="openInstall(t)">部署</a-button>
                </div>
              </article>
            </div>
            <WmEmptyState v-else compact title="没有匹配的模板" description="试试更换关键词，或把来源筛选切回「全部」。" />
          </div>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 总览 -->
      <a-tab-pane key="overview">
        <template #tab>
          <span class="dk-tab"><span>总览</span></span>
        </template>
        <WmSectionCard title="Docker 总览" description="引擎版本、资源统计与容器拓扑">
          <template #actions><a-button size="small" @click="loadOverview"><ReloadOutlined />刷新</a-button></template>
          <WmEmptyState v-if="overview && overview.installed === false" compact title="Docker 未安装" description="到「应用商店」一键安装 Docker 后使用全部功能。" />
          <template v-else>
            <div class="wm-grid-4">
              <WmStatCard dense label="运行中容器" :value="overview?.running ?? '-'" tone="success" />
              <WmStatCard dense label="已停止容器" :value="overview?.stopped ?? '-'" tone="neutral" />
              <WmStatCard dense label="本地镜像" :value="overview?.images ?? '-'" tone="info" />
              <WmStatCard dense label="服务器版本" text :value="srvVersion" />
              <WmStatCard dense label="存储驱动" text :value="overview?.info?.Driver || '-'" />
              <WmStatCard dense label="容器根目录" text :value="overview?.info?.DockerRootDir || '-'" />
            </div>
            <WmTable :data="statsRows" v-if="statsRows.length" size="small" class="wm-mt-4" empty-title="">
              <WmColumn label="容器" min-width="180"><template #default="{ row }"><b>{{ row.Name }}</b></template></WmColumn>
              <WmColumn label="CPU" width="100"><template #default="{ row }">{{ row.CPUPerc }}</template></WmColumn>
              <WmColumn label="内存" width="150"><template #default="{ row }">{{ row.MemUsage }} / {{ row.MemPerc }}</template></WmColumn>
              <WmColumn label="网络 I/O" min-width="160"><template #default="{ row }"><span class="wm-mono">{{ row.NetIO }}</span></template></WmColumn>
              <WmColumn label="磁盘 I/O" min-width="160"><template #default="{ row }"><span class="wm-mono">{{ row.BlockIO }}</span></template></WmColumn>
            </WmTable>
            <template v-if="topology && topology.length">
              <div class="wm-form-sec__title wm-mt-4">容器拓扑（compose 依赖关系）</div>
              <div v-for="g in topology" :key="g.app" class="topo-group">
                <div class="topo-app"><AppstoreOutlined /> <b>{{ g.app }}</b><span class="wm-text-muted">{{ g.app_key }}</span></div>
                <div v-for="c in g.containers" :key="c.name" class="topo-row">
                  <WmStatusPill :label="stateLabel(c.state)" :tone="c.state === 'running' ? 'success' : c.state === 'unknown' ? 'neutral' : 'danger'" :dot="c.state === 'running'" />
                  <b class="wm-mono wm-truncate" style="min-width: 0">{{ c.name }}</b>
                  <span class="wm-text-muted wm-truncate" style="min-width: 0">{{ c.image }}</span>
                  <span v-if="c.depends && c.depends.length" class="wm-text-muted">→ 依赖 {{ c.depends.join(', ') }}</span>
                </div>
              </div>
            </template>
          </template>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 容器（含容器站点语义：端口列即站点入口） -->
      <a-tab-pane key="containers">
        <template #tab>
          <span class="dk-tab"><span>容器</span><span class="ops-tab__count">{{ ctRows.length }}</span></span>
        </template>
        <WmSectionCard title="容器列表" description="全量容器：启停/重启/终端/日志/删除；发布端口的容器即建站类应用" flush>
          <template #actions>
            <a-button size="small" @click="loadContainers"><ReloadOutlined />刷新</a-button>
          </template>
          <WmEmptyState v-if="containers && containers.installed === false" compact title="Docker 未安装" description="先安装 Docker。" />
          <WmTable v-else :data="ctRows" v-loading="ctLoading" empty-title="没有容器" empty-description="先部署 Compose 应用或 docker run。">
            <WmColumn label="名称" min-width="170"><template #default="{ row }"><b><a class="ct-name" @click="openCtDetail(row)">{{ row.Names }}</a></b></template></WmColumn>
            <WmColumn label="镜像" min-width="200"><template #default="{ row }"><span class="wm-mono">{{ row.Image }}</span></template></WmColumn>
            <WmColumn label="状态" width="110"><template #default="{ row }"><WmStatusPill :label="stateLabel(row.State)" :tone="row.State === 'running' ? 'success' : row.State === 'exited' ? 'danger' : 'warning'" :dot="row.State === 'running'" /></template></WmColumn>
            <WmColumn label="端口（站点入口）" min-width="200"><template #default="{ row }"><span class="wm-mono wm-truncate">{{ row.Ports || '-' }}</span></template></WmColumn>
            <WmColumn label="操作" width="380" fixed="right">
              <template #default="{ row }">
                <a-button type="link" size="small" @click="openCtDetail(row)">详情</a-button>
                <a-button v-if="row.State !== 'running'" type="link" size="small" @click="ctAct(row, 'start')">启动</a-button>
                <a-button v-else type="link" size="small" @click="ctAct(row, 'stop')">停止</a-button>
                <a-button type="link" size="small" @click="ctAct(row, 'restart')">重启</a-button>
                <a-button v-if="row.State === 'running'" type="link" size="small" @click="ctTerm(row)">终端</a-button>
                <a-button type="link" size="small" @click="ctLogs(row)">日志</a-button>
                <a-button type="link" size="small" danger @click="ctRemove(row)">删除</a-button>
              </template>
            </WmColumn>
          </WmTable>
          <WmNotice tone="neutral" class="wm-mt-4">如需域名与 HTTPS，可在「网站」模块为容器端口创建反向代理站点。</WmNotice>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 镜像（线上搜索 + 本地列表合并） -->
      <a-tab-pane key="images">
        <template #tab>
          <span class="dk-tab"><span>镜像</span><span class="ops-tab__count">{{ imgRows.length }}</span></span>
        </template>
        <div class="dk-stack">
          <WmSectionCard title="本地镜像" description="docker images 全量镜像与清理" flush>
            <template #actions>
              <a-button size="small" danger @click="pruneImages">清理未使用</a-button>
              <a-button size="small" @click="loadImages"><ReloadOutlined />刷新</a-button>
            </template>
            <WmTable :data="imgRows" v-loading="imgLoading" empty-title="没有镜像" empty-description="部署应用或从下方搜索拉取。">
              <WmColumn label="仓库" min-width="240"><template #default="{ row }"><span class="wm-mono">{{ row.Repository }}</span></template></WmColumn>
              <WmColumn label="标签" width="130"><template #default="{ row }"><span class="wm-mono">{{ row.Tag }}</span></template></WmColumn>
              <WmColumn label="大小" width="110"><template #default="{ row }">{{ row.Size }}</template></WmColumn>
              <WmColumn label="创建于" width="150"><template #default="{ row }">{{ row.CreatedSince }}</template></WmColumn>
            </WmTable>
          </WmSectionCard>
          <WmSectionCard title="线上镜像搜索" description="Docker Hub 搜索，一键拉取到本地">
            <WmToolbar>
              <a-input v-model:value="searchTerm" placeholder="如 nginx / redis / postgres" style="width: 260px" @keyup.enter="doSearch" />
              <a-button type="primary" size="small" @click="doSearch">搜索</a-button>
            </WmToolbar>
            <WmTable :data="searchRows" v-loading="searchLoading" size="small" empty-title="输入关键词搜索线上镜像" empty-description="">
              <WmColumn label="镜像" min-width="200"><template #default="{ row }"><b class="wm-mono">{{ row.name }}</b><p class="wm-text-muted">{{ row.description }}</p></template></WmColumn>
              <WmColumn label="Stars" width="100"><template #default="{ row }">{{ row.star_count }}</template></WmColumn>
              <WmColumn label="官方" width="90"><template #default="{ row }"><WmStatusPill v-if="row.official" label="OFFICIAL" tone="success" :dot="false" /></template></WmColumn>
              <WmColumn label="操作" width="120"><template #default="{ row }"><a-button size="small" type="primary" :loading="pulling === row.name" @click="pullImage(row.name)">拉取</a-button></template></WmColumn>
            </WmTable>
          </WmSectionCard>
        </div>
      </a-tab-pane>

      <!-- 容器编排 -->
      <a-tab-pane key="compose">
        <template #tab>
          <span class="dk-tab"><span>编排</span><span class="ops-tab__count">{{ apps.length }}</span></span>
        </template>
        <WmSectionCard title="已部署编排" description="Compose 实例：凭证/更新/备份/历史/编排编辑" flush>
          <template #actions>
            <a-button size="small" :disabled="!docker.installed || !docker.compose" @click="openCustom">部署自定义 Compose</a-button>
            <a-button size="small" @click="load"><ReloadOutlined />刷新</a-button>
          </template>
          <WmTable :data="apps" v-loading="loading" empty-title="还没有编排应用" empty-description="在「应用商店」部署模板，或部署自定义 Compose。">
            <WmColumn label="实例名" min-width="130"><template #default="{ row }"><b>{{ row.app.name }}</b></template></WmColumn>
            <WmColumn label="应用" width="110"><template #default="{ row }"><span class="wm-mono">{{ row.app.app_key }}</span></template></WmColumn>
            <WmColumn label="账号密码" width="100">
              <template #default="{ row }">
                <a-button v-if="presetKeys.includes(row.app.app_key)" type="link" size="small" @click="openCreds(row)">查看</a-button>
                <span v-else class="wm-text-muted">—</span>
              </template>
            </WmColumn>
            <WmColumn label="状态" min-width="170"><template #default="{ row }"><span class="mono wm-truncate">{{ row.status }}</span></template></WmColumn>
            <WmColumn label="部署时间" width="150"><template #default="{ row }"><span class="wm-mono">{{ fmtTime(row.app.created_at) }}</span></template></WmColumn>
            <WmColumn label="操作" width="360" fixed="right">
              <template #default="{ row }">
                <a-button type="link" size="small" @click="editCompose(row)">编排</a-button>
                <a-button type="link" size="small" :loading="upgrading === row.app.name" @click="checkUpdate(row)">检查更新</a-button>
                <a-button type="link" size="small" @click="openBackup(row)">备份</a-button>
                <a-button type="link" size="small" @click="openHistory(row)">历史</a-button>
                <a-button type="link" size="small" @click="viewLogs(row)">日志</a-button>
                <a-button type="link" size="small" danger @click="uninstall(row)">卸载</a-button>
              </template>
            </WmColumn>
          </WmTable>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 网络 -->
      <a-tab-pane key="networks">
        <template #tab>
          <span class="dk-tab"><span>网络</span><span class="ops-tab__count">{{ netRows.length }}</span></span>
        </template>
        <WmSectionCard title="Docker 网络" description="bridge/host/none 为内置网络不可删除" flush>
          <template #actions>
            <a-button size="small" type="primary" @click="netDlg = true">创建网络</a-button>
            <a-button size="small" @click="loadNetworks"><ReloadOutlined />刷新</a-button>
          </template>
          <WmTable :data="netRows" v-loading="netLoading" empty-title="没有网络" empty-description="">
            <WmColumn label="名称" min-width="180"><template #default="{ row }"><b class="wm-mono">{{ row.Name }}</b></template></WmColumn>
            <WmColumn label="驱动" width="120"><template #default="{ row }">{{ row.Driver }}</template></WmColumn>
            <WmColumn label="范围" width="110"><template #default="{ row }">{{ row.Scope }}</template></WmColumn>
            <WmColumn label="操作" width="150">
              <template #default="{ row }">
                <a-button type="link" size="small" @click="openNetMembers(row.Name)">成员</a-button>
                <a-button v-if="!['bridge','host','none'].includes(row.Name)" type="link" size="small" danger @click="delNetwork(row.Name)">删除</a-button>
              </template>
            </WmColumn>
          </WmTable>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 存储卷 -->
      <a-tab-pane key="volumes">
        <template #tab>
          <span class="dk-tab"><span>存储卷</span><span class="ops-tab__count">{{ volRows.length }}</span></span>
        </template>
        <WmSectionCard title="Docker 存储卷" description="数据卷列表与删除（删除前确认容器未使用）" flush>
          <template #actions><a-button size="small" @click="loadVolumes"><ReloadOutlined />刷新</a-button></template>
          <WmTable :data="volRows" v-loading="volLoading" empty-title="没有存储卷" empty-description="">
            <WmColumn label="名称" min-width="240"><template #default="{ row }"><b class="wm-mono">{{ row.Name }}</b></template></WmColumn>
            <WmColumn label="驱动" width="110"><template #default="{ row }">{{ row.Driver }}</template></WmColumn>
            <WmColumn label="操作" width="130">
              <template #default="{ row }">
                <a-button type="link" size="small" @click="openVolDetail(row.Name)">详情</a-button>
                <a-button type="link" size="small" danger @click="delVolume(row.Name)">删除</a-button>
              </template>
            </WmColumn>
          </WmTable>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 仓库 -->
      <a-tab-pane key="registry">
        <template #tab>
          <span class="dk-tab"><span>镜像仓库</span></span>
        </template>
        <WmSectionCard title="镜像仓库登录" description="docker login 私有仓库；凭据由本机 credential store 保存，面板不落库">
          <a-form layout="vertical" style="max-width: 460px">
            <a-form-item label="仓库地址"><a-input v-model:value="regForm.registry" placeholder="如 registry.cn-hangzhou.aliyuncs.com" /></a-form-item>
            <a-form-item label="用户名"><a-input v-model:value="regForm.username" /></a-form-item>
            <a-form-item label="密码" style="margin-bottom: 0"><a-input-password v-model:value="regForm.password" /></a-form-item>
          </a-form>
          <WmNotice tone="neutral" class="wm-mt-4">登录成功后即可从该仓库拉取私有镜像（配合「镜像」页直接输入完整镜像地址拉取）。</WmNotice>
          <template #footer>
            <a-button type="primary" :loading="regLogining" @click="doLogin">登录仓库</a-button>
          </template>
        </WmSectionCard>
      </a-tab-pane>

      <!-- 设置 -->
      <a-tab-pane key="settings">
        <template #tab>
          <span class="dk-tab"><span>镜像源设置</span></span>
        </template>
        <WmSectionCard title="镜像源配置（daemon.json）" description="加速镜像源与私有仓库白名单">
          <a-form layout="vertical">
            <a-form-item label="加速镜像源">
              <a-textarea v-model:value="mirrorForm.registry_mirrors" :rows="5" placeholder="每行一个，如 https://docker.m.daocloud.io" />
              <div class="presets">
                <span class="hint">常用源（时效性强，按可用性自行取舍）：</span>
                <a-tag v-for="m in mirrorPresets" :key="m" class="preset-tag" @click="addPreset(m)">{{ m }}</a-tag>
              </div>
            </a-form-item>
            <a-form-item label="私有仓库白名单">
              <a-textarea v-model:value="mirrorForm.insecure_registries" :rows="3" placeholder="每行一个 HTTP 私有仓库，如 192.168.1.10:5000" />
            </a-form-item>
            <a-form-item v-if="mirrorInfo.live_mirrors && mirrorInfo.live_mirrors.length" label="当前生效">
              <div class="live-mirrors">
                <WmStatusPill v-for="m in mirrorInfo.live_mirrors" :key="m" :label="m" tone="success" :dot="false" mono />
              </div>
            </a-form-item>
            <a-form-item label="配置文件" style="margin-bottom: 0"><span class="hint wm-mono">{{ mirrorInfo.path }}</span><span class="hint"> 其余配置项保持不变，修改前自动备份</span></a-form-item>
          </a-form>
          <template #footer>
            <a-button type="primary" :loading="mirrorSaving" @click="saveMirrors">保存并重启 Docker</a-button>
          </template>
        </WmSectionCard>
      </a-tab-pane>
    </a-tabs>
    </WmSectionCard>

    <a-drawer v-model:open="dlg" :title="`部署 ${cur?.name || ''}`" :width="680">
      <a-form layout="vertical">
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">基本信息</div>
          <a-form-item label="实例名称"><a-input v-model:value="instName" placeholder="如 my-redis" /></a-form-item>
          <a-form-item label="镜像源" style="margin-bottom: 0">
            <a-select v-model:value="instMirror" style="width: 100%">
              <a-select-option v-for="m in dockerMirrors" :key="m.id" :value="m.id">{{ m.name }}</a-select-option>
            </a-select>
            <div class="hint">部署时将 YAML 中的镜像改写为所选代理仓库拉取；也可在「设置」里设置全局 daemon.json 加速</div>
          </a-form-item>
        </div>
        <div class="wm-form-sec">
          <div class="wm-form-sec__title">资源限制（可选）</div>
          <div style="display: flex; gap: 12px">
            <a-form-item label="CPU 限额" style="flex: 1; margin-bottom: 0">
              <a-select v-model:value="instCpu" allow-clear placeholder="不限" style="width: 100%">
                <a-select-option v-for="v in cpuOptions" :key="v" :value="v">{{ v }} 核</a-select-option>
              </a-select>
            </a-form-item>
            <a-form-item label="内存限额" style="flex: 1; margin-bottom: 0">
              <a-select v-model:value="instMem" allow-clear placeholder="不限" style="width: 100%">
                <a-select-option v-for="v in memOptions" :key="v" :value="v">{{ v }}</a-select-option>
              </a-select>
            </a-form-item>
          </div>
          <div class="hint">对应用内每个容器生效（compose mem_limit/cpus）；留空不限制</div>
        </div>
        <a-collapse ghost class="wm-mt-2">
          <a-collapse-panel key="adv" header="高级选项">
            <div style="display: flex; gap: 12px">
              <a-form-item label="重启策略" style="flex: 1; margin-bottom: 0">
                <a-select v-model:value="instRestart" style="width: 100%">
                  <a-select-option value="">模板默认</a-select-option>
                  <a-select-option value="always">always</a-select-option>
                  <a-select-option value="unless-stopped">unless-stopped</a-select-option>
                  <a-select-option value="on-failure:3">on-failure:3</a-select-option>
                  <a-select-option value="no">no（不自动重启）</a-select-option>
                </a-select>
              </a-form-item>
              <a-form-item label="网络模式" style="flex: 1; margin-bottom: 0">
                <a-select v-model:value="instNetwork" style="width: 100%">
                  <a-select-option value="">bridge（默认）</a-select-option>
                  <a-select-option value="host">host（直接共享宿主网络，IPv6 友好）</a-select-option>
                </a-select>
              </a-form-item>
            </div>
            <div class="hint">host 模式下端口映射会被忽略（容器直接监听宿主端口）；其余按模板默认。</div>
          </a-collapse-panel>
        </a-collapse>
        <div v-if="(cur?.params || []).length" class="wm-form-sec">
          <div class="wm-form-sec__title">参数</div>
          <a-form-item v-for="p in cur?.params || []" :key="p.key" :label="p.label" style="margin-bottom: 16px">
            <a-input v-model:value="instParams[p.key]" :placeholder="p.def" :type="p.key.includes('pass') || p.key === 'password' ? 'password' : 'text'" />
            <div v-if="p.key.includes('pass') || p.key === 'password' || /secret|token/i.test(p.key)" class="hint">
              <a-button type="link" size="small" @click="instParams[p.key] = genPass()">随机生成</a-button>
              <span v-if="p.required">（必填，已自动生成，可修改）</span>
            </div>
          </a-form-item>
        </div>
      </a-form>
      <template #footer>
        <a-button @click="dlg = false">取消</a-button>
        <a-button type="primary" :loading="deploying" @click="deploy">部署（拉取镜像可能较慢）</a-button>
      </template>
    </a-drawer>

    <a-modal v-model:open="logDlg" :title="`日志 - ${logName}`" width="860px">
      <WmCodeBlock :content="logContent" :label="`${logName} / logs`" />
    </a-modal>

    <a-modal v-model:open="composeDlg" :title="`编排编辑 - ${composeName}`" width="860px">
      <WmNotice tone="warning" class="wm-mb-4">保存后立即执行 docker compose up -d 应用变更，可能重建容器。</WmNotice>
      <a-textarea v-model:value="composeContent" :rows="20" class="wm-mono" style="font-family: Consolas, Monaco, monospace; font-size: 12px" />
      <template #footer>
        <a-button @click="composeDlg = false">取消</a-button>
        <a-button type="primary" :loading="composeSaving" @click="saveCompose">保存并应用</a-button>
      </template>
    </a-modal>

    <a-modal v-model:open="credDlg" :title="`账号密码 - ${credName}`" width="640px" :footer="null">
      <WmNotice tone="neutral" class="wm-mb-4">部署时预设的账号密码。修改密码会同步到应用内并写回面板记录；数据库密码仅更新面板记录与 compose，需重启容器生效。</WmNotice>
      <div v-for="it in credItems" :key="it.key" class="cred-row">
        <div class="cred-row__label"><b>{{ it.label }}</b><span v-if="it.sensitive" class="wm-text-muted">（敏感）</span></div>
        <div class="cred-row__value">
          <span class="wm-mono">{{ it.sensitive && !credRevealed ? '••••••••••••' : it.value }}</span>
          <a-button type="link" size="small" @click="copyCred(it.value)">{{ it.sensitive && !credRevealed ? '显示' : '复制' }}</a-button>
          <a-button type="link" size="small" @click="openEditCred(it)">修改</a-button>
        </div>
      </div>
      <div class="cred-row" style="margin-top: 8px">
        <div class="cred-row__label"><b>整体显示</b></div>
        <div class="cred-row__value">
          <a-switch v-model:checked="credRevealed" checked-children="明文" un-checked-children="打码" />
        </div>
      </div>
    </a-modal>

    <a-modal v-model:open="credEditDlg" title="修改密码" @ok="saveCred" ok-text="确定" cancel-text="取消">
      <a-form layout="vertical">
        <a-form-item :label="`${credEditItem.label}（新值）`" style="margin-bottom: 0">
          <a-input-password v-model:value="credEditValue" placeholder="输入新密码" />
          <div class="hint wm-mt-2">
            <a-button type="link" size="small" @click="credEditValue = genPass()">随机生成</a-button>
          </div>
        </a-form-item>
      </a-form>
    </a-modal>

    <a-modal v-model:open="backupDlg" :title="`数据备份 - ${backupName}`" width="760px" :footer="null">
      <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px">
        <span class="wm-text-muted">备份数据目录与存储卷；恢复前自动留存当前数据为回滚点。</span>
        <a-button type="primary" size="small" :loading="backupCreating" @click="createBackup">立即备份</a-button>
      </div>
      <WmTable :data="backupRows" v-loading="backupLoading" size="small" empty-title="暂无备份" empty-description="点击「立即备份」创建第一个备份。">
        <WmColumn label="文件" min-width="200"><template #default="{ row }"><span class="wm-mono">{{ row.file }}</span></template></WmColumn>
        <WmColumn label="大小" width="100"><template #default="{ row }">{{ row.size_str }}</template></WmColumn>
        <WmColumn label="时间" width="160"><template #default="{ row }">{{ row.time }}</template></WmColumn>
        <WmColumn label="操作" width="220" fixed="right">
          <template #default="{ row }">
            <a-button type="link" size="small" @click="downloadBackup(row.file)">下载</a-button>
            <a-button v-if="s3Ready" type="link" size="small" :loading="s3Uploading === row.file" @click="uploadBackup(row.file)">上传 S3</a-button>
            <a-button type="link" size="small" danger @click="restoreBackup(row)">恢复</a-button>
            <a-button type="link" size="small" danger @click="deleteBackup(row.file)">删除</a-button>
          </template>
        </WmColumn>
      </WmTable>
      <WmNotice tone="warning" class="wm-mt-4">恢复会停容器→替换数据→重启容器；恢复前自动留存当前数据（回滚点）。</WmNotice>
    </a-modal>

    <a-modal v-model:open="updateDlg" title="检查更新输出" width="720px" :footer="null">
      <WmCodeBlock :content="updateResult?.output || ''" :label="`${updateResult?.name} / upgrade`" />
    </a-modal>

    <a-modal v-model:open="historyDlg" :title="`更新历史 - ${historyName}`" width="560px" :footer="null">
      <WmTable :data="historyRows" size="small" empty-title="暂无更新记录" empty-description="点击「检查更新」后此处记录每次更新。">
        <WmColumn label="时间" width="180"><template #default="{ row }">{{ row.at }}</template></WmColumn>
        <WmColumn label="结果">
          <template #default="{ row }">
            <WmStatusPill :label="row.changed ? '已更新重建' : '已是最新'" :tone="row.changed ? 'success' : 'neutral'" :dot="false" />
          </template>
        </WmColumn>
      </WmTable>
    </a-modal>

    <a-modal v-model:open="customDlg" title="部署自定义 Compose 应用" width="860px">
      <a-form layout="vertical">
        <a-form-item label="实例名称"><a-input v-model:value="customName" placeholder="如 my-stack" /></a-form-item>
        <a-form-item label="Compose YAML">
          <a-textarea v-model:value="customContent" :rows="16" class="wm-mono" style="font-size: 12px" placeholder='services:
  web:
    image: nginx:alpine
    ports:
      - "8080:80"' />
        </a-form-item>
      </a-form>
      <template #footer>
        <a-button @click="customDlg = false">取消</a-button>
        <a-button type="primary" :loading="customDeploying" @click="deployCustom">部署</a-button>
      </template>
    </a-modal>

    <a-modal v-model:open="netDlg" title="创建 Docker 网络" @ok="createNetwork" ok-text="创建" cancel-text="取消">
      <a-form layout="vertical">
        <a-form-item label="网络名称"><a-input v-model:value="netForm.name" placeholder="如 mynet" /></a-form-item>
        <a-form-item label="驱动">
          <a-select v-model:value="netForm.driver">
            <a-select-option value="bridge">bridge（默认）</a-select-option>
            <a-select-option value="macvlan">macvlan</a-select-option>
            <a-select-option value="overlay">overlay（集群）</a-select-option>
          </a-select>
        </a-form-item>
      </a-form>
    </a-modal>

    <!-- 容器详情抽屉（宝塔式：左侧导航 + 右侧内容） -->
    <a-drawer v-model:open="ctDetailDlg" :title="ctDetailName" :width="980" class="ct-detail-drawer" :body-style="{ padding: 0 }">
      <div class="ct-detail">
        <aside class="ct-detail__nav">
          <div v-for="s in ctSections" :key="s.key" class="ct-detail__nav-item" :class="{ active: ctSection === s.key }" @click="ctSection = s.key">{{ s.label }}</div>
        </aside>
        <div class="ct-detail__body">
          <!-- 容器状态 -->
          <template v-if="ctSection === 'status'">
            <div class="ct-sec">
              <div class="ct-sec__field"><span>当前状态</span><b><WmStatusPill :label="stateLabel(ctDetail?.status || '')" :tone="(ctDetail?.status || '') === 'running' ? 'success' : 'danger'" :dot="ctDetail?.status === 'running'" /></b></div>
              <div style="display: flex; gap: 10px; margin: 16px 0">
                <a-button v-if="ctDetail?.status !== 'running'" @click="detailAct('start')">启动</a-button>
                <a-button v-else @click="detailAct('stop')">停止</a-button>
                <a-button @click="detailAct('restart')">重启</a-button>
              </div>
              <div class="ct-sec__field"><span>容器编排</span><b>{{ ctDetail?.project ? `${ctDetail.project}（该容器来自编排，如需管理请前往「编排」界面）` : '独立容器' }}</b></div>
            </div>
          </template>
          <!-- 容器详情 -->
          <template v-else-if="ctSection === 'info'">
            <div class="ct-sec">
              <div class="ct-sec__field"><span>容器编排</span><b>{{ ctDetail?.project || '独立容器' }}</b></div>
              <div class="ct-sec__field"><span>容器名称</span><b class="wm-mono">{{ ctDetail?.name }}</b></div>
              <div class="ct-sec__field"><span>容器 ID</span><b class="wm-mono">{{ (ctDetail?.id || '').slice(0, 12) }}</b></div>
              <div class="ct-sec__field"><span>使用的镜像</span><b class="wm-mono">{{ ctDetail?.image }}</b></div>
              <div class="ct-sec__field"><span>创建时间</span><b class="wm-mono">{{ fmtTime(ctDetail?.created) }}</b></div>
              <div class="ct-sec__field"><span>启动时间</span><b class="wm-mono">{{ fmtTime(ctDetail?.started_at) }}</b></div>
              <div class="ct-sec__field"><span>重启策略</span><b>{{ ctDetail?.restart_policy || '-' }}</b></div>
              <div class="ct-sec__field"><span>端口</span>
                <b>
                  <a-tag v-for="p in ctDetail?.ports || []" :key="p.container_port + p.host_port" color="green">{{ p.host_port }} -&gt; {{ p.container_port }}</a-tag>
                  <span v-if="!(ctDetail?.ports || []).length">--</span>
                </b>
              </div>
              <div class="ct-sec__field"><span>IP</span><b><a-tag v-if="ctDetail?.ip" color="green">{{ ctDetail.ip }}</a-tag><span v-else>--</span></b></div>
              <div class="ct-sec__field"><span>IPv6</span><b>{{ ctDetail?.ip6 || '--' }}</b></div>
            </div>
          </template>
          <!-- 数据存储卷 -->
          <template v-else-if="ctSection === 'mounts'">
            <WmTable :data="ctMounts" v-loading="ctMountsLoading" size="small" empty-title="没有挂载" empty-description="该容器未声明任何数据卷挂载。">
              <WmColumn label="类型" width="90"><template #default="{ row }"><WmStatusPill :label="row.type === 'bind' ? 'bind' : row.type === 'volume' ? 'volume' : row.type" tone="info" :dot="false" /></template></WmColumn>
              <WmColumn label="宿主源" min-width="220"><template #default="{ row }"><span class="wm-mono">{{ row.source }}</span></template></WmColumn>
              <WmColumn label="容器目标" min-width="180"><template #default="{ row }"><span class="wm-mono">{{ row.destination }}</span></template></WmColumn>
            </WmTable>
          </template>
          <!-- 实时监控 -->
          <template v-else-if="ctSection === 'stats'">
            <div style="margin-bottom: 12px"><a-button size="small" @click="loadCtStats"><ReloadOutlined />刷新快照</a-button></div>
            <div class="wm-grid-4" v-if="ctStats && ctStats.Name">
              <WmStatCard dense label="CPU" :value="ctStats.CPUPerc" tone="info" />
              <WmStatCard dense label="内存" :value="ctStats.MemUsage" tone="success" />
              <WmStatCard dense label="内存占比" :value="ctStats.MemPerc" tone="neutral" />
              <WmStatCard dense label="网络 I/O" :value="ctStats.NetIO" tone="info" />
              <WmStatCard dense label="磁盘 I/O" :value="ctStats.BlockIO" tone="neutral" />
              <WmStatCard dense label="进程数" :value="ctStats.PIDs" tone="warning" />
            </div>
            <WmEmptyState v-else compact title="暂无监控数据" description="点击刷新获取容器资源快照。" />
          </template>
          <!-- 容器日志 -->
          <template v-else-if="ctSection === 'logs'">
            <WmToolbar>
              <a-button size="small" @click="loadCtLogs(100)">最近 100 行</a-button>
              <a-button size="small" @click="loadCtLogs(500)">最近 500 行</a-button>
              <a-button size="small" @click="downloadLogs({ Names: ctDetailName })">下载全量</a-button>
            </WmToolbar>
            <WmCodeBlock :content="ctLogContent || '暂无日志'" :label="`${ctDetailName} / logs`" />
          </template>
          <!-- 反向代理 -->
          <template v-else-if="ctSection === 'proxy'">
            <div class="ct-sec">
              <WmNotice tone="neutral">为该容器发布端口创建域名反代站点（自动在「网站」模块生成 proxy 站点，绑定域名即可访问）。</WmNotice>
              <div class="ct-proxy-row">
                <a-input v-model:value="rpDomain" placeholder="域名，如 halo.example.com" style="flex: 1" />
                <a-select v-model:value="rpPort" style="width: 140px" placeholder="端口">
                  <a-select-option v-for="p in rpPorts" :key="p" :value="p">{{ p }}</a-select-option>
                </a-select>
                <a-button type="primary" :loading="rpCreating" @click="createReverseProxy">创建反代</a-button>
              </div>
              <div class="hint wm-mt-2" v-if="rpUpstream">目标：<span class="wm-mono">{{ rpUpstream }}</span></div>
              <div class="hint wm-mt-2">创建后可在「网站」模块管理该站点（HTTPS/证书/域名）。</div>
            </div>
          </template>
          <!-- 容器终端 -->
          <template v-else>
            <div class="ct-sec">
              <WmNotice tone="neutral">容器终端在「终端」页面打开（独立标签，支持多容器并行）。</WmNotice>
              <a-button type="primary" style="margin-top: 12px" @click="ctTerm({ Names: ctDetailName })">打开容器终端</a-button>
            </div>
          </template>
        </div>
      </div>
    </a-drawer>

    <!-- 网络成员弹窗 -->
    <a-modal v-model:open="netMembersDlg" :title="`网络成员 - ${netMembersName}`" width="640px" :footer="null">
      <WmTable :data="netMembers" v-loading="netMembersLoading" size="small" empty-title="该网络没有运行中的成员容器" empty-description="">
        <WmColumn label="容器" min-width="180"><template #default="{ row }"><b class="wm-mono">{{ row.name }}</b></template></WmColumn>
        <WmColumn label="IP" width="160"><template #default="{ row }"><span class="wm-mono">{{ row.ip || '-' }}</span></template></WmColumn>
      </WmTable>
    </a-modal>

    <!-- 存储卷详情弹窗 -->
    <a-modal v-model:open="volDetailDlg" :title="`存储卷 - ${volDetailName}`" width="720px" :footer="null">
      <template v-if="volDetail">
        <div class="ct-sec">
          <div class="ct-sec__field"><span>挂载点</span><b class="wm-mono">{{ volDetail.mountpoint }}</b></div>
          <div class="ct-sec__field"><span>驱动</span><b>{{ volDetail.driver }}</b></div>
          <div class="ct-sec__field"><span>占用容器</span>
            <b>
              <a-tag v-for="c in volDetail.containers || []" :key="c" class="wm-mono">{{ c }}</a-tag>
              <span v-if="!(volDetail.containers || []).length" class="wm-text-muted">无（可安全删除）</span>
            </b>
          </div>
        </div>
      </template>
    </a-modal>
  </div>
</template>

<script setup lang="ts">
import {
  AppstoreOutlined,
  ClusterOutlined,
  ContainerOutlined,
  DashboardOutlined,
  DatabaseOutlined,
  DeploymentUnitOutlined,
  HddOutlined,
  PictureOutlined,
  ReloadOutlined,
  SearchOutlined,
  SettingOutlined
} from '@ant-design/icons-vue'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from '../antd-compat'
import { ArrowDown } from '../antd-compat'
import api from '../api'
import { fmtTime } from '../utils'

const router = useRouter()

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
    ElMessage.warning('该实例暂无预设凭证记录')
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
    ElMessage.warning('请输入新密码')
    return
  }
  try {
    await api.put('/apps/docker/credentials', { name: credName.value, key: credEditItem.value.key, value: v }, { timeout: 120000 })
    ElMessage.success('密码已修改并生效')
    credEditDlg.value = false
    // 刷新凭证显示
    const d: any = await api.get('/apps/docker/credentials', { params: { name: credName.value, reveal: '1' } })
    credItems.value = d.items || []
  } catch (e: any) {
    ElMessage.error(e?.message || '修改失败')
  }
}

function copyCred(v: string) {
  navigator.clipboard.writeText(v).then(() => ElMessage.success('已复制'))
}

const ctRows = computed<any[]>(() => (Array.isArray(containers.value) ? containers.value : []))
const imgRows = computed<any[]>(() => (Array.isArray(images.value) ? images.value : []))
const srvVersion = computed(() => {
  try {
    return overview.value?.version?.Server?.Version || overview.value?.info?.ServerVersion || '-'
  } catch {
    return '-'
  }
})

function stateLabel(st: string) {
  const m: Record<string, string> = { running: '运行中', exited: '已退出', paused: '已暂停', created: '已创建', restarting: '重启中', dead: '异常' }
  return m[st] || st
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

async function loadOverview() {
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
  }
}
const topology = ref<any[]>([])
const statsRows = ref<any[]>([])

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
    ElMessage.warning('请填写网络名称')
    return
  }
  await api.post('/apps/docker/networks', { name: netForm.name, driver: netForm.driver })
  ElMessage.success('网络已创建')
  netDlg.value = false
  netForm.name = ''
  loadNetworks()
}

async function delNetwork(name: string) {
  try {
    await ElMessageBox.confirm(`确认删除网络「${name}」？`, '删除网络', { type: 'warning' })
  } catch {
    return
  }
  await api.delete(`/apps/docker/networks/${encodeURIComponent(name)}`)
  ElMessage.success('已删除')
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
    await ElMessageBox.confirm(`确认删除存储卷「${name}」？数据不可恢复！`, '删除存储卷', { type: 'error' })
  } catch {
    return
  }
  await api.delete(`/apps/docker/volumes/${encodeURIComponent(name)}`)
  ElMessage.success('已删除')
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
    ElMessage.success('拉取完成')
  } catch (e: any) {
    pullOutput.value = e?.message || '拉取失败'
  } finally {
    pulling.value = ''
    loadImages()
  }
}

async function doLogin() {
  if (!regForm.registry || !regForm.username || !regForm.password) {
    ElMessage.warning('请填写完整')
    return
  }
  regLogining.value = true
  try {
    await api.post('/apps/docker/login', { ...regForm }, { timeout: 90000 })
    ElMessage.success('仓库登录成功')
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
  ElMessage.success('已' + (action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'))
  loadContainers()
}

async function ctRemove(row: any) {
  try {
    await ElMessageBox.confirm(`确认删除容器「${row.Names}」？（数据卷不受影响）`, '删除容器', { type: 'warning' })
  } catch {
    return
  }
  await api.post(`/apps/docker/containers/${encodeURIComponent(row.Names)}/remove?force=1`)
  ElMessage.success('已删除')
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

// ---- 容器详情抽屉（宝塔式：左侧导航 + 右侧内容） ----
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
  ElMessage.success('已' + (action === 'start' ? '启动' : action === 'stop' ? '停止' : '重启'))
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
    ElMessage.warning('请填写域名')
    return
  }
  if (!rpPort.value) {
    ElMessage.warning('容器未发布端口，无法反代')
    return
  }
  rpCreating.value = true
  try {
    const d: any = await api.post(`/apps/docker/containers/${encodeURIComponent(ctDetailName.value)}/reverse-proxy`, { domain: rpDomain.value.trim(), port: rpPort.value }, { timeout: 60000 })
    ElMessage.success(d.message || '反代站点已创建')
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
    backupRows.value = (Array.isArray(all) ? all : []).filter((b: any) => b.app === backupName.value || b.file.startsWith(backupName.value + '-'))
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
    ElMessage.success('备份完成')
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
    ElMessage.success('已上传到对象存储')
  } finally {
    s3Uploading.value = ''
  }
}

async function restoreBackup(row: any) {
  try {
    await ElMessageBox.confirm(`用「${row.file}」恢复「${backupName.value}」？容器将停止→替换数据→重启（当前数据自动留存为回滚点）。`, '恢复备份', { type: 'warning' })
  } catch { return }
  await api.post(`/apps/docker/backups/${encodeURIComponent(row.file)}/restore`, {}, { timeout: 920000 })
  ElMessage.success('恢复完成')
  load()
}

async function deleteBackup(file: string) {
  try {
    await ElMessageBox.confirm(`删除备份「${file}」？不可恢复。`, '删除备份', { type: 'warning' })
  } catch { return }
  await api.delete(`/apps/docker/backups/${encodeURIComponent(file)}?force=1`)
  ElMessage.success('已删除')
  loadBackups()
}

// ---- 一键检查更新 ----
const upgrading = ref('')
const updateResult = ref<{ name: string; changed: boolean; output: string } | null>(null)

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
    if (d.changed) ElMessage.success(`${name} 已更新到最新镜像并重建`)
    else ElMessage.info(`${name} 已是最新版本`)
    load()
  } finally {
    upgrading.value = ''
  }
}

async function pruneImages() {
  try {
    await ElMessageBox.confirm('清理所有未被容器引用的镜像？不可恢复。', '清理镜像', { type: 'warning' })
  } catch {
    return
  }
  await api.post('/apps/docker/images/prune?force=1')
  ElMessage.success('已清理')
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
    ElMessage.success('已保存并应用')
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
    ElMessage.warning('请填写实例名称')
    return
  }
  customDeploying.value = true
  try {
    await api.post('/apps/docker/compose-deploy', { name: customName.value, content: customContent.value }, { timeout: 900000 })
    ElMessage.success('部署完成')
    customDlg.value = false
    load()
    activeTab.value = 'compose'
  } finally {
    customDeploying.value = false
  }
}

const builtinCount = computed(() => templates.value.filter((t) => t.source !== 'remote').length)
const remoteCount = computed(() => templates.value.filter((t) => t.source === 'remote').length)

const keyword = ref('')
const sourceFilter = ref<'all' | 'builtin' | 'remote'>('all')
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

const dockerMirrors = computed(() => [
  { id: 'auto', name: '自动（优先加速源）' },
  { id: 'off', name: '官方直连' },
  ...mirrorsList.value.filter((m: any) => m.docker)
])
const mirrorsList = ref<any[]>([])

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
    await ElMessageBox.confirm(
      '保存需要重启 Docker 服务，运行中的容器会短暂中断（restart=always 的容器会自动恢复），继续？',
      '重启确认', { type: 'warning' }
    )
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
    ElMessage.success(d.restarted ? '已保存并重启 Docker' : '已保存（未重启，下次启动 Docker 生效）')
    mirrorInfo.value.live_mirrors = d.live_mirrors
  } finally {
    mirrorSaving.value = false
  }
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
    const isPass = /pass|password|secret|token/i.test(p.key)
    instParams[p.key] = isPass ? genPass() : (p.def || '')
  }
  dlg.value = true
}

async function deploy() {
  if (!instName.value) {
    ElMessage.warning('请填写实例名称')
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
    ElMessage.success('部署完成')
    dlg.value = false
    load()
  } finally {
    deploying.value = false
  }
}

async function act(row: any, action: string) {
  await api.post(`/apps/${row.app.id}/${action}`, {}, { timeout: 900000 })
  ElMessage.success('已执行 ' + action)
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
    await ElMessageBox.confirm(`确认卸载应用「${row.app.name}」？`, '卸载', { type: 'warning' })
  } catch {
    return
  }
  try {
    await ElMessageBox.confirm('是否同时删除数据目录（数据库文件等，不可恢复）？', '删除数据', {
      type: 'error', confirmButtonText: '删除数据', cancelButtonText: '保留数据'
    })
    removeData = true
  } catch {
    removeData = false
  }
  await api.post(`/apps/${row.app.id}/uninstall`, { remove_data: removeData })
  ElMessage.success('已卸载')
  load()
}

async function installDocker() {
  try {
    await ElMessageBox.confirm('将通过官方脚本安装 Docker（需要外网，耗时数分钟），继续？', '安装 Docker', { type: 'warning' })
  } catch {
    return
  }
  installing.value = true
  try {
    await api.post('/apps/docker/install', {}, { timeout: 1800000 })
    ElMessage.success('Docker 安装完成')
    load()
  } finally {
    installing.value = false
  }
}

onMounted(() => {
  load()
  openMirrors()
})
watch(activeTab, switchTab)
</script>

<style scoped>
/* 外壳：单卡承载 + 原生 tabs 导航 + 右侧上下文工具 */
.dk-env {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.dk-tabs :deep(.ant-tabs-nav) {
  margin: 0 16px;
}
.dk-tabs :deep(.ant-tabs-tab) {
  padding: 12px 2px;
  margin-inline: 0 14px !important;
}
.dk-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
}
.dk-tab__count {
  min-width: 20px;
  padding: 0 5px;
  border-radius: 9px;
  background: var(--wm-ink-soft, rgba(0, 0, 0, 0.06));
  color: var(--wm-ink-2, #8a8a8a);
  font-size: 11px;
  line-height: 18px;
  text-align: center;
}
.dk-tabs :deep(.ant-tabs-tab-active .dk-tab__count) {
  background: var(--wm-primary-soft, rgba(13, 148, 136, 0.12));
  color: var(--wm-primary, #0d9488);
}
.dk-tools {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.dk-tabs :deep(.ant-tabs-content-holder) {
  border-top: 1px solid var(--wm-line, #e8e8e8);
}
.dk-tabs :deep(.ant-tabs-content) {
  padding: 16px;
}
.dk-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
</style>
