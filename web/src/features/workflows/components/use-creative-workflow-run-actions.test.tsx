// @vitest-environment jsdom
import { renderHook, act } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const createCanvasImageTaskMock = vi.fn();
const submitWorkflowTaskMock = vi.fn();
const workflowMediaSourceMock = vi.fn(async (url: string, _provider?: "runninghub" | "comfyui") => `https://cdn.example.com/${encodeURIComponent(url)}`);
const imageToDataUrlMock = vi.fn(async (image: { dataUrl?: string }) => image.dataUrl || "data:image/png;base64,AAA");
const requestImageQuestionMock = vi.fn();
const saveWorkflowHistoryLogMock = vi.fn(async (..._args: unknown[]) => undefined);
const ensureWorkflowCategoryMock = vi.fn(async (..._args: unknown[]) => ({ id: "cat-1", name: "测试工作流" }));

vi.mock("@/shared/runtime-bridge", () => ({
    createCanvasImageTask: (...args: unknown[]) => createCanvasImageTaskMock(...args),
}));

vi.mock("@/shared/api/workflow-generation", () => ({
    submitWorkflowTask: (...args: unknown[]) => submitWorkflowTaskMock(...args),
    workflowMediaSource: (url: string, provider?: "runninghub" | "comfyui") => workflowMediaSourceMock(url, provider),
}));

vi.mock("@/shared/media/image-storage", () => ({
    imageToDataUrl: (image: { dataUrl?: string }) => imageToDataUrlMock(image),
}));

vi.mock("@/shared/api/image", () => ({
    requestImageQuestion: (...args: unknown[]) => requestImageQuestionMock(...args),
}));

vi.mock("@/features/workflows/lib/workflow-history", () => ({
    ensureWorkflowCategory: (...args: unknown[]) => ensureWorkflowCategoryMock(...args),
    saveWorkflowHistoryLog: (...args: unknown[]) => saveWorkflowHistoryLogMock(...args),
}));

import { useCreativeWorkflowRunActions } from "./use-creative-workflow-run-actions";
import type { CreativeWorkflowActionContext } from "./creative-workflow-context";
import type { CreativeWorkflow, SeriesPromptDraft } from "@/features/workflows/lib/workflow-model";
import { defaultConfig } from "@/shared/lib/model-config-pure";

function createWorkflow(mode: CreativeWorkflow["mode"] = "single_image"): CreativeWorkflow {
    return {
        id: "wf-1",
        name: "海报工作流",
        description: "",
        category: "营销",
        mode,
        variables: [],
        config: {
            promptTemplate: "测试提示词",
            model: "img-model",
            imageModel: "img-model",
            imageChannelId: "ch-1",
            size: "1024x1024",
            quality: "standard",
            count: "1",
        },
        seriesConfig: {
            targetCount: 2,
            concurrency: 1,
            reviewRequired: true,
            promptModel: "text-model",
            promptChannelId: "ch-text",
        },
        createdAt: Date.now(),
        updatedAt: Date.now(),
    } as unknown as CreativeWorkflow;
}

function createContext(overrides: Partial<CreativeWorkflowActionContext> = {}): CreativeWorkflowActionContext {
    return {
        message: { error: vi.fn(), warning: vi.fn(), success: vi.fn() },
        modal: { confirm: vi.fn() },
        token: "user-1",
        effectiveConfig: { ...defaultConfig, model: "img-model", imageModel: "img-model", textModel: "text-model" },
        isAiConfigReady: () => true,
        openConfigDialog: vi.fn(),
        workflows: [],
        setWorkflows: vi.fn(),
        editingWorkflow: null,
        setEditingWorkflow: vi.fn(),
        runningWorkflow: createWorkflow("single_image"),
        setRunningWorkflow: vi.fn(),
        inputValues: {},
        setInputValues: vi.fn(),
        workflowReferences: [],
        setWorkflowReferences: vi.fn(),
        workflowReferenceInputRef: { current: null },
        workflowAssetPickerOpen: false,
        setWorkflowAssetPickerOpen: vi.fn(),
        runResults: [],
        setRunResults: vi.fn(),
        workflowTasks: [],
        setWorkflowTasks: vi.fn(),
        seriesDrafts: [],
        setSeriesDrafts: vi.fn(),
        seriesDraftLoading: false,
        setSeriesDraftLoading: vi.fn(),
        seriesBatchAppend: "",
        setSeriesBatchAppend: vi.fn(),
        now: Date.now(),
        setNow: vi.fn(),
        query: "",
        setQuery: vi.fn(),
        workflowCategory: "",
        setWorkflowCategory: vi.fn(),
        catalogTab: "all" as CreativeWorkflowActionContext["catalogTab"],
        setCatalogTab: vi.fn(),
        catalogLoading: false,
        setCatalogLoading: vi.fn(),
        agentOpen: false,
        setAgentOpen: vi.fn(),
        agentPrompt: "",
        setAgentPrompt: vi.fn(),
        agentTextModel: "",
        setAgentTextModel: vi.fn(),
        agentTextChannelId: "",
        setAgentTextChannelId: vi.fn(),
        agentLoading: false,
        setAgentLoading: vi.fn(),
        agentDraft: null,
        setAgentDraft: vi.fn(),
        agentWarnings: [],
        setAgentWarnings: vi.fn(),
        agentReferences: [],
        setAgentReferences: vi.fn(),
        agentReferenceInputRef: { current: null },
        agentAssetPickerOpen: false,
        setAgentAssetPickerOpen: vi.fn(),
        workflowSyncEnabledRef: { current: false },
        seriesDraftsLoadedRef: { current: false },
        filteredWorkflows: [],
        workflowCategories: [],
        renderedPrompt: "商业摄影海报",
        runningTaskCount: 0,
        activeSeriesDrafts: [],
        agentModel: "",
        agentChannelId: "",
        agentModelInfo: { channelName: "", modelName: "" },
        catalogScope: "all" as CreativeWorkflowActionContext["catalogScope"],
        embedded: false,
        inspirationLayout: false,
        hideTaskList: false,
        searchQuery: undefined,
        defaultCatalog: "all" as CreativeWorkflowActionContext["defaultCatalog"],
        variableTypeOptions: [],
        workflowModeOptions: [],
        ...overrides,
    };
}

describe("useCreativeWorkflowRunActions 防连点双扣与卸载取消 (HIGH-34)", () => {
    beforeEach(() => {
        createCanvasImageTaskMock.mockReset();
        submitWorkflowTaskMock.mockReset();
        workflowMediaSourceMock.mockClear();
        imageToDataUrlMock.mockClear();
        requestImageQuestionMock.mockReset();
        saveWorkflowHistoryLogMock.mockClear();
        ensureWorkflowCategoryMock.mockClear();
    });

    it("同步双击 runWorkflow 只建单一次，待首次完成后才允许再次提交", async () => {
        let resolveTask!: (value: unknown) => void;
        createCanvasImageTaskMock.mockImplementation(
            () =>
                new Promise((resolve) => {
                    resolveTask = resolve;
                }),
        );

        const ctx = createContext();
        const { result } = renderHook(() => useCreativeWorkflowRunActions(ctx));

        let p1!: Promise<void>;
        let p2!: Promise<void>;
        act(() => {
            p1 = result.current.runWorkflow();
            p2 = result.current.runWorkflow();
        });
        await p2;
        expect(createCanvasImageTaskMock).toHaveBeenCalledTimes(1);

        resolveTask({ id: "srv-task-1", status: "queued" });
        await act(async () => {
            await p1;
        });

        // 首次完成后再次点击可正常建单。
        createCanvasImageTaskMock.mockResolvedValueOnce({ id: "srv-task-2", status: "queued" });
        await act(async () => {
            await result.current.runWorkflow();
        });
        expect(createCanvasImageTaskMock).toHaveBeenCalledTimes(2);
    });

    it("同步双击同一系列草稿或批量执行按钮不会重复建单扣费", async () => {
        let resolveFirst!: (value: unknown) => void;
        createCanvasImageTaskMock.mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveFirst = resolve;
                }),
        );

        const draft: SeriesPromptDraft = { id: "draft-1", title: "图 1", prompt: "第一张提示词", status: "draft" };
        const ctx = createContext({
            runningWorkflow: createWorkflow("multi_image_series"),
            seriesDrafts: [draft],
            activeSeriesDrafts: [draft],
        });
        const { result } = renderHook(() => useCreativeWorkflowRunActions(ctx));

        let p1!: Promise<void>;
        let p2!: Promise<void>;
        act(() => {
            p1 = result.current.runSeriesDraft(draft, 0);
            p2 = result.current.runSeriesDraft(draft, 0);
        });
        await p2;
        expect(createCanvasImageTaskMock).toHaveBeenCalledTimes(1);

        resolveFirst({ id: "srv-draft-1", status: "queued" });
        await act(async () => {
            await p1;
        });
    });

    it("组件卸载时通过 AbortController 取消在途请求并中止后续批量建单", async () => {
        const signals: AbortSignal[] = [];
        let resolveFirst!: (value: unknown) => void;
        createCanvasImageTaskMock.mockImplementation((_cfg, _prompt, _refs, options: { signal?: AbortSignal }) => {
            if (options?.signal) signals.push(options.signal);
            return new Promise((resolve) => {
                resolveFirst = resolve;
            });
        });

        const drafts: SeriesPromptDraft[] = [
            { id: "d1", title: "图 1", prompt: "p1", status: "draft" },
            { id: "d2", title: "图 2", prompt: "p2", status: "draft" },
        ];
        const ctx = createContext({
            runningWorkflow: createWorkflow("multi_image_series"),
            seriesDrafts: drafts,
            activeSeriesDrafts: drafts,
        });
        const { result, unmount } = renderHook(() => useCreativeWorkflowRunActions(ctx));

        let batchPromise!: Promise<void>;
        act(() => {
            batchPromise = result.current.runAllSeriesDrafts();
        });
        await vi.waitFor(() => {
            expect(createCanvasImageTaskMock).toHaveBeenCalledTimes(1);
        });
        expect(signals[0]?.aborted).toBe(false);

        // 组件卸载立即 abort 信号，阻止第二批继续建单。
        unmount();
        expect(signals[0]?.aborted).toBe(true);

        resolveFirst({ id: "srv-d1", status: "queued" });
        await batchPromise;
        expect(createCanvasImageTaskMock).toHaveBeenCalledTimes(1);
    });

    it("步骤绑定工作流协议模型（protocol=workflow）时改走 submitWorkflowTask 并透传参考图与 fieldValues", async () => {
        submitWorkflowTaskMock.mockResolvedValueOnce({
            id: "wf-image-99",
            status: "queued",
            progress: 0,
        });

        const workflow = createWorkflow("single_image");
        workflow.config.model = "lm-wf-portrait";
        workflow.config.imageModel = "lm-wf-portrait";
        workflow.config.imageChannelId = "logical";

        const ctx = createContext({
            runningWorkflow: workflow,
            workflowReferences: [
                { id: "ref-1", name: "ref.png", type: "image/png", dataUrl: "data:image/png;base64,REF1" },
            ],
            effectiveConfig: {
                ...defaultConfig,
                model: "lm-wf-portrait",
                imageModel: "lm-wf-portrait",
                imageChannelId: "logical",
                activeChannelId: "logical",
                models: ["lm-wf-portrait"],
                workflowFieldValues: { "field:3:steps": 28 },
                publicChannels: [
                    {
                        id: "logical",
                        name: "前台模型",
                        enabled: true,
                        models: ["lm-wf-portrait"],
                        modelCosts: [
                            {
                                model: "lm-wf-portrait",
                                capability: "image",
                                protocol: "workflow",
                                logicalModelId: "lm-wf-portrait",
                                capabilityConfig: {
                                    workflow: {
                                        kind: "workflow",
                                        fields: [
                                            { nodeId: "3", fieldName: "steps", fieldType: "INT", fieldValue: 20, enabled: true },
                                        ],
                                    },
                                },
                            },
                        ],
                    },
                ],
            },
        });

        const { result } = renderHook(() => useCreativeWorkflowRunActions(ctx));
        await act(async () => {
            await result.current.runWorkflow();
        });

        expect(createCanvasImageTaskMock).not.toHaveBeenCalled();
        expect(submitWorkflowTaskMock).toHaveBeenCalledTimes(1);
        expect(submitWorkflowTaskMock).toHaveBeenCalledWith(
            expect.objectContaining({
                channelId: "logical",
                modelKey: "lm-wf-portrait",
                expectedCapability: "image",
                prompt: "商业摄影海报",
                fieldValues: { "field:3:steps": 28 },
                referenceImages: ["https://cdn.example.com/data%3Aimage%2Fpng%3Bbase64%2CREF1"],
            }),
            expect.any(AbortSignal),
        );
    });
});
