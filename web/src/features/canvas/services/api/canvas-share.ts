import type { CanvasProject } from "@/shared/types/canvas";
import { apiDelete, apiGet, apiPost } from "@/shared/api/client";



export type CanvasShareStatus = {
    enabled: boolean;
    token?: string;
    expiresAt?: string;
    createdAt?: string;
};

type PublicCanvasShare = {
    project: CanvasProject;
    expiresAt?: string;
};

/** 画布分享管理统一走 Cookie 会话，不携带任何前端 token 占位参数。 */
export function getCanvasShare(projectId: string) {
    return apiGet<{ share: CanvasShareStatus }>(`/api/v1/canvas-projects/${encodeURIComponent(projectId)}/share`);
}

export function createCanvasShare(projectId: string, params: { expiresDays: number; rotate?: boolean }) {
    return apiPost<{ share: CanvasShareStatus }>(`/api/v1/canvas-projects/${encodeURIComponent(projectId)}/share`, params);
}

export function deleteCanvasShare(projectId: string) {
    return apiDelete<{ id: string }>(`/api/v1/canvas-projects/${encodeURIComponent(projectId)}/share`);
}

export function getPublicCanvasShare(token: string) {
    return apiGet<PublicCanvasShare>(`/api/public/canvas-shares/${encodeURIComponent(token)}`);
}
