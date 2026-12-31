import { InputNumber, Slider, Switch } from "antd";

import { ImageSettingsTheme } from "@/shared/components/workbench/image-settings-panel";
import { MediaSettingsNotice } from "@/shared/components/workbench/media-settings-notice";
import { catalogCapabilityConfigForModel, catalogHasPricedSelector, catalogPriceTiersForModel, resolveVideoOperation, videoDurationOptions, videoProfileForOperation } from "@/shared/lib/catalog-capability";
import { type CanvasTheme } from "@/shared/lib/canvas-theme";
import { preserveVideoSettings } from "@/shared/lib/media-settings";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";
import { normalizeSeedanceRatio, seedancePixelLabel, seedanceRatioOptions } from "@/shared/lib/seedance-video";
import { fpsBandForFps, parseExplicitFps, resolveFpsBand } from "@/shared/lib/video-fps";
import { normalizeVideoResolutionValue } from "@/shared/lib/video-settings-pure";

export const videoResolutionOptions = [
    { value: "480p", label: "480p" },
    { value: "720p", label: "720p" },
    { value: "1080p", label: "1080p" },
    { value: "2k", label: "2K" },
    { value: "4k", label: "4K" },
];

const sizeOptions = [
    { value: "1280x720", label: "横屏", width: 1280, height: 720 },
    { value: "720x1280", label: "竖屏", width: 720, height: 1280 },
    { value: "1024x1024", label: "方形", width: 1024, height: 1024 },
    { value: "1792x1024", label: "宽屏", width: 1792, height: 1024 },
    { value: "1024x1792", label: "长图", width: 1024, height: 1792 },
    { value: "auto", label: "auto", width: 0, height: 0 },
];

export function videoResolutionLabel(value: string) {
    const resolution = normalizeVideoResolutionValue(value);
    if (!resolution) return "";
    return /(k|p)$/i.test(resolution) ? resolution : `${resolution}p`;
}

export function videoSizeLabel(value: string) {
    const ratio = normalizeSeedanceRatio(value);
    if (value === "adaptive" || value === "auto") return "自适应";
    if (ratio === value) return seedanceRatioOptions.find((item) => item.value === ratio)?.label || ratio;
    const presetRatio = seedanceRatioOptions.find((item) =>
        item.value !== "adaptive" && videoResolutionOptions.some((resolution) => seedancePixelLabel(resolution.value, item.value) === value),
    );
    if (presetRatio) return presetRatio.label;
    const size = normalizeVideoSizeValue(value);
    return sizeOptions.find((item) => item.value === size)?.label || size;
}

export function videoSecondsLabel(value: string) {
    if (String(value).trim() === "-1") return "智能";
    return `${value || "6"}s`;
}

function normalizeVideoSizeValue(value: string) {
    if (value === "auto") return "auto";
    if (/^\d+x\d+$/.test(value || "")) return value;
    return ["9:16", "2:3", "3:4"].includes(value) ? "720x1280" : "1280x720";
}

export type VideoSettingKey =
    | "vquality"
    | "size"
    | "videoSeconds"
    | "videoMode"
    | "videoNegativePrompt"
    | "videoGenerateAudio"
    | "videoWatermark"
    | "videoPromptExtend"
    | "videoOutputFormat"
    | "videoCameraFixed"
    | "videoReturnLastFrame"
    | "fpsBand";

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
            aria-pressed={selected}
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
    const model = modelName || config.videoModel || config.model || "";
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
    const selectedFps = parseExplicitFps(config.fpsBand);
    const baseSelector = {
        operation,
        vquality: preserved.vquality,
        size: preserved.size,
        videoSeconds: preserved.videoSeconds,
        videoGenerateAudio: config.videoGenerateAudio,
        fpsBand: resolveFpsBand(config.fpsBand),
    };
    const priced = (override: Record<string, string | number | undefined>) => !tiers.length || catalogHasPricedSelector(tiers, { ...baseSelector, ...override });

    return (
        <ImageSettingsTheme theme={theme}>
            <div className={className} style={{ color: theme.node.text }} onMouseDown={(event) => event.stopPropagation()}>
                {showTitle ? <div className="text-lg font-semibold">视频设置</div> : null}
                <MediaSettingsNotice config={{ ...config, size: preserved.size, videoSeconds: preserved.videoSeconds, vquality: preserved.vquality }} capability="video" onChange={(field, value) => onConfigChange(field as VideoSettingKey, String(value))} />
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
                                const band = fpsBandForFps(value);
                                const isSelected =
                                    selectedFps !== undefined
                                        ? selectedFps === value
                                        : Boolean(config.fpsBand === band && fpsOptions.filter((item) => fpsBandForFps(item) === band).length === 1);
                                return (
                                    <OptionPill key={text} selected={isSelected} theme={theme} disabled={!priced({ fpsBand: band })} onClick={() => onConfigChange("fpsBand", text)}>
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
                {!visualOnly && contract.promptExtend?.supported ? (
                    <div className="flex items-center justify-between gap-3">
                        <div className="text-sm opacity-70">智能优化提示词</div>
                        <Switch
                            checked={
                                config.videoPromptExtend === "true" || config.videoPromptExtend === "false"
                                    ? config.videoPromptExtend === "true"
                                    : Boolean(contract.promptExtend.default)
                            }
                            onChange={(checked) => onConfigChange("videoPromptExtend", checked ? "true" : "false")}
                        />
                    </div>
                ) : null}
                {!visualOnly && contract.outputFormat?.supported && (contract.outputFormat.values?.length || 0) > 0 ? (
                    <div className="space-y-2">
                        <div className="text-sm opacity-70">输出格式</div>
                        <div className="grid grid-cols-4 gap-2.5">
                            {(contract.outputFormat.values || []).map((fmt) => {
                                const currentFmt = (config.videoOutputFormat || contract.outputFormat?.default || "").toLowerCase();
                                return (
                                    <OptionPill key={fmt} selected={currentFmt === fmt.toLowerCase()} theme={theme} onClick={() => onConfigChange("videoOutputFormat", fmt)}>
                                        {fmt.toUpperCase()}
                                    </OptionPill>
                                );
                            })}
                        </div>
                    </div>
                ) : null}
                {!visualOnly && contract.cameraFixed?.supported ? (
                    <div className="flex items-center justify-between gap-3">
                        <div className="text-sm opacity-70">固定镜头</div>
                        <Switch
                            checked={
                                config.videoCameraFixed === "true" || config.videoCameraFixed === "false"
                                    ? config.videoCameraFixed === "true"
                                    : Boolean(contract.cameraFixed.default)
                            }
                            onChange={(checked) => onConfigChange("videoCameraFixed", checked ? "true" : "false")}
                        />
                    </div>
                ) : null}
                {!visualOnly && contract.returnLastFrame?.supported ? (
                    <div className="flex items-center justify-between gap-3">
                        <div className="text-sm opacity-70">返回尾帧图</div>
                        <Switch
                            checked={
                                config.videoReturnLastFrame === "true" || config.videoReturnLastFrame === "false"
                                    ? config.videoReturnLastFrame === "true"
                                    : Boolean(contract.returnLastFrame.default)
                            }
                            onChange={(checked) => onConfigChange("videoReturnLastFrame", checked ? "true" : "false")}
                        />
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
