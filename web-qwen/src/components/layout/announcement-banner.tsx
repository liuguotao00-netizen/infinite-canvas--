"use client";

import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Carousel, type GetRef } from "antd";
import { Megaphone, X } from "lucide-react";

import { useConfigStore } from "@/stores/use-config-store";

const DISMISSED_KEY_PREFIX = "mfncanvas:announcement-dismissed:";

function hashString(value: string) {
    let hash = 0;
    for (let index = 0; index < value.length; index += 1) {
        hash = (hash * 31 + value.charCodeAt(index)) | 0;
    }
    return (hash >>> 0).toString(36);
}

// 公告内容支持 [文字](链接) 写法，链接会被渲染为新窗口打开的超链接。
function renderAnnouncementContent(content: string): ReactNode[] {
    const pattern = /\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g;
    const nodes: ReactNode[] = [];
    let lastIndex = 0;
    let match = pattern.exec(content);
    while (match) {
        if (match.index > lastIndex) nodes.push(content.slice(lastIndex, match.index));
        nodes.push(
            <a key={`${match.index}-${match[2]}`} href={match[2]} target="_blank" rel="noopener" className="underline!">
                {match[1]}
            </a>,
        );
        lastIndex = match.index + match[0].length;
        match = pattern.exec(content);
    }
    if (lastIndex < content.length) nodes.push(content.slice(lastIndex));
    return nodes;
}

export function AnnouncementBanner() {
    const announcements = useConfigStore((state) => state.publicSettings?.site?.announcements);
    const items = useMemo(
        () => (announcements || []).filter((item) => item.enabled !== false && item.content.trim()),
        [announcements],
    );
    const dismissedKey = useMemo(
        () => `${DISMISSED_KEY_PREFIX}${hashString(items.map((item) => item.content).join("\n"))}`,
        [items],
    );
    const [visible, setVisible] = useState(false);
    const [slide, setSlide] = useState({ index: 0, direction: "right" });
    const [paused, setPaused] = useState(false);
    const carouselRef = useRef<GetRef<typeof Carousel>>(null);

    useEffect(() => {
        if (!items.length) {
            setVisible(false);
            return;
        }
        try {
            setVisible(localStorage.getItem(dismissedKey) !== "1");
        } catch {
            setVisible(true);
        }
    }, [dismissedKey, items.length]);

    if (!visible || !items.length) return null;

    return (
        <section
            aria-label="站点公告"
            className="relative min-h-12 w-full shrink-0 bg-sky-100 text-foreground dark:bg-neutral-700"
            onMouseEnter={() => setPaused(true)}
            onMouseLeave={() => setPaused(false)}
            onFocus={() => setPaused(true)}
            onBlur={() => setPaused(false)}
        >
            <Carousel
                ref={carouselRef}
                autoplay={items.length > 1 && !paused}
                autoplaySpeed={5000}
                effect="fade"
                speed={0}
                beforeChange={(_, next) => setSlide((current) => current.index === next ? current : { index: next, direction: "right" })}
                adaptiveHeight
                dots={false}
                rootClassName="isolate"
            >
                {items.map((item, index) => (
                    <div key={index}>
                        <div className={`flex min-h-12 items-center justify-center gap-2 px-12 py-2 text-center text-sm duration-300 in-[.slick-active]:animate-in in-[.slick-active]:fade-in sm:text-base ${slide.direction === "left" ? "in-[.slick-active]:slide-in-from-left-2" : "in-[.slick-active]:slide-in-from-right-2"}`}>
                            <span className="min-w-0 break-words font-medium leading-[1.6] [&_a]:whitespace-nowrap [&_svg]:mr-2 [&_svg]:inline-block [&_svg]:size-[18px] [&_svg]:align-middle [&_svg]:-translate-y-[2.5px]">
                                <Megaphone />
                                {renderAnnouncementContent(item.content)}
                            </span>
                        </div>
                    </div>
                ))}
            </Carousel>
            {items.length > 1 && (
                <div aria-label="选择公告" className="group/indicators absolute bottom-px left-1/2 flex max-w-40 -translate-x-1/2">
                    {items.map((_, index) => (
                        <button
                            key={index}
                            type="button"
                            aria-label={`显示第 ${index + 1} 条公告`}
                            aria-current={slide.index === index ? true : undefined}
                            className={`group/item flex h-2.5 shrink cursor-pointer items-end justify-center rounded-sm px-1 pb-0.5 transition-[width] duration-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring ${slide.index === index ? "w-9" : "w-5"}`}
                            onClick={() => {
                                if (index === slide.index) return;
                                setSlide({ index, direction: index < slide.index ? "left" : "right" });
                                carouselRef.current?.goTo(index);
                            }}
                        >
                            <span className={`h-0.5 w-full rounded-full transition-[height,background-color] duration-150 group-hover/indicators:h-1.5 ${slide.index === index ? "bg-foreground" : "bg-foreground/20 group-hover/item:bg-foreground/50"}`} />
                        </button>
                    ))}
                </div>
            )}
            <button
                type="button"
                aria-label="关闭公告"
                className="absolute right-2 top-1/2 -translate-y-1/2 cursor-pointer rounded-md p-1.5 hover:bg-foreground/10 sm:right-4"
                onClick={() => {
                    setVisible(false);
                    try {
                        localStorage.setItem(dismissedKey, "1");
                    } catch {}
                }}
            >
                <X className="size-4" />
            </button>
        </section>
    );
}
