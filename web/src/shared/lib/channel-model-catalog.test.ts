import { describe, expect, test } from "vitest";

import { mergeFetchedChannelModelCosts } from "@/shared/lib/channel-model-catalog";

describe("mergeFetchedChannelModelCosts", () => {
    test("writes capability from modelType without assigning protocol on new models", () => {
        const costs = mergeFetchedChannelModelCosts({ modelCosts: [] }, [{ id: "img-1", modelType: "image", displayName: "Image One" }]);
        expect(costs).toEqual([{ model: "img-1", capability: "image", protocol: "", displayName: "Image One" }]);
    });

    test("preserves existing protocol and does not overwrite capability profile", () => {
        const existing = [{ model: "video-x", capability: "video", protocol: "gemini-veo", capabilityConfig: { version: 1, video: { resolutions: ["1440p"] } } }];
        const costs = mergeFetchedChannelModelCosts({ modelCosts: existing }, [{ id: "video-x", modelType: "video" }]);
        expect(costs[0]?.protocol).toBe("gemini-veo");
        expect(costs[0]?.capabilityConfig).toEqual(existing[0]!.capabilityConfig);
    });
});