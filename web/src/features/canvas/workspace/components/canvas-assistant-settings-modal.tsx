import { useEffect, useRef, useState } from "react";
import { Button, InputNumber, Modal, Segmented, Switch } from "antd";
import { Download } from "lucide-react";

import { persistCanvasAgentCameraFollow } from "@/features/canvas/lib/canvas-agent-camera-follow";
import { AgentMemoryPane } from "@/shared/components/agent-memory/agent-memory-pane";
import { AgentProfileEditor } from "@/shared/components/agent-memory/agent-profile-editor";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { CanvasAgentConfig } from "@/shared/types/canvas";
import type { AssistantPanelMode } from "../agent/hooks/assistant-panel-store";

type SettingsTab = "runtime" | "profile" | "memory";

type CanvasAssistantSettingsModalProps = {
    open: boolean;
    colorTheme: "light" | "dark";
    mode: AssistantPanelMode;
    canvasId: string;
    isDraftProject?: boolean;
    profileUserId: string;
    cameraFollowEnabled: boolean;
    agentConfig: CanvasAgentConfig;
    onAgentConfigChange: (patch: Partial<CanvasAgentConfig>) => void;
    onExportDiagnostics: () => void;
    onClose: () => void;
};

function clampInt(value: number | null | undefined, min: number, max: number, fallback: number): number {
    if (typeof value !== "number" || !Number.isFinite(value)) return fallback;
    return Math.min(max, Math.max(min, Math.floor(value)));
}

/**
 * Agent 设置弹窗：
 * 分设「运行与预算」「画布偏好」「长期记忆」三段页签，无需跳出画布即可管理预算、偏好与记忆条目。
 */
export function CanvasAssistantSettingsModal({
    open,
    colorTheme,
    mode,
    canvasId,
    isDraftProject,
    profileUserId,
    cameraFollowEnabled,
    agentConfig,
    onAgentConfigChange,
    onExportDiagnostics,
    onClose,
}: CanvasAssistantSettingsModalProps) {
    const theme = canvasThemes[colorTheme];
    const canManageMemory = mode !== "codex" && Boolean(profileUserId);
    const [activeTab, setActiveTab] = useState<SettingsTab>("runtime");
    const [settingsSaved, setSettingsSaved] = useState(false);
    const settingsSavedTimerRef = useRef<number | null>(null);

    const [maxCreditsDraft, setMaxCreditsDraft] = useState<number | null>(
        clampInt(agentConfig.maxCredits, 1, 1_000_000, 200),
    );
    const [maxStepsDraft, setMaxStepsDraft] = useState<number | null>(clampInt(agentConfig.maxSteps, 0, 9999, 0));
    const [maxTasksDraft, setMaxTasksDraft] = useState<number | null>(clampInt(agentConfig.maxGenerationTasks, 0, 9999, 0));
    const [maxVideoSecDraft, setMaxVideoSecDraft] = useState<number | null>(clampInt(agentConfig.maxVideoSeconds, 0, 9999, 0));

    useEffect(() => {
        if (!open) return;
        setActiveTab("runtime");
        setMaxCreditsDraft(clampInt(agentConfig.maxCredits, 1, 1_000_000, 200));
        setMaxStepsDraft(clampInt(agentConfig.maxSteps, 0, 9999, 0));
        setMaxTasksDraft(clampInt(agentConfig.maxGenerationTasks, 0, 9999, 0));
        setMaxVideoSecDraft(clampInt(agentConfig.maxVideoSeconds, 0, 9999, 0));
    }, [agentConfig.maxCredits, agentConfig.maxSteps, agentConfig.maxGenerationTasks, agentConfig.maxVideoSeconds, open]);

    useEffect(
        () => () => {
            if (settingsSavedTimerRef.current !== null) window.clearTimeout(settingsSavedTimerRef.current);
        },
        [],
    );

    const flashSettingsSaved = () => {
        setSettingsSaved(true);
        if (settingsSavedTimerRef.current !== null) window.clearTimeout(settingsSavedTimerRef.current);
        settingsSavedTimerRef.current = window.setTimeout(() => {
            settingsSavedTimerRef.current = null;
            setSettingsSaved(false);
        }, 1500);
    };

    const commitNumericField = (
        key: "maxCredits" | "maxSteps" | "maxGenerationTasks" | "maxVideoSeconds",
        raw: number | null,
        min: number,
        max: number,
        fallback: number,
        setDraft: (value: number) => void,
    ) => {
        const normalized = clampInt(raw, min, max, fallback);
        setDraft(normalized);
        onAgentConfigChange({ [key]: normalized });
        flashSettingsSaved();
    };

    const effectiveTab: SettingsTab = canManageMemory ? activeTab : "runtime";

    return (
        <Modal
            title={
                <div className="flex items-center gap-2">
                    <span>Agent 设置</span>
                    {settingsSaved ? <span className="text-xs font-normal text-emerald-500">已同步</span> : null}
                </div>
            }
            open={open}
            centered
            width={effectiveTab === "memory" ? 640 : 540}
            onCancel={onClose}
            footer={null}
            destroyOnHidden
        >
            {canManageMemory ? (
                <div className="mb-3">
                    <Segmented
                        size="small"
                        value={effectiveTab}
                        onChange={(value) => setActiveTab(value as SettingsTab)}
                        options={[
                            { label: "运行与预算", value: "runtime" },
                            { label: "画布偏好", value: "profile" },
                            { label: "长期记忆", value: "memory" },
                        ]}
                    />
                </div>
            ) : null}

            {effectiveTab === "runtime" ? (
                <div className="divide-y" style={{ borderColor: theme.node.stroke }}>
                    <div className="flex items-center justify-between gap-6 py-3">
                        <div className="min-w-0">
                            <div className="text-sm font-medium">画布镜头跟随 Agent</div>
                            <div className="mt-0.5 text-xs leading-5 opacity-55">
                                开启后 Agent 新建或编辑节点时自动平滑跟随视角；关闭后仅轻闪提示目标节点，不移动镜头
                            </div>
                        </div>
                        <Switch
                            aria-label="画布镜头跟随 Agent"
                            checked={cameraFollowEnabled}
                            onChange={(checked) => {
                                persistCanvasAgentCameraFollow(checked);
                                flashSettingsSaved();
                            }}
                        />
                    </div>
                    {mode !== "codex" ? (
                        <>
                            <div className="flex items-center justify-between gap-6 py-3" style={{ borderColor: theme.node.stroke }}>
                                <div className="min-w-0">
                                    <div className="text-sm font-medium">本轮积分上限</div>
                                    <div className="mt-0.5 text-xs leading-5 opacity-55">自动模式下单轮累计消耗上限（默认 200，超限暂停确认）</div>
                                </div>
                                <InputNumber
                                    className="!w-28"
                                    min={1}
                                    max={1_000_000}
                                    precision={0}
                                    value={maxCreditsDraft}
                                    onChange={(value) => {
                                        setMaxCreditsDraft(typeof value === "number" ? value : null);
                                        if (typeof value === "number" && Number.isFinite(value) && value >= 1) {
                                            onAgentConfigChange({ maxCredits: clampInt(value, 1, 1_000_000, 200) });
                                            flashSettingsSaved();
                                        }
                                    }}
                                    onBlur={() => commitNumericField("maxCredits", maxCreditsDraft, 1, 1_000_000, 200, setMaxCreditsDraft)}
                                />
                            </div>
                            <div className="flex items-center justify-between gap-6 py-3" style={{ borderColor: theme.node.stroke }}>
                                <div className="min-w-0">
                                    <div className="text-sm font-medium">最大步数</div>
                                    <div className="mt-0.5 text-xs leading-5 opacity-55">单轮最多执行的思考与工具步数，0 为不限</div>
                                </div>
                                <InputNumber
                                    className="!w-28"
                                    min={0}
                                    max={9999}
                                    precision={0}
                                    value={maxStepsDraft}
                                    onChange={(value) => {
                                        setMaxStepsDraft(typeof value === "number" ? value : null);
                                        if (typeof value === "number" && Number.isFinite(value) && value >= 0) {
                                            onAgentConfigChange({ maxSteps: clampInt(value, 0, 9999, 0) });
                                            flashSettingsSaved();
                                        }
                                    }}
                                    onBlur={() => commitNumericField("maxSteps", maxStepsDraft, 0, 9999, 0, setMaxStepsDraft)}
                                />
                            </div>
                            <div className="flex items-center justify-between gap-6 py-3" style={{ borderColor: theme.node.stroke }}>
                                <div className="min-w-0">
                                    <div className="text-sm font-medium">最大生成任务数</div>
                                    <div className="mt-0.5 text-xs leading-5 opacity-55">单轮允许提交的图片、视频或音频任务总数，0 为不限</div>
                                </div>
                                <InputNumber
                                    className="!w-28"
                                    min={0}
                                    max={9999}
                                    precision={0}
                                    value={maxTasksDraft}
                                    onChange={(value) => {
                                        setMaxTasksDraft(typeof value === "number" ? value : null);
                                        if (typeof value === "number" && Number.isFinite(value) && value >= 0) {
                                            onAgentConfigChange({ maxGenerationTasks: clampInt(value, 0, 9999, 0) });
                                            flashSettingsSaved();
                                        }
                                    }}
                                    onBlur={() => commitNumericField("maxGenerationTasks", maxTasksDraft, 0, 9999, 0, setMaxTasksDraft)}
                                />
                            </div>
                            <div className="flex items-center justify-between gap-6 py-3" style={{ borderColor: theme.node.stroke }}>
                                <div className="min-w-0">
                                    <div className="text-sm font-medium">最大视频秒数</div>
                                    <div className="mt-0.5 text-xs leading-5 opacity-55">单轮累计生成的视频时长上限（秒），0 为不限</div>
                                </div>
                                <InputNumber
                                    className="!w-28"
                                    min={0}
                                    max={9999}
                                    precision={0}
                                    value={maxVideoSecDraft}
                                    onChange={(value) => {
                                        setMaxVideoSecDraft(typeof value === "number" ? value : null);
                                        if (typeof value === "number" && Number.isFinite(value) && value >= 0) {
                                            onAgentConfigChange({ maxVideoSeconds: clampInt(value, 0, 9999, 0) });
                                            flashSettingsSaved();
                                        }
                                    }}
                                    onBlur={() => commitNumericField("maxVideoSeconds", maxVideoSecDraft, 0, 9999, 0, setMaxVideoSecDraft)}
                                />
                            </div>
                        </>
                    ) : null}
                    <div className="flex items-center justify-between gap-6 py-3" style={{ borderColor: theme.node.stroke }}>
                        <div className="min-w-0">
                            <div className="text-sm font-medium">调试诊断包</div>
                            <div className="mt-0.5 text-xs leading-5 opacity-55">
                                一键导出当前会话、工具链路与画布摘要 JSON，自动脱敏密钥、Token、签名 URL 与本地图片数据
                            </div>
                        </div>
                        <Button size="small" icon={<Download className="size-3.5" />} onClick={onExportDiagnostics}>
                            导出脱敏诊断
                        </Button>
                    </div>
                </div>
            ) : null}

            {effectiveTab === "profile" && canManageMemory ? (
                <div className="pt-1">
                    {isDraftProject ? (
                        <div>
                            <div className="text-sm font-medium">当前画布长期偏好</div>
                            <div className="mt-0.5 text-xs leading-5 opacity-55">保存画布后即可配置本画布专属偏好。</div>
                        </div>
                    ) : (
                        <AgentProfileEditor
                            userId={profileUserId}
                            canvasId={canvasId}
                            scope="canvas"
                            title="当前画布长期偏好"
                            description="仅对当前画布生效，与全局偏好合并时优先采用本画布设置。"
                            active={open && effectiveTab === "profile"}
                        />
                    )}
                </div>
            ) : null}

            {effectiveTab === "memory" && canManageMemory ? (
                <div className="max-h-[65vh] overflow-y-auto pr-1 pt-1">
                    <AgentMemoryPane userId={profileUserId} active={open && effectiveTab === "memory"} />
                </div>
            ) : null}
        </Modal>
    );
}
