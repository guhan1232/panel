import axios from 'axios'
import { ElMessage } from '../antd-compat'
import router from '../router'

declare module 'axios' {
  export interface AxiosRequestConfig {
    /** N23：置顶本次请求的错误弹窗（如升级等待轮询） */
    silent?: boolean
  }
}

const api = axios.create({ baseURL: '/api', timeout: 30000 })

api.interceptors.response.use(
  (resp) => {
    const d = resp.data
    if (d && typeof d === 'object' && 'code' in d) {
      if (d.code !== 0) {
        if (!resp.config.silent) ElMessage.error(d.msg || '操作失败')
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
    } else if (!err.config?.silent) {
      ElMessage.error(err.response?.data?.msg || err.message || '网络错误')
    }
    return Promise.reject(err)
  }
)

export default api
