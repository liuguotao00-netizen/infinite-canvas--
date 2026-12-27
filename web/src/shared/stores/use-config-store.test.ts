import { beforeEach, describe, expect, it } from "vitest";

import { useAccountCenterStore } from "@/shared/stores/use-account-center-store";
import { useConfigStore } from "@/shared/stores/use-config-store";

describe("配置弹窗单一状态源", () => {
    beforeEach(() => {
        useAccountCenterStore.setState({ open: false, section: "overview" });
        useConfigStore.setState({ shouldPromptContinue: false });
    });

    it("openConfigDialog 直接打开账户中心 preferences 分区并设置继续提示", () => {
        useConfigStore.getState().openConfigDialog(true);
        const account = useAccountCenterStore.getState();
        expect(account.open).toBe(true);
        expect(account.section).toBe("preferences");
        expect(useConfigStore.getState().shouldPromptContinue).toBe(true);
        expect("isConfigOpen" in useConfigStore.getState()).toBe(false);
    });

    it("setConfigDialogOpen(false) 只关闭偏好分区，不影响其他分区", () => {
        useConfigStore.getState().openConfigDialog(true);
        useConfigStore.getState().setConfigDialogOpen(false);
        expect(useAccountCenterStore.getState().open).toBe(false);
        expect(useConfigStore.getState().shouldPromptContinue).toBe(true);

        useAccountCenterStore.getState().openAccountCenter("billing");
        useConfigStore.getState().setConfigDialogOpen(false);
        expect(useAccountCenterStore.getState().open).toBe(true);
        expect(useAccountCenterStore.getState().section).toBe("billing");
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
