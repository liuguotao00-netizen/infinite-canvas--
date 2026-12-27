import { fireEvent, render, screen } from "@testing-library/react";
import { beforeAll, expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    buildImageToolsConfig,
    LAYER_DEDICATED_MODEL,
    LAYER_SEEDREAM_MODEL,
    PLAIN_IMAGE_MODEL,
    VISION_TEXT_MODEL,
} from "../../media/domain/image-tools-test-fixture";
import { CanvasNodeLayerDecompositionDialog } from "./canvas-node-layer-decomposition-dialog";

vi.mock("@/shared/components/workbench/model-picker", () => ({
    ModelPicker: ({
        value,
        placeholder,
        onChange,
    }: {
        value?: string;
        placeholder?: string;
        onChange?: (model: string, channelId?: string) => void;
    }) => (
        <button
            type="button"
            data-testid={`picker-${placeholder}`}
            onClick={() => {
                if (placeholder === "选择图层拆分模型") onChange?.(LAYER_DEDICATED_MODEL, "ch-layer-custom");
                else if (placeholder === "选择视觉规划模型") onChange?.(VISION_TEXT_MODEL, "ch-planner-custom");
            }}
        >
            {value || "none"}
        </button>
    ),
}));

const node: CanvasNodeData = {
    id: "source",
    type: CanvasNodeType.Image,
    title: "源图",
    position: { x: 0, y: 0 },
    width: 400,
    height: 300,
    metadata: { content: "https://cdn.example/source.png", storageKey: "resource:source", naturalWidth: 1024, naturalHeight: 768 },
};

beforeAll(() => {
    Object.assign(HTMLElement.prototype, {
        setPointerCapture: vi.fn(),
        releasePointerCapture: vi.fn(),
        hasPointerCapture: vi.fn(() => false),
    });
});

test("未配置可用模型时展示原因并禁用开始拆分", () => {
    const base = buildImageToolsConfig();
    const noReferenceCosts = base.publicChannels[0].modelCosts!
        .filter((item) => item.model !== LAYER_DEDICATED_MODEL && item.model !== LAYER_SEEDREAM_MODEL)
        .map((item) => {
            if (item.model !== PLAIN_IMAGE_MODEL) return item;
            const capability = item.capabilityConfig as { image?: { references?: Record<string, unknown> } };
            return {
                ...item,
                capabilityConfig: {
                    ...item.capabilityConfig,
                    image: { ...capability.image, references: { ...capability.image?.references, maxImages: 0, maskSupported: false } },
                },
            };
        });
    const noModels = buildImageToolsConfig({
        imageModels: [PLAIN_IMAGE_MODEL],
        publicChannels: [
            {
                ...base.publicChannels[0],
                models: [VISION_TEXT_MODEL, PLAIN_IMAGE_MODEL],
                modelCosts: noReferenceCosts,
            },
        ],
    });
    render(
        <CanvasNodeLayerDecompositionDialog
            open
            node={node}
            config={noModels}
            onClose={vi.fn()}
            onConfirm={vi.fn()}
        />,
    );
    expect(screen.getByText(/未配置支持图层拆分的图片模型/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /开始拆分/ })).toBeDisabled();
});

test("默认自动选取视觉规划模型并折叠在高级选项内，无需每次手选两个底层模型", () => {
    const onConfirm = vi.fn();
    render(
        <CanvasNodeLayerDecompositionDialog
            open
            node={node}
            config={buildImageToolsConfig()}
            onClose={vi.fn()}
            onConfirm={onConfirm}
        />,
    );

    // 主界面仅直接呈现图层拆分模型；视觉规划模型默认折叠在「高级选项」中。
    expect(screen.getByTestId("picker-选择图层拆分模型")).toHaveTextContent(LAYER_DEDICATED_MODEL);
    expect(screen.queryByTestId("picker-选择视觉规划模型")).toBeNull();
    const advancedToggle = screen.getByRole("button", { name: /高级选项/ });
    expect(advancedToggle).toHaveAttribute("aria-expanded", "false");
    expect(advancedToggle).toHaveTextContent(VISION_TEXT_MODEL);

    // 展开高级选项后可手动查看/调整视觉规划模型。
    fireEvent.click(advancedToggle);
    expect(advancedToggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("picker-选择视觉规划模型")).toHaveTextContent(VISION_TEXT_MODEL);

    // 不包含任何二次报价或工程黑话文案。
    const bodyText = document.body.textContent || "";
    expect(bodyText).not.toMatch(/规划费|受保护步骤|待核对账单|微算力|确认新的执行报价/);

    expect((screen.getByLabelText("拆层要求") as HTMLTextAreaElement).value).toContain("拆出完整不透明背景");
    const submit = screen.getByRole("button", { name: /开始拆分/ });
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    expect(onConfirm).toHaveBeenCalledWith(
        expect.objectContaining({
            prompt: expect.stringContaining("拆出完整不透明背景"),
            plannerModel: VISION_TEXT_MODEL,
            regions: [],
            generationConfig: expect.objectContaining({
                model: LAYER_DEDICATED_MODEL,
                imageModel: LAYER_DEDICATED_MODEL,
                size: "1024:768",
                quality: "auto",
            }),
        }),
    );
});

test("普通参考图编辑模型可直接选中拆分，不支持透明输出时自动匹配可用去背景模型", () => {
    const base = buildImageToolsConfig();
    const costs = base.publicChannels[0].modelCosts!.map((item) => {
        if (item.model !== PLAIN_IMAGE_MODEL) return item;
        const capability = item.capabilityConfig as { image: Record<string, unknown> };
        return {
            ...item,
            capabilityConfig: {
                ...item.capabilityConfig,
                image: { ...capability.image, transparentBackground: { supported: false, default: false } },
            },
        };
    });
    const config = buildImageToolsConfig({
        imageModel: PLAIN_IMAGE_MODEL,
        model: PLAIN_IMAGE_MODEL,
        imageModels: [PLAIN_IMAGE_MODEL, LAYER_DEDICATED_MODEL],
        publicChannels: [{ ...base.publicChannels[0], modelCosts: costs }],
    });
    const onConfirm = vi.fn();
    render(
        <CanvasNodeLayerDecompositionDialog
            open
            node={node}
            config={config}
            onClose={vi.fn()}
            onConfirm={onConfirm}
        />,
    );
    expect(screen.getByTestId("picker-选择图层拆分模型")).toHaveTextContent(PLAIN_IMAGE_MODEL);
    const submit = screen.getByRole("button", { name: /开始拆分/ });
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    expect(onConfirm).toHaveBeenCalledWith(
        expect.objectContaining({
            backgroundRemovalModel: LAYER_DEDICATED_MODEL,
            generationConfig: expect.objectContaining({ model: PLAIN_IMAGE_MODEL }),
        }),
    );
});

test("在图片上拖拽框选区域后提交 0-1000 坐标并可清除", () => {
    const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue({
        x: 0,
        y: 0,
        top: 0,
        left: 0,
        right: 500,
        bottom: 250,
        width: 500,
        height: 250,
        toJSON: () => ({}),
    } as DOMRect);
    const onConfirm = vi.fn();
    render(
        <CanvasNodeLayerDecompositionDialog
            open
            node={node}
            config={buildImageToolsConfig()}
            onClose={vi.fn()}
            onConfirm={onConfirm}
        />,
    );
    const frame = screen.getByLabelText("框选重点区域");
    fireEvent.pointerDown(frame, { button: 0, clientX: 50, clientY: 50, pointerId: 1 });
    fireEvent.pointerMove(frame, { button: 0, clientX: 250, clientY: 150, pointerId: 1 });
    fireEvent.pointerUp(frame, { button: 0, clientX: 250, clientY: 150, pointerId: 1 });
    expect(screen.getByText("已框选 1 个区域")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /开始拆分/ }));
    expect(onConfirm).toHaveBeenCalledWith(
        expect.objectContaining({
            regions: [[100, 200, 500, 600]],
            prompt: expect.stringContaining("拆出完整不透明背景"),
        }),
    );
    fireEvent.click(screen.getByRole("button", { name: /清除选区/ }));
    expect(screen.getByText("未框选，按描述拆分")).toBeInTheDocument();
    rectSpy.mockRestore();
});

test("切换图层模型与规划模型渠道后，提交时完整透传 plannerChannelId 与 layerChannelId", () => {
    const onConfirm = vi.fn();
    render(
        <CanvasNodeLayerDecompositionDialog
            open
            node={node}
            config={buildImageToolsConfig()}
            onClose={vi.fn()}
            onConfirm={onConfirm}
        />,
    );

    fireEvent.click(screen.getByTestId("picker-选择图层拆分模型"));
    fireEvent.click(screen.getByRole("button", { name: /高级选项/ }));
    fireEvent.click(screen.getByTestId("picker-选择视觉规划模型"));
    fireEvent.click(screen.getByRole("button", { name: /开始拆分/ }));

    expect(onConfirm).toHaveBeenCalledWith(
        expect.objectContaining({
            plannerModel: VISION_TEXT_MODEL,
            plannerChannelId: "ch-planner-custom",
            layerChannelId: "ch-layer-custom",
            generationConfig: expect.objectContaining({
                model: LAYER_DEDICATED_MODEL,
                channelId: "ch-layer-custom",
            }),
        }),
    );
});
