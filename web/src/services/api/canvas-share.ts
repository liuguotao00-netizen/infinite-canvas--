import type { CanvasProject } from "@/types/canvas";
import { apiDelete, apiGet, apiPost } from "@/services/api/request";
import { readAccessToken } from "@/lib/auth-token";

export type PublicCanvasShareProject = CanvasProject;

export type CanvasShareStatus = {
    enabled: boolean;
    token?: string;
    expiresAt?: string;
    createdAt?: string;
};

export type PublicCanvasShare = {
    project: CanvasProject;
    expiresAt?: string;
};

function requireToken() {
    const token = readAccessToken();
    if (!token) throw new Error("请先登录");
    return token;
}

export function getCanvasShare(projectId: string) {
    return apiGet<{ share: CanvasShareStatus }>(`/api/v1/canvas-projects/${encodeURIComponent(projectId)}/share`, undefined, requireToken());
}

export function createCanvasShare(projectId: string, params: { expiresDays: number; rotate?: boolean }) {
    return apiPost<{ share: CanvasShareStatus }>(`/api/v1/canvas-projects/${encodeURIComponent(projectId)}/share`, params, requireToken());
}

export function deleteCanvasShare(projectId: string) {
    return apiDelete<{ id: string }>(`/api/v1/canvas-projects/${encodeURIComponent(projectId)}/share`, requireToken());
}

export function getPublicCanvasShare(token: string) {
    return apiGet<PublicCanvasShare>(`/api/public/canvas-shares/${encodeURIComponent(token)}`);
}
