"use client";

import { useRef } from "react";
import { nanoid } from "nanoid";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { channelProtocolForConfig } from "@/shared/lib/model-config-pure";
import { createDefaultInputValues, normalizeAgentDraft, normalizeSeriesDraft, normalizeWorkflow } from "@/shared/lib/workflow-model";
import { isDisposableReferenceFile, recordToWorkflow, referenceUsedByWorkflowTask, workflowToRecord } from "@/shared/lib/workflow-workspace";
import { deleteStoredImages, imageToDataUrl, uploadImage } from "@/shared/media/image-storage";

import { draftUserWorkflow, deleteUserWorkflow, fetchPublicWorkflows, fetchUserConfig, fetchUserWorkflows, fetchWorkflowAgentDraft, fetchWorkflowAgentDrafts, forkUserWorkflow, saveUserWorkflow, submitUserWorkflow, type WorkflowAgentDraftResponse, type WorkflowAgentDraftSummary } from "@/shared/api/user-config";
import { loadSeriesPromptDrafts, saveStoredWorkflows } from "@/shared/lib/workflow-history";

import type { CreativeWorkflow } from "@/shared/lib/workflow-model";
import type { WorkflowCatalog } from "@/shared/lib/workflow-catalog";
import type { CreativeWorkflowActionContext } from "./creative-workflow-context";
import type { InsertAssetPayload } from "@/features/assets";

/**
 * 工作流列表与引用素材相关操作：负责目录刷新、保存/发布/删除、Agent 草稿与素材引用清理。
 * 通过 ctx 注入页面状态，避免主组件堆积大量闭包逻辑。
 */
export function useCreativeWorkflowLibraryActions(ctx: CreativeWorkflowActionContext) {
    const { message, modal, token, effectiveConfig, isAiConfigReady, openConfigDialog, workflows, setWorkflows, setEditingWorkflow, runningWorkflow, setRunningWorkflow, setInputValues, workflowReferences, setWorkflowReferences, setWorkflowAssetPickerOpen, workflowTasks, setSeriesDrafts, setSeriesBatchAppend, catalogTab, setCatalogLoading, setAgentOpen, agentPrompt, setAgentPrompt, agentTextModel, agentTextChannelId, setAgentLoading, agentDraft, setAgentDraft, setAgentWarnings, agentReferences, setAgentReferences, setAgentAssetPickerOpen, workflowSyncEnabledRef, seriesDraftsLoadedRef } = ctx;
    const agentIdempotencyKeyRef = useRef("");
    const agentDraftIdRef = useRef("");
    const refreshWorkflows = async (catalog: WorkflowCatalog = catalogTab) => {
        setCatalogLoading(true);
        try {
            if (catalog === "official" || catalog === "community") {
                const remote = await fetchPublicWorkflows<CreativeWorkflow>(catalog);
                setWorkflows(remote.map(recordToWorkflow).sort((a, b) => (a.sort || 0) - (b.sort || 0) || b.updatedAt - a.updatedAt));
                return;
            }
            if (token) {
                try {
                    const config = await fetchUserConfig();
                    workflowSyncEnabledRef.current = config.syncCapabilities?.workflows === true;
                    if (!workflowSyncEnabledRef.current) throw new Error("workflow sync unavailable");
                    const remote = await fetchUserWorkflows<CreativeWorkflow>( "personal");
                    const items = remote.map(recordToWorkflow).sort((a, b) => b.updatedAt - a.updatedAt);
                    setWorkflows(items);
                    await saveStoredWorkflows(items);
                    return;
                } catch {
                    workflowSyncEnabledRef.current = false;
                    setWorkflows([]);
                    return;
                }
            }
            setWorkflows([]);
        } finally {
            setCatalogLoading(false);
        }
    };

    const saveWorkflows = async (items: CreativeWorkflow[]) => {
        const sorted = [...items].sort((a, b) => b.updatedAt - a.updatedAt);
        setWorkflows(sorted);
        await saveStoredWorkflows(sorted);
    };

    const openRunner = (workflow: CreativeWorkflow) => {
        if (!token) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        if (workflow.enabled === false) {
            message.warning("该工作流已下架");
            return;
        }
        seriesDraftsLoadedRef.current = false;
        setRunningWorkflow(workflow);
        setInputValues(createDefaultInputValues(workflow));
        setWorkflowReferences([]);
        setSeriesDrafts([]);
        if (workflow.mode === "multi_image_series") {
            void loadSeriesPromptDrafts(workflow.id)
                .then((drafts) => {
                    setSeriesDrafts((drafts || []).map(normalizeSeriesDraft));
                    seriesDraftsLoadedRef.current = true;
                })
                .catch(() => {
                    seriesDraftsLoadedRef.current = true;
                });
        } else {
            seriesDraftsLoadedRef.current = true;
        }
    };

    const closeRunner = () => {
        setRunningWorkflow(null);
        setSeriesDrafts([]);
        setSeriesBatchAppend("");
        seriesDraftsLoadedRef.current = false;
    };

    const addWorkflowReferences = async (files?: FileList | null) => {
        const imageFiles = Array.from(files || []).filter((file) => file.type.startsWith("image/"));
        const next = await Promise.all(
            imageFiles.map(async (file) => {
                const image = await uploadImage(file);
                return { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey, source: "upload" as const, temporary: true };
            }),
        );
        setWorkflowReferences((value) => [...value, ...next]);
    };

    const removeWorkflowReference = async (id: string) => {
        const reference = workflowReferences.find((item) => item.id === id);
        setWorkflowReferences((value) => value.filter((item) => item.id !== id));
        if (reference?.storageKey && isDisposableReferenceFile(reference) && !referenceUsedByWorkflowTask(reference, workflowTasks)) {
            try {
                await deleteStoredImages([reference.storageKey]);
            } catch (error) {
                message.error(error instanceof Error ? error.message : "参考图文件删除失败");
            }
        }
    };

    const addAgentReferences = async (files?: FileList | null) => {
        const imageFiles = Array.from(files || []).filter((file) => file.type.startsWith("image/"));
        const next = await Promise.all(
            imageFiles.map(async (file) => {
                const image = await uploadImage(file);
                return { id: nanoid(), name: file.name, type: image.mimeType, dataUrl: image.url, storageKey: image.storageKey, source: "upload" as const, temporary: true };
            }),
        );
        setAgentReferences((value) => [...value, ...next]);
    };

    const removeAgentReference = async (id: string) => {
        const reference = agentReferences.find((item) => item.id === id);
        setAgentReferences((value) => value.filter((item) => item.id !== id));
        if (reference?.storageKey && isDisposableReferenceFile(reference)) {
            try {
                await deleteStoredImages([reference.storageKey]);
            } catch (error) {
                message.error(error instanceof Error ? error.message : "参考图文件删除失败");
            }
        }
    };

    const cleanupAgentReferences = async () => {
        const keys = agentReferences.filter(isDisposableReferenceFile).map((item) => item.storageKey).filter((key): key is string => Boolean(key));
        setAgentReferences([]);
        if (keys.length) await deleteStoredImages(keys).catch((error) => message.error(error instanceof Error ? error.message : "参考图文件删除失败"));
    };

    const insertWorkflowAsset = (payload: InsertAssetPayload) => {
        if (payload.kind === "text") {
            const text = payload.content.trim();
            if (text) setInputValues((value) => ({ ...value, [runningWorkflow?.variables[0]?.key || "asset_text"]: text }));
            setWorkflowAssetPickerOpen(false);
            return;
        }
        if (payload.kind !== "image") {
            message.warning("视频素材不能作为工作流参考图");
            return;
        }
        setWorkflowReferences((value) => [
            ...value,
            {
                id: nanoid(),
                name: payload.title,
                type: payload.mimeType || "image/png",
                dataUrl: payload.dataUrl,
                storageKey: payload.storageKey,
                source: payload.source === "asset" ? "asset" : "library",
                assetId: payload.assetId,
                temporary: false,
            },
        ]);
        setWorkflowAssetPickerOpen(false);
    };

    const insertAgentAsset = (payload: InsertAssetPayload) => {
        if (payload.kind === "text") {
            const text = payload.content.trim();
            if (text) setAgentPrompt((value) => (value.trim() ? `${value.trim()}\n\n${text}` : text));
            setAgentAssetPickerOpen(false);
            return;
        }
        if (payload.kind !== "image") {
            message.warning("视频素材不能作为工作流 Agent 参考图");
            return;
        }
        setAgentReferences((value) => [
            ...value,
            {
                id: nanoid(),
                name: payload.title,
                type: payload.mimeType || "image/png",
                dataUrl: payload.dataUrl,
                storageKey: payload.storageKey,
                source: payload.source === "asset" ? "asset" : "library",
                assetId: payload.assetId,
                temporary: false,
            },
        ]);
        setAgentAssetPickerOpen(false);
    };

    const saveWorkflow = async (workflow: CreativeWorkflow) => {
        if (!workflow.name.trim()) {
            message.error("请输入工作流名称");
            return;
        }
        if (!workflow.config.promptTemplate.trim()) {
            message.error("请输入提示词模板");
            return;
        }
        const now = Date.now();
        let normalized = normalizeWorkflow({ ...workflow, name: workflow.name.trim(), category: workflow.category.trim(), updatedAt: now, createdAt: workflow.createdAt || now });
        try {
            if (token && workflowSyncEnabledRef.current) {
                normalized = recordToWorkflow(await saveUserWorkflow( workflowToRecord(normalized)));
                await refreshWorkflows("personal");
            } else {
                await saveWorkflows([normalized, ...workflows.filter((item) => item.id !== normalized.id)]);
            }
        } catch (error) {
            await saveWorkflows([normalized, ...workflows.filter((item) => item.id !== normalized.id)]);
            message.warning(error instanceof Error && error.message === "接口不存在" ? "工作流同步接口不可用，已先保存到本地。请重启后端后再同步到账号。" : "远端保存失败，已先保存到本地");
        }
        if (agentDraft?.id === workflow.id) {
            await cleanupAgentReferences();
            setAgentDraft(null);
        }
        setEditingWorkflow(null);
        message.success("工作流已保存");
    };

    const addWorkflowToPersonal = async (workflow: CreativeWorkflow) => {
        if (!token) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        if (workflow.enabled === false) {
            message.warning("该工作流已下架");
            return;
        }
        try {
            const saved = recordToWorkflow(await forkUserWorkflow<CreativeWorkflow>( workflow.id));
            message.success(`「${saved.name}」已添加到我的工作流`);
            if (catalogTab === "personal") await refreshWorkflows("personal");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "添加失败");
        }
    };

    const duplicateWorkflow = async (workflow: CreativeWorkflow) => {
        if (workflow.catalog === "official" || workflow.catalog === "community") {
            await addWorkflowToPersonal(workflow);
            return;
        }
        const now = Date.now();
        const copy = normalizeWorkflow({
            ...workflow,
            id: nanoid(),
            ownerUserId: undefined,
            editable: true,
            catalog: "personal",
            publishStatus: "none",
            publishedWorkflowId: undefined,
            name: `${workflow.name} 副本`,
            createdAt: now,
            updatedAt: now,
            lastRunAt: undefined,
        });
        try {
            if (token && workflowSyncEnabledRef.current) {
                await saveUserWorkflow( workflowToRecord(copy));
                await refreshWorkflows("personal");
            } else {
                await saveWorkflows([copy, ...workflows]);
            }
            message.success("已创建副本");
        } catch (error) {
            await saveWorkflows([copy, ...workflows]);
            message.warning(error instanceof Error && error.message === "接口不存在" ? "工作流同步接口不可用，副本已先保存到本地。请重启后端。" : "远端复制失败，副本已先保存到本地");
        }
    };

    const submitWorkflowForReview = async (workflow: CreativeWorkflow) => {
        if (!token) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        modal.confirm({
            title: workflow.publishedWorkflowId ? "更新社区版本" : "提报社区工作流",
            content: workflow.publishedWorkflowId
                ? "管理员审核通过后，将用当前个人版本覆盖社区中的发布快照。"
                : "管理员审核通过后，将在社区工作流中展示该模板。审核期间不可编辑。",
            okText: "提交审核",
            cancelText: "取消",
            onOk: async () => {
                try {
                    await submitUserWorkflow( workflow.id);
                    await refreshWorkflows("personal");
                    message.success("已提交审核");
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "提报失败");
                }
            },
        });
    };

    const deleteWorkflow = (workflow: CreativeWorkflow) => {
        modal.confirm({
            title: "删除工作流",
            content: `确定删除「${workflow.name}」吗？本地模板会被移除，已生成的图片历史不受影响。`,
            okText: "删除",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: async () => {
                try {
                    if (token && workflowSyncEnabledRef.current) {
                        await deleteUserWorkflow( workflow.id);
                        await refreshWorkflows("personal");
                    } else {
                        await saveWorkflows(workflows.filter((item) => item.id !== workflow.id));
                    }
                } catch (error) {
                    await saveWorkflows(workflows.filter((item) => item.id !== workflow.id));
                    message.warning(error instanceof Error && error.message === "接口不存在" ? "工作流同步接口不可用，已先从本地移除。请重启后端。" : "远端删除失败，已先从本地移除");
                }
                if (runningWorkflow?.id === workflow.id) setRunningWorkflow(null);
            },
        });
    };

    const applyDraftResult = (result: WorkflowAgentDraftResponse<Partial<CreativeWorkflow>>) => {
        if (result.draftId) agentDraftIdRef.current = result.draftId;
        if (result.status === "processing" || !result.draft) {
            message.info("草稿仍在生成，请稍后从最近草稿取回");
            return false;
        }
        setAgentDraft(normalizeAgentDraft(result.draft, effectiveConfig));
        setAgentWarnings(result.warnings || []);
        return true;
    };

    const restoreAgentDraft = async (draftId: string) => {
        const result = await fetchWorkflowAgentDraft<Partial<CreativeWorkflow>>(draftId);
        applyDraftResult(result);
    };

    const refreshRecentAgentDrafts = async (): Promise<WorkflowAgentDraftSummary[]> => {
        if (!token) return [];
        try {
            const result = await fetchWorkflowAgentDrafts();
            return result.items || [];
        } catch {
            return [];
        }
    };

    const runWorkflowAgent = async () => {
        const text = agentPrompt.trim();
        if (!text) {
            message.error("请输入工作流需求");
            return;
        }
        if (!token) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        setAgentLoading(true);
        try {
            const textModel = agentTextModel || effectiveConfig.textModel || effectiveConfig.model;
            const textChannelId = agentTextChannelId || effectiveConfig.textChannelId;
            const textConfig = { ...effectiveConfig, model: textModel, textModel, textChannelId, activeChannelId: textChannelId };
            if (!isAiConfigReady(textConfig, textModel)) {
                openConfigDialog(true);
                return;
            }
            if (!agentIdempotencyKeyRef.current) agentIdempotencyKeyRef.current = nanoid();
            const referenceDataUrls = await Promise.all(agentReferences.map((image) => imageToDataUrl(image)));
            const result = await draftUserWorkflow<Partial<CreativeWorkflow>>({
                prompt: text,
                model: textModel,
                channelId: textChannelId,
                protocol: channelProtocolForConfig(textConfig),
                references: referenceDataUrls.filter(Boolean),
                idempotencyKey: agentIdempotencyKeyRef.current,
            });
            if (result.status === "processing" && result.draftId) {
                agentDraftIdRef.current = result.draftId;
                message.info("草稿生成中，可稍后从最近草稿取回");
                return;
            }
            applyDraftResult(result);
            agentIdempotencyKeyRef.current = "";
        } catch (error) {
            if (agentDraftIdRef.current) {
                try {
                    await restoreAgentDraft(agentDraftIdRef.current);
                    return;
                } catch {
                    // 断连后按原标识重查失败时再提示原错误。
                }
            }
            message.error(error instanceof Error ? error.message : "工作流 Agent 生成失败");
        } finally {
            setAgentLoading(false);
        }
    };

    const applyAgentDraft = () => {
        if (!agentDraft) return;
        setEditingWorkflow(agentDraft);
        setAgentOpen(false);
    };

    return {
        refreshWorkflows, saveWorkflows, openRunner, closeRunner,
        addWorkflowReferences, removeWorkflowReference, addAgentReferences, removeAgentReference,
        cleanupAgentReferences, insertWorkflowAsset, insertAgentAsset,
        saveWorkflow, addWorkflowToPersonal, duplicateWorkflow, submitWorkflowForReview,
        deleteWorkflow, runWorkflowAgent, applyAgentDraft, restoreAgentDraft, refreshRecentAgentDrafts,
    };
}
