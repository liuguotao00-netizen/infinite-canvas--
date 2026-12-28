import { createContext, useContext, useLayoutEffect, useMemo, useRef, type ReactNode } from "react";

import type { CanvasSpatialIndex } from "@/features/canvas/lib/canvas-spatial-index";
import type { CanvasNodeData, ViewportTransform } from "@/shared/types/canvas";

/** 节点级交互（如缩放）在 pointerdown 瞬间按需读取的对齐查询快照。 */
export type CanvasAlignmentQuerySnapshot = {
    nodes: CanvasNodeData[];
    nodeById?: ReadonlyMap<string, CanvasNodeData>;
    spatialIndex?: CanvasSpatialIndex<string>;
    hiddenIds?: ReadonlySet<string>;
    viewport: ViewportTransform;
    size: { width: number; height: number };
    container: HTMLDivElement | null;
};

/** 永久恒等引用的对齐快照查询端口，避免高频快照变化触发节点子树重渲染。 */
export type CanvasAlignmentQueryPort = {
    readSnapshot: () => CanvasAlignmentQuerySnapshot | null;
};

const CanvasAlignmentQueryContext = createContext<CanvasAlignmentQueryPort | null>(null);

/**
 * 对齐查询上下文提供器：
 * - 在 commit 阶段经 useLayoutEffect 同步刷新内部 ref（零 render 期写 ref），交互仅在 pointerdown 时按需拉取；
 * - Context value 通过空依赖 useMemo 保证生命周期内 Object.is 永久恒等，绝对 0 次触发 <CanvasNode> 重渲染。
 */
export function CanvasAlignmentQueryProvider({
    snapshot,
    children,
}: {
    snapshot: CanvasAlignmentQuerySnapshot;
    children: ReactNode;
}) {
    const snapshotRef = useRef<CanvasAlignmentQuerySnapshot>(snapshot);
    useLayoutEffect(() => {
        snapshotRef.current = snapshot;
    }, [snapshot]);
    const port = useMemo<CanvasAlignmentQueryPort>(
        () => ({ readSnapshot: () => snapshotRef.current }),
        [],
    );
    return <CanvasAlignmentQueryContext value={port}>{children}</CanvasAlignmentQueryContext>;
}

/** 读取对齐查询端口；未挂载 Provider（如只读分享页或独立单测）时返回 null。 */
export function useCanvasAlignmentQueryPort(): CanvasAlignmentQueryPort | null {
    return useContext(CanvasAlignmentQueryContext);
}
