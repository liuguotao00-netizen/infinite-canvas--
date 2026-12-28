import { Component, type ErrorInfo, type ReactNode } from "react";

import { isChunkLoadError } from "@/shared/lib/chunk-error";
import {
    downloadClientDiagnosticsReport,
    recordClientDiagnostic,
    submitClientDiagnosticsReport,
} from "@/shared/lib/client-diagnostics";

type ErrorBoundaryProps = { children: ReactNode; resetKey?: string | number };
type ErrorBoundaryState = {
    hasError: boolean;
    message: string;
    submitting: boolean;
    reportId: string;
    reportError: string;
};

const INITIAL_STATE: ErrorBoundaryState = {
    hasError: false,
    message: "",
    submitting: false,
    reportId: "",
    reportError: "",
};

/**
 * 全局渲染错误边界：只捕获组件渲染异常，避免整页白屏。
 * 懒加载 chunk 失败不在此吞掉，继续向上抛给路由 errorElement/重载逻辑处理。
 */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
    state: ErrorBoundaryState = INITIAL_STATE;

    static getDerivedStateFromError(error: unknown): Partial<ErrorBoundaryState> {
        if (isChunkLoadError(error)) throw error;
        return {
            hasError: true,
            message: error instanceof Error ? error.message : "页面渲染失败",
            submitting: false,
            reportId: "",
            reportError: "",
        };
    }

    componentDidUpdate(previous: ErrorBoundaryProps) {
        if (this.state.hasError && previous.resetKey !== this.props.resetKey) {
            this.setState(INITIAL_STATE);
        }
    }

    componentDidCatch(error: Error, info: ErrorInfo) {
        console.error("[ui] unexpected render error", error, info.componentStack);
        if (isChunkLoadError(error)) return;
        recordClientDiagnostic({
            level: "error",
            category: "runtime",
            code: "react_render_error",
            message: error.message || "页面渲染失败",
            route: typeof window !== "undefined" ? window.location.pathname : undefined,
            detail: [error.stack, info.componentStack].filter(Boolean).join("\n"),
        });
    }

    private handleSubmitReport = async () => {
        if (this.state.submitting) return;
        this.setState({ submitting: true, reportError: "" });
        try {
            const result = await submitClientDiagnosticsReport({
                summary: this.state.message || "页面渲染失败",
                context: { source: "global_error_boundary" },
            });
            this.setState({ submitting: false, reportId: result.id, reportError: "" });
        } catch (error) {
            this.setState({
                submitting: false,
                reportError: error instanceof Error && error.message ? error.message : "上报诊断失败，请尝试导出日志",
            });
        }
    };

    private handleExportReport = () => {
        downloadClientDiagnosticsReport({
            summary: this.state.message || "页面渲染失败",
            context: { source: "global_error_boundary" },
        });
    };

    render() {
        if (!this.state.hasError) return this.props.children;
        return (
            <div role="alert" className="flex min-h-[40vh] flex-col items-center justify-center gap-3 p-6 text-center">
                <h1 className="text-base font-semibold text-foreground">页面暂时无法显示</h1>
                <p className="max-w-md break-words text-sm text-muted-foreground">{this.state.message || "请刷新页面后重试"}</p>
                <div className="flex flex-wrap items-center justify-center gap-2">
                    <button
                        type="button"
                        className="rounded-md border border-border px-3 py-1.5 text-sm text-foreground transition hover:bg-muted"
                        onClick={() => window.location.reload()}
                    >
                        刷新页面
                    </button>
                    <button
                        type="button"
                        disabled={this.state.submitting}
                        className="rounded-md border border-border px-3 py-1.5 text-sm text-foreground transition hover:bg-muted disabled:opacity-60"
                        onClick={() => void this.handleSubmitReport()}
                    >
                        {this.state.submitting ? "正在上报..." : "一键上报诊断"}
                    </button>
                    <button
                        type="button"
                        className="rounded-md border border-border px-3 py-1.5 text-sm text-foreground transition hover:bg-muted"
                        onClick={this.handleExportReport}
                    >
                        导出诊断日志
                    </button>
                </div>
                {this.state.reportId ? (
                    <p className="text-xs text-emerald-600 dark:text-emerald-400">
                        诊断已上报，报告编号：<span className="font-mono">{this.state.reportId}</span>
                    </p>
                ) : null}
                {this.state.reportError ? (
                    <p className="text-xs text-red-600 dark:text-red-400">{this.state.reportError}</p>
                ) : null}
            </div>
        );
    }
}
