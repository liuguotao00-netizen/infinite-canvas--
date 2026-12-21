"use client";

import { Button, Checkbox, Flex, Form, Input, InputNumber, Segmented, Select, Space, Typography } from "antd";
import { Star } from "lucide-react";
import { TextThinkingEditor } from "./text-thinking-editor";
import { buildTextThinkingConfig } from "./text-thinking-presets";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { BooleanField, Field, NumberField, ParameterField, SectionHeading } from "./capability-field-chrome";
import { JsonTextModalButton } from "./json-text-modal";
import { AdminImageParametersPanel } from "./admin-image-parameter-fields";
import type { ImageParameter } from "@/shared/lib/image-parameters";
import type { ReferenceMediaTransport } from "@/features/admin/lib/media-transport";
import { VIDEO_OPERATION_OPTIONS, buildVideoDuration, buildVideoScreenList, csv, getPath, parseConfig, parseCsv, parseIntCsv, resolveVideoDurationSelection, sanitizeCapabilityConfig, setPath, WorkflowContractEditor, ProtocolVideoScreenSpec, type VideoDurationForm, type VideoModeSpec, type VideoOutputSpec } from "./capability-config-utils";

type CapabilityParametersSectionProps = {
    capability: string;
    protocol: string;
    modelKey?: string;
    valueText: string;
    config: Record<string, any>;
    patch: (mutator: (draft: Record<string, any>) => void) => void;
    onChangeText: (next: string) => void;
    videoModes?: Record<string, Record<string, VideoModeSpec>>;
    videoOutputs?: Record<string, VideoOutputSpec>;
    protocolImageParameters?: ImageParameter[];
    channelMediaTransport?: ReferenceMediaTransport;
    videoPresetFor: (protocol: string, modelKey: string) => Record<string, unknown> | undefined;
    syncProtocolParameters: () => Promise<void>;
};

/** 能力配置“参数”页：图片/视频/文本各能力合同字段与高级 JSON 编辑。 */
export function CapabilityParametersSection(props: CapabilityParametersSectionProps) {
    const { capability, protocol, modelKey, valueText, config, patch, onChangeText, videoModes, videoOutputs, protocolImageParameters, videoPresetFor, syncProtocolParameters } = props;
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
