import { Button, Input, InputNumber, Select, Space, Switch, Tooltip, Typography } from "antd";
import { Check, Plus, Star } from "lucide-react";
import { useState } from "react";

import type { ImageCapabilityConfig, ImageParameter, ImageParameterValue } from "@/shared/types/image-capability";

import { commonImageParameter, imageParameterAccepts, updateImageParameterSchema, updateImageParameterSize } from "@/shared/lib/image-parameters";
import { imageSingleSizeTier, imageSizeConfigWithPresets, imageSizePresets, protocolImageSizePresets } from "@/shared/lib/image-size-presets";









import { ImageSizeMatrixEditor } from "./image-size-matrix-editor";


/** 图片参数编辑子控件：输入/枚举/结构/尺寸四类编辑器独立，主面板只做配置编排。 */
function ImageParameterInput({
    field,
    value,
    disabled,
    onChange,
}: {
    field: ImageParameter;
    value?: ImageParameterValue;
    disabled?: boolean;
    onChange: (value: ImageParameterValue | undefined) => void;
}) {
    if (field.values?.length) {
        return (
            <Select
                className="w-full"
                allowClear={!field.required}
                disabled={disabled}
                placeholder="跟随模型默认"
                options={field.values.map((v) => ({
                    value: String(v),
                    label: typeof v === "boolean" ? (v ? "开启" : "关闭") : field.name === "imageResolution" ? String(v).toUpperCase() : String(v),
                }))}
                value={value === undefined ? undefined : String(value)}
                onChange={(next) => onChange(field.values!.find((v) => String(v) === next))}
            />
        );
    }
    if (field.type === "boolean") return <Switch disabled={disabled} checked={value === true} onChange={onChange} />;
    if (field.type === "integer" || field.type === "number") {
        return (
            <InputNumber
                className="w-full"
                disabled={disabled}
                min={field.min}
                max={field.max}
                step={field.step ?? (field.type === "integer" ? 1 : undefined)}
                value={typeof value === "number" ? value : null}
                placeholder="跟随模型默认"
                onChange={(next) => onChange(next ?? undefined)}
            />
        );
    }
    return (
        <Input
            disabled={disabled}
            maxLength={field.maxLength}
            value={typeof value === "string" ? value : ""}
            placeholder="跟随模型默认"
            onChange={(event) => onChange(event.target.value || undefined)}
        />
    );
}

function ImageParameterChoices({
    field,
    definition,
    suggestions,
    disabled,
    update,
}: {
    field: ImageParameter;
    definition: ImageParameter;
    suggestions: ImageParameterValue[];
    disabled?: boolean;
    update: (patch: Partial<ImageParameter>) => void;
}) {
    const [draft, setDraft] = useState("");
    const values = field.values ?? [];
    const choices = [...new Set([...suggestions, ...values])];
    const resolution = field.name === "imageResolution";
    const custom = field.type === "string" && !definition.values?.length;
    const entries = draft
        .split(/[,，]/)
        .map((item) => item.trim())
        .filter(Boolean);
    const additions = [...new Set(entries.map((item) => (resolution && /^\d+(?:\.\d+)?k$/i.test(item) ? item.toLowerCase() : item)))].filter((item) => !values.includes(item));
    const canAdd = additions.length > 0 && additions.every((value) => imageParameterAccepts(definition, value));
    const changeValues = (next: ImageParameterValue[]) => {
        const keepDefault = field.default !== undefined && (next.includes(field.default) || (!next.length && custom && !resolution && !field.required));
        update({ values: next, default: keepDefault ? field.default : next[0] });
    };
    const add = () => {
        if (!canAdd) return;
        changeValues([...values, ...additions]);
        setDraft("");
    };
    return (
        <div className="min-w-0 space-y-2">
            <div role="group" aria-label={resolution ? "分辨率快捷选择" : `${field.label}支持值`} className="flex flex-wrap gap-1.5">
                {choices.map((value) => {
                    const selected = values.includes(value);
                    const isDefault = field.default === value;
                    const label =
                        value === "auto"
                            ? "自动"
                            : resolution && /^\d+(?:\.\d+)?k$/i.test(String(value))
                              ? String(value).toUpperCase()
                              : typeof value === "boolean"
                                ? value
                                    ? "开启"
                                    : "关闭"
                                : String(value);
                    return (
                        <span key={`${typeof value}:${value}`} className={`inline-flex max-w-full items-center rounded-md border ${selected ? "border-neutral-400 bg-neutral-100 dark:border-white/25 dark:bg-white/10" : "border-neutral-200 dark:border-white/10"}`}>
                            <button
                                type="button"
                                disabled={disabled}
                                aria-pressed={selected}
                                className="flex min-h-8 min-w-0 items-center gap-1 px-2 text-sm"
                                onClick={() => changeValues(selected ? values.filter((item) => item !== value) : [...values, value])}
                            >
                                {selected ? <Check size={13} /> : <Plus size={13} />}
                                <span className="break-all">{label}</span>
                            </button>
                            {selected ? (
                                <button type="button" disabled={disabled} aria-pressed={isDefault} title={`设 ${label} 为默认`} className="shrink-0 p-1.5" onClick={() => update({ default: value })}>
                                    <Star size={13} className={isDefault ? "fill-current text-amber-500" : "opacity-50"} />
                                </button>
                            ) : null}
                        </span>
                    );
                })}
            </div>
            <div className="flex flex-wrap items-center gap-2">
                {custom ? (
                    <>
                        <Input
                            size="small"
                            className="max-w-36"
                            placeholder="自定义值，回车添加"
                            value={draft}
                            disabled={disabled}
                            onChange={(event) => setDraft(event.target.value)}
                            onPressEnter={(event) => {
                                event.preventDefault();
                                if (!event.nativeEvent.isComposing) add();
                            }}
                        />
                        <Button type="text" size="small" icon={<Plus size={15} />} disabled={disabled || !canAdd} onClick={add} />
                    </>
                ) : null}
                {!field.required && values.length > 0 ? (
                    <Button type="link" size="small" disabled={disabled} onClick={() => update({ default: undefined })}>
                        跟随模型默认
                    </Button>
                ) : null}
            </div>
        </div>
    );
}

export function ImageParameterSchemaEditor({
    definitions,
    parameters,
    disabled,
    onChange,
}: {
    definitions: ImageParameter[];
    parameters: ImageParameter[];
    disabled?: boolean;
    onChange: (parameters: ImageParameter[]) => void;
}) {
    const update = (name: string, patch: Partial<ImageParameter>) => onChange(parameters.map((p) => (p.name === name ? { ...p, ...patch } : p)));
    if (!parameters.length) return null;
    return (
        <div className="amd-rows has-top-border">
            {parameters.map((field) => {
                const declared = definitions.find((p) => p.name === field.name) || field;
                const common = commonImageParameter(field.name);
                const definition = common ? { ...common, required: declared.required } : declared;
                const offersChoices = field.type === "string" || Boolean(definition.values?.length || field.values?.length);
                const suggestions = declared.values?.length ? declared.values : field.name === "imageResolution" ? ["1k", "2k", "4k"] : [];
                const tipParts = [field.name, definition.pricing ? "可参与计价" : "", field.description || ""].filter(Boolean);
                const isNumericRange = (field.type === "number" || field.type === "integer") && !definition.values?.length;
                return (
                    <div key={field.name} aria-label={field.label} className="amd-row">
                        <span className="amd-row-k">
                            <span>{field.label}</span>
                            {tipParts.length ? (
                                <Tooltip title={tipParts.join(" · ")}>
                                    <span className="amd-tip-icon">?</span>
                                </Tooltip>
                            ) : null}
                        </span>
                        <div className="amd-row-v">
                            <Switch
                                size="small"
                                checked={field.enabled !== false}
                                disabled={disabled || definition.required}
                                onChange={(enabled) => update(field.name, { enabled })}
                            />
                            {field.enabled !== false ? (
                                <>
                                    {offersChoices ? (
                                        <ImageParameterChoices
                                            field={field}
                                            definition={definition}
                                            suggestions={suggestions}
                                            disabled={disabled}
                                            update={(patch) => update(field.name, patch)}
                                        />
                                    ) : null}
                                    {isNumericRange ? (
                                        <>
                                            <span className="amd-inline-kv">
                                                最小
                                                <InputNumber
                                                    size="small"
                                                    style={{ width: 78 }}
                                                    disabled={disabled}
                                                    min={definition.min}
                                                    max={field.max}
                                                    value={field.min}
                                                    onChange={(min) => update(field.name, { min: min ?? definition.min })}
                                                />
                                            </span>
                                            <span className="amd-sep-dot">·</span>
                                            <span className="amd-inline-kv">
                                                最大
                                                <InputNumber
                                                    size="small"
                                                    style={{ width: 78 }}
                                                    disabled={disabled}
                                                    min={field.min}
                                                    max={definition.max}
                                                    value={field.max}
                                                    onChange={(max) => update(field.name, { max: max ?? definition.max })}
                                                />
                                            </span>
                                            <span className="amd-sep-dot">·</span>
                                        </>
                                    ) : null}
                                    {!field.values?.length ? (
                                        <span className="amd-inline-kv">
                                            默认
                                            <span style={{ minWidth: field.type === "boolean" ? "auto" : 112 }}>
                                                <ImageParameterInput
                                                    field={definition.values?.length ? { ...field, values: definition.values } : field}
                                                    value={field.default}
                                                    disabled={disabled}
                                                    onChange={(value) => update(field.name, { default: value })}
                                                />
                                            </span>
                                        </span>
                                    ) : null}
                                </>
                            ) : (
                                <span className="text-xs opacity-50">不发送</span>
                            )}
                        </div>
                    </div>
                );
            })}
        </div>
    );
}

export function ImageParameterSizeEditor({
    profile,
    definition: declared,
    disabled,
    toolsHost,
    onChange,
    onChangeTiers,
    protocol,
}: {
    profile: ImageCapabilityConfig;
    definition: ImageParameter;
    disabled?: boolean;
    toolsHost?: HTMLElement | null;
    onChange: (profile: ImageCapabilityConfig) => void;
    onChangeTiers?: (nextTiers: string[], nextDefaultTier: string) => void;
    protocol?: string;
}) {
    const definition = { ...commonImageParameter("size")!, encoding: declared.encoding, required: declared.required };
    const [draft, setDraft] = useState("");
    const [error, setError] = useState("");
    const field = profile.parameters!.find((p) => p.name === "size")!;
    const pixelSize = field.encoding === "pixels";
    const grouped = profile.resolution.supported;
    const singleTier = imageSingleSizeTier(profile);
    const tiers = grouped ? profile.resolution.values.filter((tier) => tier !== "auto") : [singleTier ?? ""];
    const updateField = (patch: Partial<ImageParameter>) =>
        onChange(
            updateImageParameterSchema(
                profile,
                profile.parameters!.map((p) => (p.name === "size" ? { ...p, ...patch } : p)),
                [definition],
                protocol,
            ),
        );
    const updateSize = (size: ImageCapabilityConfig["size"]) => {
        if (!grouped) {
            const retained = (profile.size.presets || []).filter((p) => p.tier !== (singleTier ?? ""));
            const merged = imageSizeConfigWithPresets(profile, [...retained, ...(size.presets || [])]);
            onChange(updateImageParameterSize(profile, { ...merged, default: size.default, defaultTier: singleTier }));
        } else onChange(updateImageParameterSize(profile, size));
    };
    const ratios = [...new Set([...(declared.values || []), ...profile.size.values].map(String))];
    const toggle = (ratio: string) => {
        const values = profile.size.values.includes(ratio) ? profile.size.values.filter((v) => v !== ratio) : [...profile.size.values, ratio];
        updateField({ values, default: values.includes(String(profile.size.default)) ? profile.size.default : values[0] });
    };
    const addRatio = () => {
        const value = draft.trim().replace(/\s/g, "").replace("：", ":");
        const parts = value.split(":").map(Number);
        if (parts.length !== 2 || parts.some((v) => !Number.isFinite(v) || v <= 0)) {
            setError("请输入正数比例，例如 17:11");
            return;
        }
        if (!profile.size.values.includes(value)) toggle(value);
        setDraft("");
        setError("");
    };
    const activePresets = imageSizePresets(profile);
    const editorProfile = !grouped && pixelSize && activePresets.length ? { ...profile, size: imageSizeConfigWithPresets(profile, activePresets) } : profile;
    return (
        <section className="min-w-0">
            {!grouped && pixelSize && singleTier === undefined && (profile.size.presets?.length ?? 0) > 0 ? (
                <div className="px-5 py-2">
                    <Typography.Text type="danger">已有多组尺寸，请先开启分辨率并设置默认档位，再关闭分辨率。</Typography.Text>
                </div>
            ) : null}
            {field.enabled !== false ? (
                grouped && !tiers.length ? (
                    <div className="px-5 py-3">
                        <Typography.Text type="secondary">请先在上方启用分辨率并选择支持的档位，再配置各档位的比例和尺寸。</Typography.Text>
                    </div>
                ) : grouped || pixelSize ? (
                    <ImageSizeMatrixEditor
                        profile={editorProfile}
                        disabled={disabled}
                        toolsHost={toolsHost}
                        allowedRatios={
                            definition.values?.length
                                ? [
                                      ...new Set([
                                          ...definition.values.filter((v) => String(v).includes(":")).map(String),
                                          ...protocolImageSizePresets(protocol)
                                              .filter((p) => imageParameterAccepts(definition, p.size))
                                              .map((p) => p.ratio),
                                      ]),
                                  ]
                                : undefined
                        }
                        defaultPresets={protocolImageSizePresets(protocol)}
                        allowCustomRatio={!definition.values?.length}
                        onClearDefault={!definition.required ? () => updateField({ default: undefined }) : undefined}
                        onChangeTiers={grouped ? onChangeTiers : undefined}
                        onChangeSize={updateSize}
                    />
                ) : (
                    <div className="space-y-3 px-5 py-4">
                        <div className="image-size-ratios flex flex-wrap gap-1.5" role="group" aria-label="支持的宽高比">
                            {ratios.map((ratio) => (
                                <Button key={ratio} size="small" type={profile.size.values.includes(ratio) ? "primary" : "default"} disabled={disabled} onClick={() => toggle(ratio)}>
                                    {ratio}
                                </Button>
                            ))}
                        </div>
                        {!definition.values?.length ? (
                            <Space.Compact className="max-w-md">
                                <Input placeholder="其他比例，如 17:11" value={draft} disabled={disabled} onChange={(e) => setDraft(e.target.value)} onPressEnter={addRatio} />
                                <Button disabled={disabled || !draft.trim()} onClick={addRatio}>
                                    添加
                                </Button>
                            </Space.Compact>
                        ) : null}
                        {error ? <Typography.Text type="danger">{error}</Typography.Text> : null}
                        <div className="image-size-defaults">
                            <Typography.Text strong className="text-xs">
                                默认输出
                            </Typography.Text>
                            <div className="image-size-default-options mt-2 flex flex-wrap gap-1.5">
                                {!definition.required ? (
                                    <Button size="small" disabled={disabled} type={field.default === undefined ? "primary" : "default"} onClick={() => updateField({ default: undefined })}>
                                        跟随模型默认
                                    </Button>
                                ) : null}
                                {profile.size.values.map((value) => (
                                    <Button key={value} size="small" disabled={disabled} type={value === field.default ? "primary" : "default"} onClick={() => updateField({ default: value })}>
                                        {value}
                                    </Button>
                                ))}
                            </div>
                        </div>
                    </div>
                )
            ) : (
                <div className="amd-rows">
                    <div className="amd-row">
                        <span className="amd-row-k">尺寸参数</span>
                        <div className="amd-row-v">
                            <Switch size="small" disabled={disabled || definition.required} checked={false} onChange={(enabled) => updateField({ enabled })} />
                            <span className="text-xs opacity-50">不发送</span>
                        </div>
                    </div>
                </div>
            )}
        </section>
    );
}
