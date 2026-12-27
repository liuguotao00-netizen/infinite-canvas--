import type { Dispatch, SetStateAction } from "react";

import type { WorkflowExternalTaskFailure, WorkflowExternalTaskStart, WorkflowExternalTaskSuccess } from "@/features/workflows";
import type { GeneratedImage, GenerationResult } from "@/features/workbench/services/generation-history/image-workbench-types";
import { createDeliveryReceipt } from "@/shared/lib/delivery-receipt";
import { buildGenerationLogConfig, createWorkflowResultId } from "@/features/workbench/services/generation-history/image-history";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { usesAccountProxy } from "@/shared/auth/auth-gate";

type ImageWorkflowEventsInput = {
    effectiveConfig: AiConfig;
    setResultViewMode: (mode: any) => void;
    setActiveResultCategoryId: Dispatch<SetStateAction<string | null>>;
    setResults: Dispatch<SetStateAction<GenerationResult[]>>;
    setNow: Dispatch<SetStateAction<number>>;
    refreshLogs: () => Promise<unknown>;
    refreshCategories: () => Promise<unknown>;
};

/** 内嵌工作流任务事件映射：将工作流开始/成功/失败同步到图片工作台结果列表。 */
export function useImageWorkflowEvents(input: ImageWorkflowEventsInput) {
    const { effectiveConfig, setResultViewMode, setActiveResultCategoryId, setResults, setNow, refreshLogs, refreshCategories } = input;
    const usesBackendImageTasks = (value: AiConfig) => usesAccountProxy(value);
    const handleWorkflowTaskStarted = (task: WorkflowExternalTaskStart) => {
        if (usesBackendImageTasks(effectiveConfig)) {
            setResultViewMode("all");
            setActiveResultCategoryId(null);
            return;
        }
        const configSnapshot = buildGenerationLogConfig({
            ...effectiveConfig,
            ...task.config,
            model: task.model,
            imageModel: task.model,
            count: String(task.count),
        });
        const pendingItems: GenerationResult[] = Array.from({ length: task.count }, (_, index) => ({
            id: createWorkflowResultId(task.taskId, index),
            status: "pending",
            createdAt: task.startedAt,
            prompt: task.prompt,
            model: task.model,
            config: configSnapshot,
            references: task.references || [],
            workflowId: task.workflowId,
            workflowName: task.workflowName,
            workflowInputs: task.inputs,
            workflowTaskId: task.taskId,
        }));
        setResultViewMode("all");
        setActiveResultCategoryId(null);
        setResults((value) => [...pendingItems, ...value]);
        setNow(Date.now());
    };

    const handleWorkflowTaskSuccess = (task: WorkflowExternalTaskSuccess) => {
        setResults((value) => {
            const next = [...value];
            task.images.forEach((image, index) => {
                const resultId = createWorkflowResultId(task.taskId, index);
                const existingIndex = next.findIndex((item) => item.id === resultId);
                const nextImage: GeneratedImage = {
                    id: image.id,
                    dataUrl: image.imageUrl,
                    storageKey: image.storageKey,
                    durationMs: image.durationMs || task.durationMs,
                    width: image.width,
                    height: image.height,
                    bytes: image.bytes,
                    mimeType: image.mimeType,
                    deliveryReceipt: createDeliveryReceipt({
                        sourceKind: "task",
                        taskId: task.taskId,
                        outputIndex: index,
                        targetNodeId: `workbench:${task.taskId}:${index}`,
                        intent: "asset-only",
                        resourceKey: image.storageKey || image.imageUrl,
                    }),
                };
                if (existingIndex >= 0) {
                    next[existingIndex] = { ...next[existingIndex], status: "success", image: nextImage, durationMs: task.durationMs };
                } else {
                    next.unshift({
                        id: resultId,
                        status: "success",
                        createdAt: task.endedAt,
                        prompt: image.prompt,
                        model: effectiveConfig.imageModel || effectiveConfig.model,
                        config: buildGenerationLogConfig(effectiveConfig),
                        references: [],
                        image: nextImage,
                        durationMs: task.durationMs,
                        workflowId: image.workflowId,
                        workflowName: image.workflowName,
                        workflowTaskId: task.taskId,
                    });
                }
            });
            return next;
        });
        setResultViewMode("all");
        setActiveResultCategoryId(null);
        void Promise.all([refreshLogs(), refreshCategories()]).then(() => {
            setResults((value) => value.filter((item) => item.workflowTaskId !== task.taskId));
        }).catch(() => undefined);
    };

    const handleWorkflowTaskFailure = (task: WorkflowExternalTaskFailure) => {
        setResults((value) =>
            value.map((item) =>
                item.workflowTaskId === task.taskId
                    ? {
                          ...item,
                          status: "failed",
                          error: task.error,
                          durationMs: task.durationMs,
                      }
                    : item,
            ),
        );
    };
    return { handleWorkflowTaskStarted, handleWorkflowTaskSuccess, handleWorkflowTaskFailure };
}
