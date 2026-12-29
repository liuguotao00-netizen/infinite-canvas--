import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { Settings2 } from "lucide-react";
import { Button } from "antd";

import { ContractAudioSettingsPanel, type ContractAudioSettingKey } from "@/shared/components/workbench/contract-audio-settings-panel";
import { audioFormatLabel, audioSpeedLabel, audioVoiceLabel } from "@/shared/lib/audio-generation";
import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { isMimoVoiceCloneModel } from "@/shared/lib/mimo-tts";
import { audioReferenceCapacity } from "@/shared/lib/model-selection";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { ResourceSinglePicker, type CanvasVideoResourceOption } from "./canvas-video-settings-popover";
import type { CanvasNodeMetadata } from "@/shared/types/canvas";

export type CanvasAudioSettingKey = ContractAudioSettingKey;

type CanvasAudioSettingsPopoverProps = {
    config: AiConfig;
    onConfigChange: (key: CanvasAudioSettingKey, value: string) => void;
    resourceOptions?: CanvasVideoResourceOption[];
    metadata?: CanvasNodeMetadata;
    onMetadataChange?: (patch: Partial<CanvasNodeMetadata>) => void;
    buttonClassName?: string;
    placement?: "topLeft" | "top" | "topRight" | "bottomLeft" | "bottom" | "bottomRight";
};

export function CanvasAudioSettingsPopover({ config, onConfigChange, resourceOptions = [], metadata, onMetadataChange, buttonClassName, placement = "topLeft" }: CanvasAudioSettingsPopoverProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const buttonRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [buttonRect, setButtonRect] = useState<DOMRect | null>(null);

    useEffect(() => {
        if (!open) return;
        const syncPosition = () => setButtonRect(buttonRef.current?.getBoundingClientRect() || null);
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (buttonRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            setOpen(false);
        };

        syncPosition();
        window.addEventListener("resize", syncPosition);
        window.addEventListener("scroll", syncPosition, true);
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => {
            window.removeEventListener("resize", syncPosition);
            window.removeEventListener("scroll", syncPosition, true);
            window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
        };
    }, [open]);

    const audioOptions = useMemo(() => resourceOptions.filter((item) => item.kind === "audio"), [resourceOptions]);
    const selectedAudioNodeId = validSelectedAudioNodeId(metadata?.referenceAudioNodeId, audioOptions);
    const panel = open && buttonRect ? <AudioSettingsPortal buttonRect={buttonRect} panelRef={panelRef} placement={placement} theme={theme} config={config} onConfigChange={onConfigChange} audioOptions={audioOptions} selectedAudioNodeId={selectedAudioNodeId} metadata={metadata} onMetadataChange={onMetadataChange} /> : null;

    return (
        <>
            <span ref={buttonRef} className="inline-flex min-w-0">
                <Button size="small" type="text" className={buttonClassName || "!h-[30px] !max-w-[170px] !justify-start !rounded-full !bg-transparent !px-2.5 !text-xs hover:!bg-[rgb(24_24_27/0.055)] dark:hover:!bg-[rgb(255_255_255/0.07)]"} style={{ color: theme.node.muted }} icon={<Settings2 className="size-3.5" />} onClick={() => setOpen((current) => !current)}>
                    <span className="truncate">{audioSettingsSummary(config, selectedAudioNodeId, audioOptions)}</span>
                </Button>
            </span>
            {panel}
        </>
    );
}

function AudioSettingsPortal({ buttonRect, panelRef, placement, theme, config, onConfigChange, audioOptions, selectedAudioNodeId, metadata, onMetadataChange }: { buttonRect: DOMRect; panelRef: RefObject<HTMLDivElement | null>; placement: CanvasAudioSettingsPopoverProps["placement"]; theme: (typeof canvasThemes)[keyof typeof canvasThemes]; config: AiConfig; onConfigChange: CanvasAudioSettingsPopoverProps["onConfigChange"]; audioOptions: CanvasVideoResourceOption[]; selectedAudioNodeId: string; metadata?: CanvasNodeMetadata; onMetadataChange?: CanvasAudioSettingsPopoverProps["onMetadataChange"] }) {
    const width = 356;
    const gap = 8;
    const margin = 12;
    const alignRight = placement?.endsWith("Right");
    const alignCenter = placement === "top" || placement === "bottom";
    const left = alignCenter ? buttonRect.left + buttonRect.width / 2 - width / 2 : alignRight ? buttonRect.right - width : buttonRect.left;
    const topPlacement = placement?.startsWith("top");
    const style = {
        position: "fixed",
        zIndex: 1200,
        width,
        left: Math.max(margin, Math.min(window.innerWidth - width - margin, left)),
        ...(topPlacement ? { bottom: window.innerHeight - buttonRect.top + gap, maxHeight: Math.max(260, buttonRect.top - margin * 2) } : { top: buttonRect.bottom + gap, maxHeight: Math.max(260, window.innerHeight - buttonRect.bottom - margin * 2) }),
        background: theme.toolbar.glass,
        border: `1px solid ${theme.toolbar.glassBorder}`,
        borderRadius: 18,
        boxShadow: "0 18px 54px rgba(24, 24, 27, 0.16)",
        padding: 18,
        overflowY: "auto",
        color: theme.node.text,
    } as const;
    const model = config.model || config.audioModel || "";

    return createPortal(
        <div ref={panelRef} className={`canvas-image-settings-popover ${CANVAS_GLASS_BACKDROP_CLASS}`} style={style} onPointerDown={(event) => event.stopPropagation()} onMouseDown={(event) => event.stopPropagation()} onClick={(event) => event.stopPropagation()}>
            <div className="space-y-4">
                {needsPrimaryAudioReference(model, config, audioOptions.length) ? (
                    <ResourceSinglePicker
                        label="参考音频"
                        value={selectedAudioNodeId}
                        options={audioOptions}
                        placeholder="请选择音频节点"
                        emptyText={audioOptions.length ? "请选择已连接音频" : "暂无已连接音频节点"}
                        theme={theme}
                        onChange={(value) => onMetadataChange?.({ referenceAudioNodeId: value || undefined })}
                    />
                ) : null}
                <ContractAudioSettingsPanel
                    config={{ ...config, audioVoiceBindings: metadata?.audioVoiceBindings }}
                    onConfigChange={onConfigChange}
                    theme={theme}
                    showTitle={false}
                    className="space-y-4"
                    referenceAudioLabels={audioOptions.map((item) => item.label)}
                    references={audioOptions.map((item) => ({ nodeId: item.nodeId, kind: item.kind, label: item.label }))}
                    onBindingsChange={(bindings) => onMetadataChange?.({ audioVoiceBindings: bindings })}
                />
            </div>
        </div>,
        document.body,
    );
}

function validSelectedAudioNodeId(value: string | undefined, options: CanvasVideoResourceOption[]) {
    if (value && options.some((item) => item.nodeId === value)) return value;
    return options.length === 1 ? options[0].nodeId : "";
}

function needsPrimaryAudioReference(model: string, config: AiConfig, audioCount: number) {
    if (audioCount <= 1) return isMimoVoiceCloneModel(model);
    return isMimoVoiceCloneModel(model) || (config.audioMode === "unified_edit" && audioReferenceCapacity(config, model) > 0);
}

function audioSettingsSummary(config: AiConfig, selectedAudioNodeId: string, audioOptions: CanvasVideoResourceOption[]) {
    const model = config.model || config.audioModel || "";
    if (needsPrimaryAudioReference(model, config, audioOptions.length) && selectedAudioNodeId) {
        return `${audioOptions.find((item) => item.nodeId === selectedAudioNodeId)?.label || "参考音频"} · ${audioFormatLabel(config.audioFormat)} · ${audioSpeedLabel(config.audioSpeed)}`;
    }
    return `${audioVoiceLabel(config.audioVoice)} · ${audioFormatLabel(config.audioFormat)} · ${audioSpeedLabel(config.audioSpeed)}`;
}
