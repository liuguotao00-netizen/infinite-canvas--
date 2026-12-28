import { createClientUUID } from "./client-id";
import { normalizeCanvasNodes } from "@/features/canvas/lib/canvas-metadata";
import type { CanvasConnection, CanvasNodeData, CanvasProject } from "@/shared/types/canvas";
import { canvasDocumentChangedPaths, type CanvasChangeOrigin, type CanvasDocumentChange } from "../lib/canvas-change-origin";
import { currentCanvasChangeOrigin } from "./canvas-change-context";
import type { CanvasMediaAssetService, CanvasMediaBindResult, CanvasMediaBindSource } from "./canvas-media-assets";

type CanvasDocumentChangeListener = (change: CanvasDocumentChange) => void;

const changeListeners = new Map<string, Set<CanvasDocumentChangeListener>>();

/** 文档提交订阅：本地增量历史与租约/同步诊断只读取结构化变更，不另存画布副本。 */
export function subscribeCanvasDocumentChanges(projectId: string, listener: CanvasDocumentChangeListener) {
    let listeners = changeListeners.get(projectId);
    if (!listeners) {
        listeners = new Set();
        changeListeners.set(projectId, listeners);
    }
    listeners.add(listener);
    return () => {
        listeners?.delete(listener);
        if (listeners && listeners.size === 0) changeListeners.delete(projectId);
    };
}

function publishCanvasDocumentChange(change: CanvasDocumentChange) {
    const listeners = changeListeners.get(change.projectId);
    if (!listeners) return;
    for (const listener of [...listeners]) {
        try {
            listener(change);
        } catch (error) {
            console.warn("画布文档变更订阅处理失败", error);
        }
    }
}

export type CanvasDocumentPatch = Partial<
    Pick<
        CanvasProject,
        | "nodes"
        | "connections"
        | "chatSessions"
        | "activeChatId"
        | "agentConfig"
        | "autoTitlePending"
        | "backgroundMode"
        | "connectionStyle"
        | "showImageInfo"
        | "viewport"
        | "sidePanel"
        | "agentPanel"
        | "pendingAgentRequest"
        | "title"
    >
>;

export type CanvasDocumentCommitOptions = {
    origin?: CanvasChangeOrigin;
    /** 覆盖动作 ID（用于客户端聚合动作或测试断言）。 */
    actionId?: string;
    label?: string;
    /** 跳过媒体绑定（仅恢复/合并等已完成绑定的整份写入或视口类展示字段）。 */
    skipMediaBinding?: boolean;
};

export type CanvasDocumentCommitResult = {
    change: CanvasDocumentChange;
    media?: CanvasMediaBindResult;
};

function mediaSourceFor(origin: CanvasChangeOrigin): CanvasMediaBindSource {
    if (origin.kind === "task") return "canvas-generation";
    if (origin.kind === "restore") return "restore";
    if (origin.kind === "remote" || origin.kind === "agent") return "remote";
    if (origin.kind === "asset-repair") return "sync";
    return "canvas-upload";
}

function touchesDocumentContent(patch: CanvasDocumentPatch) {
    return Boolean(
        patch.nodes ||
            patch.connections ||
            patch.backgroundMode !== undefined ||
            Object.prototype.hasOwnProperty.call(patch, "connectionStyle") ||
            patch.showImageInfo !== undefined,
    );
}

/**
 * 唯一画布文档提交协调器（应用用例）：
 * - 统一处理来源、动作 ID、会话、基线版本与实际改动路径；
 * - 在节点写入边界通过 CanvasMediaAssetService 自动绑定/换绑媒体，不把绑定逻辑散落到 UI；
 * - 通过注入的 writer 写入唯一文档事实来源 useCanvasStore，返回结构化结果。
 */
export function createCanvasDocumentCommands(deps: {
    readProject(projectId: string): CanvasProject | undefined;
    writeProject(projectId: string, patch: CanvasDocumentPatch): void;
    mediaAssets?: CanvasMediaAssetService | null;
    getMediaAssets?: () => CanvasMediaAssetService | null;
    sessionId?: () => string;
    newActionId?: () => string;
}) {
    const sessionId = deps.sessionId ?? (() => createClientUUID());
    const newActionId = deps.newActionId ?? (() => createClientUUID());
    let session = "";

    const resolveMediaAssets = () => deps.mediaAssets ?? deps.getMediaAssets?.() ?? null;

    function bindNodes(projectId: string, before: CanvasProject, nodes: CanvasNodeData[], origin: CanvasChangeOrigin): { nodes: CanvasNodeData[]; media?: CanvasMediaBindResult } {
        const mediaAssets = resolveMediaAssets();
        if (!mediaAssets) return { nodes };
        const source = mediaSourceFor(origin);
        const media = mediaAssets.bindNodes({
            canvasId: projectId,
            previousNodes: before.nodes,
            nodes,
            source,
            allowRegister: source === "canvas-upload" || source === "canvas-manual" || source === "canvas-generation" || source === "sync" || source === "restore",
        });
        return { nodes: media.nodes, media };
    }

    function commit(projectId: string, patch: CanvasDocumentPatch, options: CanvasDocumentCommitOptions = {}): CanvasDocumentCommitResult | null {
        const before = deps.readProject(projectId);
        if (!before) return null;
        const origin = options.origin ?? currentCanvasChangeOrigin();
        let finalPatch = patch;
        if (finalPatch.nodes) {
            const normalizedNodes = normalizeCanvasNodes(finalPatch.nodes);
            if (normalizedNodes !== finalPatch.nodes) finalPatch = { ...finalPatch, nodes: normalizedNodes };
        }
        let media: CanvasMediaBindResult | undefined;
        if (finalPatch.nodes && !options.skipMediaBinding) {
            const bound = bindNodes(projectId, before, finalPatch.nodes, origin);
            media = bound.media;
            if (bound.nodes !== finalPatch.nodes) finalPatch = { ...finalPatch, nodes: bound.nodes };
        }
        deps.writeProject(projectId, finalPatch);
        const after: CanvasProject = { ...before, ...finalPatch };
        if (!session) session = sessionId();
        const changedPaths = canvasDocumentChangedPaths(before, finalPatch);
        const change: CanvasDocumentChange = {
            projectId,
            origin,
            actionId: options.actionId ?? newActionId(),
            sessionId: session,
            baseRevision: before.revision ?? 0,
            changedPaths,
            before,
            after,
            ...(finalPatch.nodes ? { nodes: finalPatch.nodes } : {}),
            ...(finalPatch.connections ? { connections: finalPatch.connections } : {}),
        };
        if (touchesDocumentContent(finalPatch) || origin.kind === "history") publishCanvasDocumentChange(change);
        return { change, ...(media ? { media } : {}) };
    }

    function commitNodes(projectId: string, update: CanvasNodeData[] | ((nodes: CanvasNodeData[]) => CanvasNodeData[]), options?: CanvasDocumentCommitOptions) {
        const before = deps.readProject(projectId);
        if (!before) return null;
        const next = typeof update === "function" ? update(before.nodes) : update;
        if (next === before.nodes) return null;
        return commit(projectId, { nodes: next }, options);
    }

    function commitConnections(projectId: string, update: CanvasConnection[] | ((connections: CanvasConnection[]) => CanvasConnection[]), options?: CanvasDocumentCommitOptions) {
        const before = deps.readProject(projectId);
        if (!before) return null;
        const next = typeof update === "function" ? update(before.connections) : update;
        if (next === before.connections) return null;
        return commit(projectId, { connections: next }, options);
    }

    return {
        commit,
        commitNodes,
        commitConnections,
    };
}

export type CanvasDocumentCommands = ReturnType<typeof createCanvasDocumentCommands>;
