import { useEffect } from "react";

import { getCanvasSyncStatus } from "@/shared/api/user-data";
import { canvasEditLeases } from "@/features/canvas/services/canvas-edit-leases";
import { startCanvasSyncPolling } from "@/features/canvas/services/canvas-sync-polling";
import { subscribeCanvasRealtime } from "@/features/canvas/services/canvas-realtime";
import { refreshRemoteCanvasProject } from "@/shared/runtime-bridge";
import { useCanvasStore } from "@/features/canvas";
import { getActiveUserScope } from "@/shared/lib/user-scope";

/**
 * 画布编辑租约心跳 + sync-status 单飞轮询。
 * 页面文档状态直接来自 useCanvasStore；轮询发现远端 revision 前进时只触发远端合并，
 * 合并结果写回 Store 后页面自动更新，不再由轮询持有旧的 React 局部副本做二次 rebase。
 */
export function useCanvasSyncPolling({ projectId, enabled }: { projectId: string; enabled: boolean }) {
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
        let agentKey = "";
        const stop = startCanvasSyncPolling(
            async (signal, wake) => {
                if (scope !== getActiveUserScope()) return;
                const token = canvasEditLeases.statusToken(projectId);
                const status = await getCanvasSyncStatus(projectId, signal);
                if (signal.aborted || scope !== getActiveUserScope()) return;
                const nextAgentKey = status.agent ? `${status.agent.runId}:${status.agent.status}:${status.agent.cleanupPending}` : "";
                const agentChanged = nextAgentKey !== agentKey;
                agentKey = nextAgentKey;
                agentActive = Boolean(status.agent);
                canvasEditLeases.status(projectId, status, token);
                const beforeRefresh = useCanvasStore.getState().openProject(projectId);
                if (beforeRefresh && (status.exists === false || !Number.isSafeInteger(beforeRefresh.revision) || status.revision > (beforeRefresh.revision || 0))) {
                    // 刷新入口统一核对未确认 journal：有 pending 时只合并延迟刷新意图与目标 revision。
                    await refreshRemoteCanvasProject(projectId, Math.max(status.revision || 0, (beforeRefresh.revision || 0) + 1));
                } else if (agentChanged) {
                    // Agent 开始/结束/清理状态变化触发轻量状态刷新。
                    wake();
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
        const releaseLeases = () => canvasEditLeases.releaseAll(projectId);
        const releaseWhenHidden = () => {
            if (document.visibilityState === "hidden") releaseLeases();
        };
        window.addEventListener("pagehide", releaseLeases);
        window.addEventListener("beforeunload", releaseLeases);
        window.addEventListener("blur", releaseLeases);
        window.addEventListener("offline", releaseLeases);
        document.addEventListener("visibilitychange", releaseWhenHidden);
        return () => {
            stop();
            window.clearInterval(leaseTimer);
            window.removeEventListener("pagehide", releaseLeases);
            window.removeEventListener("beforeunload", releaseLeases);
            window.removeEventListener("blur", releaseLeases);
            window.removeEventListener("offline", releaseLeases);
            document.removeEventListener("visibilitychange", releaseWhenHidden);
            releaseLeases();
        };
    }, [enabled, projectId]);
}
