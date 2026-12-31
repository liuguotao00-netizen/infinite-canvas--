import { Button, Checkbox, Input, InputNumber, Segmented, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { Star } from "lucide-react";
import { useState } from "react";

import {
    ProtocolVideoScreenSpec,
    VIDEO_OPERATION_OPTIONS,
    buildVideoDuration,
    buildVideoScreenList,
    csv,
    getPath,
    isPlainRecord,
    parseCsv,
    parseIntCsv,
    resolveVideoDurationSelection,
    setPath,
    type CapabilityConfigRecord,
    type VideoDurationForm,
    type VideoModeSpec,
    type VideoOutputSpec,
} from "./capability-config-utils";

type AdminVideoCapabilityFieldsProps = {
    protocol: string;
    modelKey?: string;
    config: CapabilityConfigRecord;
    patch: (mutator: (draft: CapabilityConfigRecord) => void) => void;
    videoModes?: Record<string, Record<string, VideoModeSpec>>;
    videoOutputs?: Record<string, VideoOutputSpec>;
    videoPresetFor: (protocol: string, modelKey: string) => Record<string, unknown> | undefined;
};

/**
 * 视频能力输出规格编辑表单（从 capability-parameters-section 独立拆出）：
 * 覆盖生成方式、时长、分辨率、画幅、声音与水印、扩展开关、输出格式、增强/深度处理、协议画面规格与样片信息。
 */
export function AdminVideoCapabilityFields({
    protocol,
    modelKey,
    config,
    patch,
    videoModes,
    videoOutputs,
    videoPresetFor,
}: AdminVideoCapabilityFieldsProps) {
    const ops = Array.isArray(getPath(config, ["video", "operations"], []))
        ? (getPath(config, ["video", "operations"], []) as string[])
        : [];
    const showProcessing = ops.includes("enhance") || ops.includes("depth") || Boolean(getPath(config, ["video", "processing"], null));
    const isDepthOnly = ops.includes("depth") && !ops.includes("enhance");
    const maxSourceSeconds = isDepthOnly ? 600 : 180;
    const fpsPolicy = String(getPath(config, ["video", "processing", "fpsPolicy"], ""));
    const rawMaxSourceSeconds = Number(getPath(config, ["video", "processing", "maxSourceSeconds"], 0));
    const maxSourceSecondsValue = Number.isFinite(rawMaxSourceSeconds) && rawMaxSourceSeconds > 0 ? rawMaxSourceSeconds : undefined;

    return (
        <div className="amd-rows">
            {modelKey?.trim() && videoPresetFor(protocol, modelKey) ? (
                <div className="amd-row">
                    <span className="amd-row-k">快捷预设</span>
                    <div className="amd-row-v">
                        <Button
                            size="small"
                            onClick={() => {
                                const preset = videoPresetFor(protocol, modelKey);
                                if (!preset) return;
                                patch((draft) => {
                                    const currentVideo = isPlainRecord(draft.video) ? draft.video : {};
                                    setPath(draft, ["video"], { ...currentVideo, ...preset });
                                });
                            }}
                        >
                            应用 {modelKey} 视频预设
                        </Button>
                    </div>
                </div>
            ) : null}

            <div className="amd-row">
                <span className="amd-row-k">生成方式</span>
                <div className="amd-row-v">
                    <div className="flex flex-wrap gap-1.5">
                        {VIDEO_OPERATION_OPTIONS.map((option) => {
                            const checked = ops.includes(option.value);
                            const isDefault = String(getPath(config, ["video", "defaultOperation"], "")) === option.value;
                            const last = checked && ops.length === 1;
                            return (
                                <div key={option.value} className="flex items-center gap-1 rounded-md border border-[var(--amd-border-strong)] px-2 py-0.5">
                                    <Checkbox
                                        checked={checked}
                                        disabled={last}
                                        onChange={(event) =>
                                            patch((draft) => {
                                                const next = event.target.checked ? [...ops, option.value] : ops.filter((item) => item !== option.value);
                                                setPath(draft, ["video", "operations"], next);
                                                const current = String(getPath(draft, ["video", "defaultOperation"], ""));
                                                if (!next.includes(current)) setPath(draft, ["video", "defaultOperation"], next[0] || "");
                                                const nextIsDepthOnly = next.includes("depth") && !next.includes("enhance");
                                                if (nextIsDepthOnly && isPlainRecord(getPath(draft, ["video", "processing"], null))) {
                                                    if (String(getPath(draft, ["video", "processing", "fpsPolicy"], "")) === "user_select") {
                                                        setPath(draft, ["video", "processing", "fpsPolicy"], "keep_source");
                                                    }
                                                    setPath(draft, ["video", "processing", "fpsOptions"], undefined);
                                                }
                                            })
                                        }
                                    >
                                        {option.label}
                                    </Checkbox>
                                    {checked ? (
                                        <button
                                            type="button"
                                            className="shrink-0 p-0.5"
                                            aria-label={`设${option.label}为默认模式`}
                                            aria-pressed={isDefault}
                                            title={isDefault ? `默认模式：${option.label}` : `设${option.label}为默认模式`}
                                            onClick={() => !isDefault && patch((draft) => setPath(draft, ["video", "defaultOperation"], option.value))}
                                        >
                                            <Star size={13} className={isDefault ? "fill-current text-amber-500" : "opacity-40"} />
                                        </button>
                                    ) : null}
                                </div>
                            );
                        })}
                    </div>
                </div>
            </div>

            <div className="amd-row">
                <span className="amd-row-k">视频时长</span>
                <div className="amd-row-v">
                    <Segmented
                        size="small"
                        value={resolveVideoDurationSelection(getPath(config, ["video", "duration"], {}) as Partial<VideoDurationForm>)}
                        options={[
                            { label: "范围", value: "range" },
                            { label: "固定值", value: "enum" },
                        ]}
                        onChange={(value) =>
                            patch((draft) => {
                                const current = (getPath(draft, ["video", "duration"], {}) || {}) as Partial<VideoDurationForm>;
                                setPath(draft, ["video", "duration"], buildVideoDuration(value as "range" | "enum", current));
                            })
                        }
                    />
                    {resolveVideoDurationSelection(getPath(config, ["video", "duration"], {}) as Partial<VideoDurationForm>) === "enum" ? (
                        <>
                            <span className="amd-inline-kv">
                                可选秒数
                                <Input
                                    size="small"
                                    style={{ width: 140 }}
                                    placeholder="如 5, 10"
                                    value={csv(getPath(config, ["video", "duration", "values"], []))}
                                    onChange={(event) =>
                                        patch((draft) => {
                                            const values = parseIntCsv(event.target.value);
                                            const current = (getPath(draft, ["video", "duration"], {}) || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("enum", { ...current, values }));
                                        })
                                    }
                                />
                            </span>
                            <span className="amd-sep-dot">·</span>
                            <span className="amd-inline-kv">
                                默认
                                <InputNumber
                                    size="small"
                                    min={1}
                                    max={3600}
                                    style={{ width: 72 }}
                                    value={Number(getPath(config, ["video", "duration", "default"], 5))}
                                    onChange={(value) =>
                                        patch((draft) => {
                                            const current = (getPath(draft, ["video", "duration"], {}) || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("enum", { ...current, default: Number(value) || 5 }));
                                        })
                                    }
                                />
                                秒
                            </span>
                        </>
                    ) : (
                        <>
                            <span className="amd-inline-kv">
                                最短
                                <InputNumber
                                    size="small"
                                    min={1}
                                    max={3600}
                                    style={{ width: 68 }}
                                    value={Number(getPath(config, ["video", "duration", "min"], 1))}
                                    onChange={(value) =>
                                        patch((draft) => {
                                            const current = (getPath(draft, ["video", "duration"], {}) || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, min: Number(value) || 1 }));
                                        })
                                    }
                                />
                            </span>
                            <span className="amd-inline-kv">
                                最长
                                <InputNumber
                                    size="small"
                                    min={1}
                                    max={3600}
                                    style={{ width: 68 }}
                                    value={Number(getPath(config, ["video", "duration", "max"], 15))}
                                    onChange={(value) =>
                                        patch((draft) => {
                                            const current = (getPath(draft, ["video", "duration"], {}) || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, max: Number(value) || 1 }));
                                        })
                                    }
                                />
                            </span>
                            <span className="amd-inline-kv">
                                步长
                                <InputNumber
                                    size="small"
                                    min={1}
                                    max={3600}
                                    style={{ width: 64 }}
                                    value={Number(getPath(config, ["video", "duration", "step"], 1))}
                                    onChange={(value) =>
                                        patch((draft) => {
                                            const current = (getPath(draft, ["video", "duration"], {}) || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, step: Number(value) || 1 }));
                                        })
                                    }
                                />
                            </span>
                            <span className="amd-sep-dot">·</span>
                            <span className="amd-inline-kv">
                                默认
                                <InputNumber
                                    size="small"
                                    min={1}
                                    max={3600}
                                    style={{ width: 68 }}
                                    value={Number(getPath(config, ["video", "duration", "default"], 5))}
                                    onChange={(value) =>
                                        patch((draft) => {
                                            const current = (getPath(draft, ["video", "duration"], {}) || {}) as Partial<VideoDurationForm>;
                                            setPath(draft, ["video", "duration"], buildVideoDuration("range", { ...current, default: Number(value) || 5 }));
                                        })
                                    }
                                />
                                秒
                            </span>
                        </>
                    )}
                </div>
            </div>

            <div className="amd-row">
                <span className="amd-row-k">分辨率</span>
                <div className="amd-row-v">
                    <VideoChipOptionSet
                        presets={["480p", "720p", "1080p", "2k", "4k"]}
                        values={Array.isArray(getPath(config, ["video", "resolutions"], [])) ? (getPath(config, ["video", "resolutions"], []) as string[]) : []}
                        defaultValue={String(getPath(config, ["video", "defaultResolution"], ""))}
                        placeholder="自定义如 768p"
                        onChange={(values, defaultValue) =>
                            patch((draft) => {
                                const next = buildVideoScreenList(values, defaultValue);
                                setPath(draft, ["video", "resolutions"], next.values);
                                setPath(draft, ["video", "defaultResolution"], next.default);
                            })
                        }
                    />
                </div>
            </div>

            <div className="amd-row">
                <span className="amd-row-k">画幅</span>
                <div className="amd-row-v">
                    <VideoChipOptionSet
                        presets={["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"]}
                        values={Array.isArray(getPath(config, ["video", "ratios"], [])) ? (getPath(config, ["video", "ratios"], []) as string[]) : []}
                        defaultValue={String(getPath(config, ["video", "defaultRatio"], ""))}
                        placeholder="自定义如 3:2"
                        onChange={(values, defaultValue) =>
                            patch((draft) => {
                                const next = buildVideoScreenList(values, defaultValue);
                                setPath(draft, ["video", "ratios"], next.values);
                                setPath(draft, ["video", "defaultRatio"], next.default);
                            })
                        }
                    />
                </div>
            </div>

            <div className="amd-row">
                <span className="amd-row-k">声音与水印</span>
                <div className="amd-row-v">
                    <span className="amd-inline-kv">
                        生成声音
                        <Switch
                            size="small"
                            checked={Boolean(getPath(config, ["video", "generateAudio", "supported"], false))}
                            onChange={(supported) =>
                                patch((draft) => {
                                    setPath(draft, ["video", "generateAudio", "supported"], supported);
                                    if (!supported) setPath(draft, ["video", "generateAudio", "default"], false);
                                })
                            }
                        />
                    </span>
                    {Boolean(getPath(config, ["video", "generateAudio", "supported"], false)) ? (
                        <span className="amd-inline-kv">
                            默认开启
                            <Switch
                                size="small"
                                checked={Boolean(getPath(config, ["video", "generateAudio", "default"], false))}
                                onChange={(def) => patch((draft) => setPath(draft, ["video", "generateAudio", "default"], def))}
                            />
                        </span>
                    ) : null}
                    <span className="amd-sep-dot">·</span>
                    <span className="amd-inline-kv">
                        水印
                        <Switch
                            size="small"
                            checked={Boolean(getPath(config, ["video", "watermark", "supported"], false))}
                            onChange={(supported) =>
                                patch((draft) => {
                                    setPath(draft, ["video", "watermark", "supported"], supported);
                                    if (!supported) setPath(draft, ["video", "watermark", "default"], false);
                                })
                            }
                        />
                    </span>
                    {Boolean(getPath(config, ["video", "watermark", "supported"], false)) ? (
                        <span className="amd-inline-kv">
                            默认开启
                            <Switch
                                size="small"
                                checked={Boolean(getPath(config, ["video", "watermark", "default"], false))}
                                onChange={(def) => patch((draft) => setPath(draft, ["video", "watermark", "default"], def))}
                            />
                        </span>
                    ) : null}
                </div>
            </div>

            <div className="amd-row">
                <span className="amd-row-k">扩展开关</span>
                <div className="amd-row-v">
                    <span className="amd-inline-kv">
                        智能优化提示词
                        <Switch
                            size="small"
                            checked={Boolean(getPath(config, ["video", "promptExtend", "supported"], false))}
                            onChange={(supported) =>
                                patch((draft) => {
                                    setPath(draft, ["video", "promptExtend", "supported"], supported);
                                    if (!supported) setPath(draft, ["video", "promptExtend", "default"], false);
                                })
                            }
                        />
                    </span>
                    {Boolean(getPath(config, ["video", "promptExtend", "supported"], false)) ? (
                        <span className="amd-inline-kv">
                            默认开
                            <Switch
                                size="small"
                                checked={Boolean(getPath(config, ["video", "promptExtend", "default"], false))}
                                onChange={(def) => patch((draft) => setPath(draft, ["video", "promptExtend", "default"], def))}
                            />
                        </span>
                    ) : null}
                    <span className="amd-sep-dot">·</span>
                    <span className="amd-inline-kv">
                        固定镜头
                        <Switch
                            size="small"
                            checked={Boolean(getPath(config, ["video", "cameraFixed", "supported"], false))}
                            onChange={(supported) =>
                                patch((draft) => {
                                    setPath(draft, ["video", "cameraFixed", "supported"], supported);
                                    if (!supported) setPath(draft, ["video", "cameraFixed", "default"], false);
                                })
                            }
                        />
                    </span>
                    <span className="amd-sep-dot">·</span>
                    <span className="amd-inline-kv">
                        返回尾帧
                        <Switch
                            size="small"
                            checked={Boolean(getPath(config, ["video", "returnLastFrame", "supported"], false))}
                            onChange={(supported) =>
                                patch((draft) => {
                                    setPath(draft, ["video", "returnLastFrame", "supported"], supported);
                                    if (!supported) setPath(draft, ["video", "returnLastFrame", "default"], false);
                                })
                            }
                        />
                    </span>
                </div>
            </div>

            <div className="amd-row">
                <span className="amd-row-k">输出格式</span>
                <div className="amd-row-v">
                    <span className="amd-inline-kv">
                        支持格式选择
                        <Switch
                            size="small"
                            checked={Boolean(getPath(config, ["video", "outputFormat", "supported"], false))}
                            onChange={(supported) =>
                                patch((draft) => {
                                    if (!supported) {
                                        setPath(draft, ["video", "outputFormat"], { supported: false, values: [], default: "" });
                                        return;
                                    }
                                    const existing = getPath(draft, ["video", "outputFormat", "values"], []) as string[];
                                    const values = Array.isArray(existing) && existing.length ? existing : ["mp4", "mov"];
                                    const def = String(getPath(draft, ["video", "outputFormat", "default"], "") || values[0]);
                                    setPath(draft, ["video", "outputFormat"], { supported: true, values, default: def });
                                })
                            }
                        />
                    </span>
                    {Boolean(getPath(config, ["video", "outputFormat", "supported"], false)) ? (
                        <>
                            <Input
                                size="small"
                                style={{ width: 140 }}
                                placeholder="如 mp4,mov"
                                value={csv(getPath(config, ["video", "outputFormat", "values"], []))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const values = parseCsv(event.target.value);
                                        setPath(draft, ["video", "outputFormat", "values"], values);
                                        const curDef = String(getPath(draft, ["video", "outputFormat", "default"], ""));
                                        if (values.length && !values.includes(curDef)) {
                                            setPath(draft, ["video", "outputFormat", "default"], values[0]);
                                        }
                                    })
                                }
                            />
                            <Select
                                size="small"
                                style={{ width: 96 }}
                                value={String(getPath(config, ["video", "outputFormat", "default"], "")) || undefined}
                                options={(Array.isArray(getPath(config, ["video", "outputFormat", "values"], [])) ? (getPath(config, ["video", "outputFormat", "values"], []) as string[]) : []).map((v) => ({ label: v.toUpperCase(), value: v }))}
                                onChange={(v) => patch((draft) => setPath(draft, ["video", "outputFormat", "default"], v))}
                            />
                        </>
                    ) : null}
                </div>
            </div>

            {showProcessing ? (
                <div className="amd-row">
                    <span className="amd-row-k">
                        <span>视频处理（增强/深度）</span>
                        <Tooltip title={`帧率 15-120 且不重复（最多 16 个）；深度估计仅支持保持源帧率；源时长上限 ${isDepthOnly ? "深度 600" : "普通 180"} 秒。`}>
                            <span className="amd-tip-icon">?</span>
                        </Tooltip>
                    </span>
                    <div className="amd-row-v">
                        <Select
                            size="small"
                            allowClear
                            placeholder="不启用 processing"
                            style={{ minWidth: 168 }}
                            value={fpsPolicy || undefined}
                            options={[
                                { label: "保持源帧率", value: "keep_source" },
                                { label: "用户选择帧率", value: "user_select", disabled: isDepthOnly },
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
                        {fpsPolicy === "user_select" ? (
                            <Input
                                size="small"
                                style={{ width: 180 }}
                                placeholder="可选帧率，如 24,30,60"
                                value={csv(getPath(config, ["video", "processing", "fpsOptions"], []))}
                                onChange={(event) => patch((draft) => setPath(draft, ["video", "processing", "fpsOptions"], parseIntCsv(event.target.value)))}
                            />
                        ) : null}
                        {getPath(config, ["video", "processing"], null) ? (
                            <InputNumber
                                size="small"
                                min={1}
                                max={maxSourceSeconds}
                                style={{ width: 180 }}
                                placeholder={`源时长上限（秒，最多 ${maxSourceSeconds}）`}
                                value={maxSourceSecondsValue}
                                onChange={(value) =>
                                    patch((draft) => {
                                        const num = Number(value);
                                        setPath(draft, ["video", "processing", "maxSourceSeconds"], Number.isFinite(num) && num > 0 ? num : undefined);
                                    })
                                }
                            />
                        ) : null}
                    </div>
                </div>
            ) : null}

            <div className="amd-row">
                <span className="amd-row-k">协议画面规格</span>
                <div className="amd-row-v">
                    <ProtocolVideoScreenSpec modelKey={modelKey} videoModes={videoModes} videoOutputs={videoOutputs} />
                </div>
            </div>

            {protocol === "autodl-comfyui" || Boolean(getPath(config, ["video", "fixedScreenSpec"], null)) ? (
                <div className="amd-row">
                    <span className="amd-row-k">
                        <span>固定画面规格</span>
                        <Tooltip title="AutoDL 等协议用完整分辨率标签表达横竖；准入会清空 size 并钉住 vquality。">
                            <span className="amd-tip-icon">?</span>
                        </Tooltip>
                    </span>
                    <div className="amd-row-v">
                        <Space wrap>
                            <Input
                                size="small"
                                style={{ width: 160 }}
                                placeholder="分辨率，逗号分隔"
                                value={csv(getPath(config, ["video", "fixedScreenSpec", "resolutions"], []))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(parseCsv(event.target.value), getPath(draft, ["video", "fixedScreenSpec", "defaultResolution"]));
                                        setPath(draft, ["video", "fixedScreenSpec", "resolutions"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultResolution"], next.default);
                                        if (!next.values.length && !String(getPath(draft, ["video", "fixedScreenSpec", "defaultRatio"], "")).trim() && !(Array.isArray(getPath(draft, ["video", "fixedScreenSpec", "ratios"], [])) && (getPath(draft, ["video", "fixedScreenSpec", "ratios"], []) as string[]).length)) {
                                            setPath(draft, ["video", "fixedScreenSpec"], undefined);
                                        }
                                    })
                                }
                            />
                            <Input
                                size="small"
                                style={{ width: 120 }}
                                placeholder="默认分辨率"
                                value={String(getPath(config, ["video", "fixedScreenSpec", "defaultResolution"], ""))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(getPath(draft, ["video", "fixedScreenSpec", "resolutions"]), event.target.value);
                                        setPath(draft, ["video", "fixedScreenSpec", "resolutions"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultResolution"], next.default);
                                    })
                                }
                            />
                            <Input
                                size="small"
                                style={{ width: 160 }}
                                placeholder="画幅，逗号分隔"
                                value={csv(getPath(config, ["video", "fixedScreenSpec", "ratios"], []))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(parseCsv(event.target.value), getPath(draft, ["video", "fixedScreenSpec", "defaultRatio"]));
                                        setPath(draft, ["video", "fixedScreenSpec", "ratios"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultRatio"], next.default);
                                    })
                                }
                            />
                            <Input
                                size="small"
                                style={{ width: 120 }}
                                placeholder="默认画幅"
                                value={String(getPath(config, ["video", "fixedScreenSpec", "defaultRatio"], ""))}
                                onChange={(event) =>
                                    patch((draft) => {
                                        const next = buildVideoScreenList(getPath(draft, ["video", "fixedScreenSpec", "ratios"]), event.target.value);
                                        setPath(draft, ["video", "fixedScreenSpec", "ratios"], next.values);
                                        setPath(draft, ["video", "fixedScreenSpec", "defaultRatio"], next.default);
                                    })
                                }
                            />
                        </Space>
                    </div>
                </div>
            ) : null}

            {getPath(config, ["video", "draft"], null) ? (
                <div className="amd-row">
                    <span className="amd-row-k">样片</span>
                    <div className="amd-row-v">
                        <Space wrap size={6}>
                            <Typography.Text>
                                预览 {String(getPath(config, ["video", "draft", "resolution"], ""))}，成片{" "}
                                {Array.isArray(getPath(config, ["video", "draft", "finalResolutions"], []))
                                    ? (getPath(config, ["video", "draft", "finalResolutions"], []) as string[]).join(" / ")
                                    : ""}
                            </Typography.Text>
                            {Boolean(getPath(config, ["video", "draft", "referenceOnly"], false)) ? (
                                <Tag color="cyan" className="!m-0">
                                    支持仅参考素材生样片
                                </Tag>
                            ) : null}
                        </Space>
                    </div>
                </div>
            ) : null}
        </div>
    );
}

/** 视频分辨率/画幅可勾选+星标设默认+自定义添加控件。 */
function VideoChipOptionSet({
    presets,
    values,
    defaultValue,
    placeholder,
    onChange,
}: {
    presets: string[];
    values: string[];
    defaultValue: string;
    placeholder: string;
    onChange: (nextValues: string[], nextDefault: string) => void;
}) {
    const [draft, setDraft] = useState("");
    const allOptions = Array.from(new Set([...presets, ...values]));
    const toggle = (item: string) => {
        const exists = values.includes(item);
        const next = exists ? values.filter((v) => v !== item) : [...values, item];
        const nextDefault = next.includes(defaultValue) ? defaultValue : next[0] || "";
        onChange(next, nextDefault);
    };
    const addCustom = () => {
        const cleaned = draft.trim();
        if (!cleaned) return;
        const next = values.includes(cleaned) ? values : [...values, cleaned];
        onChange(next, defaultValue || cleaned);
        setDraft("");
    };
    return (
        <div className="space-y-2">
            <div className="flex flex-wrap gap-1.5">
                {allOptions.map((item) => {
                    const checked = values.includes(item);
                    const isDefault = checked && defaultValue === item;
                    return (
                        <div key={item} className="flex items-center gap-1 rounded-md border border-[var(--amd-border-strong)] px-2 py-0.5">
                            <Checkbox checked={checked} onChange={() => toggle(item)}>
                                {item}
                            </Checkbox>
                            {checked ? (
                                <button
                                    type="button"
                                    className="shrink-0 p-0.5"
                                    aria-label={`设 ${item} 为默认`}
                                    aria-pressed={isDefault}
                                    onClick={() => !isDefault && onChange(values, item)}
                                >
                                    <Star size={13} className={isDefault ? "fill-current text-amber-500" : "opacity-40"} />
                                </button>
                            ) : null}
                        </div>
                    );
                })}
            </div>
            <Space.Compact size="small" className="max-w-xs">
                <Input
                    value={draft}
                    placeholder={placeholder}
                    onChange={(event) => setDraft(event.target.value)}
                    onPressEnter={(event) => {
                        event.preventDefault();
                        addCustom();
                    }}
                />
                <Button onClick={addCustom}>添加</Button>
            </Space.Compact>
        </div>
    );
}
