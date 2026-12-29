import { useState } from "react";

import { AgentMemoryPane } from "@/shared/components/agent-memory/agent-memory-pane";
import { AgentProfileEditor } from "@/shared/components/agent-memory/agent-profile-editor";
import { cn } from "@/shared/lib/utils";
import { useUserStore } from "@/shared/stores/use-user-store";

type MemoryTab = "entries" | "profile";

const MEMORY_TABS: Array<{ key: MemoryTab; label: string }> = [
    { key: "entries", label: "记忆条目" },
    { key: "profile", label: "长期偏好" },
];

/** 独立个人中心 Agent 记忆页：通过页内轻 Tab 清晰拆分「记忆条目」与「长期偏好档案」。 */
export function AccountMemoryView() {
    const user = useUserStore((state) => state.user);
    const [activeTab, setActiveTab] = useState<MemoryTab>("entries");

    if (!user) return null;

    return (
        <div className="space-y-5">
            <div
                role="tablist"
                aria-label="Agent 记忆分类"
                className="inline-flex rounded-lg bg-zinc-100/90 p-0.5 dark:bg-zinc-900"
            >
                {MEMORY_TABS.map((tab) => {
                    const active = activeTab === tab.key;
                    return (
                        <button
                            key={tab.key}
                            type="button"
                            role="tab"
                            aria-selected={active}
                            onClick={() => setActiveTab(tab.key)}
                            className={cn(
                                "h-7 rounded-md px-3 text-xs font-medium transition-colors",
                                active
                                    ? "!bg-white !text-zinc-950 shadow-[0_1px_2px_rgba(0,0,0,0.06)] dark:!bg-zinc-800 dark:!text-zinc-50"
                                    : "!bg-transparent !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                            )}
                        >
                            {tab.label}
                        </button>
                    );
                })}
            </div>

            {activeTab === "entries" ? (
                <AgentMemoryPane userId={user.id} active />
            ) : (
                <AgentProfileEditor userId={user.id} scope="user" title="我的长期偏好" active />
            )}
        </div>
    );
}
