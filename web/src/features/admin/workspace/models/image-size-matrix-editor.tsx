import { Button, Input, InputNumber, Popover, Tooltip, Typography } from "antd";
import { Plus, Star, X } from "lucide-react";
import { memo, useState } from "react";
import { createPortal } from "react-dom";

import type { ImageCapabilityConfig, ImageResolutionOption, ImageResolutionTier } from "@/shared/types/image-capability";
import {
    IMAGE_RATIOS,
    IMAGE_RESOLUTIONS,
    imagePresetForRatio,
    imageSizeConfigWithPresets,
    imageSizePresets,
} from "@/shared/lib/image-size-presets";
import { validateImageSize } from "@/shared/lib/image-size-validation";

const ALL_STANDARD_TIERS: ImageResolutionTier[] = ["1k", "1.5k", "2k", "4k"];

/** 微缩比例框，直观区分方图、横图、竖图与超宽画幅。 */
function RatioFrame({ ratio }: { ratio: string }) {
    const [rw, rh] = ratio.split(/[:：]/).map(Number);
    let w = 11;
    let h = 11;
    if (Number.isFinite(rw) && Number.isFinite(rh) && rw > 0 && rh > 0) {
        const aspect = rw / rh;
        if (aspect >= 1) {
            w = 13;
            h = Math.max(5, Math.round(13 / Math.min(aspect, 2.8)));
        } else {
            h = 13;
            w = Math.max(5, Math.round(13 * Math.max(aspect, 1 / 2.8)));
        }
    }
    return (
        <span className="amd-ratio-frame" aria-hidden>
            <span className="amd-ratio-frame-box" style={{ width: `${w}px`, height: `${h}px` }} />
        </span>
    );
}

type ImageSizeMatrixEditorProps = {
    profile: ImageCapabilityConfig;
    disabled?: boolean;
    allowedRatios?: string[];
    defaultPresets?: ImageResolutionOption[];
    allowCustomRatio?: boolean;
    /** 若提供，「+ 添加比例」按钮将通过 Portal 渲染到输出规格面板右上角工具栏。 */
    toolsHost?: HTMLElement | null;
    /** 调整分辨率档位列表或默认档位（须单次原子更新，不与 onChangeSize 并发调用）。 */
    onChangeTiers?: (nextTiers: string[], nextDefaultTier: string) => void;
    onClearDefault?: () => void;
    onChangeSize?: (size: ImageCapabilityConfig["size"]) => void;
};

/**
 * 图片画幅与精确像素横纵直改矩阵：
 * - 横轴展示已启用的分辨率档位（1K / 1.5K / 2K / 4K），纵轴展示已启用的画幅比例；
 * - 与定价表一致的直改交互：每个已启用像素格直接展示「宽 × 高」可编辑输入框与单独禁用按钮，
 *   已禁用格展示「+ 启用」按钮，支持不同 K 档位独立开关任意比例。
 */
export const ImageSizeMatrixEditor = memo(function ImageSizeMatrixEditor({
    profile,
    disabled = false,
    allowedRatios,
    defaultPresets = [],
    allowCustomRatio = true,
    toolsHost,
    onChangeTiers,
    onClearDefault,
    onChangeSize,
}: ImageSizeMatrixEditorProps) {
    const editable = !disabled && Boolean(onChangeSize);
    const presets = imageSizePresets(profile);
    const isFreeProtocol = !profile.parameters;
    const grouped = isFreeProtocol || profile.resolution.supported;
    const configuredTiers = isFreeProtocol
        ? [
              ...new Set([
                  ...IMAGE_RESOLUTIONS,
                  ...presets.map((p) => p.tier.trim().toLowerCase()).filter(Boolean),
                  ...(profile.resolution.supported
                      ? profile.resolution.values.map((t) => t.trim().toLowerCase()).filter((t) => t && t !== "auto")
                      : []),
              ]),
          ]
        : profile.resolution.supported
          ? profile.resolution.values.map((t) => t.trim().toLowerCase()).filter((t) => t && t !== "auto")
          : [profile.size.defaultTier || presets[0]?.tier || ""];
    const activeTiers = configuredTiers.length ? Array.from(new Set(configuredTiers)) : ["1k"];
    const inactiveTiers =
        !isFreeProtocol && profile.resolution.supported && onChangeTiers
            ? ALL_STANDARD_TIERS.filter((tier) => !activeTiers.includes(tier))
            : [];

    const defaultTier = grouped
        ? String(profile.resolution.default || "").trim().toLowerCase() || activeTiers[0] || ""
        : activeTiers[0] || "";
    const presetValue = (preset: ImageResolutionOption) => (profile.size.parameter === "aspect_ratio" ? preset.ratio : preset.size);
    const defaultSizeVal = profile.parameters
        ? profile.parameters.find((field) => field.name === "size")?.default
        : profile.size.default;

    const usedRatios = Array.from(new Set(presets.filter((p) => !grouped || activeTiers.includes(p.tier.toLowerCase())).map((p) => p.ratio)));
    const catalogRatios = allowedRatios?.length ? allowedRatios : IMAGE_RATIOS;
    const orderedRatios = [
        ...catalogRatios.filter((ratio) => usedRatios.includes(ratio)),
        ...usedRatios.filter((ratio) => !catalogRatios.includes(ratio)),
    ];
    const missingRatios = catalogRatios.filter((ratio) => !usedRatios.includes(ratio));

    const [cellError, setCellError] = useState("");
    const [addOpen, setAddOpen] = useState(false);
    const [customDraft, setCustomDraft] = useState("");
    const [customError, setCustomError] = useState("");

    const candidate = (tier: string, ratio: string): ImageResolutionOption => {
        const hit =
            presets.find((p) => p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio) ||
            defaultPresets.find((p) => p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio);
        if (hit) return hit;
        try {
            return imagePresetForRatio((tier || "1k") as ImageResolutionTier, ratio);
        } catch {
            return { tier, ratio, width: 1024, height: 1024, size: "1024x1024" };
        }
    };

    const commitPresets = (nextPresets: ImageResolutionOption[], nextDefault?: string) => {
        if (!onChangeSize) return;
        const merged = imageSizeConfigWithPresets(profile, nextPresets);
        onChangeSize({
            ...merged,
            default: nextDefault !== undefined ? nextDefault : merged.default,
        });
    };

    // 启用新档位仅触发 onChangeTiers，由上层 updateImageParameterSchema 单次原子补齐新档位预设，
    // 避免与 commitPresets 基于同一旧 profile 闭包双写覆盖。
    const handleEnableTier = (tier: ImageResolutionTier) => {
        if (!editable || !onChangeTiers) return;
        const nextTiers = ALL_STANDARD_TIERS.filter((t) => activeTiers.includes(t) || t === tier);
        onChangeTiers(nextTiers, defaultTier || tier);
    };

    const handleDisableTier = (tier: string) => {
        if (!editable || !onChangeTiers || activeTiers.length <= 1) return;
        const nextTiers = activeTiers.filter((t) => t !== tier);
        const nextDefault = defaultTier === tier ? nextTiers[0] || "" : defaultTier;
        onChangeTiers(nextTiers, nextDefault);
    };

    const handleAddRatios = (ratios: string[]) => {
        if (!editable || !ratios.length) return;
        const nextPresets = [...presets];
        for (const ratio of ratios) {
            for (const tier of activeTiers) {
                if (!nextPresets.some((p) => p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio)) {
                    nextPresets.push(candidate(tier, ratio));
                }
            }
        }
        commitPresets(nextPresets);
        setAddOpen(false);
    };

    const handleAddCustomRatio = () => {
        const cleaned = customDraft
            .split(/[,，\n]/)
            .map((item) => item.trim().replace("：", ":"))
            .filter(Boolean);
        if (!cleaned.length) return;
        for (const ratio of cleaned) {
            const parts = ratio.split(":").map(Number);
            if (parts.length !== 2 || parts.some((n) => !Number.isFinite(n) || n <= 0)) {
                setCustomError(`比例格式无效：${ratio}（示例 17:11）`);
                return;
            }
        }
        setCustomError("");
        setCustomDraft("");
        handleAddRatios(cleaned);
    };

    const handleRemoveRatioRow = (ratio: string) => {
        if (!editable) return;
        commitPresets(presets.filter((p) => p.ratio !== ratio));
    };

    const handleUpdateCellDim = (tier: string, ratio: string, field: "width" | "height", nextVal: number | null) => {
        if (!editable || nextVal == null) return;
        const rounded = Math.round(nextVal);
        if (!Number.isInteger(rounded) || rounded <= 0) {
            setCellError("请输入正整数像素");
            return;
        }
        const hit = presets.find((p) => p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio) ?? candidate(tier, ratio);
        const width = field === "width" ? rounded : hit.width;
        const height = field === "height" ? rounded : hit.height;
        try {
            validateImageSize(width, height, !profile.parameters);
        } catch (err) {
            setCellError(err instanceof Error ? err.message : "像素尺寸无效");
            return;
        }
        setCellError("");
        const size = `${width}x${height}`;
        const exists = presets.some((p) => p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio);
        const nextPresets = exists
            ? presets.map((p) => (p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio ? { ...p, width, height, size } : p))
            : [...presets, { tier, ratio, width, height, size }];
        commitPresets(nextPresets);
    };

    const handleEnableCell = (tier: string, ratio: string) => {
        if (!editable) return;
        const next = candidate(tier, ratio);
        setCellError("");
        commitPresets([...presets, next]);
    };

    const handleDisableCell = (tier: string, ratio: string) => {
        if (!editable) return;
        setCellError("");
        commitPresets(presets.filter((p) => !(p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio)));
    };

    const setDefaultRatio = (ratio: string) => {
        if (!editable) return;
        const hit =
            presets.find((p) => p.tier.toLowerCase() === defaultTier.toLowerCase() && p.ratio === ratio) ||
            presets.find((p) => p.ratio === ratio);
        if (!hit) return;
        onChangeSize?.({ ...profile.size, default: presetValue(hit) });
    };

    const isRatioDefault = (ratio: string) => {
        const hit =
            presets.find((p) => p.tier.toLowerCase() === defaultTier.toLowerCase() && p.ratio === ratio) ||
            presets.find((p) => p.ratio === ratio);
        return Boolean(hit && defaultSizeVal && String(defaultSizeVal) === presetValue(hit));
    };

    const addPopoverContent = (
        <div className="w-[272px] space-y-3">
            {missingRatios.length ? (
                <div>
                    <div className="mb-1.5 text-xs text-neutral-500">标准比例</div>
                    <div className="flex flex-wrap gap-1.5">
                        {missingRatios.map((ratio) => (
                            <Button key={ratio} size="small" onClick={() => handleAddRatios([ratio])}>
                                + {ratio}
                            </Button>
                        ))}
                    </div>
                </div>
            ) : null}
            {allowCustomRatio ? (
                <div>
                    <div className="mb-1.5 text-xs text-neutral-500">自定义比例</div>
                    <div className="flex items-center gap-1.5">
                        <Input
                            size="small"
                            placeholder="如 17:11（逗号分隔）"
                            value={customDraft}
                            onChange={(e) => {
                                setCustomDraft(e.target.value);
                                setCustomError("");
                            }}
                            onPressEnter={(e) => {
                                e.preventDefault();
                                handleAddCustomRatio();
                            }}
                        />
                        <Button size="small" type="primary" onClick={handleAddCustomRatio}>
                            添加
                        </Button>
                    </div>
                    {customError ? <div className="mt-1 text-xs text-red-500">{customError}</div> : null}
                </div>
            ) : null}
            {!missingRatios.length && !allowCustomRatio ? (
                <Typography.Text type="secondary" className="text-xs">
                    全部允许比例均已启用。
                </Typography.Text>
            ) : null}
        </div>
    );

    const addRatioControl = editable ? (
        <Popover
            trigger="click"
            open={addOpen}
            onOpenChange={setAddOpen}
            content={addPopoverContent}
            placement="bottomRight"
        >
            <Button size="small" icon={<Plus size={12} />}>
                添加比例{missingRatios.length ? ` (${missingRatios.length})` : ""}
            </Button>
        </Popover>
    ) : null;

    return (
        <div className="amd-table-wrap">
            {toolsHost ? createPortal(addRatioControl, toolsHost) : null}
            {editable && (!toolsHost || (onClearDefault && defaultSizeVal !== undefined)) ? (
                <div className="flex items-center justify-end gap-2 px-5 py-2 border-b border-[var(--amd-border-soft)]">
                    {!toolsHost ? addRatioControl : null}
                    {onClearDefault && defaultSizeVal !== undefined ? (
                        <Button size="small" onClick={onClearDefault}>
                            跟随模型默认
                        </Button>
                    ) : null}
                </div>
            ) : null}
            {cellError ? (
                <div role="alert" className="px-5 pt-2 text-xs text-red-500">
                    {cellError}
                </div>
            ) : null}
            <table className="amd-table">
                <thead>
                    <tr>
                        <th style={{ width: 132 }}>画幅比例</th>
                        {activeTiers.map((tier) => {
                            const isDefTier = grouped && defaultTier === tier;
                            const title = grouped ? tier.toUpperCase() : "精确像素";
                            return (
                                <th key={tier || "single"}>
                                    <span className="inline-flex items-center gap-1 amd-num">
                                        <span className="font-semibold text-neutral-900 dark:text-neutral-100">{title}</span>
                                        {grouped ? (
                                            editable && onChangeTiers ? (
                                                <>
                                                    <Tooltip title={isDefTier ? "当前默认分辨率档位" : `设 ${title} 为默认档位`}>
                                                        <button
                                                            type="button"
                                                            className={`amd-th-act${isDefTier ? " is-star" : ""}`}
                                                            aria-label={`设 ${title} 为默认档位`}
                                                            onClick={() => onChangeTiers(activeTiers, tier)}
                                                        >
                                                            <Star size={12} fill={isDefTier ? "currentColor" : "none"} />
                                                        </button>
                                                    </Tooltip>
                                                    {activeTiers.length > 1 ? (
                                                        <Tooltip title={`停用 ${title} 档位`}>
                                                            <button
                                                                type="button"
                                                                className="amd-th-act"
                                                                aria-label={`停用 ${title} 档位`}
                                                                onClick={() => handleDisableTier(tier)}
                                                            >
                                                                <X size={12} />
                                                            </button>
                                                        </Tooltip>
                                                    ) : null}
                                                </>
                                            ) : isDefTier ? (
                                                <span className="text-[11px] text-amber-600 dark:text-amber-400">默认</span>
                                            ) : null
                                        ) : null}
                                    </span>
                                </th>
                            );
                        })}
                        {editable ? (
                            <th className="is-right" style={{ width: 88 }}>
                                <span className="inline-flex items-center gap-1">
                                    {inactiveTiers.map((tier) => (
                                        <button
                                            key={tier}
                                            type="button"
                                            className="amd-th-act amd-num"
                                            onClick={() => handleEnableTier(tier)}
                                        >
                                            +{tier.toUpperCase()}
                                        </button>
                                    ))}
                                </span>
                            </th>
                        ) : null}
                    </tr>
                </thead>
                <tbody>
                    {orderedRatios.length ? (
                        orderedRatios.map((ratio) => {
                            const isDef = isRatioDefault(ratio);
                            return (
                                <tr key={ratio}>
                                    <td className="amd-num font-medium whitespace-nowrap">
                                        <RatioFrame ratio={ratio} />
                                        {ratio}
                                        {editable ? (
                                            <Tooltip title={isDef ? "当前默认画幅" : `设 ${ratio} 为默认画幅`}>
                                                <button
                                                    type="button"
                                                    className={`amd-th-act ml-1${isDef ? " is-star" : ""}`}
                                                    aria-label={`设 ${ratio} 为默认画幅`}
                                                    onClick={() => setDefaultRatio(ratio)}
                                                >
                                                    <Star size={11} fill={isDef ? "currentColor" : "none"} />
                                                </button>
                                            </Tooltip>
                                        ) : isDef ? (
                                            <span className="ml-1.5 text-[11px] text-amber-600 dark:text-amber-400">★</span>
                                        ) : null}
                                    </td>
                                    {activeTiers.map((tier) => {
                                        const hit = presets.find((p) => p.tier.toLowerCase() === tier.toLowerCase() && p.ratio === ratio);
                                        if (!editable) {
                                            return (
                                                <td key={tier || "single"} className="amd-num">
                                                    {hit && hit.width && hit.height ? (
                                                        <span>{hit.width} × {hit.height}</span>
                                                    ) : (
                                                        <span className="opacity-45">—</span>
                                                    )}
                                                </td>
                                            );
                                        }
                                        if (!hit || !hit.width || !hit.height) {
                                            return (
                                                <td key={tier || "single"}>
                                                    <Button
                                                        size="small"
                                                        icon={<Plus size={12} />}
                                                        aria-label={`为 ${tier.toUpperCase()} 启用 ${ratio}`}
                                                        onClick={() => handleEnableCell(tier, ratio)}
                                                    >
                                                        启用
                                                    </Button>
                                                </td>
                                            );
                                        }
                                        return (
                                            <td key={tier || "single"}>
                                                <span className="amd-dim-edit">
                                                    <InputNumber
                                                        size="small"
                                                        controls={false}
                                                        min={1}
                                                        precision={0}
                                                        style={{ width: 66 }}
                                                        value={hit.width}
                                                        aria-label={`${tier.toUpperCase()} ${ratio} 宽`}
                                                        onChange={(v) => handleUpdateCellDim(tier, ratio, "width", v)}
                                                    />
                                                    <span className="text-xs opacity-50">×</span>
                                                    <InputNumber
                                                        size="small"
                                                        controls={false}
                                                        min={1}
                                                        precision={0}
                                                        style={{ width: 66 }}
                                                        value={hit.height}
                                                        aria-label={`${tier.toUpperCase()} ${ratio} 高`}
                                                        onChange={(v) => handleUpdateCellDim(tier, ratio, "height", v)}
                                                    />
                                                    <Tooltip title={`该档不支持 ${ratio}`}>
                                                        <button
                                                            type="button"
                                                            className="amd-dim-off"
                                                            aria-label={`禁用 ${tier.toUpperCase()} ${ratio}`}
                                                            onClick={() => handleDisableCell(tier, ratio)}
                                                        >
                                                            <X size={13} />
                                                        </button>
                                                    </Tooltip>
                                                </span>
                                            </td>
                                        );
                                    })}
                                    {editable ? (
                                        <td className="is-right">
                                            <Button size="small" danger onClick={() => handleRemoveRatioRow(ratio)}>
                                                移除
                                            </Button>
                                        </td>
                                    ) : null}
                                </tr>
                            );
                        })
                    ) : (
                        <tr>
                            <td colSpan={activeTiers.length + (editable ? 2 : 1)} className="py-5 text-center text-xs text-neutral-400">
                                尚未配置任何画幅比例
                            </td>
                        </tr>
                    )}
                </tbody>
            </table>
        </div>
    );
});
