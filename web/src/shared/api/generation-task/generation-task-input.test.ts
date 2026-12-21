import { describe, expect, it } from "vitest";

import { defaultConfig } from "@/shared/lib/model-config-pure";
import { withTaskProvider } from "@/shared/api/generation-task/generation-task-input";

describe("withTaskProvider（系统渠道单轨）", () => {
    it("任务请求只携带系统渠道字段，不发送本地渠道凭据", () => {
        const config = {
            ...defaultConfig,
            model: "demo-model",
            imageChannelId: "channel-1",
            publicChannels: [{ id: "channel-1", name: "系统渠道", models: ["demo-model"] }],
        };
        const payload = withTaskProvider(config, "demo-model", {
            channelId: "legacy-channel",
            baseUrl: "https://local.example",
            apiKey: "sk-secret",
            secretKey: "secret",
            headers: { Authorization: "Bearer secret" },
            interfaceType: "openai-image",
            prompt: "hello",
        });
        expect(payload.channelId).toBe("channel-1");
        expect(payload.model).toBe("demo-model");
        expect(payload.prompt).toBe("hello");
        expect("baseUrl" in payload).toBe(false);
        expect("apiKey" in payload).toBe(false);
        expect("secretKey" in payload).toBe(false);
        expect("headers" in payload).toBe(false);
        expect("interfaceType" in payload).toBe(false);
        expect(JSON.stringify(payload)).not.toContain("sk-secret");
    });
});
