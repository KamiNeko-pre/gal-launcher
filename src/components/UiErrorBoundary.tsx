import { Component, type ErrorInfo, type ReactNode } from "react";

// Last-resort recovery for render failures. Expected operation failures still
// belong to their owning operation and its specific recovery action.
export class UiErrorBoundary extends Component<{ children: ReactNode }, { details: string | null }> {
  state: { details: string | null } = { details: null };
  static getDerivedStateFromError(error: unknown) {
    return { details: error instanceof Error ? error.message : String(error) };
  }
  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("[renderer] interface failed", error, info.componentStack);
  }
  render() {
    if (this.state.details === null) return this.props.children;
    return <main className="library-blocked" role="alertdialog" aria-labelledby="interface-failed-title">
      <h2 id="interface-failed-title">启动器界面遇到了问题</h2>
      <p>界面暂时无法继续显示。游戏文件不会被这个错误删除。</p>
      <p>点击“重新载入界面”再试一次。尚未保存的修改可能丢失，正在运行的游戏不会被此按钮强制关闭。</p>
      <button className="play-button" onClick={() => window.location.reload()}>重新载入界面</button>
      <details><summary>查看详细信息（反馈问题时可复制）</summary><pre>{this.state.details}</pre></details>
    </main>;
  }
}
