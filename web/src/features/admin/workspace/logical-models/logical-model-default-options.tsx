import { Input, InputNumber, Select, Typography } from "antd";

import type { CapabilitySpec } from "@/shared/api/logical-models";
import { FPS_BAND_LABELS, THINKING_LABELS } from "@/shared/lib/video-fps";

const OPTION_LABELS: Record<string, Record<string, string>> = {
    image: { size: "尺寸", quality: "质量", imageResolution: "分辨率", count: "张数", transparentBackground: "透明背景" },
    video: {
        size: "画幅",
        videoSeconds: "时长（秒）",
        vquality: "分辨率",
        videoGenerateAudio: "生成音频",
        videoWatermark: "水印",
        fpsBand: "帧率档位",
        videoPromptExtend: "智能优化提示词",
        videoOutputFormat: "输出格式",
        videoCameraFixed: "固定镜头",
        videoReturnLastFrame: "返回尾帧",
    },
    audio: { audioVoice: "音色", audioFormat: "格式", audioSpeed: "语速" },
    text: { thinkingLevel: "思维模式" },
};

const BOOLEAN_OPTION_NAMES = new Set([
    "videoGenerateAudio",
    "videoWatermark",
    "transparentBackground",
    "videoPromptExtend",
    "videoCameraFixed",
    "videoReturnLastFrame",
]);

function optionValueLabel(name: string, item: unknown): string {
    const text = String(item ?? "").trim();
    if (name === "fpsBand" && text in FPS_BAND_LABELS) return FPS_BAND_LABELS[text as keyof typeof FPS_BAND_LABELS];
    if (name === "thinkingLevel" && THINKING_LABELS[text]) return THINKING_LABELS[text];
    if (typeof item === "boolean" || BOOLEAN_OPTION_NAMES.has(name)) {
        if (item === true || text === "true") return "开启";
        if (item === false || text === "false") return "关闭";
    }
    return text;
}

type Props = {
    spec?: CapabilitySpec;
    value?: Record<string, unknown>;
    onChange?: (next: Record<string, unknown>) => void;
};

export function LogicalModelDefaultOptionsEditor({ spec, value, onChange }: Props) {
    const capability = spec?.capability || "text";
    const options = spec?.options || {};
    const names = Object.keys(options);
    if (!names.length) {
        return <Typography.Text type="secondary">当前能力合同没有可设置的默认参数。</Typography.Text>;
    }
    const labels = OPTION_LABELS[capability] || {};
    return (
        <div className="grid gap-3">
            {names.map((name) => {
                const constraint = options[name];
                const current = value?.[name];
                const label = labels[name] || name;
                if (constraint?.values?.length) {
                    return (
                        <label key={name} className="grid gap-1">
                            <span className="text-xs text-muted-foreground">{label}</span>
                            <Select
                                allowClear
                                className="w-full"
                                value={current === undefined ? undefined : String(current)}
                                options={constraint.values.map((item) => ({ value: String(item), label: optionValueLabel(name, item) }))}
                                onChange={(next) => {
                                    const draft = { ...(value || {}) };
                                    if (next === undefined) delete draft[name];
                                    else draft[name] = next;
                                    onChange?.(draft);
                                }}
                            />
                        </label>
                    );
                }
                return (
                    <label key={name} className="grid gap-1">
                        <span className="text-xs text-muted-foreground">{label}</span>
                        <InputNumber
                            className="w-full"
                            value={typeof current === "number" ? current : current ? Number(current) : undefined}
                            min={constraint.min}
                            max={constraint.max}
                            step={constraint.step || 1}
                            onChange={(next) => {
                                const draft = { ...(value || {}) };
                                if (next === null || next === undefined) delete draft[name];
                                else draft[name] = next;
                                onChange?.(draft);
                            }}
                        />
                    </label>
                );
            })}
        </div>
    );
}

export function LogicalModelDefaultOptionsFallback({
    value,
    onChange,
}: {
    value?: Record<string, unknown>;
    onChange?: (next: Record<string, unknown>) => void;
}) {
    return (
        <Input.TextArea
            rows={6}
            value={JSON.stringify(value && typeof value === "object" ? value : {}, null, 2)}
            onChange={(event) => {
                try {
                    const parsed = JSON.parse(event.target.value || "{}");
                    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) onChange?.(parsed as Record<string, unknown>);
                } catch {
                    // 编辑中允许暂时非法 JSON
                }
            }}
        />
    );
}
