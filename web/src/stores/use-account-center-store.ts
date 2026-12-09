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

type AccountCenterStore = {
    open: boolean;
    section: AccountCenterSection;
    shortcutsHandler: (() => void) | null;
    openAccountCenter: (section?: AccountCenterSection) => void;
    closeAccountCenter: () => void;
    setSection: (section: AccountCenterSection) => void;
    setShortcutsHandler: (handler: (() => void) | null) => void;
};

export const useAccountCenterStore = create<AccountCenterStore>((set) => ({
    open: false,
    section: "overview",
    shortcutsHandler: null,
    openAccountCenter: (section = "overview") => set({ open: true, section }),
    closeAccountCenter: () => set({ open: false }),
    setSection: (section) => set({ section }),
    setShortcutsHandler: (shortcutsHandler) => set({ shortcutsHandler }),
}));
