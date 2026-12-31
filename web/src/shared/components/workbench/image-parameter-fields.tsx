import { Input, InputNumber, Select, Switch, Tooltip } from "antd";
import { HelpCircle } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { ImageSizePicker } from "@/shared/components/workbench/image-size-picker";
import type { ImageCapabilityConfig, ImageParameter, ImageParameterValue } from "@/shared/types/image-capability";
import { imageHostControls, imageParameterAccepts, parseImageParameters } from "@/shared/lib/image-parameters";
import { imageSizePresets } from "@/shared/lib/image-size-presets";
import { imageQualityLabel } from "@/shared/components/workbench/image-settings-shared";
import { preserveImageSettings, type ImageSettings } from "@/shared/lib/media-settings";

function effectiveImageParameter(field: ImageParameter, profile: ImageCapabilityConfig): ImageParameter {
    if (field.name === "quality" && (!field.values || field.values.length === 0) && profile.quality.supported && profile.quality.values.length) {
        return { ...field, values: profile.quality.values };
    }
    if (field.name === "count" && (field.max === undefined || field.max < profile.maxOutputs)) {
        return { ...field, max: profile.maxOutputs };
    }
    return field;
}

function parameterUsesInlineChoices(field: ImageParameter) {
    if (field.name === "quality") return false;
    return field.encoding === "ratio" || field.name === "size" || field.name === "imageResolution";
}

function ImageParameterInput({
    field,
    value,
    disabled,
    inlineChoices = false,
    onChange,
}: {
    field: ImageParameter;
    value?: ImageParameterValue;
    disabled?: boolean;
    inlineChoices?: boolean;
    onChange: (value: ImageParameterValue | undefined) => void;
}) {
    const [draft, setDraft] = useState(value);
    const editing = useRef(false);
    useEffect(() => {
        if (!editing.current) setDraft(value);
    }, [value]);
    const changeDraft = (next: ImageParameterValue | undefined) => {
        setDraft(next);
        onChange(next);
    };
    const invalid = draft !== undefined && !imageParameterAccepts(field, draft);
    if (field.values?.length) {
        if (inlineChoices) {
            const ratios = field.encoding === "ratio" || (field.name === "size" && field.values.some((item) => typeof item === "string" && /^\d+(?:\.\d+)?:\d+(?:\.\d+)?$/.test(item)));
            return (
                <div className="image-size-picker">
                    <div className={ratios ? "image-size-ratios" : "image-size-tiers"} role="group" aria-label={field.label}>
                        {field.values.map((option) => {
                            const dimensions = ratios && typeof option === "string" ? option.split(":").map(Number) : [];
                            const [width, height] = dimensions;
                            return (
                                <button type="button" key={`${typeof option}:${option}`} disabled={disabled} aria-pressed={value === option} onClick={() => onChange(option)}>
                                    {width > 0 && height > 0 ? <span aria-hidden="true" className="image-size-ratio-icon" style={{ width: 24 * Math.min(1, width / height), height: 24 * Math.min(1, height / width) }} /> : null}
                                    <span>
                                        {option === "auto"
                                            ? field.name === "size"
                                                ? "自动"
                                                : field.name === "quality"
                                                  ? "自动质量"
                                                  : "自动"
                                            : typeof option === "boolean"
                                              ? option
                                                  ? "开启"
                                                  : "关闭"
                                              : field.name === "imageResolution"
                                                ? String(option).toUpperCase()
                                                : String(option)}
                                    </span>
                                </button>
                            );
                        })}
                    </div>
                    {!field.required && field.default === undefined ? (
                        <button type="button" className="image-size-auto" disabled={disabled} aria-pressed={value === undefined} onClick={() => onChange(undefined)}>
                            跟随模型默认
                        </button>
                    ) : null}
                </div>
            );
        }
        return (
            <Select
                className="w-full"
                disabled={disabled}
                allowClear={!field.required}
                value={value === undefined ? undefined : String(value)}
                placeholder="跟随模型默认"
                options={field.values.map((v) => ({
                    value: String(v),
                    label: field.name === "quality" ? imageQualityLabel(String(v)) : typeof v === "boolean" ? (v ? "开启" : "关闭") : String(v),
                }))}
                onChange={(next) => onChange(next === undefined ? undefined : field.values!.find((v) => String(v) === next))}
            />
        );
    }
    if (field.type === "boolean") return <Switch aria-label={field.label} disabled={disabled} checked={value === true} onChange={onChange} />;
    if (field.type === "integer" || field.type === "number")
        return (
            <InputNumber
                className="w-full"
                aria-label={field.label}
                disabled={disabled}
                value={typeof draft === "number" ? draft : null}
                status={invalid ? "error" : undefined}
                changeOnBlur={false}
                onFocus={() => {
                    editing.current = true;
                }}
                onBlur={() => {
                    editing.current = false;
                }}
                min={field.min}
                max={field.max}
                step={field.step ?? (field.type === "integer" ? 1 : undefined)}
                precision={field.type === "integer" ? 0 : undefined}
                placeholder="跟随模型默认"
                onChange={(next) => changeDraft(next ?? undefined)}
            />
        );
    return (
        <Input
            aria-label={field.label}
            disabled={disabled}
            value={typeof draft === "string" ? draft : ""}
            status={invalid ? "error" : undefined}
            maxLength={field.maxLength}
            placeholder="跟随模型默认"
            onFocus={() => {
                editing.current = true;
            }}
            onBlur={() => {
                editing.current = false;
            }}
            onChange={(event) => changeDraft(event.target.value || undefined)}
        />
    );
}

export function ImageParameterFields({
    profile,
    config,
    onChange,
    showCount = true,
    showSize = true,
    showQuality = true,
    showTransparent = true,
    countLimit,
    protocol,
}: {
    profile: ImageCapabilityConfig;
    config: ImageSettings;
    onChange: (
        key: "size" | "quality" | "imageResolution" | "transparentBackground" | "count" | "imageParameters",
        value: string | Record<string, ImageParameterValue>,
    ) => void;
    showCount?: boolean;
    showSize?: boolean;
    showQuality?: boolean;
    showTransparent?: boolean;
    countLimit?: number;
    protocol?: string;
}) {
    const preserved = preserveImageSettings(profile, config, protocol);
    const values: Record<string, ImageParameterValue | undefined> = {
        ...parseImageParameters(preserved.imageParameters),
        ...Object.fromEntries(
            (profile.parameters || [])
                .filter((field) => imageHostControls.has(field.name))
                .map((field) => {
                    const raw = preserved[field.name as keyof typeof preserved];
                    const text = typeof raw === "string" ? raw : "";
                    return [field.name, field.type === "boolean" ? text === "true" : field.type === "number" || field.type === "integer" ? Number(text) : text];
                }),
        ),
    };
    const sizeField = profile.parameters?.find((p) => p.name === "size");
    const usesSizePresets = profile.resolution.supported || profile.size.parameter === "size" || sizeField?.encoding === "pixels" || profile.parameters?.some((p) => p.name === "imageResolution");
    const groupedSize = showSize && profile.size.parameter !== "none" && usesSizePresets && imageSizePresets(profile).length > 0;
    const fields = (profile.parameters || []).filter(
        (p) =>
            p.enabled !== false &&
            (!groupedSize || (p.name !== "size" && p.name !== "imageResolution")) &&
            (p.name !== "count" || (showCount && (countLimit === undefined ? (p.max ?? 1) > 1 : countLimit > 1))) &&
            (p.name !== "size" || showSize) &&
            (p.name !== "quality" || showQuality) &&
            (p.name !== "transparentBackground" || showTransparent),
    );
    return (
        <div className="space-y-3" data-canvas-no-zoom onPointerDown={(event) => event.stopPropagation()}>
            {groupedSize ? (
                <ImageSizePicker
                    profile={profile}
                    size={String(values.size ?? profile.size.default)}
                    imageResolution={String(values.imageResolution ?? profile.resolution.default)}
                    quality={String(values.quality ?? profile.quality.default)}
                    onChange={(size, nextQuality, resolution) => {
                        onChange("size", size);
                        if (nextQuality) onChange("quality", nextQuality);
                        if (resolution) onChange("imageResolution", resolution);
                    }}
                />
            ) : null}
            {fields.map((rawField) => {
                const field = effectiveImageParameter(rawField, profile);
                if (field.name === "count") {
                    const max = countLimit === undefined ? Number(field.max ?? profile.maxOutputs ?? 15) : Math.min(15, countLimit);
                    const countVal = countLimit === undefined ? Number(values.count ?? config.count ?? 1) : Math.max(1, Math.min(max, Math.floor(Number(config.count ?? 1)) || 1));
                    return (
                        <div className="space-y-2" key="count">
                            <FieldLabel text="生成张数" hint={countLimit === undefined ? field.description : undefined} />
                            <div className="grid grid-cols-4 gap-2">
                                {Array.from({ length: Math.min(3, max) }, (_, i) => i + 1).map((val) => (
                                    <button
                                        key={val}
                                        type="button"
                                        aria-pressed={countVal === val}
                                        className="image-settings-option-pill h-8 rounded-full border text-xs transition-colors"
                                        onMouseDown={(event) => event.stopPropagation()}
                                        onPointerDown={(event) => event.stopPropagation()}
                                        onClick={() => onChange("count", String(val))}
                                    >
                                        {val}
                                    </button>
                                ))}
                                {max >= 4 ? <ImageCountStepper value={countVal} max={max} onChange={(next) => onChange("count", String(next))} /> : null}
                            </div>
                        </div>
                    );
                }

                return (
                    <div className="space-y-2" key={field.name}>
                        <FieldLabel text={field.label} hint={field.description} />
                        <ImageParameterInput
                            field={field}
                            inlineChoices={parameterUsesInlineChoices(field)}
                            value={values[field.name]}
                            onChange={(next) => {
                                if (imageHostControls.has(field.name)) {
                                    onChange(field.name as "size" | "quality" | "imageResolution" | "transparentBackground" | "count", next === undefined ? "" : String(next));
                                    return;
                                }
                                const parameters = parseImageParameters(config.imageParameters);
                                if (next === undefined) delete parameters[field.name];
                                else parameters[field.name] = next;
                                onChange("imageParameters", parameters);
                            }}
                        />
                    </div>
                );
            })}
        </div>
    );
}

function FieldLabel({ text, hint }: { text: string; hint?: string }) {
    return (
        <div className="flex min-w-0 items-center gap-1 text-xs font-medium opacity-70">
            <span>{text}</span>
            {hint ? (
                <Tooltip title={hint} zIndex={1400}>
                    <HelpCircle className="size-3 shrink-0 cursor-help opacity-70" aria-label={hint} />
                </Tooltip>
            ) : null}
        </div>
    );
}

function ImageCountStepper({ value, max, onChange }: { value: number; max: number; onChange: (next: number) => void }) {
    const [draftValue, setDraftValue] = useState(() => (value >= 4 ? String(value) : "4"));
    useEffect(() => {
        if (value >= 4) setDraftValue(String(value));
    }, [value]);
    const commit = (num: number) => onChange(Math.max(1, Math.min(max, num)));
    return (
        <div className="col-span-2 flex h-8 items-center gap-1 rounded-full border px-1" onMouseDown={(event) => event.stopPropagation()} onPointerDown={(event) => event.stopPropagation()}>
            <button type="button" className="px-2" onMouseDown={(event) => event.stopPropagation()} onClick={() => commit((value >= 4 ? value : Number(draftValue) || 4) - 1)}>
                −
            </button>
            <input
                className="min-w-0 flex-1 bg-transparent text-center text-xs outline-none"
                value={draftValue}
                onChange={(event) => setDraftValue(event.target.value)}
                onBlur={() => commit(Number(draftValue) || 4)}
                onKeyDown={(event) => event.key === "Enter" && (event.currentTarget as HTMLInputElement).blur()}
            />
            <button type="button" className="px-2" onMouseDown={(event) => event.stopPropagation()} onClick={() => commit((value >= 4 ? value : Number(draftValue) || 4) + 1)}>
                +
            </button>
        </div>
    );
}