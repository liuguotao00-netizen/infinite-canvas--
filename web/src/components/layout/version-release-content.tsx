"use client";

import { Tag, Timeline } from "antd";

import { APP_VERSION } from "@/constant/env";
import { useVersionCheck } from "@/hooks/use-version-check";

function getTagColor(type: string) {
    if (type === "新增") return "green";
    if (type === "修复") return "red";
    if (type === "调整") return "blue";
    if (type === "文档") return "purple";
    return "default";
}

function getReleaseTitle(version: string) {
    return version === "Unreleased" ? "未发布" : version;
}

function renderReleaseContent(content: string) {
    return content.split(/(`[^`]+`)/g).map((part, index) => {
        if (part.startsWith("`") && part.endsWith("`")) {
            return (
                <code key={index} className="rounded border border-stone-200 bg-stone-100 px-1 py-0.5 font-mono text-[12px] text-stone-800 dark:border-stone-700 dark:bg-stone-900 dark:text-stone-200">
                    {part.slice(1, -1)}
                </code>
            );
        }
        return part;
    });
}

export function VersionReleaseContent() {
    const { latestVersion, releases, checking, checkLatestRelease } = useVersionCheck();

    return (
        <div>
            <div className="mb-4">
                <div className="text-base font-semibold text-stone-950 dark:text-stone-100">版本说明</div>
                <div className="mt-1 text-xs text-stone-500">当前版本与更新记录</div>
            </div>
            <div className="mb-5 grid grid-cols-2 gap-3">
                <div className="rounded-lg border border-stone-200 p-3 dark:border-stone-800">
                    <div className="text-xs text-stone-500 dark:text-stone-400">当前版本</div>
                    <div className="mt-1 text-base font-semibold text-stone-950 dark:text-stone-100">{APP_VERSION}</div>
                </div>
                <div className="rounded-lg border border-stone-200 p-3 dark:border-stone-800">
                    <div className="flex items-center justify-between gap-3">
                        <div className="text-xs text-stone-500 dark:text-stone-400">最新版本</div>
                        <button
                            type="button"
                            className="cursor-pointer bg-transparent p-0 text-[11px] font-normal text-stone-400 underline-offset-2 transition hover:text-stone-700 hover:underline dark:text-stone-500 dark:hover:text-stone-300"
                            onClick={() => void checkLatestRelease(true)}
                        >
                            {checking ? "检查中..." : "检查更新"}
                        </button>
                    </div>
                    <div className="mt-1 text-base font-semibold text-stone-950 dark:text-stone-100">{latestVersion}</div>
                </div>
            </div>
            <Timeline
                items={releases.map((release) => ({
                    content: (
                        <div>
                            <div className="flex flex-wrap items-center gap-2">
                                <span className="text-sm font-semibold text-stone-950 dark:text-stone-100">{getReleaseTitle(release.version)}</span>
                                <span className="text-xs text-stone-500 dark:text-stone-400">{release.date}</span>
                                <div className="flex min-w-0 items-center gap-1.5">
                                    {release.version === latestVersion ? <Tag color="green">最新</Tag> : null}
                                    {release.version === APP_VERSION ? <Tag>当前</Tag> : null}
                                </div>
                            </div>
                            <div className="mt-2 space-y-1.5">
                                {release.items.map((item, index) => (
                                    <div key={`${release.version}-${index}`} className="flex items-start gap-2 text-sm leading-6 text-stone-700 dark:text-stone-300">
                                        <Tag color={getTagColor(item.type)} className="m-0 mt-0.5 shrink-0 whitespace-nowrap">
                                            {item.type}
                                        </Tag>
                                        <span className="min-w-0 flex-1">{renderReleaseContent(item.content)}</span>
                                    </div>
                                ))}
                            </div>
                        </div>
                    ),
                }))}
            />
        </div>
    );
}
