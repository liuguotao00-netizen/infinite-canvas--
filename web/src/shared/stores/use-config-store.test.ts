import { beforeEach, describe, expect, it } from "vitest";

import { useConfigStore } from "@/shared/stores/use-config-store";

describe("配置弹窗单一状态源", () => {
    beforeEach(() => {
        useConfigStore.setState({ configDialogOpen: false, shouldPromptContinue: false });
    });

    it("openConfigDialog 打开轻量模型配置弹窗并设置继续提示", () => {
        useConfigStore.getState().openConfigDialog(true);
        expect(useConfigStore.getState().configDialogOpen).toBe(true);
        expect(useConfigStore.getState().shouldPromptContinue).toBe(true);
    });

    it("setConfigDialogOpen 精确控制弹窗开关", () => {
        useConfigStore.getState().openConfigDialog(true);
        useConfigStore.getState().setConfigDialogOpen(false);
        expect(useConfigStore.getState().configDialogOpen).toBe(false);
        expect(useConfigStore.getState().shouldPromptContinue).toBe(true);

        useConfigStore.getState().setConfigDialogOpen(true);
        expect(useConfigStore.getState().configDialogOpen).toBe(true);
    });

    it("[B-D2] 异步 IndexedDB rehydrate 命中空库时保留 current.config，绝不用 defaultConfig 覆写已变更状态", async () => {
        const previousConfig = useConfigStore.getState().config;
        try {
            useConfigStore.getState().updateConfig("size", "16:9");
            useConfigStore.getState().updateConfig("imageModel", "custom-image-model");
            // 模拟空库 rehydrate（persist merge 收到 undefined 或空对象）
            const merge = useConfigStore.persist.getOptions().merge!;
            const mergedUndefined = merge(undefined, useConfigStore.getState());
            expect(mergedUndefined.config.size).toBe("16:9");
            expect(mergedUndefined.config.imageModel).toBe("custom-image-model");

            const mergedEmpty = merge({}, useConfigStore.getState());
            expect(mergedEmpty.config.size).toBe("16:9");
            expect(mergedEmpty.config.imageModel).toBe("custom-image-model");

            // 真实异步 rehydrate 跑完后也不得覆盖已变更状态
            await useConfigStore.persist.rehydrate();
            expect(useConfigStore.getState().config.size).toBe("16:9");
            expect(useConfigStore.getState().config.imageModel).toBe("custom-image-model");
        } finally {
            useConfigStore.setState({ config: previousConfig });
        }
    });

    it("[B-D2] merge 在持久化存在合法 config 时正确解析并剔除未知字段", () => {
        const merge = useConfigStore.persist.getOptions().merge!;
        const merged = merge(
            { config: { size: "9:16", imageModel: "restored-model", legacyUnknown: "drop-me" } },
            useConfigStore.getState(),
        );
        expect(merged.config.size).toBe("9:16");
        expect(merged.config.imageModel).toBe("restored-model");
        expect("legacyUnknown" in merged.config).toBe(false);
    });
});
