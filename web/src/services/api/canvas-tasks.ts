import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { apiPost } from "@/services/api/request";
import { useUserStore } from "@/stores/use-user-store";

/**
 * 画布云端写入已硬切到 user-data-sync（ops journal）。
 * 本文件仅保留任务停止与删除入口；列表/保存请走 `@/services/api/user-data`。
 */

export async function stopCanvasTask(kind: "image" | "video" | "audio", id: string, workflow: boolean, source: "canvas" | "video-workbench" = "canvas") {
    const token = useUserStore.getState().token;
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    return apiPost<{ stopped: boolean }>("/api/v1/canvas/tasks/stop", { kind, id, workflow, source }, token);
}

export async function deleteCanvasProjects(ids: string[]) {
    const token = useUserStore.getState().token;
    const projectIds = Array.from(new Set(ids.map((id) => id.trim()).filter(Boolean)));
    if (!token || !projectIds.length) return;
    return apiPost<{ deleted: boolean }>("/api/v1/canvas/projects/delete", { ids: projectIds }, token);
}
