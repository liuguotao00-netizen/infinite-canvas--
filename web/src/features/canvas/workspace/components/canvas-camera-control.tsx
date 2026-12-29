import { useMemo, useState, type ReactNode } from "react";
import { Camera, ChevronDown, ChevronUp, Copy, RotateCcw, X } from "lucide-react";
import { App, Button, Modal, Switch, Tooltip } from "antd";

import {
    CANVAS_GLASS_BACKDROP_CLASS,
    canvasThemes,
    type CanvasColorTheme,
    type CanvasTheme,
} from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CameraControlOptions } from "@/shared/types/canvas";
import {
    APERTURES,
    APERTURE_META,
    CAMERA_PROFILES,
    DEFAULT_CAMERA_CONTROL,
    FOCAL_LENGTHS,
    FOCAL_LENGTH_META,
    LENS_PROFILES,
    buildCameraPrompt,
    normalizeCameraControl,
    type CameraProfile,
    type LensProfile,
} from "../utils/canvas-camera";

type CanvasCameraControlProps = {
    value?: CameraControlOptions;
    onChange: (value: CameraControlOptions) => void;
    buttonClassName?: string;
    iconOnly?: boolean;
};

type CanvasCameraControlPanelProps = {
    initialValue: CameraControlOptions;
    colorTheme: CanvasColorTheme;
    theme: CanvasTheme;
    onClose: () => void;
    onApply: (value: CameraControlOptions) => void;
};

const CAMERA_IDS = CAMERA_PROFILES.map((item) => item.id);
const LENS_IDS = LENS_PROFILES.map((item) => item.id);

/**
 * 画布摄像机控制入口：采用居中 Modal + 草稿确认事务模式，
 * 不依赖触发按钮所处的 DOM 子树（兼容图片浮动面板与 Config 节点），
 * 仅在点击「应用」时向外部提交单次变更，避免调节过程污染画布撤销栈。
 */
export function CanvasCameraControl({ value, onChange, buttonClassName, iconOnly = false }: CanvasCameraControlProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [open, setOpen] = useState(false);
    // 每次打开递增会话键，即使在关闭过渡动画尚未结束时快速重开也能干净重置草稿。
    const [openSession, setOpenSession] = useState(0);

    const handleOpen = () => {
        setOpenSession((current) => current + 1);
        setOpen(true);
    };

    const triggerButton = (
        <Button
            type="text"
            icon={<Camera className={iconOnly ? "size-3.5" : "size-4"} />}
            className={
                buttonClassName ||
                (iconOnly
                    ? "!h-8 !w-8 !min-w-8 shrink-0 !rounded-full !bg-transparent !p-0"
                    : "!h-10 !min-w-[92px] !justify-start !rounded-full !px-3")
            }
            style={
                iconOnly
                    ? {
                          color: value?.enabled ? theme.toolbar.activeText : theme.node.text,
                          background: value?.enabled ? theme.toolbar.activeBg : "transparent",
                      }
                    : {
                          background: value?.enabled ? theme.toolbar.activeBg : theme.node.fill,
                          borderColor: value?.enabled ? theme.node.activeStroke : theme.node.stroke,
                          color: value?.enabled ? theme.toolbar.activeText : theme.node.text,
                      }
            }
            aria-expanded={open}
            aria-label="摄像机"
            onClick={handleOpen}
        >
            {iconOnly ? null : "摄像机"}
        </Button>
    );

    return (
        <>
            <span
                className="inline-flex min-w-0"
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                {iconOnly ? <Tooltip title="摄像机">{triggerButton}</Tooltip> : triggerButton}
            </span>

            <Modal
                open={open}
                centered
                footer={null}
                closable={false}
                width={780}
                destroyOnHidden
                onCancel={() => setOpen(false)}
                styles={{
                    container: {
                        padding: 0,
                        background: "transparent",
                        boxShadow: "none",
                        borderRadius: 18,
                        overflow: "hidden",
                    },
                    body: { padding: 0 },
                }}
            >
                <CanvasCameraControlPanel
                    key={openSession}
                    initialValue={normalizeCameraControl(value)}
                    colorTheme={colorTheme}
                    theme={theme}
                    onClose={() => setOpen(false)}
                    onApply={(next) => {
                        onChange(next);
                        setOpen(false);
                    }}
                />
            </Modal>
        </>
    );
}

/** 居中 Modal 内部纯草稿面板：编辑、重置、复制与开关切换均仅作用于本地 draft，点击「应用」才落盘。 */
function CanvasCameraControlPanel({
    initialValue,
    colorTheme,
    theme,
    onClose,
    onApply,
}: CanvasCameraControlPanelProps) {
    const { message } = App.useApp();
    const [draft, setDraft] = useState<CameraControlOptions>(() => initialValue);

    const camera = CAMERA_PROFILES.find((item) => item.id === draft.camera) || CAMERA_PROFILES[0];
    const lens = LENS_PROFILES.find((item) => item.id === draft.lens) || LENS_PROFILES[0];
    const focalMeta = FOCAL_LENGTH_META[draft.focalLength];
    const apertureMeta = APERTURE_META[draft.aperture];

    const summary = useMemo(
        () => `${camera.zhName} · ${lens.zhName} · ${draft.focalLength}mm · f/${draft.aperture}`,
        [camera.zhName, lens.zhName, draft.focalLength, draft.aperture],
    );

    const updateDraft = (patch: Partial<CameraControlOptions>) => {
        setDraft((current) => ({ ...current, ...patch }));
    };

    const handleReset = () => {
        setDraft((current) => ({
            ...DEFAULT_CAMERA_CONTROL,
            enabled: current.enabled,
        }));
    };

    const handleCopyPrompt = async () => {
        let prompt = "";
        try {
            prompt = buildCameraPrompt(draft).trim();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "生成摄影提示词失败");
            return;
        }
        if (!prompt) {
            message.warning("当前无可复制的摄影提示词");
            return;
        }
        if (typeof navigator === "undefined" || !navigator.clipboard?.writeText) {
            message.warning("当前环境不支持剪贴板写入，请手动复制");
            return;
        }
        try {
            await navigator.clipboard.writeText(prompt);
            message.success("已复制摄影提示词");
        } catch {
            message.warning("复制失败，请检查剪贴板权限");
        }
    };

    return (
        <div
            data-canvas-no-zoom
            className={`w-full overflow-hidden rounded-[18px] border ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{
                background: theme.toolbar.panel,
                borderColor: theme.toolbar.border,
                color: theme.node.text,
                boxShadow: colorTheme === "dark" ? "0 24px 64px rgba(0, 0, 0, 0.56)" : "0 20px 56px rgba(24, 24, 27, 0.16)",
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
            onClick={(event) => event.stopPropagation()}
        >
            {/* 顶栏 */}
            <div className="flex items-center justify-between gap-3 border-b px-5 py-4" style={{ borderColor: theme.toolbar.border }}>
                <div className="min-w-0">
                    <h2 className="text-base font-semibold leading-tight" style={{ color: theme.node.text }}>
                        摄像机控制
                    </h2>
                    <p className="mt-1 truncate text-xs" style={{ color: theme.node.muted }}>
                        为当前图片生成设置镜头、焦距与光圈
                    </p>
                </div>
                <button
                    type="button"
                    className="grid size-8 shrink-0 cursor-pointer place-items-center rounded-lg transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                    style={{ color: theme.node.muted }}
                    aria-label="关闭"
                    title="关闭"
                    onClick={onClose}
                >
                    <X className="size-4" />
                </button>
            </div>

            {/* 四列参数卡片（首尾循环切换） */}
            <div className="px-5 py-5">
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                    <SettingColumn
                        theme={theme}
                        label="相机"
                        tooltipTitle={`${camera.zhName} · ${camera.label}`}
                        tooltipDesc={camera.description}
                        tooltipUseCase={camera.useCase}
                        visual={<CameraVisual profile={camera} />}
                        caption={camera.zhName}
                        onPrevious={() => updateDraft({ camera: cycleValue(CAMERA_IDS, draft.camera, -1) })}
                        onNext={() => updateDraft({ camera: cycleValue(CAMERA_IDS, draft.camera, 1) })}
                    />
                    <SettingColumn
                        theme={theme}
                        label="镜头"
                        tooltipTitle={`${lens.zhName} · ${lens.label}`}
                        tooltipDesc={lens.description}
                        tooltipUseCase={lens.useCase}
                        visual={<LensVisual profile={lens} />}
                        caption={lens.zhName}
                        onPrevious={() => updateDraft({ lens: cycleValue(LENS_IDS, draft.lens, -1) })}
                        onNext={() => updateDraft({ lens: cycleValue(LENS_IDS, draft.lens, 1) })}
                    />
                    <SettingColumn
                        theme={theme}
                        label="焦距"
                        tooltipTitle={`${draft.focalLength}mm · ${focalMeta?.zhName || ""}`}
                        tooltipDesc={focalMeta?.description}
                        tooltipUseCase={focalMeta?.useCase}
                        badge={focalMeta?.zhName}
                        visual={
                            <div className="flex flex-col items-center">
                                <div className="text-4xl font-light leading-none tabular-nums" style={{ color: theme.node.text }}>
                                    {draft.focalLength}
                                </div>
                                <div className="mt-1.5 text-xs tracking-wider" style={{ color: theme.node.faint }}>
                                    mm
                                </div>
                            </div>
                        }
                        caption={focalMeta?.zhName || `${draft.focalLength}mm`}
                        onPrevious={() => updateDraft({ focalLength: cycleValue(FOCAL_LENGTHS, draft.focalLength, -1) })}
                        onNext={() => updateDraft({ focalLength: cycleValue(FOCAL_LENGTHS, draft.focalLength, 1) })}
                    />
                    <SettingColumn
                        theme={theme}
                        label="光圈"
                        tooltipTitle={`f/${draft.aperture} · ${apertureMeta?.zhName || ""}`}
                        tooltipDesc={apertureMeta?.description}
                        tooltipUseCase={apertureMeta?.useCase}
                        badge={apertureMeta?.zhName}
                        visual={
                            <div className="flex flex-col items-center">
                                <div className="flex items-baseline tabular-nums">
                                    <span className="text-xl font-light" style={{ color: theme.node.muted }}>
                                        f/
                                    </span>
                                    <span className="text-4xl font-light leading-none" style={{ color: theme.node.text }}>
                                        {draft.aperture}
                                    </span>
                                </div>
                                <div className="mt-1.5 text-xs tracking-wider" style={{ color: theme.node.faint }}>
                                    aperture
                                </div>
                            </div>
                        }
                        caption={apertureMeta?.zhName || `f/${draft.aperture}`}
                        onPrevious={() => updateDraft({ aperture: cycleValue(APERTURES, draft.aperture, -1) })}
                        onNext={() => updateDraft({ aperture: cycleValue(APERTURES, draft.aperture, 1) })}
                    />
                </div>

                {/* 当前配置摘要栏 */}
                <div
                    className="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-xl border px-4 py-2.5"
                    style={{
                        background: theme.node.fill,
                        borderColor: theme.node.stroke,
                    }}
                >
                    <div className="min-w-0">
                        <div className="text-[11px] font-medium tracking-wide" style={{ color: theme.node.faint }}>
                            当前配置
                        </div>
                        <div
                            data-testid="camera-control-summary"
                            className="mt-0.5 truncate text-xs font-medium"
                            style={{ color: theme.node.text }}
                        >
                            {summary}
                        </div>
                    </div>
                    <span
                        className="shrink-0 rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                        style={{
                            background: draft.enabled ? theme.toolbar.activeBg : theme.toolbar.itemHover,
                            color: draft.enabled ? theme.toolbar.activeText : theme.node.muted,
                        }}
                    >
                        {draft.enabled ? "生图时生效" : "未启用 · 保留参数"}
                    </span>
                </div>
            </div>

            {/* 底栏动作条 */}
            <div
                className="flex flex-wrap items-center gap-2 border-t px-5 py-3"
                style={{ borderColor: theme.toolbar.border }}
            >
                <Button
                    type="text"
                    size="small"
                    icon={<RotateCcw className="size-3.5" />}
                    style={{ color: theme.node.muted }}
                    onClick={handleReset}
                >
                    重置参数
                </Button>

                <span className="flex-1" />

                <Tooltip title="复制当前摄影提示词">
                    <Button
                        type="text"
                        size="small"
                        icon={<Copy className="size-3.5" />}
                        style={{ color: theme.node.text }}
                        onClick={() => void handleCopyPrompt()}
                    >
                        复制提示词
                    </Button>
                </Tooltip>

                {/* 关闭开关仅切换 enabled，保留四项摄影参数，便于再次启用时无损恢复 */}
                <div className="mx-1 flex items-center gap-2">
                    <span
                        className="text-xs font-medium"
                        style={{ color: draft.enabled ? theme.node.text : theme.node.muted }}
                    >
                        {draft.enabled ? "开启" : "关闭"}
                    </span>
                    <Switch
                        size="small"
                        checked={draft.enabled}
                        aria-label="摄像机控制"
                        onChange={(enabled) => updateDraft({ enabled })}
                    />
                </div>

                <Button type="primary" size="middle" icon={<Camera className="size-3.5" />} onClick={() => onApply(draft)}>
                    应用
                </Button>
            </div>
        </div>
    );
}

type SettingColumnProps = {
    theme: CanvasTheme;
    label: string;
    tooltipTitle: string;
    tooltipDesc?: string;
    tooltipUseCase?: string;
    badge?: ReactNode;
    visual: ReactNode;
    caption: string;
    onPrevious: () => void;
    onNext: () => void;
};

function SettingColumn({
    theme,
    label,
    tooltipTitle,
    tooltipDesc,
    tooltipUseCase,
    badge,
    visual,
    caption,
    onPrevious,
    onNext,
}: SettingColumnProps) {
    const tooltip = (
        <div className="max-w-64">
            <div className="text-xs font-semibold">{tooltipTitle}</div>
            {tooltipDesc ? <div className="mt-1 text-xs leading-5 opacity-80">{tooltipDesc}</div> : null}
            {tooltipUseCase ? (
                <div className="mt-2 rounded px-2 py-1 text-xs opacity-75" style={{ background: theme.toolbar.itemHover }}>
                    使用场景：{tooltipUseCase}
                </div>
            ) : null}
        </div>
    );

    return (
        <div className="flex min-w-0 flex-col items-center gap-1.5">
            <Button
                type="text"
                className="group !h-7 !w-full !p-0 hover:!bg-transparent"
                style={{ color: theme.node.faint }}
                icon={
                    <ChevronUp className="h-5 w-8 rounded-md p-0.5 transition-colors group-hover:bg-black/5 dark:group-hover:bg-white/10" />
                }
                aria-label={`上一项${label}`}
                title={`上一项${label}`}
                onClick={onPrevious}
            />
            <Tooltip
                title={tooltip}
                mouseEnterDelay={0.6}
                color={theme.node.panel}
                styles={{
                    container: {
                        color: theme.node.text,
                        border: `1px solid ${theme.node.stroke}`,
                    },
                }}
            >
                <div
                    className="relative flex h-[144px] w-full min-w-0 cursor-help flex-col items-center justify-between rounded-2xl border px-3 py-2.5 transition-colors"
                    style={{
                        background: theme.node.fill,
                        borderColor: theme.node.stroke,
                    }}
                >
                    <span className="text-xs font-medium" style={{ color: theme.node.muted }}>
                        {label}
                    </span>
                    <div className="flex w-full flex-1 items-center justify-center">{visual}</div>
                    {badge ? (
                        <span
                            className="absolute right-2 top-2 rounded-md px-1.5 py-0.5 text-[11px] font-medium"
                            style={{
                                background: theme.toolbar.activeBg,
                                color: theme.toolbar.activeText,
                            }}
                        >
                            {badge}
                        </span>
                    ) : null}
                </div>
            </Tooltip>
            <Button
                type="text"
                className="group !h-7 !w-full !p-0 hover:!bg-transparent"
                style={{ color: theme.node.faint }}
                icon={
                    <ChevronDown className="h-5 w-8 rounded-md p-0.5 transition-colors group-hover:bg-black/5 dark:group-hover:bg-white/10" />
                }
                aria-label={`下一项${label}`}
                title={`下一项${label}`}
                onClick={onNext}
            />
            <span className="max-w-full truncate text-center text-xs" style={{ color: theme.node.muted }}>
                {caption}
            </span>
        </div>
    );
}

function CameraVisual({ profile }: { profile: CameraProfile }) {
    const body = profile.bodyColor;
    const accent = profile.accentColor;
    const svg = (children: ReactNode) => (
        <svg viewBox="0 0 72 52" className="h-16 w-full" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            {children}
        </svg>
    );

    switch (profile.id) {
        case "panavision_dxl2":
            return svg(
                <>
                    <rect x="18" y="8" width="30" height="32" rx="3" fill={body} stroke={accent} strokeWidth="1.2" />
                    <rect x="10" y="12" width="12" height="24" rx="2" fill="#1b1b1b" stroke={accent} />
                    <rect x="48" y="14" width="16" height="20" rx="2" fill="#222" stroke={accent} />
                    <circle cx="56" cy="24" r="6" fill="#09090b" stroke={accent} />
                    <rect x="26" y="3" width="14" height="6" rx="1" fill={body} />
                    <rect x="20" y="42" width="26" height="4" rx="1" fill={accent} opacity="0.6" />
                </>,
            );
        case "arri_alexa_mini_lf":
            return svg(
                <>
                    <rect x="14" y="12" width="38" height="28" rx="4" fill={body} stroke={accent} />
                    <circle cx="52" cy="26" r="10" fill="#111" stroke={accent} strokeWidth="1.2" />
                    <circle cx="52" cy="26" r="6" fill="#2b2b2b" stroke="#71717a" />
                    <rect x="20" y="6" width="18" height="8" rx="1.5" fill={body} />
                    <rect x="18" y="18" width="8" height="6" rx="1" fill={accent} opacity="0.3" />
                </>,
            );
        case "red_komodo_6k":
        case "red_v_raptor_8k": {
            const raptor = profile.id === "red_v_raptor_8k";
            return svg(
                <>
                    <rect x="18" y="14" width={raptor ? 32 : 28} height="26" rx="2" fill={body} stroke={accent} />
                    <circle cx={raptor ? 50 : 46} cy="27" r="9" fill="#09090b" stroke={accent} />
                    <circle cx={raptor ? 50 : 46} cy="27" r="5" fill="#18181b" stroke="#71717a" />
                    <rect x="20" y="8" width="8" height="7" rx="1" fill={accent} opacity="0.85" />
                    <text x="22" y="36" fontSize="6" fill="#ffffff" fontWeight="bold">
                        RED
                    </text>
                </>,
            );
        }
        case "sony_venice_2":
        case "sony_fx6":
            return svg(
                <>
                    <rect x="14" y="14" width="36" height="26" rx="3" fill={body} stroke={accent} />
                    <circle cx="52" cy="27" r="9" fill="#09090b" stroke={accent} />
                    <rect x="16" y="18" width="6" height="6" rx="1" fill={accent} opacity="0.5" />
                    <rect x="22" y="8" width="16" height="8" rx="1.5" fill={body} />
                    <text x="22" y="36" fontSize="5.5" fill="#d4d4d8">
                        SONY
                    </text>
                </>,
            );
        case "blackmagic_ursa_12k":
            return svg(
                <>
                    <rect x="16" y="12" width="32" height="28" rx="2" fill={body} stroke={accent} />
                    <circle cx="50" cy="26" r="10" fill="#09090b" stroke={accent} />
                    <circle cx="50" cy="26" r="6" fill="#18181b" stroke="#71717a" />
                    <rect x="24" y="5" width="12" height="8" rx="1" fill={body} />
                    <text x="18" y="35" fontSize="5" fill={accent} fontWeight="bold">
                        URSA
                    </text>
                </>,
            );
        case "canon_c500_mk2":
            return svg(
                <>
                    <rect x="16" y="12" width="34" height="28" rx="3" fill={body} stroke={accent} />
                    <circle cx="50" cy="26" r="9" fill="#09090b" stroke={accent} />
                    <rect x="18" y="16" width="10" height="5" rx="1" fill={accent} opacity="0.7" />
                    <text x="20" y="36" fontSize="5.5" fill="#e4e4e7">
                        Canon
                    </text>
                </>,
            );
        default:
            return svg(
                <>
                    <rect x="16" y="14" width="36" height="26" rx="3" fill={body} stroke={accent} />
                    <circle cx="52" cy="27" r="9" fill="#09090b" stroke={accent} />
                </>,
            );
    }
}

function LensVisual({ profile }: { profile: LensProfile }) {
    const rings = profile.id.startsWith("anamorphic") ? 4 : 3;
    return (
        <svg viewBox="0 0 88 56" className="h-16 w-full" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <rect x="8" y="17" width="68" height="24" rx="5" fill={profile.lensColor} stroke="#52525b" />
            {Array.from({ length: rings }).map((_, index) => (
                <rect key={index} x={18 + index * 14} y="17" width="5" height="24" fill={profile.ringColor} opacity="0.65" />
            ))}
            <circle cx="72" cy="29" r="10" fill="#09090b" stroke={profile.ringColor} strokeWidth="2" />
            <circle cx="72" cy="29" r="5" fill="#27272a" stroke="#71717a" />
            {profile.id.startsWith("anamorphic") ? (
                <ellipse cx="72" cy="29" rx="10" ry="4" fill="none" stroke={profile.ringColor} opacity="0.75" />
            ) : null}
        </svg>
    );
}

/** 首尾循环切换枚举项：到头回尾、到尾回头。 */
function cycleValue<T>(values: readonly T[], value: T, direction: -1 | 1): T {
    const index = values.indexOf(value);
    const base = index >= 0 ? index : 0;
    return values[(base + direction + values.length) % values.length];
}
