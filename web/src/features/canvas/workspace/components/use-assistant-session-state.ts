import { useCallback, useEffect, useLayoutEffect, useRef, type MutableRefObject } from "react";

import { catalogModelCostFor, channelIdForActiveModel } from "@/shared/lib/model-config-pure";
import { flushCanvasStorePersistence } from "@/features/canvas";
import { hasRemoteUserDataSyncSession, saveRemoteCanvasIfDirty } from "@/shared/runtime-bridge";
import { deleteCanvasAgentConversation } from "@/features/canvas/services/api/agent-run";
import type { useEffectiveConfig } from "@/shared/stores/use-config-store";
import type { CanvasAgentConfig, CanvasAssistantSession } from "@/shared/types/canvas";

import type { AssistantPanelStore } from "../agent/hooks/assistant-panel-store";
import {
    executePendingSessionCleanups,
    executeRemovedSessionCleanup,
    nextSessionsAfterRemoval,
} from "../agent/core/canvas-agent-session";
import { createSession } from "./canvas-assistant-helpers";

export type EffectiveAgentConfig = ReturnType<typeof useEffectiveConfig>;

/** 统一构建图片/视频/音频媒体选模配置。 */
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

/** 在发起 Agent 运行前刷盘并同步脏画布；支持传入 AbortSignal 立即中断等待。 */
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
    panelStore: AssistantPanelStore;
    sessionsRef: MutableRefObject<CanvasAssistantSession[]>;
    activeSessionIdRef: MutableRefObject<string | null>;
    commitSessions: (sessions: CanvasAssistantSession[], nextActiveSessionId?: string | null) => void;
    setSessionAbort: (sessionId: string, controller: AbortController | null) => void;
    cleanupImages: (payload: { sessions: CanvasAssistantSession[] }) => void;
    stopApiSessionLocal: (sessionId: string) => void;
};

/**
 * 单向会话清理协调器（只负责删除与断点续清）：
 * 1. 逐项删除平台会话，按挂起键校验账号与画布归属防串写污染；
 * 2. 断点续清：仅当本次清理全部成功（failures.length === 0）时标记该 key 已收敛；
 *    若遇吞错/部分失败/StrictMode 取消，立即解锁允许后续重试，彻底杜绝 resumedCleanupKeyRef 永久锁死。
 */
export function useAssistantSessionState(options: UseAssistantSessionCleanupOptions) {
    const {
        canvasId,
        accountId,
        panelStore,
        sessionsRef,
        activeSessionIdRef,
        commitSessions,
        setSessionAbort,
        cleanupImages,
        stopApiSessionLocal,
    } = options;

    const deletingSessionIdsRef = useRef(new Set<string>());
    const resumedCleanupKeyRef = useRef("");
    const mountedRef = useRef(true);
    const canvasIdRef = useRef(canvasId);
    const accountIdRef = useRef(accountId);
    const callbacksRef = useRef({
        commitSessions,
        setSessionAbort,
        cleanupImages,
        stopApiSessionLocal,
    });

    useLayoutEffect(() => {
        canvasIdRef.current = canvasId;
        accountIdRef.current = accountId;
        callbacksRef.current = {
            commitSessions,
            setSessionAbort,
            cleanupImages,
            stopApiSessionLocal,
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

    const finalizeRemovedSessions = useCallback((removedIds: string[]) => {
        if (!removedIds.length) return;
        const store = panelStore.getState();
        const cbs = callbacksRef.current;
        for (const sessionId of removedIds) {
            cbs.stopApiSessionLocal(sessionId);
            cbs.setSessionAbort(sessionId, null);
            store.markSessionRunning(sessionId, false);
        }
        const activeId = activeSessionIdRef.current;
        const next = nextSessionsAfterRemoval(
            sessionsRef.current,
            activeId,
            removedIds,
            () => createSession(),
        );
        cbs.commitSessions(next.sessions, next.activeSessionId);
        cbs.cleanupImages({ sessions: next.sessions });
        store.setCheckedChatIds((previous) => previous.filter((id) => !removedIds.includes(id)));
    }, [activeSessionIdRef, panelStore, sessionsRef]);

    const removeSessions = useCallback(async (ids: string[]) => {
        const targetCanvasId = canvasIdRef.current;
        const targetAccountId = accountIdRef.current;
        const { result } = await executeRemovedSessionCleanup({
            sessions: sessionsRef.current,
            ids,
            projectId: targetCanvasId,
            inFlight: deletingSessionIdsRef.current,
            deleteApiConversation: deletePlatformConversation,
        });
        if (!mountedRef.current || canvasIdRef.current !== targetCanvasId || accountIdRef.current !== targetAccountId) {
            return result;
        }
        finalizeRemovedSessions(result.removedSessionIds);
        if (result.failures.length) {
            resumedCleanupKeyRef.current = "";
        }
        return result;
    }, [deletePlatformConversation, finalizeRemovedSessions, sessionsRef]);

    useEffect(() => {
        const targetAccountId = accountId;
        const targetCanvasId = canvasId;
        const resumeKey = `${targetAccountId}:${targetCanvasId}`;
        if (!targetAccountId || !targetCanvasId) return;
        if (resumedCleanupKeyRef.current === resumeKey) return;
        resumedCleanupKeyRef.current = resumeKey;
        let stale = false;
        let settledCleanly = false;
        void (async () => {
            try {
                const { attempted, result } = await executePendingSessionCleanups({
                    projectId: targetCanvasId,
                    inFlight: deletingSessionIdsRef.current,
                    deleteApiConversation: deletePlatformConversation,
                });
                if (stale || !mountedRef.current || canvasIdRef.current !== targetCanvasId || accountIdRef.current !== targetAccountId) {
                    return;
                }
                if (!attempted) {
                    settledCleanly = true;
                    return;
                }
                finalizeRemovedSessions(result.removedSessionIds);
                if (result.failures.length) {
                    panelStore.getState().setDeleteFailures(result.failures);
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
            if (!settledCleanly && resumedCleanupKeyRef.current === resumeKey) {
                resumedCleanupKeyRef.current = "";
            }
        };
    }, [accountId, canvasId, deletePlatformConversation, finalizeRemovedSessions, panelStore]);

    return { removeSessions };
}
