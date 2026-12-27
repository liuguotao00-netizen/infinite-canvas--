import { apiGet, apiPut } from "@/shared/api/client";
import type { AdminAgentToolPolicy, AdminAgentToolPolicySavePayload } from "./types";

export function fetchAdminAgentTools(signal?: AbortSignal) {
    return apiGet<AdminAgentToolPolicy>("/api/admin/agent/tools", undefined, signal);
}

export function saveAdminAgentTools(payload: AdminAgentToolPolicySavePayload) {
    return apiPut<AdminAgentToolPolicy>("/api/admin/agent/tools", payload);
}
