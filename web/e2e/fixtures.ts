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
            channels: [{ id: "ch-1", name: "默认渠道", models: ["gpt-image-2", "grok-imagine-video"] }],
            apiLog: { cleanup: { enabled: false, retentionDays: 14, cron: "0 3 * * *" } },
            auth: { sms: { provider: "", login: "", register: "", resetPassword: "", bind: "", accessKeyId: "", accessKeySecret: "", region: "", sdkAppId: "", signName: "" } },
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
    const channels = emptyModels ? [{ id: "public-1", name: "系统渠道", apiFormat: "openai", enabled: true, models: [], modelCosts: [] }] : [
                {
                    id: "public-1",
                    name: "系统渠道",
                    apiFormat: "openai",
                    enabled: true,
                    models: ["gpt-image-2", "grok-imagine-video", "gpt-5.5"],
                    modelCosts: [
                        { model: "gpt-image-2", capability: "image", available: true, displayName: "GPT Image", defaultOptions: { size: "1024x1024" } },
                        { model: "grok-imagine-video", capability: "video", available: true, displayName: "Grok Video" },
                        { model: "gpt-5.5", capability: "text", available: true, displayName: "GPT 5.5" },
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
                apiFormat: channel.apiFormat,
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
            return json(route, { revision: 1, exists: true, serverTime: new Date().toISOString(), leases: [] });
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
                if (op.type === "set_field" && op.field === "title" && typeof op.value === "string") project.title = op.value;
            }
            return json(route, { revision: 2, mutationId: body.mutationId, project: { ...project, revision: 2 }, replayed: false });
        }
        if (path === "/api/v1/tasks/task-e2e" && method === "GET") {
            return json(route, { type: "canvas_image", task: { id: "task-e2e", type: "image", status: "failed", error: "mock 上游失败", progress: 100 } });
        }
        if (path === "/api/public/canvas-shares/e2e-share-token" && method === "GET") {
            return json(route, { project, expiresAt: "2027-01-01T00:00:00Z" });
        }
        if (path === "/api/admin/features") return json(route, { features: { creditsEnabled: false, frontendModelsEnabled: false, pluginCenterEnabled: true, systemPluginsVisibleToUsers: true } });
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
            if (path === "/api/admin/settings" && method === "GET") return json(route, adminSettings);
            if (path === "/api/admin/settings/storage" && method === "POST") return json(route, adminSettings);
            if (path === "/api/admin/settings/basic" || path === "/api/admin/settings/public" || path === "/api/admin/settings/sms" || path === "/api/admin/settings/channels" || path === "/api/admin/settings/payment") {
                return json(route, adminSettings);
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
                const allowed = ["id", "username", "phone", "role", "status", "userGroup", "password"];
                const unknown = Object.keys(body).filter((key) => !allowed.includes(key));
                if (unknown.length) return fail(route, 400, `未知字段：${unknown.join(",")}`, "invalid_argument");
                state.saveUserRequests.push(body);
                if (!String(body.username || "").trim()) return fail(route, 400, "请输入昵称", "invalid_argument");
                const existing = state.users.find((item) => item.id === body.id);
                if (existing) {
                    Object.assign(existing, {
                        username: body.username,
                        phone: body.phone ?? existing.phone,
                        role: body.role ?? existing.role,
                        status: body.status ?? existing.status,
                        userGroup: body.userGroup ?? existing.userGroup,
                    });
                    return json(route, existing);
                }
                const created: MockAdminUser = { id: "user-new", username: String(body.username), phone: String(body.phone || ""), role: "user", status: "active", userGroup: "default", credits: 0, avatarUrl: "", lastLoginAt: "", createdAt: "2026-12-20T00:00:00Z", updatedAt: "2026-12-20T00:00:00Z" };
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
