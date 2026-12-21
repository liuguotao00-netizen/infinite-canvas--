"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { Button, Input, Modal, Tooltip, type InputRef } from "antd";
import { AudioLines, Check, Cpu, Film, Grid2X2, Image, Layers3, MessageSquare, Search, X } from "lucide-react";

import { toc } from "@lobehub/icons/es/toc";

import { cn } from "@/shared/lib/utils";
import { createModelLogoResolver } from "@/shared/lib/model-logo-id";
import { createModelLogoOption, MODEL_LOGO_CATEGORIES, MODEL_LOGO_FEATURED, type ModelLogoCategory } from "@/shared/lib/model-logo-catalog";
import { lobeIconLoaderIds, lobeIconLoaders, type LobeIconComponent } from "@/shared/lib/lobe-icon-loaders.generated";

const resolveIconId = createModelLogoResolver([...lobeIconLoaderIds]);
const iconRegistry = new Map<string, LobeIconComponent>();
const iconLoadPromises = new Map<string, { promise: Promise<LobeIconComponent | undefined> }>();
const iconOptions = toc
    .filter((item) => item.group === "model" || item.group === "provider" || item.group === "application")
    .map(createModelLogoOption)
    .filter((item) => Boolean(lobeIconLoaders[item.id]));

const logoFilters = [{ id: "all", label: "全部" } as const, ...MODEL_LOGO_CATEGORIES];
type ModelLogoFilter = ModelLogoCategory | "all";
const categoryIcons = { all: Layers3, image: Image, video: Film, llm: MessageSquare, audio: AudioLines, platform: Grid2X2 };
const pickerFocusClassName = "focus-visible:outline-2 focus-visible:outline-ring focus-visible:outline-offset-2";

function loadIcon(icon?: string) {
    if (!icon) return Promise.resolve(undefined);
    const cached = iconRegistry.get(icon);
    if (cached) return Promise.resolve(cached);
    const existing = iconLoadPromises.get(icon);
    if (existing) return existing.promise;
    const loader = lobeIconLoaders[icon];
    if (!loader) return Promise.resolve(undefined);
    const promise = loader().then((loaded) => {
        if (loaded) iconRegistry.set(icon, loaded);
        return loaded;
    });
    iconLoadPromises.set(icon, { promise });
    return promise;
}

export function ModelLogo({ icon: rawIcon, size = 18, className }: { icon?: string; size?: number; className?: string }) {
    const icon = resolveIconId(rawIcon);
    const [Icon, setIcon] = useState<LobeIconComponent | undefined>(() => (icon ? iconRegistry.get(icon) : undefined));
    useEffect(() => {
        let cancelled = false;
        setIcon(icon ? iconRegistry.get(icon) : undefined);
        if (!icon)
            return () => {
                cancelled = true;
            };
        void loadIcon(icon).then((loaded) => {
            if (!cancelled) setIcon(loaded);
        });
        return () => {
            cancelled = true;
        };
    }, [icon]);
    if (!Icon) return <Cpu className={cn("shrink-0 text-foreground/45", className)} size={size} aria-hidden />;
    return <Icon size={size} className={cn("shrink-0", className)} aria-hidden />;
}

export function ModelIconPicker({ value, onChange }: { value?: string; onChange?: (value: string) => void }) {
    const [open, setOpen] = useState(false);
    const [keyword, setKeyword] = useState("");
    const [category, setCategory] = useState<ModelLogoFilter>("all");
    const searchInputRef = useRef<InputRef>(null);
    const resultsRef = useRef<HTMLDivElement>(null);
    const query = keyword.trim().toLowerCase();

    useEffect(() => {
        if (resultsRef.current) resultsRef.current.scrollTop = 0;
    }, [category, query]);

    const filteredIcons = useMemo(() => {
        if (query) return iconOptions.filter((item) => item.searchText.includes(query));
        if (category === "all") return iconOptions;
        const featured = MODEL_LOGO_FEATURED[category];
        const rank = (id: string) => {
            const index = featured.indexOf(id);
            return index === -1 ? featured.length : index;
        };
        return iconOptions.filter((item) => item.categories.includes(category)).sort((a, b) => rank(a.id) - rank(b.id));
    }, [query, category]);

    const selectedId = resolveIconId(value);
    const selectedOption = iconOptions.find((item) => item.id === selectedId);
    const categoryLabel = logoFilters.find((item) => item.id === category)?.label;

    const close = () => setOpen(false);
    const clear = () => {
        onChange?.("");
        close();
    };

    return (
        <>
            <div className="flex h-8 w-full min-w-0 items-stretch rounded-md border border-border bg-background pointer-coarse:h-11">
                <button
                    type="button"
                    className={cn(
                        "flex h-full min-w-0 flex-1 items-center gap-2 rounded-md px-2 text-left text-sm transition-colors duration-150 hover:bg-muted motion-reduce:transition-none",
                        pickerFocusClassName,
                    )}
                    aria-label="选择模型 Logo"
                    aria-haspopup="dialog"
                    aria-expanded={open}
                    onClick={() => {
                        setKeyword("");
                        setCategory(selectedOption?.categories[0] ?? "all");
                        setOpen(true);
                    }}
                >
                    <ModelLogo icon={value} size={18} />
                    <span className="min-w-0 flex-1 truncate">{selectedOption?.label || value || "选择 Logo"}</span>
                </button>
                {value ? (
                    <button
                        type="button"
                        className={cn("mr-1 grid size-7 shrink-0 place-items-center rounded-sm text-muted-foreground hover:bg-muted", pickerFocusClassName)}
                        onClick={clear}
                        aria-label="清除 Logo"
                    >
                        <X size={12} aria-hidden />
                    </button>
                ) : null}
            </div>

            <Modal
                title={null}
                aria-label="选择模型 Logo"
                open={open}
                onCancel={close}
                width={640}
                centered
                closable={false}
                footer={null}
                destroyOnHidden
                styles={{
                    container: { padding: 0, overflow: "hidden" },
                    header: { display: "none" },
                    body: { padding: 0 },
                }}
                afterOpenChange={(visible) => {
                    if (visible) searchInputRef.current?.focus({ preventScroll: true });
                }}
            >
                <section className="text-foreground" aria-label="选择模型 Logo">
                    <header className="flex items-center justify-between gap-3 px-5 pt-4 pb-3">
                        <h2 className="m-0 text-base font-semibold">选择模型 Logo</h2>
                        <Button type="text" size="small" icon={<X size={16} aria-hidden />} onClick={close} aria-label="关闭 Logo 选择器" />
                    </header>
                    <div className="space-y-3 border-b border-border px-5 pb-3">
                        <Input
                            ref={searchInputRef}
                            prefix={<Search size={14} className="text-muted-foreground" aria-hidden />}
                            value={keyword}
                            onChange={(event) => setKeyword(event.target.value)}
                            placeholder="搜索模型 Logo"
                            aria-label="搜索全部模型 Logo"
                            allowClear
                        />
                        <nav className="flex flex-wrap gap-1.5" aria-label="Logo 分类">
                            {logoFilters.map((item) => {
                                const Icon = categoryIcons[item.id];
                                const active = query ? item.id === "all" : category === item.id;
                                return (
                                    <button
                                        key={item.id}
                                        type="button"
                                        className={cn(
                                            "inline-flex min-h-8 shrink-0 items-center gap-1.5 rounded-md border border-transparent px-2.5 py-1.5 text-xs text-muted-foreground transition-colors duration-150 hover:bg-muted hover:text-foreground motion-reduce:transition-none pointer-coarse:min-h-10",
                                            active && "border-border bg-accent text-accent-foreground",
                                            pickerFocusClassName,
                                        )}
                                        aria-pressed={active}
                                        onClick={() => {
                                            setCategory(item.id);
                                            setKeyword("");
                                        }}
                                    >
                                        <Icon size={14} className="shrink-0" aria-hidden />
                                        <span>{item.label}</span>
                                    </button>
                                );
                            })}
                        </nav>
                    </div>
                    <div
                        className="h-[min(400px,52dvh)] min-w-0 overflow-y-auto overscroll-contain p-4 [scrollbar-width:thin]"
                        ref={resultsRef}
                    >
                        <div className="mb-3 flex items-center justify-between gap-2 text-sm font-medium">
                            <span>{query ? "搜索结果" : categoryLabel}</span>
                            <span className="text-xs font-normal text-muted-foreground" role="status">
                                {query ? "全部分类 · " : ""}
                                {filteredIcons.length} 个 Logo
                            </span>
                        </div>
                        {filteredIcons.length ? (
                            <ul className="m-0 grid list-none grid-cols-5 gap-1.5 p-0 max-[520px]:grid-cols-4" aria-label={query ? "Logo 搜索结果" : `${categoryLabel} Logo`}>
                                {filteredIcons.map((item) => {
                                    const selected = selectedId === item.id;
                                    return (
                                        <li key={item.id} className="min-w-0">
                                            <Tooltip title={item.title} trigger={["hover", "focus"]}>
                                                <button
                                                    type="button"
                                                    aria-pressed={selected}
                                                    aria-label={`选择 ${item.label}`}
                                                    className={cn(
                                                        "relative flex w-full flex-col items-center justify-start gap-1 rounded-md border border-transparent px-1 py-2 transition-colors duration-150 hover:bg-muted aria-pressed:border-border aria-pressed:bg-accent aria-pressed:text-accent-foreground motion-reduce:transition-none",
                                                        pickerFocusClassName,
                                                    )}
                                                    onClick={() => {
                                                        onChange?.(item.id);
                                                        close();
                                                    }}
                                                >
                                                    <ModelLogo icon={item.id} size={22} />
                                                    <span className="line-clamp-2 w-full text-center text-xs leading-4 [overflow-wrap:anywhere]">{item.label}</span>
                                                    {selected ? <Check size={12} className="absolute top-1 right-1" aria-hidden /> : null}
                                                </button>
                                            </Tooltip>
                                        </li>
                                    );
                                })}
                            </ul>
                        ) : (
                            <div className="flex flex-col items-center gap-3 px-2 py-10 text-center text-xs text-muted-foreground [overflow-wrap:anywhere]">
                                <Search size={20} aria-hidden />
                                <span>未找到与“{keyword.trim()}”相关的 Logo</span>
                                <Button type="text" size="small" onClick={() => setKeyword("")}>
                                    清空搜索
                                </Button>
                            </div>
                        )}
                    </div>
                    <footer className="flex items-center justify-between gap-3 border-t border-border px-5 py-3 text-xs max-[520px]:flex-wrap max-[520px]:px-3">
                        <div className="flex min-w-0 flex-1 items-center gap-2">
                            <ModelLogo icon={value} size={16} />
                            <span className="shrink-0 text-muted-foreground">{value ? "当前" : "尚未设置 Logo"}</span>
                            {value ? <span className="min-w-0 flex-1 truncate">{selectedOption?.label || value}</span> : null}
                        </div>
                        <div className="flex min-w-0 shrink-0 items-center gap-2">
                            <span className="text-muted-foreground max-[520px]:hidden">单击图标即选用</span>
                            {value ? (
                                <Button type="text" size="small" onClick={clear}>
                                    清除 Logo
                                </Button>
                            ) : null}
                        </div>
                    </footer>
                </section>
            </Modal>
        </>
    );
}