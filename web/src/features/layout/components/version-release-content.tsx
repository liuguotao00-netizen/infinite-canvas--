import { RefreshCw } from "lucide-react";

import { useVersionCheck } from "@/features/layout/hooks/use-version-check";
import { APP_VERSION } from "@/shared/constant/env";
import { cn } from "@/shared/lib/utils";

function typeBadgeClass(type: string) {
    if (type === "新增") return "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400";
    if (type === "修复") return "bg-rose-500/10 text-rose-700 dark:text-rose-400";
    if (type === "调整") return "bg-sky-500/10 text-sky-700 dark:text-sky-400";
    if (type === "文档") return "bg-zinc-200/80 text-zinc-700 dark:bg-zinc-800 dark:text-zinc-300";
    return "bg-zinc-100 text-zinc-600 dark:bg-zinc-800 dark:text-zinc-400";
}

function getReleaseTitle(version: string) {
    return version === "Unreleased" ? "未发布" : version;
}

function renderReleaseContent(content: string) {
    return content.split(/(`[^`]+`)/g).map((part, index) => {
        if (part.startsWith("`") && part.endsWith("`")) {
            return (
                <code
                    key={index}
                    className="rounded border border-zinc-200/80 bg-white px-1.5 py-0.5 font-mono text-[12px] text-zinc-800 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-200"
                >
                    {part.slice(1, -1)}
                </code>
            );
        }
        return part;
    });
}

/** 紧凑分组风更新日志：顶部精简版本状态条 + 按版本分组的变更记录。 */
export function VersionReleaseContent() {
    const { latestVersion, releases, checking, checkLatestRelease } = useVersionCheck();

    return (
        <div className="space-y-5">
            <div className="flex flex-wrap items-center justify-between gap-3 px-1">
                <span className="inline-flex items-center gap-1.5 text-xs text-zinc-500 dark:text-zinc-400">
                    <span className="size-1.5 rounded-full bg-emerald-500" />
                    <span>当前版本</span>
                    <span className="font-mono font-medium text-zinc-900 dark:text-zinc-100">{APP_VERSION}</span>
                    {latestVersion === APP_VERSION ? (
                        <span className="text-zinc-400 dark:text-zinc-500">· 已是最新</span>
                    ) : (
                        <span>· 最新 {latestVersion}</span>
                    )}
                </span>
                <button
                    type="button"
                    disabled={checking}
                    onClick={() => void checkLatestRelease(true)}
                    className="inline-flex cursor-pointer items-center gap-1.5 !bg-transparent px-1 py-0.5 text-xs font-medium !text-zinc-500 transition-colors hover:!text-zinc-950 disabled:opacity-50 dark:!text-zinc-400 dark:hover:!text-zinc-100"
                >
                    <RefreshCw className={cn("size-3.5", checking && "animate-spin")} />
                    <span>{checking ? "检查中…" : "检查更新"}</span>
                </button>
            </div>

            <div className="space-y-5">
                {releases.map((release) => {
                    const isCurrent = release.version === APP_VERSION;
                    const isLatest = release.version === latestVersion;
                    return (
                        <section key={release.version}>
                            <div className="mb-2 flex items-center justify-between gap-2 px-1">
                                <div className="flex items-center gap-2">
                                    <span className="font-mono text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                                        {getReleaseTitle(release.version)}
                                    </span>
                                    {isCurrent ? (
                                        <span className="rounded bg-zinc-900 px-1.5 py-0.5 text-[10px] font-medium leading-none text-white dark:bg-zinc-100 dark:text-zinc-900">
                                            当前
                                        </span>
                                    ) : isLatest ? (
                                        <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium leading-none text-emerald-700 dark:text-emerald-400">
                                            最新
                                        </span>
                                    ) : null}
                                </div>
                                {release.date ? (
                                    <time className="font-mono text-[11px] text-zinc-400 dark:text-zinc-500">
                                        {release.date}
                                    </time>
                                ) : null}
                            </div>

                            <ul className="m-0 list-none divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/75 bg-zinc-50/55 p-0 dark:divide-zinc-800/70 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                                {release.items.map((item, index) => (
                                    <li
                                        key={`${release.version}-${index}`}
                                        className="flex items-start gap-3 px-4 py-3 text-[13.5px] leading-6 text-zinc-700 dark:text-zinc-300"
                                    >
                                        <span
                                            className={cn(
                                                "mt-1 inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[11px] font-medium leading-none",
                                                typeBadgeClass(item.type),
                                            )}
                                        >
                                            {item.type}
                                        </span>
                                        <span className="min-w-0 flex-1">{renderReleaseContent(item.content)}</span>
                                    </li>
                                ))}
                            </ul>
                        </section>
                    );
                })}
            </div>
        </div>
    );
}
