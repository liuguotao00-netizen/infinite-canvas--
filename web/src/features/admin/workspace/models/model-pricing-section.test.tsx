import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider, Form } from "antd";
import { beforeEach, describe, expect, test } from "vitest";

import type { EditorForm } from "@/features/admin/types/admin-model-editor";

import { emptyTier } from "./model-editor-form";
import { ModelPricingSection } from "./model-pricing-section";

function renderPricingSection(options: {
    capability: string;
    protocol: string;
    capabilityConfig?: Record<string, unknown> | null;
    initialValues: Partial<EditorForm>;
}) {
    let formRef: ReturnType<typeof Form.useForm<EditorForm>>[0] | null = null;

    function Harness() {
        const [form] = Form.useForm<EditorForm>();
        formRef = form;
        return (
            <ConfigProvider>
                <AntdApp>
                    <Form form={form} initialValues={options.initialValues}>
                        <ModelPricingSection
                            form={form}
                            saving={false}
                            capability={options.capability}
                            protocol={options.protocol}
                            capabilityConfig={options.capabilityConfig ?? null}
                            modelUpstream="demo-model"
                            capabilityNeedsReview={false}
                        />
                    </Form>
                </AntdApp>
            </ConfigProvider>
        );
    }

    const view = render(<Harness />);
    return {
        ...view,
        getForm: () => formRef!,
    };
}

describe("ModelPricingSection 显式正交定价状态机与交互回归", () => {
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

    test("P0-8 + 音频 Token：顶层切换计费方式为 Token 时全局同步所有档位并展示输入/输出 Token 框，且外币下成本仍显示算力点", async () => {
        const { getForm } = renderPricingSection({
            capability: "audio",
            protocol: "evolink-qwen-audio-tts",
            capabilityConfig: null,
            initialValues: {
                priceCurrency: "USD",
                billingMode: "fixed_request",
                tiers: [{ ...emptyTier("fixed_request"), unitPrice: 1 }],
            },
        });

        // 外币 USD 下售价单位为 USD，成本单位固定显示算力点
        expect(screen.getByText(/用户售价（USD\/次）/)).toBeTruthy();
        expect(screen.getByText(/积分成本（算力点\/次）/)).toBeTruthy();

        // 打开顶层计费方式下拉并切换为 Token
        const billingSelect = screen.getByRole("combobox");
        fireEvent.mouseDown(billingSelect);
        const tokenOpt = await screen.findByText("Token");
        fireEvent.click(tokenOpt);

        await waitFor(() => {
            expect(getForm().getFieldValue("billingMode")).toBe("token");
            expect(getForm().getFieldValue(["tiers", 0, "billingMode"])).toBe("token");
        });

        // 切换后立即出现音频输入/输出 Token 售价与成本输入框，且成本单位仍为算力点/M
        expect(screen.getByLabelText("输入 Token 售价")).toBeTruthy();
        expect(screen.getByLabelText("输出 Token 售价")).toBeTruthy();
        expect(screen.getByLabelText("输入 Token 成本")).toBeTruthy();
        expect(screen.getByLabelText("输出 Token 成本")).toBeTruthy();
        expect(screen.getByText(/积分成本（算力点\/M）/)).toBeTruthy();
    });

    test("多规格切换至一口价弹二次确认，取消保留原档位、确认后合并；取消最后一个维度自动收敛回一口价", async () => {
        const cap = {
            video: {
                resolutions: ["720p", "1080p"],
            },
        };
        const { getForm } = renderPricingSection({
            capability: "video",
            protocol: "volcengine-ark-video",
            capabilityConfig: cap,
            initialValues: {
                priceCurrency: "credits",
                billingMode: "per_second",
                tiers: [
                    { ...emptyTier("per_second"), name: "720p", selector: { vquality: "720p" }, unitPrice: 5 },
                    { ...emptyTier("per_second"), name: "1080p", selector: { vquality: "1080p" }, unitPrice: 10 },
                ],
            },
        });

        // 当前处于按规格定价，表头成本列单位为算力点
        expect(screen.getByText("积分成本（算力点）")).toBeTruthy();

        // 点击「一口价」触发二次确认弹窗
        fireEvent.click(screen.getByText("一口价"));
        expect((await screen.findAllByText("确认切换为一口价？")).length).toBeGreaterThan(0);

        // 点取消保留 2 个规格档位
        fireEvent.click(screen.getByRole("button", { name: "保留当前规格" }));
        await waitFor(() => {
            expect(getForm().getFieldValue("tiers")).toHaveLength(2);
        });

        // 取消勾选最后一个维度「分辨率」，应自动收敛回一口价（单条空 selector 档）
        const resCheckbox = screen.getByRole("checkbox", { name: "分辨率" });
        fireEvent.click(resCheckbox);
        await waitFor(() => {
            const tiers = getForm().getFieldValue("tiers");
            expect(tiers).toHaveLength(1);
            expect(tiers[0].selector).toEqual({});
        });
    });

    test("历史空价档模型填写一口价售价与成本时自动补齐默认档位字段，且 validateFields 不覆盖 tiers", async () => {
        const { getForm } = renderPricingSection({
            capability: "video",
            protocol: "volcengine-ark-video",
            initialValues: {
                priceCurrency: "credits",
                billingMode: "per_second",
                tiers: [],
            },
        });

        const saleInput = screen.getByLabelText("一口价用户售价");
        const costInput = screen.getByLabelText("一口价积分成本");

        fireEvent.change(saleInput, { target: { value: "2.0" } });
        fireEvent.change(costInput, { target: { value: "1.0" } });

        await waitFor(() => {
            const tiers = getForm().getFieldValue("tiers");
            expect(tiers).toHaveLength(1);
            expect(tiers[0]).toMatchObject({
                name: "默认",
                billingMode: "per_second",
                unitPrice: 2,
                priceConfigured: true,
                costUnitPrice: 1,
                costConfigured: true,
                enabled: true,
            });
        });

        await getForm().validateFields();
        const allValues = getForm().getFieldsValue(true);
        expect(allValues.tiers?.[0]?.priceConfigured).toBe(true);
        expect(allValues.tiers?.[0]?.unitPrice).toBe(2);
        expect(allValues.tiers?.[0]?.costUnitPrice).toBe(1);
        expect(allValues.tiers?.[0]?.costConfigured).toBe(true);
    });
});
