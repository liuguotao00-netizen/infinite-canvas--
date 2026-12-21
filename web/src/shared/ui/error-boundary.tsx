"use client";

import { Component, type ErrorInfo, type ReactNode } from "react";

import { isChunkLoadError } from "@/shared/lib/chunk-error";

type ErrorBoundaryProps = { children: ReactNode; resetKey?: string | number };
type ErrorBoundaryState = { hasError: boolean; message: string };

/**
 * 全局渲染错误边界：只捕获组件渲染异常，避免整页白屏。
 * 懒加载 chunk 失败不在此吞掉，继续向上抛给路由 errorElement/重载逻辑处理。
 */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
    state: ErrorBoundaryState = { hasError: false, message: "" };

    static getDerivedStateFromError(error: unknown): ErrorBoundaryState {
        if (isChunkLoadError(error)) throw error;
        return { hasError: true, message: error instanceof Error ? error.message : "页面渲染失败" };
    }

    componentDidUpdate(previous: ErrorBoundaryProps) {
        if (this.state.hasError && previous.resetKey !== this.props.resetKey) {
            this.setState({ hasError: false, message: "" });
        }
    }

    componentDidCatch(error: Error, info: ErrorInfo) {
        console.error("[ui] unexpected render error", error, info.componentStack);
    }

    render() {
        if (!this.state.hasError) return this.props.children;
        return (
            <div role="alert" className="flex min-h-[40vh] flex-col items-center justify-center gap-3 p-6 text-center">
                <h1 className="text-base font-semibold text-foreground">页面暂时无法显示</h1>
                <p className="max-w-md break-words text-sm text-muted-foreground">{this.state.message || "请刷新页面后重试"}</p>
                <button
                    type="button"
                    className="rounded-md border border-border px-3 py-1.5 text-sm text-foreground transition hover:bg-muted"
                    onClick={() => window.location.reload()}
                >
                    刷新页面
                </button>
            </div>
        );
    }
}
