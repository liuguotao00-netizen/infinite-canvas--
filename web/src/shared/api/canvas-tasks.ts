import { apiPost } from "@/shared/api/client";

/**
 * 画布云端写入已硬切到 user-data-sync（ops journal）。
 * 本文件仅保留任务停止与删除入口；列表/保存请走 `@/shared/api/user-data`。
 * 认证统一由 Cookie 会话与后端 UserAuth 中间件处理，前端不再传 token 占位参数。
 */

export async function stopCanvasTask(kind: "image" | "video" | "audio", id: string, workflow: boolean, source: "canvas" | "video-workbench" = "canvas") {
    return apiPost<{ stopped: boolean }>("/api/v1/canvas/tasks/stop", { kind, id, workflow, source });
}

export async function deleteCanvasProjects(ids: string[]) {
    const projectIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    if (!projectIds.length) return;
    return apiPost<{ deleted: boolean }>("/api/v1/canvas-projects/delete", { ids: projectIds });
}
