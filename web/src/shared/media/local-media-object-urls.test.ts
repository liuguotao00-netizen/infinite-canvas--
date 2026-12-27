import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { setActiveUserScope } from "@/shared/lib/user-scope";
import {
    clearLocalMediaObjectUrls,
    localMediaSession,
    MAX_LOCAL_MEDIA_OBJECT_URLS,
    peekLocalMediaObjectUrl,
    storeLocalMediaObjectUrl,
} from "./local-media-object-urls";

describe("local-media-object-urls 有界 LRU", () => {
    let seq = 0;
    const revoked: string[] = [];

    beforeEach(() => {
        seq = 0;
        revoked.length = 0;
        setActiveUserScope("lru-user");
        clearLocalMediaObjectUrls();
        vi.spyOn(URL, "createObjectURL").mockImplementation(() => `blob:test-${++seq}`);
        vi.spyOn(URL, "revokeObjectURL").mockImplementation((url) => {
            revoked.push(url);
        });
    });

    afterEach(() => {
        clearLocalMediaObjectUrls();
        setActiveUserScope(null);
        vi.restoreAllMocks();
    });

    test("replace=true 时立即淘汰旧 Blob URL，超过 LRU 上限时淘汰最久未用条目", () => {
        const session = localMediaSession();
        const blob = new Blob(["a"], { type: "image/png" });
        const first = storeLocalMediaObjectUrl("image", "k0", blob, session);
        const replaced = storeLocalMediaObjectUrl("image", "k0", blob, session, { replace: true });
        expect(replaced).not.toBe(first);
        expect(revoked).toContain(first);

        // 写满上限 + 1，且访问一次 k0 使其刷新热度，最先淘汰的应是 k1 而非 k0
        const k1 = storeLocalMediaObjectUrl("image", "k1", blob, session);
        expect(peekLocalMediaObjectUrl("image", "k0")).toBe(replaced);
        for (let i = 2; i <= MAX_LOCAL_MEDIA_OBJECT_URLS; i += 1) {
            storeLocalMediaObjectUrl("image", `k${i}`, blob, session);
        }
        expect(revoked).toContain(k1);
        expect(peekLocalMediaObjectUrl("image", "k0")).toBe(replaced);
        expect(peekLocalMediaObjectUrl("image", "k1")).toBe("");
    });
});
