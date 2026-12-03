"use client";

import { QuestionCircleOutlined } from "@ant-design/icons";
import { Card, Col, Flex, Form, Input, InputNumber, Row, Switch, Tooltip } from "antd";

export function BasicSettingsSection() {
    return (
        <Flex vertical gap={12}>
            <Card size="small" title="用户访问">
                <Row gutter={16}>
                    <Col xs={24} md={8}>
                        <Form.Item name={["public", "auth", "allowRegister"]} label="是否允许用户注册" extra="关闭后隐藏注册入口，注册接口也会拒绝新用户创建" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["public", "modelChannel", "allowCustomChannel"]} label="是否允许用户自定义渠道" extra="开启后，前端可提供用户自定义 baseUrl 直连模式" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                        <Form.Item name={["public", "modelChannel", "allowUserRemoteChannel"]} label="是否允许普通用户使用云端渠道" extra="关闭后，普通用户只能使用本地直连；管理员仍可使用云端渠道" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                </Row>
            </Card>
            <Card
                size="small"
                title={
                    <Flex align="center" gap={8}>
                        <span>登录页协议链接</span>
                        <Tooltip title="用于登录 / 注册页的「用户协议」「隐私政策」跳转，可为空则仅展示文案。">
                            <QuestionCircleOutlined className="cursor-help text-sm font-normal text-stone-400" />
                        </Tooltip>
                    </Flex>
                }
            >
                <Row gutter={16}>
                    <Col xs={24} md={12}>
                        <Form.Item name={["public", "auth", "legal", "termsUrl"]} label="用户协议">
                            <Input placeholder="https://..." />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                        <Form.Item name={["public", "auth", "legal", "privacyUrl"]} label="隐私政策">
                            <Input placeholder="https://..." />
                        </Form.Item>
                    </Col>
                </Row>
            </Card>
            <Card size="small" title="提示词定时同步">
                <Row gutter={16} align="middle">
                    <Col xs={24} md={8}>
                        <Form.Item name={["private", "promptSync", "enabled"]} label="开启定时同步" valuePropName="checked">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={16}>
                        <Form.Item name={["private", "promptSync", "cron"]} label="Cron 表达式" extra="默认每天 0 点同步内置 GitHub 远程提示词源">
                            <Input placeholder="0 0 * * *" />
                        </Form.Item>
                    </Col>
                </Row>
            </Card>
            <Card size="small" title="AI 调用日志">
                <Row gutter={16}>
                    <Col xs={24} md={6}>
                        <Form.Item name={["private", "aiLog", "localDirectReportEnabled"]} label="本地直连日志上报" valuePropName="checked" extra="关闭后本地直连不上报；云端渠道仍默认记录。">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["private", "aiLog", "cleanup", "enabled"]} label="开启自动清理" valuePropName="checked" extra="日志按天写入本地文件，不保存到 SQLite。">
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["private", "aiLog", "cleanup", "retentionDays"]} label="保留天数" extra="默认保留 14 天，超过后定时删除对应日期日志文件。">
                            <InputNumber min={1} precision={0} className="!w-full" />
                        </Form.Item>
                    </Col>
                    <Col xs={24} md={6}>
                        <Form.Item name={["private", "aiLog", "cleanup", "cron"]} label="清理 Cron">
                            <Input placeholder="0 3 * * *" />
                        </Form.Item>
                    </Col>
                </Row>
            </Card>
        </Flex>
    );
}
