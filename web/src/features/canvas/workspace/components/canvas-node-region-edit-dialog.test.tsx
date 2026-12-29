import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from "vitest";

import { createGenerationRuntime } from "@/shared/generation-runtime";
import { getClientRuntime, installClientRuntime, resetClientRuntimeForTests } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasNodeData, type CanvasProject } from "@/shared/types/canvas";
import { buildImageToolsConfig, PLAIN_IMAGE_MODEL } from "../../media/domain/image-tools-test-fixture";
import { clearAllCanvasTransientState, getCanvasNodeTaskProgress } from "../[id]/hooks/use-canvas-generation-store";
import type { CanvasSession } from "../[id]/hooks/use-canvas-editor";
import { useCanvasImageRegionEdit } from "../[id]/hooks/use-canvas-image-region-edit";
import type { CanvasPageState } from "../[id]/hooks/use-canvas-page-state";
import { CanvasNodeRegionEditDialog, type RegionEditCanvasRenderers } from "./canvas-node-region-edit-dialog";
import { placeCaretAtEnd, serializePromptEditor } from "../shared/canvas-prompt-chip-parts";

const mockUploadImage = vi.hoisted(() => vi.fn());
const mockDeleteStoredImages = vi.hoisted(() => vi.fn());

vi.mock("@/shared/media/image-storage", async () => {
    const actual = await vi.importActual<typeof import("@/shared/media/image-storage")>("@/shared/media/image-storage");
    return {
        ...actual,
        uploadImage: (...args: unknown[]) => mockUploadImage(...args),
        deleteStoredImages: (...args: unknown[]) => mockDeleteStoredImages(...args),
    };
});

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
            data-testid="region-model-picker"
            onClick={() => onChange?.(PLAIN_IMAGE_MODEL, "ch")}
        >
            {value || "none"}
        </button>
    ),
}));

vi.mock("./canvas-image-settings-popover", () => ({
    CanvasImageSettingsPopover: ({
        config,
        onConfigChange,
    }: {
        config: { count?: string; size?: string };
        onConfigChange: (key: "count" | "size", value: string) => void;
    }) => (
        <button
            type="button"
            data-testid="region-settings-popover"
            onClick={() => onConfigChange("count", "2")}
        >
            {`${config.size || "1:1"}·${config.count || "1"}张`}
        </button>
    ),
}));

const SOURCE_NODE: CanvasNodeData = {
    id: "source-img",
    type: CanvasNodeType.Image,
    title: "测试原图",
    position: { x: 100, y: 80 },
    width: 400,
    height: 300,
    metadata: {
        content: "https://cdn.example/source.png",
        storageKey: "resource:source-img",
        naturalWidth: 1000,
        naturalHeight: 800,
    },
};

function createFakeImage(width = 1000, height = 800) {
    const img = document.createElement("img");
    Object.defineProperty(img, "naturalWidth", { value: width, configurable: true });
    Object.defineProperty(img, "naturalHeight", { value: height, configurable: true });
    return img;
}

function createMockRenderers() {
    const dispose = vi.fn();
    const image = createFakeImage(1000, 800);
    const loadSourceImage = vi.fn(async () => ({
        image,
        size: { width: 1000, height: 800 },
        url: "blob:region-source",
        dispose,
    }));
    const renderAnnotatedImage = vi.fn(() => "data:image/jpeg;base64,annotated");
    const exportMask = vi.fn(() => "data:image/png;base64,mask");
    const renderThumbnail = vi.fn((_img, region) => `data:image/jpeg;base64,thumb-${region.index}-${region.x}`);
    const renderers: RegionEditCanvasRenderers = {
        loadSourceImage,
        renderAnnotatedImage,
        exportMask,
        renderThumbnail,
    };
    return { renderers, loadSourceImage, renderAnnotatedImage, exportMask, renderThumbnail, dispose };
}

function configWithCapabilities(overrides: { maxImages?: number; maskSupported?: boolean; maxOutputs?: number } = {}) {
    const base = buildImageToolsConfig({
        model: PLAIN_IMAGE_MODEL,
        imageModel: PLAIN_IMAGE_MODEL,
    });
    const modelCosts = base.publicChannels[0].modelCosts!.map((item) => {
        if (item.model !== PLAIN_IMAGE_MODEL) return item;
        const cap = item.capabilityConfig as { image: { references: Record<string, unknown>; maxOutputs?: number } };
        return {
            ...item,
            capabilityConfig: {
                ...item.capabilityConfig,
                image: {
                    ...cap.image,
                    maxOutputs: overrides.maxOutputs ?? 4,
                    references: {
                        ...cap.image.references,
                        maxImages: overrides.maxImages ?? 4,
                        maskSupported: overrides.maskSupported ?? true,
                    },
                },
            },
        };
    });
    return buildImageToolsConfig({
        model: PLAIN_IMAGE_MODEL,
        imageModel: PLAIN_IMAGE_MODEL,
        publicChannels: [{ ...base.publicChannels[0], modelCosts }],
    });
}

let rectSpy: ReturnType<typeof vi.spyOn>;

beforeAll(() => {
    Object.assign(HTMLElement.prototype, {
        setPointerCapture: vi.fn(),
        releasePointerCapture: vi.fn(),
        hasPointerCapture: vi.fn(() => false),
    });
});

beforeEach(() => {
    let uploadSeq = 0;
    mockUploadImage.mockReset().mockImplementation(async (input: unknown) => {
        uploadSeq += 1;
        const mimeType = input instanceof File && input.type ? input.type : "image/png";
        return {
            url: `https://cdn.example/region-upload-${uploadSeq}.png`,
            storageKey: `resource:region-upload-${uploadSeq}`,
            width: 1000,
            height: 800,
            bytes: 1024,
            mimeType,
        };
    });
    mockDeleteStoredImages.mockReset();
    rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
        x: 0,
        y: 0,
        top: 0,
        left: 0,
        right: 500,
        bottom: 400,
        width: 500,
        height: 400,
        toJSON: () => ({}),
    } as DOMRect);
});

afterEach(() => {
    rectSpy.mockRestore();
    clearAllCanvasTransientState();
    resetClientRuntimeForTests();
});

function setChipEditorValue(editor: HTMLElement, nextText: string) {
    editor.focus();
    editor.textContent = nextText;
    placeCaretAtEnd(editor);
    fireEvent.input(editor);
}

describe("CanvasNodeRegionEditDialog", () => {
    test("支持拖拽建框、芯片内联裁剪缩略图、@区域N 提示词同步、删框与撤销重做，卸载释放 blobURL", async () => {
        const mocks = createMockRenderers();
        const onConfirm = vi.fn();
        const onClose = vi.fn();

        const { unmount } = render(
            <CanvasNodeRegionEditDialog
                open
                node={SOURCE_NODE}
                config={configWithCapabilities()}
                renderers={mocks.renderers}
                onClose={onClose}
                onMissingConfig={vi.fn()}
                onConfirm={onConfirm}
            />,
        );

        const surface = await screen.findByRole("application", { name: /拖拽框选/ });
        expect(mocks.loadSourceImage).toHaveBeenCalledWith(
            "https://cdn.example/source.png",
            "resource:source-img",
            expect.any(AbortSignal),
        );

        // 拖拽建框 1（clientX: 50..150 -> x: 100..300; clientY: 40..120 -> y: 80..240）
        fireEvent.pointerDown(surface, { button: 0, clientX: 50, clientY: 40, pointerId: 1 });
        fireEvent.pointerMove(surface, { button: 0, clientX: 150, clientY: 120, pointerId: 1 });
        expect(mocks.renderThumbnail).not.toHaveBeenCalled();
        fireEvent.pointerUp(surface, { button: 0, clientX: 150, clientY: 120, pointerId: 1 });

        expect(screen.getByText("区域1")).toBeInTheDocument();
        expect(mocks.renderThumbnail).toHaveBeenCalledTimes(1);
        const editor = screen.getByRole("textbox", { name: "区域修改提示词" });
        expect(serializePromptEditor(editor)).toBe("@区域1 ");
        const region1Chip = editor.querySelector<HTMLElement>('[data-ref-label="@区域1"]');
        expect(region1Chip).toBeTruthy();
        expect(region1Chip?.querySelector<HTMLImageElement>("img[data-canvas-ref-thumb='true']")?.getAttribute("src")).toBe(
            "data:image/jpeg;base64,thumb-1-100",
        );

        // 拖拽建框 2
        fireEvent.pointerDown(surface, { button: 0, clientX: 250, clientY: 160, pointerId: 2 });
        fireEvent.pointerMove(surface, { button: 0, clientX: 350, clientY: 260, pointerId: 2 });
        fireEvent.pointerUp(surface, { button: 0, clientX: 350, clientY: 260, pointerId: 2 });
        expect(serializePromptEditor(editor)).toBe("@区域1 \n@区域2 ");
        expect(mocks.renderThumbnail).toHaveBeenCalledTimes(2);
        const region2Chip = editor.querySelector<HTMLElement>('[data-ref-label="@区域2"]');
        expect(region2Chip?.querySelector<HTMLImageElement>("img[data-canvas-ref-thumb='true']")?.getAttribute("src")).toBe(
            "data:image/jpeg;base64,thumb-2-500",
        );

        // 拖拽移动与四角（se）缩放框 2
        const box2 = surface.querySelector('[data-region-index="2"]') as HTMLDivElement;
        expect(box2).toBeTruthy();
        fireEvent.pointerDown(box2, { button: 0, clientX: 300, clientY: 200, pointerId: 3 });
        fireEvent.pointerMove(surface, { button: 0, clientX: 320, clientY: 220, pointerId: 3 });
        fireEvent.pointerUp(surface, { button: 0, clientX: 320, clientY: 220, pointerId: 3 });
        const seHandle = box2.querySelector('[data-corner="se"]') as HTMLSpanElement;
        expect(seHandle).toBeTruthy();
        fireEvent.pointerDown(seHandle, { button: 0, clientX: 370, clientY: 280, pointerId: 4 });
        fireEvent.pointerMove(surface, { button: 0, clientX: 400, clientY: 310, pointerId: 4 });
        fireEvent.pointerUp(surface, { button: 0, clientX: 400, clientY: 310, pointerId: 4 });
        expect(box2.style.width).not.toBe("20%");

        // 普通 Enter 插入换行而不提交（sendOnEnter={false}）
        editor.focus();
        placeCaretAtEnd(editor);
        fireEvent.keyDown(editor, { key: "Enter" });
        expect(onConfirm).not.toHaveBeenCalled();
        expect(serializePromptEditor(editor)).toBe("@区域1 \n@区域2 \n");

        // 输入无效引用 @区域9，点击生成拦截提示
        setChipEditorValue(editor, "@区域1 换船\n@区域9 不存在");
        fireEvent.click(screen.getByRole("button", { name: /生\s*成/ }));
        expect(await screen.findByRole("alert")).toHaveTextContent("提示词引用了不存在的 @区域9");
        expect(onConfirm).not.toHaveBeenCalled();

        // 删除区域 1，提示词自动移除 @区域1 行且区域 2 编号不重排
        setChipEditorValue(editor, "@区域1 换成蓝天\n@区域2 换成木门");
        fireEvent.click(screen.getByRole("button", { name: "删除区域1" }));
        expect(screen.queryByText("区域1")).not.toBeInTheDocument();
        expect(screen.getByText("区域2")).toBeInTheDocument();
        expect(serializePromptEditor(editor)).toBe("@区域2 换成木门");
        expect(editor.querySelector('[data-ref-label="@区域1"]')).toBeNull();
        expect(editor.querySelector('[data-ref-label="@区域2"]')).toBeTruthy();

        // 撤销恢复区域 1，重做再次移除
        fireEvent.click(screen.getByRole("button", { name: /撤销/ }));
        expect(screen.getByText("区域1")).toBeInTheDocument();
        expect(serializePromptEditor(editor)).toContain("@区域1");
        expect(editor.querySelector('[data-ref-label="@区域1"]')).toBeTruthy();
        fireEvent.click(screen.getByRole("button", { name: /重做/ }));
        expect(screen.queryByText("区域1")).not.toBeInTheDocument();

        // Mod+Enter 提交合法请求
        fireEvent.keyDown(editor, { key: "Enter", metaKey: true });
        await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1));
        expect(mocks.renderAnnotatedImage).toHaveBeenCalledTimes(1);
        expect(mocks.exportMask).toHaveBeenCalledTimes(1);
        expect(onConfirm).toHaveBeenCalledWith(
            expect.objectContaining({
                prompt: "@区域2 换成木门",
                annotatedDataUrl: "data:image/jpeg;base64,annotated",
                maskDataUrl: "data:image/png;base64,mask",
                size: { width: 1000, height: 800 },
                regions: [expect.objectContaining({ index: 2 })],
            }),
        );

        unmount();
        expect(mocks.dispose).toHaveBeenCalledTimes(1);
    });

    test("Escape 优先取消选中框，无选中框时再关闭弹窗；支持 @ 插入已选区域缩略图芯片", async () => {
        const mocks = createMockRenderers();
        const onClose = vi.fn();

        render(
            <CanvasNodeRegionEditDialog
                open
                node={SOURCE_NODE}
                config={configWithCapabilities()}
                renderers={mocks.renderers}
                onClose={onClose}
                onMissingConfig={vi.fn()}
                onConfirm={vi.fn()}
            />,
        );

        const surface = await screen.findByRole("application", { name: /拖拽框选/ });
        fireEvent.pointerDown(surface, { button: 0, clientX: 50, clientY: 50, pointerId: 1 });
        fireEvent.pointerMove(surface, { button: 0, clientX: 150, clientY: 150, pointerId: 1 });
        fireEvent.pointerUp(surface, { button: 0, clientX: 150, clientY: 150, pointerId: 1 });

        // 框 1 此时为选中态，按 Escape 先取消选中，不关闭弹窗
        fireEvent.keyDown(window, { key: "Escape" });
        expect(onClose).not.toHaveBeenCalled();

        // 测试 @ 菜单标题「插入已选区域」与按回车插入带缩略图的 @区域1 芯片
        const editor = screen.getByRole("textbox", { name: "区域修改提示词" });
        setChipEditorValue(editor, "修改 @");
        expect(await screen.findByText("插入已选区域")).toBeInTheDocument();
        fireEvent.keyDown(editor, { key: "Enter" });
        expect(serializePromptEditor(editor)).toBe("修改 @区域1 ");
        const chip = editor.querySelector<HTMLElement>('[data-ref-label="@区域1"]');
        expect(chip?.querySelector<HTMLImageElement>("img[data-canvas-ref-thumb='true']")?.getAttribute("src")).toBe(
            "data:image/jpeg;base64,thumb-1-100",
        );

        // 无选中框且菜单关闭后，按 Escape 关闭弹窗
        fireEvent.keyDown(window, { key: "Escape" });
        expect(onClose).toHaveBeenCalledTimes(1);
    });

    test("所选图片模型不支持参考图编辑（maxReferenceImages < 1）时禁用生成并提示原因", async () => {
        const mocks = createMockRenderers();
        const onConfirm = vi.fn();

        render(
            <CanvasNodeRegionEditDialog
                open
                node={SOURCE_NODE}
                config={configWithCapabilities({ maxImages: 0, maskSupported: false })}
                renderers={mocks.renderers}
                onClose={vi.fn()}
                onMissingConfig={vi.fn()}
                onConfirm={onConfirm}
            />,
        );

        const surface = await screen.findByRole("application", { name: /拖拽框选/ });
        fireEvent.pointerDown(surface, { button: 0, clientX: 50, clientY: 50, pointerId: 1 });
        fireEvent.pointerMove(surface, { button: 0, clientX: 150, clientY: 150, pointerId: 1 });
        fireEvent.pointerUp(surface, { button: 0, clientX: 150, clientY: 150, pointerId: 1 });

        expect(screen.getByRole("alert")).toHaveTextContent("所选模型不支持参考图编辑");
        expect(screen.getByRole("button", { name: /生\s*成/ })).toBeDisabled();
        expect(onConfirm).not.toHaveBeenCalled();
    });
});

describe("useCanvasImageRegionEdit", () => {
    function setupRegionHook(config = configWithCapabilities()) {
        const createCanvasImageTask = vi.fn(
            async (
                _config: unknown,
                _prompt: string,
                _refs: Array<{ id?: string; name?: string; dataUrl?: string; storageKey?: string }>,
                _options: { sourceId?: string; mask?: { name?: string; dataUrl?: string } },
            ) => ({
                id: "server-region-1",
                status: "processing",
                progress: 35,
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
        const setConnections = vi.fn((update: unknown) => {
            const next = typeof update === "function" ? (update as (items: CanvasProject["connections"]) => CanvasProject["connections"])(state.connections) : (update as CanvasProject["connections"]);
            state.connections = next;
            connectionsRef.current = next;
        });
        const message = { info: vi.fn(), error: vi.fn(), success: vi.fn(), warning: vi.fn(), loading: vi.fn(() => vi.fn()) };
        const appendDerived = vi.fn((source: CanvasNodeData, children: CanvasNodeData[], edges?: Array<{ fromId: string; toId: string }>) => {
            state.nodes = [...state.nodes, ...children];
            nodesRef.current = state.nodes;
            const addedEdges = (edges ?? children.map((child) => ({ fromId: source.id, toId: child.id }))).map((edge, index) => ({
                id: `edge-${index}`,
                fromNodeId: edge.fromId,
                toNodeId: edge.toId,
            }));
            state.connections = [...state.connections, ...addedEdges];
            connectionsRef.current = state.connections;
            return true;
        });

        const page = {
            projectId: "project-region",
            effectiveConfig: config,
            isAiConfigReady: () => true,
            openConfigDialog: vi.fn(),
            message,
            setRegionEditNodeId: vi.fn(),
            nodesRef,
            setNodes,
            connectionsRef,
            setConnections,
            readCurrentProject: () => ({ id: "project-region", nodes: state.nodes, connections: state.connections }) as unknown as CanvasProject,
            generationRuntime: createGenerationRuntime(),
            setSelectedNodeIds: vi.fn(),
            setSelectedConnectionId: vi.fn(),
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
        const hook = renderHook(() => useCanvasImageRegionEdit(page as unknown as CanvasPageState, session, nodeTasks as never));
        return { hook, page, state, message, appendDerived, createCanvasImageTask };
    }

    test("支持双图+蒙版提交、count > 1 批量根节点展开与透传 projectId 瞬态进度", async () => {
        const ctx = setupRegionHook(configWithCapabilities({ maxImages: 4, maskSupported: true, maxOutputs: 4 }));

        // 非图片与锁定节点被 open 拦截
        act(() => ctx.hook.result.current.open({ ...SOURCE_NODE, type: CanvasNodeType.Text }));
        expect(ctx.message.warning).toHaveBeenCalledWith(expect.stringContaining("只有图片节点"));
        act(() => ctx.hook.result.current.open({ ...SOURCE_NODE, metadata: { ...SOURCE_NODE.metadata, locked: true } }));
        expect(ctx.message.warning).toHaveBeenCalledWith(expect.stringContaining("锁定"));

        await act(async () => {
            await ctx.hook.result.current.confirm(SOURCE_NODE, {
                prompt: "@区域1 替换为灯塔",
                regions: [{ index: 1, x: 100, y: 100, width: 200, height: 200 }],
                size: { width: 1000, height: 800 },
                annotatedDataUrl: "data:image/jpeg;base64,annotated",
                maskDataUrl: "data:image/png;base64,mask",
                generationConfig: { count: "2", size: "1:1" },
            });
        });

        // count=2：生成 1 个 batchRoot + 2 个子节点
        expect(ctx.appendDerived).toHaveBeenCalledTimes(1);
        const [, derivedChildren, derivedEdges] = ctx.appendDerived.mock.calls[0];
        expect(derivedChildren).toHaveLength(3);
        expect(derivedChildren[0].metadata?.isBatchRoot).toBe(true);
        expect(derivedChildren[0].position.x).toBe(SOURCE_NODE.position.x + SOURCE_NODE.width + 96);
        expect(derivedEdges).toHaveLength(3);

        // 每次提交都携带 [sourceRef, annotatedRef] + mask + sourceId=projectId
        expect(ctx.createCanvasImageTask).toHaveBeenCalledTimes(2);
        const [, compiledPrompt, refs, options] = ctx.createCanvasImageTask.mock.calls[0];
        expect(compiledPrompt).toContain("第一张参考图是原图；第二张参考图是在原图上画了蓝色编号矩形框的标注图");
        expect(compiledPrompt).toContain("蒙版透明部分与全部框选区域一致");
        expect(compiledPrompt).toContain("【区域1】 替换为灯塔");
        expect(refs).toHaveLength(2);
        expect(refs[1]).toMatchObject({ name: "region-annotated.jpg", dataUrl: "data:image/jpeg;base64,annotated" });
        expect(options).toMatchObject({
            sourceId: "project-region",
            mask: expect.objectContaining({ name: "mask.png", dataUrl: "data:image/png;base64,mask" }),
        });

        // 瞬态进度正确写入（含镜像主卡）
        const firstChildId = derivedChildren[1].id;
        expect(getCanvasNodeTaskProgress("project-region", firstChildId)).toBe(35);
        expect(getCanvasNodeTaskProgress("project-region", derivedChildren[0].id)).toBe(35);
    });
});
