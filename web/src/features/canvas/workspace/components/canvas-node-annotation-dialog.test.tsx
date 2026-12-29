import { StrictMode } from "react";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from "vitest";

import {
    ANNOTATION_EDIT_DEFAULT_PROMPT,
    ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT,
    ANNOTATION_PALETTE,
    resolveAnnotationEditPrompt,
} from "@/shared/components/workbench/image-annotation-dialog";
import { createGenerationRuntime } from "@/shared/generation-runtime";
import { getClientRuntime, installClientRuntime, resetClientRuntimeForTests } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { loadCanvasAnnotationSourceImage } from "../../media/adapters/image-region-edit";
import { buildImageToolsConfig, PLAIN_IMAGE_MODEL } from "../../media/domain/image-tools-test-fixture";
import { clearAllCanvasTransientState, getCanvasNodeTaskProgress } from "../[id]/hooks/use-canvas-generation-store";
import type { CanvasSession } from "../[id]/hooks/use-canvas-editor";
import { useCanvasImageAnnotation } from "../[id]/hooks/use-canvas-image-annotation";
import type { CanvasPageState } from "../[id]/hooks/use-canvas-page-state";
import { CanvasNodeAnnotationDialog } from "./canvas-node-annotation-dialog";

const mockUploadImage = vi.fn();
const mockDeleteStoredImages = vi.fn();
const mockResolveImageUrl = vi.fn();
const mockGetImageBlob = vi.fn();
const mockDownloadRemoteMedia = vi.fn();

vi.mock("@/shared/media/image-storage", () => ({
    uploadImage: (...args: unknown[]) => mockUploadImage(...args),
    deleteStoredImages: (...args: unknown[]) => mockDeleteStoredImages(...args),
    resolveImageUrl: (...args: unknown[]) => mockResolveImageUrl(...args),
    getImageBlob: (...args: unknown[]) => mockGetImageBlob(...args),
}));

vi.mock("@/shared/media/file-storage", () => ({
    downloadRemoteMedia: (...args: unknown[]) => mockDownloadRemoteMedia(...args),
}));

const ALT_IMAGE_MODEL = "alt-image-model";

vi.mock("@/shared/components/workbench/model-picker", () => ({
    ModelPicker: ({
        value,
        onChange,
    }: {
        value?: string;
        onChange?: (model: string, channelId?: string) => void;
    }) => (
        <button
            type="button"
            data-testid="annotation-model-picker"
            onClick={() => onChange?.(ALT_IMAGE_MODEL, "ch")}
        >
            {value || "none"}
        </button>
    ),
}));

const SOURCE_NODE: CanvasNodeData = {
    id: "anno-source",
    type: CanvasNodeType.Image,
    title: "示例图片",
    position: { x: 40, y: 60 },
    width: 320,
    height: 240,
    metadata: {
        content: "https://cdn.example/photo.png",
        storageKey: "resource:anno-source",
        naturalWidth: 800,
        naturalHeight: 600,
    },
};

function configWithMaxRefs(maxImages: number) {
    const base = buildImageToolsConfig({ model: PLAIN_IMAGE_MODEL, imageModel: PLAIN_IMAGE_MODEL });
    const modelCosts = base.publicChannels[0].modelCosts!.map((item) => {
        if (item.model !== PLAIN_IMAGE_MODEL) return item;
        const cap = item.capabilityConfig as { image: { references: Record<string, unknown> } };
        return {
            ...item,
            capabilityConfig: {
                ...item.capabilityConfig,
                image: {
                    ...cap.image,
                    references: { ...cap.image.references, maxImages },
                },
            },
        };
    });
    const altCost = {
        model: ALT_IMAGE_MODEL,
        capability: "image" as const,
        protocol: "demo-image",
        capabilityConfig: {
            version: 1,
            image: {
                size: { parameter: "size", values: ["1024x1024"], default: "1024x1024", allowCustom: false },
                quality: { supported: true, values: ["standard"], default: "standard" },
                resolution: { supported: false, values: [], default: "" },
                transparentBackground: { supported: false },
                maxOutputs: 1,
                references: { maxImages: 1, maskSupported: false },
            },
        },
    };
    return buildImageToolsConfig({
        model: PLAIN_IMAGE_MODEL,
        imageModel: PLAIN_IMAGE_MODEL,
        size: "2048x2048",
        quality: "high",
        publicChannels: [
            {
                ...base.publicChannels[0],
                models: [...(base.publicChannels[0].models || []), ALT_IMAGE_MODEL],
                modelCosts: [...modelCosts, altCost],
            },
        ],
    });
}

type FakeContextRecord = {
    canvas: HTMLCanvasElement;
    drawImageCalls: unknown[][];
    clearRectCalls: number;
    ops: string[];
    strokeColors: string[];
};

let contextRecords: FakeContextRecord[] = [];
let nextImageAlpha = 255;
let nextImageWidth = 800;
let nextImageHeight = 600;
let originalImage: typeof Image;
let originalCreateObjectURL: typeof URL.createObjectURL;
let originalRevokeObjectURL: typeof URL.revokeObjectURL;
let getContextSpy: ReturnType<typeof vi.spyOn>;
let toDataURLSpy: ReturnType<typeof vi.spyOn>;
let toBlobSpy: ReturnType<typeof vi.spyOn>;
let rectSpy: ReturnType<typeof vi.spyOn>;

beforeAll(() => {
    Object.assign(HTMLElement.prototype, {
        setPointerCapture: vi.fn(),
        releasePointerCapture: vi.fn(),
        hasPointerCapture: vi.fn(() => false),
    });
});

beforeEach(() => {
    contextRecords = [];
    nextImageAlpha = 255;
    nextImageWidth = 800;
    nextImageHeight = 600;
    mockUploadImage.mockReset();
    mockDeleteStoredImages.mockReset();
    mockResolveImageUrl.mockReset().mockImplementation(async (_key: string, fallback: string) => fallback);
    mockGetImageBlob.mockReset().mockResolvedValue(null);
    mockDownloadRemoteMedia.mockReset().mockResolvedValue(new Blob(["fake-image"], { type: "image/png" }));

    originalCreateObjectURL = URL.createObjectURL;
    originalRevokeObjectURL = URL.revokeObjectURL;
    URL.createObjectURL = vi.fn(() => "blob:same-origin-photo");
    URL.revokeObjectURL = vi.fn();

    originalImage = window.Image;
    class FakeImage {
        naturalWidth = nextImageWidth;
        naturalHeight = nextImageHeight;
        width = nextImageWidth;
        height = nextImageHeight;
        onload: (() => void) | null = null;
        onerror: (() => void) | null = null;
        private _src = "";
        get src() {
            return this._src;
        }
        set src(value: string) {
            this._src = value;
            if (value) {
                queueMicrotask(() => this.onload?.());
            }
        }
    }
    window.Image = FakeImage as unknown as typeof Image;

    getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(function (this: HTMLCanvasElement) {
        let rec = contextRecords.find((item) => item.canvas === this);
        if (!rec) {
            rec = { canvas: this, drawImageCalls: [], clearRectCalls: 0, ops: [], strokeColors: [] };
            contextRecords.push(rec);
        }
        const record = rec;
        let compositeOp = "source-over";
        let strokeColor = "";
        return {
            get globalCompositeOperation() {
                return compositeOp;
            },
            set globalCompositeOperation(value: string) {
                compositeOp = value;
                record.ops.push(value);
            },
            get strokeStyle() {
                return strokeColor;
            },
            set strokeStyle(value: string) {
                strokeColor = value;
                record.strokeColors.push(value);
            },
            fillStyle: "",
            lineWidth: 1,
            lineCap: "round",
            lineJoin: "round",
            save: vi.fn(),
            restore: vi.fn(),
            clearRect: vi.fn(() => {
                record.clearRectCalls += 1;
            }),
            getImageData: vi.fn(() => ({
                data: new Uint8ClampedArray([255, 0, 0, nextImageAlpha, 0, 0, 0, 0]),
            })),
            beginPath: vi.fn(),
            moveTo: vi.fn(),
            lineTo: vi.fn(),
            arc: vi.fn(),
            fill: vi.fn(),
            stroke: vi.fn(),
            drawImage: vi.fn((...args: unknown[]) => {
                record.drawImageCalls.push(args);
            }),
        } as unknown as CanvasRenderingContext2D;
    });

    toDataURLSpy = vi.spyOn(HTMLCanvasElement.prototype, "toDataURL").mockImplementation(function (this: HTMLCanvasElement) {
        const isOverlay = this.getAttribute("aria-label") === "涂鸦标注画布";
        return isOverlay ? "data:image/png;base64,OVERLAY_ONLY" : "data:image/png;base64,COMPOSITE_IMAGE";
    });

    toBlobSpy = vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((cb) => {
        cb(new Blob(["merged-png"], { type: "image/png" }));
    });

    rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
        x: 0,
        y: 0,
        top: 0,
        left: 0,
        right: 400,
        bottom: 300,
        width: 400,
        height: 300,
        toJSON: () => ({}),
    } as DOMRect);
});

afterEach(() => {
    window.Image = originalImage;
    URL.createObjectURL = originalCreateObjectURL;
    URL.revokeObjectURL = originalRevokeObjectURL;
    getContextSpy.mockRestore();
    toDataURLSpy.mockRestore();
    toBlobSpy.mockRestore();
    rectSpy.mockRestore();
    clearAllCanvasTransientState();
    resetClientRuntimeForTests();
});

describe("CanvasNodeAnnotationDialog", () => {
    test("annotation 模式：8 色画笔、橡皮、撤销重做并合成原图+涂鸦导出 PNG Blob，复用统一同源加载器", async () => {
        const onSaveAnnotated = vi.fn();
        const onSubmitAnnotationEdit = vi.fn();

        const { unmount } = render(
            <CanvasNodeAnnotationDialog
                open
                mode="annotation"
                node={SOURCE_NODE}
                config={configWithMaxRefs(4)}
                loadImageSource={loadCanvasAnnotationSourceImage}
                onClose={vi.fn()}
                onSaveAnnotated={onSaveAnnotated}
                onSubmitAnnotationEdit={onSubmitAnnotationEdit}
            />,
        );

        const canvas = await screen.findByLabelText("涂鸦标注画布");
        expect(mockDownloadRemoteMedia).toHaveBeenCalledWith("https://cdn.example/photo.png", expect.any(Object));
        expect(screen.getByText("标注")).toBeInTheDocument();

        for (const color of ANNOTATION_PALETTE) {
            expect(screen.getByRole("button", { name: `颜色 ${color}` })).toBeInTheDocument();
        }
        expect(screen.getByRole("button", { name: "颜色 #ef4444" })).toHaveAttribute("aria-pressed", "true");
        expect(screen.getByRole("button", { name: "颜色 #ffffff" }).style.boxShadow).toContain("inset");

        const saveBtn = screen.getByRole("button", { name: /保存为新节点/ });
        expect(saveBtn).toBeDisabled();

        fireEvent.click(screen.getByRole("button", { name: "橡皮" }));
        expect(screen.getByRole("button", { name: "橡皮" })).toHaveAttribute("aria-pressed", "true");
        fireEvent.click(screen.getByRole("button", { name: "颜色 #3b82f6" }));
        expect(screen.getByRole("button", { name: "画笔" })).toHaveAttribute("aria-pressed", "true");

        fireEvent.pointerDown(canvas, { button: 0, clientX: 20, clientY: 20, pointerId: 1 });
        fireEvent.pointerMove(canvas, { button: 0, clientX: 80, clientY: 60, pointerId: 1 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 80, clientY: 60, pointerId: 1 });
        expect(saveBtn).toBeEnabled();

        fireEvent.click(screen.getByRole("button", { name: "橡皮" }));
        fireEvent.pointerDown(canvas, { button: 0, clientX: 30, clientY: 30, pointerId: 2 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 30, clientY: 30, pointerId: 2 });

        const overlayRecord = contextRecords.find((item) => item.canvas === canvas)!;
        expect(overlayRecord.strokeColors).toContain("#3b82f6");
        expect(overlayRecord.ops).toContain("destination-out");

        fireEvent.click(screen.getByRole("button", { name: /撤销/ }));
        fireEvent.keyDown(window, { key: "z", metaKey: true });
        expect(saveBtn).toBeDisabled();
        fireEvent.keyDown(window, { key: "z", metaKey: true, shiftKey: true });
        expect(saveBtn).toBeEnabled();
        fireEvent.click(screen.getByRole("button", { name: "清空" }));
        expect(saveBtn).toBeDisabled();

        fireEvent.click(screen.getByRole("button", { name: "颜色 #ef4444" }));
        fireEvent.pointerDown(canvas, { button: 0, clientX: 25, clientY: 25, pointerId: 3 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 25, clientY: 25, pointerId: 3 });
        expect(saveBtn).toBeEnabled();
        fireEvent.click(saveBtn);
        await waitFor(() => expect(onSaveAnnotated).toHaveBeenCalledTimes(1));
        expect(onSubmitAnnotationEdit).not.toHaveBeenCalled();
        const [blob, width, height] = onSaveAnnotated.mock.calls[0];
        expect(blob).toBeInstanceOf(Blob);
        expect(blob.type).toBe("image/png");
        expect(width).toBe(800);
        expect(height).toBe(600);
        const compositeRecord = contextRecords.find((item) => item.canvas !== canvas && item.drawImageCalls.length === 2);
        expect(compositeRecord?.drawImageCalls).toHaveLength(2);
        expect(compositeRecord?.drawImageCalls[1][0]).toBe(canvas);

        unmount();
        expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:same-origin-photo");
    });

    test("annotationEdit 模式（≥2 图模型）：导出纯透明彩色标注层与合成图，切换模型自动调用 applyModelSelection 清洗旧参数", async () => {
        const onSubmitAnnotationEdit = vi.fn();

        render(
            <CanvasNodeAnnotationDialog
                open
                mode="annotationEdit"
                node={SOURCE_NODE}
                config={configWithMaxRefs(4)}
                loadImageSource={loadCanvasAnnotationSourceImage}
                onClose={vi.fn()}
                onSaveAnnotated={vi.fn()}
                onSubmitAnnotationEdit={onSubmitAnnotationEdit}
            />,
        );

        const canvas = await screen.findByLabelText("涂鸦标注画布");
        expect(screen.getByText("标注编辑")).toBeInTheDocument();
        expect(screen.queryByRole("status")).toBeNull();
        expect(screen.queryByRole("alert")).toBeNull();

        fireEvent.pointerDown(canvas, { button: 0, clientX: 50, clientY: 50, pointerId: 1 });
        fireEvent.pointerMove(canvas, { button: 0, clientX: 120, clientY: 100, pointerId: 1 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 120, clientY: 100, pointerId: 1 });

        const submitBtn = screen.getByRole("button", { name: /按标注生成/ });
        expect(submitBtn).toBeEnabled();

        fireEvent.click(submitBtn);
        await waitFor(() => expect(onSubmitAnnotationEdit).toHaveBeenCalledTimes(1));
        expect(onSubmitAnnotationEdit).toHaveBeenCalledWith(
            expect.objectContaining({
                annotatedDataUrl: "data:image/png;base64,OVERLAY_ONLY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE_IMAGE",
                prompt: ANNOTATION_EDIT_DEFAULT_PROMPT,
                model: PLAIN_IMAGE_MODEL,
                channelId: "ch",
            }),
        );
        expect(onSubmitAnnotationEdit.mock.calls[0][0].annotatedDataUrl).not.toBe("data:image/png;base64,COMPOSITE_IMAGE");

        fireEvent.change(screen.getByLabelText("补充说明"), { target: { value: "把红圈区域改成金黄色" } });
        fireEvent.click(submitBtn);
        await waitFor(() => expect(onSubmitAnnotationEdit).toHaveBeenCalledTimes(2));
        expect(onSubmitAnnotationEdit.mock.calls[1][0].prompt).toBe(
            `${ANNOTATION_EDIT_DEFAULT_PROMPT}\n补充要求：把红圈区域改成金黄色`,
        );

        // 切换到 1 图受限模型：清洗旧的 2048x2048/high 参数为 1024x1024/standard，并自动切换为单图提示词
        fireEvent.click(screen.getByTestId("annotation-model-picker"));
        expect(screen.getByRole("status")).toHaveTextContent("当前模型仅支持 1 张参考图，提交时将自动合并彩色涂鸦与原图发送");
        fireEvent.click(submitBtn);
        await waitFor(() => expect(onSubmitAnnotationEdit).toHaveBeenCalledTimes(3));
        expect(onSubmitAnnotationEdit.mock.calls[2][0]).toMatchObject({
            model: ALT_IMAGE_MODEL,
            channelId: "ch",
            prompt: `${ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT}\n补充要求：把红圈区域改成金黄色`,
            configPatch: expect.objectContaining({ size: "1024x1024", quality: "standard" }),
        });
    });

    test("annotationEdit 模式（1 图模型）：底部提示自动合并发送且按钮可用，导出 compositeDataUrl 与单图默认提示词", async () => {
        const onSubmitAnnotationEdit = vi.fn();

        render(
            <CanvasNodeAnnotationDialog
                open
                mode="annotationEdit"
                node={SOURCE_NODE}
                config={configWithMaxRefs(1)}
                loadImageSource={loadCanvasAnnotationSourceImage}
                onClose={vi.fn()}
                onSaveAnnotated={vi.fn()}
                onSubmitAnnotationEdit={onSubmitAnnotationEdit}
            />,
        );

        const canvas = await screen.findByLabelText("涂鸦标注画布");
        expect(screen.queryByRole("alert")).toBeNull();
        expect(screen.getByRole("status")).toHaveTextContent("当前模型仅支持 1 张参考图，提交时将自动合并彩色涂鸦与原图发送");

        fireEvent.pointerDown(canvas, { button: 0, clientX: 40, clientY: 40, pointerId: 1 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 40, clientY: 40, pointerId: 1 });

        const submitBtn = screen.getByRole("button", { name: /按标注生成/ });
        expect(submitBtn).toBeEnabled();

        fireEvent.click(submitBtn);
        await waitFor(() => expect(onSubmitAnnotationEdit).toHaveBeenCalledTimes(1));
        expect(onSubmitAnnotationEdit).toHaveBeenCalledWith(
            expect.objectContaining({
                annotatedDataUrl: "data:image/png;base64,OVERLAY_ONLY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE_IMAGE",
                prompt: ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT,
                model: PLAIN_IMAGE_MODEL,
                channelId: "ch",
            }),
        );
        const compositeRecord = contextRecords.find((item) => item.canvas !== canvas && item.drawImageCalls.length === 2);
        expect(compositeRecord?.drawImageCalls).toHaveLength(2);
        expect(compositeRecord?.drawImageCalls[1][0]).toBe(canvas);

        fireEvent.change(screen.getByLabelText("补充说明"), { target: { value: "改为赛博朋克风格" } });
        fireEvent.click(submitBtn);
        await waitFor(() => expect(onSubmitAnnotationEdit).toHaveBeenCalledTimes(2));
        expect(onSubmitAnnotationEdit.mock.calls[1][0].prompt).toBe(
            `${ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT}\n补充要求：改为赛博朋克风格`,
        );
    });

    test("annotationEdit 模式（0 图模型）：maxReferenceImages < 1 时禁用提交并提示不支持参考图编辑", async () => {
        const onSubmitAnnotationEdit = vi.fn();

        render(
            <CanvasNodeAnnotationDialog
                open
                mode="annotationEdit"
                node={SOURCE_NODE}
                config={configWithMaxRefs(0)}
                loadImageSource={loadCanvasAnnotationSourceImage}
                onClose={vi.fn()}
                onSaveAnnotated={vi.fn()}
                onSubmitAnnotationEdit={onSubmitAnnotationEdit}
            />,
        );

        const canvas = await screen.findByLabelText("涂鸦标注画布");
        fireEvent.pointerDown(canvas, { button: 0, clientX: 40, clientY: 40, pointerId: 1 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 40, clientY: 40, pointerId: 1 });

        expect(screen.getByRole("alert")).toHaveTextContent("当前模型不支持参考图编辑，请切换支持图生图/编辑的模型");
        expect(screen.getByRole("button", { name: /按标注生成/ })).toBeDisabled();
        expect(onSubmitAnnotationEdit).not.toHaveBeenCalled();
    });

    test("resolveAnnotationEditPrompt 幂等拼接单/双图默认提示词与补充要求", () => {
        expect(resolveAnnotationEditPrompt("", false)).toBe(ANNOTATION_EDIT_DEFAULT_PROMPT);
        expect(resolveAnnotationEditPrompt("", true)).toBe(ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT);
        expect(resolveAnnotationEditPrompt(ANNOTATION_EDIT_DEFAULT_PROMPT, true)).toBe(ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT);
        expect(resolveAnnotationEditPrompt("改为水墨风", false)).toBe(`${ANNOTATION_EDIT_DEFAULT_PROMPT}\n补充要求：改为水墨风`);
    });

    test("StrictMode 下撤销/重做单步准确不双推栈，且 pointermove 增量绘制不触发全量清屏重绘", async () => {
        render(
            <StrictMode>
                <CanvasNodeAnnotationDialog
                    open
                    mode="annotation"
                    node={SOURCE_NODE}
                    config={configWithMaxRefs(4)}
                    loadImageSource={loadCanvasAnnotationSourceImage}
                    onClose={vi.fn()}
                    onSaveAnnotated={vi.fn()}
                    onSubmitAnnotationEdit={vi.fn()}
                />
            </StrictMode>,
        );

        const canvas = await screen.findByLabelText("涂鸦标注画布");
        const undoBtn = screen.getByRole("button", { name: /撤销/ });
        const redoBtn = screen.getByRole("button", { name: /重做/ });

        // 连续绘制两笔，检查 pointermove 期间不重复 clearRect 全量重绘可见画布
        fireEvent.pointerDown(canvas, { button: 0, clientX: 10, clientY: 10, pointerId: 1 });
        const overlayRecord = contextRecords.find((item) => item.canvas === canvas)!;
        const clearCountBeforeMove = overlayRecord.clearRectCalls;
        fireEvent.pointerMove(canvas, { button: 0, clientX: 40, clientY: 40, pointerId: 1 });
        fireEvent.pointerMove(canvas, { button: 0, clientX: 70, clientY: 70, pointerId: 1 });
        expect(overlayRecord.clearRectCalls).toBe(clearCountBeforeMove);
        fireEvent.pointerUp(canvas, { button: 0, clientX: 70, clientY: 70, pointerId: 1 });

        fireEvent.pointerDown(canvas, { button: 0, clientX: 90, clientY: 90, pointerId: 2 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 90, clientY: 90, pointerId: 2 });

        expect(undoBtn).toBeEnabled();
        expect(redoBtn).toBeDisabled();

        // 撤销第 2 笔：第 1 笔仍在，撤销仍可用、重做恰有 1 步
        fireEvent.click(undoBtn);
        expect(undoBtn).toBeEnabled();
        expect(redoBtn).toBeEnabled();

        // 重做回第 2 笔后，重做栈必须立刻清空（如果 StrictMode 嵌套 setState 双推栈，这里会误保持 enabled）
        fireEvent.click(redoBtn);
        expect(redoBtn).toBeDisabled();
        expect(undoBtn).toBeEnabled();

        // 连续两次撤销回到空画布
        fireEvent.click(undoBtn);
        expect(undoBtn).toBeEnabled();
        fireEvent.click(undoBtn);
        expect(undoBtn).toBeDisabled();
        expect(redoBtn).toBeEnabled();
    });

    test("全擦除空画布提交时被真实像素校验拦截，4K 图动态放大笔刷上限", async () => {
        nextImageWidth = 3840;
        nextImageHeight = 2160;
        const onSaveAnnotated = vi.fn();

        render(
            <CanvasNodeAnnotationDialog
                open
                mode="annotation"
                node={SOURCE_NODE}
                config={configWithMaxRefs(4)}
                loadImageSource={loadCanvasAnnotationSourceImage}
                onClose={vi.fn()}
                onSaveAnnotated={onSaveAnnotated}
                onSubmitAnnotationEdit={vi.fn()}
            />,
        );

        const canvas = await screen.findByLabelText("涂鸦标注画布");
        // 4K 短边 2160 -> Math.round(2160 * 0.12) = 259
        const slider = screen.getByRole("slider");
        expect(slider).toHaveAttribute("aria-valuemax", "259");

        // 画一笔再模拟全部擦净（alpha 全部为 0）
        fireEvent.pointerDown(canvas, { button: 0, clientX: 20, clientY: 20, pointerId: 1 });
        fireEvent.pointerUp(canvas, { button: 0, clientX: 20, clientY: 20, pointerId: 1 });
        nextImageAlpha = 0;

        fireEvent.click(screen.getByRole("button", { name: /保存为新节点/ }));
        expect(await screen.findByRole("alert")).toHaveTextContent("当前标注已被全部擦除，请先绘制有效标注后再提交");
        expect(onSaveAnnotated).not.toHaveBeenCalled();
    });
});

describe("useCanvasImageAnnotation", () => {
    function setupAnnotationHook(config = configWithMaxRefs(4)) {
        const createCanvasImageTask = vi.fn(
            async (
                _config: unknown,
                _prompt: string,
                _refs: Array<{ id?: string; name?: string; type?: string; dataUrl?: string; storageKey?: string }>,
                _options: { sourceId?: string; mask?: unknown },
            ) => ({
                id: "server-anno-1",
                status: "processing",
                progress: 55,
                prompt: "",
            }),
        );
        try {
            getClientRuntime();
        } catch {
            installClientRuntime({
                session: {} as never,
                assets: {} as never,
                generation: { createCanvasImageTask } as never,
                canvas: {
                    canvasGenerationEffectKey: (taskId: string, nodeId: string) => `${taskId}:${nodeId}`,
                } as never,
            });
        }

        const state = {
            nodes: [SOURCE_NODE] as CanvasNodeData[],
            connections: [] as CanvasProject["connections"],
        };
        const nodesRef = { current: state.nodes };
        const connectionsRef = { current: state.connections };
        const setNodes = vi.fn((update: unknown) => {
            const next = typeof update === "function" ? (update as (items: CanvasNodeData[]) => CanvasNodeData[])(state.nodes) : (update as CanvasNodeData[]);
            state.nodes = next;
            nodesRef.current = next;
        });
        const setConnections = vi.fn();
        const message = { info: vi.fn(), error: vi.fn(), success: vi.fn(), warning: vi.fn(), loading: vi.fn(() => vi.fn()) };
        const appendDerived = vi.fn((_source: CanvasNodeData, children: CanvasNodeData[]) => {
            state.nodes = [...state.nodes, ...children];
            nodesRef.current = state.nodes;
            return true;
        });
        const setAnnotationDialog = vi.fn();
        const page = {
            projectId: "project-anno",
            effectiveConfig: config,
            isAiConfigReady: () => true,
            openConfigDialog: vi.fn(),
            message,
            nodesRef,
            setNodes,
            connectionsRef,
            setConnections,
            readCurrentProject: () => ({ id: "project-anno", nodes: state.nodes, connections: state.connections }) as unknown as CanvasProject,
            generationRuntime: createGenerationRuntime(),
            setSelectedNodeIds: vi.fn(),
            setSelectedConnectionId: vi.fn(),
            setAnnotationDialog,
        };
        const session = {
            signal: new AbortController().signal,
            editor: { appendDerived },
        } as unknown as CanvasSession;
        const nodeTasks = {
            submitNodeTask: vi.fn(
                async (_nodeId: string, _id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<unknown>) =>
                    request(new AbortController().signal, () => {}),
            ),
            isNodeTaskActive: vi.fn(() => true),
        };
        const hook = renderHook(() => useCanvasImageAnnotation(page as unknown as CanvasPageState, session, nodeTasks as never));
        return { hook, page, state, message, appendDerived, setAnnotationDialog, createCanvasImageTask };
    }

    test("saveAnnotatedNode 上传 PNG 并在原图右侧 x+width+96 创建新图片节点并选中", async () => {
        mockUploadImage.mockResolvedValueOnce({
            url: "https://cdn.example/annotated.png",
            storageKey: "resource:annotated-1",
            width: 800,
            height: 600,
            bytes: 12345,
            mimeType: "image/png",
        });
        const ctx = setupAnnotationHook();
        const blob = new Blob(["png"], { type: "image/png" });

        let createdId: string | null = null;
        await act(async () => {
            createdId = await ctx.hook.result.current.saveAnnotatedNode(SOURCE_NODE, blob, 800, 600);
        });

        expect(mockUploadImage).toHaveBeenCalledWith(expect.any(File));
        expect(ctx.appendDerived).toHaveBeenCalledTimes(1);
        const [source, children] = ctx.appendDerived.mock.calls[0];
        expect(source.id).toBe("anno-source");
        expect(children).toHaveLength(1);
        expect(children[0].position).toEqual({ x: SOURCE_NODE.position.x + SOURCE_NODE.width + 96, y: SOURCE_NODE.position.y });
        expect(children[0].metadata).toMatchObject({
            content: "https://cdn.example/annotated.png",
            storageKey: "resource:annotated-1",
            status: "success",
            naturalWidth: 800,
            naturalHeight: 600,
        });
        expect(createdId).toBe(children[0].id);
        expect(ctx.setAnnotationDialog).toHaveBeenCalledWith(null);
        expect(ctx.page.setSelectedNodeIds).toHaveBeenCalledWith(new Set([children[0].id]));
    });

    test("submitAnnotationEdit（≥2 图模型）：持久化上传透明标注层并写入双图 storageKey 到结果节点 metadata.references", async () => {
        mockUploadImage.mockResolvedValueOnce({
            url: "https://cdn.example/overlay.png",
            storageKey: "resource:anno-overlay-1",
            width: 800,
            height: 600,
            bytes: 2048,
            mimeType: "image/png",
        });
        const ctx = setupAnnotationHook(configWithMaxRefs(4));

        await act(async () => {
            await ctx.hook.result.current.submitAnnotationEdit(SOURCE_NODE, {
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,OVERLAY_ONLY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE_IMAGE",
                prompt: ANNOTATION_EDIT_DEFAULT_PROMPT,
                model: PLAIN_IMAGE_MODEL,
                channelId: "ch",
            });
        });

        expect(mockUploadImage).toHaveBeenCalledTimes(1);
        expect(ctx.appendDerived).toHaveBeenCalledTimes(1);
        const [, children] = ctx.appendDerived.mock.calls[0];
        expect(children[0].position.x).toBe(SOURCE_NODE.position.x + SOURCE_NODE.width + 96);
        expect(children[0].metadata?.references).toEqual(["resource:anno-source", "resource:anno-overlay-1"]);

        expect(ctx.createCanvasImageTask).toHaveBeenCalledTimes(1);
        const [, prompt, refs, options] = ctx.createCanvasImageTask.mock.calls[0];
        expect(prompt).toBe(ANNOTATION_EDIT_DEFAULT_PROMPT);
        expect(refs).toHaveLength(2);
        expect(refs[0]).toMatchObject({ id: "anno-source", storageKey: "resource:anno-source" });
        expect(refs[1]).toMatchObject({
            name: "annotation.png",
            type: "image/png",
            storageKey: "resource:anno-overlay-1",
        });
        expect(options).toMatchObject({ sourceId: "project-anno" });
        expect("mask" in options).toBe(false);
        expect(getCanvasNodeTaskProgress("project-anno", children[0].id)).toBe(55);
    });

    test("submitAnnotationEdit（1 图模型）：持久化上传单图合成 PNG 并写入 storageKey，绝不遗漏 references", async () => {
        mockUploadImage.mockResolvedValueOnce({
            url: "https://cdn.example/composite.png",
            storageKey: "resource:anno-composite-1",
            width: 800,
            height: 600,
            bytes: 4096,
            mimeType: "image/png",
        });
        const ctx = setupAnnotationHook(configWithMaxRefs(1));

        await act(async () => {
            await ctx.hook.result.current.submitAnnotationEdit(SOURCE_NODE, {
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,OVERLAY_ONLY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE_IMAGE",
                prompt: `${ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT}\n补充要求：把红圈处换成向日葵`,
                model: PLAIN_IMAGE_MODEL,
                channelId: "ch",
            });
        });

        expect(mockUploadImage).toHaveBeenCalledTimes(1);
        const [, children] = ctx.appendDerived.mock.calls[0];
        expect(children[0].metadata?.references).toEqual(["resource:anno-composite-1"]);

        expect(ctx.createCanvasImageTask).toHaveBeenCalledTimes(1);
        const [, prompt, refs, options] = ctx.createCanvasImageTask.mock.calls[0];
        expect(prompt).toBe(`${ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT}\n补充要求：把红圈处换成向日葵`);
        expect(refs).toHaveLength(1);
        expect(refs[0]).toMatchObject({
            id: "anno-source-annotated",
            name: "annotated-source.png",
            type: "image/png",
            storageKey: "resource:anno-composite-1",
        });
        expect(options).toMatchObject({ sourceId: "project-anno" });
        expect("mask" in options).toBe(false);
    });

    test("submitAnnotationEdit（0 图模型）：拒绝提交并提示不支持参考图编辑", async () => {
        const ctx = setupAnnotationHook(configWithMaxRefs(0));

        await act(async () => {
            await ctx.hook.result.current.submitAnnotationEdit(SOURCE_NODE, {
                sourceDataUrl: "data:image/png;base64,SRC",
                annotatedDataUrl: "data:image/png;base64,OVERLAY_ONLY",
                compositeDataUrl: "data:image/png;base64,COMPOSITE_IMAGE",
                prompt: ANNOTATION_EDIT_DEFAULT_PROMPT,
                model: PLAIN_IMAGE_MODEL,
                channelId: "ch",
            });
        });

        expect(mockUploadImage).not.toHaveBeenCalled();
        expect(ctx.createCanvasImageTask).not.toHaveBeenCalled();
        expect(ctx.appendDerived).not.toHaveBeenCalled();
        expect(ctx.message.error).toHaveBeenCalledWith("当前模型不支持参考图编辑，请切换支持图生图/编辑的模型");
    });
});
