import type { Page, Route } from "@playwright/test";

/**
 * 前端 E2E 网络夹具：
 * - 通过 Playwright route 拦截全部 /api 请求，提供与真实后端响应信封一致的确定性数据；
 * - 覆盖登录/会话、公共设置、画布项目/同步、分享公开只读、管理端日志与存储设置；
 * - 不依赖真实数据库/Redis/上游模型，可在 CI 直接驱动真实前端构建产物。
 */
type FixtureRole = "user" | "admin";

type MockAnomaly = {
    id: string;
    providerId: string;
    orderId: string;
    kind: string;
    providerTradeNo: string;
    amountFen: number;
    currency: string;
    status: "open" | "resolved" | "ignored";
    resolution?: string;
    resolutionNote?: string;
    externalRefundNo?: string;
    resolvedBy?: string;
    resolvedAt?: string;
    createdAt: string;
};

type MockPaymentConfigField = {
    name: string;
    type: string;
    label: string;
    required?: boolean;
    secret?: boolean;
    default?: string;
    description?: string;
};

type MockAdminPaymentProvider = {
    id: string;
    pluginId: string;
    name: string;
    icon: string;
    checkoutMode: string;
    enabled: boolean;
    configured: boolean;
    closeAfterMinutes: number;
    configId?: string;
    version: number;
    notifyUrl?: string;
    values: Record<string, string>;
    secretConfigured: Record<string, boolean>;
    configFields: MockPaymentConfigField[];
    requiresReconfigure?: boolean;
    updatedAt?: string;
};

type MockAdminUser = {
    id: string;
    username: string;
    displayName?: string;
    phone: string;
    role: FixtureRole;
    status: "active" | "ban";
    userGroup: string;
    credits: number;
    avatarUrl: string;
    lastLoginAt: string;
    createdAt: string;
    updatedAt: string;
};

type MockState = {
    loggedIn: boolean;
    role: FixtureRole;
    emptyModels: boolean;
    operations: Array<{ projectId: string; operations: unknown[] }>;
    loginRequests: Array<{ username: string; password: string }>;
    recoverRequests: unknown[];
    agentRunRequests: Array<Record<string, unknown>>;
    saveUserRequests: Array<Record<string, unknown>>;
    users: MockAdminUser[];
    anomalies: MockAnomaly[];
    anomalyDetailRequests: string[];
    anomalyResolveRequests: Array<{ id: string; body: Record<string, unknown> }>;
    assetUpserts: Array<Record<string, unknown>>;
    assetUpsertFail: boolean;
    deletedCanvasIds: string[];
    adminPaymentProviders: MockAdminPaymentProvider[];
    paymentConfigSaves: Array<{ providerId: string; body: Record<string, unknown> }>;
    analyticsExtrasError: boolean;
};

export type E2EFixture = {
    state: MockState;
    project: Record<string, unknown>;
    adminSettings: Record<string, unknown>;
};

function json(route: Route, data: unknown, status = 200) {
    return route.fulfill({
        status,
        contentType: "application/json",
        body: JSON.stringify({ code: 0, data, msg: "ok" }),
    });
}

function fail(route: Route, status: number, msg: string, reason: string) {
    return route.fulfill({
        status,
        contentType: "application/json",
        body: JSON.stringify({ code: 1, msg, reason, data: null }),
    });
}

export function buildProject() {
    return {
        id: "canvas-e2e",
        title: "E2E 画布",
        revision: 1,
        createdAt: "2026-12-20T00:00:00Z",
        updatedAt: "2026-12-20T00:00:00Z",
        connections: [{ id: "conn-1", fromNodeId: "node-a", toNodeId: "node-b", fromHandle: "output", toHandle: "input" }],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
        nodes: [
            {
                id: "node-a",
                type: "image",
                title: "参考图",
                position: { x: 120, y: 140 },
                width: 220,
                height: 160,
                metadata: { content: "/api/resources/res-1/file", storageKey: "resource:res-1", prompt: "参考图提示", status: "success" },
            },
            {
                id: "node-b",
                type: "text",
                title: "说明文本",
                position: { x: 520, y: 120 },
                width: 240,
                height: 150,
                metadata: { content: "关联节点文本", prompt: "写一段说明", status: "success" },
            },
            {
                id: "node-gen",
                type: "image",
                title: "Mock 生成节点",
                position: { x: 120, y: 420 },
                width: 220,
                height: 160,
                metadata: { prompt: "未来城市", status: "loading", taskId: "task-e2e", model: "gpt-image-2", progress: 0, startedAt: 1 },
            },
        ],
    };
}

export function buildAdminSettings() {
    return {
        public: {
            modelChannel: {
                channels: [],
                systemPrompt: "",
                systemPrompts: { image: "", video: "", text: "", workflow: "", workflowAgent: "" },
            },
            auth: { allowRegister: true, sms: { enabled: false }, legal: { termsUrl: "", privacyUrl: "" } },
            site: { homeBanners: [] },
        },
        private: {
            channels: [
                {
                    id: "ch-1",
                    apiFormat: "openai",
                    name: "默认渠道",
                    baseUrl: "https://api.example.com/v1",
                    apiKey: "",
                    hasApiKey: true,
                    models: ["gpt-image-2", "grok-imagine-video"],
                    timeout: 600,
                    enabled: true,
                    remark: "",
                    updatedAt: "2026-12-20T00:00:00Z",
                },
            ],
            apiLog: { cleanup: { enabled: false, retentionDays: 14, cron: "0 3 * * *" } },
            auth: {
                sms: {
                    provider: "aliyun",
                    codeTtlSeconds: 300,
                    sendIntervalSeconds: 60,
                    phoneHourlyLimit: 5,
                    phoneDailyLimit: 20,
                    ipHourlyLimit: 20,
                    ipDailyLimit: 100,
                    globalDailyLimit: 5000,
                    phoneBlacklist: [],
                    ipBlacklist: [],
                    aliyun: {
                        accessKeyId: "",
                        accessKeySecret: "",
                        hasAccessKeySecret: false,
                        region: "",
                        sdkAppId: "",
                        signName: "",
                        templates: { login: "", register: "", resetPassword: "", bind: "" },
                    },
                    tencent: {
                        accessKeyId: "",
                        accessKeySecret: "",
                        hasAccessKeySecret: false,
                        region: "",
                        sdkAppId: "",
                        signName: "",
                        templates: { login: "", register: "", resetPassword: "", bind: "" },
                    },
                },
            },
            storage: {
                mode: "server_local",
                serverPublicBaseUrl: "",
                allowPrivateProxy: false,
                localOffloadBudgetBytes: 0,
                offloadEnabled: false,
                providers: [],
                capacityCheck: { enabled: false, cron: "0 6 * * *" },
                capacityLimitBytes: 0,
            },
            runtime: { resource: {}, storage: {} },
            payment: {
                defaultCurrency: "CNY",
                usdCnyRate: "7.25",
                membership: { salesEnabled: false },
                storage: { salesEnabled: false },
            },
        },
        publicSite: { homeBanners: [] },
        site: { homeBanners: [] },
    };
}

function buildAdminPaymentProviders(): MockAdminPaymentProvider[] {
    return [
        {
            id: "alipay-page-pay",
            pluginId: "payment-alipay-page",
            name: "支付宝电脑网站支付",
            icon: "brand:alipay",
            checkoutMode: "page",
            enabled: true,
            configured: true,
            closeAfterMinutes: 30,
            configId: "cfg-old",
            version: 2,
            notifyUrl: "https://canvas.example.com/api/payments/notify/alipay-page-pay/cfg-old",
            values: {
                siteOrigin: "https://canvas.example.com",
                appId: "2021000000000000",
                sellerId: "",
                gateway: "https://openapi.alipay.com/gateway.do",
                sandbox: "false",
                returnUrl: "",
                settlementCurrency: "CNY",
                methods: '[{"id":"alipay","name":"支付宝"}]',
            },
            secretConfigured: { merchantPrivateKey: true, alipayPublicKey: true },
            configFields: [
                { name: "siteOrigin", type: "url", label: "服务器公网地址", required: true, description: "用于生成支付宝异步通知地址。" },
                { name: "appId", type: "string", label: "应用 AppID", required: true },
                { name: "sellerId", type: "string", label: "支付宝商户 PID", required: true },
                { name: "merchantPrivateKey", type: "textarea", label: "应用私钥", required: true, secret: true },
                { name: "alipayPublicKey", type: "textarea", label: "支付宝公钥", required: true, secret: true },
                { name: "gateway", type: "url", label: "支付宝网关", required: true, default: "https://openapi.alipay.com/gateway.do" },
                { name: "sandbox", type: "bool", label: "沙箱环境", default: "false" },
                { name: "returnUrl", type: "url", label: "同步回跳地址" },
                { name: "settlementCurrency", type: "string", label: "结算货币", required: true, default: "CNY", description: "渠道实收货币，通常为 CNY。" },
                { name: "methods", type: "textarea", label: "支付方式 JSON", description: '例如 [{"id":"alipay","name":"支付宝"}]' },
            ],
            requiresReconfigure: true,
            updatedAt: "2026-12-20T00:00:00Z",
        },
        {
            id: "wechat-native",
            pluginId: "payment-wechat-native",
            name: "微信支付 Native",
            icon: "brand:wechat-pay",
            checkoutMode: "qr",
            enabled: false,
            configured: false,
            closeAfterMinutes: 30,
            version: 0,
            values: {},
            secretConfigured: {},
            configFields: [
                { name: "siteOrigin", type: "url", label: "服务器公网地址", required: true, description: "用于生成微信支付回调地址，必须可被微信访问。" },
                { name: "appId", type: "string", label: "AppID", required: true },
                { name: "mchId", type: "string", label: "商户号", required: true },
            ],
            requiresReconfigure: false,
        },
    ];
}

function buildUserPaymentProviders() {
    return [
        {
            providerId: "wechat-native",
            pluginId: "payment-wechat-native",
            version: "1.0.0",
            name: "微信支付",
            icon: "brand:wechat-pay",
            enabled: true,
            checkoutMode: "qr",
            configId: "cfg-wx",
            closeAfterMinutes: 30,
            settlementCurrency: "CNY",
            methods: [{ id: "wechat", name: "微信支付" }],
            requiresReconfigure: false,
        },
        {
            providerId: "alipay-page-pay",
            pluginId: "payment-alipay-page",
            version: "2.0.0",
            name: "支付宝",
            icon: "brand:alipay",
            enabled: true,
            checkoutMode: "page",
            configId: "cfg-old",
            closeAfterMinutes: 30,
            settlementCurrency: "CNY",
            methods: [{ id: "alipay", name: "支付宝" }],
            requiresReconfigure: true,
        },
    ];
}

export function publicSettings(emptyModels = false) {
    const admin = buildAdminSettings();
    const channels = emptyModels ? [{ id: "public-1", name: "系统渠道", enabled: true, models: [], modelCosts: [] }] : [
                {
                    id: "public-1",
                    name: "系统渠道",
                    enabled: true,
                    models: ["gpt-image-2", "grok-imagine-video", "gpt-5.5"],
                    modelCosts: [
                        { model: "gpt-image-2", capability: "image", available: true, displayName: "GPT Image", defaultOptions: { size: "1024x1024" },
                            capabilityConfig: { version: 1, image: {
                                size: { parameter: "size", values: ["1024x1024"], default: "1024x1024", allowCustom: false },
                                references: { maxImages: 1 },
                            } },
                        },
                        { model: "grok-imagine-video", capability: "video", available: true, displayName: "Grok Video" },
                        { model: "gpt-5.5", capability: "text", available: true, displayName: "GPT 5.5", capabilityConfig: { text: { contextWindowTokens: 128000, maxOutputTokens: 8192, thinking: { mode: "levels", levels: ["off", "low", "medium", "high"], default: "medium" } } } },
                    ],
                },
            ];
    return {
        modelChannel: {
            channels,
            systemPrompt: "",
            systemPrompts: { image: "", video: "", text: "", workflow: "", workflowAgent: "" },
        },
        auth: admin.public.auth,
        site: admin.publicSite,
        features: { creditsEnabled: false, frontendModelsEnabled: false, pluginCenterEnabled: true, systemPluginsVisibleToUsers: true },
    };
}

export async function installE2EFixture(page: Page): Promise<E2EFixture> {
    const project = buildProject();
    const adminSettings = buildAdminSettings();
    const state: MockState = {
        loggedIn: false,
        role: "user",
        emptyModels: false,
        operations: [],
        loginRequests: [],
        recoverRequests: [],
        agentRunRequests: [],
        saveUserRequests: [],
        users: [{ id: "user-1", username: "tester", phone: "13800138000", role: "user", status: "active", userGroup: "default", credits: 10, avatarUrl: "", lastLoginAt: "2026-12-20T00:00:00Z", createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" }],
        anomalies: [{ id: "anomaly-1", providerId: "alipay-page-pay", orderId: "merchant-1", kind: "closed_order_paid", providerTradeNo: "trade-1", amountFen: 9900, currency: "CNY", status: "open", createdAt: "2026-12-20T00:00:00Z" }],
        anomalyDetailRequests: [],
        anomalyResolveRequests: [],
        assetUpserts: [],
        assetUpsertFail: false,
        deletedCanvasIds: [],
        adminPaymentProviders: buildAdminPaymentProviders(),
        paymentConfigSaves: [],
        analyticsExtrasError: false,
    };
    const user = () => ({ id: state.role === "admin" ? "admin-1" : "user-1", username: state.role === "admin" ? "admin" : "tester", role: state.role, status: "active", userGroup: "default", credits: 10, avatarUrl: "", phoneMasked: "138****8000", hasPassword: true, createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" });

    await page.route((url) => url.pathname.startsWith("/api/"), async (route) => {
        const request = route.request();
        const url = new URL(request.url());
        const path = url.pathname;
        const method = request.method();
        const body = (() => {
            try {
                return request.postDataJSON() as Record<string, unknown>;
            } catch {
                return {} as Record<string, unknown>;
            }
        })();

        if (path === "/api/auth/me") {
            return state.loggedIn ? json(route, user()) : fail(route, 401, "未登录", "unauthorized");
        }
        if (path === "/api/auth/login" && method === "POST") {
            const username = String(body.username || "");
            state.loginRequests.push({ username, password: String(body.password || "") });
            state.loggedIn = true;
            state.role = username === "admin" ? "admin" : "user";
            return json(route, user());
        }
        if (path === "/api/auth/logout") {
            state.loggedIn = false;
            return json(route, true);
        }
        if (path === "/api/auth/refresh") {
            return state.loggedIn ? json(route, user()) : fail(route, 401, "登录状态已失效", "unauthorized");
        }
        if (path === "/api/resources/res-1/file" || path.startsWith("/api/resources/")) {
            if (method === "HEAD") return route.fulfill({ status: 200, contentType: "image/png", body: "" });
            const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64");
            return route.fulfill({ status: 200, contentType: "image/png", body: png });
        }
        if (path === "/api/v1/resources/access" && method === "POST") {
            const items = Array.isArray(body) ? (body as unknown as Array<{ resourceId?: string; variant?: string; purpose?: string }>) : [];
            const now = new Date().toISOString();
            return json(route, {
                items: items.map((item) => {
                    const id = String(item.resourceId || "res");
                    return {
                        resourceId: id,
                        access: {
                            resourceId: id,
                            requestedVariant: item.variant || "original",
                            actualVariant: item.variant || "original",
                            url: `/api/resources/${encodeURIComponent(id)}/file`,
                            delivery: "origin",
                            issuedAt: now,
                            expiresAt: "2027-01-01T00:00:00Z",
                            refreshAt: "2027-01-01T00:00:00Z",
                            revision: "1",
                        },
                    };
                }),
            });
        }
        if (path === "/api/v1/storage/usage") {
            return json(route, { file: { used: 0, base: 1073741824, granted: 0, total: 1073741824 }, daily: { used: 0, limit: 0 }, structured: { used: 0, limit: 0, canvasCount: 0, canvasLimit: 0, assetCount: 0, assetLimit: 0 }, task: { bytes: 0, bytesLimit: 0, count: 0, countLimit: 0 }, recycleBinRetentionDays: 30 });
        }
        if (path === "/api/v1/tasks" && method === "GET") return json(route, []);
        if (path === "/api/credits/summary") return json(route, { credits: 10, signupBonusMicrocredits: 0, checkinBonusMicrocredits: 0, checkedInToday: false });
        if (path === "/api/wallet/checkin" && method === "POST") return json(route, { granted: false });
        if (path === "/api/topup-products" && method === "GET") {
            const kind = url.searchParams.get("kind") || "credits";
            if (kind === "credits") {
                return json(route, [
                    {
                        id: "pack-credits-1",
                        name: "100 算力包",
                        description: "E2E 算力商品",
                        kind: "credits",
                        amountFen: 1000,
                        currency: "CNY",
                        creditsMicrocredits: 100_000_000,
                        storageBytes: 0,
                        storageDurationDays: 0,
                        enabled: true,
                        sortOrder: 1,
                        canPurchase: true,
                    },
                ]);
            }
            return json(route, []);
        }
        if (path === "/api/payment/providers" && method === "GET") return json(route, buildUserPaymentProviders());
        if (path === "/api/payment/settings" && method === "GET") return json(route, { defaultCurrency: "CNY", usdCnyRate: "7.25" });
        if (path === "/api/payments/membership" && method === "GET") {
            return json(route, { salesEnabled: false, storageSalesEnabled: false, baseGroup: "default", effectiveGroup: "default", endsAt: "", cards: [], allCards: [] });
        }
        if (path === "/api/settings") return json(route, publicSettings(state.emptyModels));
        if (path === "/api/storage/config") return json(route, { mode: "server_local" });
        if (path === "/api/plugins/status") return json(route, { statuses: {}, states: {} });
        if (path === "/api/plugins" && method === "GET") {
            return json(route, {
                plugins: [
                    { manifest: { id: "eagle-asset-connector", name: "Eagle 素材库", version: "1.0.0", description: "Eagle 资料库" }, status: "enabled" },
                    { manifest: { id: "prompt-optimizer", name: "提示词优化", version: "1.0.0", description: "优化提示词" }, status: "enabled" },
                    { manifest: { id: "runninghub-workflow-provider", name: "RunningHub 工作流", version: "1.0.0", description: "RunningHub Workflow" }, status: "enabled" },
                ],
                states: {},
            });
        }
        if (path === "/api/prompts") return json(route, { items: [], total: 0, page: 1, pageSize: 12, categories: [] });
        if (path === "/api/banner-announcements") return json(route, { banners: [] });
        if (path === "/api/v1/model-catalog") {
            const channels = publicSettings(state.emptyModels).modelChannel.channels.map((channel) => ({
                id: channel.id,
                name: channel.name,
                displayName: channel.name,
                models: channel.modelCosts.map((cost) => ({ ...cost, modelKey: cost.model, protocol: "openai-images", priceTiers: [] })),
            }));
            return json(route, { source: "system", models: [], channels });
        }
        if (path.startsWith("/api/v1/models")) return json(route, { models: [] });
        if (path === "/api/v1/user-config") return json(route, { modelConfig: null, syncCapabilities: { userData: true } });
        if (path === "/api/v1/user-config/model" && method === "POST") return json(route, { modelConfig: body.config || null, syncCapabilities: { userData: true } });
        if (path === "/api/v1/user-data/snapshot") return json(route, { projects: [project], assetRevisions: [] });
        if (path === "/api/v1/assets" && method === "GET") {
            return json(route, { assets: [], kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: 1, pageSize: 40, total: 0, hasMore: false });
        }
        if (path.startsWith("/api/v1/assets/") && method === "PUT") {
            if (state.assetUpsertFail) return fail(route, 503, "存储暂不可用", "unavailable");
            state.assetUpserts.push(body);
            const asset = (body.asset as { id?: string } | undefined) || {};
            return json(route, { asset: { id: asset.id || path.split("/").pop() } });
        }
        if (path === "/api/v1/asset-folders") return json(route, { folders: [] });
        if (path === "/api/v1/canvas-projects" && method === "GET") {
            const query = (url.searchParams.get("q") || "").toLowerCase();
            const titleMatches = !query || String(project.title).toLowerCase().includes(query);
            const projects = state.deletedCanvasIds.includes(project.id as string) || !titleMatches ? [] : [{ ...project, nodeCount: 2, previewNodes: [] }];
            return json(route, { projects, page: 1, pageSize: 20, total: projects.length, hasMore: false });
        }
        if (path === "/api/v1/canvas-projects/delete" && method === "POST") {
            const ids = (body.ids as string[]) || [];
            state.deletedCanvasIds.push(...ids);
            return json(route, { deleted: true });
        }
        if (path === "/api/v1/canvas-projects/canvas-e2e" && method === "GET") {
            return json(route, { project });
        }
        if (path === "/api/v1/canvas-projects/canvas-e2e/sync-status") {
            return json(route, { revision: Number(project.revision) || 1, exists: true, serverTime: new Date().toISOString(), leases: [] });
        }
        if (path === "/api/v1/canvas-projects/canvas-e2e/edit-lease" && method === "POST") {
            return json(route, { serverTime: new Date().toISOString(), lease: { nodeId: body.nodeId, sessionId: body.sessionId, expiresAt: new Date(Date.now() + 30_000).toISOString(), token: "lease-token" }, token: "lease-token", released: body.action === "release" });
        }
        if (path === "/api/v1/canvas-projects/canvas-e2e/operations" && method === "PATCH") {
            state.operations.push({ projectId: "canvas-e2e", operations: (body.operations as unknown[]) || [] });
            const ops = (body.operations as Array<Record<string, unknown>>) || [];
            const nodes = (project.nodes as Array<Record<string, unknown>>);
            for (const op of ops) {
                if (op.type === "patch_node") {
                    const node = nodes.find((item) => item.id === op.id) as Record<string, any> | undefined;
                    const patch = (op.patch as Record<string, unknown>) || {};
                    if (node) {
                        for (const [key, value] of Object.entries(patch)) {
                            // 画布操作使用扁平路径键（如 position.x / position.y / metadata.xxx）。
                            if (key === "position.x") node.position = { ...(node.position || {}), x: Number(value) };
                            else if (key === "position.y") node.position = { ...(node.position || {}), y: Number(value) };
                            else if (key === "title") node.title = value;
                            else if (key === "metadata") node.metadata = value;
                            else if (key.startsWith("metadata.")) {
                                const metaKey = key.slice("metadata.".length);
                                node.metadata = { ...(node.metadata || {}), [metaKey]: value };
                            }
                        }
                    }
                }
                if (op.type === "set_field" && typeof op.field === "string") {
                    (project as Record<string, unknown>)[op.field] = op.value;
                }
            }
            const nextRevision = (Number(project.revision) || 1) + 1;
            project.revision = nextRevision;
            return json(route, { revision: nextRevision, mutationId: body.mutationId, project: { ...project, revision: nextRevision }, replayed: false });
        }
        if (path === "/api/v1/tasks/task-e2e" && method === "GET") {
            return json(route, { type: "canvas_image", task: { id: "task-e2e", type: "image", status: "failed", error: "mock 上游失败", progress: 100 } });
        }
        if (path === "/api/v1/agent/runs" && method === "POST") {
            state.agentRunRequests.push(body);
            const conversationId = String(body.conversationId || "");
            return json(route, {
                run: {
                    id: "run-e2e", projectId: String(body.projectId || "canvas-e2e"), conversationId,
                    status: "running", revision: 1, latestEventSeq: 0,
                    thinkingLevel: String(body.textThinkingLevel || "off"),
                },
                cursor: 0,
            });
        }
        if (path === "/api/v1/agent/runs/run-e2e" && method === "GET") {
            return json(route, {
                id: "run-e2e", projectId: "canvas-e2e", conversationId: "conv-e2e",
                status: "completed", revision: 3, latestEventSeq: 8, thinkingLevel: "high",
            });
        }
        if (path === "/api/v1/agent/runs/run-e2e/events" && method === "GET") {
            const events: Array<[number, string, Record<string, unknown>]> = [
                [1, "run_status", { status: "running", revision: 1 }],
                [2, "message_start", { messageId: "msg-e2e", role: "assistant" }],
                [3, "reasoning_delta", { messageId: "msg-e2e", delta: "先读取画布上下文" }],
                [4, "message_delta", { messageId: "msg-e2e", delta: "真实流式正文" }],
                [5, "tool_started", { callId: "call-e2e", name: "get_canvas_summary" }],
                [6, "tool_completed", {
                    callId: "call-e2e", name: "get_canvas_summary", outcome: "completed", nodeId: "node-a",
                    result: {
                        ok: true, project: { id: "project-e2e", title: "E2E 画布" },
                        nodes: [{ id: "node-e2e-1", type: "text", title: "镜头文案" }, { id: "node-e2e-2", type: "image", title: "主视觉" }],
                        connections: [{ id: "conn-e2e" }], selectedNodeIds: [],
                    },
                    summary: "读取画布完成",
                }],
                [7, "context_usage", {
                    schemaVersion: 1, scope: "model_input", state: "available", source: "provider_input",
                    step: 1, attempt: 1, tokens: 12000, contextWindow: 128000, maxOutputTokens: 16384, inputBudget: 106496,
                    breakdown: [
                        { key: "system_prompt", tokens: 2600 },
                        { key: "skills", tokens: 1800 },
                        { key: "tools", tokens: 2400 },
                        { key: "conversation", tokens: 3200 },
                        { key: "canvas_context", tokens: 1600 },
                        { key: "memory", tokens: 200 },
                        { key: "other", tokens: 200 },
                    ],
                }],
                [8, "run_completed", { text: "真实流式正文" }],
            ];
            const bodyText = events.map(([sequence, kind, payload]) =>
                `id: ${sequence}\nevent: agent_event\ndata: ${JSON.stringify({ runId: "run-e2e", sequence, kind, payload })}\n\n`,
            ).join("");
            return route.fulfill({ status: 200, contentType: "text/event-stream; charset=utf-8", body: bodyText });
        }
        if (path.startsWith("/api/v1/agent/conversations/") && method === "DELETE") {
            return json(route, { conversationId: decodeURIComponent(path.split("/").pop() || ""), deletedRuns: 0 });
        }
        if (path === "/api/v1/agent/work" && method === "GET") {
            return json(route, { version: 0 });
        }
        if (path === "/api/v1/agent/permission") {
            return json(route, { version: 0, mode: "request_approval" });
        }
        if (path === "/api/v1/agent/actions" && method === "GET") {
            return json(route, []);
        }
        if (path === "/api/public/canvas-shares/e2e-share-token" && method === "GET") {
            const sharedNodes = [
                ...(Array.isArray(project.nodes) ? (project.nodes as Array<Record<string, unknown>>) : []),
                { id: "share-audio", type: "audio", title: "分享音频", position: { x: 120, y: 620 }, width: 300, height: 140, metadata: { content: "/api/public/canvas-shares/e2e-share-token/resources/res-audio/file", status: "success", durationMs: 1200, mimeType: "audio/mpeg", waveform: [8, 14, 10, 16, 9] } },
                { id: "share-video", type: "video", title: "分享视频", position: { x: 520, y: 620 }, width: 320, height: 180, metadata: { content: "/api/public/canvas-shares/e2e-share-token/resources/res-video/file", status: "success", mimeType: "video/mp4" } },
            ];
            return json(route, { project: { ...project, nodes: sharedNodes }, expiresAt: "2027-01-01T00:00:00Z" });
        }
        if (path.startsWith("/api/admin/")) {
            if (path === "/api/admin/payment/anomalies" && method === "GET") {
                const statusFilter = url.searchParams.get("status");
                const filtered = state.anomalies.filter((item) => !statusFilter || item.status === statusFilter);
                const page = Number(url.searchParams.get("page") || 1);
                const pageSize = Number(url.searchParams.get("pageSize") || 20);
                return json(route, { items: filtered.slice((page - 1) * pageSize, page * pageSize), total: filtered.length, page, pageSize });
            }
            if (path.startsWith("/api/admin/payment/anomalies/") && path.endsWith("/resolve") && method === "POST") {
                const id = decodeURIComponent(path.split("/")[5] || "");
                if (!String(body.resolutionNote || "").trim()) return fail(route, 400, "请填写处理备注", "invalid_argument");
                if (!["resolved", "ignored"].includes(String(body.status || ""))) return fail(route, 400, "状态无效", "invalid_argument");
                const target = state.anomalies.find((item) => item.id === id);
                if (!target) return fail(route, 404, "异常记录不存在", "not_found");
                if (target.status !== "open") return fail(route, 409, "异常已处理", "conflict");
                state.anomalyResolveRequests.push({ id, body });
                Object.assign(target, {
                    status: body.status,
                    resolution: body.resolution,
                    resolutionNote: body.resolutionNote,
                    externalRefundNo: body.externalRefundNo,
                    resolvedBy: "admin",
                    resolvedAt: "2026-12-20T01:00:00Z",
                });
                return json(route, target);
            }
            if (path.startsWith("/api/admin/payment/anomalies/") && method === "GET") {
                const id = decodeURIComponent(path.split("/").pop() || "");
                state.anomalyDetailRequests.push(id);
                const target = state.anomalies.find((item) => item.id === id);
                return target ? json(route, target) : fail(route, 404, "异常记录不存在", "not_found");
            }
            if (path === "/api/admin/settings/basic") {
                return json(route, { auth: adminSettings.public.auth, apiLog: adminSettings.private.apiLog });
            }
            if (path === "/api/admin/settings/public") {
                return json(route, adminSettings.public);
            }
            if (path === "/api/admin/settings/storage") {
                return json(route, adminSettings.private.storage);
            }
            if (path === "/api/admin/settings/sms") {
                return json(route, { enabled: Boolean(adminSettings.public.auth?.sms?.enabled), sms: adminSettings.private.auth.sms });
            }
            if (path === "/api/admin/settings/payment") {
                return json(route, adminSettings.private.payment);
            }
            if (path === "/api/admin/channels" && method === "GET") {
                return json(route, { channels: adminSettings.private.channels });
            }
            if (path === "/api/admin/channels" && method === "POST") {
                const now = new Date().toISOString();
                const created = {
                    id: `ch-${adminSettings.private.channels.length + 1}`,
                    apiFormat: String(body.apiFormat || "openai"),
                    name: String(body.name || "新建渠道"),
                    baseUrl: String(body.baseUrl || ""),
                    apiKey: "",
                    hasApiKey: Boolean(String(body.apiKey || "").trim()),
                    models: [],
                    timeout: Number(body.timeout) || 600,
                    enabled: body.enabled !== false,
                    remark: String(body.remark || ""),
                    updatedAt: now,
                };
                adminSettings.private.channels.push(created);
                return json(route, created, 201);
            }
            if (path.startsWith("/api/admin/channels/") && path.endsWith("/duplicate") && method === "POST") {
                const id = decodeURIComponent(path.split("/")[4] || "");
                const source = adminSettings.private.channels.find((item) => item.id === id);
                if (!source) return fail(route, 404, "渠道不存在", "not_found");
                const copy = {
                    ...source,
                    id: `ch-copy-${adminSettings.private.channels.length + 1}`,
                    name: `${source.name}（副本）`,
                    enabled: false,
                    apiKey: "",
                    hasApiKey: false,
                    updatedAt: new Date().toISOString(),
                };
                adminSettings.private.channels.push(copy);
                return json(route, copy, 201);
            }
            if (path.startsWith("/api/admin/channels/") && path.split("/").length === 5 && method === "PATCH") {
                const id = decodeURIComponent(path.split("/")[4] || "");
                const target = adminSettings.private.channels.find((item) => item.id === id);
                if (!target) return fail(route, 404, "渠道不存在", "not_found");
                if (body.expectedUpdatedAt && target.updatedAt && body.expectedUpdatedAt !== target.updatedAt) {
                    return fail(route, 409, "该渠道已被其他管理员修改，请刷新后重试", "conflict");
                }
                Object.assign(target, {
                    name: body.name ?? target.name,
                    apiFormat: body.apiFormat ?? target.apiFormat,
                    baseUrl: body.baseUrl ?? target.baseUrl,
                    timeout: body.timeout ?? target.timeout,
                    enabled: body.enabled ?? target.enabled,
                    remark: body.remark ?? target.remark,
                    hasApiKey: body.clearApiKey ? false : body.apiKey ? true : target.hasApiKey,
                    updatedAt: new Date().toISOString(),
                });
                return json(route, target);
            }
            if (path.startsWith("/api/admin/channels/") && path.split("/").length === 5 && method === "DELETE") {
                const id = decodeURIComponent(path.split("/")[4] || "");
                const idx = adminSettings.private.channels.findIndex((item) => item.id === id);
                if (idx < 0) return fail(route, 404, "渠道不存在", "not_found");
                adminSettings.private.channels.splice(idx, 1);
                return json(route, { deleted: true });
            }
            if (path === "/api/admin/logical-models/capability-preview" && method === "POST") {
                const capability = String(body.capability || "image");
                const routes = Array.isArray(body.routes) ? (body.routes as Array<{ channelModelId?: string; enabled?: boolean }>) : [];
                const activeRoutes = routes.filter((r) => r.enabled !== false && r.channelModelId);
                const emptySpec = { version: 1, capability, operations: [], inputs: {}, options: {} };
                return json(route, {
                    capability,
                    union: emptySpec,
                    intersection: emptySpec,
                    activeRouteCount: activeRoutes.length,
                    totalRouteCount: routes.length,
                    routeSpecs: routes.map((r) => ({
                        channelModelId: String(r.channelModelId || ""),
                        enabled: r.enabled !== false,
                        available: r.enabled !== false,
                        billingReady: true,
                    })),
                    warnings: [],
                });
            }
            if (path === "/api/admin/channels/model-group-order") {
                return json(route, { modelGroupOrder: [], displayGroupOrder: [] });
            }
            if (path === "/api/admin/comfy-bridges" && method === "GET") {
                return json(route, []);
            }
            if (path === "/api/admin/site") return json(route, adminSettings.publicSite);
            if (path === "/api/admin/runtime-policy") return json(route, { resource: {}, storage: {} });
            if (path === "/api/admin/api-logs") {
                return json(route, {
                    logs: [{
                        id: "log-1",
                        userId: "user-1",
                        userDisplayName: "tester",
                        channelId: "ch-1",
                        channelName: "默认渠道",
                        capability: "image",
                        requestKind: "generation",
                        billable: true,
                        method: "POST",
                        path: "/api/v1/tasks",
                        model: "gpt-image-2",
                        status: "failed",
                        statusCode: 500,
                        durationMs: 1200,
                        pollCount: 0,
                        inputTokens: 0,
                        outputTokens: 0,
                        cachedTokens: 0,
                        usageAvailable: false,
                        mediaCount: 0,
                        providerRequestId: "req-1",
                        error: "mock failed",
                        requestBody: "{}",
                        responseBody: "{}",
                        createdAt: "2026-12-20T00:00:00Z",
                        startedAt: "2026-12-20T00:00:00Z",
                    }],
                    total: 1,
                    page: 1,
                    pageSize: 20,
                });
            }
            if (path === "/api/admin/api-logs/recover-batch" && method === "POST") {
                state.recoverRequests.push(body);
                return json(route, { items: [{ logId: "log-1", recovered: true, providerStatus: "succeeded" }], success: 1, failed: 0, skipped: 0 });
            }
            if (path.startsWith("/api/admin/sms-logs")) return json(route, { items: [], total: 0, page: 1, pageSize: 20 });
            if (path === "/api/admin/users" && method === "GET") return json(route, { items: state.users, total: state.users.length, page: 1, pageSize: 20 });
            if (path === "/api/admin/users" && method === "POST") {
                const allowed = ["id", "username", "displayName", "phone", "role", "status", "userGroup", "password"];
                const unknown = Object.keys(body).filter((key) => !allowed.includes(key));
                if (unknown.length) return fail(route, 400, `未知字段：${unknown.join(",")}`, "invalid_argument");
                state.saveUserRequests.push(body);
                if (!String(body.username || "").trim()) return fail(route, 400, "请输入登录账号", "invalid_argument");
                const existing = state.users.find((item) => item.id === body.id);
                if (existing) {
                    Object.assign(existing, {
                        username: body.username,
                        displayName: body.displayName ?? existing.displayName,
                        phone: body.phone ?? existing.phone,
                        role: body.role ?? existing.role,
                        status: body.status ?? existing.status,
                        userGroup: body.userGroup ?? existing.userGroup,
                    });
                    return json(route, existing);
                }
                const created: MockAdminUser = { id: "user-new", username: String(body.username), displayName: String(body.displayName || ""), phone: String(body.phone || ""), role: "user", status: "active", userGroup: "default", credits: 0, avatarUrl: "", lastLoginAt: "", createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" };
                state.users.push(created);
                return json(route, created);
            }
            if (path.startsWith("/api/admin/users/") && path.endsWith("/group") && method === "POST") {
                return json(route, { userId: path.split("/")[4], groupCode: body.groupCode });
            }
            if (path.startsWith("/api/admin/users/") && path.endsWith("/revoke-sessions") && method === "POST") return json(route, true);
            if (path === "/api/admin/payment-orders") return json(route, { items: [], total: 0 });
            if (path === "/api/admin/payment-providers" && method === "GET") return json(route, state.adminPaymentProviders);
            if (path.startsWith("/api/admin/payment-providers/") && path.endsWith("/config") && method === "PUT") {
                const providerId = decodeURIComponent(path.split("/")[4] || "");
                const target = state.adminPaymentProviders.find((item) => item.id === providerId);
                if (!target) return fail(route, 404, "支付渠道不存在", "not_found");
                state.paymentConfigSaves.push({ providerId, body });
                const incoming = (body.values as Record<string, string> | undefined) || {};
                const nextValues = { ...target.values };
                const nextSecretConfigured = { ...target.secretConfigured };
                for (const field of target.configFields) {
                    const value = incoming[field.name];
                    if (field.secret) {
                        if (value) nextSecretConfigured[field.name] = true;
                        continue;
                    }
                    if (value !== undefined) nextValues[field.name] = String(value);
                }
                if (nextValues.siteOrigin) nextValues.siteOrigin = nextValues.siteOrigin.replace(/\/+$/, "");
                const nextVersion = (target.version || 0) + 1;
                const nextConfigId = `cfg-v${nextVersion}`;
                Object.assign(target, {
                    enabled: Boolean(body.enabled),
                    closeAfterMinutes: Number(body.closeAfterMinutes) || 30,
                    version: nextVersion,
                    configId: nextConfigId,
                    values: nextValues,
                    secretConfigured: nextSecretConfigured,
                    requiresReconfigure: false,
                    notifyUrl: nextValues.siteOrigin ? `${nextValues.siteOrigin}/api/payments/notify/${providerId}/${nextConfigId}` : "",
                });
                return json(route, target);
            }
            if (path === "/api/admin/payment-reconcile/runs") return json(route, { runs: [], total: 0, page: 1, pageSize: 20 });
            if (path === "/api/admin/features") return json(route, { features: { creditsEnabled: false, frontendModelsEnabled: false, pluginCenterEnabled: true, systemPluginsVisibleToUsers: true } });
            if (path === "/api/admin/channels/models") return json(route, { models: [{ id: "m1", modelKey: "gpt-image-2" }] });
            if (path === "/api/admin/analytics/overview") {
                const available = { available: true };
                const unavailable = { available: false, error: "消息指标查询失败" };
                return json(route, {
                    from: "2026-11-21T00:00:00Z",
                    to: "2026-12-20T00:00:00Z",
                    kpi: { activeUsers: 7, dau: 2, wau: 5, mau: 7, generationTasks: 4, upstreamRequests: 6, successRate: 0.83, p95DurationMs: 1200, currentQueuedTasks: 1, finance: { settledOrders: 1, costedOrders: 1, revenueMicrocredits: 3_000_000, costMicrocredits: 1_000_000, profitMicrocredits: 2_000_000, profitMargin: 66.7 }, totalBalanceMicrocredits: 9_000_000 },
                    trend: [],
                    models: [],
                    users: [{ userId: "user-1", name: "tester", activeDays: 2, tasks: 3, agentMessages: 0, canvasDays: 1, assets: 2, resources: 1, commonModel: "gpt-image-2" }],
                    failures: [],
                    extras: state.analyticsExtrasError
                        ? { agentMessages: unavailable, canvasDays: available, assets: available, resources: available }
                        : { agentMessages: available, canvasDays: available, assets: available, resources: available },
                });
            }
            if (path === "/api/admin/audit-events") return json(route, { items: [], total: 0, page: 1, pageSize: 20 });
            if (path === "/api/admin/credit-logs") return json(route, { items: [], total: 0, page: 1, pageSize: 20 });
        }
        // 未声明的 API 必须显式失败，避免空成功掩盖缺失契约。
        return fail(route, 404, `未 mock 的接口：${method} ${path}`, "not_found");
    });

    return { state, project, adminSettings };
}
