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
});
