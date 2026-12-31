/**
 * 锚点卡（角色卡 / 商品卡）统一全出血双栏 Studio 弹窗骨架（L3 纯 UI）：
 * - 左栏：沉浸式海报视觉舞台（模糊氛围底 + 居中主视觉 + 左上极简眉标 + 底部渐变标题与状态胶囊）；
 * - 右栏：等分主导航 Tab + 无框柔和分组表单区 + 极简固定底栏（卡库保存与确认）。
 * 严守 features/assets 零 canvas 依赖，兼容浅/深色主题。
 */
import { useRef, type KeyboardEvent, type ReactNode } from "react";
import { BookmarkPlus, RefreshCw, X } from "lucide-react";
import { Button, Modal } from "antd";

import { cn } from "@/shared/lib/utils";

export type StudioTabOption<T extends string> = {
    value: T;
    label: string;
    icon: ReactNode;
    badge?: ReactNode;
};

type AnchorCardStudioModalProps = {
    open: boolean;
    ariaLabel: string;
    readOnly?: boolean;
    saving?: boolean;
    savingToLibrary?: boolean;
    syncingFromLibrary?: boolean;
    sourceCardId?: string;
    sourceCardRevision?: number;
    remoteRevision?: number;
    librarySaveLabel?: string;
    /** fixed：常驻固定底栏（商品卡/新建模式）；dirty-slide：影策风仅在 dirty 时底部滑出保存条。 */
    footerMode?: "fixed" | "dirty-slide";
    dirty?: boolean;
    dirtyHint?: string;
    submitLabel?: string;
    onRevert?: () => void;
    onClose: () => void;
    onSubmit?: () => void | Promise<void>;
    onSaveToLibrary?: () => void | Promise<void>;
    onSyncFromLibrary?: () => void | Promise<void>;
    stage: ReactNode;
    tabs: ReactNode;
    children: ReactNode;
};

/** 全出血双栏 Studio 弹窗容器：彻底消除标准 Modal 的层层套框感，突出左舞台右分流工作区。 */
export function AnchorCardStudioModal({
    open,
    ariaLabel,
    readOnly = false,
    saving = false,
    savingToLibrary = false,
    syncingFromLibrary = false,
    sourceCardId,
    sourceCardRevision,
    remoteRevision,
    librarySaveLabel,
    footerMode = "fixed",
    dirty = false,
    dirtyHint = "资料有改动，保存后生效",
    submitLabel = "保存应用",
    onRevert,
    onClose,
    onSubmit,
    onSaveToLibrary,
    onSyncFromLibrary,
    stage,
    tabs,
    children,
}: AnchorCardStudioModalProps) {
    const hasRemoteUpdate = Boolean(sourceCardId && remoteRevision && sourceCardRevision && remoteRevision > sourceCardRevision);
    const busy = saving || savingToLibrary;

    return (
        <Modal
            open={open}
            centered
            title={null}
            footer={null}
            closable={false}
            destroyOnHidden
            width="min(1080px, calc(100vw - 32px))"
            onCancel={onClose}
            maskClosable={!busy}
            styles={{
                container: { padding: 0, overflow: "hidden", borderRadius: 16 },
                body: { padding: 0 },
            }}
            modalRender={(node) => <div data-canvas-no-zoom>{node}</div>}
        >
            <div
                role="region"
                aria-label={ariaLabel}
                data-canvas-no-zoom
                className="relative grid h-[min(740px,calc(100dvh-48px))] min-h-0 grid-rows-[minmax(220px,36vh)_minmax(0,1fr)] overflow-hidden bg-white text-zinc-900 dark:bg-[#16161a] dark:text-zinc-100 md:grid-cols-[minmax(340px,0.9fr)_minmax(440px,1.15fr)] md:grid-rows-1"
            >
                {/* 右上极简关闭按钮（与右侧 Tab 顶栏对齐，预留 pr-14 避免重叠） */}
                <button
                    type="button"
                    aria-label="关闭"
                    disabled={busy}
                    onClick={onClose}
                    className="absolute right-3.5 top-3.5 z-20 grid size-8 cursor-pointer place-items-center rounded-lg border-0 bg-transparent text-zinc-400 transition-colors hover:bg-zinc-900/6 hover:text-zinc-900 disabled:opacity-40 dark:text-zinc-500 dark:hover:bg-white/10 dark:hover:text-zinc-100"
                >
                    <X className="size-4" />
                </button>

                {/* 左栏：沉浸式海报视觉舞台 */}
                {stage}

                {/* 右栏：顶部 Tab 导航 + 独立滚动表单区 + 极简固定底栏 */}
                <section className="flex min-h-0 flex-col bg-white dark:bg-[#16161a]">
                    {tabs}

                    {hasRemoteUpdate ? (
                        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-blue-200/70 bg-blue-50/70 px-6 py-2 text-xs text-blue-800 dark:border-blue-900/60 dark:bg-blue-950/35 dark:text-blue-200">
                            <span>
                                关联卡库已更新至 <strong>v{remoteRevision}</strong>（当前快照 v{sourceCardRevision}）
                            </span>
                            {!readOnly && onSyncFromLibrary ? (
                                <Button
                                    size="small"
                                    type="primary"
                                    icon={<RefreshCw className="size-3" />}
                                    loading={syncingFromLibrary}
                                    onClick={() => void onSyncFromLibrary()}
                                >
                                    同步最新
                                </Button>
                            ) : null}
                        </div>
                    ) : null}

                    <div className="min-h-0 flex-1 overflow-y-auto px-7 pb-8 pt-6">{children}</div>

                    {footerMode === "dirty-slide" ? (
                        <footer
                            className={cn(
                                "grid shrink-0 transition-[grid-template-rows] duration-200 ease-out motion-reduce:transition-none",
                                !readOnly && dirty ? "grid-rows-[1fr]" : "grid-rows-[0fr]",
                            )}
                            aria-hidden={readOnly || !dirty}
                        >
                            <div className="overflow-hidden">
                                <div className="flex items-center justify-between gap-3 border-t border-zinc-200/80 px-7 py-3.5 dark:border-zinc-800/90">
                                    <span className="text-xs text-zinc-400 dark:text-zinc-500">{dirtyHint}</span>
                                    <div className="flex items-center gap-2">
                                        {onRevert ? (
                                            <Button
                                                type="text"
                                                size="small"
                                                tabIndex={dirty ? 0 : -1}
                                                disabled={busy}
                                                onClick={onRevert}
                                            >
                                                还原
                                            </Button>
                                        ) : null}
                                        {onSubmit ? (
                                            <Button
                                                size="small"
                                                type="primary"
                                                tabIndex={dirty ? 0 : -1}
                                                loading={saving}
                                                disabled={savingToLibrary}
                                                onClick={() => void onSubmit()}
                                            >
                                                {submitLabel}
                                            </Button>
                                        ) : null}
                                    </div>
                                </div>
                            </div>
                        </footer>
                    ) : (
                        <footer className="flex shrink-0 items-center justify-between gap-3 border-t border-zinc-200/80 px-6 py-3.5 dark:border-zinc-800/90">
                            <div className="flex items-center gap-1.5">
                                {!readOnly && onSaveToLibrary ? (
                                    <Button
                                        size="small"
                                        icon={<BookmarkPlus className="size-3.5" />}
                                        loading={savingToLibrary}
                                        disabled={saving}
                                        onClick={() => void onSaveToLibrary()}
                                    >
                                        {librarySaveLabel || (sourceCardId ? "更新卡库" : "存入卡库")}
                                    </Button>
                                ) : null}
                            </div>

                            <div className="flex items-center gap-2">
                                <Button size="small" onClick={onClose} disabled={busy}>
                                    {readOnly ? "关闭" : "取消"}
                                </Button>
                                {!readOnly && onSubmit ? (
                                    <Button size="small" type="primary" loading={saving} disabled={savingToLibrary} onClick={() => void onSubmit()}>
                                        {submitLabel}
                                    </Button>
                                ) : null}
                            </div>
                        </footer>
                    )}
                </section>
            </div>
        </Modal>
    );
}

/** 影策同款三等分顶部 Tab 导航：带图标、可选微标与底部激活指示条，支持左右方向键切换。 */
export function StudioTabs<T extends string>({
    value,
    options,
    ariaLabel,
    onChange,
}: {
    value: T;
    options: ReadonlyArray<StudioTabOption<T>>;
    ariaLabel: string;
    onChange: (next: T) => void;
}) {
    const refs = useRef<Array<HTMLButtonElement | null>>([]);
    const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
        event.preventDefault();
        const index = options.findIndex((item) => item.value === value);
        const next = (index + (event.key === "ArrowRight" ? 1 : options.length - 1)) % options.length;
        onChange(options[next].value);
        refs.current[next]?.focus();
    };

    return (
        <div
            role="tablist"
            aria-label={ariaLabel}
            onKeyDown={onKeyDown}
            className="grid shrink-0 border-b border-zinc-200/80 pl-3 pr-14 pt-2 dark:border-zinc-800/90"
            style={{ gridTemplateColumns: `repeat(${options.length}, minmax(0, 1fr))` }}
        >
            {options.map((item, index) => {
                const active = item.value === value;
                return (
                    <button
                        key={item.value}
                        ref={(el) => {
                            refs.current[index] = el;
                        }}
                        type="button"
                        role="tab"
                        aria-selected={active}
                        tabIndex={active ? 0 : -1}
                        onClick={() => onChange(item.value)}
                        className={cn(
                            "relative flex h-12 cursor-pointer items-center justify-center gap-1.5 rounded-t-lg border-0 bg-transparent text-[13px] outline-none transition-colors duration-150 [&_svg]:size-4",
                            active
                                ? "font-semibold text-zinc-900 dark:text-zinc-50"
                                : "font-medium text-zinc-500 hover:bg-zinc-900/[0.03] hover:text-zinc-800 dark:text-zinc-400 dark:hover:bg-white/[0.04] dark:hover:text-zinc-200",
                        )}
                    >
                        {item.icon}
                        <span>{item.label}</span>
                        {item.badge}
                        <span
                            aria-hidden
                            className={cn(
                                "absolute inset-x-5 -bottom-px h-[2.5px] rounded-full bg-zinc-900 transition-opacity duration-200 dark:bg-zinc-100",
                                active ? "opacity-100" : "opacity-0",
                            )}
                        />
                    </button>
                );
            })}
        </div>
    );
}

/** 极简表单分组：清晰可读的分段标题 + 细延展线，无套盒边框。 */
export function StudioSection({ title, extra, children }: { title: string; extra?: ReactNode; children: ReactNode }) {
    return (
        <fieldset className="m-0 space-y-3.5 border-0 p-0">
            <legend className="mb-3 flex w-full items-center gap-3 p-0 text-[14px] font-semibold text-zinc-900 dark:text-zinc-100">
                <span className="shrink-0">{title}</span>
                <span className="h-px flex-1 bg-zinc-200/85 dark:bg-zinc-800" />
                {extra ? <span className="shrink-0 text-xs font-normal">{extra}</span> : null}
            </legend>
            {children}
        </fieldset>
    );
}

/** 统一柔和字段容器（默认单列或整行跨两列）。 */
export function StudioField({
    label,
    required,
    wide = true,
    extra,
    children,
}: {
    label: string;
    required?: boolean;
    wide?: boolean;
    extra?: ReactNode;
    children: ReactNode;
}) {
    return (
        <div className={wide ? "col-span-2" : "col-span-2 sm:col-span-1"}>
            <div className="mb-1.5 flex items-center justify-between gap-2 text-xs text-zinc-500 dark:text-zinc-400">
                <span>
                    {label}
                    {required ? <span className="ml-0.5 text-red-500">*</span> : null}
                </span>
                {extra}
            </div>
            {children}
        </div>
    );
}
