import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Button, Card, Col, Flex, Form, InputNumber, Row, Select, Space, Switch, Tooltip, Typography } from "antd";
import { Activity, RefreshCw, Save } from "lucide-react";
import { useEffect } from "react";

import {
    fetchAdminRoutePolicy,
    runAdminChannelMonitor,
    saveAdminRoutePolicy,
    type AdminRoutePolicy,
} from "@/features/admin/services/gateway-policy";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";
import { GatewayFieldLabel as FieldLabel } from "./gateway-field-label";

const PROBE_MODE_OPTIONS = [
    { value: "passive_recovery", label: "被动探活恢复（推荐：平时零消耗，仅故障后探活解封）" },
    { value: "scheduled_all", label: "定时全量巡检（按间隔探测所有启用渠道密钥）" },
];

const DEFAULT_MONITOR_FIELDS: Partial<AdminRoutePolicy> = {
    monitorEnabled: false,
    monitorIntervalMinutes: 15,
    monitorConcurrency: 4,
    probeMode: "passive_recovery",
    autoDisableInvalidKey: true,
};

function formatRunTime(raw?: string): string {
    if (!raw) return "尚未执行";
    const d = new Date(raw);
    return Number.isNaN(d.getTime()) ? "尚未执行" : d.toLocaleString("zh-CN");
}

/** 渠道自动巡检与故障被动恢复配置卡（归属 channels 模块自治）。 */
export function ChannelMonitorCard() {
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
        mutationFn: async (values: Partial<AdminRoutePolicy>) => {
            const base = query.data;
            if (!base) {
                throw new Error("请先刷新读取当前策略后再保存");
            }
            return saveAdminRoutePolicy({
                ...base,
                monitorEnabled: Boolean(values.monitorEnabled),
                monitorIntervalMinutes: Number(values.monitorIntervalMinutes ?? base.monitorIntervalMinutes ?? 15),
                monitorConcurrency: Number(values.monitorConcurrency ?? base.monitorConcurrency ?? 4),
                probeMode: values.probeMode === "scheduled_all" ? "scheduled_all" : "passive_recovery",
                autoDisableInvalidKey: Boolean(values.autoDisableInvalidKey),
            });
        },
        onSuccess: (saved) => {
            queryClient.setQueryData(["admin", "channels", "route-policy", userId], saved);
            form.setFieldsValue(saved);
            message.success("渠道巡检策略已保存");
        },
        onError: (err) => {
            message.error(queryErrorMessage(err, "保存巡检策略失败"));
        },
    });

    const runMutation = useMutation({
        mutationFn: () => runAdminChannelMonitor("probe"),
        onSuccess: (summary) => {
            void query.refetch();
            message.success(
                `执行完成：检查 ${summary.channelsCount} 个渠道 · 探活 ${summary.probedKeys} 密钥（恢复 ${summary.recoveredKeys} / 自动停用 ${summary.disabledKeys}）`,
            );
        },
        onError: (err) => {
            message.error(queryErrorMessage(err, "触发巡检失败"));
        },
    });

    const errText = queryErrorMessage(query.error, "");

    return (
        <Card
            variant="borderless"
            title="渠道自动巡检与被动恢复"
            extra={
                <Space wrap>
                    <Tooltip title="刷新">
                        <Button
                            icon={<RefreshCw size={14} />}
                            loading={query.isFetching && !query.isPending}
                            onClick={() => void query.refetch()}
                            aria-label="刷新巡检策略"
                        />
                    </Tooltip>
                    <Button
                        icon={<Activity size={14} />}
                        loading={runMutation.isPending}
                        onClick={() => runMutation.mutate()}
                    >
                        立即巡检测活
                    </Button>
                    <Button
                        type="primary"
                        icon={<Save size={14} />}
                        loading={saveMutation.isPending}
                        onClick={() => form.submit()}
                    >
                        保存巡检策略
                    </Button>
                </Space>
            }
            loading={query.isLoading}
        >
            {errText ? (
                <Flex align="center" gap={8} className="mb-4">
                    <Typography.Text type="danger">读取巡检策略失败：{errText}</Typography.Text>
                    <Button size="small" onClick={() => void query.refetch()}>
                        重试
                    </Button>
                </Flex>
            ) : null}

            <Form form={form} layout="vertical" initialValues={DEFAULT_MONITOR_FIELDS} onFinish={(v) => saveMutation.mutate(v)}>
                <Flex justify="space-between" align="center" wrap="wrap" gap={8} className="mb-3">
                    <Typography.Text strong className="text-sm">
                        自动连通性巡检与被动恢复
                    </Typography.Text>
                    <Typography.Text type="secondary" className="text-xs">
                        上次巡检：{formatRunTime(query.data?.lastMonitorRunAt)}
                    </Typography.Text>
                </Flex>

                <Row gutter={[16, 4]}>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="monitorEnabled"
                            label={<FieldLabel title="启用后台定时巡检" tip="由后台分布式锁单例 Worker 周期运行；关闭时仅保留常规 TTL 自动解封" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="monitorIntervalMinutes"
                            label={<FieldLabel title="巡检间隔" tip="后台巡检触发周期，范围 5 ~ 1440 分钟" />}
                        >
                            <InputNumber min={5} max={1440} suffix="分钟" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="monitorConcurrency"
                            label={<FieldLabel title="并发探测上限" tip="单次巡检同时发往上游的最大探测并发数，范围 1 ~ 16" />}
                        >
                            <InputNumber min={1} max={16} suffix="并发" style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12} lg={6}>
                        <Form.Item
                            name="autoDisableInvalidKey"
                            label={<FieldLabel title="失效/欠费自动停用单 Key" tip="遇到明确 401 鉴权失败或欠费停用关键词时，仅自动停用该把 Key，不影响同渠道其他健康 Key" />}
                            valuePropName="checked"
                        >
                            <Switch />
                        </Form.Item>
                    </Col>
                    <Col xs={24}>
                        <Form.Item
                            name="probeMode"
                            label={<FieldLabel title="探测恢复模式" tip="被动恢复模式平时不主动探测健康 Key（零消耗），故障熔断后由后台探活确认恢复再放回流量池" />}
                        >
                            <Select options={PROBE_MODE_OPTIONS} style={{ width: "100%" }} />
                        </Form.Item>
                    </Col>
                </Row>
            </Form>
        </Card>
    );
}
