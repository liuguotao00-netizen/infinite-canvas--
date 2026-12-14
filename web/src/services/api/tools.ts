/** 画布工具目录客户端。风格/特效/运镜 UI 暂未接入，接口与 Tool 表仍保留。 */
import { apiDelete, apiGet, apiPost } from "@/services/api/request";
import { AUTH_TOKEN_KEY } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

export type ToolScope = "public" | "favorites" | "custom";

export type ToolSummary = {
    id: number;
    type: string;
    labelEn: string;
    label: string;
    desc: string;
    tag: string;
    cover: string;
    ratio: string;
    mediaUrl: string;
    source: string;
    favorited: boolean;
};

export type ToolItem = ToolSummary & {
    prompt: string;
    extraInfo: string[];
};

export type ToolList = {
    tools: ToolSummary[];
    totalCount: number;
    page: number;
    pageSize: number;
    hasMore: boolean;
};

function token() {
    return useUserStore.getState().token || (typeof localStorage !== "undefined" ? localStorage.getItem(AUTH_TOKEN_KEY) : "") || "";
}

export async function listTools(params: { page?: number; pageSize?: number; scope?: ToolScope; type?: string; tag?: string; search?: string } = {}) {
    return apiGet<ToolList>("/api/v1/tools", params, token());
}

export async function getTool(id: number) {
    return apiGet<ToolItem>(`/api/v1/tools/${id}`, undefined, token());
}

export async function favoriteTool(id: number) {
    return apiPost<ToolItem>(`/api/v1/tools/${id}/favorite`, {}, token());
}

export async function unfavoriteTool(id: number) {
    return apiDelete<ToolItem>(`/api/v1/tools/${id}/favorite`, token());
}
