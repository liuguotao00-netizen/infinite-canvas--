import { describe, expect, test } from "vitest";

import type { PluginManifestView } from "@/shared/api/plugins";
import { getPluginDocumentation } from "./plugin-documentation";

describe("plugin-documentation", () => {
    test("兼容读取 manifest parameters/imageParameters 中的 binding 与 label 字段", () => {
        const manifest = {
            id: "demo-image-plugin",
            name: "演示图片协议插件",
            description: "用于验证 binding 与 label 回退解析",
            contributes: {
                providers: [
                    {
                        id: "demo-images",
                        label: "演示图片协议",
                        capabilities: ["image"],
                        imageParameters: [
                            {
                                name: "size",
                                type: "string",
                                required: true,
                                binding: "body.size",
                                label: "图片尺寸",
                            },
                            {
                                name: "quality",
                                type: "string",
                                required: false,
                                mapping: "body.quality",
                                description: "画面清晰度档位",
                            },
                        ],
                    },
                ],
            },
        } as unknown as PluginManifestView;

        const doc = getPluginDocumentation(manifest);
        expect(doc).toContain("| `size` | string | 是 | body.size | 图片尺寸 |");
        expect(doc).toContain("| `quality` | string | 否 | body.quality | 画面清晰度档位 |");
    });
});
