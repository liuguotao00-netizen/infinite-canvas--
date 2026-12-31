import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { App, Button, Empty, Input, Modal, Segmented, Select, Spin, Switch } from "antd";
import { Check, Mic2, Plus, Sparkles, Star, Trash2, Upload, Volume2 } from "lucide-react";

import {
    cloneMiniMaxVoice,
    createUserVoice,
    deleteUserVoice,
    designMiniMaxVoice,
    listUserVoices,
    updateUserVoice,
    type UserVoiceItem,
    type UserVoiceSourceType,
} from "@/shared/api/user-voices";
import { ResourceAudio } from "@/shared/components/media/resource-media";
import { CreditSymbol } from "@/shared/constant/credits";
import { billingQuoteCompactAmount, billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { uploadAssetMediaFile } from "@/shared/media/file-storage";

type VoiceFilterTab = "all" | "favorite" | "designed" | "cloned";

type VoiceReferenceAudioOption = {
    label: string;
    resourceKey?: string;
    url?: string;
};

type UserVoiceLibraryModalProps = {
    open: boolean;
    onClose: () => void;
    theme: CanvasTheme;
    config?: AiConfig;
    activeModel?: string;
    activeVoiceId?: string;
    defaultProvider?: string;
    referenceAudioOptions?: VoiceReferenceAudioOption[];
    onApplyVoice: (voice: UserVoiceItem) => void;
    onVoicesChanged?: (voices: UserVoiceItem[]) => void;
};

const SOURCE_LABELS: Record<UserVoiceSourceType, string> = {
    favorite: "收藏音色",
    designed: "文字设计",
    cloned: "录音克隆",
    reference: "音色档案",
};

/**
 * 个人音色库管理弹窗（克制双栏布局）：
 * 左侧浏览/筛选/试听/选用已保存音色；右侧新建收藏音色、文字描述设计音色或参考录音克隆音色。
 */
export function UserVoiceLibraryModal({
    open,
    onClose,
    theme,
    config,
    activeModel = "",
    activeVoiceId,
    defaultProvider = "",
    referenceAudioOptions = [],
    onApplyVoice,
    onVoicesChanged,
}: UserVoiceLibraryModalProps) {
    const { message } = App.useApp();
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [designing, setDesigning] = useState(false);
    const [cloning, setCloning] = useState(false);
    const [uploadingSample, setUploadingSample] = useState(false);
    const [needNoiseReduction, setNeedNoiseReduction] = useState(false);
    const [voices, setVoices] = useState<UserVoiceItem[]>([]);
    const [filterTab, setFilterTab] = useState<VoiceFilterTab>("all");
    const [sourceType, setSourceType] = useState<UserVoiceSourceType>("designed");
    const [name, setName] = useState("");
    const [voiceId, setVoiceId] = useState(activeVoiceId || "");
    const [provider, setProvider] = useState(defaultProvider);
    const [description, setDescription] = useState("");
    const [previewText, setPreviewText] = useState("");
    const [sampleResourceKey, setSampleResourceKey] = useState("");
    const [sampleUrl, setSampleUrl] = useState("");
    const sampleFileInputRef = useRef<HTMLInputElement>(null);

    const refresh = useCallback(async () => {
        setLoading(true);
        try {
            const list = await listUserVoices();
            setVoices(list);
            onVoicesChanged?.(list);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取个人音色库失败");
        } finally {
            setLoading(false);
        }
    }, [message, onVoicesChanged]);

    useEffect(() => {
        if (!open) return;
        setVoiceId(activeVoiceId || "");
        setProvider(defaultProvider);
        void refresh();
    }, [open, activeVoiceId, defaultProvider, refresh]);

    const filteredVoices = useMemo(() => {
        if (filterTab === "all") return voices;
        if (filterTab === "favorite") return voices.filter((item) => item.isFavorite);
        return voices.filter((item) => item.sourceType === filterTab);
    }, [filterTab, voices]);

    const canMiniMaxStudio = Boolean(config && activeModel && defaultProvider.toLowerCase().includes("minimax"));
    const studioChannelId = useMemo(
        () => (config && activeModel ? channelIdForActiveModel({ ...config, model: activeModel, audioModel: activeModel }) : ""),
        [activeModel, config],
    );
    const studioOperation = sourceType === "designed" ? "voice_design" : sourceType === "cloned" ? "voice_clone" : undefined;
    const studioQuote = useBillingQuote({
        config,
        model: open && canMiniMaxStudio && studioOperation ? activeModel : "",
        channelId: studioChannelId,
        capability: "audio",
        operation: studioOperation,
    });
    const studioCompactCredits = billingQuoteCompactAmount(studioQuote);
    const studioQuoteHint = studioOperation && canMiniMaxStudio ? billingQuoteLabel(studioQuote) : "";

    const handleUploadSampleAudio = async (file?: File) => {
        if (!file) return;
        setUploadingSample(true);
        try {
            const uploaded = await uploadAssetMediaFile(file, "voice-clone-sample");
            if (!uploaded.storageKey.startsWith("resource:")) {
                throw new Error(uploaded.remoteUploadError || "参考音频上传云端失败，请确认已开启服务端存储");
            }
            setSampleResourceKey(uploaded.storageKey);
            setSampleUrl("");
            if (!name.trim()) {
                setName(file.name.replace(/\.[^.]+$/, "").trim().slice(0, 60));
            }
            message.success("参考音频已上传，可直接发起音色复刻");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "上传参考音频失败");
        } finally {
            setUploadingSample(false);
        }
    };

    const handleDesignUpstream = async () => {
        if (!config || !activeModel) return;
        const trimmedName = name.trim();
        const trimmedDesc = description.trim();
        if (!trimmedName) {
            message.warning("请填写音色名称");
            return;
        }
        if (!trimmedDesc) {
            message.warning("请填写声音特征描述");
            return;
        }
        setDesigning(true);
        try {
            const designed = await designMiniMaxVoice(config, {
                model: activeModel,
                prompt: trimmedDesc,
                previewText: previewText.trim() || undefined,
                voiceId: voiceId.trim() || undefined,
            });
            const created = await createUserVoice({
                name: trimmedName,
                provider: "minimax",
                voiceId: designed.voiceId,
                sourceType: "designed",
                description: trimmedDesc,
                previewText: previewText.trim(),
                isFavorite: true,
            });
            const next = [created, ...voices];
            setVoices(next);
            onVoicesChanged?.(next);
            setName("");
            setDescription("");
            setPreviewText("");
            setVoiceId("");
            message.success(`已生成并保存专属音色（${designed.voiceId}）`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "调用 MiniMax 设计音色失败");
        } finally {
            setDesigning(false);
        }
    };

    const handleCloneUpstream = async () => {
        if (!config || !activeModel) return;
        const trimmedName = name.trim();
        const trimmedKey = sampleResourceKey.trim();
        if (!trimmedName) {
            message.warning("请填写音色名称");
            return;
        }
        if (!trimmedKey.startsWith("resource:")) {
            message.warning("请先上传参考音频或从画布选择站内音频资源（resource:...）");
            return;
        }
        setCloning(true);
        try {
            const cloned = await cloneMiniMaxVoice(config, {
                model: activeModel,
                sampleResourceKey: trimmedKey,
                voiceId: voiceId.trim() || undefined,
                text: previewText.trim() || undefined,
                needNoiseReduction,
            });
            const created = await createUserVoice({
                name: trimmedName,
                provider: "minimax",
                voiceId: cloned.voiceId,
                sourceType: "cloned",
                description: description.trim(),
                previewText: previewText.trim(),
                sampleResourceKey: trimmedKey,
                sampleUrl: cloned.demoAudio || sampleUrl.trim(),
                isFavorite: true,
            });
            const next = [created, ...voices];
            setVoices(next);
            onVoicesChanged?.(next);
            setName("");
            setDescription("");
            setPreviewText("");
            setVoiceId("");
            setSampleResourceKey("");
            setSampleUrl("");
            message.success(`已复刻并保存专属音色（${cloned.voiceId}）`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "调用 MiniMax 复刻音色失败");
        } finally {
            setCloning(false);
        }
    };

    const handleCreate = async () => {
        const trimmedName = name.trim();
        if (!trimmedName) {
            message.warning("请填写音色名称");
            return;
        }
        if (sourceType === "favorite" && !voiceId.trim()) {
            message.warning("收藏渠道音色需要填写音色 ID");
            return;
        }
        if (sourceType === "designed" && !description.trim()) {
            message.warning("请填写声音特征描述（如年龄、音色、语速、情绪）");
            return;
        }
        if (sourceType === "cloned" && !sampleResourceKey.trim() && !sampleUrl.trim()) {
            message.warning("请关联参考音频样本或填写音频链接");
            return;
        }
        setSaving(true);
        try {
            const created = await createUserVoice({
                name: trimmedName,
                provider: provider.trim(),
                voiceId: voiceId.trim(),
                sourceType,
                description: description.trim(),
                previewText: previewText.trim(),
                sampleResourceKey: sampleResourceKey.trim(),
                sampleUrl: sampleUrl.trim(),
                isFavorite: sourceType === "favorite",
            });
            const next = [created, ...voices];
            setVoices(next);
            onVoicesChanged?.(next);
            setName("");
            setDescription("");
            setPreviewText("");
            if (sourceType !== "favorite") setVoiceId("");
            message.success("已保存到个人音色库");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存音色失败");
        } finally {
            setSaving(false);
        }
    };

    const handleToggleFavorite = async (item: UserVoiceItem) => {
        try {
            const updated = await updateUserVoice(item.id, { isFavorite: !item.isFavorite });
            const next = voices
                .map((voice) => (voice.id === item.id ? updated : voice))
                .sort((a, b) => Number(b.isFavorite) - Number(a.isFavorite));
            setVoices(next);
            onVoicesChanged?.(next);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新收藏状态失败");
        }
    };

    const handleDelete = async (item: UserVoiceItem) => {
        try {
            await deleteUserVoice(item.id);
            const next = voices.filter((voice) => voice.id !== item.id);
            setVoices(next);
            onVoicesChanged?.(next);
            message.success("已移除该音色");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除音色失败");
        }
    };

    const isDark = theme.canvas.background.startsWith("#0") || theme.canvas.background.startsWith("#1");
    const panelBorder = isDark ? "rgba(255,255,255,0.08)" : "rgba(15,23,42,0.08)";
    const mutedText = isDark ? "rgba(255,255,255,0.56)" : "rgba(15,23,42,0.55)";

    return (
        <Modal
            open={open}
            onCancel={onClose}
            footer={null}
            width={820}
            centered
            destroyOnHidden
            title={
                <div className="flex items-center gap-2 text-[15px] font-semibold">
                    <Volume2 className="size-4 opacity-80" />
                    <span>个人音色库</span>
                </div>
            }
        >
            <div className="grid grid-cols-1 gap-5 pt-2 md:grid-cols-[minmax(0,1.25fr)_minmax(280px,1fr)]">
                {/* 左侧：已保存音色列表 */}
                <div className="flex min-h-[380px] flex-col gap-3">
                    <Segmented
                        size="small"
                        value={filterTab}
                        onChange={(value) => setFilterTab(value as VoiceFilterTab)}
                        options={[
                            { label: `全部 (${voices.length})`, value: "all" },
                            { label: "收藏", value: "favorite" },
                            { label: "文字设计", value: "designed" },
                            { label: "录音克隆", value: "cloned" },
                        ]}
                    />
                    <div
                        className="flex-1 space-y-2 overflow-y-auto pr-1"
                        style={{ maxHeight: 360 }}
                    >
                        {loading ? (
                            <div className="flex h-48 items-center justify-center">
                                <Spin size="small" />
                            </div>
                        ) : filteredVoices.length === 0 ? (
                            <div className="flex h-48 items-center justify-center">
                                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无保存的个人音色" />
                            </div>
                        ) : (
                            filteredVoices.map((item) => {
                                const isActive = Boolean(activeVoiceId && item.voiceId && item.voiceId === activeVoiceId);
                                const sampleSource = item.sampleResourceKey || item.sampleUrl;
                                return (
                                    <div
                                        key={item.id}
                                        className="rounded-xl border p-3 transition-colors"
                                        style={{
                                            borderColor: isActive ? "var(--ant-color-primary, #1677ff)" : panelBorder,
                                            background: isDark ? "rgba(255,255,255,0.025)" : "rgba(15,23,42,0.018)",
                                        }}
                                    >
                                        <div className="flex items-start justify-between gap-2">
                                            <div className="min-w-0 flex-1">
                                                <div className="flex items-center gap-2">
                                                    <span className="truncate text-[13px] font-medium">{item.name}</span>
                                                    <span
                                                        className="shrink-0 rounded px-1.5 py-0.5 text-[10px]"
                                                        style={{
                                                            border: `1px solid ${panelBorder}`,
                                                            color: mutedText,
                                                        }}
                                                    >
                                                        {SOURCE_LABELS[item.sourceType] || "音色"}
                                                    </span>
                                                    {item.provider ? (
                                                        <span className="truncate text-[11px]" style={{ color: mutedText }}>
                                                            {item.provider}
                                                        </span>
                                                    ) : null}
                                                </div>
                                                {item.voiceId ? (
                                                    <div className="mt-0.5 truncate font-mono text-[11px]" style={{ color: mutedText }}>
                                                        {item.voiceId}
                                                    </div>
                                                ) : null}
                                                {item.description ? (
                                                    <p className="mt-1 line-clamp-2 text-[12px] leading-5" style={{ color: mutedText }}>
                                                        {item.description}
                                                    </p>
                                                ) : null}
                                            </div>
                                            <div className="flex shrink-0 items-center gap-1">
                                                <button
                                                    type="button"
                                                    title={item.isFavorite ? "取消收藏" : "设为收藏"}
                                                    onClick={() => void handleToggleFavorite(item)}
                                                    className="flex size-7 items-center justify-center rounded-md transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                                                >
                                                    <Star
                                                        className="size-3.5"
                                                        fill={item.isFavorite ? "#f59e0b" : "none"}
                                                        color={item.isFavorite ? "#f59e0b" : "currentColor"}
                                                    />
                                                </button>
                                                <Button
                                                    size="small"
                                                    type={isActive ? "primary" : "default"}
                                                    icon={isActive ? <Check className="size-3.5" /> : undefined}
                                                    onClick={() => {
                                                        onApplyVoice(item);
                                                        onClose();
                                                    }}
                                                >
                                                    {isActive ? "已选用" : "选用"}
                                                </Button>
                                                <button
                                                    type="button"
                                                    title="删除音色"
                                                    onClick={() => void handleDelete(item)}
                                                    className="flex size-7 items-center justify-center rounded-md opacity-60 transition-opacity hover:opacity-100"
                                                >
                                                    <Trash2 className="size-3.5" />
                                                </button>
                                            </div>
                                        </div>
                                        {sampleSource ? (
                                            <div className="mt-2">
                                                <ResourceAudio
                                                    storageKey={item.sampleResourceKey || undefined}
                                                    src={item.sampleUrl || ""}
                                                    controls
                                                    preload="none"
                                                    className="h-8 w-full"
                                                />
                                            </div>
                                        ) : null}
                                    </div>
                                );
                            })
                        )}
                    </div>
                </div>

                {/* 右侧：新建音色 */}
                <div
                    className="flex flex-col gap-3 rounded-xl border p-4"
                    style={{
                        borderColor: panelBorder,
                        background: isDark ? "rgba(255,255,255,0.02)" : "rgba(15,23,42,0.015)",
                    }}
                >
                    <div className="flex items-center gap-1.5 text-[13px] font-semibold">
                        <Plus className="size-4" />
                        <span>新增个人音色</span>
                    </div>
                    <Segmented
                        block
                        size="small"
                        value={sourceType}
                        onChange={(value) => setSourceType(value as UserVoiceSourceType)}
                        options={[
                            { label: "文字设计", value: "designed", icon: <Sparkles className="size-3.5" /> },
                            { label: "录音克隆", value: "cloned", icon: <Mic2 className="size-3.5" /> },
                            { label: "收藏 ID", value: "favorite", icon: <Star className="size-3.5" /> },
                        ]}
                    />
                    <div className="space-y-2.5 text-xs">
                        <div>
                            <div className="mb-1 opacity-70">音色名称</div>
                            <Input
                                size="small"
                                value={name}
                                maxLength={120}
                                placeholder="例如：温暖纪录片女声 / 角色A旁白"
                                onChange={(event) => setName(event.target.value)}
                            />
                        </div>
                        {sourceType === "favorite" || sourceType === "cloned" ? (
                            <div>
                                <div className="mb-1 opacity-70">
                                    {sourceType === "favorite" ? "渠道音色 ID（必填）" : "渠道音色 ID（可选）"}
                                </div>
                                <Input
                                    size="small"
                                    value={voiceId}
                                    maxLength={191}
                                    placeholder="例如：female-yujie / eve"
                                    onChange={(event) => setVoiceId(event.target.value)}
                                />
                            </div>
                        ) : null}
                        {sourceType === "designed" ? (
                            <div>
                                <div className="mb-1 opacity-70">声音特征描述（作为朗读风格指令注入）</div>
                                <Input.TextArea
                                    rows={3}
                                    value={description}
                                    maxLength={1000}
                                    placeholder="描述性别、年龄段、音色质感、语速节奏与情绪氛围"
                                    onChange={(event) => setDescription(event.target.value)}
                                />
                            </div>
                        ) : null}
                        {sourceType === "cloned" ? (
                            <div className="space-y-2">
                                {referenceAudioOptions.length > 0 ? (
                                    <div>
                                        <div className="mb-1 opacity-70">从画布已连音频选取参考样本</div>
                                        <Select
                                            size="small"
                                            className="w-full"
                                            allowClear
                                            placeholder="选择画布音频节点"
                                            options={referenceAudioOptions.map((item, idx) => ({
                                                label: item.label,
                                                value: String(idx),
                                            }))}
                                            onChange={(value) => {
                                                if (value === undefined) return;
                                                const picked = referenceAudioOptions[Number(value)];
                                                if (!picked) return;
                                                setSampleResourceKey(picked.resourceKey || "");
                                                setSampleUrl(picked.url || "");
                                            }}
                                        />
                                    </div>
                                ) : null}
                                <div>
                                    <div className="mb-1 flex items-center justify-between gap-2">
                                        <span className="opacity-70">参考音频资源键或试听链接</span>
                                        <Button
                                            size="small"
                                            type="link"
                                            className="!h-auto !p-0 !text-xs"
                                            icon={<Upload className="size-3" />}
                                            loading={uploadingSample}
                                            onClick={() => sampleFileInputRef.current?.click()}
                                        >
                                            上传本地音频
                                        </Button>
                                    </div>
                                    <input
                                        ref={sampleFileInputRef}
                                        type="file"
                                        accept="audio/*,.mp3,.wav,.m4a,.ogg"
                                        className="hidden"
                                        onChange={(event) => {
                                            const file = event.target.files?.[0];
                                            event.target.value = "";
                                            void handleUploadSampleAudio(file);
                                        }}
                                    />
                                    <Input
                                        size="small"
                                        value={sampleResourceKey || sampleUrl}
                                        placeholder="resource:... 或 https://..."
                                        onChange={(event) => {
                                            const raw = event.target.value;
                                            if (raw.startsWith("resource:")) {
                                                setSampleResourceKey(raw);
                                                setSampleUrl("");
                                            } else {
                                                setSampleUrl(raw);
                                                setSampleResourceKey("");
                                            }
                                        }}
                                    />
                                </div>
                                {canMiniMaxStudio ? (
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="opacity-70">复刻前自动降噪</span>
                                        <Switch size="small" checked={needNoiseReduction} onChange={setNeedNoiseReduction} />
                                    </div>
                                ) : null}
                                <div>
                                    <div className="mb-1 opacity-70">备注说明（可选）</div>
                                    <Input
                                        size="small"
                                        value={description}
                                        maxLength={500}
                                        placeholder="仅限已获授权的声音样本"
                                        onChange={(event) => setDescription(event.target.value)}
                                    />
                                </div>
                            </div>
                        ) : null}
                        <div>
                            <div className="mb-1 opacity-70">默认试听台词（可选）</div>
                            <Input
                                size="small"
                                value={previewText}
                                maxLength={500}
                                placeholder="例如：欢迎来到无限画布创作空间。"
                                onChange={(event) => setPreviewText(event.target.value)}
                            />
                        </div>
                    </div>
                    <div className="mt-auto space-y-2 pt-2">
                        {sourceType === "designed" && canMiniMaxStudio ? (
                            <Button
                                type="primary"
                                block
                                loading={designing}
                                disabled={saving || cloning}
                                title={studioQuoteHint || undefined}
                                onClick={() => void handleDesignUpstream()}
                            >
                                <span className="inline-flex items-center gap-1">
                                    <span>调用 MiniMax 生成专属音色</span>
                                    {studioCompactCredits ? (
                                        <>
                                            <CreditSymbol />
                                            <span className="tabular-nums">{studioCompactCredits}</span>
                                        </>
                                    ) : null}
                                </span>
                            </Button>
                        ) : null}
                        {sourceType === "cloned" && canMiniMaxStudio ? (
                            <Button
                                type="primary"
                                block
                                loading={cloning}
                                disabled={saving || designing || uploadingSample || !sampleResourceKey.trim().startsWith("resource:")}
                                title={studioQuoteHint || undefined}
                                onClick={() => void handleCloneUpstream()}
                            >
                                <span className="inline-flex items-center gap-1">
                                    <span>调用 MiniMax 复刻专属音色</span>
                                    {studioCompactCredits ? (
                                        <>
                                            <CreditSymbol />
                                            <span className="tabular-nums">{studioCompactCredits}</span>
                                        </>
                                    ) : null}
                                </span>
                            </Button>
                        ) : null}
                        <Button
                            type={(sourceType === "designed" || sourceType === "cloned") && canMiniMaxStudio ? "default" : "primary"}
                            block
                            loading={saving}
                            disabled={designing || cloning || uploadingSample}
                            onClick={() => void handleCreate()}
                        >
                            {sourceType === "designed" && canMiniMaxStudio
                                ? "仅保存为本地风格档案"
                                : sourceType === "cloned" && canMiniMaxStudio
                                  ? "仅保存为本地样本档案"
                                  : "保存到个人音色库"}
                        </Button>
                    </div>
                </div>
            </div>
        </Modal>
    );
}
