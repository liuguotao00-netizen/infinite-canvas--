import { afterEach, describe, expect, test, vi } from "vitest";

import { useUserStore } from "@/shared/stores/use-user-store";
import { useKnowledgeStore } from "./use-knowledge-store";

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
});
