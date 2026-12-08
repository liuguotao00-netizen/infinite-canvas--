"use client";

import { Col, Form, Input, Row, Select, Typography, type FormInstance } from "antd";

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