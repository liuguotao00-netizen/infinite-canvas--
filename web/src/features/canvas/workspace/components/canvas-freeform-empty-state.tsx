"use client";

import { useState, type CSSProperties } from "react";
import { Globe2, ImageIcon, Images, Layers3, Music2, Plus, Settings2, Type, Upload, Video } from "lucide-react";
import { Popover } from "antd";

import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType } from "@/shared/types/canvas";
import { ConnectionCreateOption } from "./canvas-node-create-menus";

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
            <ConnectionCreateOption theme={theme} icon={<Type className="size-5" />} title="文本生成" onClick={pick(() => onCreate(CanvasNodeType.Text))} />
            <ConnectionCreateOption theme={theme} icon={<ImageIcon className="size-5" />} title="图片生成" onClick={pick(() => onCreate(CanvasNodeType.Image))} />
            <ConnectionCreateOption theme={theme} icon={<Video className="size-5" />} title="视频生成" onClick={pick(() => onCreate(CanvasNodeType.Video))} />
            <ConnectionCreateOption theme={theme} icon={<Music2 className="size-5" />} title="音频参考" onClick={pick(() => onCreate(CanvasNodeType.Audio))} />
            <ConnectionCreateOption theme={theme} icon={<Globe2 className="size-5" />} title="全景图" onClick={pick(() => onCreate(CanvasNodeType.Panorama))} />
            <ConnectionCreateOption theme={theme} icon={<Layers3 className="size-5" />} title="3D 导演台" onClick={pick(() => onCreate(CanvasNodeType.Director))} />
            <ConnectionCreateOption theme={theme} icon={<Settings2 className="size-5" />} title="配置节点" onClick={pick(() => onCreate(CanvasNodeType.Config))} />
            <ConnectionCreateOption theme={theme} icon={<Upload className="size-5" />} title="上传" description="图片、视频或音频" onClick={pick(onUpload)} />
            <ConnectionCreateOption theme={theme} icon={<Images className="size-5" />} title="从素材库选择" onClick={pick(onOpenAssetLibrary)} />
        </div>
    );
}