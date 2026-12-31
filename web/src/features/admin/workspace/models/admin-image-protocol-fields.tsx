import { InputNumber, Segmented, Select, Switch, Tooltip, Typography } from "antd";

import type { ImageCapabilityConfig, ImageResponseFormat } from "@/shared/types/image-capability";
import { imageCapabilityFromRecord, mergeImageCapabilityIntoRecord } from "@/shared/lib/image-capability-bridge";
import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";
import { imageSizeConfigWithPresets, imageSizePresets } from "@/shared/lib/image-size-presets";

import { ImageSizeMatrixEditor } from "./image-size-matrix-editor";

function uniqueStrings(values: unknown) {
    if (!Array.isArray(values)) return [] as string[];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const item of values) {
        const text = String(item ?? "").trim();
        if (!text || seen.has(text)) continue;
        seen.add(text);
        out.push(text);
    }
    return out;
}

function QualityValueInlineEditor({
    profile,
    disabled,
    onChange,
}: {
    profile: ImageCapabilityConfig;
    disabled?: boolean;
    onChange: (quality: ImageCapabilityConfig["quality"]) => void;
}) {
    const values = profile.quality.values;
    const toggle = (value: string) => {
        const next = values.includes(value) ? values.filter((item) => item !== value) : [...values, value];
        const defaultValue = profile.quality.default && next.includes(profile.quality.default) ? profile.quality.default : next[0] || "auto";
        onChange({ ...profile.quality, values: next, default: defaultValue });
    };
    const suggestions = ["auto", "low", "medium", "high", "1k", "2k", "4k"];
    const choices = [...new Set([...suggestions, ...values])];
    return (
        <>
            <div className="flex flex-wrap gap-1.5">
                {choices.map((value) => {
                    const selected = values.includes(value);
                    return (
                        <button
                            key={value}
                            type="button"
                            disabled={disabled}
                            className={`rounded-md border px-2 py-0.5 text-xs ${selected ? "border-neutral-400 bg-neutral-100 dark:border-white/25 dark:bg-white/10" : "border-neutral-200 dark:border-white/10"}`}
                            onClick={() => toggle(value)}
                        >
                            {value}
                            {profile.quality.default === value ? " ★" : ""}
                        </button>
                    );
                })}
            </div>
            {values.length ? (
                <span className="amd-inline-kv">
                    默认
                    <Select
                        size="small"
                        style={{ width: 112 }}
                        disabled={disabled}
                        options={values.map((value) => ({ value, label: value }))}
                        value={values.includes(profile.quality.default) ? profile.quality.default : values[0]}
                        onChange={(defaultValue) => onChange({ ...profile.quality, default: defaultValue })}
                    />
                </span>
            ) : null}
        </>
    );
}

/** 自由协议图片模型能力配置：顶部尺寸参数条 + 横纵直改矩阵 + 单轴设置行。 */
export function AdminImageProtocolPanel({
    config,
    protocol,
    disabled,
    imageMatrixToolsHost,
    onPatchRoot,
}: {
    config: Record<string, unknown>;
    protocol: string;
    disabled?: boolean;
    imageMatrixToolsHost?: HTMLElement | null;
    onPatchRoot: (next: Record<string, unknown>) => void;
}) {
    const profile = imageCapabilityFromRecord(config) ?? emptyAdminImageCapability();

    const applyImage = (image: ImageCapabilityConfig) => {
        onPatchRoot(mergeImageCapabilityIntoRecord(config, image));
    };

    const update = (patch: Partial<ImageCapabilityConfig>) => applyImage({ ...profile, ...patch });
    const updateSize = (patch: Partial<ImageCapabilityConfig["size"]>) => update({ size: { ...profile.size, ...patch } });
    const updateQuality = (patch: Partial<ImageCapabilityConfig["quality"]>) => update({ quality: { ...profile.quality, ...patch } });

    return (
        <div className="min-w-0">
            <div className="amd-sub-toolbar">
                <div className="flex flex-wrap items-center gap-3">
                    <span className="amd-ctrl-lbl">尺寸参数</span>
                    <Segmented
                        size="small"
                        disabled={disabled}
                        value={profile.size.parameter}
                        options={[
                            { label: "不发送", value: "none" },
                            { label: "size", value: "size" },
                            { label: "aspect_ratio", value: "aspect_ratio" },
                        ]}
                        onChange={(value) => {
                            const parameter = value as ImageCapabilityConfig["size"]["parameter"];
                            if (parameter === "none") {
                                updateSize({ parameter, values: [], presets: undefined, default: "auto", allowCustom: false });
                                return;
                            }
                            updateSize(imageSizeConfigWithPresets({ ...profile, size: { ...profile.size, parameter } }, imageSizePresets({ ...profile, size: { ...profile.size, parameter } })));
                        }}
                    />
                    <span className="text-xs opacity-55">size 发像素，aspect_ratio 发比例</span>
                </div>
            </div>

            {profile.size.parameter !== "none" ? (
                <ImageSizeMatrixEditor
                    profile={profile}
                    disabled={disabled}
                    toolsHost={imageMatrixToolsHost}
                    onClearDefault={() => updateSize({ default: "auto" })}
                    onChangeSize={updateSize}
                />
            ) : null}

            <div className="amd-rows has-top-border">
                {profile.size.parameter !== "none" ? (
                    <div className="amd-row">
                        <span className="amd-row-k">允许自定义尺寸</span>
                        <div className="amd-row-v">
                            <Switch
                                size="small"
                                checked={profile.size.allowCustom}
                                disabled={disabled}
                                onChange={(allowCustom) => updateSize({ allowCustom })}
                            />
                            <span className="text-xs opacity-55">{profile.size.allowCustom ? "允许支持值之外的尺寸" : "仅限上方配置尺寸"}</span>
                        </div>
                    </div>
                ) : null}

                <div className="amd-row">
                    <span className="amd-row-k">
                        <span>单次最多张数</span>
                        <Tooltip title="maxOutputs">
                            <span className="amd-tip-icon">?</span>
                        </Tooltip>
                    </span>
                    <div className="amd-row-v">
                        <span className="amd-inline-kv">
                            <InputNumber
                                size="small"
                                min={1}
                                max={15}
                                style={{ width: 84 }}
                                disabled={disabled}
                                value={profile.maxOutputs}
                                onChange={(maxOutputs) => update({ maxOutputs: maxOutputs || 1 })}
                            />
                            张
                        </span>
                    </div>
                </div>

                <div className="amd-row">
                    <span className="amd-row-k">
                        <span>图片质量</span>
                        <Tooltip title="quality">
                            <span className="amd-tip-icon">?</span>
                        </Tooltip>
                    </span>
                    <div className="amd-row-v">
                        <Switch
                            size="small"
                            checked={profile.quality.supported}
                            disabled={disabled}
                            onChange={(supported) => updateQuality({ supported, values: supported ? uniqueStrings(profile.quality.values) : [] })}
                        />
                        {profile.quality.supported ? (
                            <QualityValueInlineEditor profile={profile} disabled={disabled} onChange={updateQuality} />
                        ) : (
                            <span className="text-xs opacity-50">不发送</span>
                        )}
                        {protocol === "gemini-image" && profile.resolutionUsesQuality ? (
                            <Typography.Text type="secondary" className="text-xs">
                                （resolutionUsesQuality）
                            </Typography.Text>
                        ) : null}
                    </div>
                </div>

                <div className="amd-row">
                    <span className="amd-row-k">透明背景</span>
                    <div className="amd-row-v">
                        <Switch
                            size="small"
                            checked={profile.transparentBackground.supported}
                            disabled={disabled}
                            onChange={(supported) => update({ transparentBackground: { supported, default: supported ? profile.transparentBackground.default : false } })}
                        />
                        {profile.transparentBackground.supported ? (
                            <span className="amd-inline-kv">
                                默认开启
                                <Switch
                                    size="small"
                                    checked={profile.transparentBackground.default}
                                    disabled={disabled}
                                    onChange={(def) => update({ transparentBackground: { supported: true, default: def } })}
                                />
                            </span>
                        ) : (
                            <span className="text-xs opacity-50">不发送</span>
                        )}
                    </div>
                </div>

                <div className="amd-row">
                    <span className="amd-row-k">
                        <span>响应格式</span>
                        <Tooltip title="response_format">
                            <span className="amd-tip-icon">?</span>
                        </Tooltip>
                    </span>
                    <div className="amd-row-v">
                        <Switch
                            size="small"
                            checked={profile.responseFormat.supported}
                            disabled={disabled}
                            onChange={(supported) => update({ responseFormat: { supported, default: profile.responseFormat.default || "auto" } })}
                        />
                        {profile.responseFormat.supported ? (
                            <Select
                                size="small"
                                style={{ width: 160 }}
                                disabled={disabled}
                                options={[
                                    { value: "auto", label: "自动" },
                                    { value: "url", label: "URL" },
                                    { value: "b64_json", label: "Base64" },
                                ]}
                                value={profile.responseFormat.default || "auto"}
                                onChange={(defaultValue) => update({ responseFormat: { ...profile.responseFormat, default: defaultValue as ImageResponseFormat } })}
                            />
                        ) : (
                            <span className="text-xs opacity-50">不发送</span>
                        )}
                    </div>
                </div>

                <div className="amd-row">
                    <span className="amd-row-k">
                        <span>输出格式</span>
                        <Tooltip title="output_format">
                            <span className="amd-tip-icon">?</span>
                        </Tooltip>
                    </span>
                    <div className="amd-row-v">
                        <Switch
                            size="small"
                            checked={profile.outputFormat.supported}
                            disabled={disabled}
                            onChange={(supported) => update({ outputFormat: { supported } })}
                        />
                        <span className="text-xs opacity-55">{profile.outputFormat.supported ? "支持请求 PNG 等格式" : "不发送"}</span>
                    </div>
                </div>
            </div>
        </div>
    );
}
