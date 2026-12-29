import { useCallback, useEffect, useLayoutEffect, useRef, type MutableRefObject } from "react";

import { catalogModelCostFor, channelIdForActiveModel } from "@/shared/lib/model-config-pure";
import { flushCanvasStorePersistence } from "@/features/canvas";
import { hasRemoteUserDataSyncSession, saveRemoteCanvasIfDirty } from "@/shared/runtime-bridge";
import { deleteCanvasAgentConversation } from "@/features/canvas/services/api/agent-run";
import type { useEffectiveConfig } from "@/shared/stores/use-config-store";
import type { CanvasAgentConfig, CanvasAssistantSession } from "@/shared/types/canvas";

import type { AssistantPanelMode, AssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import {
    executePendingSessionCleanups,
    executeRemovedSessionCleanup,
    nextSessionsAfterRemoval,
} from "../agent/core/canvas-agent-session";
import { createSession } from "./canvas-assistant-helpers";

export type EffectiveAgentConfig = ReturnType<typeof useEffectiveConfig>;

/** 统一构建 API 与 Codex 共用的图片/视频/音频媒体选模配置。 */
export function buildAgentMediaSelection(
    effectiveConfig: EffectiveAgentConfig,
    agentConfig: CanvasAgentConfig,
) {
    const selectMedia = (model: string, selected?: string) => {
        const channelId = selected || channelIdForActiveModel({ ...effectiveConfig, model });
        const logicalModelId = catalogModelCostFor(effectiveConfig, model, channelId)?.logicalModelId;
        return logicalModelId ? { logicalModelId } : model && channelId ? { channelId, modelKey: model } : {};
    };
    return {
        image: {
            ...selectMedia(effectiveConfig.imageModel, effectiveConfig.imageChannelId),
            size: agentConfig.imageSize,
            quality: agentConfig.imageQuality,
        },
        video: {
            ...selectMedia(effectiveConfig.videoModel, effectiveConfig.videoChannelId),
            size: agentConfig.videoSize,
            vquality: agentConfig.vquality,
            seconds: Number(effectiveConfig.videoSeconds),
            generateAudio: effectiveConfig.videoGenerateAudio === "true",
        },
        audio: {
            ...selectMedia(effectiveConfig.audioModel, effectiveConfig.audioChannelId),
            voice: effectiveConfig.audioVoice,
            instructions: effectiveConfig.audioInstructions,
            audioFormat: effectiveConfig.audioFormat,
            audioSpeed: String(effectiveConfig.audioSpeed),
        },
    };
}

function throwIfSignalAborted(signal?: AbortSignal) {
    if (signal?.aborted) {
        throw new DOMException("用户已取消画布同步", "AbortError");
    }
}

function awaitWithAbort<T>(promise: Promise<T>, signal?: AbortSignal): Promise<T> {
    if (!signal) return promise;
    if (signal.aborted) return Promise.reject(new DOMException("用户已取消画布同步", "AbortError"));
    return new Promise<T>((resolve, reject) => {
        const onAbort = () => reject(new DOMException("用户已取消画布同步", "AbortError"));
        signal.addEventListener("abort", onAbort, { once: true });
        promise.then(
            (value) => {
                signal.removeEventListener("abort", onAbort);
                resolve(value);
            },
            (error) => {
                signal.removeEventListener("abort", onAbort);
                reject(error);
            },
        );
    });
}

/**
 * 在发起 Agent 运行或平台写/读工具前刷盘并同步脏画布；支持传入 AbortSignal 立即中断等待。
 * requireSyncSession=true 时（Codex/外部 MCP 平台通道）要求存在远端同步会话，否则拒绝发起操作。
 */
export async function syncCanvasBeforeAgentAction(
    targetCanvasId: string,
    requireSyncSession = false,
    signal?: AbortSignal,
) {
    throwIfSignalAborted(signal);
    await awaitWithAbort(flushCanvasStorePersistence(), signal);
    throwIfSignalAborted(signal);
    if (!hasRemoteUserDataSyncSession()) {
        if (requireSyncSession) throw new Error("画布未同步，不能发起操作");
        return;
    }
    await awaitWithAbort(saveRemoteCanvasIfDirty(targetCanvasId), signal);
    throwIfSignalAborted(signal);
}

type UseAssistantSessionCleanupOptions = {
    canvasId: string;
    accountId: string;
    mode: AssistantPanelMode;
    panelStore: AssistantPanelStore;
    sessionsRef: MutableRefObject<CanvasAssistantSession[]>;
    activeSessionIdRef: MutableRefObject<string | null>;
    commitSessions: (sessions: CanvasAssistantSession[], nextActiveSessionId?: string | null) => void;
    setSessionAbort: (sessionId: string, controller: AbortController | null) => void;
    abortSession: (sessionId: string) => void;
    cleanupImages: (payload: { sessions: CanvasAssistantSession[] }) => void;
    stopApiSessionLocal: (sessionId: string) => void;
    codexStatus: string;
    archiveCodexThread: (threadId: string, serviceId?: string) => Promise<void>;
    stopCodexActive: () => Promise<void>;
};

/**
 * 单向会话清理协调器（只负责删除与断点续清；模式切换已归位 assistant-panel-store，自动滚动已回归面板）：
 * 1. 逐项删除平台会话与 Codex 线程，按挂起键校验账号与画布归属防串写污染；
 * 2. 断点续清：仅当本次清理全部成功（failures.length === 0）时标记该 key 已收敛；
 *    若遇吞错/部分失败/StrictMode 取消，立即解锁允许后续重试，彻底杜绝 resumedCleanupKeyRef 永久锁死。
 */
export function useAssistantSessionState(options: UseAssistantSessionCleanupOptions) {
    const {
        canvasId,
        accountId,
        mode,
        panelStore,
        sessionsRef,
        activeSessionIdRef,
        commitSessions,
        setSessionAbort,
        abortSession,
        cleanupImages,
        stopApiSessionLocal,
        codexStatus,
        archiveCodexThread,
        stopCodexActive,
    } = options;

    const deletingSessionIdsRef = useRef(new Set<string>());
    const resumedCleanupKeyRef = useRef("");
    const mountedRef = useRef(true);
    const canvasIdRef = useRef(canvasId);
    const accountIdRef = useRef(accountId);
    const callbacksRef = useRef({
        commitSessions,
        setSessionAbort,
        abortSession,
        cleanupImages,
        stopApiSessionLocal,
        archiveCodexThread,
        stopCodexActive,
    });

    useLayoutEffect(() => {
        canvasIdRef.current = canvasId;
        accountIdRef.current = accountId;
        callbacksRef.current = {
            commitSessions,
            setSessionAbort,
            abortSession,
            cleanupImages,
            stopApiSessionLocal,
            archiveCodexThread,
            stopCodexActive,
        };
    });

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
        };
    }, []);

    const deletePlatformConversation = useCallback(async (projectId: string, sessionId: string) => {
        await deleteCanvasAgentConversation(projectId, sessionId);
    }, []);

    const finalizeRemovedSessions = useCallback((removedIds: string[], removedMode: AssistantPanelMode) => {
        if (!removedIds.length) return;
        const store = panelStore.getState();
        const cbs = callbacksRef.current;
        for (const sessionId of removedIds) {
            cbs.stopApiSessionLocal(sessionId);
            if (removedMode === "codex") cbs.abortSession(sessionId);
            else cbs.setSessionAbort(sessionId, null);
            store.markSessionRunning(sessionId, false);
        }
        const activeId = activeSessionIdRef.current;
        const next = nextSessionsAfterRemoval(
            sessionsRef.current,
            activeId,
            removedMode,
            removedIds,
            () => createSession(removedMode),
        );
        cbs.commitSessions(next.sessions, next.activeSessionId);
        cbs.cleanupImages({ sessions: next.sessions });
        store.setCheckedChatIds((previous) => previous.filter((id) => !removedIds.includes(id)));
    }, [activeSessionIdRef, panelStore, sessionsRef]);

    const removeSessions = useCallback(async (ids: string[]) => {
        const targetCanvasId = canvasIdRef.current;
        const targetAccountId = accountIdRef.current;
        const targetMode = mode;
        const store = panelStore.getState();
        if (targetMode === "codex") {
            const runningIds = ids.filter((id) => store.isSessionRunning(id));
            if (runningIds.length > 0) {
                try {
                    await callbacksRef.current.stopCodexActive();
                } catch (error) {
                    const detail = error instanceof Error && error.message.trim() ? error.message.trim() : "停止运行中的 Codex 会话失败";
                    throw new Error(`停止运行中的 Codex 会话失败，已中止删除：${detail}`);
                }
                for (const runningId of runningIds) {
                    callbacksRef.current.abortSession(runningId);
                    store.markSessionRunning(runningId, false);
                }
            }
        }
        const { result } = await executeRemovedSessionCleanup({
            sessions: sessionsRef.current,
            ids,
            mode: targetMode,
            projectId: targetCanvasId,
            inFlight: deletingSessionIdsRef.current,
            archiveCodex: (threadId, serviceId) => callbacksRef.current.archiveCodexThread(threadId, serviceId),
            deleteApiConversation: deletePlatformConversation,
        });
        if (!mountedRef.current || canvasIdRef.current !== targetCanvasId || accountIdRef.current !== targetAccountId) {
            return result;
        }
        finalizeRemovedSessions(result.removedSessionIds, targetMode);
        // 若手动删除存在未完成项，确保后续断点续清可继续重试而不被旧 key 锁死。
        if (result.failures.length) {
            resumedCleanupKeyRef.current = "";
        }
        return result;
    }, [activeSessionIdRef, deletePlatformConversation, finalizeRemovedSessions, mode, panelStore, sessionsRef]);

    // 刷新/重启/双窗口：读取当前账号在本画布下未完成的清理台账，只重试未完成步骤；Codex 归档等待本地服务就绪。
    useEffect(() => {
        const targetAccountId = accountId;
        const targetCanvasId = canvasId;
        const targetMode = mode;
        const resumeKey = `${targetAccountId}:${targetCanvasId}:${targetMode}`;
        if (!targetAccountId || !targetCanvasId) return;
        if (targetMode === "codex" && codexStatus !== "ready") return;
        if (resumedCleanupKeyRef.current === resumeKey) return;
        resumedCleanupKeyRef.current = resumeKey;
        let stale = false;
        let settledCleanly = false;
        void (async () => {
            try {
                const { attempted, result } = await executePendingSessionCleanups({
                    projectId: targetCanvasId,
                    provider: targetMode,
                    inFlight: deletingSessionIdsRef.current,
                    archiveCodex: (threadId, serviceId) => callbacksRef.current.archiveCodexThread(threadId, serviceId),
                    deleteApiConversation: deletePlatformConversation,
                });
                if (stale || !mountedRef.current || canvasIdRef.current !== targetCanvasId || accountIdRef.current !== targetAccountId) {
                    return;
                }
                if (!attempted) {
                    settledCleanly = true;
                    return;
                }
                finalizeRemovedSessions(result.removedSessionIds, targetMode);
                if (result.failures.length) {
                    panelStore.getState().setDeleteFailures(result.failures);
                    // 关键修复：executePendingSessionCleanups 内部吞错并返回 failures，必须解锁 key 允许后续重试！
                    resumedCleanupKeyRef.current = "";
                } else {
                    settledCleanly = true;
                }
            } catch {
                if (!stale && mountedRef.current && canvasIdRef.current === targetCanvasId && accountIdRef.current === targetAccountId) {
                    resumedCleanupKeyRef.current = "";
                }
            }
        })();
        return () => {
            stale = true;
            // StrictMode 双调用或中途切换时若尚未收敛完成，必须释放 key，避免第二次挂载被永久锁死。
            if (!settledCleanly && resumedCleanupKeyRef.current === resumeKey) {
                resumedCleanupKeyRef.current = "";
            }
        };
    }, [accountId, canvasId, codexStatus, deletePlatformConversation, finalizeRemovedSessions, mode, panelStore]);

    return { removeSessions };
}
