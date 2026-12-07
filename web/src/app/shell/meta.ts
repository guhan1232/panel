// 页面元信息（标题/分组/描述/权限）——从 vue-router meta 平移，路径契约不变。
// 顶栏面包屑与守卫按路径查表；query/子路径走最长前缀匹配。
export interface PageMeta {
  title: string
  group?: string
  desc?: string
  admin?: boolean
  public?: boolean
}

export const PAGE_META: Record<string, PageMeta> = {
  '/login': { title: '登录' },
  '/dashboard': { title: '仪表盘', group: '概览', desc: '实时资源指标、运行概览与健康状态，每 3 秒自动刷新。' },
  '/website': { title: '网站', group: '站点与服务', desc: '管理 Nginx 站点、域名绑定、SSL 与访问日志。' },
  '/dns': { title: '域名解析', group: '站点与服务', desc: '多云服务商解析账户与解析记录管理，支持建站自动解析 A 记录。' },
  '/databases': { title: '数据库', group: '站点与服务', desc: 'MySQL / PostgreSQL 连接配置、建库建用户与授权。' },
  '/tasks': { title: '任务告警', group: '系统运维', desc: '计划任务调度与告警策略，合并视图按 Tab 切换。' },
  '/security': { title: '安全中心', group: '系统运维', desc: '防火墙规则与系统安全盘点，合并视图按 Tab 切换。' },
  '/certs': { title: 'SSL 证书', group: '系统运维', desc: '证书上传、Let’s Encrypt 免费签发、付费证书购买与到期续期监控。' },
  '/files': { title: '文件管理', group: '系统运维', desc: '浏览、编辑、上传下载、压缩解压与回收站删除。' },
  '/terminal': { title: '终端', group: '站点与服务', desc: '基于登录会话鉴权的 Web 终端，操作全程审计。' },
  '/proc': { title: '进程管理', group: '系统运维', desc: '进程与 systemd 服务的实时状态和控制。' },
  '/tunnel': { title: '隧道穿透', group: '系统运维', desc: 'ReTunnel 专属管理（一键安装/配置校验/重启），兼容接管 FRP 等第三方穿透工具。' },
  '/nodes': { title: '节点管理', group: '系统运维', desc: 'Agent 反连接入、远程指标与命令执行。' },
  '/ssh': { title: 'SSH 管理', group: '系统运维', desc: '管理面板所在服务器的 SSH：修改本机登录密码、部署密钥启用密钥登录、密码/密钥认证切换（防自锁）、生成连接配置。' },
  '/softstore': { title: '软件商店', group: '站点与服务', desc: '浏览软件模板、安装多版本运行时，并在统一工作区管理已部署实例与下载来源。' },
  '/mcserver': { title: 'MC开服', group: '站点与服务', desc: 'Minecraft 开服器：镜像源一键下载服务端核心、自动 Java 环境、进程守护与 Web 控制台，联动防火墙、计划任务、文件与隧道。' },
  '/dockerstore': { title: 'Docker 容器管理', group: '站点与服务', desc: '统一管理容器模板、运行状态、镜像、网络、存储卷和 Compose 编排。' },
  '/virtualization': { title: '虚拟机与容器', group: '虚拟化', desc: 'LXC 容器、KVM 虚拟机与 Incus 三入口：环境检测、实例创建与管理、镜像、控制台。' },
  '/audit': { title: '审计日志', group: '面板', desc: '全局写操作与登录事件留痕，支持方法 / 路径 / 用户筛选与 CSV 导出。' },
  '/notify': { title: '通知与存储', group: '面板', desc: 'SMTP、IM Webhook 与 S3 兼容对象存储配置。' },
  '/users': { title: '用户管理', group: '面板', desc: '三角色 RBAC、禁用与密码重置，含防自锁保护。', admin: true },
  '/setting': { title: '系统设置', group: '面板', desc: '集中配置外观导航、账号安全、API 与 MCP、应用集成、网络证书与面板维护。' },
  '/dev/hello': { title: 'React Hello', public: true },
  '/dev/kit': { title: 'HeroUI Kit Gallery', public: true }
}

export function metaForPath(pathname: string): PageMeta | undefined {
  const exact = PAGE_META[pathname]
  if (exact) return exact
  let best: PageMeta | undefined
  let bestLen = 0
  for (const key of Object.keys(PAGE_META)) {
    if (pathname.startsWith(`${key}/`) && key.length > bestLen) {
      best = PAGE_META[key]
      bestLen = key.length
    }
  }
  return best
}
