import { useState } from "react";
import { AutoComplete, Button, Dropdown } from "antd";
import { Cpu, Gauge } from "lucide-react";

import type { CodexConfirmationRequest } from "../agent/hooks/assistant-panel-store";
import { AssistantPanelCard } from "./canvas-codex-panel-parts";

const CODEX_EFFORT_LABELS: Record<string, string> = {
    none: "不推理",
    minimal: "最低",
    low: "低",
    medium: "中",
    high: "高",
    xhigh: "极高",
    max: "最大",
    ultra: "超高",
};

type CodexModelOption = {
    model: string;
    displayName: string;
    supportedReasoningEfforts: Array<{ reasoningEffort: string }>;
};

/**
 * Codex 授权/补充信息确认卡片组件：
 * 消费纯数据化的 CodexConfirmationRequest，在组件内部自持表单 state（彻底取代 Hook 闭包可变 answers = {}）。
 */
export function CodexConfirmationDialog({ confirmation }: { confirmation: CodexConfirmationRequest }) {
    const [draftAnswers, setDraftAnswers] = useState<Record<string, string>>({});

    const handleConfirm = () => {
        if (confirmation.kind === "questions") {
            const answers: Record<string, { answers: string[] }> = {};
            for (const [questionId, value] of Object.entries(draftAnswers)) {
                answers[questionId] = { answers: [value] };
            }
            confirmation.resolve({ accepted: true, answers });
            return;
        }
        confirmation.resolve({ accepted: true });
    };

    const handleCancel = () => {
        confirmation.resolve({ accepted: false });
    };

    return (
        <AssistantPanelCard
            title={confirmation.title}
            actions={[
                { label: confirmation.cancelText, onClick: handleCancel },
                { label: confirmation.okText, danger: confirmation.danger, onClick: handleConfirm },
            ]}
        >
            {confirmation.kind === "questions" && confirmation.questions ? (
                <div className="space-y-3">
                    {confirmation.questions.map((question) => (
                        <div key={question.id}>
                            <div className="mb-1 text-sm">{question.question}</div>
                            <AutoComplete
                                className="w-full"
                                aria-label={question.question}
                                value={draftAnswers[question.id] ?? ""}
                                options={question.options?.map((option) => ({
                                    value: option.label,
                                    label: option.description ? `${option.label}：${option.description}` : option.label,
                                }))}
                                onChange={(value) => {
                                    setDraftAnswers((current) => ({ ...current, [question.id]: value }));
                                }}
                            />
                        </div>
                    ))}
                </div>
            ) : (
                <pre className="whitespace-pre-wrap break-words text-xs">{JSON.stringify(confirmation.params, null, 2)}</pre>
            )}
        </AssistantPanelCard>
    );
}

/** Codex 模式的模型与推理强度选择控件栏（在面板 JSX 中渲染，不再从 Hook 通过 createElement 返回）。 */
export function CodexControlsBar({
    models,
    selectedModel,
    selectedEffort,
    isRunning,
    textColor,
    onSelectModel,
    onSelectEffort,
}: {
    models: CodexModelOption[];
    selectedModel?: CodexModelOption;
    selectedEffort?: string;
    isRunning: boolean;
    textColor: string;
    onSelectModel: (model: string) => void;
    onSelectEffort: (effort: string) => void;
}) {
    return (
        <>
            <Dropdown
                trigger={["click"]}
                placement="topLeft"
                disabled={isRunning || !models.length}
                menu={{
                    selectable: true,
                    selectedKeys: selectedModel ? [selectedModel.model] : [],
                    items: models.map((item) => ({ key: item.model, label: item.displayName })),
                    onClick: ({ key }) => onSelectModel(key),
                }}
            >
                <Button
                    type="text"
                    className="!h-7 !min-w-7 !shrink-0 !rounded-lg !px-2"
                    style={{ color: textColor }}
                    icon={<Cpu className="size-3.5" />}
                    aria-label="选择 Codex 模型"
                >
                    <span className="hidden max-w-28 truncate @[660px]:inline">{selectedModel?.displayName || "选择模型"}</span>
                </Button>
            </Dropdown>
            <Dropdown
                trigger={["click"]}
                placement="topLeft"
                disabled={isRunning || !selectedModel?.supportedReasoningEfforts.length}
                menu={{
                    selectable: true,
                    selectedKeys: selectedEffort ? [selectedEffort] : [],
                    items: selectedModel?.supportedReasoningEfforts.map((item) => ({
                        key: item.reasoningEffort,
                        label: CODEX_EFFORT_LABELS[item.reasoningEffort] || item.reasoningEffort,
                    })),
                    onClick: ({ key }) => onSelectEffort(key),
                }}
            >
                <Button
                    type="text"
                    className="!h-7 !min-w-7 !shrink-0 !rounded-lg !px-2"
                    style={{ color: textColor }}
                    icon={<Gauge className="size-3.5" />}
                    aria-label="选择 Codex 推理强度"
                >
                    <span className="hidden @[660px]:inline">{CODEX_EFFORT_LABELS[selectedEffort || ""] || selectedEffort}</span>
                </Button>
            </Dropdown>
        </>
    );
}
