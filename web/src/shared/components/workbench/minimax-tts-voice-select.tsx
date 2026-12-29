import { App, Select } from "antd";
import { Star } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

import type { MiniMaxTtsVoice } from "@/shared/lib/minimax-tts";
import { fetchMiniMaxTtsVoices } from "@/shared/api/audio";
import { createUserVoice, deleteUserVoice, type UserVoiceItem } from "@/shared/api/user-voices";
import { channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { useUserStore } from "@/shared/stores/use-user-store";

type MiniMaxTtsVoiceSelectProps = {
    config: AiConfig;
    model: string;
    value: string;
    onChange: (value: string) => void;
    enabled?: boolean;
    personalVoices?: UserVoiceItem[];
    onVoicesChanged?: (voices: UserVoiceItem[]) => void;
};

export function MiniMaxTtsVoiceSelect({
    config,
    model,
    value,
    onChange,
    enabled = true,
    personalVoices = [],
    onVoicesChanged,
}: MiniMaxTtsVoiceSelectProps) {
    const { message } = App.useApp();
    const configRef = useRef(config);
    const token = useUserStore((state) => state.user?.id ?? "");
    const [voices, setVoices] = useState<MiniMaxTtsVoice[]>([]);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const [reload, setReload] = useState(0);
    const [togglingId, setTogglingId] = useState("");
    configRef.current = config;

    const requestConfig = { ...config, model, audioModel: model };
    const requestKey = `${channelIdForActiveModel(requestConfig)}|${model}|${token}`;

    useEffect(() => {
        if (!enabled) return;
        let active = true;
        setLoading(true);
        setError("");
        void fetchMiniMaxTtsVoices(configRef.current, model)
            .then((items) => {
                if (active) setVoices(items);
            })
            .catch((reason) => {
                if (active) setError(reason instanceof Error ? reason.message : "音色读取失败");
            })
            .finally(() => {
                if (active) setLoading(false);
            });
        return () => {
            active = false;
        };
    }, [enabled, model, reload, requestKey]);

    const favoriteByVoiceId = useMemo(() => {
        const map = new Map<string, UserVoiceItem>();
        for (const item of personalVoices) {
            if (item.voiceId && item.isFavorite) map.set(item.voiceId, item);
        }
        return map;
    }, [personalVoices]);

    const options = useMemo(() => {
        const base = voices.map((voice) => ({
            value: voice.voice_id,
            label: voice.voice_name || voice.voice_id,
            isFavorite: favoriteByVoiceId.has(voice.voice_id),
        }));
        base.sort((a, b) => Number(b.isFavorite) - Number(a.isFavorite));
        if (value && !base.some((item) => item.value === value)) {
            base.unshift({ value, label: value, isFavorite: favoriteByVoiceId.has(value) });
        }
        return base;
    }, [favoriteByVoiceId, value, voices]);

    const handleToggleFavorite = async (voiceId: string, label: string) => {
        if (!token || togglingId) return;
        setTogglingId(voiceId);
        try {
            const existing = favoriteByVoiceId.get(voiceId);
            if (existing) {
                await deleteUserVoice(existing.id);
                onVoicesChanged?.(personalVoices.filter((item) => item.id !== existing.id));
            } else {
                const created = await createUserVoice({
                    name: label,
                    provider: "minimax",
                    voiceId,
                    sourceType: "favorite",
                    isFavorite: true,
                });
                onVoicesChanged?.([created, ...personalVoices]);
            }
        } catch (err) {
            message.error(err instanceof Error ? err.message : "更新音色收藏失败");
        } finally {
            setTogglingId("");
        }
    };

    return (
        <Select
            className="w-full"
            value={value}
            options={options}
            loading={loading}
            showSearch
            styles={{ popup: { root: { zIndex: 1300 } } }}
            getPopupContainer={(trigger) => (trigger as HTMLElement).closest(".canvas-image-settings-popover") || document.body}
            optionFilterProp="label"
            optionRender={(option) => {
                const voiceId = String(option.data.value ?? "");
                const label = String(option.data.label ?? voiceId);
                const isFav = favoriteByVoiceId.has(voiceId);
                return (
                    <div className="flex items-center justify-between gap-2">
                        <span className="truncate">{label}</span>
                        {token && onVoicesChanged ? (
                            <button
                                type="button"
                                title={isFav ? "取消收藏" : "收藏到个人音色库"}
                                className="flex size-5 shrink-0 items-center justify-center rounded hover:bg-black/5 dark:hover:bg-white/10"
                                onMouseDown={(event) => {
                                    event.preventDefault();
                                    event.stopPropagation();
                                }}
                                onClick={(event) => {
                                    event.preventDefault();
                                    event.stopPropagation();
                                    void handleToggleFavorite(voiceId, label);
                                }}
                            >
                                <Star
                                    className="size-3.5"
                                    fill={isFav ? "#f59e0b" : "none"}
                                    color={isFav ? "#f59e0b" : "currentColor"}
                                />
                            </button>
                        ) : null}
                    </div>
                );
            }}
            notFoundContent={loading ? "正在读取音色…" : error || "暂无可用音色"}
            onOpenChange={(open) => {
                if (open && error) setReload((current) => current + 1);
            }}
            onChange={onChange}
        />
    );
}
