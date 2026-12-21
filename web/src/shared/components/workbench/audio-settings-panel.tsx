"use client";

import { ContractAudioSettingsPanel } from "@/shared/components/workbench/contract-audio-settings-panel";
import { type CanvasTheme } from "@/shared/lib/canvas-theme";
import type { AiConfig } from "@/shared/lib/model-config-pure";

export type AudioSettingKey = "audioVoice" | "audioFormat" | "audioSpeed" | "audioInstructions" | "audioMode";

type VoiceBinding = { characterNodeId: string; audioNodeId: string };

type AudioSettingsPanelProps = {
    config: AiConfig & { audioVoiceBindings?: VoiceBinding[] };
    onConfigChange: (key: AudioSettingKey, value: string) => void;
    theme: CanvasTheme;
    showTitle?: boolean;
    className?: string;
    referenceAudioLabels?: string[];
    references?: Array<{ nodeId: string; kind?: string; label: string }>;
    onBindingsChange?: (bindings: VoiceBinding[]) => void;
};

/** 硬切：只写合同键；动态音色由协议 ID 决定。 */
export function AudioSettingsPanel({ config, onConfigChange, theme, showTitle = true, className = "w-[320px] space-y-4 rounded-2xl px-1 py-0.5", referenceAudioLabels, references, onBindingsChange }: AudioSettingsPanelProps) {
    return (
        <ContractAudioSettingsPanel
            config={config}
            onConfigChange={(key, value) => onConfigChange(key, value)}
            theme={theme}
            showTitle={showTitle}
            className={className}
            referenceAudioLabels={referenceAudioLabels}
            references={references}
            onBindingsChange={onBindingsChange}
        />
    );
}
