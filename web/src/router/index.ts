import { createRouter, createWebHistory } from 'vue-router'
import { useAuth } from '../stores/auth'

/**
 * Routes, paths and navigation labels are protected contracts — unchanged.
 * `meta.group` / `meta.desc` only feed the shared PageHeader + breadcrumb.
 */
const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/login', component: () => import('../views/Login.vue'), meta: { title: '登录' } },
    {
      path: '/',
      component: () => import('../layouts/MainLayout.vue'),
      redirect: '/dashboard',
      children: [
        { path: 'dashboard', component: () => import('../views/Dashboard.vue'), meta: { title: '仪表盘', group: '概览', desc: '实时资源指标、运行概览与健康状态，每 3 秒自动刷新。' } },
        { path: 'website', component: () => import('../views/Website.vue'), meta: { title: '网站', group: '站点与服务', desc: '管理 Nginx 站点、域名绑定、SSL 与访问日志。' } },
        { path: 'dns', component: () => import('../views/Dns.vue'), meta: { title: '域名解析', group: '站点与服务', desc: '多云服务商解析账户与解析记录管理，支持建站自动解析 A 记录。' } },
        { path: 'databases', component: () => import('../views/Databases.vue'), meta: { title: '数据库', group: '站点与服务', desc: 'MySQL / PostgreSQL 连接配置、建库建用户与授权。' } },
        { path: 'firewall', component: () => import('../views/Firewall.vue'), meta: { title: '防火墙', group: '系统运维', desc: '统一抽象 ufw / firewalld，管理端口放行规则。' } },
        { path: 'security', component: () => import('../views/Security.vue'), meta: { title: '安全中心', group: '系统运维', desc: '盘点本机组件并联网匹配 OSV CVE 数据库，AI 补全风险分析与修复建议。' } },
        { path: 'certs', component: () => import('../views/Certs.vue'), meta: { title: 'SSL 证书', group: '系统运维', desc: '证书上传、Let’s Encrypt 签发与到期续期监控。' } },
        { path: 'paidcerts', component: () => import('../views/PaidCerts.vue'), meta: { title: '付费证书', group: '系统运维', desc: 'XinSSL 商业 SSL 证书：下单（扣余额）、DNS/文件/邮箱验证与签发后一键导入证书库。' } },
        { path: 'cron', component: () => import('../views/Cron.vue'), meta: { title: '计划任务', group: '系统运维', desc: '内置调度引擎，六类任务与完整执行历史。' } },
        { path: 'files', component: () => import('../views/Files.vue'), meta: { title: '文件管理', group: '系统运维', desc: '浏览、编辑、上传下载、压缩解压与回收站删除。' } },
        { path: 'terminal', component: () => import('../views/Terminal.vue'), meta: { title: '终端', group: '站点与服务', desc: '基于登录会话鉴权的 Web 终端，操作全程审计。' } },
        { path: 'proc', component: () => import('../views/Proc.vue'), meta: { title: '进程管理', group: '系统运维', desc: '进程与 systemd 服务的实时状态和控制。' } },
        { path: 'tunnel', component: () => import('../views/Tunnel.vue'), meta: { title: '隧道穿透', group: '系统运维', desc: 'ReTunnel 专属管理（一键安装/配置校验/重启），兼容接管 FRP 等第三方穿透工具。' } },
        { path: 'nodes', component: () => import('../views/Nodes.vue'), meta: { title: '节点管理', group: '系统运维', desc: 'Agent 反连接入、远程指标与命令执行。' } },
        { path: 'alerts', component: () => import('../views/Alerts.vue'), meta: { title: '告警策略', group: '系统运维', desc: '阈值规则与触发历史，通知渠道在「通知与存储」配置。' } },
        { path: 'softstore', component: () => import('../views/SoftStore.vue'), meta: { title: '软件商店', group: '站点与服务', desc: '浏览软件模板、安装多版本运行时，并在统一工作区管理已部署实例与下载来源。' } },
        { path: 'dockerstore', component: () => import('../views/DockerStore.vue'), meta: { title: 'Docker 容器管理', group: '站点与服务', desc: '统一管理容器模板、运行状态、镜像、网络、存储卷和 Compose 编排。' } },
        { path: 'appstore', redirect: '/softstore' },
        { path: 'audit', component: () => import('../views/Audit.vue'), meta: { title: '审计日志', group: '面板', desc: '全局写操作与登录事件留痕，支持方法 / 路径 / 用户筛选与 CSV 导出。' } },
        { path: 'notify', component: () => import('../views/Notify.vue'), meta: { title: '通知与存储', group: '面板', desc: 'SMTP、IM Webhook 与 S3 兼容对象存储配置。' } },
        { path: 'users', component: () => import('../views/Users.vue'), meta: { title: '用户管理', group: '面板', desc: '三角色 RBAC、禁用与密码重置，含防自锁保护。', admin: true } },
        { path: 'setting', component: () => import('../views/Setting.vue'), meta: { title: '系统设置', group: '面板', desc: '集中配置账号安全、外部接入、证书、反向代理与面板维护。' } }
      ]
    },
    { path: '/:pathMatch(.*)*', redirect: '/' }
  ]
})

router.beforeEach(async (to) => {
  if (to.path === '/login') return true
  const auth = useAuth()
  if (!auth.checked) await auth.fetchMe()
  if (!auth.username) return '/login'
  if (to.meta.admin && auth.role !== 'admin') return '/dashboard'
  return true
})

export default router
