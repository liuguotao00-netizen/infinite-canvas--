import { useMemo, useState, type ReactNode } from "react";
import { FileText, Image as ImageIcon, Music2, Video as VideoIcon, X } from "lucide-react";

import { ContractVideoSettingsPanel, videoResolutionLabel, videoSecondsLabel, videoSizeLabel, type VideoSettingKey } from "@/shared/components/workbench/contract-video-settings-panel";
import { ResourceImage } from "@/shared/components/media/resource-media";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";
import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { catalogVideoCapability, videoSupportsFrameReferences } from "@/shared/lib/catalog-capability";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { configIncludesModelCapability, type AiConfig } from "@/shared/lib/model-config-pure";
import { normalizeFrameSlotRef } from "@/features/canvas/generation/domain/node-input-expansion";
import type { CanvasNodeMetadata } from "@/shared/types/canvas";
import { CanvasSettingsPopover, type CanvasSettingsPlacement } from "./canvas-settings-popover";

export type CanvasVideoFrameOption = { nodeId: string; slotId?: string; label: string; previewUrl?: string; storageKey?: string };
export type CanvasVideoResourceOption = {
    nodeId: string;
    slotId?: string;
    audioSlot?: "character-voice";
    kind: "text" | "image" | "video" | "audio" | "character";
    label: string;
    previewUrl?: string;
    storageKey?: string;
    text?: string;
};

/** 仅用于下拉框选项高亮的瞬态键（绝不写入持久化 metadata）。 */
export function frameOptionSelectionKey(option: { nodeId: string; slotId?: string }): string {
    return option.slotId ? `${option.nodeId}#${option.slotId}` : option.nodeId;
}

/** 根据持久化 (nodeId, slotId) 定位当前匹配的首尾帧选项。 */
export function findMatchedFrameOption(
    options: readonly CanvasVideoFrameOption[],
    rawNodeId?: string,
    explicitSlotId?: string,
): CanvasVideoFrameOption | undefined {
    const parsed = normalizeFrameSlotRef(rawNodeId, explicitSlotId);
    if (!parsed) return undefined;
    if (parsed.slotId) {
        const exact = options.find((item) => item.nodeId === parsed.nodeId && item.slotId === parsed.slotId);
        if (exact) return exact;
    }
    return options.find((item) => item.nodeId === parsed.nodeId);
}

type CanvasVideoSettingsPopoverProps = {
    config: AiConfig;
    operation?: string;
    onConfigChange: (key: VideoSettingKey | "videoCharacterOrientation", value: string) => void;
    frameOptions?: CanvasVideoFrameOption[];
    resourceOptions?: CanvasVideoResourceOption[];
    metadata?: CanvasNodeMetadata;
    firstFrameNodeId?: string;
    firstFrameSlotId?: string;
    lastFrameNodeId?: string;
    lastFrameSlotId?: string;
    onFrameChange?: (patch: { firstFrameNodeId?: string; firstFrameSlotId?: string; lastFrameNodeId?: string; lastFrameSlotId?: string }) => void;
    onMetadataChange?: (patch: Partial<CanvasNodeMetadata>) => void;
    buttonClassName?: string;
    buttonIcon?: ReactNode;
    placement?: CanvasSettingsPlacement;
    visualOnly?: boolean;
};

/** 画布视频生成设置弹层：复用统一锚定跟随 `CanvasSettingsPopover`。 */
export function CanvasVideoSettingsPopover({ config, operation, onConfigChange, frameOptions = [], metadata, firstFrameNodeId, firstFrameSlotId, lastFrameNodeId, lastFrameSlotId, onFrameChange, buttonClassName, buttonIcon, placement = "topLeft", visualOnly = false }: CanvasVideoSettingsPopoverProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const model = config.model || config.videoModel || "";
    const hasValidVideoModel = Boolean(model && configIncludesModelCapability(config, model, "video"));
    const frameReferencesEnabled = hasValidVideoModel && videoSupportsFrameReferences(catalogVideoCapability(config, model, config.videoChannelId));
    const firstMatched = useMemo(
        () => findMatchedFrameOption(frameOptions, firstFrameNodeId, firstFrameSlotId ?? metadata?.firstFrameSlotId),
        [firstFrameNodeId, firstFrameSlotId, frameOptions, metadata?.firstFrameSlotId],
    );
    const lastMatched = useMemo(
        () => findMatchedFrameOption(frameOptions, lastFrameNodeId, lastFrameSlotId ?? metadata?.lastFrameSlotId),
        [frameOptions, lastFrameNodeId, lastFrameSlotId, metadata?.lastFrameSlotId],
    );
    const firstFrameValue = firstMatched ? frameOptionSelectionKey(firstMatched) : "";
    const lastFrameValue = lastMatched ? frameOptionSelectionKey(lastMatched) : "";

    if (!hasValidVideoModel) return null;

    return (
        <CanvasSettingsPopover
            ariaLabel="视频生成设置"
            summary={
                <>
                    {videoResolutionLabel(config.vquality)} · {videoSizeLabel(config.size)}
                    {visualOnly ? null : <> · {videoSecondsLabel(config.videoSeconds)}</>}
                </>
            }
            width={356}
            placement={placement}
            buttonClassName={
                buttonClassName ||
                "!h-[30px] !max-w-[170px] !justify-start !rounded-full !bg-transparent !px-2.5 !text-xs hover:!bg-[rgb(24_24_27/0.055)] dark:hover:!bg-[rgb(255_255_255/0.07)]"
            }
            buttonIcon={buttonIcon}
        >
            <div className="space-y-4">
                {!visualOnly && frameReferencesEnabled ? (
                    <CanvasSettingGroup title="首尾帧" color={theme.node.muted}>
                        <div className="grid gap-2 rounded-xl border p-2.5" style={{ borderColor: theme.node.stroke }}>
                            <FrameReferencePicker
                                label="首帧"
                                value={firstFrameValue}
                                options={frameOptions}
                                theme={theme}
                                onChange={(option) => onFrameChange?.({
                                    firstFrameNodeId: option?.nodeId || undefined,
                                    firstFrameSlotId: option?.slotId || undefined,
                                })}
                            />
                            <FrameReferencePicker
                                label="尾帧"
                                value={lastFrameValue}
                                options={frameOptions}
                                theme={theme}
                                onChange={(option) => onFrameChange?.({
                                    lastFrameNodeId: option?.nodeId || undefined,
                                    lastFrameSlotId: option?.slotId || undefined,
                                })}
                            />
                        </div>
                    </CanvasSettingGroup>
                ) : null}
                <ContractVideoSettingsPanel config={config} operation={operation} modelName={visualOnly ? config.videoModel || config.model : config.model || config.videoModel} onConfigChange={(key, value) => onConfigChange(key, value)} theme={theme} showTitle={false} className="space-y-4" visualOnly={visualOnly} />
            </div>
        </CanvasSettingsPopover>
    );
}

function CanvasSettingGroup({ title, color, children }: { title: string; color: string; children: ReactNode }) {
    return <div className="space-y-2.5"><div className="text-xs font-medium" style={{ color }}>{title}</div>{children}</div>;
}

function FrameReferencePicker({ label, value, options, theme, onChange }: { label: string; value: string; options: CanvasVideoFrameOption[]; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; onChange: (option: CanvasVideoFrameOption | null) => void }) {
    const [open, setOpen] = useState(false);
    const selected = options.find((item) => frameOptionSelectionKey(item) === value);
    const items = [{ nodeId: "", label: "不指定" } as CanvasVideoFrameOption, ...options];
    return <div className="relative grid gap-1.5 text-xs" style={{ color: theme.node.muted }}><div>{label}</div><button type="button" className="flex h-12 w-full min-w-0 max-w-full items-center gap-2 overflow-hidden rounded-xl border px-2 text-left transition hover:opacity-90" style={{ background: theme.node.fill, borderColor: open ? theme.toolbar.activeText : theme.node.stroke, color: theme.node.text }} onClick={() => setOpen((current) => !current)}><FramePreview option={selected} theme={theme} /><span className="min-w-0 flex-1 overflow-hidden"><span className="block truncate font-medium">{selected?.label || "不指定"}</span><span className="block truncate opacity-55">{selected ? "已连接图片节点" : options.length ? "点击选择已连接图片" : "暂无已连接图片"}</span></span>{selected ? <ClearButton onClick={() => onChange(null)} /> : null}</button>{open ? <PickerMenu items={items} value={value} getKey={(item) => (item.nodeId ? frameOptionSelectionKey(item) : "")} theme={theme} renderPreview={(item) => <FramePreview option={item.nodeId ? item : undefined} theme={theme} />} renderTitle={(item) => item.label} renderSubtitle={(item) => (item.nodeId ? "已连接图片节点" : "不使用首尾帧图片")} onSelect={(item) => { onChange(item.nodeId ? item : null); setOpen(false); }} /> : null}</div>;
}

/** 视频首尾帧探头缩略槽：在节点输入栏左上顶沿以向左微斜卡片呈现「首帧 / 尾帧」，悬停或展开时摆正上浮。 */
export function FrameReferenceTile({
    label,
    value,
    options,
    theme,
    onChange,
}: {
    label: string;
    value: string;
    options: CanvasVideoFrameOption[];
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    onChange: (option: CanvasVideoFrameOption | null) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const [open, setOpen] = useState(false);
    const selected = options.find((item) => frameOptionSelectionKey(item) === value);
    const items = [{ nodeId: "", label: "不指定" } as CanvasVideoFrameOption, ...options];

    return (
        <div className="relative shrink-0">
            <button
                type="button"
                aria-label={`选择${label}`}
                title={selected ? `${label}：${selected.label}` : `点击选择${label}`}
                onClick={() => setOpen((current) => !current)}
                className={`group relative flex size-[52px] cursor-pointer items-center justify-center overflow-hidden rounded-[13px] border-[1.5px] transition-all duration-200 ease-out ${
                    selected
                        ? open
                            ? "z-10 -translate-y-1.5 rotate-0 scale-105 border-solid"
                            : "-rotate-[6deg] border-solid hover:z-10 hover:-translate-y-1.5 hover:rotate-0 hover:scale-105"
                        : open
                          ? "z-10 -translate-y-0.5 border-solid"
                          : "border-dashed hover:-translate-y-0.5 hover:border-solid"
                }`}
                style={{
                    background: selected
                        ? theme.toolbar.activeBg
                        : colorTheme === "dark"
                          ? "rgba(24, 24, 27, 0.92)"
                          : "rgba(255, 255, 255, 0.95)",
                    borderColor: open
                        ? theme.toolbar.activeText
                        : selected
                          ? colorTheme === "dark"
                              ? "rgba(255, 255, 255, 0.22)"
                              : "rgba(255, 255, 255, 0.96)"
                          : theme.toolbar.border,
                    color: theme.node.muted,
                    boxShadow: colorTheme === "dark"
                        ? "0 10px 24px rgba(0, 0, 0, 0.46)"
                        : "0 8px 20px rgba(15, 23, 42, 0.14)",
                }}
            >
                {selected?.previewUrl ? (
                    <ResourceImage storageKey={selected.storageKey} src={selected.previewUrl} alt="" className="size-full object-cover" />
                ) : selected ? (
                    <ImageIcon className="size-4 opacity-65" />
                ) : (
                    <span className="text-[11px] font-medium">+ {label}</span>
                )}
                {selected ? (
                    <>
                        <span className="pointer-events-none absolute bottom-1 left-1/2 -translate-x-1/2 rounded-[5px] bg-black/75 px-1.5 py-[1px] text-[9.5px] font-semibold leading-tight text-white">
                            {label}
                        </span>
                        <span
                            role="button"
                            tabIndex={0}
                            aria-label={`清除${label}`}
                            onMouseDown={(event) => event.stopPropagation()}
                            onClick={(event) => {
                                event.preventDefault();
                                event.stopPropagation();
                                onChange(null);
                                setOpen(false);
                            }}
                            className="absolute right-0.5 top-0.5 grid size-4 place-items-center rounded-full bg-black/80 text-white opacity-0 transition-opacity group-hover:opacity-100"
                        >
                            <X className="size-2.5" />
                        </span>
                    </>
                ) : null}
            </button>
            {open ? (
                <div className="absolute left-0 top-[calc(100%+6px)] z-[1300] w-56">
                    <PickerMenu
                        items={items}
                        value={value}
                        getKey={(item) => (item.nodeId ? frameOptionSelectionKey(item) : "")}
                        theme={theme}
                        renderPreview={(item) => <FramePreview option={item.nodeId ? item : undefined} theme={theme} />}
                        renderTitle={(item) => item.label}
                        renderSubtitle={(item) => (item.nodeId ? "已连接图片节点" : "不使用首尾帧图片")}
                        onSelect={(item) => {
                            onChange(item.nodeId ? item : null);
                            setOpen(false);
                        }}
                    />
                </div>
            ) : null}
        </div>
    );
}

/** 仅用于音频/素材下拉框选项高亮的瞬态键（绝不写入持久化 metadata）。 */
export function resourceOptionSelectionKey(option: { nodeId: string; slotId?: string; audioSlot?: string }): string {
    if (option.audioSlot) return `${option.nodeId}#${option.audioSlot}`;
    if (option.slotId) return `${option.nodeId}#${option.slotId}`;
    return option.nodeId;
}

export function ResourceSinglePicker({ label, value, options, placeholder, emptyText, theme, onChange }: { label?: string; value: string; options: CanvasVideoResourceOption[]; placeholder: string; emptyText: string; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; onChange: (option: CanvasVideoResourceOption | null) => void }) {
    const [open, setOpen] = useState(false);
    const selected = options.find((item) => resourceOptionSelectionKey(item) === value);
    const items = [{ nodeId: "", kind: "text" as const, label: placeholder } as CanvasVideoResourceOption, ...options];
    return <div className="relative grid gap-1.5 text-xs" style={{ color: theme.node.muted }}>{label ? <div>{label}</div> : null}<button type="button" className="flex h-14 w-full min-w-0 max-w-full items-center gap-2 overflow-hidden rounded-xl border px-2 text-left transition hover:opacity-90" style={{ background: theme.node.fill, borderColor: open ? theme.toolbar.activeText : theme.node.stroke, color: theme.node.text }} onClick={() => setOpen((current) => !current)}><ResourcePreview option={selected} theme={theme} /><span className="min-w-0 flex-1 overflow-hidden"><span className="block truncate font-medium">{selected ? optionTitle(selected) : placeholder}</span><span className="block truncate opacity-55">{selected ? optionSubtitle(selected) : emptyText}</span></span>{selected ? <ClearButton onClick={() => onChange(null)} /> : null}</button>{open ? <PickerMenu items={items} value={value} getKey={(item) => (item.nodeId ? resourceOptionSelectionKey(item) : "")} theme={theme} renderPreview={(item) => <ResourcePreview option={item.nodeId ? item : undefined} theme={theme} />} renderTitle={(item) => (item.nodeId ? optionTitle(item) : placeholder)} renderSubtitle={(item) => (item.nodeId ? optionSubtitle(item) : emptyText)} onSelect={(item) => { onChange(item.nodeId ? item : null); setOpen(false); }} /> : null}</div>;
}

function PickerMenu<T extends { nodeId: string }>({ items, value, getKey, theme, renderPreview, renderTitle, renderSubtitle, onSelect }: { items: T[]; value: string; getKey: (item: T) => string; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; renderPreview: (item: T) => ReactNode; renderTitle: (item: T) => ReactNode; renderSubtitle: (item: T) => ReactNode; onSelect: (item: T) => void }) {
    return <div className={`absolute left-0 right-0 top-[calc(100%+6px)] z-[1300] max-h-56 overflow-y-auto rounded-xl border p-1 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`} style={{ background: theme.toolbar.glass, borderColor: theme.toolbar.glassBorder, color: theme.node.text }}>{items.map((item) => { const key = getKey(item); const active = key === value; return <button key={key || "empty"} type="button" className="flex w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-left text-xs transition" style={{ background: active ? theme.toolbar.activeBg : "transparent", color: active ? theme.toolbar.activeText : theme.node.text }} onClick={() => onSelect(item)}>{renderPreview(item)}<span className="min-w-0 flex-1"><span className="block truncate font-medium">{renderTitle(item)}</span><span className="block truncate opacity-65">{renderSubtitle(item)}</span></span></button>; })}</div>;
}

function FramePreview({ option, theme }: { option?: CanvasVideoFrameOption; theme: (typeof canvasThemes)[keyof typeof canvasThemes] }) {
    if (option?.previewUrl) return <ResourceImage storageKey={option.storageKey} src={option.previewUrl} alt="" className="size-9 shrink-0 rounded-md object-cover" />;
    return <span className="flex size-9 shrink-0 items-center justify-center rounded-md" style={{ background: theme.node.fill }}><ImageIcon className="size-4 opacity-55" /></span>;
}

function ResourcePreview({ option, theme, small = false }: { option?: CanvasVideoResourceOption; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; small?: boolean }) {
    const size = small ? "size-5" : "size-9";
    if (option?.kind === "image" && option.previewUrl) return <ResourceImage storageKey={option.storageKey} src={option.previewUrl} alt="" className={[size, "shrink-0 rounded-md object-cover"].join(" ")} />;
    if (option?.kind === "video" && (option.previewUrl || option.storageKey)) {
        return (
            <CanvasVideoPosterThumb
                storageKey={option.storageKey}
                fallbackUrl={option.previewUrl}
                alt=""
                className={[size, "shrink-0 rounded-md bg-black object-cover"].join(" ")}
                fallbackIcon={
                    <span className={["flex shrink-0 items-center justify-center rounded-md", size].join(" ")} style={{ background: theme.node.fill }}>
                        <VideoIcon className="size-4 opacity-55" />
                    </span>
                }
            />
        );
    }
    const Icon = option?.kind === "audio" ? Music2 : option?.kind === "video" ? VideoIcon : option?.kind === "text" ? FileText : ImageIcon;
    return <span className={["flex shrink-0 items-center justify-center rounded-md", size].join(" ")} style={{ background: theme.node.fill }}><Icon className="size-4 opacity-55" /></span>;
}

function ClearButton({ onClick }: { onClick: () => void }) {
    return <span role="button" tabIndex={0} className="rounded-full p-1 opacity-55 transition hover:opacity-100" onClick={(event) => { event.preventDefault(); event.stopPropagation(); onClick(); }}><X className="size-3.5" /></span>;
}


function optionTitle(item: CanvasVideoResourceOption) {
    if (item.kind === "text") return shortText(item.text || item.label, 10);
    return item.label;
}

function optionSubtitle(item: CanvasVideoResourceOption) {
    if (item.kind === "text") return item.text ? shortText(item.text, 24) : "文字节点";
    if (item.kind === "image") return "图片节点";
    if (item.kind === "video") return "视频节点";
    return "音频节点";
}

function shortText(value: string, max: number) {
    const text = String(value || "").trim();
    return text.length > max ? text.slice(0, max) + "..." : text;
}
