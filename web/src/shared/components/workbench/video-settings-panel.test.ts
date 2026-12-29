import assert from "node:assert/strict";
import { test } from "vitest";

import { videoResolutionLabel } from "./contract-video-settings-panel";

test("videoResolutionLabel 不重复添加 p 后缀", () => {
    assert.equal(videoResolutionLabel("720p"), "720p");
    assert.equal(videoResolutionLabel("1080P"), "1080p");
    assert.equal(videoResolutionLabel("2k"), "2k");
    assert.equal(videoResolutionLabel("720"), "720p");
});
