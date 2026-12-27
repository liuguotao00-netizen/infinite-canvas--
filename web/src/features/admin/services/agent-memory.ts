import { apiGet, compactApiParams } from "@/shared/api/client";
import type { AdminAgentMemoryDocumentList } from "./types";

/** 管理员只读查询用户长期记忆列表（遵循 /api/admin 统一 page/pageSize 服务端分页契约）。 */
export function fetchAdminAgentMemoryDocuments(params: { userId?: string; page?: number; pageSize?: number } = {}, signal?: AbortSignal) {
    return apiGet<AdminAgentMemoryDocumentList>("/api/admin/agent/memory-documents", compactApiParams(params), signal);
}
