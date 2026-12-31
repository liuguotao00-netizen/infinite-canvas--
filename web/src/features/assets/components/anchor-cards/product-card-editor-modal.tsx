import { useEffect, useMemo, useRef, useState, type JSX } from "react";
import { ArrowUpToLine, FileText, ImageIcon, ImagePlus, Package, Plus, Scissors, ShieldAlert, ShieldCheck, Sparkles, Trash2, Wand2 } from "lucide-react";
import { App, Button, Checkbox, Input, Segmented, Select } from "antd";
import { nanoid } from "nanoid";

import type { AnalyzeProductCardResult } from "@/shared/api/anchor-cards";
import { resourceIdFromStorageKey } from "@/shared/api/resources";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import { replaceAdViolationTerm, scanAdCompliance } from "@/shared/lib/ad-compliance";
import {
    MAX_PRODUCT_IMAGES,
    PRODUCT_IMAGE_ANGLE_OPTIONS,
    getTransparentCheckerboardStyle,
    normalizeProductCardData,
    productImageAngleLabel,
    sanitizeProductCardForPersist,
    toggleProductActiveImage,
    upsertProductCutoutImage,
} from "@/shared/lib/anchor-cards";
import { cn } from "@/shared/lib/utils";
import type { CanvasProductCardData, CanvasProductImage } from "@/shared/types/canvas-node";
import { AnchorCardStudioModal, StudioField, StudioSection, StudioTabs, type StudioTabOption } from "./anchor-card-studio-shell";

export type ProductCardEditorModalProps = {
    open: boolean;
    value: CanvasProductCardData;
    title?: string;
    readOnly?: boolean;
    saving?: boolean;
    analyzing?: boolean;
    removingBgImageId?: string | null;
    sourceCardId?: string;
    sourceCardRevision?: number;
    remoteRevision?: number;
    onClose: () => void;
    onSubmit: (next: CanvasProductCardData) => void | Promise<void>;
    onUploadImage?: (file: File) => Promise<{ storageKey?: string; previewUrl: string }>;
    onRemoveBackgroundToCutout?: (image: CanvasProductImage, current: CanvasProductCardData) => Promise<CanvasProductImage | null>;
    onAnalyzeImages?: (imageStorageKeys: string[], current: CanvasProductCardData) => Promise<AnalyzeProductCardResult | null>;
    onSaveToLibrary?: (current: CanvasProductCardData) => void | Promise<void>;
    onSyncFromLibrary?: () => void | Promise<void>;
};

type ProductStudioTab = "facts" | "media" | "selling";

const CUTOUT_CHECKERBOARD_DARK = getTransparentCheckerboardStyle("dark", 18);
const CUTOUT_CHECKERBOARD_LIGHT = getTransparentCheckerboardStyle("neutral", 12);

function createEditorDraft(value: CanvasProductCardData): CanvasProductCardData {
    const normalized = normalizeProductCardData(value);
    return {
        ...normalized,
        sellingPoints: [...normalized.sellingPoints],
        activeImageIds: [...normalized.activeImageIds],
        images: normalized.images.map((img) => ({ ...img })),
    };
}

function ProductThumb({ image }: { image: CanvasProductImage }) {
    const { url, missing } = useResourceAccessState(image.storageKey, image.previewUrl || "");
    const isCutout = image.angle === "cutout";
    if (!url || missing) {
        return (
            <span className="grid size-14 shrink-0 place-items-center rounded-lg bg-zinc-200/70 text-zinc-400 dark:bg-zinc-800 dark:text-zinc-500">
                <Package className="size-5" />
            </span>
        );
    }
    return (
        <span
            className="flex size-14 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-zinc-100 dark:bg-zinc-900"
            style={isCutout ? CUTOUT_CHECKERBOARD_LIGHT : undefined}
        >
            <img src={url} alt={productImageAngleLabel(image.angle)} className={cn("h-full w-full", isCutout ? "object-contain p-1" : "object-cover")} draggable={false} />
        </span>
    );
}

/** 左侧影策风格商品海报展台：透明抠图自动切棋盘格展台，底部展示标题、视觉锚点、激活图与风险词状态。 */
function ProductStudioStage({
    draft,
    activeImage,
    version,
    readOnly,
    totalViolations,
    onSelectImage,
    onJumpMedia,
    onJumpSelling,
}: {
    draft: CanvasProductCardData;
    activeImage: CanvasProductImage | null;
    version?: number;
    readOnly: boolean;
    totalViolations: number;
    onSelectImage: (imageId: string) => void;
    onJumpMedia: () => void;
    onJumpSelling: () => void;
}) {
    const { url, missing } = useResourceAccessState(activeImage?.storageKey, activeImage?.previewUrl || "");
    const cover = !missing ? url : "";
    const isCutout = activeImage?.angle === "cutout";
    const activeOrder = activeImage ? draft.activeImageIds.indexOf(activeImage.id) + 1 : 0;

    return (
        <section
            className="relative isolate min-h-0 overflow-hidden bg-[#101014] text-white"
            style={cover && isCutout ? CUTOUT_CHECKERBOARD_DARK : undefined}
            aria-label={draft.name || "商品展台"}
        >
            {cover ? (
                <>
                    {!isCutout ? (
                        <img src={cover} alt="" aria-hidden className="absolute inset-0 -z-10 h-full w-full scale-125 object-cover opacity-42 blur-3xl saturate-125" draggable={false} />
                    ) : null}
                    <img
                        src={cover}
                        alt={draft.name || "商品主图"}
                        className="absolute inset-0 h-full w-full object-contain px-8 pb-36 pt-14 drop-shadow-[0_26px_52px_rgba(0,0,0,0.48)]"
                        draggable={false}
                    />
                </>
            ) : (
                <div className="absolute inset-0 grid place-items-center bg-[radial-gradient(circle_at_50%_40%,rgba(255,255,255,0.08),transparent_62%)] pb-24">
                    <div className="text-center">
                        <span className="mx-auto grid size-24 place-items-center rounded-2xl border border-white/14 bg-white/[0.03] text-white/65">
                            <Package className="size-9 stroke-[1.4]" />
                        </span>
                        <p className="mt-4 text-xs text-white/45">{missing ? "当前商品图已清理" : "暂无商品图，前往「实拍与抠图」上传并一键识图"}</p>
                        {!readOnly ? (
                            <button
                                type="button"
                                onClick={onJumpMedia}
                                className="mt-2.5 inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-white/18 bg-white/10 px-3 py-1 text-xs text-white/85 transition hover:bg-white/16"
                            >
                                <ImagePlus className="size-3.5" />
                                上传商品实拍图
                            </button>
                        ) : null}
                    </div>
                </div>
            )}

            <div className="pointer-events-none absolute inset-x-0 bottom-0 h-1/2 bg-gradient-to-t from-black/90 via-black/48 to-transparent" />
            <div className="absolute inset-x-6 top-5 flex items-center justify-between gap-2">
                <span className="text-[11px] font-medium uppercase tracking-[0.22em] text-white/55">
                    PRODUCT{version ? ` · V${version}` : ""}
                </span>
                {activeImage ? (
                    <span className="inline-flex items-center gap-1.5 rounded-full border border-white/15 bg-black/45 px-2.5 py-0.5 text-[11px] text-white/85 backdrop-blur-xs">
                        <span>{productImageAngleLabel(activeImage.angle)}</span>
                        {activeOrder > 0 ? <span className="text-emerald-300">#{activeOrder}</span> : null}
                    </span>
                ) : null}
            </div>

            <div className="absolute inset-x-0 bottom-0 px-6 pb-6">
                {draft.images.length > 1 ? (
                    <div className="mb-3 flex flex-wrap gap-1.5">
                        {draft.images.map((img) => {
                            const selected = img.id === activeImage?.id;
                            const order = draft.activeImageIds.indexOf(img.id) + 1;
                            return (
                                <button
                                    key={img.id}
                                    type="button"
                                    onClick={() => onSelectImage(img.id)}
                                    className={cn(
                                        "inline-flex cursor-pointer items-center gap-1 rounded-full border px-2 py-0.5 text-[10.5px] backdrop-blur-xs transition",
                                        selected ? "border-white/60 bg-white text-zinc-950 font-medium" : "border-white/18 bg-black/45 text-white/80 hover:bg-black/65",
                                    )}
                                >
                                    <span>{productImageAngleLabel(img.angle)}</span>
                                    {order > 0 ? <span className={selected ? "text-zinc-500" : "text-emerald-300"}>#{order}</span> : null}
                                </button>
                            );
                        })}
                    </div>
                ) : null}

                <h2 className="m-0 truncate text-2xl font-semibold leading-tight tracking-tight text-white">{draft.name.trim() || "未命名商品"}</h2>
                <p className="mb-0 mt-1 line-clamp-1 text-xs leading-5 text-white/60">
                    {draft.visualAnchor?.trim() || "补充商品外观锚点与规格参数，连线生图/视频不走样"}
                </p>

                <div className="mt-3 flex flex-wrap items-center gap-2">
                    <button
                        type="button"
                        onClick={onJumpMedia}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-full border border-white/14 bg-white/10 px-2.5 py-0.5 text-[11px] text-white/80 transition hover:bg-white/18"
                    >
                        <ImageIcon className="size-3" />
                        {draft.activeImageIds.length}/{draft.images.length} 图生效
                    </button>
                    {totalViolations > 0 ? (
                        <button
                            type="button"
                            onClick={onJumpSelling}
                            className="inline-flex cursor-pointer items-center gap-1 rounded-full border border-rose-400/40 bg-rose-500/25 px-2.5 py-0.5 text-[11px] text-rose-200 transition hover:bg-rose-500/35"
                        >
                            <ShieldAlert className="size-3" />
                            {totalViolations} 处风险词
                        </button>
                    ) : null}
                </div>
            </div>
        </section>
    );
}

/** 商品卡 Studio 编辑弹窗（L3 受控组件）：对齐影策双栏结构，左沉浸式展台 + 右 3-Tab 清爽工作区。 */
export function ProductCardEditorModal({
    open,
    value,
    title = "商品事实卡档案",
    readOnly = false,
    saving = false,
    analyzing = false,
    removingBgImageId = null,
    sourceCardId,
    sourceCardRevision,
    remoteRevision,
    onClose,
    onSubmit,
    onUploadImage,
    onRemoveBackgroundToCutout,
    onAnalyzeImages,
    onSaveToLibrary,
    onSyncFromLibrary,
}: ProductCardEditorModalProps): JSX.Element {
    const { message } = App.useApp();
    const [draft, setDraft] = useState<CanvasProductCardData>(() => createEditorDraft(value));
    const [tab, setTab] = useState<ProductStudioTab>("facts");
    const [selectedImageId, setSelectedImageId] = useState("");
    const [uploadingImage, setUploadingImage] = useState(false);
    const [localAnalyzing, setLocalAnalyzing] = useState(false);
    const [analyzeMode, setAnalyzeMode] = useState<"fill-empty" | "overwrite">("fill-empty");
    const [analyzeWarnings, setAnalyzeWarnings] = useState<string[]>([]);
    const [savingToLib, setSavingToLib] = useState(false);
    const [syncingFromLib, setSyncingFromLib] = useState(false);
    const [nameError, setNameError] = useState(false);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const patchDraft = (patch: Partial<CanvasProductCardData>) => setDraft((prev) => ({ ...prev, ...patch }));

    // 用序列化值判断外部数据是否真正变更，配合 prevOpenRef 防止父组件重渲染（如 AI 识图 / 去背 loading 切换）重置用户草稿。
    const externalValueKey = useMemo(() => JSON.stringify(createEditorDraft(value)), [value]);
    const prevOpenRef = useRef(false);
    useEffect(() => {
        if (!open) {
            prevOpenRef.current = false;
            return;
        }
        const initial = JSON.parse(externalValueKey) as CanvasProductCardData;
        setDraft(initial);
        setSelectedImageId((prev) =>
            prevOpenRef.current && prev && initial.images.some((img) => img.id === prev)
                ? prev
                : initial.images[0]?.id || "",
        );
        setNameError(false);
        if (!prevOpenRef.current) {
            setTab("facts");
            setAnalyzeWarnings([]);
        }
        prevOpenRef.current = true;
    }, [open, externalValueKey]);

    const activeImage = useMemo(() => draft.images.find((img) => img.id === selectedImageId) ?? draft.images[0] ?? null, [draft.images, selectedImageId]);
    const analyzableStorageKeys = useMemo(() => draft.images.map((img) => img.storageKey?.trim() || "").filter((key) => Boolean(resourceIdFromStorageKey(key))), [draft.images]);
    const sellingPointViolations = useMemo(() => draft.sellingPoints.map((p) => scanAdCompliance(p)), [draft.sellingPoints]);
    const totalViolations = useMemo(() => sellingPointViolations.reduce((acc, list) => acc + list.length, 0), [sellingPointViolations]);

    const tabOptions = useMemo<ReadonlyArray<StudioTabOption<ProductStudioTab>>>(
        () => [
            { value: "facts", label: "商品事实", icon: <FileText /> },
            {
                value: "media",
                label: "实拍与抠图",
                icon: <ImageIcon />,
                badge: <span className="rounded-full bg-zinc-100 px-1.5 py-0.5 text-[10px] font-medium tabular-nums text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400">{draft.images.length}</span>,
            },
            {
                value: "selling",
                label: "卖点与合规",
                icon: totalViolations > 0 ? <ShieldAlert className="text-rose-500" /> : <ShieldCheck />,
                badge: totalViolations > 0 ? <span className="rounded-full bg-rose-500/15 px-1.5 py-0.5 text-[10px] font-medium text-rose-600 dark:text-rose-300">{totalViolations}</span> : undefined,
            },
        ],
        [draft.images.length, totalViolations],
    );

    const handleUploadFile = async (file?: File) => {
        if (!file || !onUploadImage || readOnly) return;
        if (draft.images.length >= MAX_PRODUCT_IMAGES) return void message.warning(`商品图最多上传 ${MAX_PRODUCT_IMAGES} 张`);
        if (!file.type.startsWith("image/")) return void message.error("请选择图片文件");
        setUploadingImage(true);
        try {
            const uploaded = await onUploadImage(file);
            const nextId = `pimg-${nanoid(6)}`;
            const nextImg: CanvasProductImage = { id: nextId, angle: draft.images.length === 0 ? "front" : "detail", storageKey: uploaded.storageKey, previewUrl: uploaded.previewUrl };
            setDraft((p) => ({ ...p, images: [...p.images, nextImg].slice(0, MAX_PRODUCT_IMAGES), activeImageIds: [...p.activeImageIds, nextId].slice(0, MAX_PRODUCT_IMAGES) }));
            setSelectedImageId(nextId);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "上传商品图失败");
        } finally {
            setUploadingImage(false);
        }
    };

    const toggleActiveImage = (imageId: string) => {
        if (readOnly) return;
        setDraft((p) => toggleProductActiveImage(p, imageId));
    };

    const setAsPrimaryImage = (imageId: string) => {
        if (readOnly) return;
        setDraft((p) => {
            const target = p.images.find((img) => img.id === imageId);
            return target ? { ...p, images: [target, ...p.images.filter((img) => img.id !== imageId)], activeImageIds: [imageId, ...p.activeImageIds.filter((id) => id !== imageId)].slice(0, MAX_PRODUCT_IMAGES) } : p;
        });
    };

    const removeImage = (imageId: string) => {
        if (readOnly) return;
        setDraft((p) => {
            const images = p.images.filter((img) => img.id !== imageId);
            if (selectedImageId === imageId) setSelectedImageId(images[0]?.id || "");
            return { ...p, images, activeImageIds: p.activeImageIds.filter((id) => id !== imageId) };
        });
    };

    const handleRemoveBg = async (img: CanvasProductImage) => {
        if (readOnly || !onRemoveBackgroundToCutout) return;
        const cutout = await onRemoveBackgroundToCutout(img, normalizeProductCardData(draft));
        if (!cutout) return;
        const nextCutoutId = cutout.id || `cutout-${nanoid(6)}`;
        setDraft((p) =>
            upsertProductCutoutImage(p, {
                ...cutout,
                id: nextCutoutId,
                label: cutout.label || "透明主体",
            }),
        );
        setSelectedImageId(nextCutoutId);
    };

    const handleAnalyze = async () => {
        if (readOnly || !onAnalyzeImages || !analyzableStorageKeys.length) return;
        setLocalAnalyzing(true);
        try {
            const res = await onAnalyzeImages(analyzableStorageKeys, normalizeProductCardData(draft));
            if (!res) return;
            const ow = analyzeMode === "overwrite";
            setDraft((p) => ({
                ...p,
                name: ow || !p.name.trim() ? res.name || p.name : p.name,
                visualAnchor: ow || !p.visualAnchor?.trim() ? res.visualAnchor || p.visualAnchor : p.visualAnchor,
                verifiedSpecs: ow || !p.verifiedSpecs?.trim() ? res.verifiedSpecs || p.verifiedSpecs : p.verifiedSpecs,
                sellingPoints: ow || !p.sellingPoints.some((s) => s.trim()) ? [...(res.sellingPoints || [])] : p.sellingPoints,
                avoidClaims: ow || !p.avoidClaims?.trim() ? res.avoidClaims || p.avoidClaims : p.avoidClaims,
            }));
            setAnalyzeWarnings(res.warnings || []);
            message.info("AI 识图草稿已填入，请按需微调后保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "AI 识图填卡失败");
        } finally {
            setLocalAnalyzing(false);
        }
    };

    const validateAndBuild = (): CanvasProductCardData | null => {
        if (!draft.name.trim()) {
            setNameError(true);
            setTab("facts");
            message.error("请填写商品名称");
            return null;
        }
        return normalizeProductCardData(draft);
    };

    return (
        <>
            <AnchorCardStudioModal
                open={open}
                ariaLabel={title}
                readOnly={readOnly}
                saving={saving}
                savingToLibrary={savingToLib}
                syncingFromLibrary={syncingFromLib}
                sourceCardId={sourceCardId}
                sourceCardRevision={sourceCardRevision}
                remoteRevision={remoteRevision}
                librarySaveLabel={sourceCardId ? "更新商品卡库" : "保存到商品卡库"}
                onClose={onClose}
                onSubmit={async () => {
                    const cleaned = validateAndBuild();
                    if (cleaned) await onSubmit(cleaned);
                }}
                onSaveToLibrary={
                    onSaveToLibrary
                        ? async () => {
                              const cleaned = validateAndBuild();
                              if (!cleaned) return;
                              setSavingToLib(true);
                              try {
                                  await onSaveToLibrary(sanitizeProductCardForPersist(cleaned));
                              } finally {
                                  setSavingToLib(false);
                              }
                          }
                        : undefined
                }
                onSyncFromLibrary={
                    onSyncFromLibrary
                        ? async () => {
                              setSyncingFromLib(true);
                              try {
                                  await onSyncFromLibrary();
                              } finally {
                                  setSyncingFromLib(false);
                              }
                          }
                        : undefined
                }
                stage={
                    <ProductStudioStage
                        draft={draft}
                        activeImage={activeImage}
                        version={sourceCardRevision}
                        readOnly={readOnly}
                        totalViolations={totalViolations}
                        onSelectImage={setSelectedImageId}
                        onJumpMedia={() => setTab("media")}
                        onJumpSelling={() => setTab("selling")}
                    />
                }
                tabs={<StudioTabs value={tab} options={tabOptions} ariaLabel="商品卡工作区标签" onChange={setTab} />}
            >
                {tab === "facts" ? (
                    <div className="space-y-6">
                        <StudioField label="商品名称" required>
                            <Input
                                variant="filled"
                                size="large"
                                disabled={readOnly}
                                maxLength={120}
                                status={nameError ? "error" : undefined}
                                value={draft.name}
                                placeholder="如：极简保温随行杯 450ml"
                                className="!text-base !font-medium"
                                onChange={(e) => {
                                    setNameError(false);
                                    patchDraft({ name: e.target.value });
                                }}
                            />
                        </StudioField>

                        <StudioSection title="外观锚点与核对规格">
                            <div className="grid grid-cols-2 gap-x-3.5 gap-y-3.5">
                                <StudioField label="外观视觉锚点（配色、材质、结构、Logo 位置）">
                                    <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 5 }} disabled={readOnly} maxLength={2000} value={draft.visualAnchor || ""} placeholder="如：哑光燕麦白杯身、金色细环杯盖、正面居中细体 Logo" onChange={(e) => patchDraft({ visualAnchor: e.target.value })} />
                                </StudioField>
                                <StudioField label="已核对规格与配件清单">
                                    <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={2000} value={draft.verifiedSpecs || ""} placeholder="如：316 不锈钢内胆、450ml 容量、附带硅胶茶隔" onChange={(e) => patchDraft({ verifiedSpecs: e.target.value })} />
                                </StudioField>
                            </div>
                        </StudioSection>
                    </div>
                ) : null}

                {tab === "media" ? (
                    <div className="space-y-6">
                        {!readOnly && onAnalyzeImages ? (
                            <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-xl bg-zinc-100/85 px-4 py-3 dark:bg-zinc-900/90">
                                <div className="flex min-w-0 items-center gap-2 text-xs text-zinc-700 dark:text-zinc-200">
                                    <Sparkles className="size-4 shrink-0 text-indigo-500" />
                                    <span className="truncate font-medium">AI 识图填卡</span>
                                    <Segmented size="small" value={analyzeMode} options={[{ label: "仅补空", value: "fill-empty" }, { label: "覆盖草稿", value: "overwrite" }]} onChange={(v) => setAnalyzeMode(v as "fill-empty" | "overwrite")} />
                                </div>
                                <Button size="small" type="primary" icon={<Wand2 className="size-3.5" />} loading={analyzing || localAnalyzing} disabled={!analyzableStorageKeys.length} onClick={() => void handleAnalyze()}>
                                    {analyzableStorageKeys.length ? `识别 ${analyzableStorageKeys.length} 张图` : "先上传商品图"}
                                </Button>
                                {analyzeWarnings.length ? (
                                    <ul className="m-0 w-full list-disc space-y-0.5 pl-4 text-[11px] text-amber-700 dark:text-amber-300">
                                        {analyzeWarnings.map((w, i) => <li key={i}>{w}</li>)}
                                    </ul>
                                ) : null}
                            </div>
                        ) : null}

                        <StudioSection
                            title={`商品图与透明主体（${draft.images.length}/${MAX_PRODUCT_IMAGES}）`}
                            extra={
                                !readOnly && onUploadImage ? (
                                    <Button size="small" type="primary" icon={<ImagePlus className="size-3.5" />} loading={uploadingImage} disabled={draft.images.length >= MAX_PRODUCT_IMAGES} onClick={() => fileInputRef.current?.click()}>
                                        上传图片
                                    </Button>
                                ) : null
                            }
                        >
                            {draft.images.length === 0 ? (
                                <div className="rounded-xl bg-zinc-50 px-4 py-10 text-center text-xs text-zinc-400 dark:bg-zinc-900/50 dark:text-zinc-500">
                                    上传 1–5 张商品实拍图或透明抠图主体，勾选的图片将按主图优先顺序传入下游生图/视频节点
                                </div>
                            ) : (
                                <div className="space-y-2.5">
                                    {draft.images.map((img, idx) => {
                                        const order = draft.activeImageIds.indexOf(img.id) + 1;
                                        const isSelected = img.id === activeImage?.id;
                                        return (
                                            <div
                                                key={img.id}
                                                onClick={() => setSelectedImageId(img.id)}
                                                className={cn(
                                                    "flex cursor-pointer flex-wrap items-center gap-3 rounded-xl border p-2.5 transition",
                                                    isSelected
                                                        ? "border-zinc-900 bg-zinc-900/[0.04] dark:border-zinc-100 dark:bg-white/[0.06]"
                                                        : "border-zinc-200/80 hover:border-zinc-400 dark:border-zinc-800 dark:hover:border-zinc-600",
                                                )}
                                            >
                                                <ProductThumb image={img} />
                                                <div className="flex min-w-0 flex-1 flex-col gap-1.5" onClick={(e) => e.stopPropagation()}>
                                                    <div className="flex flex-wrap items-center gap-2">
                                                        <Select
                                                            size="small"
                                                            variant="filled"
                                                            disabled={readOnly}
                                                            className="w-28"
                                                            value={img.angle}
                                                            options={[...PRODUCT_IMAGE_ANGLE_OPTIONS]}
                                                            onChange={(angle) => setDraft((p) => ({ ...p, images: p.images.map((it) => (it.id === img.id ? { ...it, angle } : it)) }))}
                                                        />
                                                        <Checkbox disabled={readOnly} checked={order > 0} onChange={() => toggleActiveImage(img.id)}>
                                                            <span className="text-xs text-zinc-600 dark:text-zinc-300">{order > 0 ? `参与生成 #${order}` : "仅留档"}</span>
                                                        </Checkbox>
                                                    </div>
                                                    {!readOnly ? (
                                                        <div className="flex flex-wrap items-center gap-1.5">
                                                            {idx > 0 ? (
                                                                <Button size="small" type="text" icon={<ArrowUpToLine className="size-3" />} onClick={() => setAsPrimaryImage(img.id)}>
                                                                    设为首图
                                                                </Button>
                                                            ) : null}
                                                            {img.angle !== "cutout" && onRemoveBackgroundToCutout ? (
                                                                <Button size="small" type="text" icon={<Scissors className="size-3" />} loading={removingBgImageId === img.id} onClick={() => void handleRemoveBg(img)}>
                                                                    一键去背为透明主体
                                                                </Button>
                                                            ) : null}
                                                            <Button size="small" type="text" danger icon={<Trash2 className="size-3" />} onClick={() => removeImage(img.id)}>
                                                                删除
                                                            </Button>
                                                        </div>
                                                    ) : null}
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </StudioSection>
                    </div>
                ) : null}

                {tab === "selling" ? (
                    <div className="space-y-7">
                        <StudioSection
                            title={`核心卖点（${draft.sellingPoints.length}）`}
                            extra={
                                !readOnly ? (
                                    <Button size="small" icon={<Plus className="size-3.5" />} onClick={() => patchDraft({ sellingPoints: [...draft.sellingPoints, ""] })}>
                                        添加卖点
                                    </Button>
                                ) : null
                            }
                        >
                            {draft.sellingPoints.length === 0 ? (
                                <div className="rounded-xl bg-zinc-50 px-4 py-6 text-center text-xs text-zinc-400 dark:bg-zinc-900/50 dark:text-zinc-500">
                                    暂无核心卖点，可点击右上添加或前往「实拍与抠图」使用 AI 识图自动生成草稿
                                </div>
                            ) : (
                                <div className="space-y-2.5">
                                    {draft.sellingPoints.map((point, idx) => {
                                        const violations = sellingPointViolations[idx] || [];
                                        const hasHigh = violations.some((v) => v.severity === "high");
                                        return (
                                            <div key={idx} className="space-y-1.5">
                                                <div className="flex items-center gap-2">
                                                    <Input
                                                        variant="filled"
                                                        disabled={readOnly}
                                                        status={violations.length ? (hasHigh ? "error" : "warning") : undefined}
                                                        value={point}
                                                        placeholder={`卖点 ${idx + 1}（输入时自动检测《广告法》风险词）`}
                                                        onChange={(e) => {
                                                            const next = [...draft.sellingPoints];
                                                            next[idx] = e.target.value;
                                                            patchDraft({ sellingPoints: next });
                                                        }}
                                                    />
                                                    {!readOnly ? (
                                                        <Button size="small" type="text" danger icon={<Trash2 className="size-3.5" />} aria-label="删除卖点" onClick={() => patchDraft({ sellingPoints: draft.sellingPoints.filter((_, i) => i !== idx) })} />
                                                    ) : null}
                                                </div>
                                                {violations.length ? (
                                                    <div className={cn("space-y-1 rounded-lg px-3 py-2 text-[11px]", hasHigh ? "bg-rose-500/10 text-rose-700 dark:text-rose-300" : "bg-amber-500/12 text-amber-800 dark:text-amber-300")}>
                                                        {violations.map((v) => (
                                                            <div key={v.term} className="flex flex-wrap items-center justify-between gap-2">
                                                                <span className="min-w-0 flex-1">
                                                                    <strong>「{v.term}」</strong>（{v.category}）：{v.suggestion}
                                                                </span>
                                                                {!readOnly ? (
                                                                    <button
                                                                        type="button"
                                                                        onClick={() => {
                                                                            const next = [...draft.sellingPoints];
                                                                            next[idx] = replaceAdViolationTerm(next[idx] || "", v.term, v.replacement);
                                                                            patchDraft({ sellingPoints: next });
                                                                        }}
                                                                        className="shrink-0 cursor-pointer rounded-md border border-current/35 bg-transparent px-2 py-0.5 text-[11px] font-medium hover:opacity-80"
                                                                    >
                                                                        {v.replacement ? `替换为「${v.replacement}」` : "移除风险词"}
                                                                    </button>
                                                                ) : null}
                                                            </div>
                                                        ))}
                                                    </div>
                                                ) : null}
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </StudioSection>

                        <StudioSection title="合规边界">
                            <StudioField label="禁编造约束（严禁 AI 杜撰的功效 / 认证）">
                                <Input.TextArea variant="filled" autoSize={{ minRows: 2, maxRows: 4 }} disabled={readOnly} maxLength={2000} value={draft.avoidClaims || ""} placeholder="如：严禁宣称医疗治疗功效、严禁编造专利证书号" onChange={(e) => patchDraft({ avoidClaims: e.target.value })} />
                            </StudioField>
                        </StudioSection>
                    </div>
                ) : null}
            </AnchorCardStudioModal>

            <input ref={fileInputRef} type="file" accept="image/*" className="hidden" onChange={(e) => { void handleUploadFile(e.target.files?.[0]); e.target.value = ""; }} />
        </>
    );
}
