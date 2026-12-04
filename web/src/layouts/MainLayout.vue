<template>
  <div class="ui-shell" :class="{ 'ui-shell--mini': collapsed && !isMobile }">
    <aside class="ui-rail">
      <div class="ui-brand">
        <span class="ui-brand__mark">{{ brandMark }}</span>
        <span v-show="!collapsed" class="ui-brand__text">{{ brandName }}</span>
        <button
          class="ui-icon-btn ui-brand__toggle"
          type="button"
          :title="collapsed ? '展开菜单' : '折叠菜单'"
          :aria-label="collapsed ? '展开菜单' : '折叠菜单'"
          @click="toggleRail"
        >
          <Expand v-if="collapsed" /><Fold v-else />
        </button>
      </div>

      <div class="ui-rail__scroll">
        <div v-for="group in navGroups" :key="group.label" class="ui-nav-group">
          <div class="ui-nav-group__label">{{ group.label }}</div>
          <button
            v-for="item in group.items"
            :key="item.path"
            class="ui-nav-item"
            :class="{ 'is-active': route.path === item.path }"
            type="button"
            :title="collapsed ? item.label : undefined"
            @click="go(item.path)"
          >
            <span class="ui-nav-item__icon"><component :is="item.icon" /></span>
            <span class="ui-nav-item__label">{{ item.label }}</span>
          </button>
        </div>
      </div>

      <div v-show="!collapsed" class="ui-rail__foot"><Shield />全部写操作均被审计</div>
    </aside>

    <UiDrawer v-model:open="drawerOpen" placement="left" :title="brandName" :width="264">
      <div v-for="group in navGroups" :key="group.label" class="ui-nav-group">
        <div class="ui-nav-group__label">{{ group.label }}</div>
        <button
          v-for="item in group.items"
          :key="item.path"
          class="ui-nav-item"
          :class="{ 'is-active': route.path === item.path }"
          type="button"
          @click="go(item.path)"
        >
          <span class="ui-nav-item__icon"><component :is="item.icon" /></span>
          <span class="ui-nav-item__label">{{ item.label }}</span>
        </button>
      </div>
    </UiDrawer>

    <div class="ui-main">
      <header class="ui-topbar">
        <div class="ui-topbar__left">
          <button v-if="isMobile" class="ui-icon-btn" type="button" aria-label="打开导航" @click="drawerOpen = true">
            <Menu />
          </button>
          <div class="ui-crumb">
            <span>{{ route.meta.group || '面板' }}</span>
            <span class="ui-crumb__sep">/</span>
            <span class="ui-crumb__current">{{ route.meta.title }}</span>
          </div>
        </div>

        <div class="ui-topbar__right">
          <span class="ui-session">
            <i class="ui-session__dot" :class="{ 'is-plain': !secure }" />
            {{ secure ? '安全连接' : '明文连接' }}
          </span>
          <UiTooltip title="绑定 APP">
            <button class="ui-icon-btn" type="button" aria-label="绑定 APP" @click="bindDlg = true"><Iphone /></button>
          </UiTooltip>
          <UiTooltip :title="theme.dark ? '切换到亮色' : '切换到暗色'">
            <button class="ui-icon-btn" type="button" :aria-label="theme.dark ? '切换到亮色' : '切换到暗色'" @click="theme.toggle()">
              <Sunny v-if="theme.dark" /><Moon v-else />
            </button>
          </UiTooltip>
          <UiDropdown placement="bottomRight">
            <button class="ui-user-trigger" type="button" aria-label="用户菜单">
              <UiAvatar :text="auth.username || 'U'" />
              <span class="ui-user-trigger__name">{{ auth.username }}</span>
              <ArrowDown />
            </button>
            <template #overlay>
              <UiMenu>
                <UiMenuLabel>当前角色：{{ roleLabel }}</UiMenuLabel>
                <UiMenuDivider />
                <UiMenuItem :icon="Iphone" @click="onCommand('bindapp')">绑定 APP</UiMenuItem>
                <UiMenuItem :icon="theme.dark ? Sunny : Moon" @click="onCommand('theme')">
                  {{ theme.dark ? '亮色外观' : '暗色外观' }}
                </UiMenuItem>
                <UiMenuDivider />
                <UiMenuItem danger :icon="SwitchButton" @click="onCommand('logout')">退出登录</UiMenuItem>
              </UiMenu>
            </template>
          </UiDropdown>
        </div>
      </header>

      <main class="ui-content">
        <div class="ui-page">
          <UiPageHeader :title="String(route.meta.title || '')" :description="String(route.meta.desc || '')">
            <template #meta>
              <UiStatusPill :label="roleLabel" tone="info" :dot="false" />
            </template>
          </UiPageHeader>
          <router-view v-slot="{ Component }">
            <component :is="Component" />
          </router-view>
        </div>
      </main>
    </div>

    <nav class="ui-mobilebar" aria-label="快捷导航">
      <router-link
        v-for="item in mobileItems"
        :key="item.path"
        :to="item.path"
        class="ui-mobilebar__item"
        :class="{ 'is-active': route.path === item.path }"
      >
        <component :is="item.icon" /><span>{{ item.label }}</span>
      </router-link>
      <button class="ui-mobilebar__item" type="button" @click="drawerOpen = true">
        <MoreFilled /><span>更多</span>
      </button>
    </nav>

    <AppBindDialog v-model:open="bindDlg" />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Odometer, Connection, Coin, Shop, Box, Monitor, Timer, Folder, Cpu,
  Share, Stamp, Document, Bell, Avatar, Setting, Expand, Fold, Sunny, Moon,
  ArrowDown, SwitchButton, Menu, MoreFilled, Tunnel, Shield, Iphone, Aim, Rocket
} from '../ui/icons'
import AppBindDialog from '../components/AppBindDialog.vue'
import api from '../api'
import { useAuth } from '../stores/auth'
import { t as tr } from '../i18n'
import { useTheme } from '../stores/theme'
import { useBrand } from '../stores/brand'

const auth = useAuth()
const theme = useTheme()
const brand = useBrand()
const route = useRoute()
const router = useRouter()

// 折叠状态：用户手动切换并持久化（下次打开保持）
const collapsed = ref(localStorage.getItem('wm_rail_mini') === '1')
const drawerOpen = ref(false)
const bindDlg = ref(false)
const isMobile = ref(false)
const secure = location.protocol === 'https:'

const ROLE_LABEL: Record<string, string> = { admin: '管理员', operator: '操作员', viewer: '只读' }
const roleLabel = computed(() => ROLE_LABEL[auth.role] || '未登录')
const brandName = computed(() => brand.name.value || '寒语馨面板')
const brandMark = computed(() => brandName.value.slice(0, 1))

const navGroups = computed(() =>
  allNavGroups.value
    .map(g => ({ ...g, items: g.items.filter((i: any) => !hiddenNav.value.has(i.path)) }))
    .filter(g => g.items.length > 0)
)

// allNavGroups 完整导航（未被「侧边栏功能开关」过滤；仪表盘/系统设置不可隐藏）
const allNavGroups = computed(() => [
  { label: tr('概览'), items: [{ path: '/dashboard', label: tr('仪表盘'), icon: Odometer }] },
  {
    label: tr('站点与服务'),
    items: [
      { path: '/website', label: tr('网站'), icon: Connection },
      { path: '/dns', label: tr('域名解析'), icon: Aim },
      { path: '/databases', label: tr('数据库'), icon: Coin },
      { path: '/softstore', label: tr('软件商店'), icon: Shop },
      { path: '/mcserver', label: tr('MC开服'), icon: Rocket },
      { path: '/dockerstore', label: tr('Docker 容器管理'), icon: Box },
      ...(auth.role !== 'viewer' ? [{ path: '/terminal', label: tr('终端'), icon: Monitor }] : [])
    ]
  },
  {
    label: tr('系统运维'),
    items: [
      { path: '/tasks', label: tr('任务告警'), icon: Timer },
      { path: '/files', label: tr('文件管理'), icon: Folder },
      { path: '/proc', label: tr('进程管理'), icon: Cpu },
      { path: '/tunnel', label: tr('隧道穿透'), icon: Tunnel },
      { path: '/nodes', label: tr('节点管理'), icon: Share },
      { path: '/security', label: tr('安全中心'), icon: Shield },
      { path: '/certs', label: tr('SSL 证书'), icon: Stamp }
    ]
  },
  {
    label: tr('面板'),
    items: [
      { path: '/audit', label: tr('审计日志'), icon: Document },
      { path: '/notify', label: tr('通知与存储'), icon: Bell },
      ...(auth.role === 'admin' ? [{ path: '/users', label: tr('用户管理'), icon: Avatar }] : []),
      { path: '/setting', label: tr('系统设置'), icon: Setting }
    ]
  }
])

// 侧边栏功能开关：隐藏的导航项（全局设置，系统设置页可配；加载失败保持全部显示）
const hiddenNav = ref<Set<string>>(new Set())

async function loadNavHidden() {
  try {
    const d: any = await api.get('/setting/nav')
    hiddenNav.value = new Set(d.hidden || [])
  } catch { /* 保持全部显示 */ }
}

const mobileItems = computed(() =>
  [
    { path: '/dashboard', label: tr('仪表盘'), icon: Odometer },
    { path: '/website', label: tr('网站'), icon: Connection },
    { path: '/tasks', label: tr('任务告警'), icon: Timer },
    { path: '/files', label: tr('文件'), icon: Folder }
  ].filter(i => !hiddenNav.value.has(i.path))
)

function go(path: string) {
  router.push(path)
  drawerOpen.value = false
}

function toggleRail() {
  collapsed.value = !collapsed.value
  localStorage.setItem('wm_rail_mini', collapsed.value ? '1' : '0')
}

async function onCommand(cmd: string) {
  if (cmd === 'bindapp') bindDlg.value = true
  if (cmd === 'theme') theme.toggle()
  if (cmd === 'logout') {
    await auth.logout()
    router.push('/login')
  }
}

let mql: MediaQueryList | null = null
function onViewport(e: MediaQueryListEvent | MediaQueryList) {
  isMobile.value = e.matches
  if (!e.matches) drawerOpen.value = false
}
watch(() => route.fullPath, () => { drawerOpen.value = false })
onMounted(() => {
  brand.load()
  loadNavHidden()
  mql = window.matchMedia('(max-width: 900px)')
  onViewport(mql)
  mql.addEventListener('change', onViewport)
})
onBeforeUnmount(() => mql?.removeEventListener('change', onViewport))
</script>
