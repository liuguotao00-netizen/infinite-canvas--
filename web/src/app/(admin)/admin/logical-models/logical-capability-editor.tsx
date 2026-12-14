"use client";

import { Alert, Button, Flex, InputNumber, Select, Switch, Typography } from "antd";
import type { ReactNode } from "react";

import { ImageParameterInput } from "@/components/image-parameter-fields";
import { imageParametersForSpec, type ImageParameter } from "@/lib/image-parameters";
import { emptyAdminImageCapability } from "@/app/(admin)/admin/models/admin-image-parameter-fields";
import { ImageSizePresetsEditor } from "@/components/image-size-presets-editor";
import { emptyCapabilitySpec, mergeCapabilitySpecs } from "@/lib/logical-model-capability-merge";
import type { CapabilitySpec, OptionConstraint } from "@/services/api/logical-models";

export type Scalar = string | number | boolean;

type CapabilityKind = "text" | "image" | "video" | "audio";

const inputDefinitions: Record<CapabilityKind, Array<{ name: string; label: string; unit: string }>> = {
    text: [
        { name: "image", label: "参考图片", unit: "张" },
        { name: "video", label: "参考视频", unit: "个" },
    ],
    image: [
        { name: "image", label: "参考图片", unit: "张" },
        { name: "mask", label: "蒙版", unit: "张" },
    ],
    video: [
        { name: "image", label: "参考图片", unit: "张" },
        { name: "video", label: "参考视频", unit: "个" },
        { name: "audio", label: "参考音频", unit: "个" },
    ],
    audio: [],
};

const optionDefinitions: Record<CapabilityKind, Array<{ name: string; label: string; unit?: string }>> = {
    text: [],
    image: [
        { name: "size", label: "画面尺寸或比例" },
        { name: "quality", label: "生成质量" },
        { name: "transparentBackground", label: "透明背景" },
        { name: "count", label: "输出数量", unit: "张" },
        { name: "imageResolution", label: "图片分辨率" },
    ],
    video: [
        { name: "size", label: "画面比例" },
        { name: "videoSeconds", label: "视频时长", unit: "秒" },
        { name: "vquality", label: "输出分辨率" },
        { name: "videoGenerateAudio", label: "同步生成音频" },
        { name: "videoWatermark", label: "输出水印" },
        { name: "fpsBand", label: "帧率档" },
    ],
    audio: [
        { name: "audioVoice", label: "音色" },
        { name: "audioFormat", label: "音频格式" },
        { name: "audioSpeed", label: "语速", unit: "倍" },
        { name: "audioInstructions", label: "朗读指令" },
    ],
};

function asKind(capability: string): CapabilityKind {
    return capability === "text" || capability === "video" || capability === "audio" ? capability : "image";
}

function definitionsFor(capability: CapabilityKind, specs: CapabilitySpec[] = []) {
    if (capability !== "image" || !specs.some((spec) => spec.imageParameters)) return optionDefinitions[capability];
    return [...new Map(specs.flatMap((spec) => spec.imageParameters || []).map((field) => [String((field as ImageParameter).name), { name: String((field as ImageParameter).name), label: String((field as ImageParameter).label || (field as ImageParameter).name) }])).values()];
}

function normalizeScalar(value: unknown) {
    if (typeof value === "string" && value.startsWith("string:")) return value.slice("string:".length);
    return value;
}

function scalarKey(value: unknown) {
    const normalized = normalizeScalar(value);
    return `${typeof normalized}:${String(normalized)}`;
}

function scalarLabel(value: unknown) {
    const normalized = normalizeScalar(value);
    if (normalized === true) return "支持";
    if (normalized === false) return "不启用";
    if (normalized === "*") return "自定义";
    return String(normalized);
}

function isWildcardConstraint(constraint: OptionConstraint) {
    return Boolean(constraint.values?.some((value) => normalizeScalar(value) === "*"));
}

export function operationLabel(value: string) {
    return (
        {
            text_to_video: "文生视频",
            image_to_video: "图生视频",
            reference_to_video: "全模态参考",
            extend: "视频续写",
            inpaint: "局部修改",
            enhance: "画质增强",
            depth: "深度估计",
            replace_element: "元素替换",
            camera_motion: "运镜调整",
            style_transfer: "风格迁移",
            audio_to_video: "音频生视频",
        }[value] || value
    );
}

function constraintIncludes(constraint: OptionConstraint, value: unknown) {
    if (isWildcardConstraint(constraint)) return true;
    if (constraint.values) return constraint.values.some((item) => scalarKey(item) === scalarKey(value));
    if (typeof value !== "number") return false;
    if ((constraint.min !== undefined && value < constraint.min - 1e-9) || (constraint.max !== undefined && value > constraint.max + 1e-9)) return false;
    return true;
}

export function sanitizeDefaults(spec: CapabilitySpec, defaults: Record<string, unknown> | undefined) {
    const result: Record<string, Scalar> = {};
    for (const [name, rawValue] of Object.entries(defaults || {})) {
        const constraint = spec.options?.[name];
        if (!constraint || !constraintIncludes(constraint, rawValue)) continue;
        if (scalarKey(rawValue) === "*") {
            const concrete = constraint.values?.find((item) => scalarKey(item) !== "*");
            if (concrete !== undefined) result[name] = normalizeScalar(concrete) as Scalar;
            continue;
        }
        result[name] = normalizeScalar(rawValue) as Scalar;
    }
    return result;
}

export function CapabilityScopeEditor({
    capability,
    sourceSpecs,
    value,
    onChange,
}: {
    capability: string;
    sourceSpecs: CapabilitySpec[];
    value?: CapabilitySpec;
    onChange?: (value: CapabilitySpec) => void;
}) {
    const kind = asKind(capability);
    const source = mergeCapabilitySpecs(kind, sourceSpecs);
    const current = value?.capability === kind ? value : emptyCapabilitySpec(kind);
    const hasSource = sourceSpecs.some((item) => item.capability === kind);
    const sourceInputs = inputDefinitions[kind].filter((item) => source.inputs?.[item.name]);
    const sourceOptions = definitionsFor(kind, [source]).filter((item) => source.options?.[item.name]);
    const update = (patch: Partial<CapabilitySpec>) => onChange?.({ ...current, ...patch, version: 1, capability: kind });

    if (!hasSource) {
        return <Typography.Text type="secondary">没有可用的渠道模型能力来源。请先添加供应线路。</Typography.Text>;
    }

    return (
        <Flex vertical gap={16}>
            <Flex justify="flex-end">
                <Button size="small" type="link" onClick={() => onChange?.(source)}>
                    恢复全部可用范围
                </Button>
            </Flex>
            {source.operations?.length ? (
                <CapabilityBlock title="生成方式">
                    <Select
                        className="w-full"
                        mode="multiple"
                        value={current.operations || []}
                        options={source.operations.map((operation) => ({ value: operation, label: operationLabel(operation) }))}
                        placeholder="选择创作端可用的生成方式"
                        onChange={(operations) => update({ operations })}
                    />
                </CapabilityBlock>
            ) : null}
            {sourceInputs.length ? (
                <CapabilityBlock title="参考素材">
                    {sourceInputs.map((definition) => {
                        const limit = source.inputs![definition.name];
                        const selected = current.inputs?.[definition.name];
                        return (
                            <Flex key={definition.name} gap={8} wrap="wrap" align="center" className="py-2">
                                <div className="min-w-[140px] flex-1">
                                    <div className="text-sm font-medium">{definition.label}</div>
                                    <Typography.Text type="secondary" className="text-xs">
                                        线路支持 {limit.min}-{limit.max} {definition.unit}
                                    </Typography.Text>
                                </div>
                                <Switch
                                    checked={Boolean(selected)}
                                    onChange={(enabled) => {
                                        const inputs = { ...(current.inputs || {}) };
                                        if (enabled) inputs[definition.name] = limit;
                                        else delete inputs[definition.name];
                                        update({ inputs });
                                    }}
                                />
                                <InputNumber disabled={!selected} min={limit.min} max={selected?.max ?? limit.max} value={selected?.min} addonBefore="最少" onChange={(next) => update({ inputs: { ...(current.inputs || {}), [definition.name]: { min: Number(next ?? limit.min), max: selected?.max ?? limit.max } } })} />
                                <InputNumber disabled={!selected} min={selected?.min ?? limit.min} max={limit.max} value={selected?.max} addonBefore="最多" onChange={(next) => update({ inputs: { ...(current.inputs || {}), [definition.name]: { min: selected?.min ?? limit.min, max: Number(next ?? limit.max) } } })} />
                            </Flex>
                        );
                    })}
                </CapabilityBlock>
            ) : null}
            {kind === "image" ? (
                <CapabilityBlock title="图片尺寸预设">
                    <ImageSizePresetsEditor
                        profile={{
                            ...emptyAdminImageCapability(),
                            size: {
                                parameter: (current.imageSize?.parameter as "size" | "aspect_ratio") || "size",
                                values: (current.options?.size?.values || []).map(String),
                                default: String((current.options?.size?.values || [])[0] || "auto"),
                                allowCustom: Boolean(current.imageSize?.allowCustom),
                                presets: (current.imageSize?.presets || []).map((preset) => ({
                                    tier: String(preset.tier || "1k"),
                                    ratio: String(preset.ratio || "1:1"),
                                    size: String(preset.size || ""),
                                    width: Number(preset.width) || 0,
                                    height: Number(preset.height) || 0,
                                })),
                                defaultTier: current.imageSize?.defaultTier,
                            },
                            resolution: { supported: true, values: ["1k", "2k", "4k"], default: current.imageSize?.defaultTier || "1k" },
                        }}
                        onChange={(size) =>
                            update({
                                imageSize: {
                                    parameter: size.parameter,
                                    allowCustom: size.allowCustom,
                                    defaultTier: size.defaultTier,
                                    presets: size.presets,
                                },
                                options: {
                                    ...(current.options || {}),
                                    size: { values: size.values },
                                },
                            })
                        }
                    />
                </CapabilityBlock>
            ) : null}
            {sourceOptions.length ? (
                <CapabilityBlock title="生成参数">
                    {sourceOptions.map((definition) => (
                        <OptionRuleEditor
                            key={definition.name}
                            definition={definition}
                            source={source.options![definition.name]}
                            value={current.options?.[definition.name]}
                            onChange={(constraint) => {
                                const options = { ...(current.options || {}) };
                                if (constraint) options[definition.name] = constraint;
                                else delete options[definition.name];
                                update({ options });
                            }}
                        />
                    ))}
                </CapabilityBlock>
            ) : null}
            {!sourceInputs.length && !sourceOptions.length && !source.operations?.length ? <Alert type="info" showIcon message="该类型暂无额外能力参数" description="线路仍可按优先级和权重参与路由。" /> : null}
        </Flex>
    );
}

export function DefaultOptionsEditor({ spec, value, onChange }: { spec?: CapabilitySpec; value?: Record<string, unknown>; onChange?: (value: Record<string, Scalar>) => void }) {
    const kind = asKind(spec?.capability || "text");
    const options = definitionsFor(kind, spec ? [spec] : []).filter((item) => spec?.options?.[item.name]);
    if (!options.length) return <Typography.Text type="secondary">当前能力没有需要设置的默认参数。</Typography.Text>;
    return (
        <Flex vertical gap={8}>
            {options.map((definition) => {
                const constraint = spec!.options![definition.name];
                const selected = value?.[definition.name] as Scalar | undefined;
                return (
                    <Flex key={definition.name} gap={8} wrap="wrap" align="center">
                        <div className="min-w-[140px] flex-1">
                            <div className="text-sm font-medium">{definition.label}</div>
                            <Typography.Text type="secondary" className="text-xs">
                                留空时由创作端或线路默认值决定
                            </Typography.Text>
                        </div>
                        <div className="min-w-[200px] flex-[2]">
                            <ConstraintValueInput
                                field={spec?.imageParameters?.find((item) => (item as ImageParameter).name === definition.name) as ImageParameter | undefined}
                                constraint={constraint}
                                value={selected}
                                allowClear
                                onChange={(next) => {
                                    const defaults = { ...(value || {}) } as Record<string, Scalar>;
                                    if (next === undefined) delete defaults[definition.name];
                                    else defaults[definition.name] = next;
                                    onChange?.(defaults);
                                }}
                            />
                        </div>
                    </Flex>
                );
            })}
        </Flex>
    );
}

function CapabilityBlock({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="space-y-2">
            <Typography.Text type="secondary" className="text-xs font-semibold">
                {title}
            </Typography.Text>
            {children}
        </section>
    );
}

function OptionRuleEditor({ definition, source, value, onChange }: { definition: { name: string; label: string; unit?: string }; source: OptionConstraint; value?: OptionConstraint; onChange: (value?: OptionConstraint) => void }) {
    return (
        <Flex gap={8} wrap="wrap" align="center" className="py-2">
            <div className="min-w-[140px] flex-1">
                <div className="text-sm font-medium">{definition.label}</div>
                <Typography.Text type="secondary" className="text-xs">
                    {source.values ? `线路支持 ${source.values.map(scalarLabel).join("、")}` : `线路支持 ${source.min}-${source.max}${definition.unit || ""}`}
                </Typography.Text>
            </div>
            <Switch checked={Boolean(value)} onChange={(enabled) => onChange(enabled ? source : undefined)} />
            <div className="min-w-[220px] flex-[2]">
                {source.values ? (
                    <Select
                        className="w-full"
                        mode="multiple"
                        disabled={!value}
                        value={(value?.values || []).map(scalarKey)}
                        options={source.values.map((item) => ({ value: scalarKey(item), label: scalarLabel(item) }))}
                        onChange={(keys) => onChange({ values: keys.map((key) => normalizeScalar(source.values!.find((item) => scalarKey(item) === key)) as Scalar) })}
                    />
                ) : (
                    <Flex gap={8}>
                        <InputNumber disabled={!value} min={source.min} max={value?.max ?? source.max} value={value?.min} addonBefore="最小" onChange={(next) => onChange({ ...value, min: Number(next ?? source.min), max: value?.max ?? source.max, step: value?.step ?? source.step })} />
                        <InputNumber disabled={!value} min={value?.min ?? source.min} max={source.max} value={value?.max} addonBefore="最大" onChange={(next) => onChange({ ...value, min: value?.min ?? source.min, max: Number(next ?? source.max), step: value?.step ?? source.step })} />
                    </Flex>
                )}
            </div>
        </Flex>
    );
}

function ConstraintValueInput({ constraint, field, value, allowClear, onChange }: { constraint: OptionConstraint; field?: ImageParameter; value?: Scalar; allowClear?: boolean; onChange: (value?: Scalar) => void }) {
    if (field) return <ImageParameterInput field={field} value={value} onChange={onChange} />;
    if (constraint.values) {
        return (
            <Select
                className="w-full"
                allowClear={allowClear}
                value={value === undefined ? undefined : scalarKey(value)}
                options={constraint.values.map((item) => ({ value: scalarKey(item), label: scalarLabel(item) }))}
                onChange={(key) => onChange(key === undefined ? undefined : (normalizeScalar(constraint.values!.find((item) => scalarKey(item) === key)) as Scalar))}
            />
        );
    }
    return <InputNumber className="w-full" min={constraint.min} max={constraint.max} step={constraint.step} value={typeof value === "number" ? value : undefined} onChange={(next) => onChange(next ?? undefined)} />;
}

export function withImageParameters(spec: CapabilitySpec): CapabilitySpec {
    if (spec.capability !== "image" || !spec.imageParameters?.length) return spec;
    return { ...spec, imageParameters: imageParametersForSpec(spec) };
}
