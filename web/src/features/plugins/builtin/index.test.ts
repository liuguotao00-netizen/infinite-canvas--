import { describe, expect, it } from "vitest";

import { getRegisteredPlugin, listRegisteredPlugins, registerBuiltinPlugins } from "@/features/plugins";

describe("内置插件显式注册", () => {
    it("registerBuiltinPlugins 注册 3 个内置插件且幂等", () => {
        registerBuiltinPlugins();
        registerBuiltinPlugins();
        const ids = listRegisteredPlugins().map((plugin) => plugin.manifest.id);
        expect(ids).toEqual(expect.arrayContaining(["eagle-asset-connector", "prompt-optimizer", "runninghub-workflow-provider"]));
        expect(new Set(ids).size).toBe(ids.length);
        expect(getRegisteredPlugin("runninghub-workflow-provider")?.manifest.surfaces).toEqual(["node"]);
        expect(getRegisteredPlugin("runninghub-workflow-provider")?.manifest.documentation).not.toContain("插件设置中可以打开完整的 RunningHub 配置页");
    });
});
