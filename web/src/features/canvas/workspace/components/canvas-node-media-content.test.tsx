import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, test, vi } from "vitest";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const accessStateMock = vi.hoisted(() => ({
    missing: false,
    url: "",
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessState: (_storageKey: unknown, fallbackSrc = "") => ({
        url: accessStateMock.missing ? "" : accessStateMock.url || fallbackSrc,
        missing: accessStateMock.missing,
    }),
    useResourceAccessUrl: (_storageKey: unknown, fallbackSrc = "") => (accessStateMock.missing ? "" : accessStateMock.url || fallbackSrc),
}));

import { CanvasMediaRuntimeProvider, type CanvasMediaRuntime } from "./canvas-media-runtime";
import { AudioNodeContent, ImageNodeContent, VideoNodeContent } from "./canvas-node-media-content";

const IDLE_AUDIO_SNAPSHOT = { phase: "idle", currentTimeMs: 0, durationMs: 0 } as const;

function makeRuntime(): CanvasMediaRuntime {
    return {
        playback: {
            subscribe: () => () => undefined,
            getSnapshot: () => IDLE_AUDIO_SNAPSHOT,
            toggle: vi.fn(),
            seek: vi.fn(),
            stop: vi.fn(),
            registerExternal: () => () => undefined,
            claimExternal: vi.fn(),
        } as unknown as CanvasMediaRuntime["playback"],
        waveform: {
            load: vi.fn(async () => ({ peaks: [], durationMs: 0 })),
        } as unknown as CanvasMediaRuntime["waveform"],
        persistNodeMetadata: vi.fn(() => true),
    };
}

function makeNode(type: CanvasNodeType, metadata: CanvasNodeData["metadata"]): CanvasNodeData {
    return {
        id: `node-${type}`,
        type,
        title: "测试素材节点",
        position: { x: 0, y: 0 },
        width: 320,
        height: 240,
        metadata,
    };
}

function makeRendererProps(node: CanvasNodeData) {
    return {
        node,
        theme: canvasThemes.light,
        scale: 1,
        isSelected: false,
        isEditingContent: false,
        textareaRef: { current: null },
        onContentChange: vi.fn(),
        onStopEditing: vi.fn(),
        mentionReferences: [],
        isBatchRoot: false,
        batchCount: 0,
        batchExpanded: false,
        batchOpening: false,
        batchRecovering: false,
        onResize: vi.fn(),
    };
}

describe("画布媒体节点 404 / 断链占位（RC-09）", () => {
    test("图片节点资源返回 404 或 img 加载失败时展示「素材已清理」占位态", () => {
        accessStateMock.missing = false;
        accessStateMock.url = "";
        const node = makeNode(CanvasNodeType.Image, {
            content: "https://cdn.example/deleted-404.png",
            storageKey: "resource:missing-img",
            status: "success",
        });

        render(
            <MemoryRouter>
                <ImageNodeContent {...makeRendererProps(node)} />
            </MemoryRouter>,
        );

        const img = screen.getByAltText("测试素材节点");
        fireEvent.error(img);
        expect(screen.getByText("素材已清理")).toBeTruthy();
    });

    test("视频节点遇到 404 断链时展示「素材已清理」占位态", () => {
        accessStateMock.missing = true;
        accessStateMock.url = "";
        const node = makeNode(CanvasNodeType.Video, {
            content: "https://cdn.example/deleted-404.mp4",
            storageKey: "resource:missing-video",
            status: "success",
        });

        render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={makeRuntime()}>
                    <VideoNodeContent {...makeRendererProps(node)} />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(screen.getByText("素材已清理")).toBeTruthy();
    });

    test("音频节点资源返回 404 时展示「素材已清理」提示并禁用播放", () => {
        accessStateMock.missing = true;
        accessStateMock.url = "";
        const node = makeNode(CanvasNodeType.Audio, {
            content: "https://cdn.example/deleted-404.mp3",
            storageKey: "resource:missing-audio",
            status: "success",
        });

        render(
            <MemoryRouter>
                <CanvasMediaRuntimeProvider value={makeRuntime()}>
                    <AudioNodeContent {...makeRendererProps(node)} />
                </CanvasMediaRuntimeProvider>
            </MemoryRouter>,
        );

        expect(screen.getByRole("alert")).toHaveTextContent("素材已清理");
        expect((screen.getByRole("button", { name: "播放 测试素材节点" }) as HTMLButtonElement).disabled).toBe(true);
    });
});
