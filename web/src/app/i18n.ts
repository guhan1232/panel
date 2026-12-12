const dictionaries: Record<string, Record<string, string>> = {
  'zh-CN': {},
  en: {
    '概览': 'Overview',
    '站点与服务': 'Sites & Services',
    '系统运维': 'Operations',
    '面板': 'Panel',
    '仪表盘': 'Dashboard',
    '网站': 'Websites',
    '数据库': 'Databases',
    '软件商店': 'Software Store',
    'MC开服': 'MC Servers',
    'Docker 容器管理': 'Docker',
    '虚拟化': 'Virtualization',
    '虚拟机与容器': 'VMs & Containers',
    '终端': 'Terminal',
    '计划任务': 'Cron Jobs',
    '告警策略': 'Alerts',
    '文件管理': 'Files',
    '进程管理': 'Processes',
    '隧道穿透': 'Tunnel',
    '节点管理': 'Nodes',
    'SSH 管理': 'SSH Admin',
    '安全中心': 'Security',
    'SSL 证书': 'SSL Certs',
    '审计日志': 'Audit Log',
    '通知与存储': 'Notify & Storage',
    '用户管理': 'Users',
    '系统设置': 'Settings',
    '登录面板': 'Sign in',
    '使用管理员分配的账号继续': 'Sign in with the account assigned by your admin',
    '用户名': 'Username',
    '密码': 'Password',
    '登录': 'Sign in',
    '两因素验证码': '2FA code',
    '图形验证码': 'CAPTCHA',
    '输入右侧字符，不区分大小写': 'Type the characters shown, case insensitive',
    '看不清？点击换一张': 'Hard to read? Click to refresh',
    '换一张图形验证码': 'Refresh CAPTCHA',
    '6 位动态码': '6-digit code',
    '或使用第三方账号登录': 'Or sign in with',
    '绑定并登录': 'Link & Sign in',
    '返回登录': 'Back to sign in',
    '启动': 'Start',
    '停止': 'Stop',
    '重启': 'Restart',
    '日志': 'Logs',
    '卸载': 'Uninstall',
    '安装': 'Install',
    '保存': 'Save',
    '取消': 'Cancel',
    '刷新': 'Refresh',
    '删除': 'Delete',
    '全部写操作均被审计': 'All write operations are audited'
  }
}

function storedLocale(): string {
  if (typeof localStorage === 'undefined') return 'zh-CN'
  // 更名迁移：旧品牌 localStorage 键 hanyuxin-locale 作为回退
  return localStorage.getItem('clupanel-locale') || localStorage.getItem('hanyuxin-locale') || 'zh-CN'
}

let locale = storedLocale()

export function setLocale(next: string): void {
  locale = next
  if (typeof localStorage !== 'undefined') localStorage.setItem('clupanel-locale', next)
}

export function getLocale(): string {
  return locale
}

export function t(key: string): string {
  if (locale === 'zh-CN') return key
  return dictionaries[locale]?.[key] ?? key
}
