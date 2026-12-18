import localforage from "localforage";
import { nanoid } from "nanoid";

import { createScopedLocalforageStore } from "@/lib/scoped-localforage";
import { seriesDraftStorageKey, type CreativeWorkflow, type SeriesPromptDraft } from "@/lib/workflow-model";
import { serializeHistoryLog, type GenerationCategory, type ImageHistoryLog } from "@/lib/workflow-workspace";
import { IMAGE_CATEGORY_STORE_KEY, imageCategoryStore, imageLogStore } from "@/services/generation-history-store";
import { saveImageGenerationLogs } from "@/services/api/generation-logs";

const WORKFLOW_STORE_KEY = "mfncanvas:creative-workflows";
const workflowStore = createScopedLocalforageStore(localforage.createInstance({ name: "mfncanvas", storeName: "creative_workflows" }));

/** 持久化工作流列表缓存。 */
export async function saveStoredWorkflows(items: CreativeWorkflow[]) {
    await workflowStore.setItem(WORKFLOW_STORE_KEY, items);
}

/** 持久化多图工作流的系列提示词草稿。 */
export async function saveSeriesPromptDrafts(workflowId: string, drafts: SeriesPromptDraft[]) {
    await workflowStore.setItem(seriesDraftStorageKey(workflowId), drafts);
}

/** 读取多图工作流的系列提示词草稿。 */
export async function loadSeriesPromptDrafts(workflowId: string) {
    return workflowStore.getItem<SeriesPromptDraft[]>(seriesDraftStorageKey(workflowId));
}

/** 写入工作流生成的生图历史（本地 + 账号远端）。 */
export async function saveWorkflowHistoryLog(token: string | null | undefined, log: ImageHistoryLog) {
    const serialized = serializeHistoryLog(log);
    await imageLogStore.setItem(log.id, serialized);
    if (token) await saveImageGenerationLogs(token, [serialized]).catch(() => undefined);
}

/** 按工作流名称查找或创建生图历史分类。 */
export async function ensureWorkflowCategory(name: string): Promise<GenerationCategory | null> {
    const trimmed = name.trim();
    if (!trimmed) return null;
    const categories = (await imageCategoryStore.getItem<GenerationCategory[]>(IMAGE_CATEGORY_STORE_KEY)) || [];
    const existing = categories.find((item) => item.name === trimmed);
    if (existing) return existing;
    const nextCategory = { id: nanoid(), name: trimmed, createdAt: Date.now() };
    await imageCategoryStore.setItem(IMAGE_CATEGORY_STORE_KEY, [...categories, nextCategory]);
    return nextCategory;
}
