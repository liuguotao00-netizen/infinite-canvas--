import assert from "node:assert/strict";
import { test } from "vitest";

import { clearAllUploadPreviews, registerUploadPreview, releaseUploadPreview, uploadPreviewUrl } from "./canvas-upload-preview";

test("upload preview stays in memory and is released", () => {
    const created: string[] = [];
    const revoked: string[] = [];
    const originalCreate = URL.createObjectURL;
    const originalRevoke = URL.revokeObjectURL;
    URL.createObjectURL = () => {
        const url = `blob:preview-${created.length + 1}`;
        created.push(url);
        return url;
    };
    URL.revokeObjectURL = (url) => {
        revoked.push(String(url));
    };
    try {
        const file = new Blob(["image"], { type: "image/png" });
        const url = registerUploadPreview("node-1", file);
        assert.equal(url.startsWith("blob:"), true);
        assert.equal(uploadPreviewUrl("node-1"), url);
        releaseUploadPreview("node-1");
        assert.equal(uploadPreviewUrl("node-1"), "");
        assert.deepEqual(revoked, [url]);

        const url2 = registerUploadPreview("node-2", new Blob(["v"], { type: "video/mp4" }));
        const url3 = registerUploadPreview("node-3", new Blob(["v"], { type: "video/mp4" }));
        clearAllUploadPreviews();
        assert.equal(uploadPreviewUrl("node-2"), "");
        assert.equal(uploadPreviewUrl("node-3"), "");
        assert.deepEqual(revoked, [url, url2, url3]);
    } finally {
        URL.createObjectURL = originalCreate;
        URL.revokeObjectURL = originalRevoke;
    }
});
