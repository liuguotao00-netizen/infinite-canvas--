"use client";

import { Col, Form, Input, InputNumber, Radio, Row, Select, Switch, Typography, type FormInstance } from "antd";

import { useChannelCatalog } from "@/components/admin-settings/use-channel-catalog";
import type { AdminModelChannel, AdminSettings } from "@/services/api/admin";

type PublicModelSectionProps = {
    form: FormInstance<AdminSettings>;
    channels: AdminModelChannel[];
};

export function PublicModelSection({ form, channels }: PublicModelSectionProps) {
    const { modelLabel } = useChannelCatalog(channels);
    const publicModels = Form.useWatch(["public", "modelChannel", "availableModels"], form) || [];
    const publicModelLabel = (model: string) =>
        modelLabel(
            model,
            channels.find((channel) => channel.protocol === "autodl" && channel.models.includes(model)),
        );

    const openedModelOptions = publicModels.map((item) => ({ label: publicModelLabel(item), value: item }));

    return (
        <Row gutter={16}>
            <Col span={24}>
                <Form.Item name={["public", "modelChannel", "availableModels"]} hidden preserve>
                    <Select mode="multiple" open={false} className="!hidden" options={[]} />
                </Form.Item>
                <Form.Item name={["public", "modelChannel", "availableWorkflows"]} hidden preserve>
                    <Select mode="multiple" open={false} className="!hidden" options={[]} />
                </Form.Item>
            </Col>
            <Col xs={24} md={6}>
                <Form.Item name={["public", "modelChannel", "defaultModel"]} label="默认模型">
                    <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={openedModelOptions} />
                </Form.Item>
            </Col>
            <Col xs={24} md={6}>
                <Form.Item name={["public", "modelChannel", "defaultImageModel"]} label="默认图片模型">
                    <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={openedModelOptions} />
                </Form.Item>
            </Col>
            <Col xs={24} md={6}>
                <Form.Item name={["public", "modelChannel", "defaultVideoModel"]} label="默认视频模型">
                    <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={openedModelOptions} />
                </Form.Item>
            </Col>
            <Col xs={24} md={6}>
                <Form.Item name={["public", "modelChannel", "defaultTextModel"]} label="默认文本模型">
                    <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={openedModelOptions} />
                </Form.Item>
            </Col>
            <Col xs={24} md={6}>
                <Form.Item name={["public", "modelChannel", "defaultAudioModel"]} label="默认音频模型">
                    <Select showSearch={{ optionFilterProp: ["label", "value"] }} allowClear options={openedModelOptions} />
                </Form.Item>
            </Col>
            <Col span={24}>
                <Typography.Title level={5}>云端生成开关</Typography.Title>
                <Row gutter={16}>
                    <Col xs={24} md={6}>
                        <Form.Item name={["public", "modelChannel", "streamImages"]} label="流式传输" valuePropName="checked" extra="云端生图请求追加 stream。">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["public", "modelChannel", "responseFormatB64Json"]} label="返回 Base64 图片" valuePropName="checked" extra="Image API 追加 response_format: b64_json。">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["public", "modelChannel", "codexCli"]} label="Codex CLI 兼容" valuePropName="checked" extra="减少不兼容参数并追加防改写前缀。">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["public", "modelChannel", "videoGenerateAudio"]} label="视频音频生成" valuePropName="checked" extra="视频默认生成同步音频。">
                            <Switch />
                        </Form.Item>
                    </Col>
                </Row>
            </Col>
            <Col span={24}>
                <Typography.Title level={5}>云端画布偏好</Typography.Title>
                <Row gutter={16}>
                    <Col xs={24} md={6}>
                        <Form.Item name={["public", "modelChannel", "canvasImageCount"]} label="画布默认生图张数" extra="新建画布生图与配置节点默认张数，1–15。">
                            <InputNumber min={1} max={15} className="!w-full" stringMode />
                        </Form.Item>
                    </Col>
                    <Col span={24}>
                        <Form.Item name={["public", "modelChannel", "nodeRegenerateBehavior"]} label="已有内容的节点再次生成时">
                            <Radio.Group style={{ display: "grid", gridTemplateColumns: "repeat(2, minmax(0, 1fr))", width: "100%", gap: 8 }}>
                                <Radio value="overwrite">
                                    <span className="block text-sm font-medium">覆盖当前节点</span>
                                    <span className="mt-0.5 block text-xs opacity-60">直接替换该节点的内容和参数</span>
                                </Radio>
                                <Radio value="new-node">
                                    <span className="block text-sm font-medium">新建衍生节点</span>
                                    <span className="mt-0.5 block text-xs opacity-60">保留当前节点，新建节点承接结果</span>
                                </Radio>
                            </Radio.Group>
                        </Form.Item>
                    </Col>
                </Row>
            </Col>
            <Col span={24}>
                <Typography.Title level={5}>内置/系统提示词</Typography.Title>
                <Row gutter={16}>
                    <Col xs={24} md={12}>
                        <Form.Item name={["public", "modelChannel", "systemPrompts", "image"]} label="生图系统提示词">
                            <Input.TextArea rows={4} placeholder="会自动追加在生图提示词前，不在输入框中展示" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                        <Form.Item name={["public", "modelChannel", "systemPrompts", "video"]} label="视频系统提示词">
                            <Input.TextArea rows={4} placeholder="会自动追加在视频提示词前" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                        <Form.Item name={["public", "modelChannel", "systemPrompts", "text"]} label="文本/问答系统提示词">
                            <Input.TextArea rows={4} placeholder="用于画布问答、AI 文本等文本模型调用" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                        <Form.Item name={["public", "modelChannel", "systemPrompts", "workflow"]} label="工作流运行系统提示词">
                            <Input.TextArea rows={4} placeholder="用于工作流运行时补充统一创作要求" />
                        </Form.Item>
                    </Col>
                    <Col xs={24}>
                        <Form.Item name={["public", "modelChannel", "systemPrompts", "workflowAgent"]} label="工作流创建 Agent 系统提示词">
                            <Input.TextArea rows={6} placeholder="控制 AI 创建工作流的输出规范和默认参数" />
                        </Form.Item>
                    </Col>
                </Row>
                <Form.Item name={["public", "modelChannel", "systemPrompt"]} hidden>
                    <Input />
                </Form.Item>
            </Col>
        </Row>
    );
}
