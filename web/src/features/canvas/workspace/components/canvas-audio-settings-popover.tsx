import { useMemo } from "react";

import { ContractAudioSettingsPanel, type ContractAudioSettingKey } from "@/shared/components/workbench/contract-audio-settings-panel";
import { audioFormatLabel, audioSpeedLabel, audioVoiceLabel } from "@/shared/lib/audio-generation";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { isMimoVoiceCloneModel } from "@/shared/lib/mimo-tts";
import { audioReferenceCapacity } from "@/shared/lib/model-selection";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { configIncludesModelCapability, type AiConfig } from "@/shared/lib/model-config-pure";
import { normalizeAudioSlotRef } from "@/features/canvas/generation/domain/node-input-expansion";
import type { CanvasNodeMetadata } from "@/shared/types/canvas";
import { CanvasSettingsPopover, type CanvasSettingsPlacement } from "./canvas-settings-popover";
import { ResourceSinglePicker, resourceOptionSelectionKey, type CanvasVideoResourceOption } from "./canvas-video-settings-popover";

export type CanvasAudioSettingKey = ContractAudioSettingKey;

type CanvasAudioSettingsPopoverProps = {
    config: AiConfig;
    onConfigChange: (key: CanvasAudioSettingKey, value: string) => void;
    resourceOptions?: CanvasVideoResourceOption[];
    metadata?: CanvasNodeMetadata;
    onMetadataChange?: (patch: Partial<CanvasNodeMetadata>) => void;
    buttonClassName?: string;
    placement?: CanvasSettingsPlacement;
};

/** 画布音频生成设置弹层：复用统一锚定跟随 `CanvasSettingsPopover`，透传完整 resourceOptions 与结构化 referenceAudioSlot。 */
export function CanvasAudioSettingsPopover({
    config,
    onConfigChange,
    resourceOptions = [],
    metadata,
    onMetadataChange,
    buttonClassName,
    placement = "topLeft",
}: CanvasAudioSettingsPopoverProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const audioOptions = useMemo(() => resourceOptions.filter((item) => item.kind === "audio"), [resourceOptions]);
    const selectedAudioOption = useMemo(
        () => resolveSelectedAudioOption(metadata?.referenceAudioNodeId, metadata?.referenceAudioSlot, audioOptions),
        [audioOptions, metadata?.referenceAudioNodeId, metadata?.referenceAudioSlot],
    );
    const selectedAudioKey = selectedAudioOption ? resourceOptionSelectionKey(selectedAudioOption) : "";
    const model = config.model || config.audioModel || "";

    if (!model || !configIncludesModelCapability(config, model, "audio")) return null;

    return (
        <CanvasSettingsPopover
            ariaLabel="音频生成设置"
            summary={audioSettingsSummary(config, selectedAudioOption, audioOptions)}
            width={356}
            placement={placement}
            buttonClassName={
                buttonClassName ||
                "!h-[30px] !max-w-[170px] !justify-start !rounded-full !bg-transparent !px-2.5 !text-xs hover:!bg-[rgb(24_24_27/0.055)] dark:hover:!bg-[rgb(255_255_255/0.07)]"
            }
        >
            <div className="space-y-4">
                {needsPrimaryAudioReference(model, config, audioOptions.length) ? (
                    <ResourceSinglePicker
                        label="参考音频"
                        value={selectedAudioKey}
                        options={audioOptions}
                        placeholder="请选择音频节点"
                        emptyText={audioOptions.length ? "请选择已连接音频" : "暂无已连接音频节点"}
                        theme={theme}
                        onChange={(option) =>
                            onMetadataChange?.({
                                referenceAudioNodeId: option?.nodeId || undefined,
                                referenceAudioSlot: option?.audioSlot,
                            })
                        }
                    />
                ) : null}
                <ContractAudioSettingsPanel
                    config={{ ...config, audioVoiceBindings: metadata?.audioVoiceBindings }}
                    onConfigChange={onConfigChange}
                    theme={theme}
                    showTitle={false}
                    className="space-y-4"
                    referenceAudioLabels={audioOptions.map((item) => item.label)}
                    // P0-18：传入完整 resourceOptions（含角色卡/参考图与参考音频），保证多角色配音绑定面板正常展示。
                    references={resourceOptions.map((item) => ({ nodeId: item.nodeId, kind: item.kind, label: item.label }))}
                    onBindingsChange={(bindings) => onMetadataChange?.({ audioVoiceBindings: bindings })}
                />
            </div>
        </CanvasSettingsPopover>
    );
}

function resolveSelectedAudioOption(
    rawNodeId: string | undefined,
    explicitSlot: CanvasNodeMetadata["referenceAudioSlot"],
    options: CanvasVideoResourceOption[],
): CanvasVideoResourceOption | undefined {
    const parsed = normalizeAudioSlotRef(rawNodeId, explicitSlot);
    if (parsed) {
        const exact = options.find((item) => item.nodeId === parsed.nodeId && item.audioSlot === parsed.slot);
        if (exact) return exact;
        const fallback = options.find((item) => item.nodeId === parsed.nodeId);
        if (fallback) return fallback;
    }
    return options.length === 1 ? options[0] : undefined;
}

function needsPrimaryAudioReference(model: string, config: AiConfig, audioCount: number) {
    if (audioCount <= 1) return isMimoVoiceCloneModel(model);
    return isMimoVoiceCloneModel(model) || (config.audioMode === "unified_edit" && audioReferenceCapacity(config, model) > 0);
}

function audioSettingsSummary(config: AiConfig, selectedAudioOption: CanvasVideoResourceOption | undefined, audioOptions: CanvasVideoResourceOption[]) {
    const model = config.model || config.audioModel || "";
    if (needsPrimaryAudioReference(model, config, audioOptions.length) && selectedAudioOption) {
        return `${selectedAudioOption.label || "参考音频"} · ${audioFormatLabel(config.audioFormat)} · ${audioSpeedLabel(config.audioSpeed)}`;
    }
    return `${audioVoiceLabel(config.audioVoice)} · ${audioFormatLabel(config.audioFormat)} · ${audioSpeedLabel(config.audioSpeed)}`;
}
