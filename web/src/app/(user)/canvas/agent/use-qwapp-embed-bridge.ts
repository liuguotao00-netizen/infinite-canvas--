"use client";

import { useEffect, useRef } from "react";

import { analyzeCanvasVideo } from "@/services/api/canvas-video-analysis";
import { resolveMediaUrl } from "@/services/file-storage";
import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import {
    QWAPP_PING_TYPE,
    QWAPP_PONG_TYPE,
    QWAPP_READY_TYPE,
    QWAPP_RESULT_TYPE,
    QWAPP_UNREADY_TYPE,
    isQwappCanvasActionMessage,
    normalizeQwappCanvasActionArguments,
    type QwappCanvasResultMessage,
} from "@/lib/qwapp-bridge";
import { isQwappEmbed } from "@/lib/qwapp-embed";
import type { AiConfig } from "@/stores/use-config-store";
import { useUserStore } from "@/stores/use-user-store";
import { CanvasNodeType, type CanvasNodeData } from "../types";
import { normalizeCanvasAgentAction, type CanvasAgentAction, type CanvasAgentToolResult } from "./canvas-agent-tools";

type UseQwappEmbedBridgeInput = {
    projectId: string;
    projectLoaded: boolean;
    config: AiConfig;
    getNode: (nodeId: string) => CanvasNodeData | undefined;
    executeAction: (action: CanvasAgentAction) => Promise<CanvasAgentToolResult>;
};

type CachedQwappResult = Pick<QwappCanvasResultMessage, "ok" | "payload" | "error" | "token">;

export function useQwappEmbedBridge({ projectId, projectLoaded, config, getNode, executeAction }: UseQwappEmbedBridgeInput): void {
    const configRef = useRef(config);
    const getNodeRef = useRef(getNode);
    const executeActionRef = useRef(executeAction);
    const projectLoadedRef = useRef(projectLoaded);
    const projectIdRef = useRef(projectId);
    const resultCacheRef = useRef(new Map<string, CachedQwappResult>());
    const inflightRef = useRef(new Set<string>());
    configRef.current = config;
    getNodeRef.current = getNode;
    executeActionRef.current = executeAction;
    projectLoadedRef.current = projectLoaded;
    projectIdRef.current = projectId;

    useEffect(() => {
        if (!isQwappEmbed() || window.parent === window) return;

        const parent = window.parent;
        const postResult = (message: CachedQwappResult & { requestId: string }, targetOrigin: string) => {
            parent.postMessage({ type: QWAPP_RESULT_TYPE, ...message } satisfies QwappCanvasResultMessage, targetOrigin);
        };

        const onMessage = (event: MessageEvent) => {
            if (event.source !== parent) return;
            const data = event.data as { type?: string };
            if (data?.type === QWAPP_PING_TYPE) {
                parent.postMessage({ type: QWAPP_PONG_TYPE, projectId: projectIdRef.current }, event.origin);
                return;
            }
            if (!isQwappCanvasActionMessage(event.data)) return;

            const { requestId, token, name } = event.data;
            const cached = resultCacheRef.current.get(requestId);
            if (cached) {
                postResult({ requestId, ...cached, token }, event.origin);
                return;
            }
            if (inflightRef.current.has(requestId)) return;

            if (!projectLoadedRef.current) {
                const failure: CachedQwappResult = { ok: false, token, error: "画布尚未加载完成，请稍候或刷新页面后重试。" };
                resultCacheRef.current.set(requestId, failure);
                postResult({ requestId, ...failure }, event.origin);
                return;
            }

            const args = normalizeQwappCanvasActionArguments(event.data.arguments);
            void handleAction(requestId, token, name, args, event.origin);
        };

        const handleAction = async (requestId: string, token: string, name: string, args: Record<string, unknown>, targetOrigin: string) => {
            inflightRef.current.add(requestId);
            try {
                const action = normalizeCanvasAgentAction(name, args);
                const result = action.name === "analyze_video"
                    ? await runAnalyzeVideo(action, configRef.current, getNodeRef.current)
                    : await executeActionRef.current(action);
                const success: CachedQwappResult = { ok: true, token, payload: result };
                resultCacheRef.current.set(requestId, success);
                postResult({ requestId, ...success }, targetOrigin);
            } catch (error) {
                const failure: CachedQwappResult = {
                    ok: false,
                    token,
                    error: error instanceof Error ? error.message : "画布工具执行失败",
                };
                resultCacheRef.current.set(requestId, failure);
                postResult({ requestId, ...failure }, targetOrigin);
            } finally {
                inflightRef.current.delete(requestId);
            }
        };

        window.addEventListener("message", onMessage);
        return () => {
            window.removeEventListener("message", onMessage);
        };
    }, []);

    useEffect(() => {
        if (!isQwappEmbed() || window.parent === window) return;
        if (!projectLoaded) return;

        const parent = window.parent;
        resultCacheRef.current.clear();
        parent.postMessage({ type: QWAPP_READY_TYPE, projectId } satisfies { type: typeof QWAPP_READY_TYPE; projectId: string }, "*");

        return () => {
            parent.postMessage({ type: QWAPP_UNREADY_TYPE, projectId } satisfies { type: typeof QWAPP_UNREADY_TYPE; projectId: string }, "*");
        };
    }, [projectId, projectLoaded]);
}

async function runAnalyzeVideo(
    action: CanvasAgentAction,
    config: AiConfig,
    getNode: (nodeId: string) => CanvasNodeData | undefined,
): Promise<CanvasAgentToolResult> {
    const nodeId = typeof action.arguments.nodeId === "string" ? action.arguments.nodeId : "";
    const question = typeof action.arguments.question === "string" ? action.arguments.question : "";
    const node = getNode(nodeId);
    const metadata = node?.metadata;
    if (node?.type !== CanvasNodeType.Video || (!metadata?.content && !metadata?.storageKey)) {
        return { ok: false, code: "video_required", message: "请选择当前画布上已有视频的节点" };
    }
    const { token, user } = useUserStore.getState();
    if (!token || !user || user.role === "guest") {
        return { ok: false, code: "login_required", message: LOGIN_REQUIRED_MESSAGE };
    }
    const source = await resolveMediaUrl(metadata.storageKey, metadata.content || "");
    if (!source) return { ok: false, code: "video_required", message: "找不到原视频" };
    return analyzeCanvasVideo({
        config,
        signal: new AbortController().signal,
        token,
        nodeId,
        source,
        storageKey: metadata.storageKey,
        question,
        detailed: action.arguments.detailed === true,
        startMs: typeof action.arguments.startMs === "number" ? action.arguments.startMs : undefined,
        endMs: typeof action.arguments.endMs === "number" ? action.arguments.endMs : undefined,
    });
}