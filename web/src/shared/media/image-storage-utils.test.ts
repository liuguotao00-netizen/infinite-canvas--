import { expect, test } from "vitest";

import { collectImageStorageKeys } from "./image-storage-utils";

test("资源键收集器识别历史前后快照、字段槽位、任务与剪贴板中的嵌套资源键", () => {
    const history = {
        past: [{
            nodes: [
                { id: "deleted", metadata: { content: "https://cdn.example/old.png", storageKey: "image:u1:deleted" } },
            ],
            fields: [{ path: "metadata.references", before: { present: true, value: "image:u1:field" } }],
        }],
        future: [{
            nodes: [{ id: "restored", after: { metadata: { mediaVersions: [{ media: { storageKey: "resource:restored" } }] } } }],
        }],
    };
    const tasks = [{ result: { outputs: [{ storageKey: "resource:task-out" }] } }];
    const clipboardNodes = [{ id: "pasted", metadata: { storageKey: "image:u1:pasted", content: "blob:local" } }];
    const keys = collectImageStorageKeys([history, tasks, clipboardNodes]);
    expect([...keys].sort()).toEqual([
        "image:u1:deleted",
        "image:u1:field",
        "image:u1:pasted",
        "resource:restored",
        "resource:task-out",
    ]);
});

test("资源键收集器识别 URL 映射并把普通文本正文排除在资源引用之外", () => {
    const captured = new Map<string, string>();
    const keys = collectImageStorageKeys(
        [
            { metadata: { storageKey: "image:u1:a", content: "https://cdn.example/signed-a.png" } },
            { metadata: { content: "普通文本 image:not-a-key 与 https://cdn.example/plain.png" } },
        ],
        new Set<string>(),
        new Map([["https://cdn.example/signed-b.png", "image:u1:b"]]),
        captured,
    );
    expect(keys.has("image:u1:a")).toBe(true);
    expect(keys.has("image:u1:b")).toBe(false);
    expect(captured.get("https://cdn.example/signed-a.png")).toBe("image:u1:a");
    const withKnownUrl = collectImageStorageKeys("https://cdn.example/signed-b.png", new Set<string>(), new Map([["https://cdn.example/signed-b.png", "image:u1:b"]]));
    expect(withKnownUrl.has("image:u1:b")).toBe(true);
    expect(keys.has("image:not-a-key")).toBe(false);
});
