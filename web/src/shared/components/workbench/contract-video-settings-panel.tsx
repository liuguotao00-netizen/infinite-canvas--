"use client";

import { InputNumber, Slider, Switch } from "antd";

import { ImageSettingsTheme } from "@/shared/components/workbench/image-settings-panel";
import { MediaSettingsNotice } from "@/shared/components/workbench/media-settings-notice";
import { catalogCapabilityConfigForModel, catalogHasPricedSelector, catalogPriceTiersForModel, resolveVideoOperation, videoDurationOptions, videoProfileForOperation } from "@/shared/lib/catalog-capability";
import { type CanvasTheme } from "@/shared/lib/canvas-theme";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";
import { preserveVideoSettings } from "@/shared/lib/media-settings";

type VideoSettingKey = "vquality" | "size" | "videoSeconds" | "videoMode" | "videoNegativePrompt" | "videoGenerateAudio" | "videoWatermark" | "fpsBand";

type Props = {
    config: AiConfig;
    operation?: string;
    modelName?: string;
    onConfigChange: (key: VideoSettingKey, value: string) => void;
    theme: CanvasTheme;
    showTitle?: boolean;
    className?: string;
    hideNegativePrompt?: boolean;
    visualOnly?: boolean;
};

function OptionPill({ selected, theme, onClick, children, disabled }: { selected: boolean; theme: CanvasTheme; onClick: () => void; children: React.ReactNode; disabled?: boolean }) {
    return (
        <button
            type="button"
            disabled={disabled}
            onClick={onClick}
            className="rounded-xl px-3 py-2 text-sm transition"
            style={{
                opacity: disabled ? 0.4 : 1,
                background: selected ? theme.toolbar.activeBg : "transparent",
                border: `1px solid ${selected ? theme.node.activeStroke : theme.node.stroke}`,
                color: theme.node.text,
            }}
        >
            {children}
        </button>
    );
}

export function ContractVideoSettingsPanel({ config, operation: operationProp, modelName, onConfigChange, theme, showTitle = true, className = "w-[320px] space-y-4 rounded-2xl px-1 py-0.5", hideNegativePrompt = false, visualOnly = false }: Props) {
    const model = modelName || config.videoModel || config.model;
    const raw = catalogCapabilityConfigForModel(config, model, config.videoChannelId)?.video;
    const operation = operationProp || resolveVideoOperation({ imageCount: 0, videoCount: 0, audioCount: 0 }, config.videoMode);
    const contract = raw ? videoProfileForOperation(raw, operation) || raw : null;
    const tiers = catalogPriceTiersForModel(config, model, config.videoChannelId);
    if (!contract) {
        return (
            <ImageSettingsTheme theme={theme}>
                <div className={className} style={{ color: theme.node.text }}>
                    {showTitle ? <div className="text-lg font-semibold">视频设置</div> : null}
                    <div className="text-sm opacity-70">当前模型未配置能力合同，请在模型管理中配置后再使用。</div>
                </div>
            </ImageSettingsTheme>
        );
    }

    const protocol = catalogModelProtocol(config, model, config.videoChannelId) || undefined;
    const preservedVideo = preserveVideoSettings(contract, { seconds: config.videoSeconds, ratio: config.size, resolution: config.vquality }, protocol);
    const preserved = { videoSeconds: preservedVideo.seconds, size: preservedVideo.ratio, vquality: preservedVideo.resolution };
    const ratios = contract.ratios || [];
    const resolutions = (contract.resolutions || []).map((item) => String(item));
    const durationValues = videoDurationOptions(contract);
    const useDurationSlider = (contract.duration?.selection === "range" && durationValues.length > 6) || durationValues.length > 8;
    const audioSupported = contract.generateAudio?.supported === true;
    const watermarkSupported = contract.watermark?.supported === true;
    const processing = contract.processing;
    const fpsOptions = processing?.fpsPolicy === "user_select" ? processing.fpsOptions || [] : [];
    const baseSelector = {
        operation,
        vquality: preserved.vquality,
        size: preserved.size,
        videoSeconds: preserved.videoSeconds,
        videoGenerateAudio: config.videoGenerateAudio,
        fpsBand: config.fpsBand,
    };
    const priced = (override: Record<string, string | number | undefined>) => !tiers.length || catalogHasPricedSelector(tiers, { ...baseSelector, ...override });

    return (
        <ImageSettingsTheme theme={theme}>
            <div className={className} style={{ color: theme.node.text }} onMouseDown={(event) => event.stopPropagation()}>
                {showTitle ? <div className="text-lg font-semibold">视频设置</div> : null}
                <MediaSettingsNotice config={{ ...config, size: preserved.size, videoSeconds: preserved.videoSeconds, vquality: preserved.vquality }} capability="video" onChange={(field, value) => onConfigChange(field as VideoSettingKey, value)} />
                {resolutions.length ? (
                    <div className="space-y-2">
                        <div className="text-sm opacity-70">分辨率</div>
                        <div className="grid grid-cols-3 gap-2.5">
                            {resolutions.map((value) => (
                                <OptionPill
                                    key={value}
                                    selected={preserved.vquality === value}
                                    theme={theme}
                                    disabled={!priced({ vquality: value })}
                                    onClick={() => onConfigChange("vquality", value)}
                                >
                                    {value}
                                </OptionPill>
                            ))}
                        </div>
                    </div>
                ) : null}
                {ratios.length ? (
                    <div className="space-y-2">
                        <div className="text-sm opacity-70">画幅</div>
                        <div className="grid grid-cols-3 gap-2.5">
                            {ratios.map((value) => (
                                <OptionPill key={value} selected={preserved.size === value} theme={theme} disabled={!priced({ size: value })} onClick={() => onConfigChange("size", value)}>
                                    {value}
                                </OptionPill>
                            ))}
                        </div>
                    </div>
                ) : null}
                {!visualOnly && durationValues.length ? (
                    <div className="space-y-2">
                        <div className="text-sm opacity-70">时长（秒）</div>
                        {useDurationSlider ? (
                            <div className="flex items-center gap-3">
                                <Slider
                                    className="flex-1"
                                    min={durationValues[0]}
                                    max={durationValues[durationValues.length - 1]}
                                    step={contract.duration?.step || 1}
                                    value={Number(preserved.videoSeconds) || durationValues[0]}
                                    onChange={(value) => onConfigChange("videoSeconds", String(value))}
                                />
                                <InputNumber
                                    min={durationValues[0]}
                                    max={durationValues[durationValues.length - 1]}
                                    step={contract.duration?.step || 1}
                                    value={Number(preserved.videoSeconds) || durationValues[0]}
                                    onChange={(value) => onConfigChange("videoSeconds", String(value || durationValues[0]))}
                                />
                            </div>
                        ) : (
                            <div className="grid grid-cols-4 gap-2.5">
                                {durationValues.map((value) => {
                                    const text = String(value);
                                    return (
                                        <OptionPill
                                            key={text}
                                            selected={preserved.videoSeconds === text}
                                            theme={theme}
                                            disabled={!priced({ videoSeconds: text })}
                                            onClick={() => onConfigChange("videoSeconds", text)}
                                        >
                                            {text}s
                                        </OptionPill>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                ) : null}
                {!visualOnly && fpsOptions.length ? (
                    <div className="space-y-2">
                        <div className="text-sm opacity-70">输出帧率</div>
                        <div className="grid grid-cols-4 gap-2.5">
                            {fpsOptions.map((value) => {
                                const text = String(value);
                                const band = value <= 30 ? "le30" : value <= 60 ? "le60" : "le120";
                                return (
                                    <OptionPill key={text} selected={config.fpsBand === band} theme={theme} disabled={!priced({ fpsBand: band })} onClick={() => onConfigChange("fpsBand", band)}>
                                        {text}fps
                                    </OptionPill>
                                );
                            })}
                        </div>
                    </div>
                ) : null}
                {!visualOnly && audioSupported ? (
                    <div className="flex items-center justify-between gap-3">
                        <div className="text-sm opacity-70">生成声音</div>
                        <Switch checked={config.videoGenerateAudio === "true"} onChange={(checked) => onConfigChange("videoGenerateAudio", checked ? "true" : "false")} />
                    </div>
                ) : null}
                {!visualOnly && watermarkSupported ? (
                    <div className="flex items-center justify-between gap-3">
                        <div className="text-sm opacity-70">水印</div>
                        <Switch checked={config.videoWatermark === "true"} onChange={(checked) => onConfigChange("videoWatermark", checked ? "true" : "false")} />
                    </div>
                ) : null}
                {!hideNegativePrompt ? (
                    <div className="space-y-2">
                        <div className="text-sm opacity-70">负向提示词</div>
                        <textarea
                            className="min-h-[72px] w-full rounded-xl border px-3 py-2 text-sm"
                            style={{ background: "transparent", color: theme.node.text, borderColor: theme.node.stroke }}
                            value={config.videoNegativePrompt || ""}
                            onChange={(event) => onConfigChange("videoNegativePrompt", event.target.value)}
                        />
                    </div>
                ) : null}
            </div>
        </ImageSettingsTheme>
    );
}
