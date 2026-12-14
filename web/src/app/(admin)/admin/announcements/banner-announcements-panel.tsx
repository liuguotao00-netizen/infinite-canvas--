"use client";

import { QuestionCircleOutlined } from "@ant-design/icons";
import { App, Button, DatePicker, Drawer, Flex, Form, Input, InputNumber, Popconfirm, Select, Switch, Table, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import dayjs, { type Dayjs } from "dayjs";
import { Edit3, Search, Trash2 } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { BannerNoticeTypeSelector } from "@/app/(admin)/admin/announcements/banner-notice-type-selector";
import { BannerNoticePreview, BannerTitleEditor } from "@/app/(admin)/admin/announcements/banner-title-editor";
import { bannerAnnouncementBarStyle } from "@/components/layout/banner-announcement-content";
import { BANNER_NOTICE_DEFAULT_TYPE, bannerNoticeTypeLabel, normalizeBannerNoticeType, type BannerNoticeType } from "@/lib/announcements/banner-notice";
import { BANNER_TITLE_MAX_CHARS, bannerTitleCharCount, bannerTitlePlainText, normalizeBannerTitleRuns, type BannerTitleRun } from "@/lib/announcements/banner-title";
import {
    createAdminBanner,
    deleteAdminBanner,
    listAdminBanners,
    updateAdminBanner,
    type BannerAnnouncement,
} from "@/services/api/banner-announcements";
import { useUserStore } from "@/stores/use-user-store";

type FormValues = {
    noticeType: BannerNoticeType;
    link?: string;
    status: boolean;
    sortOrder?: number;
    dateRange?: [Dayjs | null, Dayjs | null] | null;
};

type BannerDialog = { mode: "create" } | { mode: "edit"; banner: BannerAnnouncement };

export function BannerAnnouncementsPanel({ createOpen, onCreateOpenChange }: { createOpen: boolean; onCreateOpenChange: (open: boolean) => void }) {
    const token = useUserStore((state) => state.token);
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const [form] = Form.useForm<FormValues>();
    const linkValue = Form.useWatch("link", form);
    const [banners, setBanners] = useState<BannerAnnouncement[]>([]);
    const [keyword, setKeyword] = useState("");
    const [status, setStatus] = useState<string>("all");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(true);
    const [dialog, setDialog] = useState<BannerDialog | null>(null);
    const [titleRuns, setTitleRuns] = useState<BannerTitleRun[]>([]);
    const [noticeType, setNoticeType] = useState<BannerNoticeType>(BANNER_NOTICE_DEFAULT_TYPE);
    const [titleTouched, setTitleTouched] = useState(false);
    const [dirty, setDirty] = useState(false);
    const [submitting, setSubmitting] = useState(false);

    const reload = async (targetPage = page, targetPageSize = pageSize) => {
        if (!token) return;
        setLoading(true);
        try {
            const data = await listAdminBanners(token, {
                keyword: keyword.trim() || undefined,
                status: status === "all" ? undefined : status,
                page: targetPage,
                pageSize: targetPageSize,
            });
            setBanners(data.banners || []);
            setTotal(data.total || 0);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取常驻通知列表失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        void reload(1, pageSize);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [keyword, status, token]);

    const openCreate = useCallback(() => {
        setTitleRuns([]);
        setNoticeType(BANNER_NOTICE_DEFAULT_TYPE);
        setTitleTouched(false);
        setDirty(false);
        form.resetFields();
        form.setFieldsValue({
            noticeType: BANNER_NOTICE_DEFAULT_TYPE,
            status: true,
            sortOrder: 0,
        });
        setDialog({ mode: "create" });
    }, [form]);

    useEffect(() => {
        if (!createOpen) return;
        onCreateOpenChange(false);
        openCreate();
    }, [createOpen, onCreateOpenChange, openCreate]);

    const openEdit = (banner: BannerAnnouncement) => {
        const initialRuns = banner.titleRuns?.length ? banner.titleRuns : banner.title ? [{ text: banner.title }] : [];
        const type = normalizeBannerNoticeType(banner.noticeType);
        setTitleRuns(initialRuns);
        setNoticeType(type);
        setTitleTouched(false);
        setDirty(false);
        form.setFieldsValue({
            noticeType: type,
            link: banner.link || undefined,
            status: banner.status === "active",
            sortOrder: banner.sortOrder ?? 0,
            dateRange: banner.startsAt || banner.endsAt ? [banner.startsAt ? dayjs(banner.startsAt) : null, banner.endsAt ? dayjs(banner.endsAt) : null] : null,
        });
        setDialog({ mode: "edit", banner });
    };

    const requestClose = () => {
        if (submitting) return;
        if (!dirty) {
            setDialog(null);
            return;
        }
        modal.confirm({
            title: "放弃未保存的修改？",
            content: "关闭后本次编辑的内容不会保留。",
            okText: "放弃修改",
            cancelText: "继续编辑",
            okButtonProps: { danger: true },
            onOk: () => setDialog(null),
        });
    };

    const handleDelete = async (id: string) => {
        if (!token) return;
        try {
            await deleteAdminBanner(token, id);
            message.success("常驻通知已删除");
            void queryClient.invalidateQueries({ queryKey: ["active-banner-announcements"] });
            void reload(page, pageSize);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "删除失败");
        }
    };

    const handleToggleStatus = async (banner: BannerAnnouncement, nextStatus: boolean) => {
        if (!token) return;
        try {
            await updateAdminBanner(token, banner.id, {
                title: banner.title,
                titleRuns: banner.titleRuns,
                noticeType: normalizeBannerNoticeType(banner.noticeType),
                link: banner.link,
                status: nextStatus ? "active" : "disabled",
                sortOrder: banner.sortOrder,
                startsAt: banner.startsAt || undefined,
                endsAt: banner.endsAt || undefined,
            });
            message.success(nextStatus ? "常驻通知已启用" : "常驻通知已禁用");
            void queryClient.invalidateQueries({ queryKey: ["active-banner-announcements"] });
            void reload(page, pageSize);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "更新状态失败");
        }
    };

    const handleSubmit = async (values: FormValues) => {
        if (!token) return;
        setTitleTouched(true);
        const runs = normalizeBannerTitleRuns(titleRuns);
        const plain = bannerTitlePlainText(runs).trim();
        if (!plain || !runs.length) {
            message.error("请填写通知标题");
            return;
        }
        if (bannerTitleCharCount(runs) > BANNER_TITLE_MAX_CHARS) {
            message.error(`通知标题不能超过 ${BANNER_TITLE_MAX_CHARS} 个字符`);
            return;
        }
        setSubmitting(true);
        try {
            const startsAt = values.dateRange?.[0] ? values.dateRange[0].toISOString() : undefined;
            const endsAt = values.dateRange?.[1] ? values.dateRange[1].toISOString() : undefined;
            const selectedNoticeType = values.noticeType || noticeType;
            const payload = {
                title: plain,
                titleRuns: runs,
                noticeType: selectedNoticeType,
                link: values.link?.trim() || undefined,
                status: (values.status ? "active" : "disabled") as "active" | "disabled",
                sortOrder: values.sortOrder || 0,
                startsAt,
                endsAt,
            };

            if (dialog?.mode === "edit") {
                await updateAdminBanner(token, dialog.banner.id, payload);
                message.success("常驻通知已更新");
            } else {
                await createAdminBanner(token, payload);
                message.success("常驻通知已新建");
            }
            setDialog(null);
            form.resetFields();
            void queryClient.invalidateQueries({ queryKey: ["active-banner-announcements"] });
            void reload(1, pageSize);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存常驻通知失败");
        } finally {
            setSubmitting(false);
        }
    };

    const columns: ColumnsType<BannerAnnouncement> = [
        {
            title: "创建时间",
            dataIndex: "createdAt",
            width: 160,
            render: (value?: string) => (value ? dayjs(value).format("YYYY-MM-DD HH:mm") : "-"),
        },
        {
            title: "通知标题",
            dataIndex: "title",
            render: (text: string, record) => (
                <div className="min-w-0">
                    <div className="truncate">{text}</div>
                    {record.link ? (
                        <Typography.Text type="secondary" className="text-xs" ellipsis>
                            {record.link}
                        </Typography.Text>
                    ) : null}
                </div>
            ),
        },
        {
            title: "类型",
            width: 92,
            render: (_, record) => (
                <span className="inline-flex items-center rounded-full px-2 py-0.5 text-xs font-semibold text-white" style={bannerAnnouncementBarStyle(record.noticeType)}>
                    {bannerNoticeTypeLabel(record.noticeType)}
                </span>
            ),
        },
        {
            title: "状态",
            dataIndex: "status",
            width: 110,
            render: (value: string, record) => (
                <Switch size="small" aria-label={`启用通知 ${record.title}`} checkedChildren="启用" unCheckedChildren="停用" checked={value === "active"} onChange={(checked) => void handleToggleStatus(record, checked)} />
            ),
        },
        {
            title: "有效期",
            width: 220,
            render: (_, record) => {
                if (!record.startsAt && !record.endsAt) return <Typography.Text type="secondary">长期有效</Typography.Text>;
                const startStr = record.startsAt ? dayjs(record.startsAt).format("YYYY-MM-DD HH:mm") : "不限";
                const endStr = record.endsAt ? dayjs(record.endsAt).format("YYYY-MM-DD HH:mm") : "不限";
                return (
                    <div className="text-xs">
                        <div>起 {startStr}</div>
                        <Typography.Text type="secondary">止 {endStr}</Typography.Text>
                    </div>
                );
            },
        },
        {
            title: "操作",
            width: 140,
            align: "right",
            render: (_, record) => (
                <Flex justify="end" gap={4}>
                    <Button type="text" size="small" icon={<Edit3 className="size-3.5" />} onClick={() => openEdit(record)}>
                        编辑
                    </Button>
                    <Popconfirm title="确认删除此常驻通知？" onConfirm={() => void handleDelete(record.id)}>
                        <Button type="text" size="small" danger icon={<Trash2 className="size-3.5" />}>
                            删除
                        </Button>
                    </Popconfirm>
                </Flex>
            ),
        },
    ];

    const titleMissing = titleTouched && (!titleRuns.length || !bannerTitlePlainText(titleRuns).trim());
    const titleTooLong = bannerTitleCharCount(titleRuns) > BANNER_TITLE_MAX_CHARS;

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-3">
            <Flex wrap gap={8} align="center">
                <Input
                    allowClear
                    aria-label="搜索常驻通知标题"
                    className="max-w-xs"
                    prefix={<Search className="size-4 opacity-40" />}
                    value={keyword}
                    placeholder="搜索常驻通知标题"
                    onChange={(event) => {
                        setKeyword(event.target.value);
                        setPage(1);
                    }}
                />
                <Select
                    aria-label="按状态筛选常驻通知"
                    className="w-32"
                    value={status}
                    onChange={(value) => {
                        setStatus(value);
                        setPage(1);
                    }}
                    options={[
                        { label: "全部状态", value: "all" },
                        { label: "已启用", value: "active" },
                        { label: "已禁用", value: "disabled" },
                    ]}
                />
                {(keyword.trim() || status !== "all") && (
                    <Button
                        type="link"
                        onClick={() => {
                            setKeyword("");
                            setStatus("all");
                            setPage(1);
                        }}
                    >
                        重置筛选
                    </Button>
                )}
            </Flex>

            <Table
                rowKey="id"
                size="small"
                loading={loading}
                columns={columns}
                dataSource={banners}
                scroll={{ x: 960 }}
                pagination={{
                    current: page,
                    pageSize,
                    total,
                    onChange: (nextPage, nextSize) => {
                        setPage(nextPage);
                        setPageSize(nextSize);
                        void reload(nextPage, nextSize);
                    },
                }}
            />

            <Drawer
                title={dialog?.mode === "edit" ? "编辑常驻通知" : "新建常驻通知"}
                open={Boolean(dialog)}
                onClose={requestClose}
                width={560}
                destroyOnHidden
                maskClosable={!submitting}
                footer={
                    <div className="flex justify-end gap-2">
                        <Button onClick={requestClose} disabled={submitting}>
                            取消
                        </Button>
                        <Button type="primary" loading={submitting} onClick={() => form.submit()}>
                            {dialog?.mode === "edit" ? "保存" : "创建"}
                        </Button>
                    </div>
                }
            >
                <Form form={form} layout="vertical" onFinish={(values) => void handleSubmit(values)} onValuesChange={() => setDirty(true)}>
                    <Form.Item name="noticeType" label="通知类型" extra="决定通知条底色；浅色 / 深色主题各有一档取值">
                        <BannerNoticeTypeSelector
                            value={noticeType}
                            onChange={(next) => {
                                setNoticeType(next);
                                form.setFieldValue("noticeType", next);
                                setDirty(true);
                            }}
                        />
                    </Form.Item>

                    <Form.Item
                        label={
                            <span className="inline-flex items-center gap-1">
                                通知标题
                                <Tooltip title="选中文字后调整样式；未选中时设置后续输入的文字样式。「图标」可在光标处插入 emoji 素材，位置与个数不限。默认字号 12px、字重 600，与通知条一致。可用 [文字](https://…) 写行内链接。">
                                    <QuestionCircleOutlined className="text-stone-400" />
                                </Tooltip>
                            </span>
                        }
                        required
                        validateStatus={titleMissing || titleTooLong ? "error" : undefined}
                        help={titleMissing ? "请输入常驻通知标题" : titleTooLong ? `已超出 ${BANNER_TITLE_MAX_CHARS} 个字符上限` : undefined}
                    >
                        <BannerTitleEditor
                            key={dialog?.mode === "edit" ? dialog.banner.id : "create"}
                            value={titleRuns}
                            onChange={(runs) => {
                                setTitleRuns(runs);
                                setDirty(true);
                            }}
                        />
                    </Form.Item>

                    <div className="mb-6">
                        <div className="mb-2 text-sm opacity-85">前台效果预览</div>
                        <BannerNoticePreview runs={titleRuns} hasLink={Boolean(linkValue?.trim())} noticeType={noticeType} />
                    </div>

                    <Form.Item
                        name="link"
                        label={
                            <span className="inline-flex items-center gap-1">
                                跳转链接（可选）
                                <Tooltip title="支持 https:// 外链或以 / 开头的站内路径；留空表示整条不可点击（行内链接仍可点）">
                                    <QuestionCircleOutlined className="text-stone-400" />
                                </Tooltip>
                            </span>
                        }
                        rules={[{ max: 500, message: "链接最多 500 字符" }]}
                    >
                        <Input maxLength={500} placeholder="https://… 或 /recharge" />
                    </Form.Item>

                    <Form.Item name="status" label="发布状态" valuePropName="checked">
                        <Switch checkedChildren="启用" unCheckedChildren="禁用" />
                    </Form.Item>
                    <Form.Item
                        name="sortOrder"
                        label={
                            <span className="inline-flex items-center gap-1">
                                展示顺序
                                <Tooltip title="数字越小越靠前；相同顺序按创建时间倒序">
                                    <QuestionCircleOutlined className="text-stone-400" />
                                </Tooltip>
                            </span>
                        }
                    >
                        <InputNumber min={0} max={999999} precision={0} className="w-full" />
                    </Form.Item>
                    <Form.Item
                        name="dateRange"
                        label={
                            <span className="inline-flex items-center gap-1">
                                有效期（可选）
                                <Tooltip title="留空表示长期有效；设置时间段后仅在有效期内于前台展示">
                                    <QuestionCircleOutlined className="text-stone-400" />
                                </Tooltip>
                            </span>
                        }
                    >
                        <DatePicker.RangePicker showTime format="YYYY-MM-DD HH:mm" className="w-full" />
                    </Form.Item>
                </Form>
            </Drawer>
        </div>
    );
}
