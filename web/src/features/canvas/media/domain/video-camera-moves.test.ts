import { describe, expect, test } from "vitest";

import { hasCameraMoveInPrompt, toggleCameraMoveInPrompt, VIDEO_CAMERA_MOVE_PRESETS } from "./video-camera-moves";

describe("video-camera-moves L1 纯域", () => {
    test("支持空提示词注入、已有提示词无缝拼接与幂等移除", () => {
        const snippet = VIDEO_CAMERA_MOVE_PRESETS[0]!.snippet;
        const added = toggleCameraMoveInPrompt("", snippet);
        expect(added).toBe(snippet);
        expect(hasCameraMoveInPrompt(added, snippet)).toBe(true);

        const appended = toggleCameraMoveInPrompt("雨夜霓虹街头", snippet);
        expect(appended).toBe(`雨夜霓虹街头，${snippet}`);

        const removed = toggleCameraMoveInPrompt(appended, snippet);
        expect(removed).toBe("雨夜霓虹街头");
        expect(hasCameraMoveInPrompt(removed, snippet)).toBe(false);
    });
});
