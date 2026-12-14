"use client";

import { Button, Flex, Input, InputNumber, Select, Space, Switch, Typography } from "antd";
import { Check, Plus, Star } from "lucide-react";
import { useMemo, useState } from "react";

import type { AdminImageCapabilityConfig } from "@/lib/admin-image-capability";
import { imageCapabilityFromRecord, mergeImageCapabilityIntoRecord } from "@/lib/admin-image-capability-bridge";
import {
    commonImageParameter,
    imageParameterAccepts,
    resolveImageParameters,
    updateImageParameterSchema,
    updateImageParameterSize,
    type ImageParameter,
    type ImageParameterValue,
} from "@/lib/image-parameters";
import { protocolImageSizePresets } from "@/lib/protocol-image-presets";
import { imageSingleSizeTier, imageSizeConfigWithPresets, imageSizePresets } from "@/lib/image-size-presets";
import type { AdminChannelModelBindableProtocol } from "@/services/api/channel-models";

import { ImageProfileControls } from "@/components/image-profile-controls";

import { AdminImageCapabilityPreview } from "./admin-image-capability-preview";
import { AdminImageProtocolPanel } from "./admin-image-protocol-fields";
import { AdminModelCapabilityPreview } from "./admin-model-capability-preview";
import { AdminImageSizePresetsEditor } from "./admin-image-size-presets-editor";

const commonParamNames = new Set(["size", "imageResolution", "quality", "count"]);

export function emptyAdminImageCapability(): AdminImageCapabilityConfig {
    return {
        references: { promptMaxChars: 32000, maxImages: 16, maxImageBytes: 30 * 1024 * 1024, maskSupported: true },
        size: { parameter: "size", values: [], default: "auto", allowCustom: false },
        resolution: { supported: false, values: [], default: "auto" },
        quality: { supported: true, values: [], default: "auto" },
        transparentBackground: { supported: false, default: false },
        responseFormat: { supported: false },
        outputFormat: { supported: false },
        maxOutputs: 1,
    };
}

export function manifestImageParametersFromProtocol(items?: AdminChannelModelBindableProtocol["imageParameters"]): ImageParameter[] {
    if (!items?.length) return [];
    return items.map((p) => ({
        name: p.name,
        label: p.label?.trim() || p.name,
        type: (p.type === "number" || p.type === "integer" || p.type === "boolean" ? p.type : "string") as ImageParameter["type"],
        values: p.values as ImageParameterValue[] | undefined,
        pricing: p.pricing,
        enabled: p.enabled,
    }));
}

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

function ImageParameterSchemaEditor({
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
        <div className="space-y-3">
            {parameters.map((field) => {
                const declared = definitions.find((p) => p.name === field.name) || field;
                const common = commonImageParameter(field.name);
                const definition = common ? { ...common, required: declared.required } : declared;
                const offersChoices = field.type === "string" || Boolean(definition.values?.length || field.values?.length);
                const suggestions = declared.values?.length ? declared.values : field.name === "imageResolution" ? ["1k", "2k", "4k"] : [];
                return (
                    <section key={field.name} aria-label={field.label} className="min-w-0 space-y-2 border-b border-neutral-200 pb-4 dark:border-white/10">
                        <Flex justify="space-between" align="center" gap={12} wrap="wrap">
                            <div>
                                <Typography.Text strong>{field.label}</Typography.Text>
                                <Typography.Text type="secondary" className="ml-2 text-xs">
                                    {field.name}
                                </Typography.Text>
                                {definition.pricing ? (
                                    <Typography.Text type="secondary" className="ml-2 text-xs">
                                        可计价
                                    </Typography.Text>
                                ) : null}
                            </div>
                            <Switch checked={field.enabled !== false} disabled={disabled || definition.required} onChange={(enabled) => update(field.name, { enabled })} />
                        </Flex>
                        {field.description ? (
                            <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                                {field.description}
                            </Typography.Paragraph>
                        ) : null}
                        {field.enabled !== false ? (
                            <div className="grid min-w-0 gap-3">
                                {offersChoices ? <ImageParameterChoices field={field} definition={definition} suggestions={suggestions} disabled={disabled} update={(patch) => update(field.name, patch)} /> : null}
                                {(field.type === "number" || field.type === "integer") && !definition.values?.length ? (
                                    <div className="grid grid-cols-2 gap-2">
                                        <label className="space-y-1 text-xs">
                                            <span>最小值</span>
                                            <InputNumber className="w-full" disabled={disabled} min={definition.min} max={field.max} value={field.min} onChange={(min) => update(field.name, { min: min ?? definition.min })} />
                                        </label>
                                        <label className="space-y-1 text-xs">
                                            <span>最大值</span>
                                            <InputNumber className="w-full" disabled={disabled} min={field.min} max={definition.max} value={field.max} onChange={(max) => update(field.name, { max: max ?? definition.max })} />
                                        </label>
                                    </div>
                                ) : null}
                                {!field.values?.length ? (
                                    <div className="space-y-1 text-xs">
                                        <span>默认值</span>
                                        <ImageParameterInput field={definition.values?.length ? { ...field, values: definition.values } : field} value={field.default} disabled={disabled} onChange={(value) => update(field.name, { default: value })} />
                                    </div>
                                ) : null}
                            </div>
                        ) : null}
                    </section>
                );
            })}
        </div>
    );
}

function ImageParameterSizeEditor({
    profile,
    definition: declared,
    disabled,
    onChange,
    protocol,
}: {
    profile: AdminImageCapabilityConfig;
    definition: ImageParameter;
    disabled?: boolean;
    onChange: (profile: AdminImageCapabilityConfig) => void;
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
    const updateSize = (size: AdminImageCapabilityConfig["size"]) => {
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
        <section className="min-w-0 space-y-3 border-b border-neutral-200 pb-4 dark:border-white/10">
            <Flex justify="space-between" align="center" gap={12} wrap="wrap">
                <Typography.Text strong>尺寸参数</Typography.Text>
                <Switch disabled={disabled || definition.required} checked={field.enabled !== false} onChange={(enabled) => updateField({ enabled })} />
            </Flex>
            {!grouped && pixelSize && singleTier === undefined && (profile.size.presets?.length ?? 0) > 0 ? (
                <Typography.Text type="danger">已有多组尺寸，请先开启分辨率并设置默认档位，再关闭分辨率。</Typography.Text>
            ) : null}
            {field.enabled !== false ? (
                grouped && !tiers.length ? (
                    <Typography.Text type="secondary">请先在上方启用分辨率并选择支持的档位，再配置各档位的比例和尺寸。</Typography.Text>
                ) : grouped || pixelSize ? (
                    <AdminImageSizePresetsEditor
                        profile={editorProfile}
                        tiers={tiers}
                        grouped={grouped}
                        ratios={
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
                        disabled={disabled}
                        onClearDefault={!definition.required ? () => updateField({ default: undefined }) : undefined}
                        onChange={updateSize}
                    />
                ) : (
                    <>
                        <div className="image-size-ratios" role="group" aria-label="支持的宽高比">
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
                    </>
                )
            ) : null}
        </section>
    );
}

export function AdminImageParametersPanel({
    config,
    protocol,
    modelKey,
    protocolImageParameters,
    disabled,
    onPatchRoot,
}: {
    config: Record<string, unknown>;
    protocol: string;
    modelKey?: string;
    protocolImageParameters?: ImageParameter[];
    disabled?: boolean;
    onPatchRoot: (next: Record<string, unknown>) => void;
}) {
    const definitions = useMemo(() => {
        if (protocolImageParameters?.length) return protocolImageParameters;
        const stored = imageCapabilityFromRecord(config);
        return (stored?.parameters ?? []) as ImageParameter[];
    }, [protocolImageParameters, config]);

    const profile = useMemo(() => {
        if (!definitions.length) return null;
        const stored = imageCapabilityFromRecord(config) ?? emptyAdminImageCapability();
        return resolveImageParameters(stored, definitions, modelKey || "", protocol);
    }, [config, definitions, modelKey, protocol]);

    const protocolProfile = useMemo(() => imageCapabilityFromRecord(config) ?? emptyAdminImageCapability(), [config]);

    if (!definitions.length) {
        return (
            <div className="grid min-w-0 items-start gap-5 lg:grid-cols-[minmax(0,3fr)_minmax(240px,2fr)]">
                <AdminImageProtocolPanel config={config} protocol={protocol} disabled={disabled} onPatchRoot={onPatchRoot} />
                <AdminModelCapabilityPreview capability="image" model={modelKey || ""} detail={protocol ? `协议 · ${protocol}` : undefined}>
                    {(theme) => (
                        <ImageProfileControls
                            profile={protocolProfile}
                            protocol={protocol}
                            config={{}}
                            sourceConfig={{ model: modelKey || "", imageModel: modelKey || "" } as import("@/stores/use-config-store").AiConfig}
                            theme={theme}
                            showTitle={false}
                            className="min-w-0 space-y-3"
                            onConfigChange={() => {}}
                            bypassPriceGuard
                        />
                    )}
                </AdminModelCapabilityPreview>
            </div>
        );
    }
    if (!profile?.parameters?.length) {
        return <Typography.Text type="secondary">无法解析图片参数，请尝试从协议同步或套用默认模板。</Typography.Text>;
    }

    const defsForSchema = protocolImageParameters?.length ? protocolImageParameters : profile.parameters;
    const size = profile.parameters.find((p) => p.name === "size");
    const specs = profile.parameters.filter((field) => field.name === "imageResolution" || field.name === "quality");
    const outputs = profile.parameters.filter((field) => field !== size && !specs.includes(field));

    const applyImage = (image: AdminImageCapabilityConfig) => {
        onPatchRoot(mergeImageCapabilityIntoRecord(config, image));
    };

    const changeParameters = (changed: ImageParameter[]) => {
        const parameters = profile.parameters!.map((field) => changed.find((next) => next.name === field.name) || field);
        applyImage(updateImageParameterSchema(profile, parameters, defsForSchema, protocol));
    };

    const enableCommon = () => {
        const parameters = profile.parameters!.map((param) => (commonParamNames.has(param.name) || param.required ? { ...param, enabled: true } : param));
        applyImage(updateImageParameterSchema(profile, parameters, defsForSchema, protocol));
    };

    const editor = (
        <Flex vertical gap={12} className="min-w-0">
            <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
                <Typography.Text type="secondary">与影策一致：点选支持值，星标设为默认；关闭启用则请求与创作端均不携带该项。</Typography.Text>
                <Button size="small" type="link" onClick={enableCommon}>
                    一键启用画幅 / 分辨率 / 画质 / 数量
                </Button>
            </Flex>
            {specs.length > 0 || size ? (
                <section className="space-y-3">
                    <Typography.Text strong>画面规格</Typography.Text>
                    <ImageParameterSchemaEditor definitions={defsForSchema} parameters={specs} disabled={disabled} onChange={changeParameters} />
                    {size ? (
                        <ImageParameterSizeEditor
                            profile={profile}
                            protocol={protocol}
                            definition={defsForSchema.find((field) => field.name === "size") || size}
                            disabled={disabled}
                            onChange={applyImage}
                        />
                    ) : null}
                </section>
            ) : null}
            {outputs.length > 0 ? (
                <section className="space-y-3">
                    <Typography.Text strong>输出与扩展</Typography.Text>
                    <ImageParameterSchemaEditor definitions={defsForSchema} parameters={outputs} disabled={disabled} onChange={changeParameters} />
                </section>
            ) : null}
        </Flex>
    );

    return (
        <div className="grid min-w-0 items-start gap-5 lg:grid-cols-[minmax(0,3fr)_minmax(240px,2fr)]">
            {editor}
            <AdminModelCapabilityPreview capability="image" model={modelKey || ""} detail={protocol ? `协议 · ${protocol}` : undefined}>
                {(theme) => <AdminImageCapabilityPreview profile={profile} theme={theme} />}
            </AdminModelCapabilityPreview>
        </div>
    );
}