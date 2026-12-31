import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";

import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const releaseDecoderSpy = vi.hoisted(() => vi.fn());

vi.mock("@/shared/lib/media-decoder", async () => {
    const actual = await vi.importActual<typeof import("@/shared/lib/media-decoder")>("@/shared/lib/media-decoder");
    return {
        ...actual,
        releaseMediaElementDecoder: (media: HTMLMediaElement | null) => {
            releaseDecoderSpy(media);
            actual.releaseMediaElementDecoder(media);
        },
    };
});

vi.mock("antd", async () => {
    const actual = await vi.importActual<typeof import("antd")>("antd");
    return {
        ...actual,
        Popover: ({ children, content }: { children: React.ReactNode; content?: React.ReactNode }) => (
            <div>
                {children}
                <div data-testid="popover-content">{content}</div>
            </div>
        ),
    };
});

vi.mock("react-router", () => ({
    useParams: () => ({ id: "project-1" }),
}));

vi.mock("@/shared/hooks/use-resource-access-url", () => ({
    useResourceAccessUrl: (_key: string | undefined, fallback = "") => fallback,
}));

vi.mock("./canvas-media-runtime", () => ({
    useCanvasMediaRuntime: () => ({
        playback: {
            registerExternal: () => () => undefined,
            claimExternal: vi.fn(),
        },
        waveform: {},
        persistNodeMetadata: () => false,
    }),
}));

import { CANVAS_NODE_DRAG_MIME, CanvasNodeReferenceBar } from "./canvas-node-reference-bar";

const connectedNodes: CanvasNodeData[] = [
    {
        id: "ref-1",
        type: CanvasNodeType.Image,
        title: "参考图1",
        position: { x: 0, y: 0 },
        width: 300,
        height: 300,
        metadata: { content: "https://example.com/a.png", status: "success" },
    },
    {
        id: "ref-2",
        type: CanvasNodeType.Image,
        title: "参考图2",
        position: { x: 350, y: 0 },
        width: 300,
        height: 300,
        metadata: { content: "https://example.com/b.png", status: "success" },
    },
];

function createDataTransfer(entries: Record<string, string>, files: File[] = []) {
    const types = Object.keys(entries);
    if (files.length > 0 && !types.includes("Files")) {
        types.push("Files");
    }
    return {
        types,
        files,
        dropEffect: "none",
        effectAllowed: "all",
        setData: vi.fn((key: string, value: string) => {
            entries[key] = value;
            if (!types.includes(key)) types.push(key);
        }),
        getData: vi.fn((key: string) => entries[key] || ""),
    };
}

describe("CanvasNodeReferenceBar", () => {
    test("保持原有拖拽排序（onMove）行为不变", () => {
        const onMove = vi.fn();
        const { container } = render(
            <CanvasNodeReferenceBar
                nodeId="target-node"
                connectedNodes={connectedNodes}
                movableIds={new Set(["ref-1", "ref-2"])}
                onMove={onMove}
            />,
        );

        const chip1 = container.querySelector('[data-reference-node-id="ref-1"]') as HTMLElement;
        const chip2 = container.querySelector('[data-reference-node-id="ref-2"]') as HTMLElement;
        expect(chip1).toBeTruthy();
        expect(chip2).toBeTruthy();

        const dt = createDataTransfer({ "application/x-canvas-reference-target-node": "ref-1" });
        fireEvent.dragStart(chip1, { dataTransfer: dt });
        fireEvent.dragOver(chip2, { dataTransfer: dt });
        fireEvent.drop(chip2, { dataTransfer: dt });

        expect(onMove).toHaveBeenCalledWith("target-node", "ref-1", "ref-2");
    });

    test("拖放其他画布节点到参考芯片时高亮并触发 onReplaceReferenceWithNode", () => {
        const onReplaceReferenceWithNode = vi.fn();
        const { container } = render(
            <CanvasNodeReferenceBar
                nodeId="target-node"
                connectedNodes={connectedNodes}
                onReplaceReferenceWithNode={onReplaceReferenceWithNode}
            />,
        );

        const chip1 = container.querySelector('[data-reference-node-id="ref-1"]') as HTMLElement;
        const dt = createDataTransfer({ [CANVAS_NODE_DRAG_MIME]: "other-image-node" });

        fireEvent.dragOver(chip1, { dataTransfer: dt });
        expect(chip1.getAttribute("data-replace-target")).toBe("true");

        fireEvent.drop(chip1, { dataTransfer: dt });
        expect(onReplaceReferenceWithNode).toHaveBeenCalledWith("ref-1", "other-image-node");
        expect(chip1.getAttribute("data-replace-target")).toBeNull();
    });

    test("拖放到自身 ID 或宿主节点 ID 时忽略替换", () => {
        const onReplaceReferenceWithNode = vi.fn();
        const { container } = render(
            <CanvasNodeReferenceBar
                nodeId="target-node"
                connectedNodes={connectedNodes}
                onReplaceReferenceWithNode={onReplaceReferenceWithNode}
            />,
        );

        const chip1 = container.querySelector('[data-reference-node-id="ref-1"]') as HTMLElement;
        fireEvent.drop(chip1, { dataTransfer: createDataTransfer({ [CANVAS_NODE_DRAG_MIME]: "ref-1" }) });
        fireEvent.drop(chip1, { dataTransfer: createDataTransfer({ [CANVAS_NODE_DRAG_MIME]: "target-node" }) });

        expect(onReplaceReferenceWithNode).not.toHaveBeenCalled();
    });

    test("拖放本地图片文件到参考芯片时触发 onReplaceReferenceWithFile，忽略非图片文件", () => {
        const onReplaceReferenceWithFile = vi.fn();
        const { container } = render(
            <CanvasNodeReferenceBar
                nodeId="target-node"
                connectedNodes={connectedNodes}
                onReplaceReferenceWithFile={onReplaceReferenceWithFile}
            />,
        );

        const chip2 = container.querySelector('[data-reference-node-id="ref-2"]') as HTMLElement;

        const textFile = new File(["hello"], "note.txt", { type: "text/plain" });
        fireEvent.drop(chip2, { dataTransfer: createDataTransfer({}, [textFile]) });
        expect(onReplaceReferenceWithFile).not.toHaveBeenCalled();

        const imageFile = new File(["fake-png"], "replace.png", { type: "image/png" });
        const imageDt = createDataTransfer({}, [imageFile]);
        fireEvent.dragOver(chip2, { dataTransfer: imageDt });
        expect(chip2.getAttribute("data-replace-target")).toBe("true");

        fireEvent.drop(chip2, { dataTransfer: imageDt });
        expect(onReplaceReferenceWithFile).toHaveBeenCalledWith("ref-2", imageFile);
        expect(chip2.getAttribute("data-replace-target")).toBeNull();
    });

    test("参考视频悬浮预览 ReferenceVideoPreview 卸载时通过 ResourceVideo 调用 releaseMediaElementDecoder 硬释放解码器", () => {
        releaseDecoderSpy.mockClear();
        const videoRefNode: CanvasNodeData = {
            id: "ref-video-1",
            type: CanvasNodeType.Video,
            title: "参考视频",
            position: { x: 0, y: 0 },
            width: 320,
            height: 180,
            metadata: { content: "https://example.com/ref.mp4", status: "success" },
        };
        const { unmount, container } = render(
            <CanvasNodeReferenceBar nodeId="target-node" connectedNodes={[videoRefNode]} />,
        );
        const videoEl = container.querySelector("video");
        expect(videoEl).not.toBeNull();

        unmount();
        expect(releaseDecoderSpy).toHaveBeenCalledWith(videoEl);
    });

    test("左侧指针按钮一键进入画布点选参考，右侧 + 号菜单仅展示上传本地文件与从素材库选择且不重复显示画布选择", () => {
        const onStartSelection = vi.fn();
        const onUploadFiles = vi.fn();
        const onOpenAssetPicker = vi.fn();
        const { container } = render(
            <CanvasNodeReferenceBar
                nodeId="target-node"
                connectedNodes={[]}
                onStartSelection={onStartSelection}
                onUploadFiles={onUploadFiles}
                onOpenAssetPicker={onOpenAssetPicker}
            />,
        );

        const pickerBtn = screen.getByRole("button", { name: "从画布选择参考节点" });
        fireEvent.click(pickerBtn);
        expect(onStartSelection).toHaveBeenCalledWith("target-node");

        const addBtn = screen.getByRole("button", { name: "添加参考输入" });
        fireEvent.click(addBtn);

        expect(screen.getByText("上传本地文件")).toBeTruthy();
        expect(screen.getByText("从素材库选择")).toBeTruthy();
        expect(screen.queryByText(/从画布选择/)).toBeNull();

        const fileInput = container.querySelector('input[data-reference-upload-input="target-node"]') as HTMLInputElement;
        const imgFile = new File(["png"], "ref.png", { type: "image/png" });
        fireEvent.change(fileInput, { target: { files: [imgFile] } });
        expect(onUploadFiles).toHaveBeenCalledWith("target-node", [imgFile]);

        fireEvent.click(screen.getByText("从素材库选择"));
        expect(onOpenAssetPicker).toHaveBeenCalledWith("target-node");
    });
});
