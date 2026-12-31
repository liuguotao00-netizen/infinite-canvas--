import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Card, Checkbox, Col, Divider, Flex, Form, Input, InputNumber, Row, Select, Space, Switch, Tag, Tooltip, Typography } from "antd";
import { RefreshCw, Save } from "lucide-react";
import { useEffect, useMemo } from "react";

import {
    fetchAdminGenerationPolicy,
    saveAdminGenerationPolicy,
    type AdminGenerationPolicy,
} from "@/features/admin/services/gateway-policy";
import { queryErrorMessage } from "@/shared/api/client";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { GatewayFieldLabel as FieldLabel } from "./gateway-field-label";

const DEFAULT_GENERATION_POLICY: AdminGenerationPolicy = {
    imageCompress: {
        enabled: false,
        minTriggerKB: 4096,
        maxLongSidePx: 2048,
        jpegQuality: 88,
    },
    moderation: {
        enabled: false,
        blockedKeywords: [],
        remoteEnabled: false,
        remoteEndpointUrl: "",
        remoteApiKeySet: false,
        remoteModel: "omni-moderation-latest",
        timeoutSeconds: 5,
        failOpen: true,
        checkImages: false,
        blockedCategories: [],
    },
};

const MODERATION_CATEGORIES = [
    { value: "sexual", label: "色情 (sexual)" },
    { value: "sexual/minors", label: "未成年人色情 (sexual/minors)" },
    { value: "violence", label: "暴力 (violence)" },
    { value: "violence/graphic", label: "血腥暴力 (violence/graphic)" },
    { value: "hate", label: "仇恨 (hate)" },
    { value: "harassment", label: "骚扰 (harassment)" },
    { value: "self-harm", label: "自我伤害 (self-harm)" },
    { value: "illicit", label: "违法行为 (illicit)" },
    { value: "illicit/violent", label: "暴力违法 (illicit/violent)" },
];

function normalizeEndpointUrl(raw?: string): string {
    const trimmed = String(raw || "")
        .trim()
        .replace(/\/+$/, "");
    if (!trimmed) return "";
    try {
        const parsed = new URL(trimmed);
        return `${parsed.protocol.toLowerCase()}//${parsed.host.toLowerCase()}${parsed.pathname.replace(/\/+$/, "")}${parsed.search}`;
    } catch {
        return trimmed;
    }
}

/** 请求前置管线配置卡：Go 原生参考图自动内存压缩 + 事务前内容合规审核（归属 generation 域，独立于存储配额）。 */
export function GenerationSafetyCard() {
    const userId = useUserStore((state) => state.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [form] = Form.useForm<AdminGenerationPolicy>();
    const remoteEnabled = Form.useWatch(["moderation", "remoteEnabled"], form);
    const watchedEndpointUrl = Form.useWatch(["moderation", "remoteEndpointUrl"], form);
    const clearRemoteApiKey = Form.useWatch(["moderation", "clearRemoteApiKey"], form) === true;

    const query = useQuery({
        queryKey: ["admin", "generation-policy", userId],
        queryFn: ({ signal }) => fetchAdminGenerationPolicy(signal),
        enabled: Boolean(userId),
    });

    useEffect(() => {
        if (query.data) {
            form.setFieldsValue({
                ...query.data,
                moderation: {
                    ...query.data.moderation,
                    remoteApiKey: "",
                    clearRemoteApiKey: false,
                },
            });
        }
    }, [form, query.data]);

    const saveMutation = useMutation({
        mutationFn: saveAdminGenerationPolicy,
        onSuccess: (saved) => {
            queryClient.setQueryData(["admin", "generation-policy", userId], saved);
            form.setFieldsValue({
                ...saved,
                moderation: { ...saved.moderation, remoteApiKey: "", clearRemoteApiKey: false },
            });
            void useConfigStore
                .getState()
                .loadPublicSettings()
                .catch(() => undefined);
            message.success("生成前置安全与参考图压缩策略已保存");
        },
        onError: (err) => {
            message.error(queryErrorMessage(err, "保存生成前置策略失败"));
        },
    });

    const errText = queryErrorMessage(query.error, "");
    const keySet = Boolean(query.data?.moderation.remoteApiKeySet);
    const savedEndpointUrl = query.data?.moderation.remoteEndpointUrl ?? "";
    const endpointUrlChanged = useMemo(() => {
        if (!savedEndpointUrl.trim()) return false;
        return normalizeEndpointUrl(watchedEndpointUrl) !== normalizeEndpointUrl(savedEndpointUrl);
    }, [savedEndpointUrl, watchedEndpointUrl]);
    const mustRefillRemoteKey = Boolean(remoteEnabled && keySet && endpointUrlChanged && !clearRemoteApiKey);

    return (
        <Card
            variant="borderless"
            title="请求前置处理管线（参考图压缩与内容合规审核）"
            extra={
                <Space>
                    <Tooltip title="刷新">
                        <Button
                            icon={<RefreshCw size={14} />}
                            loading={query.isFetching && !query.isPending}
                            onClick={() => void query.refetch()}
                            aria-label="刷新前置策略"
                        />
                    </Tooltip>
                    <Button
                        type="primary"
                        icon={<Save size={14} />}
                        loading={saveMutation.isPending}
                        onClick={() => form.submit()}
                    >
                        保存前置策略
                    </Button>
                </Space>
            }
            loading={query.isLoading}
        >
            {errText ? (
                <Flex align="center" gap={8} className="mb-4">
                    <Typography.Text type="danger">读取前置策略失败：{errText}</Typography.Text>
                    <Button size="small" onClick={() => void query.refetch()}>
                        重试
                    </Button>
                </Flex>
            ) : null}

            <Form
                form={form}
                layout="vertical"
                initialValues={DEFAULT_GENERATION_POLICY}
                onFinish={(values) =>
                    saveMutation.mutate({
                        ...values,
                        moderation: {
                            ...values.moderation,
                            blockedKeywords: values.moderation?.blockedKeywords ?? [],
                            blockedCategories: values.moderation?.blockedCategories ?? [],
                        },
                    })
                }
            >
                <Typography.Text strong className="mb-3 block text-sm">
                    上游参考图自动压缩
                </Typography.Text>
                <Row gutter={[16, 4]}>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name={["imageCompress", "enabled"]}
                            label={<FieldLabel title="启用参考图自动压缩" tip="仅在内存中收敛发往上游的临时载荷，绝不改动用户画布原图；透明图保 PNG，不透明转 JPEG" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name={["imageCompress", "minTriggerKB"]}
                            label={<FieldLabel title="触发压缩体积阈值" tip="参考图不小于此体积或超过目标模型单图上限时自动触发压缩" />}
                        >
                            <InputNumber min={64} max={32768} suffix="KB" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name={["imageCompress", "maxLongSidePx"]}
                            label={<FieldLabel title="最长边缩放上限" tip="超出最长边时等比缩放，范围 512 ~ 8192 px" />}
                        >
                            <InputNumber min={512} max={8192} suffix="px" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name={["imageCompress", "jpegQuality"]}
                            label={<FieldLabel title="JPEG 编码质量" tip="范围 50 ~ 98，默认 88" />}
                        >
                            <InputNumber min={50} max={98} suffix="%" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                </Row>

                <Divider className="my-4" />

                <Typography.Text strong className="mb-3 block text-sm">
                    事务前内容合规审核
                </Typography.Text>
                <Row gutter={[16, 4]}>
                    <Col xs={24} sm={8}>
                        <Form.Item
                            name={["moderation", "enabled"]}
                            label={<FieldLabel title="启用前置内容审核" tip="在算力冻结事务前校验，命中违规直接返回 400（零扣费、零污染上游 API Key）" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                        <Form.Item
                            name={["moderation", "remoteEnabled"]}
                            label={<FieldLabel title="启用远程 Moderation 审核接口" tip="兼容 OpenAI /v1/moderations 协议，在本地敏感词通过后进一步语义复核" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                        <Form.Item
                            name={["moderation", "failOpen"]}
                            label={<FieldLabel title="审核服务异常时放行" tip="开启 (Fail-Open) 表示审核接口超时/故障时不阻断业务；关闭则严格阻断" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                </Row>

                <Form.Item
                    name={["moderation", "blockedKeywords"]}
                    label={<FieldLabel title="L1 本地敏感词" tip="毫秒级内存匹配，命中直接拒绝且无需请求外部审核服务；输入后回车添加" />}
                    className={remoteEnabled ? undefined : "mb-0"}
                >
                    <Select mode="tags" tokenSeparators={[",", "\n"]} placeholder="输入违禁词后回车添加" style={{ width: "100%" }} />
                </Form.Item>

                {remoteEnabled ? (
                    <div className="rounded-lg border border-zinc-200 p-4 dark:border-zinc-800">
                        {endpointUrlChanged && keySet ? (
                            <Alert
                                type="warning"
                                showIcon
                                className="mb-3"
                                title="审核接口地址已变更，必须重新填写 API Key"
                                description="为防止旧审核凭据外泄到新地址，保存时不能沿用原加密密钥；请重新填写新 API Key，或勾选下方清除已存储密钥。"
                            />
                        ) : null}
                        <Row gutter={[16, 4]}>
                            <Col xs={24} md={12}>
                                <Form.Item
                                    name={["moderation", "remoteEndpointUrl"]}
                                    label={<FieldLabel title="远程审核接口地址" tip="禁止内网/环回地址；变更地址时须重新填写 API Key" />}
                                    rules={[
                                        { required: true, whitespace: true, message: "开启远程审核时必须填写接口地址" },
                                        {
                                            validator: (_, value?: string) => {
                                                const text = String(value || "").trim();
                                                if (!text) return Promise.resolve();
                                                try {
                                                    const parsed = new URL(text);
                                                    if (parsed.protocol === "http:" || parsed.protocol === "https:") {
                                                        return Promise.resolve();
                                                    }
                                                } catch {
                                                    // 解析失败直接提示
                                                }
                                                return Promise.reject(new Error("请输入合法的 http:// 或 https:// 审核接口地址"));
                                            },
                                        },
                                    ]}
                                >
                                    <Input placeholder="https://api.openai.com/v1/moderations" style={{ width: "100%" }} />
                                </Form.Item>
                            </Col>
                            <Col xs={24} md={12}>
                                <Form.Item name={["moderation", "remoteModel"]} label="审核模型标识">
                                    <Input placeholder="omni-moderation-latest" style={{ width: "100%" }} />
                                </Form.Item>
                            </Col>
                            <Col xs={24} md={12}>
                                <Form.Item
                                    name={["moderation", "remoteApiKey"]}
                                    dependencies={[["moderation", "remoteEndpointUrl"], ["moderation", "clearRemoteApiKey"]]}
                                    label={
                                        <Flex align="center" gap={8}>
                                            <span>审核接口 API Key</span>
                                            {keySet ? <Tag color="green">已加密保存</Tag> : <Tag>未配置</Tag>}
                                        </Flex>
                                    }
                                    extra={
                                        mustRefillRemoteKey
                                            ? "安全规则：修改远程审核地址时必须重新输入新 API Key，或勾选下方清除密钥。"
                                            : undefined
                                    }
                                    rules={
                                        mustRefillRemoteKey
                                            ? [{ required: true, whitespace: true, message: "修改远程审核接口地址时必须重新填写 API Key，或勾选清除密钥" }]
                                            : []
                                    }
                                >
                                    <Input.Password
                                        disabled={clearRemoteApiKey}
                                        placeholder={
                                            endpointUrlChanged && keySet
                                                ? "接口地址已变更，请重新输入新 API Key"
                                                : "输入新密钥以更新（留空则保持不变）"
                                        }
                                        autoComplete="new-password"
                                        style={{ width: "100%" }}
                                    />
                                </Form.Item>
                            </Col>
                            <Col xs={12} md={6}>
                                <Form.Item name={["moderation", "timeoutSeconds"]} label="审核超时">
                                    <InputNumber min={1} max={30} suffix="秒" style={{ width: "100%" }} />
                                </Form.Item>
                            </Col>
                            <Col xs={12} md={6}>
                                <Form.Item name={["moderation", "checkImages"]} label="同时送审参考图" valuePropName="checked">
                                    <Switch />
                                </Form.Item>
                            </Col>
                        </Row>
                        {keySet ? (
                            <Form.Item name={["moderation", "clearRemoteApiKey"]} valuePropName="checked" className="mb-3">
                                <Checkbox>保存时清除已存储的审核 API Key</Checkbox>
                            </Form.Item>
                        ) : null}
                        <Form.Item
                            name={["moderation", "blockedCategories"]}
                            label={<FieldLabel title="指定拦截类别" tip="留空表示拦截所有 flagged=true 的请求" />}
                            className="mb-0"
                        >
                            <Select
                                mode="multiple"
                                allowClear
                                options={MODERATION_CATEGORIES}
                                placeholder="留空拦截全部违规类别"
                                style={{ width: "100%" }}
                            />
                        </Form.Item>
                    </div>
                ) : null}
            </Form>
        </Card>
    );
}
