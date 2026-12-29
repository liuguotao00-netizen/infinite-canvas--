import { useMemo } from "react";

import { ContractAudioSettingsPanel, type ContractAudioSettingKey } from "@/shared/components/workbench/contract-audio-settings-panel";
import { audioFormatLabel, audioSpeedLabel, audioVoiceLabel } from "@/shared/lib/audio-generation";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { isMimoVoiceCloneModel } from "@/shared/lib/mimo-tts";
import { audioReferenceCapacity } from "@/shared/lib/model-selection";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { configIncludesModelCapability, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeMetadata } from "@/shared/types/canvas";
import { CanvasSettingsPopover, type CanvasSettingsPlacement } from "./canvas-settings-popover";
import { ResourceSinglePicker, type CanvasVideoResourceOption } from "./canvas-video-settings-popover";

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

/** 画布音频生成设置弹层：复用统一锚定跟随 `CanvasSettingsPopover`。 */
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
    const selectedAudioNodeId = validSelectedAudioNodeId(metadata?.referenceAudioNodeId, audioOptions);
    const model = config.model || config.audioModel || "";

    if (!model || !configIncludesModelCapability(config, model, "audio")) return null;

    return (
        <CanvasSettingsPopover
            ariaLabel="音频生成设置"
            summary={audioSettingsSummary(config, selectedAudioNodeId, audioOptions)}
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
        </CanvasSettingsPopover>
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
