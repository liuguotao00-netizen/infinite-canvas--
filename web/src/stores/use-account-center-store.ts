import { create } from "zustand";

export type AccountCenterSection =
    | "overview"
    | "sessions"
    | "preferences"
    | "appearance"
    | "version"
    | "billing"
    | "recharge"
    | "shortcuts"
    | "admin";

export type AccountRechargeTab = "credits" | "storage" | "membership";

type AccountCenterStore = {
    open: boolean;
    section: AccountCenterSection;
    rechargeTab: AccountRechargeTab;
    rechargeEntry: number;
    shortcutsHandler: (() => void) | null;
    openAccountCenter: (section?: AccountCenterSection, rechargeTab?: AccountRechargeTab) => void;
    closeAccountCenter: () => void;
    setSection: (section: AccountCenterSection, rechargeTab?: AccountRechargeTab) => void;
    setShortcutsHandler: (handler: (() => void) | null) => void;
};

export const useAccountCenterStore = create<AccountCenterStore>((set) => ({
    open: false,
    section: "overview",
    rechargeTab: "credits",
    rechargeEntry: 0,
    shortcutsHandler: null,
    openAccountCenter: (section = "overview", rechargeTab) =>
        set((state) => ({
            open: true,
            section,
            rechargeTab: section === "recharge" ? rechargeTab ?? "credits" : state.rechargeTab,
            rechargeEntry: section === "recharge" ? state.rechargeEntry + 1 : state.rechargeEntry,
        })),
    closeAccountCenter: () => set({ open: false }),
    setSection: (section, rechargeTab) =>
        set((state) => ({
            section,
            rechargeTab: section === "recharge" ? rechargeTab ?? "credits" : state.rechargeTab,
            rechargeEntry: section === "recharge" ? state.rechargeEntry + 1 : state.rechargeEntry,
        })),
    setShortcutsHandler: (shortcutsHandler) => set({ shortcutsHandler }),
}));
