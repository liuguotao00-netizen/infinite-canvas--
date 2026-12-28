import { Component, Fragment, type ErrorInfo, type ReactNode } from "react";
import { AlertTriangle, RotateCcw, Trash2 } from "lucide-react";

import { getNodeSpec } from "@/features/canvas/editor/node-registry";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { isChunkLoadError } from "@/shared/lib/chunk-error";
import { recordClientDiagnostic } from "@/shared/lib/client-diagnostics";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData } from "@/shared/types/canvas";

type CanvasNodeErrorBoundaryProps = {
    node: CanvasNodeData;
    projectId?: string;
    readOnly?: boolean;
    onRemoveNode?: (nodeId: string) => void;
    children: ReactNode;
};

type CanvasNodeErrorBoundaryState = {
    hasError: boolean;
    message: string;
    retryKey: number;
};

function inferCanvasProjectIdFromLocation(): string | undefined {
    if (typeof window === "undefined" || !window.location?.pathname) return undefined;
    const match = /^\/canvas\/([^/?#]+)/.exec(window.location.pathname);
    if (!match?.[1] || match[1] === "share") return undefined;
    return match[1];
}

function stopCanvasPropagation(event: { stopPropagation: () => void }) {
    event.stopPropagation();
}

function CanvasNodeErrorFallback({
    node,
    readOnly,
    errorText,
    onRetry,
    onRemove,
}: {
    node: CanvasNodeData;
    readOnly: boolean;
    errorText: string;
    onRetry: () => void;
    onRemove?: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const spec = getNodeSpec(node.type);
    const nodeTitle = node.title?.trim() || spec?.title || "未命名节点";
    const nodeTypeLabel = spec?.label || node.type;

    return (
        <div
            role="alert"
            data-node-id={node.id}
            data-node-error-boundary="true"
            className="node-element absolute z-20 flex select-none flex-col justify-between overflow-hidden rounded-2xl border p-3.5 shadow-lg backdrop-blur-sm"
            style={{
                transform: `translate(${node.position.x}px, ${node.position.y}px)`,
                width: node.width,
                height: node.height,
                minWidth: 220,
                minHeight: 140,
                background: theme.toolbar.panel,
                color: theme.node.text,
                borderColor: `color-mix(in srgb, var(--destructive) 48%, ${theme.node.stroke})`,
            }}
            onPointerDown={stopCanvasPropagation}
            onMouseDown={stopCanvasPropagation}
            onWheel={stopCanvasPropagation}
        >
            <div className="flex min-w-0 items-start gap-2">
                <span
                    className="mt-0.5 flex size-6 shrink-0 items-center justify-center rounded-lg"
                    style={{
                        background: `color-mix(in srgb, var(--destructive) 12%, ${theme.node.panel})`,
                        color: "var(--destructive)",
                    }}
                >
                    <AlertTriangle className="size-3.5" aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                        <span
                            className="truncate text-xs font-semibold"
                            style={{ color: theme.node.text }}
                            title={nodeTitle}
                        >
                            {nodeTitle}
                        </span>
                        <span
                            className="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium"
                            style={{ background: theme.node.fill, color: theme.node.label }}
                        >
                            {nodeTypeLabel}
                        </span>
                    </div>
                    <p
                        className="mt-1 line-clamp-3 break-words text-xs leading-relaxed"
                        style={{ color: "var(--destructive)" }}
                        title={errorText}
                    >
                        {errorText}
                    </p>
                </div>
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-2">
                <button
                    type="button"
                    className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs font-medium transition-opacity hover:opacity-85"
                    style={{
                        borderColor: theme.node.stroke,
                        background: theme.node.fill,
                        color: theme.node.text,
                    }}
                    onClick={onRetry}
                >
                    <RotateCcw className="size-3" aria-hidden="true" />
                    重试渲染
                </button>
                {!readOnly && onRemove ? (
                    <button
                        type="button"
                        className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs font-medium transition-opacity hover:opacity-85"
                        style={{
                            borderColor: `color-mix(in srgb, var(--destructive) 35%, ${theme.node.stroke})`,
                            background: `color-mix(in srgb, var(--destructive) 10%, ${theme.node.panel})`,
                            color: "var(--destructive)",
                        }}
                        onClick={onRemove}
                    >
                        <Trash2 className="size-3" aria-hidden="true" />
                        移除节点
                    </button>
                ) : null}
            </div>
        </div>
    );
}

/**
 * 单节点级渲染错误边界：
 * - 将单个画布节点的渲染异常隔离在其自身坐标卡片内，避免整张画布白屏；
 * - 遇到动态导入 chunk 加载失败时原样重新抛出，交由路由级重载策略处理；
 * - 支持递增内部 retryKey 真正重建节点子树，以及在非只读模式下移除故障节点。
 */
export class CanvasNodeErrorBoundary extends Component<CanvasNodeErrorBoundaryProps, CanvasNodeErrorBoundaryState> {
    state: CanvasNodeErrorBoundaryState = {
        hasError: false,
        message: "",
        retryKey: 0,
    };

    static getDerivedStateFromError(error: unknown): Partial<CanvasNodeErrorBoundaryState> {
        if (isChunkLoadError(error)) throw error;
        return {
            hasError: true,
            message: error instanceof Error && error.message ? error.message : "节点渲染异常",
        };
    }

    componentDidCatch(error: Error, info: ErrorInfo) {
        if (isChunkLoadError(error)) return;
        const { node, projectId } = this.props;
        recordClientDiagnostic({
            level: "error",
            category: "canvas",
            code: "node_render_error",
            message: error.message || "画布节点渲染异常",
            route: typeof window !== "undefined" ? window.location.pathname : undefined,
            projectId: projectId || inferCanvasProjectIdFromLocation(),
            nodeId: node.id,
            detail: [error.stack, info.componentStack].filter(Boolean).join("\n"),
        });
    }

    private handleRetry = () => {
        this.setState((previous) => ({
            hasError: false,
            message: "",
            retryKey: previous.retryKey + 1,
        }));
    };

    private handleRemove = () => {
        this.props.onRemoveNode?.(this.props.node.id);
    };

    render() {
        if (!this.state.hasError) {
            return <Fragment key={this.state.retryKey}>{this.props.children}</Fragment>;
        }
        const { node, readOnly = false, onRemoveNode } = this.props;
        const errorText = this.state.message || "节点渲染失败，请尝试重试渲染";

        return (
            <CanvasNodeErrorFallback
                node={node}
                readOnly={readOnly}
                errorText={errorText}
                onRetry={this.handleRetry}
                onRemove={onRemoveNode ? this.handleRemove : undefined}
            />
        );
    }
}
