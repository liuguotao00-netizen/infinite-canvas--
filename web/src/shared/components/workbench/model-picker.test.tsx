import { cloneElement, type ReactElement, type ReactNode } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

vi.mock("antd", async () => {
    const actual = await vi.importActual<typeof import("antd")>("antd");
    return {
        ...actual,
        Popover: ({
            open,
            onOpenChange,
            content,
            children,
        }: {
            open?: boolean;
            onOpenChange?: (next: boolean) => void;
            content?: ReactNode;
            children: ReactElement<{ onClick?: (e: unknown) => void }>;
        }) => (
            <div>
                {cloneElement(children, {
                    onClick: (event: unknown) => {
                        children.props.onClick?.(event);
                        onOpenChange?.(!open);
                    },
                })}
                {open ? content : null}
            </div>
        ),
    };
});

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { modelQuoteRequest } from "@/shared/lib/model-pricing";
import { useConfigStore } from "@/shared/stores/use-config-store";

vi.mock("@/shared/api/logical-models", () => ({
    quoteModel: vi.fn().mockResolvedValue({ quote: undefined }),
    fetchPublicLogicalModels: vi.fn().mockResolvedValue({ models: [] }),
    stringDefaultOptions: (v: Record<string, string> | undefined) => v || {},
}));

function buildConfig(): AiConfig {
    return {
        ...defaultConfig,
        size: "1:1",
        quality: "auto",
        imageModel: "img-a",
        imageChannelId: "ch-1",
        models: ["img-a", "img-b", "txt-token", "vid-sec"],
        imageModels: ["img-a", "img-b"],
        textModels: ["txt-token"],
        videoModels: ["vid-sec"],
        publicChannels: [
            {
                id: "ch-1",
                name: "默认渠道",
                models: ["img-a", "img-b", "txt-token", "vid-sec"],
                modelCosts: [
                    {
                        model: "img-a",
                        capability: "image",
                        displayName: "图像模型 A",
                        channelLabel: "线路 A",
                        defaultOptions: { size: "1:1", quality: "standard" },
                        capabilityConfig: {
                            image: {
                                references: { maxImages: 4 },
                                size: { parameter: "size", values: ["1:1", "16:9"], default: "1:1" },
                            },
                        },
                    },
                    {
                        model: "img-b",
                        capability: "image",
                        displayName: "图像模型 B",
                        channelLabel: "线路 B",
                        defaultOptions: { size: "16:9", quality: "high" },
                        capabilityConfig: {
                            image: {
                                references: { maxImages: 1 },
                                size: { parameter: "size", values: ["1:1", "16:9"], default: "16:9" },
                            },
                        },
                    },
                    {
                        model: "txt-token",
                        capability: "text",
                        displayName: "文本 Token 模型",
                        billingMode: "token",
                        logicalPriceTiers: [
                            {
                                id: "t-token",
                                billingMode: "token",
                                priceCurrency: "CNY",
                                unitPriceMicrocredits: 0,
                                inputTokenPriceMicrocredits: 1000,
                                outputTokenPriceMicrocredits: 2000,
                            },
                        ],
                    },
                    {
                        model: "vid-sec",
                        capability: "video",
                        displayName: "按秒视频模型",
                        billingMode: "per_second",
                        logicalPriceTiers: [
                            {
                                id: "t-sec",
                                billingMode: "per_second",
                                priceCurrency: "CNY",
                                unitPriceMicrocredits: 500_000,
                            },
                        ],
                        capabilityConfig: {
                            video: {
                                durationSupported: true,
                                duration: { values: [5, 10], default: 5 },
                                ratios: ["16:9"],
                            },
                        },
                    },
                ],
            },
        ],
    };
}

describe("ModelPicker 纯受控行为与 modelQuoteRequest 计费参数对齐", () => {
    beforeEach(() => {
        useConfigStore.setState({
            config: { ...defaultConfig, size: "1:1", quality: "auto", imageModel: "img-a", imageChannelId: "ch-1" },
            isPublicSettingsLoading: false,
            catalogStatus: "ready",
            publicSettings: {
                modelChannel: { channels: [], systemPrompt: "", systemPrompts: defaultConfig.systemPrompts },
                auth: { allowRegister: true, sms: { enabled: true }, legal: { termsUrl: "", privacyUrl: "" } },
                features: { creditsEnabled: true, frontendModelsEnabled: false },
                site: { homeBanners: [] },
            },
        });
    });

    test("[H-D1] 纯受控：传入与目录不一致的 channelId 时绝不在渲染期自动触发 onChange", () => {
        const onChange = vi.fn();
        const config = buildConfig();
        const { rerender } = render(
            <ModelPicker
                config={config}
                value="img-a"
                channelId="ch-stale-removed"
                capability="image"
                showSelectedPrice={false}
                onChange={onChange}
            />,
        );
        rerender(
            <ModelPicker
                config={config}
                value="img-a"
                channelId="ch-stale-removed"
                capability="image"
                showSelectedPrice={false}
                onChange={onChange}
            />,
        );
        expect(onChange).not.toHaveBeenCalled();
    });

    test("[H-D1] 不兼容当前参考图数量的模型置灰 disabled 并展示原因，点击不触发 onChange", async () => {
        const onChange = vi.fn();
        const config = buildConfig();
        render(
            <ModelPicker
                config={config}
                value="img-a"
                channelId="ch-1"
                capability="image"
                showSelectedPrice={false}
                requirements={{
                    capability: "image",
                    input: { textCount: 0, imageCount: 2, videoCount: 0, audioCount: 0, characterCount: 0 },
                }}
                onChange={onChange}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: /图像模型 A/ }));
        fireEvent.click(await screen.findByRole("button", { name: /图像模型 B/ }));
        const disabledOption = await screen.findByRole("option", { name: /线路 B/ });
        expect(disabledOption).toBeDisabled();
        expect(disabledOption).toHaveAttribute("aria-disabled", "true");
        expect(disabledOption).toHaveTextContent("最多支持 1 张参考图");
        fireEvent.click(disabledOption);
        expect(onChange).not.toHaveBeenCalled();
    });

    test("[H-D1] 目录加载中/失败时不误触 onMissingConfig，失败态支持点击「重新加载」重试", async () => {
        const onMissingConfig = vi.fn();
        const loadPublicSettings = vi.fn().mockResolvedValue(undefined);
        const emptyConfig: AiConfig = { ...defaultConfig, publicChannels: [], models: [], imageModels: [] };
        useConfigStore.setState({ catalogStatus: "loading", isPublicSettingsLoading: true, loadPublicSettings });

        const { rerender } = render(
            <ModelPicker
                config={emptyConfig}
                value=""
                capability="image"
                showSelectedPrice={false}
                onMissingConfig={onMissingConfig}
                onChange={vi.fn()}
            />,
        );
        fireEvent.click(screen.getByRole("button", { name: /选择模型/ }));
        expect(onMissingConfig).not.toHaveBeenCalled();
        expect(await screen.findByText("正在加载模型…")).toBeInTheDocument();

        useConfigStore.setState({ catalogStatus: "error", isPublicSettingsLoading: false, loadPublicSettings });
        rerender(
            <ModelPicker
                config={emptyConfig}
                value=""
                capability="image"
                showSelectedPrice={false}
                onMissingConfig={onMissingConfig}
                onChange={vi.fn()}
            />,
        );
        expect(await screen.findByText("模型列表加载失败，请重试。")).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "重新加载" }));
        expect(loadPublicSettings).toHaveBeenCalledTimes(1);
        expect(onMissingConfig).not.toHaveBeenCalled();
    });

    test("[H-D1] 支持 ArrowDown/ArrowUp/Home/End/ArrowLeft 键盘导航", async () => {
        const config = buildConfig();
        render(
            <ModelPicker
                config={config}
                value="img-a"
                channelId="ch-1"
                capability="image"
                showSelectedPrice={false}
                onChange={vi.fn()}
            />,
        );
        const trigger = screen.getByRole("button", { name: /图像模型 A/ });
        fireEvent.click(trigger);
        const listbox = await screen.findByRole("listbox");
        const groupA = screen.getByRole("button", { name: /图像模型 A/i, pressed: true });
        const groupB = screen.getByRole("button", { name: /图像模型 B/i });
        groupA.focus();
        fireEvent.keyDown(listbox, { key: "End" });
        expect(document.activeElement).toBe(groupB);
        fireEvent.keyDown(listbox, { key: "Home" });
        expect(document.activeElement).toBe(groupA);
        fireEvent.keyDown(listbox, { key: "ArrowDown" });
        expect(document.activeElement).toBe(groupB);
        fireEvent.keyDown(listbox, { key: "ArrowUp" });
        expect(document.activeElement).toBe(groupA);

        const optionA = screen.getByRole("option", { name: /线路 A/ });
        optionA.focus();
        fireEvent.keyDown(listbox, { key: "ArrowLeft" });
        expect(document.activeElement).toBe(groupA);
    });

    test("选择带 defaultOptions 的模型时仅触发 onChange，绝不污染全局 useConfigStore", async () => {
        const onChange = vi.fn();
        const config = buildConfig();
        render(
            <ModelPicker
                config={config}
                value="img-a"
                channelId="ch-1"
                capability="image"
                showSelectedPrice={false}
                onChange={onChange}
            />,
        );

        fireEvent.click(screen.getByRole("button", { name: /图像模型 A/ }));
        fireEvent.click(await screen.findByRole("button", { name: /图像模型 B/ }));
        fireEvent.click(await screen.findByRole("option", { name: /线路 B/ }));

        expect(onChange).toHaveBeenCalledWith("img-b", "ch-1");
        // 全局 store 中的默认 size / quality / imageModel 保持原值，杜绝跨节点串写。
        const globalConfig = useConfigStore.getState().config;
        expect(globalConfig.size).toBe("1:1");
        expect(globalConfig.quality).toBe("auto");
        expect(globalConfig.imageModel).toBe("img-a");
    });

    test("[H-D2] modelQuoteRequest 对 token 与 per_second 计费模式生成服务端报价请求并透传 estimatedInputTokens / videoSeconds", () => {
        const config = buildConfig();
        const tokenReq = modelQuoteRequest(
            { ...config, textChannelId: "ch-1", textModel: "txt-token" },
            "txt-token",
            "text",
            { capability: "text", options: { estimatedInputTokens: 1200 } },
        );
        expect(tokenReq).toEqual(
            expect.objectContaining({
                channelId: "ch-1",
                modelKey: "txt-token",
                intent: expect.objectContaining({
                    capability: "text",
                    options: expect.objectContaining({ estimatedInputTokens: 1200 }),
                }),
            }),
        );

        const perSecondReq = modelQuoteRequest(
            { ...config, videoChannelId: "ch-1", videoModel: "vid-sec", size: "16:9", videoSize: "16:9", videoSeconds: "10" },
            "vid-sec",
            "video",
            { capability: "video", videoSeconds: "10" },
        );
        expect(perSecondReq).toEqual(
            expect.objectContaining({
                channelId: "ch-1",
                modelKey: "vid-sec",
                intent: expect.objectContaining({
                    capability: "video",
                    options: expect.objectContaining({ videoSeconds: 10 }),
                }),
            }),
        );
    });

    test("无可用模型或传入目录外失效模型名时，不回显 gpt-image-2 等假模型名且点击展示轻量空态不误弹配置大窗", async () => {
        const onMissingConfig = vi.fn();
        const emptyConfig: AiConfig = { ...defaultConfig, publicChannels: [], models: [], imageModels: [] };
        render(
            <ModelPicker
                config={emptyConfig}
                value="gpt-image-2"
                capability="image"
                showSelectedPrice={false}
                onMissingConfig={onMissingConfig}
                onChange={vi.fn()}
            />,
        );

        const trigger = screen.getByRole("button", { name: /暂无可用模型/ });
        expect(trigger).not.toHaveTextContent("gpt-image-2");
        fireEvent.click(trigger);
        expect(onMissingConfig).not.toHaveBeenCalled();
        expect(await screen.findAllByText("暂无可用模型")).toHaveLength(2);
    });
});
