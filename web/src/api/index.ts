import axios from 'axios'
import { ElMessage } from '../antd-compat'
import router from '../router'

const api = axios.create({ baseURL: '/api', timeout: 30000 })

api.interceptors.response.use(
  (resp) => {
    const d = resp.data
    if (d && typeof d === 'object' && 'code' in d) {
      if (d.code !== 0) {
        // N23：调用方可传 silent 静默本次错误弹窗（如升级等待轮询）
        if (!(resp.config as any)?.silent) ElMessage.error(d.msg || '操作失败')
        // 统一包装为 Error：裸对象 rejection 会在 Vue 全局 errorHandler 里打印成 "Object" 难以排查
        return Promise.reject(new Error(d.msg || '操作失败'))
      }
      return d.data
    }
    return d
  },
  (err) => {
    if (err.response?.status === 401) {
      router.push('/login')
    } else if (!(err.config as any)?.silent) {
      ElMessage.error(err.response?.data?.msg || err.message || '网络错误')
    }
    return Promise.reject(err)
  }
)

export default api
