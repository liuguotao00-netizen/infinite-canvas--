import { useCallback, useEffect, useState } from "react";
import { App, Button, Modal, Slider, Switch, Tooltip } from "antd";
import { Check, Copy, RotateCcw, Send, SlidersHorizontal, Sun, X } from "lucide-react";

import { canvasGlassFrostedSurface, CANVAS_GLASS_FROSTED_CLASS } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import {
    buildLightingPrompt,
    DEFAULT_LIGHTING_OPTIONS,
    DEFAULT_LIGHTING_PROMPT_TEMPLATE,
    LIGHTING_POSITIONS,
    LIGHTING_PROMPT_PLACEHOLDERS,
    LIGHTING_STYLE_PRESETS,
    type CanvasImageLightingOptions,
} from "@/features/canvas/lib/canvas-image-lighting";
import { CanvasLightingSphere, type LightingSphereViewMode } from "./canvas-lighting-sphere";

const QUICK_LIGHT_COLORS: ReadonlyArray<{ label: string; value: string }> = [
    { label: "自然白光", value: "#ffffff" },
    { label: "暖钨丝光", value: "#ffb86c" },
    { label: "冷日光蓝", value: "#93c5fd" },
    { label: "霓虹青光", value: "#22d3ee" },
    { label: "落日暖红", value: "#fb7185" },
];

type CanvasNodeLightingPanelProps = {
    dataUrl: string;
    onClose: () => void;
    onConfirm: (options: CanvasImageLightingOptions, prompt: string) => void;
};

/**
 * AI 打光编辑器无暗罩悬浮面板（硬切去除旧居中 Modal 与 CSS 渐变双轨）：
 * - 交互式 3D 光源球 + 6 方位快捷布光 + 8 套 WebP 真实光影预设 + 可自定义提示词模板；
 * - 配合 `CanvasFloatingToolOverlay` 锚定在节点旁并支持标题栏拖拽。
 */
export function CanvasNodeLightingPanel({ dataUrl, onClose, onConfirm }: CanvasNodeLightingPanelProps) {
    const { message } = App.useApp();
    const colorTheme = useThemeStore((state) => state.theme);
    const [options, setOptions] = useState<CanvasImageLightingOptions>(DEFAULT_LIGHTING_OPTIONS);
    const [smartDesc, setSmartDesc] = useState("");
    const [viewMode, setViewMode] = useState<LightingSphereViewMode>("perspective");
    const [templateModalOpen, setTemplateModalOpen] = useState(false);
    const [promptTemplate, setPromptTemplate] = useState(DEFAULT_LIGHTING_PROMPT_TEMPLATE);

    useEffect(() => {
        setOptions(DEFAULT_LIGHTING_OPTIONS);
        setSmartDesc("");
        setViewMode("perspective");
        setTemplateModalOpen(false);
        setPromptTemplate(DEFAULT_LIGHTING_PROMPT_TEMPLATE);
    }, [dataUrl]);

    const updateOption = <Key extends keyof CanvasImageLightingOptions>(key: Key, value: CanvasImageLightingOptions[Key]) =>
        setOptions((current) => ({ ...current, [key]: value }));

    const compilePrompt = useCallback(
        () => buildLightingPrompt(options, smartDesc, promptTemplate),
        [options, promptTemplate, smartDesc],
    );

    const handleReset = () => {
        setOptions(DEFAULT_LIGHTING_OPTIONS);
        setSmartDesc("");
        setViewMode("perspective");
    };

    const handleCopyPrompt = async () => {
        const prompt = compilePrompt();
        try {
            if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
                await navigator.clipboard.writeText(prompt);
            }
            message.success("打光提示词已复制");
        } catch {
            message.error("复制失败，请手动复制");
        }
    };

    const handleApply = () => {
        onConfirm(options, compilePrompt());
    };

    const isPositionActive = (position: { azimuth: number; elevation: number }) =>
        position.azimuth === options.azimuth && position.elevation === options.elevation;

    return (
        <>
            <div
                className={`flex flex-col overflow-hidden rounded-2xl border text-foreground ${CANVAS_GLASS_FROSTED_CLASS}`}
                style={canvasGlassFrostedSurface(colorTheme)}
                data-canvas-no-zoom
            >
                <div
                    data-floating-drag-handle
                    className="flex h-12 cursor-grab select-none items-center gap-2 border-b border-border px-4 active:cursor-grabbing"
                    title="拖动移动面板"
                >
                    <span className="grid size-7 shrink-0 place-items-center rounded-md bg-muted">
                        <Sun className="size-3.5" />
                    </span>
                    <h2 className="m-0 min-w-0 truncate text-sm font-semibold leading-tight">AI 打光编辑器</h2>
                    <span className="min-w-0 flex-1" />
                    <Tooltip title="关闭 (Esc)">
                        <button
                            type="button"
                            aria-label="关闭打光效果"
                            className="grid size-7 cursor-pointer place-items-center rounded-full transition hover:bg-muted"
                            onClick={onClose}
                        >
                            <X className="size-3.5" />
                        </button>
                    </Tooltip>
                </div>

                <div className="grid grid-cols-1 md:grid-cols-[276px_minmax(0,1fr)]">
                    <div className="flex flex-col items-center gap-2.5 border-b border-border bg-muted/20 px-4 py-3.5 md:border-b-0 md:border-r">
                        <div className="grid w-full grid-cols-2 gap-1 rounded-lg bg-muted p-1">
                            {(["perspective", "front"] as const).map((mode) => (
                                <button
                                    key={mode}
                                    type="button"
                                    aria-pressed={viewMode === mode}
                                    onClick={() => setViewMode(mode)}
                                    className={`h-7 cursor-pointer rounded-md text-xs font-medium transition-colors ${
                                        viewMode === mode
                                            ? "bg-foreground !text-background shadow-xs"
                                            : "!text-muted-foreground hover:!text-foreground"
                                    }`}
                                >
                                    {mode === "perspective" ? "透视球" : "正面网"}
                                </button>
                            ))}
                        </div>

                        <CanvasLightingSphere
                            azimuth={options.azimuth}
                            elevation={options.elevation}
                            brightness={options.brightness}
                            lightColor={options.lightColor}
                            rimLight={options.rimLight}
                            previewImageUrl={dataUrl}
                            viewMode={viewMode}
                            onAngleChange={(nextAzimuth, nextElevation) =>
                                setOptions((current) => ({ ...current, azimuth: nextAzimuth, elevation: nextElevation }))
                            }
                        />

                        <div className="flex w-full items-center justify-between rounded-lg border border-border/80 bg-background/60 px-2.5 py-1 text-[11px] tabular-nums text-muted-foreground">
                            <span>方位角 {options.azimuth}°</span>
                            <span>俯仰角 {options.elevation}°</span>
                        </div>
                    </div>

                    <div className="flex min-w-0 flex-col justify-between gap-3 px-4 py-3.5">
                        <div className="flex items-center justify-between">
                            <span className="text-xs font-medium text-muted-foreground">全局布光</span>
                            <div className="flex items-center gap-2">
                                <span className="text-xs text-muted-foreground">智能模式</span>
                                <Switch
                                    size="small"
                                    aria-label="智能模式"
                                    checked={options.smartMode}
                                    onChange={(checked) => updateOption("smartMode", checked)}
                                />
                            </div>
                        </div>

                        <div className="flex items-center gap-3">
                            <span className="w-10 shrink-0 text-xs text-muted-foreground">亮度</span>
                            <div className="min-w-0 flex-1">
                                <Slider
                                    min={0}
                                    max={100}
                                    value={options.brightness}
                                    onChange={(value) => updateOption("brightness", value)}
                                    tooltip={{ formatter: (value) => `${value}%` }}
                                />
                            </div>
                            <div className="flex h-6 w-14 shrink-0 items-center justify-center gap-1 rounded-md border border-border bg-muted/60 text-[11px] tabular-nums text-muted-foreground">
                                <Sun className="size-3" />
                                <span>{options.brightness}%</span>
                            </div>
                        </div>

                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <div className="flex items-center gap-2">
                                <span className="w-10 shrink-0 text-xs text-muted-foreground">光色</span>
                                <LightColorSwatch
                                    value={options.lightColor}
                                    onChange={(value) => updateOption("lightColor", value)}
                                />
                                <div className="flex items-center gap-1">
                                    {QUICK_LIGHT_COLORS.map((swatch) => {
                                        const active = options.lightColor.toLowerCase() === swatch.value;
                                        return (
                                            <Tooltip key={swatch.value} title={swatch.label}>
                                                <button
                                                    type="button"
                                                    aria-label={swatch.label}
                                                    aria-pressed={active}
                                                    onClick={() => updateOption("lightColor", swatch.value)}
                                                    className={`size-5 cursor-pointer rounded-full border transition-transform hover:scale-110 ${
                                                        active ? "ring-2 ring-foreground ring-offset-1 ring-offset-background" : "border-border"
                                                    }`}
                                                    style={{ background: swatch.value }}
                                                />
                                            </Tooltip>
                                        );
                                    })}
                                </div>
                            </div>
                            <div className="flex items-center gap-2">
                                <span className="text-xs text-muted-foreground">轮廓光</span>
                                <Switch
                                    size="small"
                                    aria-label="轮廓光"
                                    checked={options.rimLight}
                                    onChange={(checked) => updateOption("rimLight", checked)}
                                />
                            </div>
                        </div>

                        <div className="space-y-2">
                            <span className="text-xs font-medium text-muted-foreground">主光源快捷方位</span>
                            <div className="grid grid-cols-3 gap-1.5">
                                {LIGHTING_POSITIONS.map((position) => {
                                    const active = isPositionActive(position);
                                    return (
                                        <button
                                            key={position.label}
                                            type="button"
                                            aria-pressed={active}
                                            onClick={() =>
                                                setOptions((current) => ({
                                                    ...current,
                                                    azimuth: position.azimuth,
                                                    elevation: position.elevation,
                                                }))
                                            }
                                            className={`h-8 cursor-pointer rounded-lg text-xs font-medium transition-colors ${
                                                active
                                                    ? "bg-foreground !text-background"
                                                    : "bg-muted/70 !text-foreground hover:bg-muted"
                                            }`}
                                        >
                                            {position.label}
                                        </button>
                                    );
                                })}
                            </div>
                        </div>
                    </div>
                </div>

                <div className="flex flex-col gap-3 border-t border-border px-4 py-3.5">
                    <div className="space-y-1.5">
                        <span className="text-xs font-medium text-muted-foreground">光影氛围补充（智能模式）</span>
                        <textarea
                            value={smartDesc}
                            onChange={(event) => setSmartDesc(event.target.value)}
                            placeholder="简单描述你想实现的打光氛围或情绪风格，例如：窗边柔光、电影戏剧阴影、柔和冷调逆光"
                            disabled={!options.smartMode}
                            className="h-14 w-full resize-none rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs leading-5 text-foreground outline-none transition-colors focus:border-foreground/40 disabled:cursor-not-allowed disabled:opacity-50"
                        />
                    </div>

                    <div className="space-y-2">
                        <div className="flex items-center justify-between">
                            <span className="text-xs font-medium text-muted-foreground">影视光影预设（8 套）</span>
                            {options.stylePreset ? (
                                <button
                                    type="button"
                                    className="cursor-pointer text-[11px] !text-muted-foreground hover:!text-foreground"
                                    onClick={() => updateOption("stylePreset", "")}
                                >
                                    取消预设
                                </button>
                            ) : null}
                        </div>
                        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                            {LIGHTING_STYLE_PRESETS.map((preset) => {
                                const active = options.stylePreset === preset.id;
                                return (
                                    <button
                                        key={preset.id}
                                        type="button"
                                        aria-pressed={active}
                                        onClick={() => updateOption("stylePreset", active ? "" : preset.id)}
                                        className={`group relative h-16 cursor-pointer overflow-hidden rounded-lg border text-left transition-all ${
                                            active
                                                ? "border-foreground ring-2 ring-foreground/60"
                                                : "border-white/10 hover:border-white/35"
                                        }`}
                                        style={{
                                            backgroundColor: preset.color,
                                            backgroundImage: `linear-gradient(to top, rgba(0,0,0,0.78), rgba(0,0,0,0.08)), url(${preset.previewImage})`,
                                            backgroundSize: "cover",
                                            backgroundPosition: "center",
                                        }}
                                    >
                                        {active ? (
                                            <span className="absolute right-1.5 top-1.5 grid size-4 place-items-center rounded-full bg-white text-black shadow-xs">
                                                <Check className="size-3" />
                                            </span>
                                        ) : null}
                                        <div className="absolute bottom-1.5 left-2 right-2">
                                            <div className="truncate text-xs font-semibold leading-tight text-white drop-shadow-xs">
                                                {preset.name}
                                            </div>
                                            <div className="mt-0.5 truncate text-[10px] leading-tight text-white/75">
                                                {preset.tagline}
                                            </div>
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                </div>

                <div className="flex flex-wrap items-center gap-2 border-t border-border px-4 py-2.5">
                    <Button size="small" type="text" icon={<RotateCcw className="size-3.5" />} onClick={handleReset}>
                        重置参数
                    </Button>
                    <span className="flex-1" />
                    <Tooltip title="复制当前编译出的打光提示词">
                        <Button size="small" icon={<Copy className="size-3.5" />} onClick={() => void handleCopyPrompt()}>
                            复制提示词
                        </Button>
                    </Tooltip>
                    <Button
                        size="small"
                        icon={<SlidersHorizontal className="size-3.5" />}
                        onClick={() => setTemplateModalOpen(true)}
                    >
                        设置提示词
                    </Button>
                    <Button type="primary" size="small" icon={<Send className="size-3.5" />} onClick={handleApply}>
                        生成打光效果
                    </Button>
                </div>
            </div>

            <LightingPromptTemplateModal
                open={templateModalOpen}
                value={promptTemplate}
                onClose={() => setTemplateModalOpen(false)}
                onChange={setPromptTemplate}
            />
        </>
    );
}

function LightColorSwatch({ value, onChange }: { value: string; onChange: (value: string) => void }) {
    const isWhite = value.toLowerCase() === "#ffffff";
    return (
        <label
            className="relative h-6 w-9 shrink-0 cursor-pointer overflow-hidden rounded-md border border-border"
            style={{
                background: isWhite
                    ? "linear-gradient(45deg, #cfcfcf 25%, transparent 25%, transparent 75%, #cfcfcf 75%), linear-gradient(45deg, #cfcfcf 25%, #ffffff 25%, #ffffff 75%, #cfcfcf 75%)"
                    : value,
                backgroundSize: isWhite ? "8px 8px, 8px 8px" : undefined,
                backgroundPosition: isWhite ? "0 0, 4px 4px" : undefined,
            }}
        >
            <input
                type="color"
                aria-label="光线颜色"
                value={value}
                onChange={(event) => onChange(event.target.value)}
                className="absolute inset-0 cursor-pointer opacity-0"
            />
            {isWhite ? <span className="pointer-events-none absolute inset-[-20%] m-auto h-px w-[140%] rotate-45 bg-red-500" /> : null}
        </label>
    );
}

function LightingPromptTemplateModal({
    open,
    value,
    onClose,
    onChange,
}: {
    open: boolean;
    value: string;
    onClose: () => void;
    onChange: (value: string) => void;
}) {
    const [draft, setDraft] = useState(value);

    useEffect(() => {
        if (open) setDraft(value);
    }, [open, value]);

    return (
        <Modal
            title="设置打光提示词模板"
            open={open}
            centered
            width={560}
            onCancel={onClose}
            footer={
                <div className="flex items-center justify-between">
                    <Button
                        type="text"
                        size="small"
                        icon={<RotateCcw className="size-3.5" />}
                        onClick={() => {
                            setDraft(DEFAULT_LIGHTING_PROMPT_TEMPLATE);
                            onChange(DEFAULT_LIGHTING_PROMPT_TEMPLATE);
                        }}
                    >
                        恢复默认
                    </Button>
                    <div className="flex items-center gap-2">
                        <Button size="small" onClick={onClose}>
                            取消
                        </Button>
                        <Button
                            type="primary"
                            size="small"
                            onClick={() => {
                                onChange(draft);
                                onClose();
                            }}
                        >
                            保存模板
                        </Button>
                    </div>
                </div>
            }
        >
            <div className="space-y-3" data-canvas-no-zoom>
                <p className="rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs leading-5 text-muted-foreground">
                    修改系统编译打光提示词的模板骨架。点击占位符可追加到末尾；系统始终会自动保留主体一致性与禁止添加实体灯具约束。
                </p>
                <div className="flex flex-wrap gap-1.5">
                    {LIGHTING_PROMPT_PLACEHOLDERS.map((placeholder) => (
                        <button
                            key={placeholder}
                            type="button"
                            onClick={() => setDraft((current) => (current.trim() ? `${current}, ${placeholder}` : placeholder))}
                            className="cursor-pointer rounded-md border border-border bg-muted/60 px-2 py-0.5 text-[11px] font-mono text-foreground transition hover:bg-muted"
                        >
                            {placeholder}
                        </button>
                    ))}
                </div>
                <textarea
                    aria-label="打光提示词模板"
                    value={draft}
                    onChange={(event) => setDraft(event.target.value)}
                    className="h-36 w-full resize-none rounded-lg border border-border bg-muted/30 px-3 py-2 text-xs leading-6 text-foreground outline-none focus:border-foreground/40"
                />
            </div>
        </Modal>
    );
}
