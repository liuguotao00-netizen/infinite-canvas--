import type { PluginManifestView } from "@/shared/api/plugins";

type ManifestField = {
    name?: string;
    default?: unknown;
    type?: string;
    label?: string;
    required?: boolean;
    secret?: boolean;
    description?: string;
};

type ManifestOperation = {
    method?: string;
    path?: string;
};

type ManifestParameterSpec = {
    name?: string;
    type?: string;
    required?: boolean;
    mapping?: string;
    binding?: string;
    label?: string;
    description?: string;
};

type ManifestProvider = {
    id?: string;
    label?: string;
    capabilities?: string[];
    baseUrl?: string;
    auth?: { type?: string; field?: string };
    create?: ManifestOperation;
    agent?: ManifestOperation;
    poll?: ManifestOperation;
    parameters?: ManifestParameterSpec[];
    imageParameters?: ManifestParameterSpec[];
};

const permissionLabels: Record<string, string> = {
    "canvas.read": "读取画布",
    "canvas.write": "修改画布",
    "generation.run": "调用生成",
    "external.open": "打开外部详情",
    "ai.text": "调用文本/视觉模型",
    "payment.create": "创建支付订单",
    "payment.query": "查询支付订单",
    "payment.close": "关闭支付订单",
    "payment.reconcile": "下载对账账单",
};

export function pluginPermissionLabel(permission: string) {
    return permissionLabels[permission] || permission;
}

function yesNo(value: boolean | undefined) {
    return value ? "是" : "否";
}

function fieldType(field: ManifestField) {
    if (field.secret) return "secret";
    return field.type || "string";
}

function fieldMeaning(field: ManifestField) {
    return field.label || field.description || field.name || "—";
}

function configFieldsTable(fields: ManifestField[]) {
    if (!fields.length) return "";
    const rows = fields.map(
        (field) => `| \`${field.name || "—"}\` | ${fieldType(field)} | ${yesNo(field.required)} | ${fieldMeaning(field)} |`,
    );
    return ["## 配置字段", "", "| 字段 | 类型 | 必填 | 含义 |", "| --- | --- | --- | --- |", ...rows, ""].join("\n");
}

type PaymentProvider = {
    id?: string;
    label?: string;
    checkoutMode?: string;
    expiryPolicy?: { defaultMinutes?: number; minMinutes?: number; maxMinutes?: number };
};

function checkoutModeLabel(mode?: string) {
    if (mode === "redirect") return "跳转收银台";
    if (mode === "qrcode") return "扫码";
    if (mode === "native") return "Native 扫码";
    return mode || "—";
}

function paymentProvidersTable(providers: PaymentProvider[]) {
    if (!providers.length) return "";
    const rows = providers.map((item) => {
        const expiry = item.expiryPolicy;
        const expiryText = expiry
            ? `默认 ${expiry.defaultMinutes ?? "—"} 分钟（${expiry.minMinutes ?? "—"}–${expiry.maxMinutes ?? "—"}）`
            : "—";
        return `| \`${item.id || "—"}\` | ${item.label || "—"} | ${checkoutModeLabel(item.checkoutMode)} | ${expiryText} |`;
    });
    return [
        "## 支付渠道",
        "",
        "| Provider ID | 名称 | 收银方式 | 订单有效期 |",
        "| --- | --- | --- | --- |",
        ...rows,
        "",
    ].join("\n");
}

const paymentRpcIntro = [
    "## yingce.payment/v1",
    "",
    "宿主通过 RPC 调用插件后端，支持：",
    "",
    "| 方法 | 说明 |",
    "| --- | --- |",
    "| `validate_config` | 校验管理员保存的支付配置 |",
    "| `create_order` | 创建上游支付订单 |",
    "| `query_order` | 查询订单状态 |",
    "| `close_order` | 关闭未支付订单 |",
    "| `verify_notification` | 验签异步通知 |",
    "| `download_trade_bill` | 下载交易账单（若上游支持） |",
    "",
].join("\n");

function isPaymentManifest(manifest: PluginManifestView) {
    return Boolean(manifest.contributes?.paymentProviders?.length);
}

function composePaymentDocumentation(manifest: PluginManifestView, base: string, omitConfigFields: boolean) {
    const fields = (manifest.configuration?.fields || []) as ManifestField[];
    const providers = (manifest.contributes?.paymentProviders || []) as PaymentProvider[];
    const configTable = omitConfigFields ? "" : configFieldsTable(fields);
    const channelTable = paymentProvidersTable(providers);
    const extras: string[] = [];

    if (configTable && !base.includes("## 配置字段")) {
        extras.push(configTable);
    }
    if (channelTable && !base.includes("## 支付渠道")) {
        extras.push(channelTable);
    }
    if (!base.includes("yingce.payment/v1") && !base.includes("## yingce.payment/v1")) {
        extras.push(paymentRpcIntro);
    }

    if (!base) {
        return [
            `# ${manifest.name}`,
            "",
            manifest.description?.trim() || "官方支付插件。",
            "",
            paymentRpcIntro,
            configTable,
            channelTable,
        ]
            .filter(Boolean)
            .join("\n");
    }
    if (!extras.length) {
        return base;
    }
    return [base, "", "---", "", ...extras].join("\n");
}

function unifiedMappingTable(
    parameters?: ManifestProvider["parameters"],
    imageParameters?: ManifestProvider["imageParameters"],
) {
    const items = [...(parameters || []), ...(imageParameters || [])];
    if (!items.length) return "";
    const rows = items.map((item) => {
        const name = item.name || "—";
        const type = item.type || "—";
        const mapping = item.mapping || item.binding || "—";
        const desc = item.description || item.label || "—";
        return `| \`${name}\` | ${type} | ${yesNo(item.required)} | ${mapping} | ${desc} |`;
    });
    return [
        "## 统一字段映射",
        "",
        "| 统一字段 | 类型 | 必填 | 上游映射 | 说明 |",
        "| --- | --- | --- | --- | --- |",
        ...rows,
        "",
    ].join("\n");
}

function operationLine(label: string, op?: ManifestOperation) {
    if (!op?.method && !op?.path) return "";
    const method = (op.method || "GET").toUpperCase();
    const path = op.path || "/";
    return `- ${label}：\`${method} ${path}\``;
}

function providerSection(provider: ManifestProvider) {
    const lines = [
        `### ${provider.label || provider.id || "Provider"}`,
        "",
        `- Provider ID：\`${provider.id || "—"}\``,
        provider.capabilities?.length ? `- 能力：${provider.capabilities.join("、")}` : "",
        provider.baseUrl ? `- 默认 Base URL：\`${provider.baseUrl}\`` : "",
        provider.auth?.type ? `- 鉴权驱动：\`${provider.auth.type}\`${provider.auth.field ? `（字段 \`${provider.auth.field}\`）` : ""}` : "",
        operationLine("创建", provider.create),
        operationLine("Agent", provider.agent),
        operationLine("查询", provider.poll),
        provider.poll ? "" : "- 生命周期：同步响应。",
        "",
    ].filter(Boolean);
    return [...lines, unifiedMappingTable(provider.parameters, provider.imageParameters)].join("\n");
}

export type PluginConfigFieldRow = {
    name: string;
    type: string;
    required: boolean;
    secret: boolean;
    label: string;
    description?: string;
    defaultValue?: string;
};

export function listPluginConfigFields(manifest: PluginManifestView): PluginConfigFieldRow[] {
    const fields = (manifest.configuration?.fields || []) as ManifestField[];
    return fields.map((field) => ({
        name: field.name?.trim() || "—",
        type: fieldType(field),
        required: Boolean(field.required),
        secret: Boolean(field.secret),
        label: field.label?.trim() || "",
        description: field.description?.trim(),
        defaultValue:
            field.default === undefined || field.default === null || field.default === ""
                ? undefined
                : String(field.default),
    }));
}

function buildFallbackDocumentation(manifest: PluginManifestView, omitConfigFields: boolean) {
    const parts = [`# ${manifest.name}`, "", manifest.description?.trim() || "该插件没有提供简介。", ""];
    const providers = (manifest.contributes?.providers || []) as ManifestProvider[];
    const configFields = (manifest.configuration?.fields || []) as ManifestField[];

    if (providers.length) {
        parts.push("## 协议身份", "");
        for (const provider of providers) {
            parts.push(providerSection(provider));
        }
    }

    if (!omitConfigFields && configFields.length) {
        parts.push(configFieldsTable(configFields));
    }

    if (manifest.contributes?.paymentProviders?.length) {
        parts.push("## 支付能力", "");
        for (const item of manifest.contributes.paymentProviders as Array<{ id?: string; label?: string }>) {
            parts.push(`- \`${item.id || "—"}\`${item.label ? `：${item.label}` : ""}`);
        }
        parts.push("");
    }

    if (manifest.contributes?.workflows?.length) {
        parts.push("## 工作流能力", "");
        for (const item of manifest.contributes.workflows as Array<{ id?: string; label?: string; capability?: string }>) {
            parts.push(`- \`${item.id || "—"}\`${item.capability ? `（${item.capability}）` : ""}${item.label ? `：${item.label}` : ""}`);
        }
        parts.push("");
    }

    if (!providers.length && !configFields.length) {
        parts.push(
            "> 影策同类插件会在官方 `.yingce-plugin` 包的 `documentation` 字段内嵌完整接口说明（配置字段表、统一字段映射、上游请求模板等）。",
            "> 当前项目若尚未同步该协议包，或内置占位插件未写入文档，此处只能展示清单字段；接入完整官方包后会自动补全完整说明。",
        );
    } else if (providers.length && !unifiedMappingTable(providers[0]?.parameters, providers[0]?.imageParameters)) {
        parts.push(
            "> 该插件未在清单中声明可读的字段映射表；完整「上游请求模板逐字段清单」通常在官方包的内嵌文档中提供。",
        );
    }

    return parts.join("\n");
}

type PluginDocumentationOptions = {
    /** 字段配置已在独立 Tab 展示时，避免在文档中重复追加配置字段表 */
    omitConfigFields?: boolean;
};

export function getPluginDocumentation(manifest: PluginManifestView, options?: PluginDocumentationOptions) {
    const omitConfigFields = Boolean(options?.omitConfigFields);
    const base = manifest.documentation?.trim() || "";
    if (isPaymentManifest(manifest)) {
        return composePaymentDocumentation(manifest, base, omitConfigFields);
    }
    if (base) {
        return base;
    }
    return buildFallbackDocumentation(manifest, omitConfigFields);
}