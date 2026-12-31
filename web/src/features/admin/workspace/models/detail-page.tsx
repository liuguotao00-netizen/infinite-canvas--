import { Alert, App, Button, Form, Input, InputNumber, Modal, Spin, Switch, Typography, type FormInstance } from "antd";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, RefreshCw, Zap } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useBlocker, useLocation, useNavigate, useParams, useSearchParams } from "react-router";

import { adminSettingsQueryKeys, listAdminChannels, type AdminModelChannel } from "@/features/admin";
import { tierCostReady } from "@/features/admin/lib/channel-model-billing";
import { priceSelectorIssueMessages } from "@/features/admin/lib/channel-model-price-selector";
import { listAdminChannelModelBindableProtocols } from "@/features/admin/services/api/bindable-protocols";
import { fetchAdminCapabilityDefaults } from "@/features/admin/services/api/capability-templates";
import { listAdminRequestProtocols, type RequestProtocol } from "@/features/admin/services/api/request-protocols";
import {
    createAdminChannelModel,
    fetchAdminChannelProtocolSuggestion,
    getAdminChannelModel,
    patchAdminChannelModel,
    testAdminChannelModel,
    type AdminChannelModelBindableProtocol,
    type AdminChannelModelDetail,
} from "@/features/admin/services/channel-models";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";
import { queryErrorMessage } from "@/shared/api/client";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

import { manifestImageParametersFromProtocol } from "./admin-image-parameter-fields";
import { parseConfig, sanitizeCapabilityConfig } from "./capability-config-utils";
import { CapabilityEffectPreviewModal, PreviewEffectButton } from "./capability-effect-preview-modal";
import { CapabilityParametersSection } from "./capability-parameters-section";
import { CapabilityReferencesSection } from "./capability-references-section";
import { CapabilityTemplatesSection } from "./capability-templates-section";
import { JsonTextModalButton } from "./json-text-modal";
import { buildSaveBody, detailToForm, emptyCapabilityConfig, emptyTier, serializeEditorFormSnapshot, tierToPayload } from "./model-editor-form";
import { ModelIdentitySection } from "./model-identity-section";
import { buildProtocolReleaseOptions } from "./model-page-utils";
import { ModelPricingSection } from "./model-pricing-section";
import { useModelDetailCapability } from "./use-model-detail-capability";

import "./model-detail-page.css";

type SectionId = "identity" | "output" | "input" | "pricing" | "advanced";

const TOC_SECTIONS: { id: SectionId; label: string }[] = [
    { id: "identity", label: "基础身份" },
    { id: "output", label: "输出规格" },
    { id: "input", label: "输入与限制" },
    { id: "pricing", label: "定价与成本" },
    { id: "advanced", label: "高级配置" },
];

/** 向上查找实际承载滚动的容器（兼容 AdminLayout 的 Layout.Content overflow-y: auto）。 */
function findScrollContainer(el: HTMLElement | null): HTMLElement | Window {
    let curr = el?.parentElement || null;
    while (curr) {
        const style = window.getComputedStyle(curr);
        if (/(auto|scroll)/.test(style.overflowY) && curr.scrollHeight > curr.clientHeight) {
            return curr;
        }
        curr = curr.parentElement;
    }
    return window;
}

/** 局部隔离订阅 displayName，避免敲模型展示名时触发整页 5 大面板重渲染。 */
function ModelHeaderTitle({
    form,
    isCreate,
    fallbackKey,
}: {
    form: FormInstance<EditorForm>;
    isCreate: boolean;
    fallbackKey?: string;
}) {
    const displayName = Form.useWatch("displayName", { form, preserve: true }) || "";
    return (
        <h1 className="amd-title">
            {isCreate ? displayName || "新建模型" : displayName || fallbackKey || "未命名模型"}
        </h1>
    );
}

/** 局部隔离订阅 enabled，避免点击底栏启停开关时触发整页重渲染。 */
function ModelFooterStatusToggle({ form, saving }: { form: FormInstance<EditorForm>; saving: boolean }) {
    const enabled = Form.useWatch("enabled", { form, preserve: true }) === true;
    return (
        <span className="amd-status-toggle">
            <Switch
                checked={enabled}
                disabled={saving}
                onChange={(checked) => form.setFieldValue("enabled", checked)}
            />
            <span>{enabled ? "已启用" : "已停用"}</span>
        </span>
    );
}

/**
 * 管理端渠道模型独立编辑/新建整页：
 * - /admin/models/new 新建模型（支持 ?channelId= 预选渠道）；/admin/models/:id 直接编辑已有模型；
 * - 左侧吸顶锚点定位器与右侧 6 区块全通平铺双向滚动联动（Scroll-Spy）。
 */
export default function AdminModelDetailPage() {
    const { id } = useParams<{ id?: string }>();
    const [searchParams] = useSearchParams();
    const location = useLocation();
    const navigate = useNavigate();
    const queryClient = useQueryClient();
    const { message, modal } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");

    const isCreate = !id;
    const presetChannelId = searchParams.get("channelId")?.trim() || "";
    const presetModelKey = searchParams.get("modelKey")?.trim() || "";
    const returnSearch = useMemo(() => {
        const fromState = (location.state as { returnSearch?: unknown } | null)?.returnSearch;
        const raw = typeof fromState === "string" ? fromState : searchParams.get("returnSearch") || "";
        const trimmed = raw.trim();
        if (!trimmed) return "";
        return trimmed.startsWith("?") ? trimmed : `?${trimmed}`;
    }, [location.state, searchParams]);
    const backToListUrl = returnSearch ? `/admin/models${returnSearch}` : "/admin/models";

    const [saving, setSaving] = useState(false);
    const [activeSec, setActiveSec] = useState<SectionId>("identity");
    const [capabilityNeedsReview, setCapabilityNeedsReview] = useState(false);
    const [previewOpen, setPreviewOpen] = useState(false);
    const [protocolDrawerOpen, setProtocolDrawerOpen] = useState(false);
    const [outputToolsHost, setOutputToolsHost] = useState<HTMLSpanElement | null>(null);
    const [focusedTierIndex, setFocusedTierIndex] = useState<number | null>(null);
    const [protocolSuggestion, setProtocolSuggestion] = useState<Awaited<ReturnType<typeof fetchAdminChannelProtocolSuggestion>> | null>(null);

    const rootRef = useRef<HTMLDivElement | null>(null);
    const scrollLockRef = useRef(false);
    const initializedDetailIdRef = useRef<string | null>(null);
    const savedSnapshotRef = useRef<string>("");
    const allowLeaveRef = useRef(false);
    const [form] = Form.useForm<EditorForm>();

    const watchedCapability = Form.useWatch("capability", { form, preserve: true }) || "text";
    const watchedProtocol = Form.useWatch("protocol", { form, preserve: true }) || "";
    const watchedCapabilityConfigText = Form.useWatch("capabilityConfigText", { form, preserve: true }) || "{}";
    const watchedProviderModelKey = Form.useWatch("providerModelKey", { form, preserve: true }) || "";
    const watchedModelKey = Form.useWatch("modelKey", { form, preserve: true }) || "";
    const watchedChannelId = Form.useWatch("channelId", { form, preserve: true }) || "";

    const detailQuery = useQuery({
        queryKey: ["admin", "channel-model-detail", token, id],
        queryFn: ({ signal }) => getAdminChannelModel(id!, signal),
        enabled: Boolean(token && id),
    });

    const channelsQuery = useQuery({
        queryKey: adminSettingsQueryKeys.channels(token),
        queryFn: ({ signal }) => listAdminChannels(signal),
        enabled: Boolean(token),
        staleTime: 60_000,
    });

    const bindableProtocolsQuery = useQuery({
        queryKey: ["admin", "bindable-protocols", token, watchedCapability],
        queryFn: ({ signal }) => listAdminChannelModelBindableProtocols(watchedCapability, signal),
        enabled: Boolean(token),
        staleTime: 60_000,
    });

    const requestProtocolsQuery = useQuery({
        queryKey: ["admin", "request-protocols", token],
        queryFn: ({ signal }) => listAdminRequestProtocols(signal),
        enabled: Boolean(token),
        staleTime: 60_000,
    });

    const detail: AdminChannelModelDetail | undefined = detailQuery.data;
    const privateChannels = channelsQuery.data?.channels || [];
    const channels = useMemo(() => privateChannels.map((c) => ({ id: c.id, name: c.name || c.id })), [privateChannels]);
    const channelById = useMemo(
        () => Object.fromEntries(privateChannels.map((c) => [c.id, c])) as Record<string, AdminModelChannel>,
        [privateChannels],
    );
    const bindableProtocols: AdminChannelModelBindableProtocol[] = bindableProtocolsQuery.data || [];
    const requestProtocols: RequestProtocol[] = requestProtocolsQuery.data || [];
    const protocolError = queryErrorMessage(bindableProtocolsQuery.error, "无法读取调用协议");

    const protocolReleaseOptions = useMemo(
        () => buildProtocolReleaseOptions(watchedProtocol, requestProtocols),
        [requestProtocols, watchedProtocol],
    );

    const refreshCapabilityDefaults = useCallback(
        (protocol: string, capability: string, modelKey?: string) => {
            if (!token || !protocol) {
                form.setFieldValue("capabilityConfigText", JSON.stringify(emptyCapabilityConfig(), null, 2));
                setCapabilityNeedsReview(true);
                return;
            }
            void fetchAdminCapabilityDefaults(protocol, capability, modelKey)
                .then((result) => {
                    form.setFieldValue("capabilityConfigText", JSON.stringify(result.capabilityConfig || emptyCapabilityConfig(), null, 2));
                    setCapabilityNeedsReview(true);
                })
                .catch(() => form.setFieldValue("capabilityConfigText", JSON.stringify(emptyCapabilityConfig(), null, 2)));
        },
        [form, token],
    );

    // 新建模式初始化默认表单值，并记录规范化基线快照。
    useEffect(() => {
        if (!isCreate) return;
        const defaultChannel = presetChannelId || channels[0]?.id || "";
        const currentChannel = form.getFieldValue("channelId");
        if (initializedDetailIdRef.current === "__create__") {
            if (!currentChannel && defaultChannel) {
                const wasClean =
                    Boolean(savedSnapshotRef.current) &&
                    serializeEditorFormSnapshot(form.getFieldsValue(true) as Partial<EditorForm>) === savedSnapshotRef.current;
                form.setFieldValue("channelId", defaultChannel);
                if (wasClean) {
                    savedSnapshotRef.current = serializeEditorFormSnapshot(form.getFieldsValue(true) as Partial<EditorForm>);
                }
            }
            return;
        }
        initializedDetailIdRef.current = "__create__";
        allowLeaveRef.current = false;
        const initialValues: Partial<EditorForm> = {
            channelId: defaultChannel,
            modelKey: presetModelKey,
            displayName: "未分类",
            capability: "text",
            enabled: false,
            priceCurrency: "credits",
            billingMode: "fixed_request",
            tagLabels: [],
            tagColor: "blue",
            capabilityConfigText: JSON.stringify(emptyCapabilityConfig(), null, 2),
            tiers: [emptyTier()],
        };
        form.resetFields();
        form.setFieldsValue(initialValues);
        savedSnapshotRef.current = serializeEditorFormSnapshot(form.getFieldsValue(true) as Partial<EditorForm>);
    }, [channels, form, isCreate, presetChannelId, presetModelKey]);

    // 编辑模式载入详情写入表单；若历史记录未绑协议则尝试自动恢复建议。
    useEffect(() => {
        if (isCreate || !detail) return;
        if (initializedDetailIdRef.current === detail.id) return;
        initializedDetailIdRef.current = detail.id;
        allowLeaveRef.current = false;
        form.resetFields();
        form.setFieldsValue({
            ...detailToForm(detail),
            channelId: detail.channelId,
            modelKey: detail.modelKey,
        });
        savedSnapshotRef.current = serializeEditorFormSnapshot(form.getFieldsValue(true) as Partial<EditorForm>);
        setCapabilityNeedsReview(false);
        const providerKey = (detail.providerModelKey || detail.modelKey || "").trim();
        if (!detail.protocol && providerKey) {
            void fetchAdminChannelProtocolSuggestion(detail.channelId, providerKey, detail.capability)
                .then((suggestion) => {
                    if (suggestion.protocol) {
                        form.setFieldValue("protocol", suggestion.protocol);
                        refreshCapabilityDefaults(suggestion.protocol, detail.capability, detail.modelKey);
                        message.info(
                            suggestion.source === "selection"
                                ? "已根据历史绑定恢复调用协议"
                                : "已根据同渠道历史配置建议调用协议，保存前请核对",
                        );
                    } else if (suggestion.source === "conflict" || suggestion.source === "invalid") {
                        message.warning(suggestion.reason || "历史协议存在冲突或不可用，请手动选择");
                    }
                })
                .catch(() => undefined);
        }
    }, [detail, form, isCreate, message, refreshCapabilityDefaults]);

    // 新建模式：监听渠道 + 上游模型 ID，防抖查询协议推荐。
    useEffect(() => {
        if (!isCreate) {
            setProtocolSuggestion(null);
            return;
        }
        const channelId = String(watchedChannelId || "").trim();
        const upstream = String(watchedProviderModelKey || watchedModelKey || "").trim();
        const cap = String(watchedCapability || "").trim();
        if (!channelId || !upstream || !cap) {
            setProtocolSuggestion(null);
            return;
        }
        const controller = new AbortController();
        const timer = window.setTimeout(() => {
            fetchAdminChannelProtocolSuggestion(channelId, upstream, cap, controller.signal)
                .then((res) => {
                    if (!controller.signal.aborted) setProtocolSuggestion(res);
                })
                .catch(() => {
                    if (!controller.signal.aborted) setProtocolSuggestion(null);
                });
        }, 300);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [isCreate, watchedChannelId, watchedProviderModelKey, watchedModelKey, watchedCapability]);

    useEffect(() => {
        const err = detailQuery.error || channelsQuery.error || bindableProtocolsQuery.error || requestProtocolsQuery.error;
        const text = queryErrorMessage(err, "加载模型详情失败");
        if (text) message.error(text);
    }, [bindableProtocolsQuery.error, channelsQuery.error, detailQuery.error, message, requestProtocolsQuery.error]);

    // 左侧锚点目录与右侧平铺内容双向滚动联动（Scroll-Spy，rAF 合帧节流避免同步回流抖动）。
    useEffect(() => {
        const container = findScrollContainer(rootRef.current);
        let rafId = 0;
        const measure = () => {
            rafId = 0;
            if (scrollLockRef.current) return;
            const sections = rootRef.current
                ? Array.from(rootRef.current.querySelectorAll<HTMLElement>("[data-sec]"))
                : [];
            if (!sections.length) return;
            const topOffset = container instanceof Window ? 150 : container.getBoundingClientRect().top + 140;
            const atBottom =
                container instanceof Window
                    ? window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 24
                    : container.scrollTop + container.clientHeight >= container.scrollHeight - 24;
            if (atBottom) {
                const last = sections[sections.length - 1]!.dataset.sec as SectionId;
                setActiveSec((prev) => (prev === last ? prev : last));
                return;
            }
            let current = sections[0]!.dataset.sec as SectionId;
            for (const el of sections) {
                if (el.getBoundingClientRect().top <= topOffset) {
                    current = el.dataset.sec as SectionId;
                }
            }
            setActiveSec((prev) => (prev === current ? prev : current));
        };
        const onScroll = () => {
            if (rafId) return;
            rafId = window.requestAnimationFrame(measure);
        };
        container.addEventListener("scroll", onScroll, { passive: true });
        return () => {
            container.removeEventListener("scroll", onScroll);
            if (rafId) window.cancelAnimationFrame(rafId);
        };
    }, [detail?.id]);

    const jumpToSection = (secId: SectionId) => {
        setActiveSec(secId);
        const target = document.getElementById(`sec-${secId}`);
        if (!target) return;
        scrollLockRef.current = true;
        target.scrollIntoView({ behavior: "smooth", block: "start" });
        window.setTimeout(() => {
            scrollLockRef.current = false;
        }, 480);
    };

    const boundProtocol = useMemo(
        () => bindableProtocols.find((item) => item.providerId === watchedProtocol),
        [bindableProtocols, watchedProtocol],
    );
    const protocolImageParameters = useMemo(
        () => manifestImageParametersFromProtocol(boundProtocol?.imageParameters),
        [boundProtocol],
    );
    const effectiveModelKey = isCreate ? watchedModelKey : detail?.modelKey || watchedModelKey;
    const effectiveChannelId = isCreate ? watchedChannelId : detail?.channelId || watchedChannelId;

    const handleChangeCapabilityText = useCallback(
        (next: string) => {
            form.setFieldValue("capabilityConfigText", next);
        },
        [form],
    );

    const capabilityHook = useModelDetailCapability({
        capability: watchedCapability,
        protocol: watchedProtocol,
        modelKey: watchedProviderModelKey.trim() || effectiveModelKey,
        token,
        valueText: watchedCapabilityConfigText,
        videoModes: boundProtocol?.videoModes,
        protocolImageParameters,
        onChangeText: handleChangeCapabilityText,
    });

    const parsedCapabilityConfig = useMemo(() => parseConfig(watchedCapabilityConfigText), [watchedCapabilityConfigText]);
    const handleFocusedTierHandled = useCallback(() => setFocusedTierIndex(null), []);

    /** 基于全表单规范化序列化快照的真实脏态检测（零打字重渲染开销）。 */
    const isDirtyNow = useCallback(() => {
        if (allowLeaveRef.current || !savedSnapshotRef.current) return false;
        const current = serializeEditorFormSnapshot(form.getFieldsValue(true) as Partial<EditorForm>);
        return current !== savedSnapshotRef.current;
    }, [form]);

    // 站内路由离开拦截（侧栏跳转、面包屑返回、浏览器前进/后退）。
    const blocker = useBlocker(({ currentLocation, nextLocation }) => {
        if (currentLocation.pathname === nextLocation.pathname && currentLocation.search === nextLocation.search) {
            return false;
        }
        return isDirtyNow();
    });

    // 浏览器标签页关闭/刷新离开提醒。
    useEffect(() => {
        const handleBeforeUnload = (event: BeforeUnloadEvent) => {
            if (!isDirtyNow()) return;
            event.preventDefault();
            event.returnValue = "";
        };
        window.addEventListener("beforeunload", handleBeforeUnload);
        return () => window.removeEventListener("beforeunload", handleBeforeUnload);
    }, [isDirtyNow]);

    /** 统一处理表单校验失败：明确报错并滚动聚焦定位到对应字段/区块或抽屉。 */
    const focusValidationError = useCallback(
        (errInfo: unknown) => {
            const firstErr = (errInfo as { errorFields?: Array<{ name?: (string | number)[]; errors?: string[] }> })?.errorFields?.[0];
            if (!firstErr) {
                message.error("请先完善表单必填项");
                return;
            }
            const fieldRoot = firstErr.name?.[0];
            const errorMsg = firstErr.errors?.[0] || "请先完善表单必填项";
            if (fieldRoot === "tiers" && typeof firstErr.name?.[1] === "number") {
                jumpToSection("pricing");
                setFocusedTierIndex(firstErr.name[1]);
                message.error(errorMsg);
                return;
            }
            if (fieldRoot === "protocol") {
                jumpToSection("identity");
                setProtocolDrawerOpen(true);
                message.error(errorMsg);
                return;
            }
            if (
                fieldRoot === "channelId" ||
                fieldRoot === "modelKey" ||
                fieldRoot === "displayName" ||
                fieldRoot === "capability" ||
                fieldRoot === "providerModelKey" ||
                fieldRoot === "description"
            ) {
                jumpToSection("identity");
            } else if (fieldRoot === "priceCurrency" || fieldRoot === "billingMode") {
                jumpToSection("pricing");
            } else if (fieldRoot === "capabilityConfigText") {
                jumpToSection("output");
            }
            if (firstErr.name?.length) {
                form.scrollToField(firstErr.name, { behavior: "smooth", block: "center" });
                try {
                    form.focusField(firstErr.name);
                } catch {
                    // 部分隐藏/非原生受控组件无原生 focus 方法，忽略即可。
                }
            }
            message.error(errorMsg);
        },
        [form, message],
    );

    const handleNavigateBack = () => {
        if (saving) return;
        navigate(backToListUrl);
    };

    const handleSave = async () => {
        if (!token) return;
        if (isCreate) {
            const channelId = String(form.getFieldValue("channelId") || "").trim();
            const modelKey = String(form.getFieldValue("modelKey") || "").trim();
            if (!channelId || !modelKey) {
                message.error("新建时请填写所属渠道与产品模型标识");
                jumpToSection("identity");
                return;
            }
        }
        let values: EditorForm;
        try {
            await form.validateFields();
            // 校验通过后统一读取全量表单值，避免 Form.List 未挂载子项的 validateFields 返回值覆盖 tiers 中的售价与成本字段。
            values = form.getFieldsValue(true) as EditorForm;
        } catch (errInfo) {
            focusValidationError(errInfo);
            return;
        }
        let capabilityConfig: Record<string, unknown> | null = null;
        if (values.capability !== "audio" || isWorkflowProviderProtocol(values.protocol)) {
            try {
                const parsed = JSON.parse(values.capabilityConfigText || "{}");
                if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
                    message.error("能力配置须为 JSON 对象");
                    jumpToSection("output");
                    return;
                }
                capabilityConfig = parsed as Record<string, unknown>;
            } catch {
                message.error("能力配置 JSON 无法解析");
                jumpToSection("output");
                return;
            }
        }
        const selectorIssues = priceSelectorIssueMessages({
            capability: values.capability,
            capabilityConfig,
            tiers: values.tiers || [],
        });
        if (selectorIssues.length) {
            message.error(selectorIssues[0]);
            jumpToSection("pricing");
            return;
        }
        if (values.enabled) {
            const hasSettleTier = (values.tiers || []).some(
                (tier) =>
                    tier.enabled !== false &&
                    (tier.priceConfigured === true || tierCostReady(tier.billingMode || values.billingMode, values.capability === "video", tier)),
            );
            if (!hasSettleTier) {
                message.error("启用前请先配置至少一个有效价档或成本价档");
                jumpToSection("pricing");
                return;
            }
            if (!values.protocol) {
                message.error("启用前请先选择调用协议");
                jumpToSection("identity");
                setProtocolDrawerOpen(true);
                return;
            }
        }
        const priceTiers = (values.tiers || []).map((tier, index) => tierToPayload(tier, index, values.billingMode));
        const body = buildSaveBody(values, capabilityConfig, priceTiers);
        setSaving(true);
        try {
            if (detail) {
                await patchAdminChannelModel(detail.channelId, detail.id, body);
                message.success("已保存");
                setCapabilityNeedsReview(false);
                savedSnapshotRef.current = serializeEditorFormSnapshot(form.getFieldsValue(true) as Partial<EditorForm>);
                initializedDetailIdRef.current = null;
                void useConfigStore
                    .getState()
                    .loadPublicSettings()
                    .catch(() => undefined);
                await Promise.all([
                    detailQuery.refetch(),
                    queryClient.invalidateQueries({ queryKey: ["admin", "channel-models"] }),
                ]);
            } else {
                const created = await createAdminChannelModel(String(values.channelId || "").trim(), body);
                message.success("模型已创建");
                allowLeaveRef.current = true;
                savedSnapshotRef.current = serializeEditorFormSnapshot(form.getFieldsValue(true) as Partial<EditorForm>);
                void useConfigStore
                    .getState()
                    .loadPublicSettings()
                    .catch(() => undefined);
                await queryClient.invalidateQueries({ queryKey: ["admin", "channel-models"] });
                if (created?.id) {
                    navigate(`/admin/models/${encodeURIComponent(created.id)}`, {
                        replace: true,
                        state: returnSearch ? { returnSearch } : undefined,
                    });
                } else {
                    navigate(backToListUrl, { replace: true });
                }
            }
        } catch (error) {
            message.error(queryErrorMessage(error, "保存失败") || "保存失败");
        } finally {
            setSaving(false);
        }
    };

    const canTestNewModel = Boolean(watchedChannelId.trim() && watchedModelKey.trim() && watchedProtocol.trim());
    const canTestModel = Boolean(detail || canTestNewModel);

    const handleTestModel = async () => {
        // 先校验当前表单必填项，失败时明确报错并聚焦定位到出错字段/区块。
        let values: EditorForm;
        try {
            await form.validateFields();
            // 校验通过后统一读取全量表单值，避免 Form.List 未挂载子项的 validateFields 返回值覆盖 tiers 中的售价与成本字段。
            values = form.getFieldsValue(true) as EditorForm;
        } catch (errInfo) {
            focusValidationError(errInfo);
            return;
        }
        const targetChannelId = detail?.channelId || String(values.channelId || "").trim();
        const targetModelKey = detail?.modelKey || String(values.modelKey || "").trim();
        if (!targetChannelId || !targetModelKey) {
            message.error("测活前请先填写所属渠道与产品模型标识");
            jumpToSection("identity");
            return;
        }
        let capabilityConfig: Record<string, unknown> | null = null;
        if (values.capability !== "audio" || isWorkflowProviderProtocol(values.protocol)) {
            try {
                const parsed = JSON.parse(values.capabilityConfigText || "{}");
                if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
                    message.error("能力配置须为 JSON 对象");
                    jumpToSection("output");
                    return;
                }
                capabilityConfig = parsed as Record<string, unknown>;
            } catch {
                message.error("能力配置 JSON 无法解析");
                jumpToSection("output");
                return;
            }
        }
        modal.confirm({
            title: "确认测试模型？",
            content: "测试将向上游供应商发送真实请求，可能产生费用，且不会保存当前未提交的修改。",
            okText: "继续测试",
            cancelText: "取消",
            onOk: async () => {
                const priceTiers = (values.tiers || []).map((tier, index) => tierToPayload(tier, index, values.billingMode));
                const body = buildSaveBody(values, capabilityConfig, priceTiers);
                body.modelKey = targetModelKey;
                setSaving(true);
                try {
                    const result = await testAdminChannelModel(targetChannelId, body);
                    message.success(`测试成功，耗时 ${(result.durationMs / 1000).toFixed(2)}s`);
                } catch (error) {
                    message.error(queryErrorMessage(error, "测试失败") || "测试失败");
                } finally {
                    setSaving(false);
                }
            },
        });
    };

    const audioNoCap = watchedCapability === "audio" && !isWorkflowProviderProtocol(watchedProtocol);
    const canPreviewEffect = watchedCapability === "image" || watchedCapability === "video";

    if (!isCreate && detailQuery.isPending) {
        return (
            <div className="flex min-h-[360px] items-center justify-center">
                <Spin />
            </div>
        );
    }

    if (!isCreate && !detail && !detailQuery.isPending) {
        return (
            <div className="p-8">
                <Alert
                    type="error"
                    showIcon
                    title="未找到该模型配置"
                    action={
                        <Button size="small" onClick={() => navigate(backToListUrl)}>
                            返回模型列表
                        </Button>
                    }
                />
            </div>
        );
    }

    return (
        <div ref={rootRef} className="admin-model-detail-page">
            {/* 轻盈单行面包屑页头：融入页面底面，避免与 AdminLayout 顶栏双层叠色 */}
            <header className="amd-header">
                <div className="amd-header-inner">
                    <div className="amd-breadcrumb">
                        <button type="button" className="amd-back-link" onClick={handleNavigateBack}>
                            <ArrowLeft size={14} />
                            模型管理
                        </button>
                        <span className="amd-sep">/</span>
                        <ModelHeaderTitle form={form} isCreate={isCreate} fallbackKey={detail?.modelKey} />
                    </div>
                </div>
            </header>

            <Form form={form} layout="vertical" disabled={saving} preserve>
                <Form.Item name="enabled" hidden valuePropName="checked">
                    <Switch />
                </Form.Item>
                <Form.Item name="sortOrder" hidden>
                    <InputNumber />
                </Form.Item>
                <Form.Item name="protocol" hidden rules={[{ required: true, message: "请选择调用协议" }]}>
                    <Input />
                </Form.Item>
                <Form.Item name="capabilityConfigText" hidden rules={[{ required: true, message: "必填" }]}>
                    <Input.TextArea />
                </Form.Item>

                <div className="amd-shell">
                    {/* 左侧吸顶锚点定位器 */}
                    <aside className="amd-toc" aria-label="配置目录">
                        <div className="amd-toc-label">配置目录</div>
                        <nav className="amd-toc-track">
                            {TOC_SECTIONS.map((sec) => (
                                <button
                                    key={sec.id}
                                    type="button"
                                    className={`amd-toc-item${activeSec === sec.id ? " is-active" : ""}`}
                                    onClick={() => jumpToSection(sec.id)}
                                >
                                    <span>{sec.label}</span>
                                </button>
                            ))}
                        </nav>
                    </aside>

                    {/* 右侧 5 个微提亮单层面板 */}
                    <main className="amd-flow">
                        {/* 1. 基础身份（含调用协议摘要条与抽屉） */}
                        <ModelIdentitySection
                            form={form}
                            isCreate={isCreate}
                            saving={saving}
                            detail={detail}
                            channels={channels}
                            watchedCapability={watchedCapability}
                            watchedProtocol={watchedProtocol}
                            watchedProviderModelKey={watchedProviderModelKey}
                            watchedModelKey={watchedModelKey}
                            boundProtocol={boundProtocol}
                            bindableProtocols={bindableProtocols}
                            requestProtocols={requestProtocols}
                            protocolLoading={bindableProtocolsQuery.isFetching}
                            protocolError={protocolError}
                            protocolReleaseOptions={protocolReleaseOptions}
                            protocolSuggestion={protocolSuggestion}
                            protocolDrawerOpen={protocolDrawerOpen}
                            setProtocolDrawerOpen={setProtocolDrawerOpen}
                            refreshCapabilityDefaults={refreshCapabilityDefaults}
                        />

                        {/* 2. 输出规格 */}
                        <section id="sec-output" className="amd-panel is-overflow-visible" data-sec="output">
                            <div className="amd-panel-head">
                                <h2 className="amd-panel-title">输出规格</h2>
                                <div className="amd-panel-tools">
                                    <span ref={setOutputToolsHost} className="amd-panel-tools" />
                                    {watchedCapability === "image" && !isWorkflowProviderProtocol(watchedProtocol) ? (
                                        <Button
                                            size="small"
                                            icon={<RefreshCw size={12} />}
                                            onClick={() => void capabilityHook.syncProtocolParameters()}
                                        >
                                            从协议同步
                                        </Button>
                                    ) : null}
                                </div>
                            </div>
                            {audioNoCap ? (
                                <div className="amd-panel-body">
                                    <Typography.Text type="secondary" className="text-xs">
                                        音频模型不存能力合同，请直接配置调用协议与定价。
                                    </Typography.Text>
                                </div>
                            ) : (
                                <CapabilityParametersSection
                                    capability={watchedCapability}
                                    protocol={watchedProtocol}
                                    modelKey={watchedProviderModelKey.trim() || effectiveModelKey}
                                    channelId={effectiveChannelId}
                                    bridgeId={channelById[effectiveChannelId]?.bridgeId}
                                    channelBaseUrl={channelById[effectiveChannelId]?.baseUrl}
                                    valueText={watchedCapabilityConfigText}
                                    config={capabilityHook.config}
                                    patch={capabilityHook.patch}
                                    onChangeText={handleChangeCapabilityText}
                                    videoModes={boundProtocol?.videoModes}
                                    videoOutputs={boundProtocol?.videoOutputs}
                                    protocolImageParameters={protocolImageParameters}
                                    imageMatrixToolsHost={outputToolsHost}
                                    videoPresetFor={capabilityHook.videoPresetFor}
                                />
                            )}
                        </section>

                        {/* 3. 输入与限制 */}
                        <section id="sec-input" className="amd-panel" data-sec="input">
                            <div className="amd-panel-head">
                                <h2 className="amd-panel-title">输入与限制</h2>
                            </div>
                            <CapabilityReferencesSection
                                capability={watchedCapability}
                                config={capabilityHook.config}
                                patch={capabilityHook.patch}
                                channelMediaTransport={channelById[effectiveChannelId]?.mediaTransport}
                            />
                        </section>

                        {/* 4. 定价与成本 */}
                        <ModelPricingSection
                            form={form}
                            saving={saving}
                            capability={watchedCapability}
                            protocol={watchedProtocol}
                            capabilityConfig={parsedCapabilityConfig}
                            modelUpstream={watchedProviderModelKey.trim()}
                            capabilityNeedsReview={capabilityNeedsReview}
                            focusedTierIndex={focusedTierIndex}
                            onFocusedTierHandled={handleFocusedTierHandled}
                        />

                        {/* 5. 高级配置 */}
                        <section id="sec-advanced" className="amd-panel" data-sec="advanced">
                            <div className="amd-panel-head">
                                <h2 className="amd-panel-title">高级配置</h2>
                                <div className="amd-panel-tools">
                                    <Button
                                        size="small"
                                        icon={<RefreshCw size={12} />}
                                        onClick={() => void capabilityHook.applyBuiltin()}
                                    >
                                        套用协议默认
                                    </Button>
                                    <JsonTextModalButton
                                        buttonLabel="{ } 编辑原始 JSON"
                                        title="高级 capabilityConfig"
                                        rows={20}
                                        value={watchedCapabilityConfigText}
                                        help="整支替换当前配置并按能力合同规范化；禁止半截字段。视频不臆造 operations。"
                                        onCommit={(text) => {
                                            const sanitized = sanitizeCapabilityConfig(
                                                watchedCapability,
                                                parseConfig(text),
                                                watchedProviderModelKey.trim() || effectiveModelKey,
                                                boundProtocol?.videoModes,
                                            );
                                            handleChangeCapabilityText(JSON.stringify(sanitized, null, 2));
                                        }}
                                    />
                                </div>
                            </div>
                            <div className="amd-panel-body">
                                <CapabilityTemplatesSection
                                    templates={capabilityHook.templates}
                                    valueText={watchedCapabilityConfigText}
                                    undoText={capabilityHook.undoText}
                                    templateName={capabilityHook.templateName}
                                    setTemplateName={capabilityHook.setTemplateName}
                                    token={token}
                                    message={capabilityHook.message}
                                    modal={capabilityHook.modal}
                                    onChangeText={handleChangeCapabilityText}
                                    setUndoText={capabilityHook.setUndoText}
                                    applyBuiltin={capabilityHook.applyBuiltin}
                                    applyConfig={capabilityHook.applyConfig}
                                    saveTemplate={capabilityHook.saveTemplate}
                                    loadTemplates={capabilityHook.loadTemplates}
                                />
                            </div>
                        </section>
                    </main>
                </div>
            </Form>

            {/* 底部固定操作栏：启停开关 + 预览效果 / 测试链接 / 保存修改 */}
            <footer className="amd-footer">
                <div className="amd-footer-inner">
                    <ModelFooterStatusToggle form={form} saving={saving} />
                    <div className="amd-actions">
                        {canPreviewEffect ? (
                            <PreviewEffectButton disabled={saving} onClick={() => setPreviewOpen(true)} />
                        ) : null}
                        {canTestModel ? (
                            <Button icon={<Zap size={14} />} disabled={saving} onClick={() => void handleTestModel()}>
                                测试链接
                            </Button>
                        ) : null}
                        <Button
                            type="primary"
                            loading={saving}
                            disabled={saving}
                            onClick={() => void handleSave()}
                        >
                            {isCreate ? "创建模型" : "保存修改"}
                        </Button>
                    </div>
                </div>
            </footer>

            {/* 创作端效果按需预览弹窗 */}
            <CapabilityEffectPreviewModal
                open={previewOpen}
                onClose={() => setPreviewOpen(false)}
                capability={watchedCapability}
                protocol={watchedProtocol}
                modelKey={watchedProviderModelKey.trim() || effectiveModelKey}
                config={capabilityHook.config}
                protocolImageParameters={protocolImageParameters}
            />

            {/* 未保存改动路由拦截确认弹窗 */}
            <Modal
                title="放弃未保存的修改？"
                open={blocker.state === "blocked"}
                okText="放弃并离开"
                okButtonProps={{ danger: true }}
                cancelText="继续编辑"
                onOk={() => {
                    allowLeaveRef.current = true;
                    blocker.proceed?.();
                }}
                onCancel={() => blocker.reset?.()}
            >
                当前页面存在未保存改动，离开后所做修改将会丢失。
            </Modal>
        </div>
    );
}
