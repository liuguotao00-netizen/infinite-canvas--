import { ChevronDown, Search, SlidersHorizontal } from "lucide-react";
import { type UIEvent, useEffect, useState } from "react";
import { Input } from "antd";

import { AssetLibraryPanel, PromptLibraryPanel } from "@/features/inspiration";
import { CreativeWorkflowWorkspace } from "@/features/workflows";
import { cn } from "@/shared/lib/utils";

export type InspirationSegment = "prompts" | "workflows" | "library";

const SEGMENTS: Array<{ label: string; value: InspirationSegment }> = [
    { label: "提示词", value: "prompts" },
    { label: "工作流", value: "workflows" },
    { label: "素材库", value: "library" },
];

export default function InspirationPage() {
    const [segment, setSegment] = useState<InspirationSegment>("prompts");
    const [searchDraft, setSearchDraft] = useState("");
    const [searchKeyword, setSearchKeyword] = useState("");
    const [filtersOpen, setFiltersOpen] = useState(false);
    const [filterCount, setFilterCount] = useState(0);
    const [promptScrollHandler, setPromptScrollHandler] = useState<((event: UIEvent<HTMLDivElement>) => void) | null>(
        null,
    );

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setSearchKeyword(searchDraft.trim());
        }, 260);
        return () => window.clearTimeout(timer);
    }, [searchDraft]);

    const handleSegmentChange = (next: InspirationSegment) => {
        if (next === segment) return;
        setSegment(next);
        setFiltersOpen(false);
        setFilterCount(0);
    };

    const supportsFilterDrawer = segment === "prompts" || segment === "library";

    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-zinc-950 dark:text-zinc-50">
            <div
                className="hover-scrollbar min-h-0 flex-1 overflow-y-auto bg-background"
                onScroll={(event) => {
                    if (segment === "prompts") promptScrollHandler?.(event);
                }}
            >
                <div className="mx-auto flex w-full max-w-7xl flex-col gap-5 px-4 py-6 sm:px-6">
                    {/* 单行顶部工具栏：左极简分段器 + 右紧凑搜索与折叠筛选 */}
                    <header className="flex flex-wrap items-center justify-between gap-3">
                        <nav
                            className="inline-flex items-center gap-0.5 rounded-lg bg-zinc-100 p-0.5 dark:bg-zinc-900"
                            aria-label="灵感频道"
                        >
                            {SEGMENTS.map((item) => {
                                const active = segment === item.value;
                                return (
                                    <button
                                        key={item.value}
                                        type="button"
                                        aria-pressed={active}
                                        className={cn(
                                            "h-7 cursor-pointer rounded-md border-0 px-3 text-[13px] transition-colors",
                                            active
                                                ? "!bg-white font-medium !text-zinc-900 shadow-xs dark:!bg-zinc-800 dark:!text-zinc-100"
                                                : "!bg-transparent !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                                        )}
                                        onClick={() => handleSegmentChange(item.value)}
                                    >
                                        {item.label}
                                    </button>
                                );
                            })}
                        </nav>

                        <div className="flex w-full flex-wrap items-center justify-end gap-2 sm:w-auto">
                            <div className="w-full sm:w-64">
                                <Input
                                    allowClear
                                    prefix={<Search className="size-3.5 text-zinc-400" />}
                                    value={searchDraft}
                                    placeholder="搜索提示词、工作流或素材..."
                                    onChange={(event) => setSearchDraft(event.target.value)}
                                    onPressEnter={() => setSearchKeyword(searchDraft.trim())}
                                />
                            </div>
                            {supportsFilterDrawer ? (
                                <button
                                    type="button"
                                    aria-expanded={filtersOpen}
                                    className={cn(
                                        "inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-[13px] transition-colors",
                                        filtersOpen || filterCount > 0
                                            ? "border-zinc-300 !bg-zinc-100 font-medium !text-zinc-900 dark:border-zinc-700 dark:!bg-zinc-800 dark:!text-zinc-100"
                                            : "border-zinc-200 !bg-transparent !text-zinc-600 hover:!bg-zinc-100/70 hover:!text-zinc-900 dark:border-zinc-800 dark:!text-zinc-400 dark:hover:!bg-zinc-800/60 dark:hover:!text-zinc-100",
                                    )}
                                    onClick={() => setFiltersOpen((open) => !open)}
                                >
                                    <SlidersHorizontal className="size-3.5" />
                                    <span>筛选{filterCount > 0 ? ` · ${filterCount}` : ""}</span>
                                    <ChevronDown
                                        className={cn("size-3.5 transition-transform", filtersOpen && "rotate-180")}
                                    />
                                </button>
                            ) : null}
                        </div>
                    </header>

                    {segment === "prompts" ? (
                        <PromptLibraryPanel
                            keyword={searchKeyword}
                            filtersOpen={filtersOpen}
                            onFilterCountChange={setFilterCount}
                            registerScrollHandler={setPromptScrollHandler}
                        />
                    ) : segment === "workflows" ? (
                        <CreativeWorkflowWorkspace
                            inspirationLayout
                            embedded
                            catalogScope="inspiration-browse"
                            searchQuery={searchKeyword}
                            defaultCatalog="official"
                        />
                    ) : (
                        <AssetLibraryPanel
                            keyword={searchKeyword}
                            embedded
                            filtersOpen={filtersOpen}
                            onFilterCountChange={setFilterCount}
                        />
                    )}
                </div>
            </div>
        </div>
    );
}
