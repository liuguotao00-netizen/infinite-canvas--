"use client";

import { Col, Form, Input, Row, Typography } from "antd";

export function PublicModelSection() {
    return (
        <Row gutter={16}>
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
