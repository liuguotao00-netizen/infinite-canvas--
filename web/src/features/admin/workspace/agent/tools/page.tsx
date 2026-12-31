import { Alert, App, Button, Card, Flex, Input, Select, Space, Switch, Table, Tag, Tooltip, Typography, type TableColumnsType } from "antd";
import { CircleAlert, CircleCheck, RefreshCw, Save, Search, Undo2 } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState, type HTMLAttributes } from "react";
import { useBlocker } from "react-router";

import { fetchAdminAgentTools, saveAdminAgentTools, type AdminAgentToolItem } from "@/features/admin";
import {
    agentToolConditionText,
    agentToolEffectiveStatus,
    agentToolRiskLabel,
    agentToolStatusLabel,
    agentToolTitle,
    batchSetToolsDisabled,
    countAgentToolStates,
    filterAgentTools,
    groupAgentTools,
    isToolDisabled,
    normalizeDisabledTools,
    sameDisabledTools,
    savedPolicyMatches,
    type AgentToolStatusFilter,
} from "@/features/admin/lib/agent-tools";
import { ApiError, queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

const IMPACT_DESCRIPTION = "管理员开关保存后立即生效，仅影响后续模型暴露与工具执行；不删除已有画布、生成结果和工具调用历史；已提交的媒体任务继续按原流程执行和计费，不会自动取消或退款。";

const STATUS_FILTER_OPTIONS: Array<{ value: AgentToolStatusFilter; label: string }> = [
    { value: "all", label: "全部状态" },
    { value: "enabled", label: "已启用" },
    { value: "disabled", label: "已禁用" },
    { value: "conditional", label: "条件可用" },
];

function statusTone(status: ReturnType<typeof agentToolEffectiveStatus>) {
    if (status === "disabled") return "error";
    if (status === "conditional") return "warning";
    return "success";
}

export default function AdminAgentToolsPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const queryKey = useMemo(() => ["admin", "agent-tools", token] as const, [token]);
    const [draftDisabled, setDraftDisabled] = useState<string[] | null>(null);
    const [keyword, setKeyword] = useState("");
    const [statusFilter, setStatusFilter] = useState<AgentToolStatusFilter>("all");
    const [domainFilter, setDomainFilter] = useState("all");
    const [saveError, setSaveError] = useState("");

    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) => fetchAdminAgentTools(signal),
        enabled: Boolean(token),
    });

    useEffect(() => {
        if (query.data && draftDisabled === null) {
            setDraftDisabled(normalizeDisabledTools(query.data.disabledTools || []));
        }
    }, [query.data, draftDisabled]);

    const saved = query.data;
    const savedDisabled = useMemo(() => normalizeDisabledTools(saved?.disabledTools || []), [saved]);
    const currentDisabled = useMemo(() => normalizeDisabledTools(draftDisabled || []), [draftDisabled]);
    const dirty = Boolean(saved && draftDisabled !== null && !sameDisabledTools(draftDisabled, savedDisabled));

    const saveMutation = useMutation({
        mutationFn: async ({ expectedRevision, disabledTools }: { expectedRevision: number; disabledTools: string[] }) => {
            const response = await saveAdminAgentTools({ expectedRevision, disabledTools });
            if (!savedPolicyMatches(response, expectedRevision, disabledTools)) {
                throw new Error("服务端返回的工具配置与本次保存内容不一致，请重新读取后核对");
            }
            return response;
        },
        onSuccess: (response) => {
            queryClient.setQueryData(queryKey, response);
            setDraftDisabled(normalizeDisabledTools(response.disabledTools || []));
            setSaveError("");
            message.success("Agent 工具配置已保存，后续模型步骤和工具调用立即生效");
        },
        onError: (error) => {
            if (error instanceof ApiError && error.status === 409) {
                const text = "配置已被其他管理员修改，请刷新后重新确认";
                setSaveError(text);
                message.error(text);
                return;
            }
            const text = error instanceof Error ? error.message : "保存 Agent 工具配置失败";
            setSaveError(text);
            message.error(text);
        },
    });

    const savingNow = saveMutation.isPending;
    const refreshing = query.isFetching && !query.isPending;
    const loading = query.isPending;
    const loadError = query.isError ? queryErrorMessage(query.error, "读取 Agent 工具配置失败") : "";

    // 离开拦截：有未保存修改时提示确认。
    const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && !savingNow && currentLocation.pathname !== nextLocation.pathname);
    useEffect(() => {
        if (blocker.state !== "blocked") return;
        modal.confirm({
            title: "放弃 Agent 工具配置调整？",
            content: "当前有未保存的工具开关修改，离开后将丢失。",
            okText: "放弃调整",
            cancelText: "继续编辑",
            onOk: () => blocker.proceed(),
            onCancel: () => blocker.reset(),
        });
    }, [blocker, modal]);
    useEffect(() => {
        if (!dirty) return;
        const handler = (event: BeforeUnloadEvent) => {
            event.preventDefault();
            event.returnValue = "";
        };
        window.addEventListener("beforeunload", handler);
        return () => window.removeEventListener("beforeunload", handler);
    }, [dirty]);

    const tools = saved?.tools || [];
    const domains = useMemo(() => groupAgentTools(tools).map(({ meta }) => ({ value: meta.key, label: meta.label })), [tools]);
    const domainLabels = useMemo(() => new Map(domains.map((item) => [item.value, item.label])), [domains]);
    const baseFilteredTools = useMemo(() => filterAgentTools(tools, keyword, statusFilter, currentDisabled), [tools, keyword, statusFilter, currentDisabled]);
    const filteredTools = useMemo(
        () => (domainFilter === "all" ? baseFilteredTools : baseFilteredTools.filter((item) => item.domain === domainFilter)),
        [baseFilteredTools, domainFilter],
    );
    const counts = useMemo(() => countAgentToolStates(tools, currentDisabled), [tools, currentDisabled]);
    const hasFilter = Boolean(keyword.trim()) || statusFilter !== "all" || domainFilter !== "all";

    const doRefresh = async (announce = true) => {
        const result = await query.refetch();
        if (result.isSuccess) {
            setDraftDisabled(normalizeDisabledTools(result.data.disabledTools || []));
            setSaveError("");
            if (announce) message.success("已重新读取当前工具配置");
        } else if (result.isError) {
            message.error(queryErrorMessage(result.error, "读取 Agent 工具配置失败"));
        }
    };

    const requestRefresh = () => {
        if (!dirty) {
            void doRefresh();
            return;
        }
        modal.confirm({
            title: "重新读取工具配置？",
            content: "重新读取会丢弃当前未保存的工具开关调整。",
            okText: "重新读取",
            cancelText: "取消",
            onOk: () => doRefresh(),
        });
    };

    const setToolEnabled = (name: string, enabled: boolean) => {
        if (!draftDisabled) return;
        setSaveError("");
        setDraftDisabled(batchSetToolsDisabled(draftDisabled, [name], !enabled));
    };

    const batchSetVisible = (items: AdminAgentToolItem[], enabled: boolean) => {
        if (!draftDisabled || !items.length) return;
        setSaveError("");
        setDraftDisabled(batchSetToolsDisabled(draftDisabled, items.map((item) => item.name), !enabled));
    };

    const clearFilters = () => {
        setKeyword("");
        setStatusFilter("all");
        setDomainFilter("all");
    };

    const resetDraft = () => {
        if (!saved) return;
        setDraftDisabled(normalizeDisabledTools(saved.disabledTools || []));
        setSaveError("");
        message.info("已撤销未保存的调整");
    };

    const save = () => {
        if (!saved || draftDisabled === null || !dirty || savingNow) return;
        const nextDisabled = normalizeDisabledTools(draftDisabled);
        const willDisableSkillRead = nextDisabled.includes("read_skill_file") && !saved.disabledTools.includes("read_skill_file");
        const willDisableSkillSearch = nextDisabled.includes("skill_search") && !saved.disabledTools.includes("skill_search");
        const willDisableAll = tools.length > 0 && nextDisabled.length === tools.length;
        const submit = () => saveMutation.mutate({ expectedRevision: saved.revision, disabledTools: nextDisabled });
        if (willDisableAll) {
            modal.confirm({
                title: "禁用全部 Agent 工具？",
                content: `禁用全部工具后，Agent 只能进行纯文本回复，不能读写画布、生成媒体、检索知识/技能或向用户提问。${IMPACT_DESCRIPTION}`,
                okText: "确认全部禁用",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: submit,
            });
            return;
        }
        if (willDisableSkillRead && willDisableSkillSearch) {
            modal.confirm({
                title: "禁用技能检索与读取工具？",
                content: `禁用 skill_search 与 read_skill_file 后，Agent 无法检索技能库也无法读取技能文档（SKILL.md 及附属参考文件），全部技能均不会生效。${IMPACT_DESCRIPTION}`,
                okText: "确认禁用",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: submit,
            });
            return;
        }
        if (willDisableSkillSearch) {
            modal.confirm({
                title: "禁用 skill_search？",
                content: `禁用后 Agent 无法主动搜索技能库发现适用技能，仅固定或点名的技能可通过 read_skill_file 读取。${IMPACT_DESCRIPTION}`,
                okText: "确认禁用",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: submit,
            });
            return;
        }
        if (willDisableSkillRead) {
            modal.confirm({
                title: "禁用 read_skill_file？",
                content: `禁用后 Agent 无法读取技能文档（SKILL.md 及附属参考文件），固定或点名的技能不会生效。${IMPACT_DESCRIPTION}`,
                okText: "确认禁用",
                cancelText: "取消",
                okButtonProps: { danger: true },
                onOk: submit,
            });
            return;
        }
        submit();
    };

    if (loading && !saved) {
        return (
            <main className="p-3 md:p-6">
                <Card variant="borderless" loading />
            </main>
        );
    }

    if (!saved || draftDisabled === null) {
        return (
            <main className="p-3 md:p-6">
                <Alert
                    type="error"
                    showIcon
                    title="无法读取 Agent 工具配置"
                    description={loadError || "当前没有可显示的配置，请稍后重试。"}
                    action={<Button size="small" icon={<RefreshCw size={14} />} onClick={() => void query.refetch()}>重新读取</Button>}
                />
            </main>
        );
    }

    const visibleNames = filteredTools.map((item) => item.name);
    const columns: TableColumnsType<AdminAgentToolItem> = [
        {
            title: "工具",
            dataIndex: "name",
            key: "name",
            width: 230,
            fixed: "left",
            render: (_, item) => (
                <Flex vertical gap={2}>
                    <Typography.Text strong>{agentToolTitle(item.name)}</Typography.Text>
                    <Typography.Text code className="text-xs">{item.name}</Typography.Text>
                </Flex>
            ),
        },
        {
            title: "分组",
            dataIndex: "domain",
            key: "domain",
            width: 110,
            render: (domain: string) => <Tag>{domainLabels.get(domain) || domain}</Tag>,
        },
        {
            title: "风险",
            dataIndex: "risk",
            key: "risk",
            width: 100,
            render: (risk: string) => <Tag>{agentToolRiskLabel(risk)}</Tag>,
        },
        {
            title: "说明",
            dataIndex: "description",
            key: "description",
            width: 360,
            render: (description: string) => (
                <Typography.Paragraph type="secondary" className="!mb-0" ellipsis={{ rows: 2, expandable: true, symbol: "展开说明" }}>
                    {description}
                </Typography.Paragraph>
            ),
        },
        {
            title: "运行条件",
            key: "conditions",
            width: 170,
            render: (_, item) =>
                item.conditions.length ? (
                    <Tooltip title={agentToolConditionText(item)}>
                        <Space direction="vertical" size={2}>
                            {item.conditions.map((condition) => (
                                <Tag key={condition.key} color="blue">{condition.label || condition.key}</Tag>
                            ))}
                            <Typography.Text type="secondary" className="text-xs">
                                运行上下文条件
                            </Typography.Text>
                        </Space>
                    </Tooltip>
                ) : (
                    <Typography.Text type="secondary">无条件</Typography.Text>
                ),
        },
        {
            title: "生效状态",
            key: "status",
            width: 105,
            render: (_, item) => (
                <Tag color={statusTone(agentToolEffectiveStatus(item, currentDisabled))}>
                    {agentToolStatusLabel(item, currentDisabled)}
                </Tag>
            ),
        },
        {
            title: "管理员开关",
            key: "enabled",
            width: 110,
            fixed: "right",
            render: (_, item) => {
                const disabled = isToolDisabled(item.name, currentDisabled);
                return (
                    <Switch
                        checked={!disabled}
                        disabled={savingNow}
                        aria-label={`${item.name} 允许 Agent 使用`}
                        onChange={(checked) => setToolEnabled(item.name, checked)}
                    />
                );
            },
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Flex justify="space-between" align="center" gap={16} wrap>
                    <div>
                        <Typography.Title level={4} className="!mb-0">
                            Agent 工具调用配置
                        </Typography.Title>
                        <Typography.Paragraph type="secondary" className="!mb-0">
                            控制 API 服务端 Agent 可调用的内置工具（含画布读写、知识/技能检索、媒体生成与会话控制），并区分管理员开关与运行条件。
                        </Typography.Paragraph>
                    </div>
                    <Space wrap>
                        <Button icon={<Undo2 size={14} />} disabled={!dirty || savingNow} onClick={resetDraft}>
                            撤销改动
                        </Button>
                        <Button icon={<RefreshCw size={14} />} loading={refreshing} disabled={savingNow} onClick={requestRefresh}>
                            刷新
                        </Button>
                        <Button type="primary" icon={<Save size={14} />} loading={savingNow} disabled={!dirty || savingNow} onClick={save}>
                            保存配置
                        </Button>
                    </Space>
                </Flex>

                <Alert
                    type="info"
                    showIcon
                    title="作用范围与生效说明"
                    description={
                        <span>
                            作用于全站服务端 Agent 工具目录与外部桥接工具能力；仅管理员可修改，当前为全站统一策略。{IMPACT_DESCRIPTION}
                        </span>
                    }
                />
                {saveError ? <Alert type="error" showIcon title="保存失败" description={saveError} /> : null}
                {loadError ? <Alert type="warning" showIcon title="刷新失败，当前显示上一次成功读取的配置" description={loadError} /> : null}

                <Card variant="borderless" size="small">
                    <Flex align="center" justify="space-between" gap={12} wrap>
                        <Space wrap size={16}>
                            <Typography.Text>
                                工具总数：<strong>{counts.total}</strong>
                            </Typography.Text>
                            <Typography.Text type="success">
                                已启用：<strong>{counts.enabled}</strong>
                            </Typography.Text>
                            <Typography.Text type="danger">
                                已禁用：<strong>{counts.disabled}</strong>
                            </Typography.Text>
                            <Typography.Text type="warning">
                                条件可用：<strong>{counts.conditional}</strong>
                            </Typography.Text>
                        </Space>
                        <Space wrap>
                            {dirty ? <Tag icon={<CircleAlert size={14} />} color="gold">有未保存修改</Tag> : <Tag icon={<CircleCheck size={14} />} color="green">已保存</Tag>}
                            <Typography.Text type="secondary">当前版本：v{saved.revision}</Typography.Text>
                        </Space>
                    </Flex>
                </Card>

                <Card variant="borderless">
                    <Flex vertical gap={12}>
                        <Flex justify="space-between" align="center" gap={12} wrap>
                            <Space wrap>
                                <Input
                                    allowClear
                                    prefix={<Search size={14} />}
                                    placeholder="搜索工具名称、说明、风险或运行条件"
                                    aria-label="搜索 Agent 工具"
                                    className="!w-[300px]"
                                    value={keyword}
                                    onChange={(event) => setKeyword(event.target.value)}
                                />
                                <Select
                                    aria-label="按状态筛选 Agent 工具"
                                    className="!w-36"
                                    value={statusFilter}
                                    options={STATUS_FILTER_OPTIONS}
                                    onChange={(value) => setStatusFilter(value)}
                                />
                                <Select
                                    aria-label="按分组筛选 Agent 工具"
                                    className="!w-36"
                                    value={domainFilter}
                                    options={[{ value: "all", label: "全部分组" }, ...domains]}
                                    onChange={(value) => setDomainFilter(value)}
                                />
                                <Typography.Text type="secondary">
                                    显示 {filteredTools.length} / {tools.length} 个工具
                                </Typography.Text>
                            </Space>
                            <Space wrap>
                                <Button size="small" disabled={!visibleNames.length || savingNow} onClick={() => batchSetVisible(filteredTools, true)}>
                                    {hasFilter ? `启用筛选结果（${visibleNames.length}）` : "全部启用"}
                                </Button>
                                <Button size="small" danger disabled={!visibleNames.length || savingNow} onClick={() => batchSetVisible(filteredTools, false)}>
                                    {hasFilter ? `禁用筛选结果（${visibleNames.length}）` : "全部禁用"}
                                </Button>
                            </Space>
                        </Flex>
                        {hasFilter ? (
                            <Typography.Text type="secondary" className="text-xs">
                                批量操作仅作用于当前筛选结果；如需修改全部工具，请清空搜索并选择“全部状态”与“全部分组”。
                            </Typography.Text>
                        ) : null}
                        <Table<AdminAgentToolItem>
                            rowKey="name"
                            size="middle"
                            columns={columns}
                            dataSource={filteredTools}
                            loading={refreshing}
                            scroll={{ x: 1180 }}
                            onRow={(record) => ({ "data-tool-name": record.name }) as HTMLAttributes<HTMLElement>}
                            locale={{
                                emptyText: (
                                    <Flex vertical align="center" gap={8} className="py-8">
                                        <Typography.Text type="secondary">没有匹配的工具，试试其他关键词或筛选条件。</Typography.Text>
                                        <Button size="small" onClick={clearFilters}>清除筛选</Button>
                                    </Flex>
                                ),
                            }}
                            pagination={{
                                defaultPageSize: 50,
                                showSizeChanger: true,
                                pageSizeOptions: ["10", "20", "50"],
                                showTotal: (total) => `共 ${total} 个工具`,
                            }}
                        />
                    </Flex>
                </Card>
            </Flex>
        </main>
    );
}
