import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ConfigProvider, Form } from "antd";
import { beforeEach, describe, expect, test } from "vitest";

import type { EditorForm } from "@/features/admin/types/admin-model-editor";

import { emptyTier } from "./model-editor-form";
import { PriceTierFields } from "./price-tier-fields";

function renderTierForm(
    initialSelector: Record<string, string>,
    capability: "image" | "video" = "image",
    capabilityConfig: Record<string, unknown> = {
        image: {
            size: { values: ["1024x1024", "1536x1024"] },
            resolution: { values: ["1k", "2k"] },
        },
    },
) {
    let getSelector: () => Record<string, string> = () => ({});

    function Harness() {
        const [form] = Form.useForm<EditorForm>();
        getSelector = () => (form.getFieldValue(["tiers", 0, "selector"]) || {}) as Record<string, string>;
        return (
            <ConfigProvider>
                <Form
                    form={form}
                    initialValues={{
                        tiers: [
                            {
                                ...emptyTier("fixed_request"),
                                name: "图生图价档",
                                selector: initialSelector,
                            },
                        ],
                    }}
                >
                    <Form.List name="tiers">
                        {(fields) =>
                            fields.map((field) => (
                                <PriceTierFields
                                    key={field.key}
                                    field={field}
                                    form={form}
                                    capability={capability}
                                    protocol="openai-images"
                                    priceCurrency="credits"
                                    referenceVideoBilling={false}
                                    capabilityConfig={capabilityConfig}
                                    modelUpstream="gpt-image-1"
                                    onRemove={() => undefined}
                                />
                            ))
                        }
                    </Form.List>
                </Form>
            </ConfigProvider>
        );
    }

    const view = render(<Harness />);
    return { ...view, getSelector: () => getSelector() };
}

describe("PriceTierFields 图片 operation 选择器回归", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({
                matches: false,
                media: query,
                onchange: null,
                addListener: () => undefined,
                removeListener: () => undefined,
                addEventListener: () => undefined,
                removeEventListener: () => undefined,
                dispatchEvent: () => false,
            }),
        });
    });

    test("图片价档编辑仅含 operation 条件时不会丢失 operation 或跳回统一价格", async () => {
        const { getSelector } = renderTierForm({ operation: "text_to_image" }, "image");

        // 初始处于“按规格定价”，显示生成方式选项“文生图”
        const opDisplay = await screen.findByText("文生图");
        expect(opDisplay).toBeTruthy();

        // 打开生成方式下拉框并切换为“图生图”
        fireEvent.mouseDown(opDisplay);
        const imageToImageOption = await screen.findByText("图生图");
        fireEvent.click(imageToImageOption);

        await waitFor(() => {
            expect(getSelector()).toEqual({ operation: "image_to_image" });
        });
        // 仍停留在按规格定价面板，而非跳回统一价格提示文案
        expect(screen.queryByText(/所有请求使用同一价格/)).toBeNull();
        expect(screen.getAllByText("图生图").length).toBeGreaterThan(0);

        // 继续修改尺寸条件时，既有 operation 不应被过滤清除
        const comboboxes = screen.getAllByRole("combobox");
        fireEvent.mouseDown(comboboxes[0]!);
        const sizeOptions = await screen.findAllByText("1024x1024");
        fireEvent.click(sizeOptions[sizeOptions.length - 1]!);

        await waitFor(() => {
            expect(getSelector()).toEqual({ operation: "image_to_image", size: "1024x1024" });
        });
    });

    test("图片价档将生成方式改回任意(*)时仍保持按规格定价，仅显式切回统一价格才清空", async () => {
        const { getSelector } = renderTierForm({ operation: "text_to_image" }, "image");

        const opDisplay = await screen.findByText("文生图");
        fireEvent.mouseDown(opDisplay);
        fireEvent.click(await screen.findByText("任意"));

        await waitFor(() => {
            expect(getSelector()).toEqual({ operation: "*" });
        });
        expect(screen.queryByText(/所有请求使用同一价格/)).toBeNull();

        fireEvent.click(screen.getByText("统一价格"));
        await waitFor(() => {
            expect(getSelector()).toEqual({});
        });
        expect(screen.getByText(/所有请求使用同一价格/)).toBeTruthy();
    });

    test("视频帧率档仅在 operations 含 enhance 且 fpsPolicy=user_select 时显示，并按 fpsOptions 收紧可选档位", async () => {
        const { unmount } = renderTierForm({ operation: "enhance" }, "video", {
            video: {
                operations: ["enhance"],
                defaultOperation: "enhance",
                resolutions: ["1080p", "4k"],
                processing: { fpsPolicy: "user_select", fpsOptions: [24, 30, 60] },
            },
        });

        expect(screen.getByText("帧率档")).toBeTruthy();
        const comboboxes = screen.getAllByRole("combobox");
        fireEvent.mouseDown(comboboxes[comboboxes.length - 1]!);
        expect(await screen.findByText("≤30fps")).toBeTruthy();
        expect(screen.getByText("≤60fps")).toBeTruthy();
        expect(screen.queryByText("≤120fps")).toBeNull();
        unmount();

        // 仅 depth 或 keep_source 时隐藏帧率档
        const depthView = renderTierForm({ operation: "depth" }, "video", {
            video: {
                operations: ["depth"],
                defaultOperation: "depth",
                processing: { fpsPolicy: "keep_source", maxSourceSeconds: 600 },
            },
        });
        expect(screen.queryByText("帧率档")).toBeNull();
        depthView.unmount();

        renderTierForm({ operation: "enhance" }, "video", {
            video: {
                operations: ["enhance"],
                defaultOperation: "enhance",
                processing: { fpsPolicy: "keep_source" },
            },
        });
        expect(screen.queryByText("帧率档")).toBeNull();
    });
});
