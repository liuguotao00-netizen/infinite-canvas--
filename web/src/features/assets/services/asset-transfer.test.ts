import assert from "node:assert/strict";
import { test } from "vitest";

import { validateAssetPackage } from "./asset-transfer";

test("素材压缩包仅接受 v1 合同与合法资源条目", () => {
    const valid = validateAssetPackage({
        app: "mfncanvas",
        version: 1,
        exportedAt: "2026-01-01T00:00:00.000Z",
        assets: [],
        files: [{ storageKey: "image:user-1:abc", path: "files/image__user-1__abc.png", mimeType: "image/png", bytes: 12 }],
    });
    assert.equal(valid.version, 1);
    assert.equal(valid.files.length, 1);

    assert.throws(() => validateAssetPackage({ app: "mfncanvas", version: 2, assets: [], files: [] }), /版本不受支持/);
    assert.throws(() => validateAssetPackage({ app: "other", version: 1, assets: [], files: [] }), /版本不受支持/);
    assert.throws(
        () => validateAssetPackage({ app: "mfncanvas", version: 1, assets: [], files: [{ storageKey: "bad-key", path: "files/a.png", mimeType: "image/png", bytes: 1 }] }),
        /存储键无效/,
    );
    assert.throws(
        () => validateAssetPackage({ app: "mfncanvas", version: 1, assets: [], files: [{ storageKey: "image:user-1:abc", path: "../files/a.png", mimeType: "image/png", bytes: 1 }] }),
        /路径无效/,
    );
});
