"use client";

import { App, Button, Checkbox, Divider, Flex, Form, Input, InputNumber, Segmented, Select, Space, Switch, Typography } from "antd";
import { Star } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { isWorkflowProviderProtocol } from "@/lib/model-channel";
import { BooleanField, Field, NumberField, ParameterField, ReferenceCard, SectionHeading } from "./capability-field-chrome";
import { JsonTextModalButton } from "./json-text-modal";
import { AdminImageParametersPanel, emptyAdminImageCapability } from "./admin-image-parameter-fields";
import { mergeImageCapabilityIntoRecord, imageCapabilityFromRecord } from "@/lib/admin-image-capability-bridge";
import { imageSizeConfigWithPresets, imageSizePresets } from "@/lib/image-size-presets";
import { resolveImageParameters, type ImageParameter } from "@/lib/image-parameters";
import { mediaTransportLabel, type ReferenceMediaTransport } from "@/lib/media-transport";
import { buildTextThinkingConfig } from "./text-thinking-presets";
import { TextThinkingEditor } from "./text-thinking-editor";

import {
    createAdminCapabilityTemplate,
    deleteAdminCapabilityTemplate,
    fetchAdminCapabilityDefaults,
    fetchAdminVideoModelPresets,
    type AdminVideoModelPreset,
    listAdminCapabilityTemplates,
    renameAdminCapabilityTemplate,
    type AdminCapabilityTemplate,
} from "@/services/api/capability-templates";

const BASE_TRANSPORT_OPTIONS = [
    { label: "协议默认", value: "protocol" },
    { label: "URL", value: "url" },
    { label: "Base64", value: "base64" },
];

function transportOptionsForKind(kind: "image" | "video" | "audio", channelMediaTransport?: ReferenceMediaTransport) {
    return [
        { label: `跟随渠道（${mediaTransportLabel(channelMediaTransport?.[kind])}）`, value: "inherit" },
        ...BASE_TRANSPORT_OPTIONS,
    ];
}

const VIDEO_OPERATION_OPTIONS = [
    { label: "文生视频", value: "text_to_video" },
    { label: "图生视频", value: "image_to_video" },
    { label: "音频生视频", value: "audio_to_video" },
    { label: "全模态参考", value: "reference_to_video" },
    { label: "视频续写", value: "extend" },
    { label: "画质增强", value: "enhance" },
    { label: "深度估计", value: "depth" },
    { label: "视频重绘", value: "inpaint" },
    { label: "运镜", value: "camera_motion" },
];

type VideoModeSpec = { maxImages?: number; ratios?: string[]; inputRoles?: string[] };
type VideoOutputSpec = { resolutions?: string[]; minSeconds?: number; maxSeconds?: number; generateAudio?: boolean };

type Props = {
    section: "parameters" | "inputs" | "templates";
    capability: string;
    protocol: string;
    modelKey?: string;
    token: string;
    valueText: string;
    videoModes?: Record<string, Record<string, VideoModeSpec>>;
    videoOutputs?: Record<string, VideoOutputSpec>;
    protocolImageParameters?: ImageParameter[];
    channelMediaTransport?: ReferenceMediaTransport;
    onChangeText: (next: string) => void;
};

function ProtocolVideoScreenSpec({
    modelKey,
    videoModes,
    videoOutputs,
}: {
    modelKey?: string;
    videoModes?: Record<string, Record<string, VideoModeSpec>>;
    videoOutputs?: Record<string, VideoOutputSpec>;
}) {
    const name = (modelKey || "").trim();
    if (!name) {
        return <Typography.Text type="secondary">保存时按上游模型 ID 匹配协议声明，并写入画面规格。</Typography.Text>;
    }
    const modes = videoModes?.[name];
    const output = videoOutputs?.[name];
    if ((!modes || Object.keys(modes).length === 0) && !output) {
        return <Typography.Text type="secondary">当前协议没有为 {name} 声明画面规格。保存后 modeLimits 留空。</Typography.Text>;
    }
    const operations = Object.entries(modes || {});
    return (
        <Flex vertical gap={4}>
            <Typography.Text type="secondary">保存时按已安装协议写入，这里只展示声明，不能手改。</Typography.Text>
            {operations.map(([operation, limit]) => (
                <Typography.Text key={operation}>
                    {operation}：最多 {limit.maxImages ?? 0} 张参考图
                    {limit.ratios && limit.ratios.length > 0 ? `，画幅 ${limit.ratios.join(" / ")}` : ""}
                    {limit.inputRoles && limit.inputRoles.length > 0 ? `，输入 ${limit.inputRoles.join(" / ")}` : ""}
                </Typography.Text>
            ))}
            {output ? (
                <Typography.Text>
                    输出：{(output.resolutions || []).join(" / ") || "不限分辨率"}
                    {output.minSeconds || output.maxSeconds ? `，${output.minSeconds ?? 0}–${output.maxSeconds ?? 0} 秒` : ""}
                </Typography.Text>
            ) : null}
        </Flex>
    );
}

function WorkflowContractEditor({ valueText, onChangeText }: { valueText: string; onChangeText: (next: string) => void }) {
    const workflowText = JSON.stringify(parseConfig(valueText).workflow ?? { kind: "workflow", fields: [] }, null, 2);
    return (
        <Form.Item label="工作流合同 workflow" extra="写入 capabilityConfig.workflow。kind 为 workflow 或 app。">
            <JsonTextModalButton
                buttonLabel="编辑 workflow JSON"
                title="工作流合同 workflow"
                compactPreview
                rows={18}
                value={workflowText}
                help="须为 JSON 对象；确定后合并进当前 capabilityConfig。"
                onCommit={(text) => {
                    const workflow = JSON.parse(text || "{}");
                    const draft = parseConfig(valueText);
                    draft.workflow = workflow;
                    onChangeText(JSON.stringify(draft, null, 2));
                }}
            />
        </Form.Item>
    );
}

function parseConfig(text: string): Record<string, any> {
    try {
        const parsed = JSON.parse(text || "{}");
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) return parsed as Record<string, any>;
    } catch {
        /* keep empty */
    }
    return { version: 1 };
}

function setPath(root: Record<string, any>, path: string[], value: unknown) {
    let cursor: Record<string, any> = root;
    for (let i = 0; i < path.length - 1; i += 1) {
        const key = path[i];
        if (!cursor[key] || typeof cursor[key] !== "object" || Array.isArray(cursor[key])) cursor[key] = {};
        cursor = cursor[key];
    }
    cursor[path[path.length - 1]] = value;
}

type VideoDurationForm = {
    selection: "range" | "enum";
    min?: number;
    max?: number;
    step?: number;
    values?: number[];
    default?: number;
};

/** 影策同构：时长模式切换时整包重写 duration，禁止只改 selection 留下半截字段。 */
function buildVideoDuration(selection: "range" | "enum", current?: Partial<VideoDurationForm>): VideoDurationForm {
    const fallbackDefault = Number(current?.default) > 0 ? Number(current?.default) : 5;
    if (selection === "enum") {
        const values =
            Array.isArray(current?.values) && current!.values!.length > 0
                ? current!.values!.map((item) => Number(item)).filter((item) => item > 0)
                : [fallbackDefault];
        const unique = Array.from(new Set(values));
        const defaultValue = unique.includes(fallbackDefault) ? fallbackDefault : unique[0];
        return { selection: "enum", values: unique, default: defaultValue };
    }
    const min = Number(current?.min) > 0 ? Number(current?.min) : 1;
    const max = Number(current?.max) >= min ? Number(current?.max) : Math.max(min, 15);
    const step = Number(current?.step) > 0 ? Number(current?.step) : 1;
    let defaultValue = fallbackDefault;
    if (defaultValue < min || defaultValue > max || (defaultValue - min) % step !== 0) {
        defaultValue = min;
    }
    return { selection: "range", min, max, step, default: defaultValue };
}

function resolveVideoDurationSelection(duration: Partial<VideoDurationForm> | undefined): "range" | "enum" {
    const raw = String(duration?.selection || "").trim();
    if (raw === "range" || raw === "enum") return raw;
    if (Array.isArray(duration?.values) && duration!.values!.length > 0) return "enum";
    return "range";
}

function uniqueStrings(values: unknown): string[] {
    const out: string[] = [];
    const seen = new Set<string>();
    for (const item of Array.isArray(values) ? values : []) {
        const text = String(item || "").trim();
        if (!text || seen.has(text)) continue;
        seen.add(text);
        out.push(text);
    }
    return out;
}

/** 整包对齐列表与 default*，禁止清空列表后残留默认值。 */
function buildVideoScreenList(values: unknown, currentDefault: unknown): { values: string[]; default: string } {
    const list = uniqueStrings(values);
    const fallback = String(currentDefault || "").trim();
    if (list.length === 0) return { values: [], default: "" };
    return { values: list, default: list.includes(fallback) ? fallback : list[0] };
}

/** 载入/套用/高级 JSON：整包规范化；operations 仅可从协议 ModeLimits 回填，禁止臆造。 */
function sanitizeVideoCapabilityConfig(
    config: Record<string, any>,
    modelKey?: string,
    videoModes?: Record<string, Record<string, VideoModeSpec>>,
): Record<string, any> {
    if (!config.video || typeof config.video !== "object") return config;
    const video = { ...config.video };
    const duration = (video.duration && typeof video.duration === "object" ? video.duration : {}) as Partial<VideoDurationForm>;
    video.duration = buildVideoDuration(resolveVideoDurationSelection(duration), duration);

    const ratios = buildVideoScreenList(video.ratios, video.defaultRatio);
    video.ratios = ratios.values;
    video.defaultRatio = ratios.default;
    const resolutions = buildVideoScreenList(video.resolutions, video.defaultResolution);
    video.resolutions = resolutions.values;
    video.defaultResolution = resolutions.default;

    let operations = uniqueStrings(video.operations);
    if (operations.length === 0) {
        const modes = videoModes?.[(modelKey || "").trim()];
        operations = modes ? Object.keys(modes).sort() : [];
    }
    video.operations = operations;
    const defaultOp = String(video.defaultOperation || "").trim();
    video.defaultOperation = operations.length === 0 ? "" : operations.includes(defaultOp) ? defaultOp : operations[0];
    return { ...config, video };
}

function buildImageStringList(values: unknown, currentDefault: unknown): { values: string[]; default: string } {
    const list = uniqueStrings(values);
    const fallback = String(currentDefault || "").trim();
    if (!list.length) return { values: [], default: fallback || "auto" };
    return { values: list, default: list.includes(fallback) ? fallback : list[0] };
}

function sanitizeImageCapabilityConfig(config: Record<string, any>): Record<string, any> {
    if (!config.image || typeof config.image !== "object") return config;
    const stored = imageCapabilityFromRecord(config);
    if (!stored) return config;
    const parameters = stored.parameters?.filter((item) => item?.name);
    if (parameters?.length) {
        const maxOutputs = Number((config.image as { maxOutputs?: unknown }).maxOutputs);
        const next = mergeImageCapabilityIntoRecord(config, {
            ...stored,
            parameters,
            maxOutputs: Number.isFinite(maxOutputs) && maxOutputs > 0 ? Math.floor(maxOutputs) : stored.maxOutputs,
        });
        return next as Record<string, any>;
    }
    const image = { ...stored, parameters: undefined };
    const size =
        image.size.parameter === "none"
            ? { ...image.size, values: [], presets: undefined, default: "auto", allowCustom: false }
            : imageSizeConfigWithPresets(image, imageSizePresets(image));
    const quality = buildImageStringList(image.quality.values, image.quality.default);
    const resolution = buildImageStringList(image.resolution.values, image.resolution.default);
    const maxOutputs = Math.max(1, Math.min(15, Math.floor(Number(image.maxOutputs) || 1)));
    return mergeImageCapabilityIntoRecord(config, {
        ...image,
        parameters: undefined,
        size,
        quality: { supported: image.quality.supported, values: quality.values, default: quality.default || "auto" },
        resolution: { supported: image.resolution.supported, values: resolution.values, default: resolution.default || "auto" },
        maxOutputs,
    }) as Record<string, any>;
}

function sanitizeTextCapabilityConfig(config: Record<string, any>): Record<string, any> {
    if (!config.text || typeof config.text !== "object") return config;
    const text = { ...config.text };
    if (text.streaming == null) text.streaming = true;
    text.thinking = buildTextThinkingConfig(text.thinking && typeof text.thinking === "object" ? text.thinking : undefined);
    return { ...config, text };
}

function sanitizeCapabilityConfig(
    capability: string,
    config: Record<string, any>,
    modelKey?: string,
    videoModes?: Record<string, Record<string, VideoModeSpec>>,
): Record<string, any> {
    switch (capability) {
        case "video":
            return sanitizeVideoCapabilityConfig(config, modelKey, videoModes);
        case "image":
            return sanitizeImageCapabilityConfig(config);
        case "text":
            return sanitizeTextCapabilityConfig(config);
        default:
            return config;
    }
}

function getPath(root: Record<string, any>, path: string[], fallback: unknown = undefined) {
    let cursor: any = root;
    for (const key of path) {
        if (cursor == null || typeof cursor !== "object") return fallback;
        cursor = cursor[key];
    }
    return cursor ?? fallback;
}

function csv(value: unknown) {
    if (Array.isArray(value)) return value.map(String).join(", ");
    return typeof value === "string" ? value : "";
}

function parseCsv(text: string) {
    return text
        .split(/[,，\s]+/)
        .map((item) => item.trim())
        .filter(Boolean);
}

function parseIntCsv(text: string) {
    return parseCsv(text)
        .map((item) => Number(item))
        .filter((item) => Number.isFinite(item));
}

export function CapabilityConfigForm({
    section,
    capability,
    protocol,
    modelKey,
    token,
    valueText,
    videoModes,
    videoOutputs,
    protocolImageParameters,
    channelMediaTransport,
    onChangeText,
}: Props) {
    const { message, modal } = App.useApp();
    const config = parseConfig(valueText);
    const [templates, setTemplates] = useState<AdminCapabilityTemplate[]>([]);
    const [videoPresets, setVideoPresets] = useState<AdminVideoModelPreset[]>([]);
    const [undoText, setUndoText] = useState<string | null>(null);
    const [templateName, setTemplateName] = useState("");
    const healingRef = useRef(false);

    const patch = (mutator: (draft: Record<string, any>) => void) => {
        const draft = parseConfig(valueText);
        mutator(draft);
        const next = sanitizeCapabilityConfig(capability, draft, modelKey, videoModes);
        onChangeText(JSON.stringify(next, null, 2));
    };

    const loadTemplates = async () => {
        try {
            const result = await listAdminCapabilityTemplates(capability || undefined, token);
            setTemplates(result.templates || []);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "加载模板失败");
        }
    };

    useEffect(() => {
        if (section === "templates") void loadTemplates();
    }, [section, capability, token]);

    useEffect(() => {
        if (capability !== "video" || !token) return;
        let active = true;
        void fetchAdminVideoModelPresets(token)
            .then((presets) => {
                if (active) setVideoPresets(presets || []);
            })
            .catch((error) => {
                if (active) message.error(error instanceof Error ? error.message : "加载视频预设失败");
            });
        return () => {
            active = false;
        };
    }, [capability, message, token]);

    const videoPresetFor = (proto: string, model: string) => {
        const lookupProtocol = proto === "volcengine-ark-agent-plan-video" ? "volcengine-ark-video" : proto;
        const trimmed = model.trim();
        const preset =
            videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes(trimmed)) ??
            videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes("*")) ??
            videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes(""));
        return preset ? structuredClone(preset.video) as Record<string, unknown> : undefined;
    };

    // 根治：载入半截合同时立刻写回完整分支（硬切整包 sanitize，不浅合并修补）。
    useEffect(() => {
        if (healingRef.current) return;
        if (capability !== "video" && capability !== "image" && capability !== "text") return;
        const raw = parseConfig(valueText);
        const sanitized = sanitizeCapabilityConfig(capability, raw, modelKey, videoModes);
        if (JSON.stringify(raw) === JSON.stringify(sanitized)) return;
        healingRef.current = true;
        onChangeText(JSON.stringify(sanitized, null, 2));
        healingRef.current = false;
    }, [capability, valueText, modelKey, videoModes, onChangeText]);

    const applyConfig = (next: Record<string, unknown>) => {
        setUndoText(valueText);
        const current = parseConfig(valueText);
        // 整支替换模板内容；仅在模板未带 workflow 时保留当前 workflow。
        let merged: Record<string, any> = { ...next };
        if (current.workflow && !Object.prototype.hasOwnProperty.call(next, "workflow")) merged.workflow = current.workflow;
        merged = sanitizeCapabilityConfig(capability, merged, modelKey, videoModes);
        onChangeText(JSON.stringify(merged, null, 2));
    };

    const applyBuiltin = async () => {
        try {
            const result = await fetchAdminCapabilityDefaults(protocol, capability, modelKey, token);
            applyConfig(result.capabilityConfig || { version: 1 });
            message.success("已套用协议默认模板（未保存）");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "获取默认模板失败");
        }
    };

    const syncProtocolParameters = async () => {
        if (capability !== "image" || !protocol) {
            message.warning("请先选择图片能力与调用协议");
            return;
        }
        try {
            const result = await fetchAdminCapabilityDefaults(protocol, capability, modelKey, token);
            const defaults = (result.capabilityConfig || {}) as Record<string, any>;
            const defs: ImageParameter[] = protocolImageParameters?.length
                ? protocolImageParameters
                : Array.isArray(defaults?.image?.parameters)
                  ? (defaults.image.parameters as ImageParameter[])
                  : [];
            if (!defs.length) {
                message.info("该协议没有声明 imageParameters");
                return;
            }
            const current = parseConfig(valueText);
            const merged = { ...current, image: { ...(current.image || {}), ...(defaults.image || {}) } };
            const stored = imageCapabilityFromRecord(merged) ?? emptyAdminImageCapability();
            const resolved = resolveImageParameters(stored, defs, modelKey || "", protocol);
            patch((draft) => {
                const next = mergeImageCapabilityIntoRecord(draft, resolved);
                Object.assign(draft, next);
            });
            message.success("已同步协议参数（已按协议解析，未保存）");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "同步失败");
        }
    };

    const saveTemplate = async () => {
        const name = templateName.trim();
        if (!name) {
            message.error("请填写模板名称");
            return;
        }
        if (capability !== "audio" && !String(protocol || "").trim()) {
            message.error("另存模板须先选择调用协议");
            return;
        }
        try {
            const sanitized = sanitizeCapabilityConfig(capability, parseConfig(valueText), modelKey, videoModes);
            await createAdminCapabilityTemplate(
                {
                    name,
                    capability,
                    protocol: protocol || "",
                    modelKey: modelKey || "",
                    capabilityConfig: sanitized,
                },
                token,
            );
            setTemplateName("");
            message.success("模板已保存");
            await loadTemplates();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存模板失败");
        }
    };

    if (section === "templates") {
        return (
            <Flex vertical gap={12}>
                <Space wrap>
                    <Button type="primary" onClick={() => void applyBuiltin()}>
                        套用协议默认（含内置视频预设）
                    </Button>
                    {undoText != null ? (
                        <Button
                            onClick={() => {
                                onChangeText(undoText);
                                setUndoText(null);
                            }}
                        >
                            撤销套用
                        </Button>
                    ) : null}
                </Space>
                <Divider className="!my-1" />
                <Typography.Text type="secondary">另存当前配置为模板（服务端，不存浏览器）</Typography.Text>
                <Space.Compact className="w-full max-w-md">
                    <Input value={templateName} onChange={(event) => setTemplateName(event.target.value)} placeholder="模板名称" />
                    <Button onClick={() => void saveTemplate()}>另存</Button>
                </Space.Compact>
                <Space orientation="vertical" className="w-full">
                    {(templates || []).map((item) => (
                        <Flex key={item.id} gap={8} align="center" wrap="wrap" className="rounded border border-solid border-neutral-200 px-3 py-2">
                            <Typography.Text className="min-w-[120px]">{item.name}</Typography.Text>
                            <Button
                                size="small"
                                onClick={() => {
                                    applyConfig(item.capabilityConfig || { version: 1 });
                                    message.success("已套用模板（未保存）");
                                }}
                            >
                                套用
                            </Button>
                            <Button
                                size="small"
                                onClick={() => {
                                    modal.confirm({
                                        title: "重命名模板",
                                        content: (
                                            <Input
                                                defaultValue={item.name}
                                                onChange={(event) => {
                                                    (event.target as HTMLInputElement).dataset.value = event.target.value;
                                                }}
                                                id={`rename-${item.id}`}
                                            />
                                        ),
                                        onOk: async () => {
                                            const input = document.getElementById(`rename-${item.id}`) as HTMLInputElement | null;
                                            const name = (input?.dataset.value || input?.value || "").trim();
                                            if (!name) throw new Error("名称不能为空");
                                            await renameAdminCapabilityTemplate(item.id, name, token);
                                            await loadTemplates();
                                        },
                                    });
                                }}
                            >
                                改名
                            </Button>
                            <Button
                                size="small"
                                danger
                                onClick={() => {
                                    modal.confirm({
                                        title: "删除模板？",
                                        onOk: async () => {
                                            await deleteAdminCapabilityTemplate(item.id, token);
                                            await loadTemplates();
                                        },
                                    });
                                }}
                            >
                                删除
                            </Button>
                        </Flex>
                    ))}
                </Space>
                <Form.Item label="当前 capabilityConfig（只读预览）">
                    <Input.TextArea rows={10} value={valueText} readOnly className="font-mono text-xs" />
                </Form.Item>
            </Flex>
        );
    }

    if (section === "inputs") {
        if (capability === "audio") {
            return <Typography.Text type="secondary">音频模型无需配置引用与限制。</Typography.Text>;
        }
        const refsRoot = capability;
        return (
            <section className="admin-model-editor-section admin-model-editor-section-stacked admin-model-editor-references">
                <SectionHeading title="引用与限制" description="按媒体类型设置数量、大小和时长。" />
                <div className="admin-capability-transport-grid">
                    <Field label="图片发送方式">
                        <Select
                            options={transportOptionsForKind("image", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "image"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "image"], value))}
                        />
                    </Field>
                    <Field label="视频发送方式">
                        <Select
                            options={transportOptionsForKind("video", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "video"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "video"], value))}
                        />
                    </Field>
                    <Field label="音频发送方式">
                        <Select
                            options={transportOptionsForKind("audio", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "audio"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "audio"], value))}
                        />
                    </Field>
                </div>
                <div className={`admin-capability-reference-grid${capability === "image" ? " is-two" : ""}`}>
                    <ReferenceCard title={capability === "text" ? "图片识别" : "图片引用"} description="参考图数量与体积上限。">
                        <NumberField
                            label="最大参考图数"
                            value={Number(getPath(config, [refsRoot, "references", "maxImages"], 0))}
                            onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxImages"], value))}
                        />
                        {capability === "text" ? (
                            <NumberField
                                label="单张图片上限 MB"
                                value={Math.round((Number(getPath(config, [refsRoot, "references", "maxImageBytes"], 0)) / (1024 * 1024)) * 100) / 100}
                                onChange={(value) =>
                                    patch((draft) => setPath(draft, [refsRoot, "references", "maxImageBytes"], Math.round((value || 0) * 1024 * 1024)))
                                }
                            />
                        ) : (
                            <NumberField
                                label="单图最大字节"
                                value={Number(getPath(config, [refsRoot, "references", "maxImageBytes"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxImageBytes"], value))}
                            />
                        )}
                        {capability === "image" ? (
                            <ParameterField
                                label="蒙版编辑"
                                description="是否支持蒙版参考"
                                supported={Boolean(getPath(config, ["image", "references", "maskSupported"], false))}
                                onChange={(checked) => patch((draft) => setPath(draft, ["image", "references", "maskSupported"], checked))}
                            />
                        ) : null}
                    </ReferenceCard>
                    {capability === "video" || capability === "text" ? (
                        <ReferenceCard title={capability === "text" ? "视频识别" : "视频引用"} description="参考视频数量与时长上限。">
                            {capability === "text" ? (
                                <>
                                    <Checkbox
                                        checked={Number(getPath(config, ["text", "references", "maxVideos"], 0)) > 0}
                                        onChange={(event) =>
                                            patch((draft) => {
                                                const current = Number(getPath(draft, ["text", "references", "maxVideos"], 0));
                                                setPath(
                                                    draft,
                                                    ["text", "references", "maxVideos"],
                                                    event.target.checked ? Math.max(1, current) : 0,
                                                );
                                            })
                                        }
                                    >
                                        支持视频识别
                                    </Checkbox>
                                    {Number(getPath(config, ["text", "references", "maxVideos"], 0)) > 0 ? (
                                        <>
                                            <NumberField
                                                label="最多识别视频数"
                                                value={Number(getPath(config, ["text", "references", "maxVideos"], 0))}
                                                onChange={(value) =>
                                                    patch((draft) => setPath(draft, ["text", "references", "maxVideos"], Math.max(1, value || 1)))
                                                }
                                            />
                                            <NumberField
                                                label="单个视频上限 MB"
                                                value={Math.round((Number(getPath(config, ["text", "references", "maxVideoBytes"], 0)) / (1024 * 1024)) * 100) / 100}
                                                onChange={(value) =>
                                                    patch((draft) =>
                                                        setPath(draft, ["text", "references", "maxVideoBytes"], Math.round((value || 0) * 1024 * 1024)),
                                                    )
                                                }
                                            />
                                        </>
                                    ) : null}
                                </>
                            ) : (
                                <NumberField
                                    label="最大参考视频数"
                                    value={Number(getPath(config, [refsRoot, "references", "maxVideos"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxVideos"], value))}
                                />
                            )}
                            {capability === "video" ? (
                                <NumberField
                                    label="参考视频总时长上限（秒）"
                                    value={Number(getPath(config, ["video", "references", "maxTotalVideoDurationSeconds"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxTotalVideoDurationSeconds"], value))}
                                />
                            ) : null}
                        </ReferenceCard>
                    ) : null}
                    {capability === "video" ? (
                        <ReferenceCard title="音频引用" description="参考音频数量与时长上限。">
                            <NumberField
                                label="最少参考图数"
                                value={Number(getPath(config, ["video", "references", "minImages"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "minImages"], value))}
                            />
                            <NumberField
                                label="最大参考音频数"
                                value={Number(getPath(config, ["video", "references", "maxAudios"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxAudios"], value))}
                            />
                            <NumberField
                                label="单视频最大字节"
                                value={Number(getPath(config, ["video", "references", "maxVideoBytes"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxVideoBytes"], value))}
                            />
                            <NumberField
                                label="单音频最大字节"
                                value={Number(getPath(config, ["video", "references", "maxAudioBytes"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxAudioBytes"], value))}
                            />
                            <NumberField
                                label="参考音频总时长上限（秒）"
                                value={Number(getPath(config, ["video", "references", "maxTotalAudioDurationSeconds"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxTotalAudioDurationSeconds"], value))}
                            />
                        </ReferenceCard>
                    ) : null}
                    <ReferenceCard title="通用限制" description="提示词长度等通用约束。">
                        <NumberField
                            label="提示词最大字符"
                            value={Number(getPath(config, [refsRoot, "references", "promptMaxChars"], 0))}
                            onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "promptMaxChars"], value))}
                        />
                    </ReferenceCard>
                </div>
            </section>
        );
    }

    return (
        <div className="admin-capability-editor admin-capability-panel-stack">
            {isWorkflowProviderProtocol(protocol) ? <WorkflowContractEditor key={JSON.stringify(config.workflow ?? null)} valueText={valueText} onChangeText={onChangeText} /> : null}
            {capability === "text" ? null : capability === "image" || capability === "video" ? null : (
                <SectionHeading title="生成参数" description="生成参数只影响当前渠道模型。" />
            )}
            {capability === "image" ? (
                <section className="admin-model-editor-section admin-model-editor-section-stacked admin-model-editor-parameters">
                    <Flex justify="flex-end" className="mb-1">
                        <Button size="small" type="link" className="!px-0" onClick={() => void syncProtocolParameters()}>
                            从协议同步参数
                        </Button>
                    </Flex>
                    <div className="admin-model-editor-section-content">
                        <AdminImageParametersPanel
                            config={config}
                            protocol={protocol}
                            modelKey={modelKey}
                            protocolImageParameters={protocolImageParameters}
                            onPatchRoot={(next) => {
                                const merged = sanitizeCapabilityConfig(capability, next as Record<string, any>, modelKey, videoModes);
                                onChangeText(JSON.stringify(merged, null, 2));
                            }}
                        />
                    </div>
                </section>
            ) : null}
            {capability === "video" ? (
                <>
                    {modelKey?.trim() && videoPresetFor(protocol, modelKey) ? (
                        <Form.Item>
                            <Button
                                type="link"
                                className="px-0"
                                onClick={() => {
                                    const preset = videoPresetFor(protocol, modelKey);
                                    if (!preset) return;
                                    patch((draft) => setPath(draft, ["video"], { ...(draft.video || {}), ...preset }));
                                }}
                            >
                                应用 {modelKey} 视频预设
                            </Button>
                        </Form.Item>
                    ) : null}
                    <Form.Item label="视频时长" required>
                        <Segmented
                            block
                            value={resolveVideoDurationSelection(getPath(config, ["video", "duration"], {}) as Partial<VideoDurationForm>)}
                            options={[
                                { label: "范围", value: "range" },
                                { label: "固定值", value: "enum" },
                            ]}
                            onChange={(value) =>
                                patch((draft) => {
                                    const current = (draft.video?.duration || {}) as Partial<VideoDurationForm>;
                                    setPath(draft, ["video", "duration"], buildVideoDuration(value as "range" | "enum", current));
                                })
                            }
                        />
                    </Form.Item>
                    {resolveVideoDurationSelection(getPath(config, ["video", "duration"], {}) as Partial<VideoDurationForm>) === "enum" ? (
                        <>
                            <Form.Item label="固定时长可选值（秒，逗号分隔）" required>
                                <Input
                                    value={csv(getPath(config, ["video", "duration", "values"], []))}
                                    onChange={(event) =>
                                        patch((draft) => {
                                            const values = parseIntCsv(event.target.value);
                                            const current = (draft.video?.duration || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("enum", { ...current, values }));
                                        })
                                    }
                                />
                            </Form.Item>
                            <Form.Item label="默认时长（秒）" required>
                                <InputNumber
                                    className="w-full"
                                    min={1}
                                    value={Number(getPath(config, ["video", "duration", "default"], 5))}
                                    onChange={(value) =>
                                        patch((draft) => {
                                            const current = (draft.video?.duration || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("enum", { ...current, default: Number(value) || 5 }));
                                        })
                                    }
                                />
                            </Form.Item>
                        </>
                    ) : (
                        <>
                            <Form.Item label="时长下限 / 上限 / 步长（秒）" required>
                                <Space wrap>
                                    <InputNumber
                                        min={1}
                                        placeholder="最短"
                                        value={Number(getPath(config, ["video", "duration", "min"], 1))}
                                        onChange={(value) =>
                                            patch((draft) => {
                                                const current = (draft.video?.duration || {}) as Partial<VideoDurationForm>;
                                                setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, min: Number(value) || 1 }));
                                            })
                                        }
                                    />
                                    <InputNumber
                                        min={1}
                                        placeholder="最长"
                                        value={Number(getPath(config, ["video", "duration", "max"], 15))}
                                        onChange={(value) =>
                                            patch((draft) => {
                                                const current = (draft.video?.duration || {}) as Partial<VideoDurationForm>;
                                                setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, max: Number(value) || 1 }));
                                            })
                                        }
                                    />
                                    <InputNumber
                                        min={1}
                                        placeholder="步长"
                                        value={Number(getPath(config, ["video", "duration", "step"], 1))}
                                        onChange={(value) =>
                                            patch((draft) => {
                                                const current = (draft.video?.duration || {}) as Partial<VideoDurationForm>;
                                                setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, step: Number(value) || 1 }));
                                            })
                                        }
                                    />
                                </Space>
                            </Form.Item>
                            <Form.Item label="默认时长（秒）" required>
                                <InputNumber
                                    className="w-full"
                                    min={1}
                                    value={Number(getPath(config, ["video", "duration", "default"], 5))}
                                    onChange={(value) =>
                                        patch((draft) => {
                                            const current = (draft.video?.duration || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, default: Number(value) || 5 }));
                                        })
                                    }
                                />
                            </Form.Item>
                        </>
                    )}
                    <Form.Item label="分辨率可选值">
                        <Input
                            value={csv(getPath(config, ["video", "resolutions"], []))}
                            onChange={(event) =>
                                patch((draft) => {
                                    const next = buildVideoScreenList(parseCsv(event.target.value), draft.video?.defaultResolution);
                                    setPath(draft, ["video", "resolutions"], next.values);
                                    setPath(draft, ["video", "defaultResolution"], next.default);
                                })
                            }
                        />
                    </Form.Item>
                    <Form.Item label="默认分辨率">
                        <Input
                            value={String(getPath(config, ["video", "defaultResolution"], ""))}
                            onChange={(event) =>
                                patch((draft) => {
                                    const next = buildVideoScreenList(draft.video?.resolutions, event.target.value);
                                    setPath(draft, ["video", "resolutions"], next.values);
                                    setPath(draft, ["video", "defaultResolution"], next.default);
                                })
                            }
                        />
                    </Form.Item>
                    <Form.Item label="画幅可选值">
                        <Input
                            value={csv(getPath(config, ["video", "ratios"], []))}
                            onChange={(event) =>
                                patch((draft) => {
                                    const next = buildVideoScreenList(parseCsv(event.target.value), draft.video?.defaultRatio);
                                    setPath(draft, ["video", "ratios"], next.values);
                                    setPath(draft, ["video", "defaultRatio"], next.default);
                                })
                            }
                        />
                    </Form.Item>
                    <Form.Item label="默认画幅">
                        <Input
                            value={String(getPath(config, ["video", "defaultRatio"], ""))}
                            onChange={(event) =>
                                patch((draft) => {
                                    const next = buildVideoScreenList(draft.video?.ratios, event.target.value);
                                    setPath(draft, ["video", "ratios"], next.values);
                                    setPath(draft, ["video", "defaultRatio"], next.default);
                                })
                            }
                        />
                    </Form.Item>
                    <div className="admin-model-editor-field-grid">
                        <BooleanField
                            label="生成声音"
                            supported={Boolean(getPath(config, ["video", "generateAudio", "supported"], false))}
                            defaultChecked={Boolean(getPath(config, ["video", "generateAudio", "default"], false))}
                            onChange={(next) =>
                                patch((draft) => {
                                    setPath(draft, ["video", "generateAudio", "supported"], next.supported);
                                    setPath(draft, ["video", "generateAudio", "default"], next.default);
                                })
                            }
                        />
                        <BooleanField
                            label="水印"
                            supported={Boolean(getPath(config, ["video", "watermark", "supported"], false))}
                            defaultChecked={Boolean(getPath(config, ["video", "watermark", "default"], false))}
                            onChange={(next) =>
                                patch((draft) => {
                                    setPath(draft, ["video", "watermark", "supported"], next.supported);
                                    setPath(draft, ["video", "watermark", "default"], next.default);
                                })
                            }
                        />
                    </div>
                    <Form.Item label="生成方式" extra="勾选支持的方式，星标为默认。">
                        <div className="flex flex-wrap gap-1.5">
                            {VIDEO_OPERATION_OPTIONS.map((option) => {
                                const operations = Array.isArray(getPath(config, ["video", "operations"], [])) ? (getPath(config, ["video", "operations"], []) as string[]) : [];
                                const checked = operations.includes(option.value);
                                const isDefault = String(getPath(config, ["video", "defaultOperation"], "")) === option.value;
                                const last = checked && operations.length === 1;
                                return (
                                    <div key={option.value} className="flex items-center gap-1 rounded-md border px-2">
                                        <Checkbox
                                            checked={checked}
                                            disabled={last}
                                            onChange={(event) =>
                                                patch((draft) => {
                                                    const next = event.target.checked ? [...operations, option.value] : operations.filter((item) => item !== option.value);
                                                    setPath(draft, ["video", "operations"], next);
                                                    const current = String(getPath(draft, ["video", "defaultOperation"], ""));
                                                    if (!next.includes(current)) setPath(draft, ["video", "defaultOperation"], next[0] || "");
                                                })
                                            }
                                        >
                                            {option.label}
                                        </Checkbox>
                                        {checked ? (
                                            <button
                                                type="button"
                                                className="shrink-0 p-1"
                                                aria-label={`设${option.label}为默认模式`}
                                                aria-pressed={isDefault}
                                                title={isDefault ? `默认模式：${option.label}` : `设${option.label}为默认模式`}
                                                onClick={() => !isDefault && patch((draft) => setPath(draft, ["video", "defaultOperation"], option.value))}
                                            >
                                                <Star size={14} className={isDefault ? "fill-current text-amber-500" : "opacity-40"} />
                                            </button>
                                        ) : null}
                                    </div>
                                );
                            })}
                        </div>
                    </Form.Item>
                    <Form.Item label="视频处理（增强/深度）">
                        <Space wrap>
                            <Select
                                allowClear
                                placeholder="不启用 processing"
                                className="min-w-48"
                                value={String(getPath(config, ["video", "processing", "fpsPolicy"], "")) || undefined}
                                options={[
                                    { label: "保持源帧率", value: "keep_source" },
                                    { label: "用户选择帧率", value: "user_select" },
                                ]}
                                onChange={(value) =>
                                    patch((draft) => {
                                        if (!value) {
                                            setPath(draft, ["video", "processing"], undefined);
                                            return;
                                        }
                                        setPath(draft, ["video", "processing", "fpsPolicy"], value);
                                        if (value === "keep_source") setPath(draft, ["video", "processing", "fpsOptions"], undefined);
                                    })
                                }
                            />
                            {String(getPath(config, ["video", "processing", "fpsPolicy"], "")) === "user_select" ? (
                                <Input
                                    className="min-w-56"
                                    placeholder="可选帧率，逗号分隔，如 24,30,60"
                                    value={csv(getPath(config, ["video", "processing", "fpsOptions"], []))}
                                    onChange={(event) => patch((draft) => setPath(draft, ["video", "processing", "fpsOptions"], parseIntCsv(event.target.value)))}
                                />
                            ) : null}
                            {getPath(config, ["video", "processing"], null) ? (
                                <InputNumber
                                    min={0}
                                    max={3600}
                                    placeholder="源时长上限（秒）"
                                    value={Number(getPath(config, ["video", "processing", "maxSourceSeconds"], 180)) || undefined}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "processing", "maxSourceSeconds"], Number(value) || 0))}
                                />
                            ) : null}
                        </Space>
                    </Form.Item>
                    <Form.Item label="协议画面规格">
                        <ProtocolVideoScreenSpec modelKey={modelKey} videoModes={videoModes} videoOutputs={videoOutputs} />
                    </Form.Item>
                    <Form.Item label="固定画面规格 fixedScreenSpec" extra="AutoDL 等协议用完整分辨率标签表达横竖；准入会清空 size 并钉住 vquality。">
                        <Space direction="vertical" className="w-full">
                            <Input
                                placeholder="分辨率，逗号分隔"
                                value={csv(getPath(config, ["video", "fixedScreenSpec", "resolutions"], []))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(parseCsv(event.target.value), draft.video?.fixedScreenSpec?.defaultResolution);
                                        setPath(draft, ["video", "fixedScreenSpec", "resolutions"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultResolution"], next.default);
                                        if (!next.values.length && !String(getPath(draft, ["video", "fixedScreenSpec", "defaultRatio"], "")).trim() && !(Array.isArray(getPath(draft, ["video", "fixedScreenSpec", "ratios"], [])) && (getPath(draft, ["video", "fixedScreenSpec", "ratios"], []) as string[]).length)) {
                                            setPath(draft, ["video", "fixedScreenSpec"], undefined);
                                        }
                                    })
                                }
                            />
                            <Input
                                placeholder="默认分辨率"
                                value={String(getPath(config, ["video", "fixedScreenSpec", "defaultResolution"], ""))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(draft.video?.fixedScreenSpec?.resolutions, event.target.value);
                                        setPath(draft, ["video", "fixedScreenSpec", "resolutions"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultResolution"], next.default);
                                    })
                                }
                            />
                            <Input
                                placeholder="画幅，逗号分隔"
                                value={csv(getPath(config, ["video", "fixedScreenSpec", "ratios"], []))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(parseCsv(event.target.value), draft.video?.fixedScreenSpec?.defaultRatio);
                                        setPath(draft, ["video", "fixedScreenSpec", "ratios"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultRatio"], next.default);
                                    })
                                }
                            />
                            <Input
                                placeholder="默认画幅"
                                value={String(getPath(config, ["video", "fixedScreenSpec", "defaultRatio"], ""))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(draft.video?.fixedScreenSpec?.ratios, event.target.value);
                                        setPath(draft, ["video", "fixedScreenSpec", "ratios"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultRatio"], next.default);
                                    })
                                }
                            />
                        </Space>
                    </Form.Item>
                    {getPath(config, ["video", "draft"], null) ? (
                        <Form.Item label="草稿成片">
                            <Typography.Text>
                                预览 {String(getPath(config, ["video", "draft", "resolution"], ""))}，成片{" "}
                                {Array.isArray(getPath(config, ["video", "draft", "finalResolutions"], []))
                                    ? (getPath(config, ["video", "draft", "finalResolutions"], []) as string[]).join(" / ")
                                    : ""}
                            </Typography.Text>
                        </Form.Item>
                    ) : null}
                </>
            ) : null}
            {capability === "text" ? (
                <section className="admin-model-editor-section admin-model-editor-section-stacked admin-model-editor-parameters">
                    <SectionHeading title="协议参数" description="配置可发送参数、支持值与默认值；仅影响当前模型。" />
                    <div className="admin-capability-block">
                        <div className="admin-capability-block-title">输出方式</div>
                        <ParameterField
                            label="SSE 流式输出"
                            description="是否向上游请求流式增量"
                            supported={getPath(config, ["text", "streaming"], true) !== false}
                            onChange={(checked) => patch((draft) => setPath(draft, ["text", "streaming"], checked))}
                        />
                    </div>
                    <div className="admin-capability-block">
                        <div className="admin-capability-block-title">上下文能力</div>
                        <div className="admin-model-editor-field-grid">
                            <NumberField
                                stacked
                                label="上下文窗口 Tokens"
                                value={Number(getPath(config, ["text", "contextWindowTokens"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["text", "contextWindowTokens"], value))}
                            />
                            <NumberField
                                stacked
                                label="最大输出 Tokens"
                                value={Number(getPath(config, ["text", "maxOutputTokens"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["text", "maxOutputTokens"], value))}
                            />
                            <div className="admin-model-editor-field-span">
                                <TextThinkingEditor
                                    value={getPath(config, ["text", "thinking"], undefined) as import("./text-thinking-presets").TextThinkingConfig | undefined}
                                    onChange={(thinking) => patch((draft) => {
                                        if (thinking) setPath(draft, ["text", "thinking"], buildTextThinkingConfig(thinking));
                                        else setPath(draft, ["text", "thinking"], undefined);
                                    })}
                                />
                            </div>
                        </div>
                    </div>
                </section>
            ) : null}
            {capability === "audio" ? <Typography.Text type="secondary">音频能力暂无额外生成参数字段。</Typography.Text> : null}
            <Field label="高级 capabilityConfig">
                <JsonTextModalButton
                    buttonLabel="高级 JSON"
                    title="高级 capabilityConfig"
                    rows={20}
                    value={valueText}
                    help="整支替换当前配置并按能力合同规范化；禁止半截字段。视频不臆造 operations。"
                    onCommit={(text) => {
                        const sanitized = sanitizeCapabilityConfig(capability, parseConfig(text), modelKey, videoModes);
                        onChangeText(JSON.stringify(sanitized, null, 2));
                    }}
                />
            </Field>
        </div>
    );
}
