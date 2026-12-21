// 由原 services/api/admin.ts 按领域拆分，统一通过 ./index 对外导出。
import { apiDelete, apiGet, apiPost, compactApiParams } from "@/shared/api/client";
import { ADMIN_CREDIT_SCALE } from "./constants";
import type { AdminCreditPool, AdminCreditAccount, AdminUser, AdminUserUpdateInput, AdminCreditLog, AdminUserTask, AdminUserTasksResponse, AdminUserListResponse, AdminUserQuery, AdminUserDetail, AdminCreditLogListResponse, AdminUserPagedList, AdminAuditEvent, AdminPromptCategory, AdminUserGroup, AdminUserGroupPayload } from "./types";

export function microToCredits(micro?: number | null) {
    if (micro == null || !Number.isFinite(micro)) return 0;
    return micro / ADMIN_CREDIT_SCALE;
}

export function formatAdminCredits(value?: number | null) {
    if (value == null || !Number.isFinite(value)) return "0";
    const rounded = Math.round(value * 100) / 100;
    return String(rounded);
}

function poolMicrocredits(account: AdminCreditAccount | undefined, pool: AdminCreditPool) {
    if (!account) return undefined;
    if (pool === "image") return account.imageAvailableMicrocredits;
    if (pool === "video") return account.videoAvailableMicrocredits;
    return account.availableMicrocredits;
}

export function adminUserCreditAccount(
    user?: Pick<AdminUser, "creditAccount" | "availableMicrocredits" | "reservedMicrocredits" | "imageAvailableMicrocredits" | "imageReservedMicrocredits" | "videoAvailableMicrocredits" | "videoReservedMicrocredits"> | null,
): AdminCreditAccount | undefined {
    if (!user) return undefined;
    if (user.creditAccount) return user.creditAccount;
    if (user.availableMicrocredits != null || user.imageAvailableMicrocredits != null || user.videoAvailableMicrocredits != null) {
        return {
            availableMicrocredits: user.availableMicrocredits,
            reservedMicrocredits: user.reservedMicrocredits,
            imageAvailableMicrocredits: user.imageAvailableMicrocredits,
            imageReservedMicrocredits: user.imageReservedMicrocredits,
            videoAvailableMicrocredits: user.videoAvailableMicrocredits,
            videoReservedMicrocredits: user.videoReservedMicrocredits,
        };
    }
    return undefined;
}

type AdminUserCreditSource = Pick<
    AdminUser,
    "creditAccount" | "availableMicrocredits" | "reservedMicrocredits" | "imageAvailableMicrocredits" | "imageReservedMicrocredits" | "videoAvailableMicrocredits" | "videoReservedMicrocredits"
> & { credits?: number };

export function adminPoolAvailableCredits(user: AdminUserCreditSource, pool: AdminCreditPool) {
    const account = adminUserCreditAccount(user);
    const micro = poolMicrocredits(account, pool);
    if (micro != null) return microToCredits(micro);
    if (pool === "general" && typeof user.credits === "number") return user.credits;
    return undefined;
}





export function creditLogAmount(item: AdminCreditLog) {
    if (item.amountMicrocredits != null && item.amountMicrocredits !== 0) return microToCredits(item.amountMicrocredits);
    if (item.amountMicrocredits === 0 && item.amount === 0) return 0;
    if (item.amountMicrocredits != null && Math.abs(item.amount || 0) > 1000) return microToCredits(item.amountMicrocredits);
    return item.amount;
}

function taskErrorText(error: AdminUserTask["error"]) {
    if (!error) return "";
    if (typeof error === "string") return error;
    return error.message || "";
}

function normalizeAdminUserTasks(res: AdminUserTasksResponse): AdminUserTask[] {
    const mapTask = (item: AdminUserTask, type: string): AdminUserTask => ({
        ...item,
        type: item.type || type,
        error: taskErrorText(item.error),
        createdAt: item.createdAt,
    });
    if (res.items?.length) return res.items.map((item) => mapTask(item, item.type || "image"));
    const images = (res.imageTasks || []).map((item) => mapTask(item, "image"));
    const videos = (res.videoTasks || []).map((item) => mapTask(item, "video"));
    return [...images, ...videos].sort((a, b) => String(b.createdAt || "").localeCompare(String(a.createdAt || "")));
}

export async function fetchAdminUsers(query: AdminUserQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminUserListResponse>("/api/admin/users", compactApiParams(query), signal);
}

/** 白名单映射管理端用户保存载荷：禁止传入 credits/非 strict DTO 字段。 */
export function toAdminUserUpdateInput(user: AdminUserUpdateInput & Record<string, unknown>): AdminUserUpdateInput {
    const input: AdminUserUpdateInput = {};
    if (typeof user.id === "string" && user.id.trim()) input.id = user.id;
    if (typeof user.username === "string") input.username = user.username.trim();
    if (typeof user.phone === "string") input.phone = user.phone.trim();
    if (user.role === "user" || user.role === "admin") input.role = user.role;
    if (user.status === "active" || user.status === "ban") input.status = user.status;
    if (typeof user.userGroup === "string") input.userGroup = user.userGroup || "default";
    if (typeof user.password === "string" && user.password) input.password = user.password;
    return input;
}

export async function saveAdminUser(normalized: AdminUserUpdateInput) {
    const payload = toAdminUserUpdateInput(normalized as AdminUserUpdateInput & Record<string, unknown>);
    return apiPost<AdminUser>("/api/admin/users", payload);
}

export async function adjustAdminUserPoolCredits(id: string, body: { pool?: AdminCreditPool; amountMicrocredits: number; note: string }) {
    if (!Number.isSafeInteger(body.amountMicrocredits) || body.amountMicrocredits === 0) {
        throw new Error("调账数量必须是非零整数微积分");
    }
    return apiPost<{ userId?: string; account?: AdminCreditAccount; pool?: AdminCreditPool; amountMicrocredits?: number }>(
        `/api/admin/users/${encodeURIComponent(id)}/credits/adjust`,
        {
            pool: body.pool || "general",
            amountMicrocredits: body.amountMicrocredits,
            note: body.note,
        },
    );
}

export async function setAdminUserGroup(id: string, groupCode: string) {
    return apiPost<{ userId: string; groupCode: string }>(`/api/admin/users/${encodeURIComponent(id)}/group`, { groupCode });
}

export async function bulkDisableAdminUsers(ids: string[]) {
    return apiPost<{ disabled?: number; disabledCount?: number }>("/api/admin/users/bulk-disable", { ids });
}

export async function fetchAdminUserDetail(id: string, signal?: AbortSignal) {
    return apiGet<AdminUserDetail>(`/api/admin/users/${encodeURIComponent(id)}/detail`, undefined, signal);
}

export async function fetchAdminUserLedger(id: string, query: AdminUserQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminCreditLogListResponse>(`/api/admin/users/${encodeURIComponent(id)}/ledger`, compactApiParams(query), signal);
}

export async function fetchAdminUserTasks(id: string, query: AdminUserQuery = {}, signal?: AbortSignal) {
    const res = await apiGet<AdminUserTasksResponse>(`/api/admin/users/${encodeURIComponent(id)}/tasks`, compactApiParams(query), signal);
    const items = normalizeAdminUserTasks(res);
    return { items, total: res.total ?? items.length, imageTasks: res.imageTasks, videoTasks: res.videoTasks };
}

export async function fetchAdminUserAuditEvents(id: string, query: AdminUserQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminUserPagedList<AdminAuditEvent>>(`/api/admin/users/${encodeURIComponent(id)}/audit-events`, compactApiParams(query), signal);
}

export async function deleteAdminUser(id: string) {
    return apiDelete<boolean>(`/api/admin/users/${encodeURIComponent(id)}`);
}

export async function fetchAdminCreditLogs(query: AdminUserQuery & { date?: string } = {}, signal?: AbortSignal) {
    return apiGet<AdminCreditLogListResponse>("/api/admin/credit-logs", compactApiParams(query), signal);
}

export async function fetchAdminPromptCategories(signal?: AbortSignal) {
    return apiGet<AdminPromptCategory[]>("/api/admin/prompt-categories", undefined, signal);
}

export async function fetchAdminUserGroups(signal?: AbortSignal) {
    return apiGet<{ groups: AdminUserGroup[] }>("/api/admin/user-groups", undefined, signal);
}

export async function createAdminUserGroup(item: AdminUserGroupPayload) {
    return apiPost<AdminUserGroup>("/api/admin/user-groups", item);
}

export async function saveAdminUserGroup(id: string, item: AdminUserGroupPayload) {
    return apiPost<AdminUserGroup>(`/api/admin/user-groups/${encodeURIComponent(id)}`, item);
}

export async function deleteAdminUserGroup(id: string) {
    return apiDelete<{ deleted: boolean }>(`/api/admin/user-groups/${encodeURIComponent(id)}`);
}
