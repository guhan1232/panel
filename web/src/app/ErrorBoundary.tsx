import { Component, type ErrorInfo, type ReactNode } from 'react'

interface Props {
  children: ReactNode
}

interface State {
  error: Error | null
}

// 根级错误边界：接住渲染期异常并给出可恢复 UI（对应 Vue 全局 errorHandler 的兜底职责）。
export class ErrorBoundary extends Component<Props, State> {
  override state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  override componentDidCatch(error: Error, info: ErrorInfo): void {
    console.error('[boundary]', error, info.componentStack)
  }

  override render(): ReactNode {
    const { error } = this.state
    if (!error) return this.props.children
    return (
      <div className="flex min-h-full flex-col bg-background p-8">
        {/* 左对齐卡片式错误页（替代旧版居中堆叠） */}
        <div className="flex max-w-xl flex-col items-start gap-3 rounded-2xl border border-separator bg-surface p-6">
          <div className="text-lg font-semibold text-foreground">页面出错了</div>
          <div className="break-all text-sm text-muted">{error.message}</div>
          <button
            type="button"
            className="mt-2 rounded-lg bg-accent px-4 py-2 text-sm font-medium text-accent-foreground hover:opacity-90"
            onClick={() => { this.setState({ error: null }); window.location.href = '/' }}
          >
            返回首页
          </button>
        </div>
      </div>
    )
  }
}
