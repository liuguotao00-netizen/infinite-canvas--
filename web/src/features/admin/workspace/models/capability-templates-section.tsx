import { Button, Divider, Flex, Form, Input, Space, Typography } from "antd";
import type { AdminCapabilityTemplate } from "@/features/admin/services/api/capability-templates";
import { deleteAdminCapabilityTemplate, renameAdminCapabilityTemplate } from "@/features/admin/services/api/capability-templates";
import type { Dispatch, SetStateAction } from "react";

type CapabilityTemplatesSectionProps = {
    templates: AdminCapabilityTemplate[];
    valueText: string;
    undoText: string | null;
    templateName: string;
    setTemplateName: Dispatch<SetStateAction<string>>;
    token: string;
    message: { success: (content: string) => void; error: (content: string) => void };
    modal: { confirm: (config: Record<string, unknown>) => void };
    onChangeText: (next: string) => void;
    setUndoText: Dispatch<SetStateAction<string | null>>;
    applyBuiltin: () => Promise<void>;
    applyConfig: (next: Record<string, unknown>) => void;
    saveTemplate: () => Promise<void>;
    loadTemplates: () => Promise<void>;
};

/** 能力配置“模板”页：套用协议默认、另存/改名/删除服务端模板。 */
export function CapabilityTemplatesSection(props: CapabilityTemplatesSectionProps) {
    const { templates, valueText, undoText, templateName, setTemplateName, message, modal, onChangeText, setUndoText, applyBuiltin, applyConfig, saveTemplate, loadTemplates } = props;
    return (
            <Flex vertical gap={12}>
                <Space wrap>
                    <Button type="primary" onClick={() => void applyBuiltin()}>
                        套用协议默认（含内置视频预设）
                    </Button>
                    {undoText != null ? (
                        <Button
                            onClick={() => {
                                onChangeText(undoText);
                                setUndoText(null);
                            }}
                        >
                            撤销套用
                        </Button>
                    ) : null}
                </Space>
                <Divider className="!my-1" />
                <Typography.Text type="secondary">另存当前配置为模板（服务端，不存浏览器）</Typography.Text>
                <Space.Compact className="w-full max-w-md">
                    <Input value={templateName} onChange={(event) => setTemplateName(event.target.value)} placeholder="模板名称" />
                    <Button onClick={() => void saveTemplate()}>另存</Button>
                </Space.Compact>
                <Space orientation="vertical" className="w-full">
                    {(templates || []).map((item) => (
                        <Flex key={item.id} gap={8} align="center" wrap="wrap" className="rounded border border-solid border-neutral-200 px-3 py-2 dark:border-white/10">
                            <Typography.Text className="min-w-[120px]">{item.name}</Typography.Text>
                            <Button
                                size="small"
                                onClick={() => {
                                    applyConfig(item.capabilityConfig || { version: 1 });
                                    message.success("已套用模板（未保存）");
                                }}
                            >
                                套用
                            </Button>
                            <Button
                                size="small"
                                onClick={() => {
                                    modal.confirm({
                                        title: "重命名模板",
                                        content: (
                                            <Input
                                                defaultValue={item.name}
                                                onChange={(event) => {
                                                    (event.target as HTMLInputElement).dataset.value = event.target.value;
                                                }}
                                                id={`rename-${item.id}`}
                                            />
                                        ),
                                        onOk: async () => {
                                            const input = document.getElementById(`rename-${item.id}`) as HTMLInputElement | null;
                                            const name = (input?.dataset.value || input?.value || "").trim();
                                            if (!name) throw new Error("名称不能为空");
                                            await renameAdminCapabilityTemplate(item.id, name);
                                            await loadTemplates();
                                        },
                                    });
                                }}
                            >
                                改名
                            </Button>
                            <Button
                                size="small"
                                danger
                                onClick={() => {
                                    modal.confirm({
                                        title: "删除模板？",
                                        onOk: async () => {
                                            await deleteAdminCapabilityTemplate(item.id);
                                            await loadTemplates();
                                        },
                                    });
                                }}
                            >
                                删除
                            </Button>
                        </Flex>
                    ))}
                </Space>
                <Form.Item label="当前 capabilityConfig（只读预览）">
                    <Input.TextArea rows={10} value={valueText} readOnly className="font-mono text-xs" />
                </Form.Item>
            </Flex>
        );
}
