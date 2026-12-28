import { useState, type CSSProperties } from "react";
import { Images, Plus, Upload } from "lucide-react";
import { Popover } from "antd";

import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType } from "@/shared/types/canvas";
import { CANVAS_CREATABLE_NODE_SPECS } from "@/features/canvas/editor/node-registry";
import { ConnectionCreateOption } from "./canvas-node-create-menus";
import { getCanvasNodeIcon } from "./canvas-node-icons";

export function CanvasFreeformEmptyState({
    onCreate,
    onUpload,
    onOpenAssetLibrary,
}: {
    onCreate: (type: CanvasNodeType) => void;
    onUpload: () => void;
    onOpenAssetLibrary: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const [createOpen, setCreateOpen] = useState(false);

    const pick = (run: () => void) => () => {
        setCreateOpen(false);
        run();
    };

    return (
        <div className="pointer-events-none absolute inset-0 z-[8] grid place-items-center px-4 pb-20 pt-24" role="status" aria-live="polite">
            <div
                className={`pointer-events-auto flex min-h-[260px] w-full max-w-[520px] flex-col items-center justify-center rounded-2xl border border-dashed px-8 py-10 text-center backdrop-blur ${CANVAS_GLASS_BACKDROP_CLASS}`}
                data-canvas-no-zoom
                style={{ ...canvasGlassPanelSurface(colorTheme), color: theme.node.text }}
            >
                <h2 className="text-base font-semibold">自由空白画布</h2>
                <p className="mt-1 text-xs" style={{ color: theme.node.muted }}>
                    不预设流程，从任意一种素材开始创作。
                </p>
                <Popover
                    arrow={false}
                    open={createOpen}
                    onOpenChange={setCreateOpen}
                    placement="bottom"
                    trigger="click"
                    styles={{ container: { padding: 0, background: "transparent", boxShadow: "none" } }}
                    content={
                        <div className="w-[min(420px,calc(100vw-48px))]" data-canvas-wheel-intent onWheel={(event) => event.stopPropagation()}>
                            <MotionSafeMenu theme={theme} colorTheme={colorTheme} onCreate={onCreate} onUpload={onUpload} onOpenAssetLibrary={onOpenAssetLibrary} pick={pick} />
                        </div>
                    }
                >
                    <button
                        type="button"
                        aria-label="添加第一项"
                        className="mt-7 grid size-14 place-items-center rounded-full border outline-none transition-opacity duration-150 hover:opacity-85 focus-visible:ring-2 motion-reduce:transition-none"
                        style={{ background: theme.toolbar.panel, borderColor: theme.node.stroke, color: theme.node.text, "--tw-ring-color": theme.node.activeStroke } as CSSProperties}
                    >
                        <Plus className="size-6" />
                    </button>
                </Popover>
                <p className="mt-4 text-[var(--fs-label)]" style={{ color: theme.node.muted }}>
                    点击 + 添加文本、图片、视频、音频或导入素材
                </p>
            </div>
        </div>
    );
}

function MotionSafeMenu({
    theme,
    colorTheme,
    onCreate,
    onUpload,
    onOpenAssetLibrary,
    pick,
}: {
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    colorTheme: keyof typeof canvasThemes;
    onCreate: (type: CanvasNodeType) => void;
    onUpload: () => void;
    onOpenAssetLibrary: () => void;
    pick: (run: () => void) => () => void;
}) {
    return (
        <div className={`grid gap-1 rounded-[18px] border p-2 ${CANVAS_GLASS_BACKDROP_CLASS}`} style={canvasGlassPanelSurface(colorTheme)}>
            {CANVAS_CREATABLE_NODE_SPECS.map((spec) => {
                const Icon = getCanvasNodeIcon(spec.type);
                return (
                    <ConnectionCreateOption
                        key={spec.type}
                        theme={theme}
                        icon={<Icon className="size-5" />}
                        title={spec.createMenu.title}
                        onClick={pick(() => onCreate(spec.type))}
                    />
                );
            })}
            <ConnectionCreateOption theme={theme} icon={<Upload className="size-5" />} title="上传" description="图片、视频或音频" onClick={pick(onUpload)} />
            <ConnectionCreateOption theme={theme} icon={<Images className="size-5" />} title="从素材库选择" onClick={pick(onOpenAssetLibrary)} />
        </div>
    );
}