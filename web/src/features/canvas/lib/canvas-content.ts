import { canonicalize } from "json-canonicalize";
import type { CanvasProject } from "@/shared/types/canvas";
import { projectChatSessionsForStorage } from "./canvas-agent-session-storage";

/** 本地视口/同步元数据不算文档编辑；会话列表按落盘口径剥离非持久化流式正文，避免 agent_delta 触发无效脏同步。 */
function canvasContentSnapshot(project: CanvasProject) {
    const { viewport: _viewport, updatedAt: _updatedAt, revision: _revision, remoteContentHash: _remoteContentHash, ...content } = project;
    return {
        ...content,
        chatSessions: projectChatSessionsForStorage(project.chatSessions),
    };
}

export function sameCanvasContent(left: CanvasProject | undefined, right: CanvasProject | undefined) {
    if (left === right) return true;
    if (!left || !right) return false;
    const a = canvasContentSnapshot(left) as Record<string, unknown>;
    const b = canvasContentSnapshot(right) as Record<string, unknown>;
    return [...new Set([...Object.keys(a), ...Object.keys(b)])].every((key) => {
        if (a[key] === b[key]) return true;
        if ((key === "nodes" || key === "connections") && Array.isArray(a[key]) && Array.isArray(b[key])) {
            const leftItems = a[key] as unknown[];
            const rightItems = b[key] as unknown[];
            return leftItems.length === rightItems.length && leftItems.every((item, index) => item === rightItems[index] || canonicalValue(item) === canonicalValue(rightItems[index]));
        }
        return canonicalValue(a[key]) === canonicalValue(b[key]);
    });
}

type ContentSnapshot = ReturnType<typeof canvasContentSnapshot>;

// 节点/数组可能被 store 原地修改（例如补写 metadata），按对象身份缓存会产生陈旧比较结果；
// 这里每次直接规范化，保证内容判定与真实字段一致。
function canonicalValue(value: unknown) {
    return canonicalize(value);
}

export async function canvasContentHash(project: CanvasProject): Promise<string> {
    return hashContent(canvasContentSnapshot(project));
}

async function hashContent(content: ContentSnapshot) {
    const serialized = canonicalize(content);
    if (!globalThis.crypto?.subtle) return `json:${serialized}`;
    const bytes = new TextEncoder().encode(serialized);
    const digest = await crypto.subtle.digest("SHA-256", bytes);
    return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
}
