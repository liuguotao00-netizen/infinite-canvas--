// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import {
    ANNOTATION_EDIT_DEFAULT_PROMPT,
    ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT,
} from "@/shared/components/workbench/image-annotation-dialog";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { installClientRuntime, resetClientRuntimeForTests } from "@/shared/runtime-bridge";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { ReferenceImage } from "@/shared/types/image";
import type { GeneratedImage, GenerationLog, GenerationLogConfig, GenerationResult } from "@/features/workbench/services/generation-history/image-workbench-types";
import { useImageGenerationActions, type AnnotationEditTarget } from "./use-image-generation-actions";

const mockUploadImage = vi.fn();
const mockImageToDataUrl = vi.fn();
const mockNavigate = vi.fn();
const mockSubmitWorkflowTask = vi.fn();

vi.mock("react-router", async () => {
    const actual = await vi.importActual<typeof import("react-router")>("react-router");
    return { ...actual, useNavigate: () => mockNavigate };
});

vi.mock("@/shared/auth/auth-gate", async () => {
    const actual = await vi.importActual<typeof import("@/shared/auth/auth-gate")>("@/shared/auth/auth-gate");
    return { ...actual, usesAccountProxy: () => true };
});

vi.mock("@/shared/media/image-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/image-storage")>("@/shared/media/image-storage");
    return {
        ...actual,
        uploadImage: (...args: unknown[]) => mockUploadImage(...args),
        imageToDataUrl: (...args: unknown[]) => mockImageToDataUrl(...args),
    };
});

vi.mock("@/shared/api/workflow-generation", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/workflow-generation")>("@/shared/api/workflow-generation");
    return {
        ...actual,
        submitWorkflowTask: (...args: unknown[]) => mockSubmitWorkflowTask(...args),
    };
});

function buildWorkbenchConfig(maxImages: number, protocol = "demo-image"): AiConfig {
    return {
        ...defaultConfig,
        model: "img-model",
        imageModel: "img-model",
        imageChannelId: "ch-1",
        activeChannelId: "ch-1",
        imageModels: ["img-model"],
        size: "1024x1024",
        quality: "auto",
        imageResolution: "2k",
        imageParameters: { style: "cinematic" },
        count: "1",
        publicChannels: [
            {
                id: "ch-1",
                name: "测试渠道",
                enabled: true,
                models: ["img-model"],
                modelCosts: [
                    {
                        model: "img-model",
                        capability: "image",
                        protocol,
                        capabilityConfig: {
                            version: 1,
                            image: {
                                size: { parameter: "size", values: ["1024x1024", "512x512"], default: "1024x1024", allowCustom: false },
                                quality: { supported: true, values: ["standard", "high"], default: "standard" },
                                resolution: { supported: true, values: ["1k", "2k"], default: "2k" },
                                transparentBackground: { supported: false },
                                maxOutputs: 4,
                                references: { maxImages, maskSupported: false },
                            },
                        },
                    },
                ],
            },
        ],
    } as AiConfig;
}

const TARGET_IMAGE: GeneratedImage = {
    id: "gen-img-1",
    dataUrl: "https://cdn.example/gen-1.png",
    storageKey: "resource:gen-img-1",
    mimeType: "image/png",
    durationMs: 0,
    width: 1024,
    height: 1024,
    bytes: 1024,
};

const previousUser = useUserStore.getState().user;

beforeEach(() => {
    mockUploadImage.mockReset();
    mockImageToDataUrl.mockReset();
    mockNavigate.mockReset();
    mockSubmitWorkflowTask.mockReset();
});

afterEach(() => {
    useUserStore.setState({ user: previousUser });
    resetClientRuntimeForTests();
});

describe("图片工作台接入共享 ImageAnnotationDialog 与周边交互修复", () => {
    function setupWorkbenchActions(
        maxImages: number,
        overrides?: {
            prompt?: string;
            logs?: GenerationLog[];
            results?: GenerationResult[];
            protocol?: string;
            annotationEditTarget?: AnnotationEditTarget | null;
        },
    ) {
        const createCanvasImageTask = vi.fn(
            async (_config: AiConfig, _prompt: string, _refs: ReferenceImage[]) => ({
                id: "wb-task-1",
                status: "queued",
                progress: 0,
            }),
        );
        const insertOrReturnAsset = vi.fn(async () => ({ asset: { id: "asset-1" }, created: true }));
        installClientRuntime({
            session: {} as never,
            assets: { insertOrReturnAsset } as never,
            generation: { createCanvasImageTask } as never,
            canvas: {} as never,
        });
        const config = buildWorkbenchConfig(maxImages, overrides?.protocol);
        const message = { success: vi.fn(), error: vi.fn(), warning: vi.fn() };
        const updateConfig = vi.fn();
        const setAnnotationEditTarget = vi.fn();
        const saveLog = vi.fn(async (_log: GenerationLog) => undefined);
        const defaultTarget: AnnotationEditTarget = {
            image: TARGET_IMAGE,
            model: "img-model",
            channelId: "ch-1",
            quality: "high",
            size: "1024x1024",
            imageResolution: "2k",
            imageParameters: { style: "oil" },
            open: true,
        };
        const { result } = renderHook(() =>
            useImageGenerationActions({
                message,
                effectiveConfig: config,
                effectiveConfigRef: { current: config },
                config: { count: "1" },
                model: "img-model",
                prompt: overrides?.prompt ?? "",
                references: [],
                token: "u-1",
                generationCount: 1,
                isAiConfigReady: () => true,
                openConfigDialog: vi.fn(),
                updateConfig,
                activeResultCategoryId: null,
                annotationEditTarget: overrides && "annotationEditTarget" in overrides ? overrides.annotationEditTarget ?? null : defaultTarget,
                setPrompt: vi.fn(),
                setReferences: vi.fn(),
                logs: overrides?.logs ?? [],
                results: overrides?.results ?? [],
                setResults: vi.fn(),
                setNow: vi.fn(),
                setSelectedLogIds: vi.fn(),
                setPreviewLog: vi.fn(),
                setAnnotationEditTarget,
                saveLog,
            }),
        );
        return { result, message, updateConfig, setAnnotationEditTarget, createCanvasImageTask, insertOrReturnAsset };
    }

    test("≥2 图模型：保留原图 storageKey + 上传透明彩色标注层双图提交，应用切模型清洗参数", async () => {
        mockUploadImage.mockResolvedValueOnce({
            url: "https://cdn.example/wb-overlay.png",
            storageKey: "resource:wb-overlay-1",
            mimeType: "image/png",
            width: 1024,
            height: 1024,
            bytes: 1024,
        });
        const { result, createCanvasImageTask, setAnnotationEditTarget } = setupWorkbenchActions(4);

        await act(async () => {
            await result.current.submitAnnotationEdit({
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,OVERLAY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE",
                prompt: `${ANNOTATION_EDIT_DEFAULT_PROMPT}\n补充要求：把标记处改成金属质感`,
                model: "img-model",
                channelId: "ch-1",
                configPatch: { size: "512x512", quality: "standard" },
            });
        });

        expect(mockUploadImage).toHaveBeenCalledTimes(1);
        expect(mockUploadImage).toHaveBeenCalledWith("data:image/png;base64,OVERLAY");
        expect(setAnnotationEditTarget).toHaveBeenCalled();
        expect(createCanvasImageTask).toHaveBeenCalledTimes(1);
        const [reqConfig, reqPrompt, reqRefs] = createCanvasImageTask.mock.calls[0];
        expect(reqConfig.size).toBe("512x512");
        expect(reqConfig.quality).toBe("standard");
        expect(reqConfig.imageResolution).toBe("2k");
        expect(reqConfig.imageParameters).toEqual({ style: "oil" });
        expect(reqPrompt).toBe(`${ANNOTATION_EDIT_DEFAULT_PROMPT}\n补充要求：把标记处改成金属质感`);
        expect(reqRefs).toHaveLength(2);
        expect(reqRefs[0]).toMatchObject({ storageKey: "resource:gen-img-1" });
        expect(reqRefs[1]).toMatchObject({ name: "annotation.png", storageKey: "resource:wb-overlay-1" });
    });

    test("1 图模型：自动降级上传合成图单图提交", async () => {
        mockUploadImage.mockResolvedValueOnce({
            url: "https://cdn.example/wb-composite.png",
            storageKey: "resource:wb-composite-1",
            mimeType: "image/png",
            width: 1024,
            height: 1024,
            bytes: 2048,
        });
        const { result, createCanvasImageTask } = setupWorkbenchActions(1);

        await act(async () => {
            await result.current.submitAnnotationEdit({
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,OVERLAY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE",
                prompt: ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT,
                model: "img-model",
                channelId: "ch-1",
            });
        });

        expect(mockUploadImage).toHaveBeenCalledTimes(1);
        expect(mockUploadImage).toHaveBeenCalledWith("data:image/png;base64,COMPOSITE");
        expect(createCanvasImageTask).toHaveBeenCalledTimes(1);
        const [, reqPrompt, reqRefs] = createCanvasImageTask.mock.calls[0];
        expect(reqPrompt).toBe(ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT);
        expect(reqRefs).toHaveLength(1);
        expect(reqRefs[0]).toMatchObject({ name: "annotated-source.png", storageKey: "resource:wb-composite-1" });
    });

    test("openAnnotationEdit 与 previewGenerationLog 完整保留/恢复 imageResolution 与 imageParameters", async () => {
        const { result, setAnnotationEditTarget, updateConfig } = setupWorkbenchActions(4);
        const logConfig = {
            model: "img-model",
            imageModel: "img-model",
            activeChannelId: "ch-1",
            imageChannelId: "ch-1",
            quality: "high",
            size: "1024x1024",
            count: "2",
            imageResolution: "1k",
            imageParameters: { style: "watercolor", seed: "42" },
        } as GenerationLogConfig;
        const log: GenerationLog = {
            id: "log-1",
            createdAt: 1_700_000_000_000,
            title: "水彩风景",
            prompt: "水彩风景画",
            time: "2026/12/28 10:00:00",
            model: "img-model",
            config: logConfig,
            references: [],
            durationMs: 1000,
            successCount: 1,
            failCount: 0,
            imageCount: 1,
            size: "1024x1024",
            quality: "high",
            status: "成功",
            images: [TARGET_IMAGE],
            thumbnails: [TARGET_IMAGE.dataUrl],
            errors: [],
            categoryIds: [],
        };

        act(() => {
            result.current.openAnnotationEdit(log, TARGET_IMAGE);
        });
        expect(setAnnotationEditTarget).toHaveBeenCalledWith(
            expect.objectContaining({
                image: TARGET_IMAGE,
                quality: "high",
                size: "1024x1024",
                imageResolution: "1k",
                imageParameters: { style: "watercolor", seed: "42" },
                open: true,
            }),
        );

        await act(async () => {
            await result.current.previewGenerationLog(log);
        });
        expect(updateConfig).toHaveBeenCalledWith("imageResolution", "1k");
        expect(updateConfig).toHaveBeenCalledWith("imageParameters", { style: "watercolor", seed: "42" });
    });

    test("saveResultToAssets 优先使用历史日志或结果自身的 prompt，不串用当前输入框草稿", async () => {
        const historyLog: GenerationLog = {
            id: "log-saved-1",
            createdAt: 1_700_000_000_000,
            title: "历史提示词",
            prompt: "雨夜东京霓虹街景",
            time: "2026/12/28 10:00:00",
            model: "img-model",
            config: {
                model: "img-model",
                imageModel: "img-model",
                activeChannelId: "ch-1",
                imageChannelId: "ch-1",
                quality: "high",
                size: "1024x1024",
                count: "1",
            },
            references: [],
            durationMs: 1200,
            successCount: 1,
            failCount: 0,
            imageCount: 1,
            size: "1024x1024",
            quality: "high",
            status: "成功",
            images: [TARGET_IMAGE],
            thumbnails: [TARGET_IMAGE.dataUrl],
            errors: [],
            categoryIds: [],
            task: { id: "task-img-99", status: "succeeded", progress: 100 },
        };
        const { result, insertOrReturnAsset } = setupWorkbenchActions(4, {
            prompt: "用户正在输入的新草稿（不应串入旧图素材）",
            logs: [historyLog],
        });

        await act(async () => {
            await result.current.saveResultToAssets(TARGET_IMAGE, 0);
        });

        expect(insertOrReturnAsset).toHaveBeenCalledWith(
            expect.objectContaining({
                task: expect.objectContaining({
                    id: "task-img-99",
                    prompt: "雨夜东京霓虹街景",
                }),
            }),
        );
    });

    test("生图工作台提交工作流任务时 surface 正确设为 workbench（对齐视频工作台）", async () => {
        useUserStore.setState({ user: { id: "u-1" } as never });
        mockSubmitWorkflowTask.mockResolvedValueOnce({ id: "wf-task-1", status: "queued", progress: 0 });
        const { result } = setupWorkbenchActions(4, {
            prompt: "赛博城市全景",
            protocol: "comfyui-workflow-image",
        });

        await act(async () => {
            await result.current.generate();
        });

        expect(mockSubmitWorkflowTask).toHaveBeenCalledTimes(1);
        expect(mockSubmitWorkflowTask).toHaveBeenCalledWith(
            expect.objectContaining({
                surface: "workbench",
                source: "image-workbench",
                expectedCapability: "image",
            }),
        );
    });
});
