import { useEffect, useState } from 'react'
import api from '../../api'
import { confirmBox, promptBox, toast } from '../../feedback'

export type DbEngine = 'mysql' | 'pg'
export interface DBConfig { host: string; port: number; user: string; password: string; ssl_mode?: string }
export interface MySQLUser { user: string; host: string }
export interface MySQLData { dbs: Array<{ name: string }>; users: MySQLUser[] }
export interface PGData { dbs: string[]; users: string[] }
export interface BackupFile { file: string; size: number; time: string }

const defaultMySQL: DBConfig = { host: '127.0.0.1', port: 3306, user: 'root', password: '' }
const defaultPG: DBConfig = { host: '127.0.0.1', port: 5432, user: 'postgres', password: '', ssl_mode: 'disable' }

export function fmtSize(size: number): string {
  if (size >= 1048576) return `${(size / 1048576).toFixed(1)} MB`
  if (size >= 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${size} B`
}

export function useDatabasesModel() {
  const [engine, setEngine] = useState<'mysql' | 'pg' | 'backup'>('mysql')
  const [mysql, setMySQL] = useState<DBConfig>({ ...defaultMySQL })
  const [pg, setPG] = useState<DBConfig>({ ...defaultPG })
  const [mysqlData, setMySQLData] = useState<MySQLData>({ dbs: [], users: [] })
  const [pgData, setPGData] = useState<PGData>({ dbs: [], users: [] })
  const [backupDb, setBackupDb] = useState('')
  const [backupFiles, setBackupFiles] = useState<BackupFile[]>([])
  const [backupRunning, setBackupRunning] = useState(false)
  const [bkLoading, setBkLoading] = useState(false)
  const [dbStatus, setDBStatus] = useState<{ mysql?: { installed?: boolean }; pg?: { installed?: boolean } }>({})
  const [mysqlMissing, setMySQLMissing] = useState(false)
  const [pgMissing, setPGMissing] = useState(false)
  const [probeError, setProbeError] = useState('') // WEB-21：探测失败区别于未安装
  const [installingDb, setInstallingDb] = useState<string | false>(false)
  const [dataLoading, setDataLoading] = useState(false)

  const loadBackups = async () => {
    setBkLoading(true)
    try { setBackupFiles(await api.get('/dbmgr/backup/list') as BackupFile[]) } finally { setBkLoading(false) }
  }
  const runBackup = async () => {
    const index = backupDb.indexOf(':')
    if (index < 0) return toast.warning('请先选择要备份的数据库')
    const selectedEngine = backupDb.slice(0, index)
    const database = backupDb.slice(index + 1)
    setBackupRunning(true)
    try {
      const result = await api.post('/dbmgr/backup', { engine: selectedEngine, database }, { timeout: 1200000 }) as { file?: string }
      toast.success('备份完成：' + (result.file || ''))
      void loadBackups()
    } finally { setBackupRunning(false) }
  }
  const downloadBackup = (row: BackupFile) => window.open('/api/dbmgr/backup/download?file=' + encodeURIComponent(row.file))
  const deleteBackup = async (row: BackupFile) => {
    try { await confirmBox({ title: '删除备份', content: `确认删除备份「${row.file}」？`, danger: true }) } catch { return }
    await api.delete('/dbmgr/backup', { params: { file: row.file } })
    toast.success('已删除')
    void loadBackups()
  }

  const loadCfg = async () => {
    const config = await api.get('/dbmgr/config') as { mysql?: Partial<DBConfig>; pg?: Partial<DBConfig> }
    setMySQL((current) => ({ ...current, ...config.mysql, password: '' }))
    setPG((current) => ({ ...current, ...config.pg, password: '' }))
  }
  const saveCfg = async (selected: DbEngine) => {
    if (selected === 'mysql') await api.post('/dbmgr/mysql-config', { ...mysql })
    else await api.post('/dbmgr/pg-config', { ...pg })
    toast.success('已保存')
  }
  const testConn = async (selected: DbEngine) => {
    await saveCfg(selected)
    await api.post('/dbmgr/test', { engine: selected })
    toast.success('连接成功')
  }

  const loadData = async (selected: DbEngine = engine === 'pg' ? 'pg' : 'mysql', status?: typeof dbStatus) => {
    // status 显式传入：初始化/安装链里 setDBStatus 后同链闭包仍是旧值（stale closure）
    const statusNow = status ?? dbStatus
    setDataLoading(true)
    try {
      if (selected === 'mysql') {
        if (!statusNow.mysql?.installed) { setMySQLMissing(true); return }
        setMySQLMissing(false)
        try {
          const databases = await api.get('/dbmgr/mysql/databases') as Array<{ name: string }> & { installed?: boolean }
          if (databases && typeof databases === 'object' && databases.installed === false) { setMySQLMissing(true); return }
          setMySQLData({ dbs: databases, users: [] })
          const users = await api.get('/dbmgr/mysql/users') as MySQLUser[]
          setMySQLData((current) => ({ ...current, users }))
          setProbeError('')
        } catch (error) {
          // WEB-21：网络/权限失败区别于未安装——保留连接配置与重试，不诱导重装
          setProbeError((error as Error).message || '数据库查询失败')
        }
      } else {
        if (!statusNow.pg?.installed) { setPGMissing(true); return }
        setPGMissing(false)
        try {
          const databases = await api.get('/dbmgr/pg/databases') as string[] & { installed?: boolean }
          if (databases && typeof databases === 'object' && databases.installed === false) { setPGMissing(true); return }
          setPGData({ dbs: databases, users: [] })
          const users = await api.get('/dbmgr/pg/users') as string[]
          setPGData((current) => ({ ...current, users }))
          setProbeError('')
        } catch (error) {
          setProbeError((error as Error).message || '数据库查询失败')
        }
      }
    } finally { setDataLoading(false) }
  }

  // WEB-21：故障/未运行时保留连接配置与重新探测入口——错误端口、403、网络失败
  // 均可在不重装情况下恢复管理（不诱导以重装解决网络问题）。
  const openConfig = () => {
    setMySQLMissing(false)
    setPGMissing(false)
    setProbeError('')
    void loadStatus().then(() => { void loadData() })
  }
  const loadStatus = async () => {
    // 返回本次结果供同链后续调用使用（闭包里的 dbStatus 是旧的）
    try { const status = await api.get('/dbmgr/status') as typeof dbStatus; setDBStatus(status); return status } catch { setDBStatus({}); return {} }
  }
  const changeEngine = (next: 'mysql' | 'pg' | 'backup') => {
    setEngine(next)
    if (next !== 'backup') void loadData(next)
  }
  const installDb = async (kind: 'mysql' | 'mariadb') => {
    setInstallingDb(kind)
    try {
      const result = await api.post('/dbmgr/install-' + kind, {}, { timeout: 1500000 }) as { message?: string }
      toast.success(result?.message || '安装完成')
      const status = await loadStatus()
      await loadCfg()
      await loadData('mysql', status)
    } finally { setInstallingDb(false) }
  }
  const uninstallDb = async (selected: 'mysql' | 'postgresql') => {
    const label = selected === 'mysql' ? 'MySQL/MariaDB' : 'PostgreSQL'
    try { await confirmBox({ title: '卸载服务', content: `确认卸载 ${label} 服务？数据库管理功能将不可用。`, danger: true }) } catch { return }
    let removeData = false
    try {
      await confirmBox({ title: '删除数据', content: '是否同时删除数据目录（/var/lib 下全部库文件，不可恢复）？', okText: '删除数据', cancelText: '保留数据', danger: true })
      removeData = true
    } catch { removeData = false }
    setInstallingDb('uninstall')
    try {
      const result = await api.post('/dbmgr/uninstall', { engine: selected, remove_data: removeData }, { timeout: 620000 }) as { message?: string }
      toast.success(result?.message || '卸载完成')
      const status = await loadStatus()
      await loadCfg()
      await loadData(selected === 'mysql' ? 'mysql' : 'pg', status)
    } finally { setInstallingDb(false) }
  }

  const ask = async (title: string, content: string, value = ''): Promise<string | null> => {
    try { return (await promptBox({ title, content, value })).value } catch { return null }
  }
  const askPwd = async (): Promise<string | null> => {
    try { return (await promptBox({ title: '创建用户', content: '输入密码（至少 6 位）', type: 'password' })).value } catch { return null }
  }
  const createDb = async (selected: DbEngine) => {
    const name = await ask('创建数据库', '输入数据库名（字母数字下划线）')
    if (!name) return
    await api.post(`/dbmgr/${selected}/databases`, { name })
    toast.success('已创建')
    void loadData(selected)
  }
  const dropDb = async (selected: DbEngine, name: string) => {
    try { await confirmBox({ title: '高危操作', content: `确认删除数据库「${name}」？数据不可恢复！`, danger: true }) } catch { return }
    await api.delete(`/dbmgr/${selected}/databases/${name}`)
    void loadData(selected)
  }
  const createUser = async (selected: DbEngine) => {
    const name = await ask('创建用户', selected === 'mysql' ? '输入用户名' : '输入角色名')
    if (!name) return
    const password = await askPwd()
    if (!password) return
    if (selected === 'mysql') {
      const host = await ask('访问主机', '允许连接的主机（% 为任意）', '%')
      if (host == null) return
      await api.post('/dbmgr/mysql/users', { name, host, password })
    } else await api.post('/dbmgr/pg/users', { name, password })
    toast.success('已创建')
    void loadData(selected)
  }
  const dropUser = async (selected: DbEngine, row: string | MySQLUser) => {
    const label = selected === 'mysql' ? `${(row as MySQLUser).user}@${(row as MySQLUser).host}` : String(row)
    try { await confirmBox({ title: '确认', content: `确认删除用户「${label}」？`, danger: true }) } catch { return }
    if (selected === 'mysql') {
      const user = row as MySQLUser
      await api.delete(`/dbmgr/mysql/users/${user.user}/${user.host}`)
    } else await api.delete(`/dbmgr/pg/users/${row}`)
    void loadData(selected)
  }
  const grant = async (selected: DbEngine) => {
    const user = await ask('授权', '输入用户名')
    if (!user) return
    const db = await ask('授权', '输入数据库名')
    if (!db) return
    if (selected === 'mysql') {
      const host = await ask('用户主机', '用户的主机（如 % 或 localhost）', '%')
      if (host == null) return
      await api.post('/dbmgr/mysql/grant', { user, host, db })
    } else await api.post('/dbmgr/pg/grant', { user, db })
    toast.success('已授权')
  }

  useEffect(() => {
    let cancelled = false
    const timer = window.setTimeout(() => {
      void loadBackups()
      void (async () => {
        const status = await loadStatus()
        if (cancelled) return
        await loadCfg()
        if (cancelled) return
        await loadData('mysql', status)
      })()
    }, 0)
    return () => { cancelled = true; window.clearTimeout(timer) }
    // 初始化仅执行一次；后续状态变更由显式操作触发对应加载函数。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const svc = engine === 'mysql'
    ? { tone: mysqlMissing ? 'warn' as const : 'ok' as const, label: mysqlMissing ? 'MySQL / MariaDB 未运行' : 'MySQL / MariaDB 已就绪' }
    : engine === 'pg'
      ? { tone: pgMissing ? 'warn' as const : 'ok' as const, label: pgMissing ? 'PostgreSQL 未运行' : 'PostgreSQL 已就绪' }
      : { tone: 'neutral' as const, label: `${backupFiles.length} 个备份文件` }

  return {
    engine, changeEngine, mysql, setMySQL, pg, setPG, mysqlData, pgData, dataLoading, svc, mysqlMissing, pgMissing, probeError, openConfig, installingDb,
    backupDb, setBackupDb, backupFiles, backupRunning, bkLoading, runBackup, loadBackups, downloadBackup, deleteBackup,
    saveCfg, testConn, loadData, installDb, uninstallDb, createDb, dropDb, createUser, dropUser, grant
  }
}
