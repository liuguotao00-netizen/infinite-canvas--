import { describe, expect, it } from "vitest";

import { emptySettings } from "./settings-constants";
import { normalizePrivateSetting, normalizeSettings } from "./settings-normalize";

describe("admin settings normalize", () => {
    it("allowPrivateProxy 默认 false，仅在服务端显式 true 时开启", () => {
        expect(emptySettings.private.storage.allowPrivateProxy).toBe(false);
        expect(normalizePrivateSetting({}).storage.allowPrivateProxy).toBe(false);
        expect(normalizePrivateSetting({ storage: { allowPrivateProxy: false } as never }).storage.allowPrivateProxy).toBe(false);
        expect(normalizePrivateSetting({ storage: { allowPrivateProxy: true } as never }).storage.allowPrivateProxy).toBe(true);

        const normalized = normalizeSettings({ private: { storage: { mode: "server_local" } } } as never);
        expect(normalized.private.storage.allowPrivateProxy).toBe(false);
    });

    it("存储设置规范化不再产生 testedAt 旧字段并保留 testTicket 草稿字段", () => {
        const storage = normalizePrivateSetting({
            storage: {
                mode: "server_local",
                providers: [{ id: "p1", name: "s3", vendor: "s3", type: "s3", endpoint: "https://s3.example.com", bucket: "b", testTicket: "ticket-1" } as never],
            } as never,
        }).storage;
        expect(storage.providers[0]?.testTicket).toBe("ticket-1");
        expect("testedAt" in (storage.providers[0] || {})).toBe(false);
    });
});
