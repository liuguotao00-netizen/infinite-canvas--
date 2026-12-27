import { describe, expect, test } from "vitest";

import { emptyAdminImageCapability } from "./image-capability-defaults";
import { imageCapabilityFromRecord, imageResponseFormatDefault, patchImageResponseFormat } from "./image-capability-bridge";

describe("image responseFormat object contract", () => {
    test("读取 { supported, default } 对象中的默认响应格式", () => {
        const root = {
            image: {
                ...emptyAdminImageCapability(),
                responseFormat: { supported: true, default: "b64_json" },
            },
        };
        expect(imageResponseFormatDefault(root)).toBe("b64_json");
        expect(imageCapabilityFromRecord(root)?.responseFormat).toEqual({ supported: true, default: "b64_json" });
    });

    test("未配置 responseFormat 时回落 auto 且不改写对象合同", () => {
        const root = { image: { ...emptyAdminImageCapability(), responseFormat: { supported: false } } };
        expect(imageResponseFormatDefault(root)).toBe("auto");
        const next = patchImageResponseFormat(root, "auto");
        const image = next.image as Record<string, unknown>;
        expect(image.responseFormat).toEqual({ supported: false, default: "auto" });
        expect(imageResponseFormatDefault(next)).toBe("auto");
    });

    test("选择具体格式时写入对象并启用 supported，二次回读保持对象结构且保留其他字段", () => {
        const root: Record<string, unknown> = {
            version: 1,
            image: {
                ...emptyAdminImageCapability(),
                maxOutputs: 4,
                responseFormat: { supported: false, default: "auto" },
            },
        };
        const next = patchImageResponseFormat(root, "url");
        const image = next.image as Record<string, unknown>;
        expect(image.responseFormat).toEqual({ supported: true, default: "url" });
        expect(image.maxOutputs).toBe(4);
        expect(typeof image.responseFormat).toBe("object");
        expect((next as Record<string, unknown>).version).toBe(1);
        expect(imageResponseFormatDefault(next)).toBe("url");
        expect(imageCapabilityFromRecord(next)?.responseFormat).toEqual({ supported: true, default: "url" });

        // 再次写入（模拟保存后重新打开编辑并二次保存）保持对象合同。
        const second = patchImageResponseFormat(next, "b64_json");
        expect((second.image as Record<string, unknown>).responseFormat).toEqual({ supported: true, default: "b64_json" });
        expect(imageResponseFormatDefault(second)).toBe("b64_json");
    });

    test("已启用 supported 时切回 auto 保留启用状态", () => {
        const root = { image: { ...emptyAdminImageCapability(), responseFormat: { supported: true, default: "url" } } };
        const next = patchImageResponseFormat(root, "auto");
        expect((next.image as Record<string, unknown>).responseFormat).toEqual({ supported: true, default: "auto" });
    });
});
