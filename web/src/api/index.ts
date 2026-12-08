import axios from 'axios'
import { navigate } from '../app/nav'
import { toast } from '../feedback'
import { invalidateSession } from './session-guard'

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
        if (!resp.config.silent) toast.error(d.msg || '操作失败')
        // 统一包装为 Error：裸对象 rejection 会在 Vue 全局 errorHandler 里打印成 "Object" 难以排查
        return Promise.reject(new Error(d.msg || '操作失败'))
      }
      return d.data
    }
    return d
  },
  (err) => {
    // WEB-10：请求取消（AbortController/超时取消）不是业务失败——静默拒绝不弹提示
    const canceled = err.code === 'ERR_CANCELED' || err.name === 'CanceledError' || err.name === 'AbortError'
    if (err.response?.status === 401) {
      // WEB-01：401 集中失效——清空认证缓存并递增代次（防止旧身份在过期后经
      // 后退/慢响应恢复），再导航登录页。
      invalidateSession()
      navigate('/login')
    } else if (!err.config?.silent && !canceled) {
      toast.error(err.response?.data?.msg || err.message || '网络错误')
    }
    return Promise.reject(err)
  }
)

export default api
