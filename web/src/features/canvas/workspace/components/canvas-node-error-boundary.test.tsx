// @vitest-environment jsdom
import { Component, useEffect, useState, type ReactNode } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { clearClientDiagnostics, listClientDiagnostics } from "@/shared/lib/client-diagnostics";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasNodeErrorBoundary } from "./canvas-node-error-boundary";

function makeNode(id: string, overrides?: Partial<CanvasNodeData>): CanvasNodeData {
    return {
        id,
        type: CanvasNodeType.Image,
        title: `图像节点-${id}`,
        position: { x: 120, y: 240 },
        width: 360,
        height: 220,
        metadata: {},
        ...overrides,
    };
}

class OuterCatcher extends Component<{ onError: (error: unknown) => void; children: ReactNode }, { caught: boolean }> {
    state = { caught: false };

    static getDerivedStateFromError() {
        return { caught: true };
    }

    componentDidCatch(error: Error) {
        this.props.onError(error);
    }

    render() {
        if (this.state.caught) return <div data-testid="outer-caught">outer caught</div>;
        return this.props.children;
    }
}

describe("CanvasNodeErrorBoundary", () => {
    beforeEach(() => {
        clearClientDiagnostics();
        vi.spyOn(console, "error").mockImplementation(() => undefined);
    });

    afterEach(() => {
        clearClientDiagnostics();
        vi.restoreAllMocks();
    });

    it("隔离单个故障节点并保留位置与尺寸，兄弟节点正常运行且上报诊断环缓", () => {
        const brokenNode = makeNode("node-broken", { position: { x: 180, y: 320 }, width: 400, height: 240 });
        const healthyNode = makeNode("node-healthy", { position: { x: 640, y: 320 } });

        function BrokenChild(): ReactNode {
            throw new Error("解码纹理崩溃");
        }

        render(
            <div>
                <CanvasNodeErrorBoundary node={brokenNode} projectId="proj-canvas-1">
                    <BrokenChild />
                </CanvasNodeErrorBoundary>
                <CanvasNodeErrorBoundary node={healthyNode} projectId="proj-canvas-1">
                    <div data-testid="healthy-node">健康节点内容</div>
                </CanvasNodeErrorBoundary>
            </div>,
        );

        // 兄弟节点 100% 正常存活
        expect(screen.getByTestId("healthy-node")).toHaveTextContent("健康节点内容");

        // 故障节点就地降级卡保持原坐标与宽高
        const fallback = screen.getByRole("alert");
        expect(fallback).toHaveAttribute("data-node-id", "node-broken");
        expect(fallback.style.transform).toBe("translate(180px, 320px)");
        expect(fallback.style.width).toBe("400px");
        expect(fallback.style.height).toBe("240px");
        expect(fallback).toHaveTextContent("图像节点-node-broken");
        expect(fallback).toHaveTextContent("图片");
        expect(fallback).toHaveTextContent("解码纹理崩溃");

        // 自动记录到客户端诊断环缓
        const events = listClientDiagnostics();
        expect(events).toHaveLength(1);
        expect(events[0]).toMatchObject({
            level: "error",
            category: "canvas",
            code: "node_render_error",
            projectId: "proj-canvas-1",
            nodeId: "node-broken",
            message: "解码纹理崩溃",
        });
    });

    it("遇到动态 chunk 加载失败时必须重新抛出绝不吞掉", () => {
        const node = makeNode("node-chunk");
        const onOuterError = vi.fn();

        function ChunkBrokenChild(): ReactNode {
            throw new Error("Failed to fetch dynamically imported module: /assets/chunk-abc.js");
        }

        render(
            <OuterCatcher onError={onOuterError}>
                <CanvasNodeErrorBoundary node={node} projectId="proj-chunk">
                    <ChunkBrokenChild />
                </CanvasNodeErrorBoundary>
            </OuterCatcher>,
        );

        expect(screen.getByTestId("outer-caught")).toBeInTheDocument();
        expect(onOuterError).toHaveBeenCalledTimes(1);
        expect(listClientDiagnostics()).toHaveLength(0);
    });

    it("点击「重试渲染」通过递增 retryKey 真正重建节点子树，非只读可移除故障节点", () => {
        const node = makeNode("node-retry");
        const onRemoveNode = vi.fn();
        let shouldFail = true;
        let mountCount = 0;

        function FlakyChild() {
            const [instanceId] = useState(() => {
                mountCount += 1;
                return mountCount;
            });
            useEffect(() => {
                // 确认新实例完整走完挂载周期
            }, []);
            if (shouldFail) {
                throw new Error("一次性渲染异常");
            }
            return <div data-testid="recovered-child">recovered-instance-{instanceId}</div>;
        }

        render(
            <CanvasNodeErrorBoundary node={node} projectId="proj-retry" onRemoveNode={onRemoveNode}>
                <FlakyChild />
            </CanvasNodeErrorBoundary>,
        );

        expect(screen.getByRole("alert")).toHaveTextContent("一次性渲染异常");
        expect(screen.getByRole("button", { name: "移除节点" })).toBeInTheDocument();

        // 先触发移除节点回调
        fireEvent.click(screen.getByRole("button", { name: "移除节点" }));
        expect(onRemoveNode).toHaveBeenCalledWith("node-retry");

        // 修复异常后点击「重试渲染」真正重建新子树实例
        const countBeforeRetry = mountCount;
        shouldFail = false;
        fireEvent.click(screen.getByRole("button", { name: "重试渲染" }));

        expect(screen.queryByRole("alert")).not.toBeInTheDocument();
        expect(screen.getByTestId("recovered-child")).toHaveTextContent(`recovered-instance-${countBeforeRetry + 1}`);
    });

    it("只读模式下不渲染「移除节点」按钮", () => {
        const node = makeNode("node-readonly");
        const onRemoveNode = vi.fn();

        function BrokenChild(): ReactNode {
            throw new Error("只读视图异常");
        }

        render(
            <CanvasNodeErrorBoundary node={node} readOnly onRemoveNode={onRemoveNode}>
                <BrokenChild />
            </CanvasNodeErrorBoundary>,
        );

        expect(screen.getByRole("button", { name: "重试渲染" })).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "移除节点" })).not.toBeInTheDocument();
    });
});
