import { useEffect, useState } from "react";
import { InputNumber, Radio, Select } from "antd";
import { SlidersHorizontal, Star } from "lucide-react";

import { listUserVoices, type UserVoiceItem } from "@/shared/api/user-voices";
import { GrokTtsVoiceSelect } from "@/shared/components/workbench/grok-tts-voice-select";
import { MiniMaxTtsVoiceSelect } from "@/shared/components/workbench/minimax-tts-voice-select";
import { ImageSettingsTheme } from "@/shared/components/workbench/image-settings-panel";
import { UserVoiceLibraryModal } from "@/shared/components/workbench/user-voice-library-modal";
import {
    audioFormatOptions,
    audioVoiceOptions,
    normalizeAudioFormatValue,
    normalizeAudioSpeedValue,
    normalizeAudioVoiceValue,
} from "@/shared/lib/audio-generation";
import { type CanvasTheme } from "@/shared/lib/canvas-theme";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";

export type ContractAudioSettingKey = "audioVoice" | "audioFormat" | "audioSpeed" | "audioInstructions" | "audioMode";

type VoiceBinding = { characterNodeId: string; audioNodeId: string };

type ReferenceOption = { nodeId: string; kind?: string; label: string };

type ContractAudioSettingsPanelProps = {
    config: AiConfig & { audioVoiceBindings?: VoiceBinding[] };
    onConfigChange: (key: ContractAudioSettingKey, value: string) => void;
    theme: CanvasTheme;
    showTitle?: boolean;
    className?: string;
    referenceAudioLabels?: string[];
    references?: ReferenceOption[];
    onBindingsChange?: (bindings: VoiceBinding[]) => void;
};

/**
 * 音频生成能力合同设置面板（唯一权威共享实现，供画布音频弹层与 Agent 审批卡共同复用）：
 * 按目录协议决定是否走 Grok/MiniMax 动态音色代理，硬切不认模型名子串。
 */
export function ContractAudioSettingsPanel({
    config,
    onConfigChange,
    theme,
    showTitle = true,
    className = "w-[320px] space-y-4 rounded-2xl px-1 py-0.5",
    referenceAudioLabels,
    references = [],
    onBindingsChange,
}: ContractAudioSettingsPanelProps) {
    const model = config.model || config.audioModel || "";
    const protocol = catalogModelProtocol(config, model, config.audioChannelId || config.activeChannelId);
    const voice = normalizeAudioVoiceValue(config.audioVoice);
    const format = normalizeAudioFormatValue(config.audioFormat);
    const speed = normalizeAudioSpeedValue(config.audioSpeed);
    const useGrokVoices = protocol.toLowerCase().includes("grok");
    const useMiniMaxVoices = protocol.toLowerCase().includes("minimax");
    const audioMode =
        config.audioMode === "tts" || config.audioMode === "unified_edit"
            ? config.audioMode
            : referenceAudioLabels?.length
              ? "unified_edit"
              : "tts";
    const referenceVoice = audioMode === "unified_edit" && Boolean(referenceAudioLabels?.length);
    const audioReferences = references.filter((item) => item.kind === "audio");
    const characterReferences = references.filter((item) => item.kind === "character" || item.kind === "image");
    const [voiceModalOpen, setVoiceModalOpen] = useState(false);
    const [personalVoices, setPersonalVoices] = useState<UserVoiceItem[]>([]);

    useEffect(() => {
        let cancelled = false;
        void listUserVoices()
            .then((items) => {
                if (!cancelled) setPersonalVoices(items);
            })
            .catch(() => {
                // 未登录或离线状态下静默忽略个人音色库拉取失败，不影响渠道内置音色选择。
            });
        return () => {
            cancelled = true;
        };
    }, []);

    const applyPersonalVoice = (item: UserVoiceItem) => {
        if (item.voiceId) onConfigChange("audioVoice", item.voiceId);
        if (item.description && item.sourceType === "designed") {
            onConfigChange("audioInstructions", item.description);
        }
    };

    return (
        <ImageSettingsTheme theme={theme}>
            <div className={className} style={{ color: theme.node.text }} onMouseDown={(event) => event.stopPropagation()}>
                {showTitle ? <div className="text-lg font-semibold">音频设置</div> : null}
                <Radio.Group
                    value={audioMode}
                    onChange={(event) => onConfigChange("audioMode", event.target.value)}
                    options={[
                        { label: "朗读", value: "tts" },
                        { label: "配音", value: "unified_edit" },
                    ]}
                />
                {referenceVoice && characterReferences.length && onBindingsChange ? (
                    <div className="space-y-2">
                        <div className="text-xs opacity-70">角色音色对应</div>
                        {characterReferences.map((character) => {
                            const audioNodeId =
                                config.audioVoiceBindings?.find((binding) => binding.characterNodeId === character.nodeId)?.audioNodeId || "";
                            return (
                                <div key={character.nodeId} className="grid grid-cols-[minmax(64px,1fr)_minmax(0,1fr)] items-center gap-2 text-xs">
                                    <span className="truncate">{character.label}</span>
                                    <Select
                                        size="small"
                                        className="w-full"
                                        value={audioNodeId || undefined}
                                        placeholder="选择参考音频"
                                        options={audioReferences.map((audio) => ({ value: audio.nodeId, label: audio.label }))}
                                        onChange={(value) =>
                                            onBindingsChange([
                                                ...(config.audioVoiceBindings || []).filter((binding) => binding.characterNodeId !== character.nodeId),
                                                { characterNodeId: character.nodeId, audioNodeId: value },
                                            ])
                                        }
                                    />
                                </div>
                            );
                        })}
                    </div>
                ) : null}
                <div className="space-y-2">
                    <div className="flex items-center justify-between gap-2">
                        <div className="text-sm opacity-70">声音</div>
                        <button
                            type="button"
                            onClick={() => setVoiceModalOpen(true)}
                            className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs opacity-75 transition-opacity hover:opacity-100"
                            style={{ color: theme.node.text }}
                        >
                            <SlidersHorizontal className="size-3" />
                            <span>管理音色</span>
                        </button>
                    </div>
                    {referenceVoice ? (
                        <p className="text-xs leading-5 opacity-70">当前使用参考音色：{referenceAudioLabels!.join("、")}。本次不使用音色 ID。</p>
                    ) : useGrokVoices ? (
                        <GrokTtsVoiceSelect config={config} model={model} value={config.audioVoice || "eve"} onChange={(value) => onConfigChange("audioVoice", value)} />
                    ) : useMiniMaxVoices ? (
                        <MiniMaxTtsVoiceSelect
                            config={config}
                            model={model}
                            value={config.audioVoice || "female-yujie"}
                            onChange={(value) => onConfigChange("audioVoice", value)}
                            personalVoices={personalVoices}
                            onVoicesChanged={setPersonalVoices}
                        />
                    ) : (
                        <Select className="w-full" showSearch optionFilterProp="label" value={voice} options={audioVoiceOptions} onChange={(value) => onConfigChange("audioVoice", value)} />
                    )}
                    {!referenceVoice && personalVoices.length > 0 ? (
                        <div className="flex flex-wrap gap-1.5 pt-0.5">
                            {personalVoices.slice(0, 6).map((item) => {
                                const selected = Boolean(item.voiceId && item.voiceId === (config.audioVoice || ""));
                                return (
                                    <button
                                        key={item.id}
                                        type="button"
                                        onClick={() => applyPersonalVoice(item)}
                                        className="inline-flex max-w-[140px] items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] transition-colors"
                                        style={{
                                            borderColor: selected ? theme.node.activeStroke : theme.node.stroke,
                                            background: selected ? theme.toolbar.activeBg : "transparent",
                                            color: theme.node.text,
                                        }}
                                        title={item.description || item.voiceId || item.name}
                                    >
                                        {item.isFavorite ? <Star className="size-2.5 shrink-0 fill-amber-400 text-amber-400" /> : null}
                                        <span className="truncate">{item.name}</span>
                                    </button>
                                );
                            })}
                        </div>
                    ) : null}
                </div>
                <div className="space-y-2">
                    <div className="text-sm opacity-70">格式</div>
                    <div className="grid grid-cols-3 gap-2.5">
                        {audioFormatOptions.map((item) => (
                            <button
                                key={item.value}
                                type="button"
                                className="rounded-xl px-3 py-2 text-sm"
                                style={{
                                    background: format === item.value ? theme.toolbar.activeBg : "transparent",
                                    border: `1px solid ${format === item.value ? theme.node.activeStroke : theme.node.stroke}`,
                                    color: theme.node.text,
                                }}
                                onClick={() => onConfigChange("audioFormat", item.value)}
                            >
                                {item.label}
                            </button>
                        ))}
                    </div>
                </div>
                <div className="space-y-2">
                    <div className="text-sm opacity-70">语速</div>
                    {referenceVoice ? (
                        <p className="text-xs leading-5 opacity-70">参考音色模式请在提示词中描述语速和停顿。</p>
                    ) : (
                        <>
                            <Radio.Group
                                value={speed}
                                options={["0.75", "1", "1.25", "1.5"].map((value) => ({ value, label: `${value}x` }))}
                                onChange={(event) => onConfigChange("audioSpeed", event.target.value)}
                            />
                            <InputNumber
                                aria-label="语速"
                                min={0.25}
                                max={4}
                                step={0.05}
                                value={Number(speed)}
                                className="w-full"
                                onChange={(value) => {
                                    if (value !== null) onConfigChange("audioSpeed", normalizeAudioSpeedValue(String(value)));
                                }}
                            />
                        </>
                    )}
                </div>
                <div className="space-y-2">
                    <div className="text-sm opacity-70">声音指令</div>
                    <textarea
                        aria-label="声音指令"
                        value={config.audioInstructions || ""}
                        placeholder="例如：语速轻快，语气兴奋。"
                        className="h-20 w-full resize-none rounded-xl border bg-transparent px-3 py-2 text-sm leading-5 outline-none"
                        style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                        onChange={(event) => onConfigChange("audioInstructions", event.target.value)}
                        onMouseDown={(event) => event.stopPropagation()}
                    />
                </div>
            </div>
            <UserVoiceLibraryModal
                open={voiceModalOpen}
                onClose={() => setVoiceModalOpen(false)}
                theme={theme}
                config={config}
                activeModel={model}
                activeVoiceId={config.audioVoice || ""}
                defaultProvider={useMiniMaxVoices ? "minimax" : useGrokVoices ? "grok" : ""}
                referenceAudioOptions={audioReferences.map((item) => ({ label: item.label }))}
                onApplyVoice={applyPersonalVoice}
                onVoicesChanged={setPersonalVoices}
            />
        </ImageSettingsTheme>
    );
}
