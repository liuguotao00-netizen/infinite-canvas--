import { describe, expect, it } from "vitest";

import { defaultConfig } from "./model-config-pure";
import { parsePersistedAiConfig, serializePersistedAiConfig } from "./model-config-persist";

describe("shared/lib/model-config-persist（zod 硬切校验）", () => {
    it("剔除旧字段（含已下线 timeout / apiMode）且保留当前有效 vquality / videoSize", () => {
        const config = parsePersistedAiConfig({
            state: {
                config: {
                    model: "gpt-5.5",
                    vquality: "1080p",
                    videoSize: "16:9",
                    videoMode: "image_to_video",
                    timeout: "600",
                    apiMode: "images",
                    url: "https://local.example",
                    mimoVoiceDesignPrompt: "legacy",
                    legacyUnknown: 1,
                },
            },
        });
        expect(config.model).toBe("gpt-5.5");
        expect(config.vquality).toBe("1080p");
        expect(config.videoSize).toBe("16:9");
        expect(config.videoMode).toBe("image_to_video");
        expect("timeout" in config).toBe(false);
        expect("apiMode" in config).toBe(false);
        expect("mimoVoiceDesignPrompt" in config).toBe(false);
        expect("legacyUnknown" in config).toBe(false);
        const serialized = serializePersistedAiConfig(config);
        expect("timeout" in serialized).toBe(false);
        expect("apiMode" in serialized).toBe(false);
        expect("mimoVoiceDesignPrompt" in serialized).toBe(false);
    });

    it("不再兼容旧平铺 { config } 格式，仅接受 zustand persist 的 { state: { config } }", () => {
        const legacyFlat = parsePersistedAiConfig({
            config: {
                model: "legacy-flat-model",
                vquality: "1080p",
            },
        });
        expect(legacyFlat.model).toBe(defaultConfig.model);
        expect(legacyFlat.vquality).toBe(defaultConfig.vquality);
    });

    it("只按当前 schema 校验字符串字段，不做旧值过滤或回填", () => {
        const config = parsePersistedAiConfig({
            state: {
                config: {
                    vquality: "480",
                    videoMode: "normal",
                    videoSize: "1280x720",
                    model: "gpt-5.5",
                },
            },
        });
        expect(config.vquality).toBe("480");
        expect(config.videoMode).toBe("normal");
        expect(config.videoSize).toBe("1280x720");
        expect(config.model).toBe("gpt-5.5");
    });

    it("旧本地渠道字段被硬切丢弃且不会再序列化", () => {
        const config = parsePersistedAiConfig({
            state: {
                config: {
                    model: "gpt-5.5",
                    channelMode: "local",
                    baseUrl: "https://local.example",
                    apiKey: "sk-local-secret",
                    localChannels: [{ id: "local-1", name: "本地", baseUrl: "https://local.example", apiKey: "sk-local-secret", models: ["m"] }],
                },
            },
        });
        expect("localChannels" in config).toBe(false);
        expect("channelMode" in config).toBe(false);
        expect("baseUrl" in config).toBe(false);
        expect("apiKey" in config).toBe(false);
        const serialized = serializePersistedAiConfig(config);
        expect("localChannels" in serialized).toBe(false);
        expect("channelMode" in serialized).toBe(false);
        expect("baseUrl" in serialized).toBe(false);
        expect("apiKey" in serialized).toBe(false);
    });
});
