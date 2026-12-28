import type { CanvasConnection, CanvasNodeData, CanvasProject } from "@/shared/types/canvas";

/**
 * 画布文档变更来源（纯类型定义，不携带副作用）。
 * 来源属于进程内变更上下文，不写入项目 JSON，不授予权限。
 */
export type CanvasChangeOrigin =
    | { kind: "author-input"; nodeId: string; field: "title" | "content" | "richText" | "prompt" }
    | { kind: "local-structure"; label?: string; entry?: "drag" | "paste" | "layout" | "create" | "delete" | "connect" | "batch" | "other" }
    | { kind: "history"; direction: "undo" | "redo"; nodeIds?: string[] }
    | { kind: "remote" }
    | { kind: "agent" }
    | { kind: "task" }
    | { kind: "restore" }
    | { kind: "asset-repair" }
    | { kind: "preview" };



/** 是否属于本地作者动作（进入本地增量历史、可申请作者文本租约）。 */
export function isLocalAuthorOrigin(origin: CanvasChangeOrigin): origin is Extract<CanvasChangeOrigin, { kind: "author-input" | "local-structure" }> {
    return origin.kind === "author-input" || origin.kind === "local-structure";
}

/** 是否真实用户输入（只有这一类允许申请作者文本编辑租约）。 */
export function isAuthorInputOrigin(origin: CanvasChangeOrigin): origin is Extract<CanvasChangeOrigin, { kind: "author-input" }> {
    return origin.kind === "author-input";
}

type CanvasDocumentPatchPaths = {
    nodeIds: string[];
    connectionIds: string[];
    projectFields: string[];
};

/** 计算一次文档提交实际触及的路径（只用于变更上下文与诊断，不进入持久化文档）。 */
export function canvasDocumentChangedPaths(before: CanvasProject | undefined, after: Partial<CanvasProject>): CanvasDocumentPatchPaths {
    const nodeIds: string[] = [];
    const connectionIds: string[] = [];
    const projectFields: string[] = [];
    const beforeNodes = new Map((before?.nodes || []).map((node) => [node.id, node]));
    for (const node of after.nodes || []) {
        if (beforeNodes.get(node.id) !== node) nodeIds.push(node.id);
    }
    if (before) {
        for (const node of before.nodes || []) {
            if (!(after.nodes || []).some((item) => item.id === node.id)) nodeIds.push(node.id);
        }
    }
    const beforeConnections = new Map((before?.connections || []).map((connection) => [connection.id, connection]));
    for (const connection of after.connections || []) {
        if (beforeConnections.get(connection.id) !== connection) connectionIds.push(connection.id);
    }
    if (before) {
        for (const connection of before.connections || []) {
            if (!(after.connections || []).some((item) => item.id === connection.id)) connectionIds.push(connection.id);
        }
    }
    if (after.backgroundMode !== undefined && after.backgroundMode !== before?.backgroundMode) projectFields.push("backgroundMode");
    if (Object.prototype.hasOwnProperty.call(after, "connectionStyle") && after.connectionStyle !== before?.connectionStyle) projectFields.push("connectionStyle");
    if (after.showImageInfo !== undefined && after.showImageInfo !== before?.showImageInfo) projectFields.push("showImageInfo");
    if (after.title !== undefined && after.title !== before?.title) projectFields.push("title");
    return { nodeIds, connectionIds, projectFields };
}

export type CanvasDocumentChange = {
    projectId: string;
    origin: CanvasChangeOrigin;
    actionId: string;
    sessionId: string;
    baseRevision: number;
    changedPaths: CanvasDocumentPatchPaths;
    before: CanvasProject;
    after: CanvasProject;
    nodes?: CanvasNodeData[];
    connections?: CanvasConnection[];
};

/** 动作级会话标识：用于连续文本合并分组与租约请求去重。 */
export function canvasTextHistoryGroupKey(origin: CanvasChangeOrigin): string | undefined {
    if (origin.kind !== "author-input") return undefined;
    return `${origin.nodeId}:${origin.field}`;
}
