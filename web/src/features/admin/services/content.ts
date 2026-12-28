// 由原 services/api/admin.ts 按领域拆分，统一通过 ./index 对外导出。
import { apiDelete, apiGet, apiPost, apiPut, compactApiParams } from "@/shared/api/client";
import type { Prompt, PromptListResponse } from "@/shared/api/prompts";
import type { AgentSkill, AgentSkillFile } from "@/shared/api/agent-skills";
import type { CreativeWorkflowRecord } from "@/shared/api/user-config";
import type { WorkflowCatalog } from "@/shared/lib/workflow-catalog";
import type { AdminPromptCategory, AdminPromptQuery, AdminAssetListResponse, AdminAssetQuery, AdminAsset } from "./types";

export async function createAdminPromptCategory(payload: { name: string; category?: string; parentId?: string; sortOrder?: number }) {
    return apiPost<AdminPromptCategory>("/api/admin/prompt-categories", payload);
}

export async function deleteAdminPromptCategory(category: string) {
    return apiDelete<boolean>(`/api/admin/prompt-categories/${encodeURIComponent(category)}`);
}

export async function fetchAdminPrompts(query: AdminPromptQuery = {}, signal?: AbortSignal) {
    return apiGet<PromptListResponse>("/api/admin/prompts", compactApiParams(query), signal);
}

export async function saveAdminPrompt(prompt: Partial<Prompt>) {
    return apiPost<Prompt>("/api/admin/prompts", prompt);
}

export async function deleteAdminPrompt(id: string) {
    return apiDelete<boolean>(`/api/admin/prompts/${encodeURIComponent(id)}`);
}

export async function deleteAdminPrompts(ids: string[]) {
    return apiPost<boolean>("/api/admin/prompts/batch-delete", { ids });
}

interface AdminPromptSyncCustomSource {
    id: string;
    name: string;
    url: string;
    enabled: boolean;
}

export interface AdminPromptSyncConfig {
    autoSyncEnabled: boolean;
    intervalHours: number;
    githubProxyPrefix: string;
    youMindEnabled: boolean;
    seedanceEnabled: boolean;
    customSources: AdminPromptSyncCustomSource[];
}

interface AdminPromptSyncSourceResult {
    id: string;
    name: string;
    kind: "builtin" | "custom";
    upstreamCount: number;
    created: number;
    updated: number;
    error?: string;
}

export interface AdminPromptSyncStatus {
    config: AdminPromptSyncConfig;
    state: {
        lastAttemptAt?: string;
        lastSuccessAt?: string;
        trigger?: string;
        lastError?: string;
        sources: AdminPromptSyncSourceResult[];
    };
    running: boolean;
    nextSyncAt?: string;
}

export function fetchAdminPromptSyncStatus(signal?: AbortSignal) {
    return apiGet<AdminPromptSyncStatus>("/api/admin/prompts/sync-status", undefined, signal);
}

export function saveAdminPromptSyncConfig(config: AdminPromptSyncConfig) {
    return apiPut<AdminPromptSyncStatus>("/api/admin/prompts/sync-config", config);
}

export function syncAdminPromptsNow() {
    return apiPost<AdminPromptSyncStatus>("/api/admin/prompts/sync", {});
}

export function fetchAdminAgentSkills(signal?: AbortSignal) {
    return apiGet<AgentSkill[]>("/api/admin/agent-skills", undefined, signal);
}

export function saveAdminAgentSkill(skill: Partial<AgentSkill>) {
    return apiPost<AgentSkill>("/api/admin/agent-skills", skill);
}

export function fetchAdminAgentSkillFiles(id: string, signal?: AbortSignal) {
    return apiGet<AgentSkillFile[]>(`/api/admin/agent-skills/${encodeURIComponent(id)}/files`, undefined, signal);
}

export function deleteAdminAgentSkill(id: string) {
    return apiDelete<boolean>(`/api/admin/agent-skills/${encodeURIComponent(id)}`);
}

export function fetchAdminCreativeWorkflows(catalog?: WorkflowCatalog | "pending", signal?: AbortSignal) {
    return apiGet<CreativeWorkflowRecord[]>("/api/admin/creative-workflows", catalog ? { catalog } : undefined, signal);
}

export function saveAdminCreativeWorkflow(workflow: Partial<CreativeWorkflowRecord>) {
    return apiPost<CreativeWorkflowRecord>("/api/admin/creative-workflows", workflow);
}

export function deleteAdminCreativeWorkflow(id: string) {
    return apiDelete<boolean>(`/api/admin/creative-workflows/${encodeURIComponent(id)}`);
}

export function reviewAdminCreativeWorkflow(personalId: string, payload: { action: "approve" | "reject"; note?: string }) {
    return apiPost<CreativeWorkflowRecord>(`/api/admin/creative-workflows/${encodeURIComponent(personalId)}/review`, payload);
}

export async function fetchAdminAssets(query: AdminAssetQuery = {}, signal?: AbortSignal) {
    return apiGet<AdminAssetListResponse>("/api/admin/assets", compactApiParams(query), signal);
}

export async function saveAdminAsset(asset: Partial<AdminAsset>) {
    return apiPost<AdminAsset>("/api/admin/assets", asset);
}

export async function deleteAdminAsset(id: string) {
    return apiDelete<boolean>(`/api/admin/assets/${encodeURIComponent(id)}`);
}
