import { Blocks, MessageSquareText, Plug, Sparkles, Workflow } from "lucide-react";

import { PaymentBrandIcon } from "@/shared/components/payment-brand-icon";
import { ModelLogo } from "@/shared/components/workbench/model-logo";
import { matchCatalogModelLogoId } from "@/shared/lib/model-logo-catalog";

/**
 * 协议专属子品牌别名覆盖表（精确子品牌优先于母品牌，避免如 dashscope-minimax-video 误命中通义）；
 * 其余常规品牌直接回退复用 `shared/lib/model-logo-catalog.ts` 单源目录匹配。
 */
const PROTOCOL_BRAND_OVERRIDES: ReadonlyArray<readonly [RegExp, string]> = [
    [/\bsora\b|openai-videos/i, "Sora"],
    [/chat-completion/i, "OpenAI"],
    [/anthropic|claude/i, "Claude"],
    [/vertex/i, "VertexAI"],
    [/veo/i, "Gemini"],
    [/volcengine|seedance|seedream|火山/i, "Volcengine"],
    [/minimax|hailuo|海螺|metaso-h3|wenew-h3/i, "Minimax"],
    [/dashscope-wan|wan3|wanx|happywan|rolldek-wan/i, "Bailian"],
    [/qianwen|通义|千问/i, "Qwen"],
    [/dashscope|百炼/i, "Bailian"],
    [/moonshot/i, "Kimi"],
    [/cogvideo|cogview|glm/i, "Zhipu"],
    [/qianfan|百度/i, "BaiduCloud"],
    [/\byi-|零一万物/i, "Yi"],
    [/dream-machine/i, "Luma"],
    [/\bbfl\b/i, "Flux"],
    [/firefly/i, "AdobeFirefly"],
    [/\bxai\b/i, "Grok"],
    [/siliconflow|硅基/i, "SiliconCloud"],
    [/\baws\b/i, "Bedrock"],
    [/\bfal\b|fal-queue/i, "Fal"],
    [/newapi/i, "NewAPI"],
    [/agnes/i, "AgnesAI"],
    [/atlascloud/i, "AtlasCloud"],
    [/antigravity/i, "Antigravity"],
    [/worldrouter/i, "WorldRouter"],
];

function resolveBrandLogoId(id: string, name?: string, author?: string): string | undefined {
    const haystack = `${id} ${name || ""} ${author || ""}`;
    for (const [pattern, logoId] of PROTOCOL_BRAND_OVERRIDES) {
        if (pattern.test(haystack)) return logoId;
    }
    return matchCatalogModelLogoId(haystack);
}

/** 管理后台统一的插件 / 调用协议图标（单一权威实现，供插件管理、请求协议、模型协议选择共用）。 */
export function AdminProtocolIcon({
    id,
    name,
    author,
    kind = "protocol",
    paymentIcon,
    size = "sm",
}: {
    id: string;
    name?: string;
    author?: string;
    kind?: string;
    paymentIcon?: string;
    size?: "sm" | "md";
}) {
    if (kind === "payment") {
        return <PaymentBrandIcon pluginId={id} icon={paymentIcon} compact={size === "sm"} />;
    }

    const boxClass = size === "md" ? "size-8 rounded-lg" : "size-6 rounded-md";
    const iconPx = size === "md" ? 18 : 15;
    const brandLogoId = resolveBrandLogoId(id, name, author);

    if (brandLogoId) {
        return (
            <span
                className={`grid ${boxClass} shrink-0 place-items-center border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)]`}
                aria-hidden="true"
            >
                <ModelLogo icon={brandLogoId} size={iconPx} />
            </span>
        );
    }

    const FallbackIcon =
        kind === "sms"
            ? MessageSquareText
            : kind === "application"
              ? id.includes("prompt")
                  ? Sparkles
                  : Blocks
              : id.includes("workflow")
                ? Workflow
                : Plug;

    return (
        <span
            className={`grid ${boxClass} shrink-0 place-items-center border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] text-[var(--ant-color-text-secondary)]`}
            aria-hidden="true"
        >
            <FallbackIcon size={iconPx - 1} />
        </span>
    );
}
