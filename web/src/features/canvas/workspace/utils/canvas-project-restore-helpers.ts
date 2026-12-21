import type { CanvasAssistantSession } from "@/shared/types/canvas";

export function canvasProjectRestoreContextKey(projectId: string, authUserId: string, reloadToken: number) {
    return `${projectId}:${authUserId}:${reloadToken}`;
}

export function hasActiveAssistantRun(sessions: CanvasAssistantSession[]) {
    return sessions.some((session) => session.messages.some((message) => message.status === "thinking" || message.status === "running"));
}

function sessionUpdatedAt(session: CanvasAssistantSession) {
    const parsed = Date.parse(session.updatedAt || session.createdAt || "");
    return Number.isFinite(parsed) ? parsed : 0;
}

/** 远端项目恢复时保留正在进行或更新的内存会话，避免覆盖 Agent 工具链中间态。 */
export function pickRestoredChatSessions(liveSessions: CanvasAssistantSession[], projectSessions: CanvasAssistantSession[]) {
    if (hasActiveAssistantRun(liveSessions)) return liveSessions;
    if (!liveSessions.length) return projectSessions;
    if (!projectSessions.length) return liveSessions;
    const liveUpdatedAt = Math.max(...liveSessions.map(sessionUpdatedAt));
    const projectUpdatedAt = Math.max(...projectSessions.map(sessionUpdatedAt));
    return liveUpdatedAt >= projectUpdatedAt ? liveSessions : projectSessions;
}
