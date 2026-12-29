import { renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { ModelQuoteRequest } from "@/shared/types/model-contracts";

const mocks = vi.hoisted(() => ({
    quoteModel: vi.fn(),
}));

vi.mock("@/shared/api/logical-models", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/logical-models")>("@/shared/api/logical-models");
    return {
        ...actual,
        quoteModel: (...args: unknown[]) => mocks.quoteModel(...args),
    };
});

import { billingQuoteCompactAmount, useBillingQuote } from "./use-billing-quote";

function makeDraftVideoConfig(videoMode: string): AiConfig {
    return {
        ...defaultConfig,
        model: "lm-seedance-25",
        videoModel: "lm-seedance-25",
        videoChannelId: "logical",
        activeChannelId: "logical",
        size: "16:9",
        videoSize: "16:9",
        videoSeconds: "5",
        vquality: "1080p",
        videoMode,
        publicChannels: [
            {
                id: "logical",
                name: "前台模型",
                enabled: true,
                models: ["lm-seedance-25"],
                modelCosts: [
                    {
                        model: "lm-seedance-25",
                        capability: "video",
                        logicalModelId: "lm-seedance-25",
                        billingMode: "per_second",
                        capabilityConfig: {
                            version: 1,
                            video: {
                                operations: ["text_to_video", "image_to_video"],
                                defaultOperation: "text_to_video",
                                ratios: ["16:9", "9:16"],
                                defaultRatio: "16:9",
                                resolutions: ["480p", "720p", "1080p"],
                                defaultResolution: "720p",
                                duration: { selection: "enum", values: [5, 10], default: 5 },
                                draft: { resolution: "480p", finalResolutions: ["720p", "1080p"], referenceOnly: true },
                            },
                        },
                    },
                ],
            },
        ],
    };
}

describe("useBillingQuote 视频样片报价透传与去重", () => {
    beforeEach(() => {
        mocks.quoteModel.mockReset();
        useUserStore.setState({ user: { id: "user-1" } as never });
        mocks.quoteModel.mockImplementation(async (request: ModelQuoteRequest) => {
            const isDraftCreate = request.intent.videoDraft?.create === true && request.intent.options?.vquality === "480p";
            return {
                quote: {
                    billingMode: "per_second",
                    quantity: 5,
                    amountMicrocredits: isDraftCreate ? 2_000_000 : 12_000_000,
                    credits: isDraftCreate ? 2 : 12,
                    estimated: false,
                },
            };
        });
    });

    test("videoMode === draft 未显式传 videoDraft 时自动推导 { create: true } 并命中 480p 样片报价", async () => {
        const draftConfig = makeDraftVideoConfig("draft");
        const { result, rerender } = renderHook(
            ({ config, videoDraft }: { config: AiConfig; videoDraft?: { create?: boolean; taskId?: string } }) =>
                useBillingQuote({
                    config,
                    capability: "video",
                    model: "lm-seedance-25",
                    channelId: "logical",
                    vquality: "1080p",
                    videoSeconds: "5",
                    videoDraft,
                }),
            {
                initialProps: {
                    config: draftConfig,
                    videoDraft: undefined as { create?: boolean; taskId?: string } | undefined,
                },
            },
        );

        await waitFor(() => {
            expect(result.current.tone).toBe("quote");
            expect(result.current.credits).toBe(2);
        });
        expect(mocks.quoteModel).toHaveBeenCalledTimes(1);
        const firstRequest = mocks.quoteModel.mock.calls[0]?.[0] as ModelQuoteRequest;
        expect(firstRequest.intent.videoDraft).toEqual({ create: true });
        expect(firstRequest.intent.options?.vquality).toBe("480p");

        // 显式传入升成片 taskId 时去重键变更并重新触发报价，保留成片 1080p
        rerender({ config: makeDraftVideoConfig(""), videoDraft: { taskId: "draft-task-1" } });
        await waitFor(() => {
            expect(result.current.credits).toBe(12);
        });
        expect(mocks.quoteModel).toHaveBeenCalledTimes(2);
        const secondRequest = mocks.quoteModel.mock.calls[1]?.[0] as ModelQuoteRequest;
        expect(secondRequest.intent.videoDraft).toEqual({ taskId: "draft-task-1" });
        expect(secondRequest.intent.options?.vquality).toBe("1080p");
    });

    test("不支持样片的视频模型即使残留 config.videoMode === draft 也不会发送 videoDraft: { create: true }", async () => {
        const plainVideoConfig: AiConfig = {
            ...defaultConfig,
            model: "kling-plain",
            videoModel: "kling-plain",
            videoChannelId: "ch-kling",
            activeChannelId: "ch-kling",
            size: "16:9",
            videoSize: "16:9",
            videoSeconds: "5",
            vquality: "1080p",
            videoMode: "draft",
            publicChannels: [
                {
                    id: "ch-kling",
                    name: "Kling",
                    enabled: true,
                    models: ["kling-plain"],
                    modelCosts: [
                        {
                            model: "kling-plain",
                            capability: "video",
                            billingMode: "per_second",
                            capabilityConfig: {
                                version: 1,
                                video: {
                                    operations: ["text_to_video"],
                                    defaultOperation: "text_to_video",
                                    ratios: ["16:9"],
                                    defaultRatio: "16:9",
                                    resolutions: ["720p", "1080p"],
                                    defaultResolution: "720p",
                                    duration: { selection: "enum", values: [5], default: 5 },
                                },
                            },
                        },
                    ],
                },
            ],
        };

        const { result } = renderHook(() =>
            useBillingQuote({
                config: plainVideoConfig,
                capability: "video",
                model: "kling-plain",
                channelId: "ch-kling",
                vquality: "1080p",
                videoSeconds: "5",
            }),
        );

        await waitFor(() => {
            expect(result.current.tone).toBe("quote");
            expect(result.current.credits).toBe(12);
        });
        expect(mocks.quoteModel).toHaveBeenCalledTimes(1);
        const req = mocks.quoteModel.mock.calls[0]?.[0] as ModelQuoteRequest;
        expect(req.intent.videoDraft).toBeUndefined();
        expect(req.intent.options?.vquality).toBe("1080p");
    });

    test("billingQuoteCompactAmount 仅返回有效正数纯数字；关闭 creditsEnabled 时跳过报价请求", () => {
        expect(billingQuoteCompactAmount({ credits: 12.5 })).toBe("12.5");
        expect(billingQuoteCompactAmount({ credits: 0 })).toBe("");
        expect(billingQuoteCompactAmount({ credits: null })).toBe("");

        const prevPublic = useConfigStore.getState().publicSettings;
        useConfigStore.setState({
            publicSettings: {
                ...(prevPublic || {}),
                features: { creditsEnabled: false, frontendModelsEnabled: false },
            } as never,
        });
        try {
            const { result } = renderHook(() =>
                useBillingQuote({
                    config: makeDraftVideoConfig(""),
                    capability: "video",
                    model: "lm-seedance-25",
                    channelId: "logical",
                    videoSeconds: "5",
                }),
            );
            expect(result.current.credits).toBeNull();
            expect(mocks.quoteModel).not.toHaveBeenCalled();
        } finally {
            useConfigStore.setState({ publicSettings: prevPublic });
        }
    });
});
