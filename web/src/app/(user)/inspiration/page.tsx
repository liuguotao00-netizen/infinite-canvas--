"use client";

import { Search } from "lucide-react";
import { type UIEvent, useState } from "react";
import { Input, Segmented } from "antd";

import { PromptLibraryPanel } from "@/components/inspiration/prompt-library-panel";
import { AssetLibraryPanel } from "@/components/inspiration/asset-library-panel";
import { CreativeWorkflowWorkspace } from "@/components/workflows/creative-workflow-workspace";

export type InspirationSegment = "prompts" | "workflows" | "library";

const SHELL_CLASS = "mx-auto w-full max-w-7xl px-4 sm:px-6";

export default function InspirationPage() {
    const [segment, setSegment] = useState<InspirationSegment>("prompts");
    const [searchDraft, setSearchDraft] = useState("");
    const [searchKeyword, setSearchKeyword] = useState("");
    const [promptScrollHandler, setPromptScrollHandler] = useState<((event: UIEvent<HTMLDivElement>) => void) | null>(null);

    const applySearch = (value: string) => {
        const next = value.trim();
        setSearchKeyword(next);
    };

    return (
        <div className="flex h-full flex-col overflow-hidden bg-background text-zinc-950 dark:text-zinc-50">
            <div
                className="hover-scrollbar min-h-0 flex-1 overflow-y-auto bg-background bg-[radial-gradient(#e5e7eb_1px,transparent_1px)] [background-size:16px_16px] dark:bg-[radial-gradient(rgba(245,245,244,.16)_1px,transparent_1px)]"
                onScroll={(event) => {
                    if (segment === "prompts") promptScrollHandler?.(event);
                }}
            >
                <div className={`${SHELL_CLASS} flex flex-col gap-4 py-6`}>
                    <div className="flex justify-center">
                        <Segmented<InspirationSegment>
                            value={segment}
                            options={[
                                { label: "提示词", value: "prompts" },
                                { label: "工作流", value: "workflows" },
                                { label: "素材库", value: "library" },
                            ]}
                            onChange={setSegment}
                        />
                    </div>
                    <div className="mx-auto w-full max-w-2xl">
                        <Input
                            size="large"
                            allowClear
                            className="w-full"
                            prefix={<Search className="size-4 text-zinc-400" />}
                            value={searchDraft}
                            placeholder="搜索提示词、工作流或素材库，按 Enter"
                            onChange={(event) => {
                                const value = event.target.value;
                                setSearchDraft(value);
                                if (!value) applySearch("");
                            }}
                            onPressEnter={() => applySearch(searchDraft)}
                        />
                    </div>

                    {segment === "prompts" ? (
                        <PromptLibraryPanel keyword={searchKeyword} registerScrollHandler={setPromptScrollHandler} />
                    ) : segment === "workflows" ? (
                        <CreativeWorkflowWorkspace
                            inspirationLayout
                            embedded
                            catalogScope="inspiration-browse"
                            searchQuery={searchKeyword}
                            defaultCatalog="official"
                        />
                    ) : (
                        <AssetLibraryPanel keyword={searchKeyword} embedded />
                    )}
                </div>
            </div>
        </div>
    );
}