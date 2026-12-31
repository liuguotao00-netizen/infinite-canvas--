import { afterEach, describe, expect, test, vi } from "vitest";

import { useUserStore } from "@/shared/stores/use-user-store";
import { resetKnowledgeStoreForAccountSwitch, useKnowledgeStore } from "./use-knowledge-store";

vi.mock("@/shared/api/knowledge", () => ({
    fetchUserKnowledgeSources: vi.fn(async () => ({ systemAvailable: true, systemCount: 1, items: [] })),
    fetchUserKnowledgeEntries: vi.fn(async () => []),
    createUserKnowledgeSource: vi.fn(),
    updateUserKnowledgeSource: vi.fn(),
    deleteUserKnowledgeSource: vi.fn(),
    createUserKnowledgeEntries: vi.fn(),
    updateUserKnowledgeEntry: vi.fn(),
    deleteUserKnowledgeEntry: vi.fn(),
}));

describe("useKnowledgeStore account isolation", () => {
    afterEach(() => {
        window.localStorage.clear();
        useUserStore.setState({ user: null });
    });

    test("切换账号或退出登录时清空 entriesBySource 并隔离 mountPrefs", async () => {
        useUserStore.setState({ user: { id: "u-alice" } as never });
        await useKnowledgeStore.getState().loadSources(true);
        useKnowledgeStore.setState({
            entriesBySource: {
                "src-a": [{ id: "e-1", title: "Alice私有规则" } as never],
            },
        });
        useKnowledgeStore.getState().togglePinnedSource("proj-1", "src-a");
        expect(useKnowledgeStore.getState().getMountPref("proj-1").pinnedSourceIds).toEqual(["src-a"]);

        // 切换为 Bob，不应看到 Alice 的 entriesBySource 与 mountPrefs
        useUserStore.setState({ user: { id: "u-bob" } as never });
        await useKnowledgeStore.getState().loadSources();
        expect(useKnowledgeStore.getState().entriesBySource).toEqual({});
        expect(useKnowledgeStore.getState().getMountPref("proj-1").pinnedSourceIds).toEqual([]);
    });

    test("多选 presets 支持 togglePreset、setPresets 清空回智能自动、addPresets 幂等并集增补并持久化到 v2 key", async () => {
        useUserStore.setState({ user: { id: "u-alice" } as never });
        await useKnowledgeStore.getState().loadSources(true);

        // 默认空数组 presets: [] 即代表「智能自动」
        expect(useKnowledgeStore.getState().getMountPref("proj-multi")).toEqual({
            autoSystem: true,
            presets: [],
            pinnedSourceIds: [],
        });

        // 乱序勾选仍按固定顺序稳定排列
        useKnowledgeStore.getState().togglePreset("proj-multi", "short_drama");
        useKnowledgeStore.getState().togglePreset("proj-multi", "ecommerce_main");
        expect(useKnowledgeStore.getState().getMountPref("proj-multi").presets).toEqual([
            "ecommerce_main",
            "short_drama",
        ]);

        // 即使此前关闭了 autoSystem，电商企划浮层调用 addPresets 也会自动开启 autoSystem 并做幂等并集增补，绝不覆盖已勾选的 short_drama 和 ecommerce_main
        useKnowledgeStore.getState().setAutoSystem("proj-multi", false);
        useKnowledgeStore.getState().addPresets("proj-multi", ["ecommerce_detail", "ecommerce_main"]);
        expect(useKnowledgeStore.getState().getMountPref("proj-multi")).toEqual({
            autoSystem: true,
            presets: ["ecommerce_main", "ecommerce_detail", "short_drama"],
            pinnedSourceIds: [],
        });

        // 再次点击已选场景仅取消该项，不影响其余已选场景
        useKnowledgeStore.getState().togglePreset("proj-multi", "short_drama");
        expect(useKnowledgeStore.getState().getMountPref("proj-multi").presets).toEqual([
            "ecommerce_main",
            "ecommerce_detail",
        ]);

        // 验证本地持久化使用 v2 key
        const persistedRaw = window.localStorage.getItem("mfncanvas:knowledge:mount-prefs:v2:u-alice");
        expect(persistedRaw).toBeTruthy();
        expect(JSON.parse(persistedRaw!)["proj-multi"].presets).toEqual(["ecommerce_main", "ecommerce_detail"]);

        // 点击「智能自动」调用 setPresets(projectId, []) 清空为智能自动
        useKnowledgeStore.getState().setPresets("proj-multi", []);
        expect(useKnowledgeStore.getState().getMountPref("proj-multi").presets).toEqual([]);
    });

    test("P1-30 resetKnowledgeStoreForAccountSwitch 立即清空知识库状态并隔离新旧账号 localStorage 偏好", async () => {
        useUserStore.setState({ user: { id: "u-alice" } as never });
        await useKnowledgeStore.getState().loadSources(true);
        useKnowledgeStore.getState().togglePinnedSource("proj-shared", "src-alice");
        expect(useKnowledgeStore.getState().getMountPref("proj-shared").pinnedSourceIds).toEqual(["src-alice"]);

        // 切号重置：先清空内存，再切换到 u-bob 作用域
        resetKnowledgeStoreForAccountSwitch();
        expect(useKnowledgeStore.getState().mountPrefs).toEqual({});

        useUserStore.setState({ user: { id: "u-bob" } as never });
        resetKnowledgeStoreForAccountSwitch("u-bob");
        expect(useKnowledgeStore.getState().getMountPref("proj-shared").pinnedSourceIds).toEqual([]);

        // Bob 写入偏好不会把 Alice 的 src-alice 串写进 Bob 的 key
        useKnowledgeStore.getState().togglePreset("proj-shared", "short_drama");
        const bobRaw = JSON.parse(window.localStorage.getItem("mfncanvas:knowledge:mount-prefs:v2:u-bob") || "{}");
        expect(bobRaw["proj-shared"].pinnedSourceIds).toEqual([]);
        expect(bobRaw["proj-shared"].presets).toEqual(["short_drama"]);
    });
});
