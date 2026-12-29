import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";
import type { CanvasNodeMetadata, CanvasNodeType } from "@/shared/types/canvas";
import { scopedLocalStorage } from "@/shared/lib/user-scope";

type CanvasUiStore = {
    generationDefaults: Partial<Record<CanvasNodeType.Image | CanvasNodeType.Video, Pick<CanvasNodeMetadata, "quality" | "size" | "vquality">>>;
    editingProjectId: string | null;
    editingProjectTitle: string;
    selectedProjectIds: string[];
    deleteProjectIds: string[];
    startEditingProject: (id: string, title: string) => void;
    setEditingProjectTitle: (title: string) => void;
    stopEditingProject: () => void;
    toggleSelectedProjectId: (id: string, selected: boolean) => void;
    setSelectedProjectIds: (ids: string[]) => void;
    setDeleteProjectIds: (ids: string[]) => void;
    removeSelectedProjectIds: (ids: string[]) => void;
};

export const useCanvasUiStore = create<CanvasUiStore>()(persist((set) => ({
    generationDefaults: {},
    editingProjectId: null,
    editingProjectTitle: "",
    selectedProjectIds: [],
    deleteProjectIds: [],
    startEditingProject: (editingProjectId, editingProjectTitle) => set({ editingProjectId, editingProjectTitle }),
    setEditingProjectTitle: (editingProjectTitle) => set({ editingProjectTitle }),
    stopEditingProject: () => set({ editingProjectId: null }),
    toggleSelectedProjectId: (id, selected) => set((state) => ({ selectedProjectIds: selected ? [...new Set([...state.selectedProjectIds, id])] : state.selectedProjectIds.filter((item) => item !== id) })),
    setSelectedProjectIds: (ids) => set({ selectedProjectIds: [...new Set(ids)] }),
    setDeleteProjectIds: (deleteProjectIds) => set({ deleteProjectIds }),
    removeSelectedProjectIds: (ids) => set((state) => ({ selectedProjectIds: state.selectedProjectIds.filter((id) => !ids.includes(id)) })),
}), {
    name: "mfncanvas:canvas_ui_store",
    // 画布业务生成偏好按账号 scope 隔离持久化，不写入未隔离的全局 localStorage。
    storage: createJSONStorage(() => scopedLocalStorage),
    partialize: (state) => ({ generationDefaults: state.generationDefaults }),
}));
