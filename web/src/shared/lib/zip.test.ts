import assert from "node:assert/strict";
import { test } from "vitest";

import { assertSafeZipPath, assertZipEntrySize, createZip, readZip, readZipEntry } from "./zip";

test("ZIP 路径校验拒绝越界与非法段", () => {
    assertSafeZipPath("projects/p1/files/image.png");
    assert.throws(() => assertSafeZipPath("../secret.txt"), /路径无效/);
    assert.throws(() => assertSafeZipPath("files/../secret.txt"), /路径无效/);
    assert.throws(() => assertSafeZipPath("/etc/passwd"), /路径无效/);
    assert.throws(() => assertSafeZipPath("files\\a.png"), /路径无效/);
});

test("ZIP 读写往返且缺失条目显式报错", async () => {
    const zipBlob = await createZip([{ name: "assets.json", data: "{}" }]);
    const zip = await readZip(zipBlob);
    assert.equal(await readZipEntry(zip, "assets.json").text(), "{}");
    assert.throws(() => readZipEntry(zip, "files/missing.png"), /缺少资源/);
    const entry = await readZipEntry(zip, "assets.json");
    assertZipEntrySize("assets.json", 2, entry);
    assert.throws(() => assertZipEntrySize("assets.json", 99, entry), /大小不一致/);
});

test("ZIP 导出/导入限制条目数与总大小", async () => {
    await assert.rejects(
        createZip([{ name: "a.txt", data: "1" }, { name: "b.txt", data: "2" }, { name: "c.txt", data: "3" }], { maxEntries: 2 }),
        /条目数超过上限/,
    );
    await assert.rejects(createZip([{ name: "a.txt", data: "123456" }], { maxTotalBytes: 3 }), /总大小超过上限/);
    const zipBlob = await createZip([{ name: "a.txt", data: "1" }, { name: "b.txt", data: "2" }, { name: "c.txt", data: "3" }]);
    await assert.rejects(readZip(zipBlob, { maxEntries: 2 }), /条目数超过上限/);
    await assert.rejects(readZip(zipBlob, { maxTotalBytes: 2 }), /解压总大小超过上限/);
    await assert.rejects(readZip(zipBlob, { maxFileBytes: 5 }), /文件过大/);
});
