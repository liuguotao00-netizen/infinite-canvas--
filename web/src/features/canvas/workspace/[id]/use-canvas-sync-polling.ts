import { useEffect, type Dispatch, type SetStateAction } from "react";

import { getCanvasSyncStatus } from "@/shared/api/user-data";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { startCanvasSyncPolling } from "@/features/canvas/services/canvas-sync-polling";
import { subscribeCanvasRealtime } from "@/features/canvas/services/canvas-realtime";
import { refreshRemoteCanvasProject } from "@/shared/runtime-bridge";
import { useCanvasStore } from "@/features/canvas";
import { rebaseCanvasLocalEdits } from "@/features/canvas/lib/merge";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import type { CanvasConnection, CanvasNodeData, ViewportTransform } from "@/shared/types/canvas";

/**
 * 画布编辑租约心跳 + sync-status 单飞轮询。
 * 轮询检测到远端 revision 前进时，先用刷新前的项目作基线，把页面当前
 * nodes/connections/viewport 与 merged 做三方 rebase，避免整包覆盖本地未同步编辑。
 */
export function useCanvasSyncPolling({
    projectId,
    enabled,
    nodesRef,
    connectionsRef,
    viewportRef,
    setNodes,
    setConnections,
}: {
    projectId: string;
    enabled: boolean;
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    viewportRef: { current: ViewportTransform };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
}) {
    useEffect(() => {
        if (!enabled) return;
        const scope = getActiveUserScope();
        let ticking = false;
        const tick = async () => {
            if (ticking || scope !== getActiveUserScope() || navigator.onLine === false) return;
            ticking = true;
            try {
                await canvasEditLeases.tick(projectId);
            } finally {
                ticking = false;
            }
        };
        const leaseTimer = window.setInterval(() => void tick().catch(() => undefined), 2000);
        void tick().catch(() => undefined);
        let connected = false;
        let agentActive = false;
        const stop = startCanvasSyncPolling(
            async (signal) => {
                if (scope !== getActiveUserScope()) return;
                const token = canvasEditLeases.statusToken(projectId);
                const status = await getCanvasSyncStatus(projectId, signal);
                if (signal.aborted || scope !== getActiveUserScope()) return;
                agentActive = Boolean(status.agent);
                canvasEditLeases.status(projectId, status, token);
                const beforeRefresh = useCanvasStore.getState().openProject(projectId);
                if (beforeRefresh && (!Number.isSafeInteger(beforeRefresh.revision) || status.revision > (beforeRefresh.revision || 0))) {
                    await refreshRemoteCanvasProject(projectId);
                    const merged = useCanvasStore.getState().openProject(projectId);
                    if (merged) {
                        // 轮询结果不能整包覆盖页面本地尚未同步的编辑：以刷新前项目为基线，
                        // 把页面当前 nodes/connections 与本次合并结果做一次三方 rebase。
                        const settled = rebaseCanvasLocalEdits(beforeRefresh, merged, {
                            ...merged,
                            nodes: nodesRef.current,
                            connections: connectionsRef.current,
                            viewport: viewportRef.current,
                        });
                        setNodes(settled.nodes);
                        setConnections(settled.connections);
                    }
                }
            },
            undefined,
            {
                interval: () => (connected && !agentActive ? 30000 : 2000),
                listen: (wake) =>
                    subscribeCanvasRealtime(projectId, (state, event) => {
                        const disconnected = connected && !state.connected;
                        connected = state.connected;
                        if (event === "invalidate" || disconnected) wake();
                    }),
            },
        );
        return () => {
            stop();
            window.clearInterval(leaseTimer);
        };
    }, [enabled, projectId, nodesRef, connectionsRef, viewportRef, setNodes, setConnections]);
}
