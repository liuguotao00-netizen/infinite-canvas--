import { useCallback, useSyncExternalStore } from "react";
import { useParams } from "react-router";
import { PencilLine } from "lucide-react";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";

export function useCanvasTextLease(nodeId: string, canvasId?: string) {
    const params = useParams<{ id: string }>();
    const id = canvasId || params.id || "";
    // 按节点订阅租约状态，避免任一节点打字触发整页所有文本节点重渲染。
    const subscribe = useCallback((listener: () => void) => canvasEditLeases.subscribeTarget(id, nodeId, listener), [id, nodeId]);
    const getSnapshot = useCallback(() => canvasEditLeases.targetSnapshot(id, nodeId), [id, nodeId]);
    useSyncExternalStore(subscribe, getSnapshot, () => 0);
    return {
        ...canvasEditLeases.state(id, nodeId),
        pending: canvasEditLeases.pending(id, nodeId),
        input: () => canvasEditLeases.input(id, nodeId),
    };
}

export function CanvasTextLeaseIndicator({ nodeId, canvasId }: { nodeId: string; canvasId?: string }) {
    const state = useCanvasTextLease(nodeId, canvasId);
    if (state.error) {
        return (
            <span className="inline-flex max-w-full items-center gap-1 text-[11px] text-amber-600 dark:text-amber-400" title={state.error}>
                <PencilLine className="size-3 shrink-0" />
                <span className="truncate">{state.error}</span>
            </span>
        );
    }
    if (!state.typing) return null;
    return (
        <span className="inline-flex max-w-full items-center gap-1 text-[11px] opacity-70">
            <PencilLine className="size-3 shrink-0 motion-safe:animate-pulse" />
            <span className="truncate">{state.remote ? "其他人正在输入" : "正在输入"}</span>
        </span>
    );
}
