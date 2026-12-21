"use client";

import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";

import { bannerNoticeSurfaceCSS } from "@/shared/lib/announcements/banner-notice";
import { bannerTitleRunStyle, type BannerTitleRun } from "@/shared/lib/announcements/banner-title";

export function bannerAnnouncementBarStyle(noticeType?: string | null) {
    return { backgroundColor: bannerNoticeSurfaceCSS(noticeType) };
}

export function BannerAnnouncementLinkHint({ chevronClassName }: { chevronClassName?: string }) {
    return (
        <span className="flex shrink-0 items-center gap-1 text-xs font-semibold text-white">
            <span>详情</span>
            <ChevronRight className={chevronClassName || "size-3.5"} aria-hidden="true" />
        </span>
    );
}

/** 标题内 `[文字](https://…)` 渲染为超链接；点击需由外层 stopPropagation。 */
function renderTextWithLinks(text: string, keyPrefix: string): ReactNode[] {
    const pattern = /\[([^\]]+)\]\((https?:\/\/[^\s)]+|\/[^\s)]*)\)/g;
    const nodes: ReactNode[] = [];
    let lastIndex = 0;
    let match = pattern.exec(text);
    while (match) {
        if (match.index > lastIndex) nodes.push(text.slice(lastIndex, match.index));
        const href = match[2];
        const external = /^https?:\/\//i.test(href);
        nodes.push(
            <a
                key={`${keyPrefix}-${match.index}`}
                href={href}
                target={external ? "_blank" : undefined}
                rel={external ? "noopener noreferrer" : undefined}
                className="underline underline-offset-2"
                onClick={(event) => event.stopPropagation()}
            >
                {match[1]}
            </a>,
        );
        lastIndex = match.index + match[0].length;
        match = pattern.exec(text);
    }
    if (lastIndex < text.length) nodes.push(text.slice(lastIndex));
    return nodes;
}

export function BannerAnnouncementTitle({ runs, fallbackText }: { runs?: BannerTitleRun[] | null; fallbackText?: string }) {
    if (!runs || !runs.length) {
        return <>{renderTextWithLinks(fallbackText || "", "fallback")}</>;
    }
    return (
        <>
            {runs.map((run, index) => {
                const style = bannerTitleRunStyle(run);
                return (
                    <span key={`${index}:${run.text}`} style={style} className={!run.color ? "text-white" : undefined}>
                        {renderTextWithLinks(run.text, `run-${index}`)}
                    </span>
                );
            })}
        </>
    );
}
