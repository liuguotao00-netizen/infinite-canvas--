import { useEffect, useState } from "react";
import { Slider, Tooltip } from "antd";
import { Camera, RotateCcw, Send, X } from "lucide-react";

import { canvasGlassFrostedSurface, CANVAS_GLASS_FROSTED_CLASS } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import {
    ANGLE_ROTATE_MAX,
    ANGLE_ROTATE_MIN,
    ANGLE_TILT_MAX,
    ANGLE_TILT_MIN,
    CanvasAngleScene,
    type CanvasAngleSceneMode,
} from "./canvas-angle-scene";

export type CanvasImageAngleParams = {
    horizontalAngle: number;
    pitchAngle: number;
    cameraDistance: number;
    wideAngle: boolean;
};

type AnglePresetId = "front" | "left" | "right" | "back" | "top" | "bottom";

export const ANGLE_DEFAULT_PARAMS: CanvasImageAngleParams = {
    horizontalAngle: 45,
    pitchAngle: 0,
    cameraDistance: 4.8,
    wideAngle: false,
};

const ANGLE_PRESETS: ReadonlyArray<{
    id: AnglePresetId;
    label: string;
    horizontalAngle: number;
    pitchAngle: number;
}> = [
    { id: "front", label: "正面", horizontalAngle: 0, pitchAngle: 0 },
    { id: "left", label: "左侧", horizontalAngle: -90, pitchAngle: 0 },
    { id: "right", label: "右侧", horizontalAngle: 90, pitchAngle: 0 },
    { id: "back", label: "背面", horizontalAngle: 180, pitchAngle: 0 },
    { id: "top", label: "俯拍", horizontalAngle: 0, pitchAngle: 60 },
    { id: "bottom", label: "仰拍", horizontalAngle: 0, pitchAngle: -60 },
];

function angleDistanceLabel(value: number) {
    if (value <= 3) return "近景";
    if (value >= 7) return "全景";
    return "中景";
}

/**
 * AI 多角度交互式 3D 视角球与天空盒无暗罩悬浮面板（硬切去除旧居中 Modal 双轨）：
 * 配合 `CanvasFloatingToolOverlay` 锚定在目标节点旁，支持标题栏拖拽与画布视野同步观察。
 */
export function CanvasNodeAnglePanel({
    dataUrl,
    onClose,
    onConfirm,
}: {
    dataUrl: string;
    onClose: () => void;
    onConfirm: (params: CanvasImageAngleParams) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const [params, setParams] = useState<CanvasImageAngleParams>(ANGLE_DEFAULT_PARAMS);
    const [mode, setMode] = useState<CanvasAngleSceneMode>("camera");

    useEffect(() => {
        setParams(ANGLE_DEFAULT_PARAMS);
        setMode("camera");
    }, [dataUrl]);

    const update = <Key extends keyof CanvasImageAngleParams>(key: Key, value: CanvasImageAngleParams[Key]) =>
        setParams((current) => ({ ...current, [key]: value }));

    const activePreset = ANGLE_PRESETS.find(
        (preset) => preset.horizontalAngle === params.horizontalAngle && preset.pitchAngle === params.pitchAngle,
    );
    const viewLabel = activePreset?.label || "自定义";

    return (
        <div
            className={`canvas-angle-panel overflow-hidden rounded-2xl border text-foreground ${CANVAS_GLASS_FROSTED_CLASS}`}
            style={canvasGlassFrostedSurface(colorTheme)}
            data-canvas-no-zoom
        >
            <div
                data-floating-drag-handle
                className="flex h-12 cursor-grab select-none items-center gap-2 border-b border-border px-3 active:cursor-grabbing"
                title="拖动移动面板"
            >
                <span className="grid size-7 shrink-0 place-items-center rounded-md bg-muted">
                    <Camera className="size-3.5" />
                </span>
                <h2 className="m-0 min-w-0 truncate text-sm font-semibold leading-tight">多角度编辑器</h2>
                <span className="min-w-0 flex-1" />
                <Tooltip title="关闭 (Esc)">
                    <button
                        type="button"
                        aria-label="关闭多角度编辑器"
                        className="grid size-7 cursor-pointer place-items-center rounded-full transition hover:bg-muted"
                        onClick={onClose}
                    >
                        <X className="size-3.5" />
                    </button>
                </Tooltip>
            </div>

            <div className="flex h-10 items-center gap-1.5 overflow-x-auto border-b border-border px-3 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
                <button type="button" aria-pressed={!activePreset} className="canvas-angle-tab">
                    自定义
                </button>
                {ANGLE_PRESETS.map((preset) => (
                    <button
                        key={preset.id}
                        type="button"
                        aria-pressed={activePreset?.id === preset.id}
                        className="canvas-angle-tab"
                        onClick={() =>
                            setParams((current) => ({
                                ...current,
                                horizontalAngle: preset.horizontalAngle,
                                pitchAngle: preset.pitchAngle,
                            }))
                        }
                    >
                        {preset.label}
                    </button>
                ))}
            </div>

            <div className="canvas-angle-body">
                <div className="canvas-angle-stage">
                    <CanvasAngleScene
                        mode={mode}
                        rotate={params.horizontalAngle}
                        tilt={params.pitchAngle}
                        distance={params.cameraDistance}
                        imageSrc={dataUrl}
                        onRotateChange={(value) => update("horizontalAngle", value)}
                        onTiltChange={(value) => update("pitchAngle", value)}
                    />
                </div>

                <div className="flex min-w-0 flex-col justify-between gap-3 rounded-xl border border-border bg-muted/40 p-3">
                    <div className="space-y-2.5">
                        <AngleSeg
                            value={mode}
                            options={[
                                { label: "摄像头轨道球", value: "camera" },
                                { label: "天空盒", value: "skybox" },
                            ]}
                            onChange={(value) => setMode(value as CanvasAngleSceneMode)}
                        />
                        <div className="text-[11px] font-medium text-muted-foreground">常用角度</div>
                        <div className="grid grid-cols-2 gap-1.5">
                            {ANGLE_PRESETS.map((preset) => (
                                <button
                                    key={preset.id}
                                    type="button"
                                    className="canvas-angle-preset"
                                    aria-pressed={activePreset?.id === preset.id}
                                    onClick={() =>
                                        setParams((current) => ({
                                            ...current,
                                            horizontalAngle: preset.horizontalAngle,
                                            pitchAngle: preset.pitchAngle,
                                        }))
                                    }
                                >
                                    {preset.label}
                                </button>
                            ))}
                        </div>
                    </div>

                    <div className="space-y-2">
                        <AngleSlider
                            label="水平环绕"
                            value={params.horizontalAngle}
                            min={ANGLE_ROTATE_MIN}
                            max={ANGLE_ROTATE_MAX}
                            suffix="°"
                            onChange={(value) => update("horizontalAngle", value)}
                        />
                        <AngleSlider
                            label="垂直俯仰"
                            value={params.pitchAngle}
                            min={ANGLE_TILT_MIN}
                            max={ANGLE_TILT_MAX}
                            suffix="°"
                            onChange={(value) => update("pitchAngle", value)}
                        />
                        <AngleSlider
                            label="景别缩放"
                            value={params.cameraDistance}
                            min={1}
                            max={10}
                            step={0.1}
                            suffix={angleDistanceLabel(params.cameraDistance)}
                            onChange={(value) => update("cameraDistance", value)}
                        />
                        <div className="grid h-8 grid-cols-[62px_minmax(0,1fr)] items-center gap-2">
                            <span className="text-[11px] font-medium text-muted-foreground">镜头</span>
                            <AngleSeg
                                value={params.wideAngle ? "wide" : "standard"}
                                options={[
                                    { label: "标准", value: "standard" },
                                    { label: "广角", value: "wide" },
                                ]}
                                onChange={(value) => update("wideAngle", value === "wide")}
                            />
                        </div>
                    </div>
                </div>
            </div>

            <div className="flex h-12 items-center gap-2 border-t border-border px-3">
                <span className="text-xs text-muted-foreground">当前视角</span>
                <span className="text-xs font-semibold">{viewLabel}</span>
                <span className="text-xs text-muted-foreground">
                    {params.horizontalAngle}° / {params.pitchAngle}° · {params.cameraDistance.toFixed(1)}{" "}
                    {angleDistanceLabel(params.cameraDistance)}
                </span>
                <span className="flex-1" />
                <button
                    type="button"
                    className="flex h-8 cursor-pointer items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium transition hover:bg-muted"
                    onClick={() => setParams(ANGLE_DEFAULT_PARAMS)}
                >
                    <RotateCcw className="size-3.5" />
                    重置
                </button>
                <button
                    type="button"
                    className="flex h-8 cursor-pointer items-center gap-1.5 rounded-lg bg-primary px-3.5 text-xs font-semibold text-primary-foreground transition hover:opacity-90"
                    onClick={() => onConfirm(params)}
                >
                    <Send className="size-3.5" />
                    生成新角度
                </button>
            </div>
        </div>
    );
}

function AngleSeg({
    value,
    options,
    onChange,
}: {
    value: string;
    options: { label: string; value: string }[];
    onChange: (value: string) => void;
}) {
    return (
        <div className="canvas-angle-seg">
            {options.map((option) => (
                <button key={option.value} type="button" aria-pressed={value === option.value} onClick={() => onChange(option.value)}>
                    {option.label}
                </button>
            ))}
        </div>
    );
}

function AngleSlider({
    label,
    value,
    min,
    max,
    step = 1,
    suffix,
    onChange,
}: {
    label: string;
    value: number;
    min: number;
    max: number;
    step?: number;
    suffix: string;
    onChange: (value: number) => void;
}) {
    return (
        <div className="grid h-8 grid-cols-[62px_minmax(0,1fr)_64px] items-center gap-2">
            <span className="text-[11px] font-medium text-muted-foreground">{label}</span>
            <Slider className="canvas-angle-slider m-0" min={min} max={max} step={step} value={value} tooltip={{ open: false }} onChange={onChange} />
            <span className="text-right text-[11px] font-semibold tabular-nums">
                {Number.isInteger(value) ? value : value.toFixed(1)}
                {suffix.startsWith("°") ? suffix : ` ${suffix}`}
            </span>
        </div>
    );
}
