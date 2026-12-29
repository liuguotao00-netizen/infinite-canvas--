import { apiDelete, apiGet, apiPatch, apiPost } from "@/shared/api/client";
import type {
    KnowledgeEntryItem,
    KnowledgeSourceItem,
    KnowledgeStylePreset,
    UserKnowledgeSourcesResponse,
} from "@/shared/types/knowledge";

export type CreateUserKnowledgeSourcePayload = {
    name: string;
    description?: string;
    domain?: string;
};

export type UpdateUserKnowledgeSourcePayload = {
    name?: string;
    description?: string;
    domain?: string;
    status?: "active" | "disabled";
};

export type CreateUserKnowledgeEntryPayload = {
    title?: string;
    content?: string;
    markdownText?: string;
    tags?: string[];
    platforms?: string[];
};

export type UpdateUserKnowledgeEntryPayload = {
    title?: string;
    content?: string;
    tags?: string[];
    platforms?: string[];
};

export function fetchUserKnowledgeSources() {
    return apiGet<UserKnowledgeSourcesResponse>("/api/v1/knowledge/sources");
}

export function createUserKnowledgeSource(payload: CreateUserKnowledgeSourcePayload) {
    return apiPost<KnowledgeSourceItem>("/api/v1/knowledge/sources", payload);
}

export function updateUserKnowledgeSource(id: string, payload: UpdateUserKnowledgeSourcePayload) {
    return apiPatch<KnowledgeSourceItem>(`/api/v1/knowledge/sources/${encodeURIComponent(id)}`, payload);
}

export function deleteUserKnowledgeSource(id: string) {
    return apiDelete<boolean>(`/api/v1/knowledge/sources/${encodeURIComponent(id)}`);
}

export function fetchUserKnowledgeEntries(sourceId: string) {
    return apiGet<KnowledgeEntryItem[]>(`/api/v1/knowledge/sources/${encodeURIComponent(sourceId)}/entries`);
}

export function createUserKnowledgeEntries(sourceId: string, payload: CreateUserKnowledgeEntryPayload) {
    return apiPost<KnowledgeEntryItem[]>(
        `/api/v1/knowledge/sources/${encodeURIComponent(sourceId)}/entries`,
        payload,
    );
}

export function updateUserKnowledgeEntry(entryId: string, payload: UpdateUserKnowledgeEntryPayload) {
    return apiPatch<KnowledgeEntryItem>(`/api/v1/knowledge/entries/${encodeURIComponent(entryId)}`, payload);
}

export function deleteUserKnowledgeEntry(entryId: string) {
    return apiDelete<boolean>(`/api/v1/knowledge/entries/${encodeURIComponent(entryId)}`);
}

export function fetchKnowledgeStylePresets() {
    return apiGet<KnowledgeStylePreset[]>("/api/v1/knowledge/styles");
}
