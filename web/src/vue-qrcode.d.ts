// vue-qrcode 自带的 defineComponent 泛型（Omit<..., never> 合成签名）与 volar 的
// 模板 prop 检查不兼容（参数类型 Partial<{}> & ... 无法通过任何合法 props）。
// 以环境模块声明覆盖包类型，按库的真实运行时 props（validator 同样接受的取值）重新声明。
declare module 'vue-qrcode' {
  import type { DefineComponent } from 'vue'

  type Props = {
    value?: string
    width?: number
    margin?: number
    scale?: number
    version?: number
    errorCorrectionLevel?: 'L' | 'M' | 'Q' | 'H' | 'low' | 'medium' | 'quartile' | 'high'
    maskPattern?: number
    color?: Record<string, string>
    type?: 'image/png' | 'image/jpeg' | 'image/webp'
    quality?: number
  }

  const QrcodeVue: DefineComponent<Props>
  export default QrcodeVue
}
