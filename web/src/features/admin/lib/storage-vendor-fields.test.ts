import { describe, expect, test } from "vitest";

import type { AdminPrivateStorageSettings, AdminStorageProvider } from "@/features/admin/services";
import { applyStorageVendorSelection } from "./storage-vendor";
import { validateStorageDraft } from "./storage-vendor-fields";

function storageSettings(provider: AdminStorageProvider): AdminPrivateStorageSettings {
    return {
        mode: "oss",
        serverPublicBaseUrl: "",
        allowPrivateProxy: false,
        localOffloadBudgetBytes: 0,
        offloadEnabled: true,
        providers: [provider],
        capacityCheck: { enabled: false, cron: "0 */6 * * *" },
        capacityLimitBytes: 0,
    };
}

describe("volcengine TOS preset", () => {
    test("默认预设与后端官方 TOS Endpoint 一致", () => {
        const providers = applyStorageVendorSelection([], "volcengine");
        expect(providers).toHaveLength(1);
        expect(providers[0].endpoint).toBe("https://tos-cn-beijing.volces.com");
        expect(providers[0].region).toBe("cn-beijing");
    });

    test("接受官方原生 TOS Endpoint 并拒绝旧 tos-s3 兼容域名", () => {
        const [preset] = applyStorageVendorSelection([], "volcengine");
        const base: AdminStorageProvider = {
            ...preset,
            bucket: "media",
            accessKeyId: "AKID",
            secretAccessKey: "SECRET",
        };
        expect(validateStorageDraft(storageSettings(base), "volcengine")).toBe("");
        expect(validateStorageDraft(storageSettings({ ...base, endpoint: "https://tos-s3-cn-beijing.volces.com" }), "volcengine")).toContain("tos-<地域>.volces.com");
    });
});
