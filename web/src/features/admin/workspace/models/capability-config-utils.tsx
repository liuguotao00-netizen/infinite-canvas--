import { Flex, Form, Typography } from "antd";
import { mediaTransportLabel, type ReferenceMediaTransport } from "@/features/admin/lib/media-transport";

import { imageCapabilityFromRecord, mergeImageCapabilityIntoRecord } from "@/shared/lib/image-capability-bridge";
import { imageSizeConfigWithPresets, imageSizePresets } from "@/shared/lib/image-size-presets";
import { buildTextThinkingConfig } from "./text-thinking-presets";


import { JsonTextModalButton } from "./json-text-modal";

/** 模型能力配置的纯数据归一化、路径读写、视频/图片合同解析辅助与协议专属编辑组件。 */
const BASE_TRANSPORT_OPTIONS = [
    { label: "协议默认", value: "protocol" },
    { label: "URL", value: "url" },
    { label: "Base64", value: "base64" },
];

export function transportOptionsForKind(kind: "image" | "video" | "audio", channelMediaTransport?: ReferenceMediaTransport) {
    return [
        { label: `跟随渠道（${mediaTransportLabel(channelMediaTransport?.[kind])}）`, value: "inherit" },
        ...BASE_TRANSPORT_OPTIONS,
    ];
}

export const VIDEO_OPERATION_OPTIONS = [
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

export type VideoModeSpec = { maxImages?: number; ratios?: string[]; inputRoles?: string[] };
export type VideoOutputSpec = { resolutions?: string[]; minSeconds?: number; maxSeconds?: number; generateAudio?: boolean };



export function ProtocolVideoScreenSpec({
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

export function WorkflowContractEditor({ valueText, onChangeText }: { valueText: string; onChangeText: (next: string) => void }) {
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

export type CapabilityConfigRecord = Record<string, unknown>;

export function isPlainRecord(value: unknown): value is CapabilityConfigRecord {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

export function parseConfig(text: string): CapabilityConfigRecord {
    try {
        const parsed: unknown = JSON.parse(text || "{}");
        if (isPlainRecord(parsed)) return parsed;
    } catch {
        /* keep empty */
    }
    return { version: 1 };
}

export function setPath(root: CapabilityConfigRecord, path: string[], value: unknown) {
    let cursor: CapabilityConfigRecord = root;
    for (let i = 0; i < path.length - 1; i += 1) {
        const key = path[i];
        const next = cursor[key];
        if (!isPlainRecord(next)) {
            const created: CapabilityConfigRecord = {};
            cursor[key] = created;
            cursor = created;
        } else {
            cursor = next;
        }
    }
    cursor[path[path.length - 1]] = value;
}

export type VideoDurationForm = {
    selection: "range" | "enum";
    min?: number;
    max?: number;
    step?: number;
    values?: number[];
    default?: number;
};

/** 影策同构：时长模式切换时整包重写 duration，禁止只改 selection 留下半截字段。 */
export function buildVideoDuration(selection: "range" | "enum", current?: Partial<VideoDurationForm>): VideoDurationForm {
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

export function resolveVideoDurationSelection(duration: Partial<VideoDurationForm> | undefined): "range" | "enum" {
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
export function buildVideoScreenList(values: unknown, currentDefault: unknown): { values: string[]; default: string } {
    const list = uniqueStrings(values);
    const fallback = String(currentDefault || "").trim();
    if (list.length === 0) return { values: [], default: "" };
    return { values: list, default: list.includes(fallback) ? fallback : list[0] };
}

/** 载入/套用/高级 JSON：整包规范化；operations 仅可从协议 ModeLimits 回填，禁止臆造。 */
function sanitizeVideoCapabilityConfig(
    config: CapabilityConfigRecord,
    modelKey?: string,
    videoModes?: Record<string, Record<string, VideoModeSpec>>,
): CapabilityConfigRecord {
    if (!isPlainRecord(config.video)) return config;
    const video: CapabilityConfigRecord = { ...config.video };
    const duration = (isPlainRecord(video.duration) ? video.duration : {}) as Partial<VideoDurationForm>;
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

function sanitizeImageCapabilityConfig(config: CapabilityConfigRecord): CapabilityConfigRecord {
    if (!isPlainRecord(config.image)) return config;
    const stored = imageCapabilityFromRecord(config);
    if (!stored) return config;
    const parameters = stored.parameters?.filter((item) => item?.name);
    if (parameters?.length) {
        const maxOutputs = Number(config.image.maxOutputs);
        return mergeImageCapabilityIntoRecord(config, {
            ...stored,
            parameters,
            maxOutputs: Number.isFinite(maxOutputs) && maxOutputs > 0 ? Math.floor(maxOutputs) : stored.maxOutputs,
        });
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
    });
}

function sanitizeTextCapabilityConfig(config: CapabilityConfigRecord): CapabilityConfigRecord {
    if (!isPlainRecord(config.text)) return config;
    const text: CapabilityConfigRecord = { ...config.text };
    if (text.streaming == null) text.streaming = true;
    text.thinking = buildTextThinkingConfig(isPlainRecord(text.thinking) ? text.thinking : undefined);
    return { ...config, text };
}

export function sanitizeCapabilityConfig(
    capability: string,
    config: CapabilityConfigRecord,
    modelKey?: string,
    videoModes?: Record<string, Record<string, VideoModeSpec>>,
): CapabilityConfigRecord {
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

export function getPath(root: CapabilityConfigRecord, path: string[], fallback: unknown = undefined): unknown {
    let cursor: unknown = root;
    for (const key of path) {
        if (!isPlainRecord(cursor)) return fallback;
        cursor = cursor[key];
    }
    return cursor ?? fallback;
}

export function csv(value: unknown) {
    if (Array.isArray(value)) return value.map(String).join(", ");
    return typeof value === "string" ? value : "";
}

export function parseCsv(text: string) {
    return text
        .split(/[,，\s]+/)
        .map((item) => item.trim())
        .filter(Boolean);
}

export function parseIntCsv(text: string) {
    return parseCsv(text)
        .map((item) => Number(item))
        .filter((item) => Number.isFinite(item));
}

