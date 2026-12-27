import { describe, expect, it } from "vitest";

import { emptyStorageSettings } from "./settings-constants";
import { normalizeStorageSettings } from "./settings-normalize";

describe("admin settings normalize", () => {
    it("allowPrivateProxy 默认 false，仅在服务端显式 true 时开启", () => {
        expect(emptyStorageSettings.allowPrivateProxy).toBe(false);
        expect(normalizeStorageSettings({}).allowPrivateProxy).toBe(false);
        expect(normalizeStorageSettings({ allowPrivateProxy: false }).allowPrivateProxy).toBe(false);
        expect(normalizeStorageSettings({ allowPrivateProxy: true }).allowPrivateProxy).toBe(true);
        expect(normalizeStorageSettings({ mode: "server_local" }).allowPrivateProxy).toBe(false);
    });

    it("存储设置规范化不再产生 testedAt 旧字段并保留 testTicket 草稿字段", () => {
        const storage = normalizeStorageSettings({
            mode: "server_local",
            providers: [{ id: "p1", name: "s3", vendor: "s3", type: "s3", endpoint: "https://s3.example.com", bucket: "b", testTicket: "ticket-1" } as never],
        });
        expect(storage.providers[0]?.testTicket).toBe("ticket-1");
        expect("testedAt" in (storage.providers[0] || {})).toBe(false);
        expect(storage.capacityLimitBytes).toBe(0);
    });

    it("对 volcengine、tencent、qiniu 不硬填 region=auto，对通用 s3 保持默认 auto", () => {
        const storage = normalizeStorageSettings({
            providers: [
                { vendor: "volcengine", type: "s3", region: "" } as never,
                { vendor: "tencent", type: "s3", region: "" } as never,
                { vendor: "qiniu", type: "s3", region: "" } as never,
                { vendor: "s3", type: "s3", region: "" } as never,
            ],
        });
        expect(storage.providers[0]?.region).toBe("");
        expect(storage.providers[1]?.region).toBe("");
        expect(storage.providers[2]?.region).toBe("");
        expect(storage.providers[3]?.region).toBe("auto");
    });
});
