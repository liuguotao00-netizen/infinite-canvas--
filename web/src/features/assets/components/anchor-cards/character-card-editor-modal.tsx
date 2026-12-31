/**
 * 角色卡 Studio 编辑弹窗（L3 受控组件，归属 features/assets）：
 * 完整对齐影策 CharacterStudio 双栏架构与交互：
 * - 左栏：沉浸式海报舞台（模糊氛围底 + 立绘 + 左上 CHARACTER · vN + 底部角色名与原地播放/暂停试听胶囊）；
 * - 右栏：三等分「资料 / 形象 / 声音」主导航；
 *   - 资料：3 组 12 字段（身份 / 外观 / 声音画像），无框 variant="filled" 排版；
 *   - 形象：人物造型库（即点切换 + 新增造型模式 + 行内名称/服装说明）+ 内嵌 3 列画布/素材库图片直选网格；
 *   - 声音：当前声音卡 + 内嵌个人音色库/画布音频/素材库音频单行试听直选列表；
 * - 保存流：传入 onAutoSave 时与影策完全一致——形象与声音即点即生效，文字资料仅在 dirty 时底部平滑滑出保存条。
 */
import { useEffect, useMemo, useRef, useState, type JSX } from "react";
import { AudioLines, BookmarkPlus, Check, IdCard, ImageIcon, Mic, Pause, Play, Plus, Shirt, Trash2, X } from "lucide-react";
import { App, Button, Input, Select } from "antd";
import { nanoid } from "nanoid";

import type { UserVoiceItem } from "@/shared/api/user-voices";
import { ResourceAudio } from "@/shared/components/media/resource-media";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import {
    MAX_CHARACTER_OUTFITS,
    createDefaultCharacterCardData,
    normalizeCharacterCardData,
    sanitizeCharacterCardForPersist,
} from "@/shared/lib/anchor-cards";
import { cn } from "@/shared/lib/utils";
import type { CanvasCharacterCardData, CanvasCharacterOutfit } from "@/shared/types/canvas-node";
import {
    AnchorCardAudioPickerList,
    AnchorCardImagePickerGrid,
    type AnchorCardCanvasMediaOption,
} from "./anchor-card-media-library";
import { AnchorCardStudioModal, StudioField, StudioSection, StudioTabs, type StudioTabOption } from "./anchor-card-studio-shell";

export type CharacterCardEditorModalProps = {
    open: boolean;
    value: CanvasCharacterCardData;
    title?: string;
    readOnly?: boolean;
    saving?: boolean;
    voices?: UserVoiceItem[];
    /** 当前画布中可直接点选绑定的图片节点列表（由调用方注入，保持 assets 零 canvas 依赖）。 */
    canvasImages?: readonly AnchorCardCanvasMediaOption[];
    /** 当前画布中可直接试听绑定的音频节点列表。 */
    canvasAudios?: readonly AnchorCardCanvasMediaOption[];
    sourceCardId?: string;
    sourceCardRevision?: number;
    remoteRevision?: number;
    onClose: () => void;
    onSubmit: (next: CanvasCharacterCardData) => void | Promise<void>;
    /** 影策风即时保存回调：传入时启用「形象/声音即点即生效 + 资料仅改动时滑出底栏」交互；返回 false 或抛错视为保存失败。 */
    onAutoSave?: (next: CanvasCharacterCardData) => boolean | void | Promise<boolean | void>;
    onUploadImage?: (file: File) => Promise<{ storageKey?: string; previewUrl: string }>;
    onUploadAudio?: (file: File) => Promise<{ storageKey?: string; previewUrl: string }>;
    onSaveToLibrary?: (current: CanvasCharacterCardData) => void | Promise<void>;
    onSyncFromLibrary?: () => void | Promise<void>;
};

type CharacterStudioTab = "profile" | "visual" | "voice";

const GENDER_OPTIONS = [
    { value: "女", label: "女" },
    { value: "男", label: "男" },
    { value: "中性", label: "中性" },
    { value: "非人类 / 虚构", label: "非人类 / 虚构" },
] as const;
const AGE_OPTIONS = [
    { value: "幼童（0–12岁）", label: "幼童（0–12岁）" },
    { value: "少年（13–17岁）", label: "少年（13–17岁）" },
    { value: "青年（18–29岁）", label: "青年（18–29岁）" },
    { value: "轻熟（30–39岁）", label: "轻熟（30–39岁）" },
    { value: "中年（40–55岁）", label: "中年（40–55岁）" },
    { value: "老年（55岁以上）", label: "老年（55岁以上）" },
] as const;

function parseAliasesInput(raw: string): string[] {
    return Array.from(
        new Set(
            raw
                .split(/[，,、]/)
                .map((item) => item.trim())
                .filter(Boolean),
        ),
    ).slice(0, 10);
}

/** 从传入数据构造编辑器初始草稿（保证至少 1 套造型，复用共享纯域标准化规则）。 */
function createEditorDraft(value: CanvasCharacterCardData): CanvasCharacterCardData {
    const normalized = createDefaultCharacterCardData({
        ...value,
        outfits:
            Array.isArray(value.outfits) && value.outfits.length > 0
                ? value.outfits
                : [{ id: `outfit-${nanoid(6)}`, label: "默认造型" }],
    });
    return {
        ...normalized,
        aliases: [...(normalized.aliases || [])],
        outfits: normalized.outfits.map((it) => ({ ...it })),
    };
}

function profileSignature(card: CanvasCharacterCardData): string {
    const c = normalizeCharacterCardData(card);
    return JSON.stringify({
        name: c.name,
        role: c.role || "",
        aliases: c.aliases || [],
        gender: c.gender || "",
        age: c.age || "",
        personality: c.personality || "",
        appearance: c.appearance || "",
        bodyStyle: c.bodyStyle || "",
        clothing: c.clothing || "",
        props: c.props || "",
        consistencyLock: c.consistencyLock || "",
        multiViewPrompt: c.multiViewPrompt || "",
        voiceLanguage: c.voiceLanguage || "",
        voiceAge: c.voiceAge || "",
        voiceTimbre: c.voiceTimbre || "",
    });
}

function OutfitThumb({ outfit }: { outfit: CanvasCharacterOutfit }) {
    const { url, missing } = useResourceAccessState(outfit.storageKey, outfit.previewUrl || "");
    if (!url || missing) {
        return (
            <span className="grid size-10 shrink-0 place-items-center rounded bg-zinc-200/70 text-zinc-400 dark:bg-zinc-800 dark:text-zinc-500">
                <Shirt className="size-4" />
            </span>
        );
    }
    return <img src={url} alt={outfit.label} className="size-10 shrink-0 rounded bg-black/20 object-cover" draggable={false} />;
}

/** 左侧舞台原地试听胶囊（对齐影策 VoiceChip，严格走受控 ResourceAudio 单源硬释放）。 */
function StageVoiceChip({
    name,
    hasVoice,
    sampleResourceKey,
    sampleUrl,
    onJumpVoice,
}: {
    name: string;
    hasVoice: boolean;
    sampleResourceKey?: string;
    sampleUrl?: string;
    onJumpVoice: () => void;
}) {
    const audioRef = useRef<HTMLAudioElement>(null);
    const [playing, setPlaying] = useState(false);
    const canPlay = Boolean(sampleResourceKey || sampleUrl);

    useEffect(() => {
        audioRef.current?.pause();
        setPlaying(false);
    }, [sampleResourceKey, sampleUrl]);

    if (!hasVoice) {
        return (
            <button
                type="button"
                onClick={onJumpVoice}
                className="mt-4 inline-flex cursor-pointer items-center gap-2 border-0 bg-transparent p-0 text-xs text-white/40 transition-colors hover:text-white/75"
            >
                <Mic className="size-3.5" />
                <span>未绑定声音</span>
            </button>
        );
    }

    const togglePlay = () => {
        if (!canPlay) {
            onJumpVoice();
            return;
        }
        const audio = audioRef.current;
        if (!audio) return;
        if (playing) {
            audio.pause();
            setPlaying(false);
            return;
        }
        void audio.play().then(
            () => setPlaying(true),
            () => setPlaying(false),
        );
    };

    return (
        <>
            {canPlay ? (
                <ResourceAudio
                    ref={audioRef}
                    storageKey={sampleResourceKey}
                    src={sampleUrl || ""}
                    onEnded={() => setPlaying(false)}
                    onError={() => setPlaying(false)}
                    className="hidden"
                />
            ) : null}
            <button
                type="button"
                onClick={togglePlay}
                aria-label={canPlay ? `${playing ? "暂停声音" : "试听声音"} ${name || "角色声音"}` : `查看声音 ${name || "已绑定音色"}`}
                className="mt-4 inline-flex max-w-full cursor-pointer items-center gap-2 rounded-full border border-white/15 bg-white/10 py-1 pl-1 pr-4 text-xs text-white/90 outline-none backdrop-blur transition-colors hover:bg-white/18"
            >
                <span className="grid size-6 shrink-0 place-items-center rounded-full bg-white text-zinc-900">
                    {playing ? <Pause className="size-3" /> : canPlay ? <Play className="size-3 translate-x-px" /> : <Mic className="size-3" />}
                </span>
                <span className="truncate">{name || "已绑定音色"}</span>
            </button>
        </>
    );
}

/** 左侧影策同款角色海报舞台：模糊底 + 居中全幅立绘 + 左上眉标 + 右上极轻操作 + 底部标题与原地试听胶囊。 */
function CharacterStudioStage({
    name,
    role,
    outfit,
    voiceName,
    hasVoice,
    voiceSampleResourceKey,
    voiceSampleUrl,
    version,
    readOnly,
    showLibrarySaveAction,
    savingToLibrary,
    onSaveToLibrary,
    onJumpVoice,
}: {
    name: string;
    role: string;
    outfit?: CanvasCharacterOutfit;
    voiceName: string;
    hasVoice: boolean;
    voiceSampleResourceKey?: string;
    voiceSampleUrl?: string;
    version?: number;
    readOnly: boolean;
    showLibrarySaveAction: boolean;
    savingToLibrary: boolean;
    onSaveToLibrary?: () => void;
    onJumpVoice: () => void;
}) {
    const { url, missing } = useResourceAccessState(outfit?.storageKey, outfit?.previewUrl || "");
    const cover = !missing ? url : "";
    const initial = Array.from((name || "角").trim())[0] || "角";

    return (
        <section className="relative isolate min-h-0 overflow-hidden bg-[#0f0f12] text-white" aria-label={name || "角色舞台"}>
            {cover ? (
                <>
                    <img src={cover} alt="" aria-hidden className="absolute inset-0 -z-10 h-full w-full scale-125 object-cover opacity-45 blur-3xl saturate-125" draggable={false} />
                    <img src={cover} alt={name || "角色定妆照"} className="absolute inset-0 h-full w-full object-contain px-8 pb-32 pt-12 drop-shadow-[0_30px_60px_rgba(0,0,0,0.5)]" draggable={false} />
                </>
            ) : (
                <div className="absolute inset-0 grid place-items-center bg-[radial-gradient(circle_at_50%_40%,rgba(255,255,255,0.08),transparent_62%)] pb-24">
                    <div className="text-center">
                        <span className="mx-auto grid size-28 place-items-center rounded-full border border-white/12 text-5xl font-normal text-white/70">{initial}</span>
                        <p className="mt-4 text-xs text-white/40">{missing ? "当前造型定妆照已清理" : "在右侧「形象」中选择或上传立绘"}</p>
                    </div>
                </div>
            )}

            <div className="pointer-events-none absolute inset-x-0 bottom-0 h-1/2 bg-gradient-to-t from-black/88 via-black/42 to-transparent" />
            <div className="absolute left-7 top-6 flex items-center gap-2 text-[11px] font-medium uppercase tracking-[0.26em] text-white/50">
                <span>Character{version ? ` · v${version}` : ""}</span>
                {readOnly ? <span className="rounded-full border border-white/15 bg-white/10 px-2 py-0.5 text-[10px] tracking-normal text-white/75">只读</span> : null}
            </div>

            {showLibrarySaveAction && onSaveToLibrary ? (
                <div className="absolute right-5 top-5 z-10 flex items-center gap-1.5">
                    <button
                        type="button"
                        disabled={savingToLibrary}
                        onClick={onSaveToLibrary}
                        className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-full border border-white/16 bg-black/45 px-2.5 text-[11px] text-white/80 backdrop-blur transition hover:bg-black/65 hover:text-white disabled:opacity-50"
                    >
                        <BookmarkPlus className="size-3" />
                        <span>{savingToLibrary ? "保存中…" : "存入卡库"}</span>
                    </button>
                </div>
            ) : null}

            <div className="absolute inset-x-0 bottom-0 px-7 pb-7">
                <h2 className="m-0 truncate text-2xl font-semibold leading-tight tracking-tight text-white">{name || "未命名角色"}</h2>
                <p className="mb-0 mt-1 line-clamp-2 max-w-[46ch] text-sm leading-6 text-white/60">{role || "尚未填写剧情身份"}</p>
                <StageVoiceChip
                    name={voiceName}
                    hasVoice={hasVoice}
                    sampleResourceKey={voiceSampleResourceKey}
                    sampleUrl={voiceSampleUrl}
                    onJumpVoice={onJumpVoice}
                />
            </div>
        </section>
    );
}

/** 角色卡 Studio 编辑弹窗（完整对齐影策交互与视觉）。 */
export function CharacterCardEditorModal({
    open,
    value,
    title = "角色卡档案",
    readOnly = false,
    saving = false,
    voices = [],
    canvasImages = [],
    canvasAudios = [],
    sourceCardId,
    sourceCardRevision,
    remoteRevision,
    onClose,
    onSubmit,
    onAutoSave,
    onUploadImage,
    onUploadAudio,
    onSaveToLibrary,
    onSyncFromLibrary,
}: CharacterCardEditorModalProps): JSX.Element {
    const { message } = App.useApp();
    const instantMode = Boolean(onAutoSave) && !readOnly;

    const [baseline, setBaseline] = useState<CanvasCharacterCardData>(() => createEditorDraft(value));
    const [draft, setDraft] = useState<CanvasCharacterCardData>(() => createEditorDraft(value));
    const [aliasesText, setAliasesText] = useState(() => (value.aliases || []).join("，"));
    const [tab, setTab] = useState<CharacterStudioTab>("profile");
    const [addingNewOutfit, setAddingNewOutfit] = useState(false);
    const [outfitNameDraft, setOutfitNameDraft] = useState("");
    const [outfitPromptDraft, setOutfitPromptDraft] = useState("");
    const [uploadingImage, setUploadingImage] = useState(false);
    const [uploadingAudio, setUploadingAudio] = useState(false);
    const [savingToLib, setSavingToLib] = useState(false);
    const [syncingFromLib, setSyncingFromLib] = useState(false);
    const [nameError, setNameError] = useState(false);

    // 用序列化值判断外部数据是否真正变更，避免父组件每次重渲染重置草稿。
    const externalValueKey = useMemo(() => JSON.stringify(createEditorDraft(value)), [value]);
    const prevOpenRef = useRef(false);
    useEffect(() => {
        if (!open) {
            prevOpenRef.current = false;
            return;
        }
        const initial = JSON.parse(externalValueKey) as CanvasCharacterCardData;
        setBaseline(initial);
        setDraft(initial);
        setAliasesText((initial.aliases || []).join("，"));
        setNameError(false);
        if (!prevOpenRef.current) {
            setTab("profile");
            setAddingNewOutfit(false);
        }
        prevOpenRef.current = true;
    }, [open, externalValueKey]);

    const activeOutfit = useMemo(
        () => (draft.selectedOutfitId ? draft.outfits.find((it) => it.id === draft.selectedOutfitId) : undefined) ?? draft.outfits[0],
        [draft.outfits, draft.selectedOutfitId],
    );

    useEffect(() => {
        setOutfitNameDraft(activeOutfit?.label || "");
        setOutfitPromptDraft(activeOutfit?.prompt || "");
    }, [activeOutfit?.id, activeOutfit?.label, activeOutfit?.prompt]);

    const patchDraft = (patch: Partial<CanvasCharacterCardData>) => setDraft((prev) => ({ ...prev, ...patch }));

    const commitInstant = async (nextDraft: CanvasCharacterCardData, toastText?: string) => {
        setDraft(nextDraft);
        if (!instantMode || !onAutoSave) return;
        const cleaned = sanitizeCharacterCardForPersist(nextDraft);
        try {
            const result = await onAutoSave(cleaned);
            if (result === false) return;
            setBaseline(nextDraft);
            if (toastText) message.success(toastText);
        } catch {
            // 错误提示由调用方或外层统一处理，失败绝不前移 baseline 或误弹成功 Toast。
        }
    };

    const hasVoice = Boolean(draft.voiceId || draft.voiceSampleResourceKey || draft.voiceSampleUrl);
    const profileDirty = useMemo(() => profileSignature(draft) !== profileSignature(baseline), [baseline, draft]);
    const outfitMetaDirty = Boolean(
        activeOutfit && (outfitNameDraft.trim() !== activeOutfit.label.trim() || outfitPromptDraft.trim() !== (activeOutfit.prompt || "").trim()),
    );

    const tabOptions = useMemo<ReadonlyArray<StudioTabOption<CharacterStudioTab>>>(
        () => [
            { value: "profile", label: "资料", icon: <IdCard /> },
            {
                value: "visual",
                label: "形象",
                icon: <ImageIcon />,
                badge:
                    draft.outfits.length > 1 ? (
                        <span className="rounded-full bg-zinc-100 px-1.5 py-0.5 text-[10px] font-medium tabular-nums text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400">
                            {draft.outfits.length}
                        </span>
                    ) : undefined,
            },
            {
                value: "voice",
                label: "声音",
                icon: <AudioLines />,
                badge: hasVoice ? <span className="size-1.5 rounded-full bg-emerald-500" /> : undefined,
            },
        ],
        [draft.outfits.length, hasVoice],
    );

    const applyPickedOutfitImage = async (picked: { storageKey?: string; previewUrl?: string; title?: string }) => {
        if (addingNewOutfit || !draft.outfits.length) {
            const nextId = `outfit-${nanoid(6)}`;
            const cleanTitle = picked.title?.replace(/\.[^.]+$/, "").trim();
            const label = cleanTitle || (draft.outfits.length === 0 ? "默认造型" : `造型 ${draft.outfits.length + 1}`);
            const nextOutfits = [
                ...draft.outfits,
                { id: nextId, label, ...(picked.storageKey ? { storageKey: picked.storageKey } : {}), ...(picked.previewUrl ? { previewUrl: picked.previewUrl } : {}) },
            ].slice(0, MAX_CHARACTER_OUTFITS);
            setAddingNewOutfit(false);
            await commitInstant({ ...draft, outfits: nextOutfits, selectedOutfitId: nextId }, "已新增并切换造型");
            return;
        }
        const targetId = activeOutfit?.id || draft.outfits[0].id;
        const nextOutfits = draft.outfits.map((item) =>
            item.id === targetId ? { ...item, storageKey: picked.storageKey, previewUrl: picked.previewUrl } : item,
        );
        await commitInstant({ ...draft, outfits: nextOutfits, selectedOutfitId: targetId }, "形象已更新");
    };

    const handleUploadOutfitImage = async (file: File) => {
        if (!onUploadImage || readOnly) return;
        if (!file.type.startsWith("image/")) return void message.error("请选择图片文件");
        setUploadingImage(true);
        try {
            const uploaded = await onUploadImage(file);
            await applyPickedOutfitImage({ storageKey: uploaded.storageKey, previewUrl: uploaded.previewUrl, title: file.name });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "上传定妆照失败");
        } finally {
            setUploadingImage(false);
        }
    };

    const handleSelectOutfit = async (outfitId: string) => {
        setAddingNewOutfit(false);
        if (outfitId === draft.selectedOutfitId) return;
        await commitInstant({ ...draft, selectedOutfitId: outfitId });
    };

    const handleSaveOutfitMeta = async () => {
        if (!activeOutfit || readOnly) return;
        const nextLabel = outfitNameDraft.trim() || activeOutfit.label || "默认造型";
        const nextPrompt = outfitPromptDraft.trim() || undefined;
        const nextOutfits = draft.outfits.map((it) => (it.id === activeOutfit.id ? { ...it, label: nextLabel, prompt: nextPrompt } : it));
        await commitInstant({ ...draft, outfits: nextOutfits }, "造型信息已保存");
    };

    const handleDeleteOutfit = async (outfitId: string) => {
        if (readOnly || draft.outfits.length <= 1) return void message.warning("至少保留 1 套服装造型");
        const nextOutfits = draft.outfits.filter((it) => it.id !== outfitId);
        const nextSelected = draft.selectedOutfitId === outfitId ? nextOutfits[0]?.id : draft.selectedOutfitId;
        await commitInstant({ ...draft, outfits: nextOutfits, selectedOutfitId: nextSelected }, "已删除造型");
    };

    const handlePickAudio = async (picked: { voiceId?: string; storageKey?: string; previewUrl?: string; title: string }) => {
        const nextDraft: CanvasCharacterCardData = {
            ...draft,
            voiceId: picked.voiceId || undefined,
            voiceName: picked.title || "绑定音色",
            voiceSampleResourceKey: picked.storageKey || undefined,
            voiceSampleUrl: picked.previewUrl || undefined,
        };
        await commitInstant(nextDraft, "声音已绑定");
    };

    const handleUploadAudio = async (file: File) => {
        if (!onUploadAudio || readOnly) return;
        setUploadingAudio(true);
        try {
            const uploaded = await onUploadAudio(file);
            const cleanTitle = file.name.replace(/\.[^.]+$/, "").trim() || "参考音色";
            await handlePickAudio({ storageKey: uploaded.storageKey, previewUrl: uploaded.previewUrl, title: cleanTitle });
        } catch (error) {
            message.error(error instanceof Error ? error.message : "上传参考音频失败");
        } finally {
            setUploadingAudio(false);
        }
    };

    const handleUnbindVoice = async () => {
        const nextDraft: CanvasCharacterCardData = {
            ...draft,
            voiceId: undefined,
            voiceName: undefined,
            voiceSampleResourceKey: undefined,
            voiceSampleUrl: undefined,
        };
        await commitInstant(nextDraft, "声音绑定已解除");
    };

    const validateAndBuild = (): CanvasCharacterCardData | null => {
        if (!draft.name.trim()) {
            setNameError(true);
            setTab("profile");
            message.error("角色名称不能为空");
            return null;
        }
        return normalizeCharacterCardData(draft);
    };

    const handleSubmitProfile = async () => {
        const cleaned = validateAndBuild();
        if (!cleaned) return;
        if (instantMode && onAutoSave) {
            try {
                const result = await onAutoSave(sanitizeCharacterCardForPersist(cleaned));
                if (result === false) return;
                setBaseline(draft);
                message.success("角色资料已保存");
            } catch {
                // 保存失败时保留 dirty 状态，禁止误更新 baseline 或弹成功 Toast。
            }
            return;
        }
        await onSubmit(cleaned);
    };

    const handleSaveToLibraryClick = async () => {
        if (!onSaveToLibrary) return;
        const cleaned = validateAndBuild();
        if (!cleaned) return;
        setSavingToLib(true);
        try {
            await onSaveToLibrary(sanitizeCharacterCardForPersist(cleaned));
            setBaseline(draft);
        } finally {
            setSavingToLib(false);
        }
    };

    return (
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
            footerMode={instantMode ? "dirty-slide" : "fixed"}
            dirty={profileDirty}
            dirtyHint={sourceCardId ? "资料有改动，保存后同步更新新版本" : "资料有改动，保存后应用到当前角色卡"}
            submitLabel={instantMode ? "保存资料" : "保存角色卡"}
            onRevert={() => {
                setDraft(baseline);
                setAliasesText((baseline.aliases || []).join("，"));
                setNameError(false);
            }}
            onClose={onClose}
            onSubmit={handleSubmitProfile}
            onSaveToLibrary={!instantMode ? handleSaveToLibraryClick : undefined}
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
                <CharacterStudioStage
                    name={draft.name.trim()}
                    role={draft.role?.trim() || ""}
                    outfit={activeOutfit}
                    voiceName={draft.voiceName || ""}
                    hasVoice={hasVoice}
                    voiceSampleResourceKey={draft.voiceSampleResourceKey}
                    voiceSampleUrl={draft.voiceSampleUrl}
                    version={sourceCardRevision}
                    readOnly={readOnly}
                    showLibrarySaveAction={Boolean(instantMode && onSaveToLibrary && !sourceCardId)}
                    savingToLibrary={savingToLib}
                    onSaveToLibrary={() => void handleSaveToLibraryClick()}
                    onJumpVoice={() => setTab("voice")}
                />
            }
            tabs={<StudioTabs value={tab} options={tabOptions} ariaLabel="角色卡设置" onChange={setTab} />}
        >
            {tab === "profile" ? (
                <div className="space-y-6">
                    <StudioField label="角色名称" required>
                        <Input
                            variant="filled"
                            size="large"
                            disabled={readOnly}
                            maxLength={120}
                            status={nameError ? "error" : undefined}
                            value={draft.name}
                            placeholder="输入角色或模特姓名，如：林夏 / 落魄剑客"
                            className="!text-base !font-medium"
                            onChange={(e) => {
                                setNameError(false);
                                patchDraft({ name: e.target.value });
                            }}
                        />
                    </StudioField>

                    <StudioSection title="身份">
                        <div className="grid grid-cols-2 gap-x-3.5 gap-y-3.5">
                            <StudioField label="剧情身份" wide={false}>
                                <Input variant="filled" disabled={readOnly} maxLength={120} value={draft.role || ""} placeholder="例如：落魄剑客，主角的师兄" onChange={(e) => patchDraft({ role: e.target.value })} />
                            </StudioField>
                            <StudioField label="别名" wide={false}>
                                <Input
                                    variant="filled"
                                    disabled={readOnly}
                                    maxLength={200}
                                    value={aliasesText}
                                    placeholder="多个别名用逗号分隔"
                                    onChange={(e) => {
                                        setAliasesText(e.target.value);
                                        patchDraft({ aliases: parseAliasesInput(e.target.value) });
                                    }}
                                />
                            </StudioField>
                            <StudioField label="性别" wide={false}>
                                <Select
                                    allowClear
                                    variant="filled"
                                    disabled={readOnly}
                                    className="w-full"
                                    placeholder="选择性别"
                                    value={draft.gender || undefined}
                                    options={[...GENDER_OPTIONS]}
                                    onChange={(gender) => patchDraft({ gender: gender || undefined })}
                                />
                            </StudioField>
                            <StudioField label="年龄" wide={false}>
                                <Select
                                    allowClear
                                    variant="filled"
                                    disabled={readOnly}
                                    className="w-full"
                                    placeholder="选择年龄段"
                                    value={draft.age || undefined}
                                    options={[...AGE_OPTIONS]}
                                    onChange={(age) => patchDraft({ age: age || undefined })}
                                />
                            </StudioField>
                            <StudioField label="性格气质">
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={1200} value={draft.personality || ""} placeholder="冷静、克制、偶尔自嘲" onChange={(e) => patchDraft({ personality: e.target.value })} />
                            </StudioField>
                        </div>
                    </StudioSection>

                    <StudioSection title="外观">
                        <div className="grid grid-cols-2 gap-x-3.5 gap-y-3.5">
                            <StudioField label="外貌特征">
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 5 }} disabled={readOnly} maxLength={2000} value={draft.appearance || ""} placeholder="脸型、五官、发型、年龄感" onChange={(e) => patchDraft({ appearance: e.target.value })} />
                            </StudioField>
                            <StudioField label="体型姿态" wide={false}>
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={1200} value={draft.bodyStyle || ""} placeholder="身高、体态、习惯动作" onChange={(e) => patchDraft({ bodyStyle: e.target.value })} />
                            </StudioField>
                            <StudioField label="服装造型" wide={false}>
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={1200} value={draft.clothing || ""} placeholder="主服装与配色" onChange={(e) => patchDraft({ clothing: e.target.value })} />
                            </StudioField>
                            <StudioField label="标志道具">
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={1200} value={draft.props || ""} placeholder="随身物品或武器" onChange={(e) => patchDraft({ props: e.target.value })} />
                            </StudioField>
                            <StudioField label="一致性要求">
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={1200} value={draft.consistencyLock || ""} placeholder="生成时必须保持不变的特征（如左眼角泪痣）" onChange={(e) => patchDraft({ consistencyLock: e.target.value })} />
                            </StudioField>
                            <StudioField label="多视图要求">
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={1200} value={draft.multiViewPrompt || ""} placeholder="三视图 / 多角度生成补充说明" onChange={(e) => patchDraft({ multiViewPrompt: e.target.value })} />
                            </StudioField>
                        </div>
                    </StudioSection>

                    <StudioSection title="声音画像">
                        <div className="grid grid-cols-2 gap-x-4 gap-y-4">
                            <StudioField label="语言口音" wide={false}>
                                <Input variant="filled" disabled={readOnly} maxLength={80} value={draft.voiceLanguage || ""} placeholder="普通话，略带川音" onChange={(e) => patchDraft({ voiceLanguage: e.target.value })} />
                            </StudioField>
                            <StudioField label="声音年龄感" wide={false}>
                                <Input variant="filled" disabled={readOnly} maxLength={80} value={draft.voiceAge || ""} placeholder="青年" onChange={(e) => patchDraft({ voiceAge: e.target.value })} />
                            </StudioField>
                            <StudioField label="音色气质">
                                <Input.TextArea variant="filled" autoSize={{ minRows: 1, maxRows: 4 }} disabled={readOnly} maxLength={500} value={draft.voiceTimbre || ""} placeholder="低沉、沙哑、语速偏慢" onChange={(e) => patchDraft({ voiceTimbre: e.target.value })} />
                            </StudioField>
                        </div>
                    </StudioSection>
                </div>
            ) : null}

            {tab === "visual" ? (
                <div className="space-y-5">
                    <div className="space-y-3 rounded-xl bg-zinc-100/75 p-4 dark:bg-zinc-900/70">
                        <div className="flex items-center justify-between gap-3">
                            <div className="min-w-0">
                                <div className="flex items-center gap-1.5 text-xs font-medium text-zinc-800 dark:text-zinc-100">
                                    <Shirt className="size-3.5 text-zinc-400" />
                                    <span>人物造型库（{draft.outfits.length}）</span>
                                </div>
                                <p className="mb-0 mt-0.5 truncate text-[11px] text-zinc-400 dark:text-zinc-500">
                                    {addingNewOutfit ? "请从下方点选或上传一张图片，绑定为新造型" : "同一角色可绑定多套服装造型，引用时仅传当前选中造型的唯一图片"}
                                </p>
                            </div>
                            {!readOnly ? (
                                <Button
                                    size="small"
                                    type={addingNewOutfit ? "default" : "primary"}
                                    disabled={uploadingImage || (!addingNewOutfit && draft.outfits.length >= MAX_CHARACTER_OUTFITS)}
                                    icon={addingNewOutfit ? <X className="size-3.5" /> : <Plus className="size-3.5" />}
                                    onClick={() => setAddingNewOutfit((v) => !v)}
                                    className="shrink-0"
                                >
                                    {addingNewOutfit ? "取消新增" : "新增造型"}
                                </Button>
                            ) : null}
                        </div>

                        {draft.outfits.length > 0 ? (
                            <div className="flex flex-wrap gap-2">
                                {draft.outfits.map((outfit) => {
                                    const selected = !addingNewOutfit && outfit.id === activeOutfit?.id;
                                    return (
                                        <button
                                            key={outfit.id}
                                            type="button"
                                            disabled={uploadingImage}
                                            onClick={() => void handleSelectOutfit(outfit.id)}
                                            className={cn(
                                                "flex cursor-pointer items-center gap-2.5 rounded-lg border p-1.5 pr-3 text-left transition",
                                                selected
                                                    ? "border-zinc-900 bg-white text-zinc-900 shadow-2xs dark:border-zinc-200 dark:bg-zinc-800 dark:text-zinc-50"
                                                    : "border-zinc-200/80 bg-white/50 text-zinc-600 hover:border-zinc-400 dark:border-zinc-800 dark:bg-zinc-950/40 dark:text-zinc-300 dark:hover:border-zinc-600",
                                            )}
                                        >
                                            <OutfitThumb outfit={outfit} />
                                            <div className="min-w-0 max-w-[140px]">
                                                <div className="flex items-center gap-1.5 truncate text-xs font-medium">
                                                    <span className="truncate">{outfit.label}</span>
                                                    {selected ? (
                                                        <span className="grid size-4 shrink-0 place-items-center rounded-full bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900">
                                                            <Check className="size-2.5" />
                                                        </span>
                                                    ) : null}
                                                </div>
                                                {outfit.prompt ? (
                                                    <div className="truncate text-[11px] text-zinc-400 dark:text-zinc-500">{outfit.prompt}</div>
                                                ) : null}
                                            </div>
                                        </button>
                                    );
                                })}
                            </div>
                        ) : null}

                        {activeOutfit && !addingNewOutfit && !readOnly ? (
                            <div className="grid items-center gap-2 border-t border-zinc-200/80 pt-3 dark:border-zinc-800 sm:grid-cols-[140px_minmax(0,1fr)_auto]">
                                <Input
                                    variant="filled"
                                    value={outfitNameDraft}
                                    maxLength={40}
                                    placeholder="造型名称"
                                    onChange={(e) => {
                                        const v = e.target.value;
                                        setOutfitNameDraft(v);
                                        if (!instantMode) {
                                            patchDraft({
                                                outfits: draft.outfits.map((it) => (it.id === activeOutfit.id ? { ...it, label: v } : it)),
                                            });
                                        }
                                    }}
                                />
                                <Input
                                    variant="filled"
                                    value={outfitPromptDraft}
                                    maxLength={300}
                                    placeholder="服装造型说明（选填，引用时替换默认服装）"
                                    onChange={(e) => {
                                        const v = e.target.value;
                                        setOutfitPromptDraft(v);
                                        if (!instantMode) {
                                            patchDraft({
                                                outfits: draft.outfits.map((it) => (it.id === activeOutfit.id ? { ...it, prompt: v } : it)),
                                            });
                                        }
                                    }}
                                />
                                <div className="flex items-center gap-1">
                                    {instantMode && outfitMetaDirty ? (
                                        <Button size="small" type="primary" onClick={() => void handleSaveOutfitMeta()}>
                                            保存
                                        </Button>
                                    ) : null}
                                    {draft.outfits.length > 1 ? (
                                        <Button size="small" danger type="text" icon={<Trash2 className="size-3.5" />} onClick={() => void handleDeleteOutfit(activeOutfit.id)}>
                                            删除
                                        </Button>
                                    ) : null}
                                </div>
                            </div>
                        ) : null}
                    </div>

                    {!readOnly ? (
                        <AnchorCardImagePickerGrid
                            currentStorageKey={addingNewOutfit ? undefined : activeOutfit?.storageKey}
                            currentPreviewUrl={addingNewOutfit ? undefined : activeOutfit?.previewUrl}
                            canvasImages={canvasImages}
                            uploading={uploadingImage}
                            disabled={readOnly}
                            onPick={(picked) => void applyPickedOutfitImage(picked)}
                            onUpload={onUploadImage ? (file) => void handleUploadOutfitImage(file) : undefined}
                        />
                    ) : null}
                </div>
            ) : null}

            {tab === "voice" ? (
                <div className="space-y-5">
                    {hasVoice ? (
                        <div className="flex items-center justify-between gap-3 rounded-xl bg-zinc-100/80 px-4 py-3 dark:bg-zinc-900/80">
                            <div className="min-w-0">
                                <div className="text-[11px] text-zinc-400 dark:text-zinc-500">当前声音</div>
                                <div className="truncate text-sm font-medium text-zinc-900 dark:text-zinc-100">{draft.voiceName || "已绑定音色"}</div>
                            </div>
                            {!readOnly ? (
                                <button
                                    type="button"
                                    onClick={() => void handleUnbindVoice()}
                                    className="shrink-0 cursor-pointer border-0 bg-transparent p-0 text-xs text-zinc-400 underline-offset-4 transition-colors hover:text-zinc-900 hover:underline dark:hover:text-zinc-100"
                                >
                                    解除绑定
                                </button>
                            ) : null}
                        </div>
                    ) : null}

                    {!readOnly ? (
                        <AnchorCardAudioPickerList
                            currentVoiceId={draft.voiceId}
                            currentSampleResourceKey={draft.voiceSampleResourceKey}
                            currentSampleUrl={draft.voiceSampleUrl}
                            voices={voices}
                            canvasAudios={canvasAudios}
                            uploading={uploadingAudio}
                            disabled={readOnly}
                            onPick={(picked) => void handlePickAudio(picked)}
                            onUpload={onUploadAudio ? (file) => void handleUploadAudio(file) : undefined}
                        />
                    ) : null}
                </div>
            ) : null}
        </AnchorCardStudioModal>
    );
}
