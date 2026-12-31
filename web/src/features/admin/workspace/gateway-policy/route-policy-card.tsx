import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Card, Col, Divider, Flex, Form, InputNumber, Row, Select, Space, Switch, Tooltip, Typography } from "antd";
import { Plus, RefreshCw, RotateCcw, Save, Trash2 } from "lucide-react";
import { useEffect } from "react";

import {
    fetchAdminRoutePolicy,
    saveAdminRoutePolicy,
    type AdminRoutePolicy,
} from "@/features/admin/services/gateway-policy";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";
import { GatewayFieldLabel as FieldLabel } from "./gateway-field-label";

const PRESET_ERROR_KEYWORDS = [
    "insufficient_quota",
    "quota_exceeded",
    "credit balance is too low",
    "account_deactivated",
    "arrearage",
    "billing_not_active",
    "余额不足",
    "额度不足",
    "账户已停用",
    "账户欠费",
];

const DEFAULT_ROUTE_POLICY: AdminRoutePolicy = {
    affinityEnabled: true,
    affinityTtlSeconds: 600,
    affinitySwitchOnSuccess: true,
    maxFailoverAttempts: 4,
    statusCodeRules: [
        { startCode: 401, endCode: 401, scope: "channel", ttlSeconds: 600 },
        { startCode: 403, endCode: 403, scope: "channel", ttlSeconds: 600 },
        { startCode: 404, endCode: 404, scope: "channel_model", ttlSeconds: 600 },
        { startCode: 429, endCode: 429, scope: "channel", ttlSeconds: 30 },
    ],
    rateLimitMaxTtlSeconds: 600,
    keywordCircuitEnabled: true,
    keywordCircuitScope: "channel",
    keywordCircuitTtlSeconds: 600,
    blockedErrorKeywords: PRESET_ERROR_KEYWORDS,
    monitorEnabled: false,
    monitorIntervalMinutes: 15,
    monitorConcurrency: 4,
    probeMode: "passive_recovery",
    autoDisableInvalidKey: true,
};

const SCOPE_OPTIONS = [
    { value: "channel", label: "熔断整条渠道" },
    { value: "channel_model", label: "仅熔断单模型" },
];

/** 渠道亲和性与动态容错熔断策略配置卡（归属 channels 模块自治，风格对齐 /admin/runtime-policy）。 */
export function RoutePolicyCard() {
    const userId = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [form] = Form.useForm<AdminRoutePolicy>();

    const query = useQuery({
        queryKey: ["admin", "channels", "route-policy", userId],
        queryFn: ({ signal }) => fetchAdminRoutePolicy(signal),
        enabled: Boolean(userId),
    });

    useEffect(() => {
        if (query.data) form.setFieldsValue(query.data);
    }, [form, query.data]);

    const saveMutation = useMutation({
        mutationFn: saveAdminRoutePolicy,
        onSuccess: (saved) => {
            queryClient.setQueryData(["admin", "channels", "route-policy", userId], saved);
            form.setFieldsValue(saved);
            message.success("渠道路由亲和与熔断策略已保存并热生效");
        },
        onError: (err) => {
            message.error(queryErrorMessage(err, "保存渠道路由策略失败"));
        },
    });

    const handleFinish = (values: AdminRoutePolicy) => {
        const base = query.data ?? DEFAULT_ROUTE_POLICY;
        saveMutation.mutate({
            ...base,
            ...values,
            statusCodeRules: (values.statusCodeRules ?? []).filter(
                (r) => r && Number.isFinite(r.startCode) && Number.isFinite(r.endCode),
            ),
            blockedErrorKeywords: values.blockedErrorKeywords ?? [],
        });
    };

    const errText = queryErrorMessage(query.error, "");

    return (
        <Card
            variant="borderless"
            title="渠道路由亲和与容错熔断策略"
            extra={
                <Space>
                    <Tooltip title="刷新">
                        <Button
                            icon={<RefreshCw size={14} />}
                            loading={query.isFetching && !query.isPending}
                            onClick={() => void query.refetch()}
                            aria-label="刷新路由策略"
                        />
                    </Tooltip>
                    <Button
                        type="primary"
                        icon={<Save size={14} />}
                        loading={saveMutation.isPending}
                        onClick={() => form.submit()}
                    >
                        保存路由策略
                    </Button>
                </Space>
            }
            loading={query.isLoading}
        >
            {errText ? (
                <Flex align="center" gap={8} className="mb-4">
                    <Typography.Text type="danger">读取路由策略失败：{errText}</Typography.Text>
                    <Button size="small" onClick={() => void query.refetch()}>
                        重试
                    </Button>
                </Flex>
            ) : null}

            <Form form={form} layout="vertical" initialValues={DEFAULT_ROUTE_POLICY} onFinish={handleFinish}>
                <Typography.Text strong className="mb-3 block text-sm">
                    会话渠道亲和性
                </Typography.Text>
                <Row gutter={[16, 4]}>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="affinityEnabled"
                            label={<FieldLabel title="启用渠道亲和" tip="同会话连续步优先命中同渠道，提升上游 Prompt Cache 命中率" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="affinityTtlSeconds"
                            label={<FieldLabel title="粘性保持时长" tip="同会话亲和记录有效时长，范围 60 ~ 86400 秒" />}
                        >
                            <InputNumber min={60} max={86400} suffix="秒" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="affinitySwitchOnSuccess"
                            label={<FieldLabel title="切线成功后迁移粘性" tip="故障自动切换备用渠道成功后，将后续会话粘性指向新渠道" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="maxFailoverAttempts"
                            label={<FieldLabel title="未受理最大切线尝试数" tip="仅在确认未提交且未吐字前触发无感切线，含首次尝试，范围 1 ~ 5" />}
                        >
                            <InputNumber min={1} max={5} suffix="次" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                </Row>

                <Divider className="my-4" />

                <Flex justify="space-between" align="center" wrap="wrap" gap={12} className="mb-3">
                    <Typography.Text strong className="text-sm">
                        上游 HTTP 状态码区间熔断规则
                    </Typography.Text>
                    <Flex align="center" gap={8}>
                        <FieldLabel title="429 Retry-After 封顶" tip="上游返回 429 与 Retry-After 响应头时，熔断时长不超过此上限" />
                        <Form.Item name="rateLimitMaxTtlSeconds" noStyle>
                            <InputNumber min={5} max={86400} suffix="秒" style={{ width: 120 }} />
                        </Form.Item>
                    </Flex>
                </Flex>

                <Form.List name="statusCodeRules">
                    {(fields, { add, remove }) => (
                        <Flex vertical gap={8}>
                            {fields.length > 0 ? (
                                <Row gutter={12} className="px-1 text-xs text-zinc-500">
                                    <Col xs={6} md={5}>起始状态码</Col>
                                    <Col xs={6} md={5}>结束状态码</Col>
                                    <Col xs={6} md={7}>熔断粒度</Col>
                                    <Col xs={4} md={5}>熔断时长</Col>
                                    <Col xs={2} md={2} className="text-right">操作</Col>
                                </Row>
                            ) : null}
                            {fields.map((field) => (
                                <Row key={field.key} gutter={12} align="middle">
                                    <Col xs={6} md={5}>
                                        <Form.Item name={[field.name, "startCode"]} noStyle rules={[{ required: true }]}>
                                            <InputNumber min={400} max={599} placeholder="如 401" style={{ width: "100%" }} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={6} md={5}>
                                        <Form.Item name={[field.name, "endCode"]} noStyle rules={[{ required: true }]}>
                                            <InputNumber min={400} max={599} placeholder="如 401" style={{ width: "100%" }} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={6} md={7}>
                                        <Form.Item name={[field.name, "scope"]} noStyle rules={[{ required: true }]}>
                                            <Select options={SCOPE_OPTIONS} style={{ width: "100%" }} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={4} md={5}>
                                        <Form.Item name={[field.name, "ttlSeconds"]} noStyle rules={[{ required: true }]}>
                                            <InputNumber min={5} max={86400} suffix="秒" style={{ width: "100%" }} />
                                        </Form.Item>
                                    </Col>
                                    <Col xs={2} md={2} className="text-right">
                                        <Button
                                            type="text"
                                            danger
                                            icon={<Trash2 size={14} />}
                                            aria-label="删除状态码规则"
                                            onClick={() => remove(field.name)}
                                        />
                                    </Col>
                                </Row>
                            ))}
                            <div>
                                <Button
                                    icon={<Plus size={14} />}
                                    onClick={() => add({ startCode: 500, endCode: 504, scope: "channel_model", ttlSeconds: 30 })}
                                >
                                    新增状态码规则
                                </Button>
                            </div>
                        </Flex>
                    )}
                </Form.List>

                <Divider className="my-4" />

                <Flex justify="space-between" align="center" wrap="wrap" gap={12} className="mb-3">
                    <Typography.Text strong className="text-sm">
                        上游报错正文关键词熔断
                    </Typography.Text>
                    <Button
                        icon={<RotateCcw size={13} />}
                        onClick={() => form.setFieldValue("blockedErrorKeywords", PRESET_ERROR_KEYWORDS)}
                    >
                        恢复推荐欠费词条
                    </Button>
                </Flex>

                <Row gutter={[16, 4]}>
                    <Col xs={24} sm={8}>
                        <Form.Item
                            name="keywordCircuitEnabled"
                            label={<FieldLabel title="启用关键词熔断" tip="自动摘除返回 200/400/500 但正文夹带欠费或账号停用文案的渠道" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                        <Form.Item name="keywordCircuitScope" label="命中熔断粒度">
                            <Select options={SCOPE_OPTIONS} style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                        <Form.Item name="keywordCircuitTtlSeconds" label="关键词熔断时长">
                            <InputNumber min={5} max={86400} suffix="秒" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                </Row>

                <Form.Item
                    name="blockedErrorKeywords"
                    label={<FieldLabel title="触发熔断的报错关键词" tip="不区分大小写，输入后回车添加；任意上游报错正文命中以下子串时立即熔断" />}
                    className="mb-0"
                >
                    <Select
                        mode="tags"
                        tokenSeparators={[",", "\n"]}
                        placeholder="输入关键词后回车添加，如 insufficient_quota、余额不足"
                        style={{ width: "100%" }}
                    />
                </Form.Item>
            </Form>
        </Card>
    );
}
