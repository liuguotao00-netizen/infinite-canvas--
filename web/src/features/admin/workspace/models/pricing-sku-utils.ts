import { asStringList } from "@/features/admin/lib/channel-model-price-selector";
import type { TierForm } from "@/features/admin/types/admin-model-editor";
import { imageCapabilityFromRecord } from "@/shared/lib/image-capability-bridge";
import { imageSizePresets } from "@/shared/lib/image-size-presets";
import { fpsBandForFps, VIDEO_FPS_BAND_OPTIONS } from "@/shared/lib/video-fps";
import type { ImageParameter } from "@/shared/types/image-capability";

import { VIDEO_OPERATION_OPTIONS } from "./capability-config-utils";
import { emptyTier } from "./model-editor-form";

type PricingSkuOption = {
    value: string;
    label: string;
};

type PricingSkuDimension = {
    key: string;
    label: string;
    options: PricingSkuOption[];
    /** K 档像素图片模型的「画幅 / 尺寸」已隐含分辨率档位，勾选后按真实启用预设展开而不与 imageResolution 二次相乘。 */
    coupledWithImageTier?: boolean;
};

type CoupledImageSizePreset = {
    tier: string;
    tierLabel: string;
    ratio: string;
    size: string;
};

export type PricingDisplayMode = "flat" | "sku";

export type PricingCatalogPlan = {
    dims: PricingSkuDimension[];
    coupledSizePresets: CoupledImageSizePreset[];
    /** 特例规格弹窗可选的全部合法条件维度（含帧率档、画幅尺寸等）。 */
    exceptionDims: PricingSkuDimension[];
};

type PricingMatrixCol = {
    key: string;
    label: string;
};

type ClassifiedPricingRows = {
    cols: PricingMatrixCol[];
    /** 主矩阵有效 selector 键名列表（用于过滤抽屉重复条件）。 */
    effectiveMatrixKeys: string[];
    matrixItems: Array<{ tierIndex: number; tier: TierForm; cells: Record<string, string> }>;
    exceptionItems: Array<{ tierIndex: number; tier: TierForm; summary: string }>;
    fallbackItem: { tierIndex: number; tier: TierForm } | null;
};

/**
 * 显式正交定价状态模型：
 * - 加载时从扁平 priceTiers[] 一次性解析；
 * - 编辑期通过纯函数完成正交变换（切换计费方式、扩缩维度、切换一口价）；
 * - 变更后通过纯函数编译回后端契约 priceTiers[]。
 */
export type PricingEditorState = {
    mode: PricingDisplayMode;
    billingMode: string;
    priceCurrency: string;
    activeDims: string[];
    /** 主矩阵行：键为 canonicalSig(selector, effectiveKeys) */
    matrixCells: Record<string, TierForm>;
    /** 显式高优先级特例行（与主矩阵行严格隔离，缩维绝不污染） */
    exceptions: TierForm[];
    /** 默认兜底行（selector 为空） */
    fallback: TierForm | null;
};

const AUDIO_OPERATION_OPTIONS: PricingSkuOption[] = [
    { value: "text_to_speech", label: "语音合成" },
    { value: "voice_design", label: "音色设计" },
    { value: "voice_clone", label: "音色复刻" },
];

/** 清理 selector 中的空值与通配符 *，返回有效规格键值对。 */
export function activeSelectorEntries(selector?: Record<string, string>): Array<[string, string]> {
    return Object.entries(selector || {})
        .map(([k, v]) => [k, String(v ?? "").trim()] as [string, string])
        .filter(([, v]) => Boolean(v) && v !== "*");
}

/** 将单个规格键值格式化为可读中文标签。 */
export function formatPricingSkuValue(capability: string, key: string, value: string): string {
    if (key === "imageResolution") return value.toUpperCase();
    if (key === "videoGenerateAudio") return value === "true" ? "有声" : "无声";
    if (key === "transparentBackground") return value === "true" ? "透明" : "普通";
    if (key === "videoSeconds") return `${value}s`;
    if (key === "fpsBand") {
        return VIDEO_FPS_BAND_OPTIONS.find((item) => item.value === value)?.label || value;
    }
    if (key === "size" && /^\d+x\d+$/i.test(value)) {
        return value.replace(/x/i, "×");
    }
    if (key === "operation") {
        if (capability === "audio") {
            return AUDIO_OPERATION_OPTIONS.find((item) => item.value === value)?.label || value;
        }
        if (capability === "video") {
            return VIDEO_OPERATION_OPTIONS.find((item) => item.value === value)?.label || value;
        }
        if (value === "text_to_image") return "文生图";
        if (value === "image_to_image") return "图生图";
    }
    return value;
}

/**
 * 从模型能力配置中提取完整合法的定价目录计划（主复选框维度 + 像素档位耦合预设 + 特例可选维度）：
 * - 严格遵守前后端 validatePriceTierSelector 允许的计价键，杜绝生成保存报错的非法条件；
 * - K 档像素图片模型的 size 与 imageResolution 自动识别为耦合预设，避免产生 1K × 2048x2048 无效组合。
 */
export function buildPricingCatalogPlan(
    capability: string,
    capabilityConfig: Record<string, unknown> | null,
    tiers: TierForm[] = [],
): PricingCatalogPlan {
    const existingKeys = new Set<string>();
    for (const tier of tiers) {
        for (const [k] of activeSelectorEntries(tier.selector)) existingKeys.add(k);
    }

    if (capability === "audio") {
        const opDim: PricingSkuDimension = {
            key: "operation",
            label: "生成方式",
            options: AUDIO_OPERATION_OPTIONS,
        };
        return { dims: [opDim], coupledSizePresets: [], exceptionDims: [opDim] };
    }

    if (capability === "image") {
        const rawImage = (capabilityConfig?.image || {}) as Record<string, unknown>;
        const profile = imageCapabilityFromRecord(capabilityConfig || {});
        const params = (Array.isArray(rawImage.parameters) ? rawImage.parameters : []) as ImageParameter[];
        const hasParams = params.length > 0;
        const pricingParams = hasParams ? params.filter((p) => p.enabled !== false && p.pricing) : [];
        const canPrice = (name: string) => {
            if (name === "operation") return true;
            if (existingKeys.has(name)) return true;
            if (hasParams) return pricingParams.some((p) => p.name === name);
            if (name === "imageResolution") return Boolean((rawImage.resolution as { supported?: boolean } | undefined)?.supported);
            if (name === "size") return (rawImage.size as { parameter?: string } | undefined)?.parameter !== "none";
            if (name === "quality") return Boolean((rawImage.quality as { supported?: boolean } | undefined)?.supported);
            return false;
        };

        const dims: PricingSkuDimension[] = [];
        const resValues = asStringList((rawImage.resolution as { values?: unknown } | undefined)?.values).filter((v) => v !== "auto");
        const hasResTier = canPrice("imageResolution") && (resValues.length > 0 || existingKeys.has("imageResolution"));
        if (hasResTier) {
            const vals = resValues.length ? resValues : ["1k", "2k", "4k"];
            dims.push({
                key: "imageResolution",
                label: "分辨率",
                options: vals.map((v) => ({ value: v, label: v.toUpperCase() })),
            });
        }

        const presets = profile ? imageSizePresets(profile) : [];
        const activeTierSet = new Set((resValues.length ? resValues : ["1k", "2k", "4k"]).map((v) => v.toLowerCase()));
        const sizeParam = pricingParams.find((p) => p.name === "size");
        const rawSizeValues = sizeParam?.values?.length
            ? sizeParam.values.map(String)
            : asStringList((rawImage.size as { values?: unknown } | undefined)?.values);
        const sizeValues = rawSizeValues.filter((v) => v && v !== "auto");
        const isPixelSize =
            sizeParam?.encoding === "pixels" ||
            (!hasParams && (rawImage.size as { parameter?: string } | undefined)?.parameter === "size" && sizeValues.some((v) => /^\d+x\d+$/i.test(v))) ||
            sizeValues.some((v) => /^\d+x\d+$/i.test(v));

        const coupledSizePresets: CoupledImageSizePreset[] = [];
        if (canPrice("size")) {
            if (hasResTier && isPixelSize && presets.length > 0) {
                const seenSizes = new Set<string>();
                for (const p of presets) {
                    const tierLower = p.tier.trim().toLowerCase();
                    if (resValues.length > 0 && !activeTierSet.has(tierLower)) continue;
                    if (!p.size || seenSizes.has(p.size)) continue;
                    if (sizeValues.length > 0 && !sizeValues.includes(p.size)) continue;
                    seenSizes.add(p.size);
                    coupledSizePresets.push({
                        tier: tierLower,
                        tierLabel: (tierLower || "1k").toUpperCase(),
                        ratio: p.ratio,
                        size: p.size,
                    });
                }
                if (coupledSizePresets.length > 0) {
                    dims.push({
                        key: "size",
                        label: "画幅 / 尺寸",
                        coupledWithImageTier: true,
                        options: coupledSizePresets.map((p) => ({
                            value: p.size,
                            label: `${p.tierLabel} · ${p.ratio} (${p.size.replace(/x/i, "×")})`,
                        })),
                    });
                }
            } else if (sizeValues.length > 0) {
                const ratioBySize = new Map(presets.map((p) => [p.size, p.ratio]));
                dims.push({
                    key: "size",
                    label: "画幅 / 尺寸",
                    options: sizeValues.map((v) => {
                        const ratio = ratioBySize.get(v);
                        const pretty = v.replace(/x/i, "×");
                        return { value: v, label: ratio && ratio !== v ? `${ratio} (${pretty})` : pretty };
                    }),
                });
            }
        }

        const qualityParam = pricingParams.find((p) => p.name === "quality");
        const qualityValues = (
            qualityParam?.values?.length
                ? qualityParam.values.map(String)
                : asStringList((rawImage.quality as { values?: unknown } | undefined)?.values)
        ).filter((v) => v && v !== "auto");
        if (canPrice("quality") && qualityValues.length > 0) {
            dims.push({
                key: "quality",
                label: "画质",
                options: qualityValues.map((v) => ({ value: v, label: v })),
            });
        }

        dims.push({
            key: "operation",
            label: "生成方式",
            options: [
                { value: "text_to_image", label: "文生图" },
                { value: "image_to_image", label: "图生图" },
            ],
        });

        for (const param of pricingParams) {
            if (["size", "imageResolution", "quality", "count", "operation"].includes(param.name)) continue;
            if (param.type !== "boolean" && !(Array.isArray(param.values) && param.values.length > 0)) continue;
            const options: PricingSkuOption[] =
                param.type === "boolean"
                    ? [
                          { value: "false", label: param.name === "transparentBackground" ? "普通" : "关闭" },
                          { value: "true", label: param.name === "transparentBackground" ? "透明" : "开启" },
                      ]
                    : (param.values || []).map((v) => ({ value: String(v), label: String(v) }));
            if (options.length > 0) {
                dims.push({ key: param.name, label: param.label || param.name, options });
            }
        }

        return { dims, coupledSizePresets, exceptionDims: dims };
    }

    if (capability === "video") {
        const video = (capabilityConfig?.video || {}) as Record<string, unknown>;
        const fixedSpec = video.fixedScreenSpec && typeof video.fixedScreenSpec === "object" ? (video.fixedScreenSpec as Record<string, unknown>) : null;
        const fixedRes = fixedSpec ? asStringList(fixedSpec.resolutions) : [];
        const fixedRatios = fixedSpec ? asStringList(fixedSpec.ratios) : [];
        const resolutions = fixedRes.length ? fixedRes : asStringList(video.resolutions);
        const ratios = fixedRatios.length ? fixedRatios : asStringList(video.ratios);
        const disallowRatios = Boolean(fixedSpec && !fixedRatios.length);

        const dims: PricingSkuDimension[] = [];
        if (resolutions.length > 0 || existingKeys.has("vquality")) {
            const vals = resolutions.length ? resolutions : ["720p", "1080p"];
            dims.push({
                key: "vquality",
                label: "分辨率",
                options: vals.map((v) => ({ value: v, label: v })),
            });
        }

        const genAudio = video.generateAudio as { supported?: boolean } | undefined;
        if (genAudio?.supported || existingKeys.has("videoGenerateAudio")) {
            dims.push({
                key: "videoGenerateAudio",
                label: "声音",
                options: [
                    { value: "false", label: "无声" },
                    { value: "true", label: "有声" },
                ],
            });
        }

        if (!disallowRatios && (ratios.length > 1 || existingKeys.has("size"))) {
            const vals = ratios.length ? ratios : ["16:9", "9:16"];
            dims.push({
                key: "size",
                label: "画幅",
                options: vals.map((v) => ({ value: v, label: v })),
            });
        }

        const operations = asStringList(video.operations);
        if (operations.length > 1 || existingKeys.has("operation")) {
            const vals = operations.length ? operations : ["text_to_video", "image_to_video"];
            dims.push({
                key: "operation",
                label: "方式",
                options: vals.map((v) => ({
                    value: v,
                    label: VIDEO_OPERATION_OPTIONS.find((item) => item.value === v)?.label || v,
                })),
            });
        }

        const duration = (video.duration || {}) as { selection?: string; values?: unknown[] };
        const enumDurations = duration.selection === "enum" ? asStringList(duration.values) : [];
        if (enumDurations.length > 1 || existingKeys.has("videoSeconds")) {
            const vals = enumDurations.length ? enumDurations : ["5", "10"];
            dims.push({
                key: "videoSeconds",
                label: "时长",
                options: vals.map((v) => ({ value: v, label: `${v}s` })),
            });
        }

        const exceptionDims = [...dims];
        const processing = video.processing && typeof video.processing === "object" ? (video.processing as Record<string, unknown>) : null;
        if (operations.includes("enhance") && processing?.fpsPolicy === "user_select") {
            const rawFps = Array.isArray(processing.fpsOptions) ? processing.fpsOptions.map(Number).filter((n) => Number.isFinite(n) && n > 0) : [];
            const reachable = rawFps.length ? new Set(rawFps.map(fpsBandForFps)) : null;
            const bandOpts = VIDEO_FPS_BAND_OPTIONS.filter((b) => !reachable || reachable.has(b.value)).map((b) => ({
                value: b.value,
                label: b.label,
            }));
            if (bandOpts.length) {
                exceptionDims.push({ key: "fpsBand", label: "帧率档", options: bandOpts });
            }
        }

        return { dims, coupledSizePresets: [], exceptionDims };
    }

    return { dims: [], coupledSizePresets: [], exceptionDims: [] };
}

/** 兼容简化调用：返回主复选框维度列表。 */
export function extractPricingSkuDims(
    capability: string,
    capabilityConfig: Record<string, unknown> | null,
    tiers: TierForm[] = [],
): PricingSkuDimension[] {
    return buildPricingCatalogPlan(capability, capabilityConfig, tiers).dims;
}

/** 根据现有价格档反推初始展示模式（一口价 vs 按规格定价）及主矩阵维度键。 */
export function inferPricingMode(
    capability: string,
    tiers: TierForm[],
): { mode: PricingDisplayMode; activeDimKeys: string[] } {
    if (capability !== "image" && capability !== "video" && capability !== "audio") {
        return { mode: "flat", activeDimKeys: [] };
    }
    const nonEmpty = tiers.map((t) => activeSelectorEntries(t.selector)).filter((entries) => entries.length > 0);
    if (nonEmpty.length === 0 && tiers.length <= 1) {
        return { mode: "flat", activeDimKeys: [] };
    }
    if (nonEmpty.length === 0) {
        return { mode: "sku", activeDimKeys: [] };
    }
    // 取最小非空条件数对应的键集作为主矩阵维度（更高键数的档位自动识别为特例覆盖行）。
    const minLen = Math.min(...nonEmpty.map((entries) => entries.length));
    const baseKeySet = new Set<string>();
    for (const entries of nonEmpty) {
        if (entries.length === minLen) {
            for (const [k] of entries) baseKeySet.add(k);
        }
    }
    return { mode: "sku", activeDimKeys: Array.from(baseKeySet) };
}

function canonicalSig(selector: Record<string, string>, keys: string[]): string {
    return [...keys]
        .sort()
        .map((k) => `${k}=${String(selector[k] ?? "").trim()}`)
        .join("|");
}

function videoComboAllowed(
    capabilityConfig: Record<string, unknown> | null,
    selector: Record<string, string>,
): boolean {
    if (!selector.operation || !selector.size) return true;
    const video = (capabilityConfig?.video || {}) as { modeLimits?: Record<string, { ratios?: unknown }> };
    const modeRatios = asStringList(video.modeLimits?.[selector.operation]?.ratios);
    if (modeRatios.length > 0 && !modeRatios.includes(selector.size)) return false;
    return true;
}

type MatrixSeed = {
    selector: Record<string, string>;
    cells: Record<string, string>;
    labels: string[];
    /** K 档像素预设的隐含档位（如 1k/2k/4k），供从 imageResolution 扩维到 size 时按父子集继承价格。 */
    impliedImageTier?: string;
};

function generateMatrixBlueprint(
    capability: string,
    capabilityConfig: Record<string, unknown> | null,
    plan: PricingCatalogPlan,
    activeDimKeys: string[],
): { cols: PricingMatrixCol[]; effectiveKeys: string[]; seeds: MatrixSeed[] } {
    const activeDims = plan.dims.filter((d) => activeDimKeys.includes(d.key));
    if (!activeDims.length) return { cols: [], effectiveKeys: [], seeds: [] };

    const sizeDim = activeDims.find((d) => d.key === "size");
    const useCoupledSize = Boolean(sizeDim?.coupledWithImageTier && plan.coupledSizePresets.length > 0);

    const cols: PricingMatrixCol[] = [];
    const effectiveKeys: string[] = [];
    let seeds: MatrixSeed[] = [{ selector: {}, cells: {}, labels: [] }];

    if (useCoupledSize) {
        cols.push({ key: "__tier__", label: "档位" }, { key: "size", label: "画幅 / 尺寸" });
        effectiveKeys.push("size");
        seeds = plan.coupledSizePresets.map((p) => ({
            selector: { size: p.size },
            cells: {
                __tier__: p.tierLabel,
                size: `${p.ratio} (${p.size.replace(/x/i, "×")})`,
            },
            labels: [p.tierLabel, `${p.ratio} (${p.size.replace(/x/i, "×")})`],
            impliedImageTier: p.tier,
        }));
    }

    for (const dim of activeDims) {
        if (useCoupledSize && (dim.key === "imageResolution" || dim.key === "size")) continue;
        cols.push({ key: dim.key, label: dim.label });
        effectiveKeys.push(dim.key);
        const next: MatrixSeed[] = [];
        for (const seed of seeds) {
            for (const opt of dim.options) {
                const nextSelector = { ...seed.selector, [dim.key]: opt.value };
                if (capability === "video" && !videoComboAllowed(capabilityConfig, nextSelector)) continue;
                next.push({
                    selector: nextSelector,
                    cells: { ...seed.cells, [dim.key]: opt.label },
                    labels: [...seed.labels, opt.label],
                    impliedImageTier: seed.impliedImageTier,
                });
            }
        }
        seeds = next;
    }

    return { cols, effectiveKeys, seeds };
}

/** 从来源档位复制定价、成本与上游模型 ID，但剥离旧 id 以避免扩维后多行复用同 id。 */
function inheritTierPricing(
    source: TierForm,
    targetName: string,
    targetSelector: Record<string, string>,
    billingMode: string,
    preserveId: boolean,
): TierForm {
    const base = emptyTier(source.billingMode || billingMode);
    return {
        ...base,
        ...source,
        id: preserveId ? source.id : undefined,
        name: targetName,
        selector: { ...targetSelector },
        billingMode: source.billingMode || billingMode,
        enabled: source.enabled !== false,
        priceConfigured: source.priceConfigured !== false,
    };
}

/**
 * 为目标矩阵单元查找最佳继承来源：
 * 1. 精确签名命中（完全相同 selector）→ 原地继承并保留 id；
 * 2. 父子集精确继承（扩维场景，含 K 档耦合 size 隐含 imageResolution）→ 取匹配键数最多的父档位；
 * 3. 超集精确继承（缩维场景）→ 从包含当前 selector 的旧主矩阵档位中取第一条继承；
 * 4. 回退兜底档或默认种子档。
 */
function resolveInheritedMatrixTier(
    seed: MatrixSeed,
    effectiveKeys: string[],
    exactBySig: Map<string, TierForm>,
    candidatePool: TierForm[],
    fallbackSeed: TierForm,
    defaultBillingMode: string,
): TierForm {
    const sig = canonicalSig(seed.selector, effectiveKeys);
    const exactHit = exactBySig.get(sig);
    if (exactHit) {
        return inheritTierPricing(exactHit, seed.labels.join(" · "), seed.selector, defaultBillingMode, true);
    }

    // 构造扩维匹配上下文（耦合尺寸额外附带隐含 imageResolution 以支持从分辨率扩维到像素尺寸）。
    const extendedTarget: Record<string, string> = { ...seed.selector };
    if (seed.impliedImageTier && !extendedTarget.imageResolution) {
        extendedTarget.imageResolution = seed.impliedImageTier;
    }

    // 2. 父子集匹配：候选档位的所有 selector 键值均被当前新单元包含，取覆盖键数最多的父档。
    let bestParent: TierForm | null = null;
    let bestParentMatchCount = 0;
    for (const candidate of candidatePool) {
        const entries = activeSelectorEntries(candidate.selector);
        if (entries.length === 0) continue;
        const isSubset = entries.every(([k, v]) => extendedTarget[k] === v);
        if (isSubset && entries.length > bestParentMatchCount) {
            bestParent = candidate;
            bestParentMatchCount = entries.length;
        }
    }
    if (bestParent) {
        return inheritTierPricing(bestParent, seed.labels.join(" · "), seed.selector, defaultBillingMode, false);
    }

    // 3. 超集匹配（缩维场景）：当前新单元的全部 selector 键值被旧候选包含，优先复用同维度前缀的既有价档。
    const targetEntries = activeSelectorEntries(seed.selector);
    if (targetEntries.length > 0) {
        const supersetHit = candidatePool.find((candidate) => {
            const rec = Object.fromEntries(activeSelectorEntries(candidate.selector));
            return targetEntries.every(([k, v]) => rec[k] === v);
        });
        if (supersetHit) {
            return inheritTierPricing(supersetHit, seed.labels.join(" · "), seed.selector, defaultBillingMode, false);
        }
    }

    return inheritTierPricing(fallbackSeed, seed.labels.join(" · "), seed.selector, defaultBillingMode, false);
}

/**
 * 将当前 tiers 按「主矩阵行 / 特例覆盖行 / 默认兜底行」三层清晰归类，供表格同表分层渲染。
 */
export function classifyPricingTiers(
    capability: string,
    capabilityConfig: Record<string, unknown> | null,
    plan: PricingCatalogPlan,
    activeDimKeys: string[],
    tiers: TierForm[],
): ClassifiedPricingRows {
    const { cols, effectiveKeys, seeds } = generateMatrixBlueprint(capability, capabilityConfig, plan, activeDimKeys);
    const seedBySig = new Map<string, MatrixSeed>();
    for (const seed of seeds) {
        seedBySig.set(canonicalSig(seed.selector, effectiveKeys), seed);
    }

    const matrixItems: ClassifiedPricingRows["matrixItems"] = [];
    const exceptionItems: ClassifiedPricingRows["exceptionItems"] = [];
    let fallbackItem: ClassifiedPricingRows["fallbackItem"] = null;

    tiers.forEach((tier, tierIndex) => {
        const entries = activeSelectorEntries(tier.selector);
        if (entries.length === 0) {
            if (!fallbackItem) fallbackItem = { tierIndex, tier };
            else {
                exceptionItems.push({
                    tierIndex,
                    tier,
                    summary: tier.name || `价格档 ${tierIndex + 1}`,
                });
            }
            return;
        }
        const rec = Object.fromEntries(entries);
        if (
            effectiveKeys.length > 0 &&
            entries.length === effectiveKeys.length &&
            effectiveKeys.every((k) => Boolean(rec[k]))
        ) {
            const sig = canonicalSig(rec, effectiveKeys);
            const seed = seedBySig.get(sig);
            if (seed) {
                matrixItems.push({ tierIndex, tier, cells: seed.cells });
                return;
            }
        }
        const summary = entries.map(([k, v]) => formatPricingSkuValue(capability, k, v)).join(" · ");
        exceptionItems.push({ tierIndex, tier, summary: summary || tier.name || `特例 ${tierIndex + 1}` });
    });

    return { cols, effectiveMatrixKeys: effectiveKeys, matrixItems, exceptionItems, fallbackItem };
}

/**
 * 将扁平 priceTiers[] 解析为显式正交 PricingEditorState（唯一解析入口）。
 */
export function parsePricingEditorState(input: {
    capability: string;
    capabilityConfig: Record<string, unknown> | null;
    plan: PricingCatalogPlan;
    billingMode: string;
    priceCurrency: string;
    tiers: TierForm[];
    modeOverride?: PricingDisplayMode | null;
    activeDimKeysOverride?: string[] | null;
}): PricingEditorState {
    const { capability, capabilityConfig, plan, billingMode, priceCurrency, tiers, modeOverride, activeDimKeysOverride } = input;
    const supportsSku = plan.dims.length > 0;
    const inferred = inferPricingMode(capability, tiers);
    const mode: PricingDisplayMode = !supportsSku ? "flat" : modeOverride ?? inferred.mode;

    if (mode === "flat") {
        const fallback = tiers.find((t) => activeSelectorEntries(t.selector).length === 0) || tiers[0] || emptyTier(billingMode);
        return {
            mode: "flat",
            billingMode,
            priceCurrency,
            activeDims: [],
            matrixCells: {},
            exceptions: [],
            fallback,
        };
    }

    const validDimSet = new Set(plan.dims.map((d) => d.key));
    const activeDims = (activeDimKeysOverride ?? inferred.activeDimKeys).filter((k) => validDimSet.has(k));
    const classified = classifyPricingTiers(capability, capabilityConfig, plan, activeDims, tiers);
    const matrixCells: Record<string, TierForm> = {};
    for (const item of classified.matrixItems) {
        const rec = Object.fromEntries(activeSelectorEntries(item.tier.selector));
        const sig = canonicalSig(rec, classified.effectiveMatrixKeys);
        matrixCells[sig] = item.tier;
    }

    return {
        mode: "sku",
        billingMode,
        priceCurrency,
        activeDims,
        matrixCells,
        exceptions: classified.exceptionItems.map((item) => item.tier),
        fallback: classified.fallbackItem?.tier ?? null,
    };
}

/**
 * 将显式正交 PricingEditorState 纯函数编译回后端契约 priceTiers[]。
 */
export function compilePricingEditorState(
    state: PricingEditorState,
    context: {
        capability: string;
        capabilityConfig: Record<string, unknown> | null;
        plan: PricingCatalogPlan;
    },
): TierForm[] {
    const { capability, capabilityConfig, plan } = context;
    if (state.mode === "flat" || state.activeDims.length === 0) {
        const base = state.fallback || Object.values(state.matrixCells)[0] || emptyTier(state.billingMode);
        return [
            {
                ...emptyTier(state.billingMode),
                ...base,
                name: "默认",
                selector: {},
                billingMode: base.billingMode || state.billingMode,
            },
        ];
    }

    const { effectiveKeys, seeds } = generateMatrixBlueprint(capability, capabilityConfig, plan, state.activeDims);
    const matrixRows: TierForm[] = [];
    for (const seed of seeds) {
        const sig = canonicalSig(seed.selector, effectiveKeys);
        const existing = state.matrixCells[sig];
        if (existing) {
            matrixRows.push({
                ...existing,
                name: seed.labels.join(" · "),
                selector: { ...seed.selector },
            });
        }
    }

    const result = [...matrixRows, ...state.exceptions];
    if (state.fallback) {
        result.push({
            ...state.fallback,
            name: "默认兜底",
            selector: {},
        });
    }
    return result.length > 0 ? result : [emptyTier(state.billingMode)];
}

/**
 * 顶层计费方式变更时统一同步所有档位的 billingMode，确保顶层下拉全局驱动表单与提交契约。
 */
export function applyBillingModeToTiers(tiers: TierForm[], nextBillingMode: string): TierForm[] {
    const mode = nextBillingMode || "fixed_request";
    if (!tiers.length) return [emptyTier(mode)];
    return tiers.map((tier) => ({
        ...tier,
        billingMode: mode,
    }));
}

/**
 * 正交维度增减变换：
 * - 扩维时按父子集精确继承既有售价、成本与独立上游 ID；
 * - 缩维时干净收敛，旧主矩阵派生行绝不污染 exceptions 造成假特例；
 * - 取消最后一个维度时自动收敛回基础定价（一口价模式）。
 */
export function transformPricingEditorDims(input: {
    state: PricingEditorState;
    capability: string;
    capabilityConfig: Record<string, unknown> | null;
    plan: PricingCatalogPlan;
    nextDims: string[];
    keepFallback?: boolean;
}): PricingEditorState {
    const { state, capability, capabilityConfig, plan, nextDims, keepFallback } = input;
    const validDimSet = new Set(plan.dims.map((d) => d.key));
    const normalizedNextDims = nextDims.filter((k) => validDimSet.has(k));
    const oldMatrixTiers = Object.values(state.matrixCells);
    const seedBase = state.fallback || oldMatrixTiers[0] || state.exceptions[0] || emptyTier(state.billingMode);

    // 取消最后一个维度时自动收敛回基础一口价，避免空表格状态。
    if (normalizedNextDims.length === 0) {
        return {
            ...state,
            mode: "flat",
            activeDims: [],
            matrixCells: {},
            exceptions: [],
            fallback: {
                ...emptyTier(state.billingMode),
                ...seedBase,
                name: "默认",
                selector: {},
                billingMode: state.billingMode || seedBase.billingMode,
            },
        };
    }

    const { effectiveKeys, seeds } = generateMatrixBlueprint(capability, capabilityConfig, plan, normalizedNextDims);
    if (effectiveKeys.length === 0) {
        return {
            ...state,
            mode: "flat",
            activeDims: [],
            matrixCells: {},
            exceptions: [],
            fallback: {
                ...emptyTier(state.billingMode),
                ...seedBase,
                name: "默认",
                selector: {},
                billingMode: state.billingMode || seedBase.billingMode,
            },
        };
    }

    // 所有可继承来源（旧主矩阵 + 旧特例），建立精确匹配表。
    const allSources = [...oldMatrixTiers, ...state.exceptions];
    const exactBySig = new Map<string, TierForm>();
    for (const tier of allSources) {
        const entries = activeSelectorEntries(tier.selector);
        if (entries.length !== effectiveKeys.length) continue;
        const rec = Object.fromEntries(entries);
        if (effectiveKeys.every((k) => Boolean(rec[k]))) {
            const sig = canonicalSig(rec, effectiveKeys);
            if (!exactBySig.has(sig)) exactBySig.set(sig, tier);
        }
    }

    const nextMatrixCells: Record<string, TierForm> = {};
    for (const seed of seeds) {
        const sig = canonicalSig(seed.selector, effectiveKeys);
        nextMatrixCells[sig] = resolveInheritedMatrixTier(
            seed,
            effectiveKeys,
            exactBySig,
            allSources,
            seedBase,
            state.billingMode,
        );
    }

    // 缩维与扩维均严格只从真实 state.exceptions 过滤高优先级特例，绝不把旧主矩阵派生行误转为特例。
    const nextExceptions = state.exceptions.filter((tier) => {
        const entries = activeSelectorEntries(tier.selector);
        return entries.length > effectiveKeys.length;
    });

    const shouldKeepFallback = keepFallback ?? Boolean(state.fallback);
    const nextFallback: TierForm | null = shouldKeepFallback
        ? state.fallback
            ? { ...state.fallback, name: "默认兜底", selector: {} }
            : {
                  ...emptyTier(seedBase.billingMode || state.billingMode),
                  ...seedBase,
                  id: undefined,
                  name: "默认兜底",
                  selector: {},
                  enabled: true,
              }
        : null;

    return {
        ...state,
        mode: "sku",
        activeDims: normalizedNextDims,
        matrixCells: nextMatrixCells,
        exceptions: nextExceptions,
        fallback: nextFallback,
    };
}

/**
 * 切换规格维度复选框时重建 tiers（基于显式正交状态机）：
 * - 生成合法主矩阵行并按父子集/超集精确继承既有售价、成本与独立上游 ID；
 * - 缩维时仅保留真正的特例覆盖行，绝不把旧主矩阵派生行误转为假特例；
 * - 取消最后一个维度时自动收敛为单条默认档位。
 */
export function syncPricingTiersForActiveDims(input: {
    capability: string;
    capabilityConfig: Record<string, unknown> | null;
    plan: PricingCatalogPlan;
    activeDimKeys: string[];
    previousDimKeys?: string[];
    existingTiers: TierForm[];
    defaultBillingMode: string;
    keepFallback?: boolean;
}): TierForm[] {
    const {
        capability,
        capabilityConfig,
        plan,
        activeDimKeys,
        previousDimKeys,
        existingTiers,
        defaultBillingMode,
        keepFallback,
    } = input;

    const prevState = parsePricingEditorState({
        capability,
        capabilityConfig,
        plan,
        billingMode: defaultBillingMode,
        priceCurrency: "credits",
        tiers: existingTiers,
        modeOverride: previousDimKeys ? (previousDimKeys.length > 0 ? "sku" : "flat") : undefined,
        activeDimKeysOverride: previousDimKeys,
    });

    const fallbackExisting = existingTiers.find((t) => activeSelectorEntries(t.selector).length === 0) || null;
    const shouldKeepFallback = keepFallback ?? Boolean(fallbackExisting && existingTiers.length > 1);

    const nextState = transformPricingEditorDims({
        state: prevState,
        capability,
        capabilityConfig,
        plan,
        nextDims: activeDimKeys,
        keepFallback: shouldKeepFallback,
    });

    return compilePricingEditorState(nextState, { capability, capabilityConfig, plan });
}
