import { afterEach, describe, expect, test, vi } from "vitest";

import { defaultConfig, type AiConfig } from "@/shared/lib/model-config-pure";
import { cloneMiniMaxVoice } from "./user-voices";

const requestResponseMock = vi.fn();
const parseApiEnvelopeMock = vi.fn();

vi.mock("@/shared/api/client", () => ({
    apiDelete: vi.fn(),
    apiGet: vi.fn(),
    apiPatch: vi.fn(),
    apiPost: vi.fn(),
    requestResponse: (...args: unknown[]) => requestResponseMock(...args),
    parseApiEnvelope: (...args: unknown[]) => parseApiEnvelopeMock(...args),
}));

const audioConfig: AiConfig = {
    ...defaultConfig,
    model: "speech-2.6-hd",
    audioModel: "speech-2.6-hd",
    audioChannelId: "ch-minimax",
    activeChannelId: "ch-minimax",
    publicChannels: [
        {
            id: "ch-minimax",
            name: "MiniMax",
            models: ["speech-2.6-hd"],
            modelCosts: [{ model: "speech-2.6-hd", capability: "audio", protocol: "minimax-tts" }],
        },
    ],
};

describe("P2-3 cloneMiniMaxVoice 站内同 Key 复刻接口", () => {
    afterEach(() => {
        requestResponseMock.mockReset();
        parseApiEnvelopeMock.mockReset();
    });

    test("携带 sampleResourceKey 与渠道头 POST /api/v1/tts/voices/clone 并返回 voiceId", async () => {
        requestResponseMock.mockResolvedValue({ ok: true });
        parseApiEnvelopeMock.mockResolvedValue({
            voice_id: "vc_cloned_001",
            demo_audio: "https://cdn.example/demo.mp3",
            base_resp: { status_code: 0, status_msg: "success" },
        });

        const res = await cloneMiniMaxVoice(audioConfig, {
            model: "speech-2.6-hd",
            sampleResourceKey: "resource:audio-123",
            text: "欢迎体验站内音色复刻。",
            needNoiseReduction: true,
        });

        expect(requestResponseMock).toHaveBeenCalledWith(
            "/api/v1/tts/voices/clone",
            expect.objectContaining({
                method: "POST",
                headers: expect.objectContaining({
                    "Content-Type": "application/json",
                    "X-Model-Channel-ID": "ch-minimax",
                }),
            }),
        );
        const body = JSON.parse(String(requestResponseMock.mock.calls[0]?.[1]?.body || "{}"));
        expect(body).toEqual({
            model: "speech-2.6-hd",
            channelId: "ch-minimax",
            sampleResourceKey: "resource:audio-123",
            text: "欢迎体验站内音色复刻。",
            needNoiseReduction: true,
        });
        expect(res).toEqual({
            voiceId: "vc_cloned_001",
            demoAudio: "https://cdn.example/demo.mp3",
        });
    });

    test("前台逻辑模型模式下传 logicalModelId 且不传伪系统渠道 ID", async () => {
        requestResponseMock.mockResolvedValue({ ok: true });
        parseApiEnvelopeMock.mockResolvedValue({
            voice_id: "vc_logical_001",
            base_resp: { status_code: 0, status_msg: "success" },
        });
        const logicalAudioConfig: AiConfig = {
            ...defaultConfig,
            model: "speech-2.6-hd",
            audioModel: "speech-2.6-hd",
            audioChannelId: "logical",
            activeChannelId: "logical",
            publicChannels: [
                {
                    id: "logical",
                    name: "逻辑模型",
                    models: ["speech-2.6-hd"],
                    modelCosts: [
                        {
                            model: "speech-2.6-hd",
                            capability: "audio",
                            logicalModelId: "lm-minimax-audio",
                            protocol: "minimax-tts",
                        },
                    ],
                },
            ],
        };

        const res = await cloneMiniMaxVoice(logicalAudioConfig, {
            model: "speech-2.6-hd",
            sampleResourceKey: "resource:audio-456",
        });

        const headers = requestResponseMock.mock.calls[0]?.[1]?.headers as Record<string, string>;
        expect(headers["X-Model-Channel-ID"]).toBeUndefined();
        const body = JSON.parse(String(requestResponseMock.mock.calls[0]?.[1]?.body || "{}"));
        expect(body).toEqual({
            model: "speech-2.6-hd",
            logicalModelId: "lm-minimax-audio",
            sampleResourceKey: "resource:audio-456",
        });
        expect(res.voiceId).toBe("vc_logical_001");
    });

    test("上游 base_resp 非 0 时抛出明确中文错误", async () => {
        requestResponseMock.mockResolvedValue({ ok: true });
        parseApiEnvelopeMock.mockResolvedValue({
            base_resp: { status_code: 2013, status_msg: "invalid sample audio" },
        });

        await expect(
            cloneMiniMaxVoice(audioConfig, {
                model: "speech-2.6-hd",
                sampleResourceKey: "resource:audio-bad",
            }),
        ).rejects.toThrow("invalid sample audio");
    });
});
