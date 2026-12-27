import { expect, test } from "vitest";
import { replaceOrAppendAssetReference } from "./asset-reference-insert";

test("素材引用按稳定资源身份去重替换：同素材原位更新保留顺序与 ID，新素材追加", () => {
    const original = [
        { id: "ref-1", storageKey: "resource:a", assetId: "asset-a", name: "旧 A" },
        { id: "ref-2", storageKey: "resource:b", assetId: "asset-b", name: "B" },
    ];
    const replaced = replaceOrAppendAssetReference(original, { id: "new", storageKey: "resource:a?sig=2", assetId: "asset-a", name: "新 A" });
    expect(replaced.map((item) => item.id)).toEqual(["ref-1", "ref-2"]);
    expect(replaced[0].name).toBe("新 A");
    const appended = replaceOrAppendAssetReference(replaced, { id: "ref-3", storageKey: "resource:c", assetId: "asset-c", name: "C" });
    expect(appended.map((item) => item.id)).toEqual(["ref-1", "ref-2", "ref-3"]);
});
