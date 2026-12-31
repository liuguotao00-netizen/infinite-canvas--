import type { KnowledgeReviewStatus } from "@/shared/types/knowledge";

/** 单个知识域展示元数据。 */
type KnowledgeDomainMeta = {
    value: string;
    code: string;
    label: string;
    shortLabel: string;
    color: string;
    aliases?: string[];
};

/** 系统内置知识域定义：覆盖 KB01–KB10 与通用创作领域（短剧分镜、品牌设计）。 */
export const KNOWLEDGE_DOMAINS: KnowledgeDomainMeta[] = [
    { value: "KB01", code: "KB01", label: "KB01 · 商品行业", shortLabel: "商品行业", color: "blue", aliases: ["kb01", "product_industry", "kb01_product_industry"] },
    { value: "KB02", code: "KB02", label: "KB02 · 营销卖点", shortLabel: "营销卖点", color: "volcano", aliases: ["kb02", "marketing_selling_points", "kb02_marketing"] },
    { value: "KB03", code: "KB03", label: "KB03 · 视觉风格", shortLabel: "视觉风格", color: "purple", aliases: ["kb03", "visual_style", "kb03_visual_style"] },
    { value: "KB04", code: "KB04", label: "KB04 · 版式排版", shortLabel: "版式排版", color: "geekblue", aliases: ["kb04", "layout_typography", "kb04_layout"] },
    { value: "KB05", code: "KB05", label: "KB05 · 商业文案", shortLabel: "商业文案", color: "cyan", aliases: ["kb05", "commercial_copywriting", "kb05_copywriting"] },
    { value: "KB06", code: "KB06", label: "KB06 · 产品摄影", shortLabel: "产品摄影", color: "gold", aliases: ["kb06", "product_photography", "kb06_photography"] },
    { value: "KB07", code: "KB07", label: "KB07 · 模特场景", shortLabel: "模特场景", color: "magenta", aliases: ["kb07", "model_scene", "kb07_model_scene"] },
    { value: "KB08", code: "KB08", label: "KB08 · 平台规则", shortLabel: "平台规则", color: "red", aliases: ["kb08", "platform_rules", "kb08_platform_rules"] },
    { value: "KB09", code: "KB09", label: "KB09 · 设计趋势", shortLabel: "设计趋势", color: "lime", aliases: ["kb09", "design_trends", "kb09_trends"] },
    { value: "KB10", code: "KB10", label: "KB10 · 视觉质控", shortLabel: "视觉质控", color: "green", aliases: ["kb10", "visual_qa", "kb10_visual_qa"] },
    { value: "short_drama", code: "短剧", label: "短剧分镜", shortLabel: "短剧分镜", color: "orange", aliases: ["short-drama", "drama"] },
    { value: "brand", code: "品牌", label: "品牌设计", shortLabel: "品牌设计", color: "processing", aliases: ["brand_design", "branding"] },
];

const DOMAIN_LOOKUP = new Map<string, KnowledgeDomainMeta>();
for (const item of KNOWLEDGE_DOMAINS) {
    DOMAIN_LOOKUP.set(item.value.toLowerCase(), item);
    DOMAIN_LOOKUP.set(item.code.toLowerCase(), item);
    for (const alias of item.aliases || []) {
        DOMAIN_LOOKUP.set(alias.toLowerCase(), item);
    }
}

/** 知识域下拉选项（供筛选器与表单复用）。 */
export const KNOWLEDGE_DOMAIN_OPTIONS = KNOWLEDGE_DOMAINS.map((item) => ({
    value: item.value,
    label: item.label,
}));

/** 按后端知识域编码查找中文标签与徽章配色，兼容大小写与 KB01_xxx 前缀写法。 */
export function getKnowledgeDomainMeta(domain?: string | null): KnowledgeDomainMeta {
    const raw = (domain || "").trim();
    if (!raw) {
        return { value: "", code: "-", label: "未分类", shortLabel: "未分类", color: "default" };
    }
    const lower = raw.toLowerCase();
    const direct = DOMAIN_LOOKUP.get(lower);
    if (direct) return direct;
    const kbPrefix = lower.match(/^(kb(?:0[1-9]|10))(?:[_-].*)?$/);
    if (kbPrefix?.[1]) {
        const matched = DOMAIN_LOOKUP.get(kbPrefix[1]);
        if (matched) return matched;
    }
    return { value: raw, code: raw, label: raw, shortLabel: raw, color: "default" };
}

/** 审核状态展示映射。 */
export const KNOWLEDGE_REVIEW_STATUS_META: Record<KnowledgeReviewStatus, { label: string; color: string }> = {
    approved: { label: "已通过", color: "success" },
    pending: { label: "待审核", color: "warning" },
    rejected: { label: "已拒绝", color: "error" },
};

/** 审核状态下拉选项。 */
export const KNOWLEDGE_REVIEW_STATUS_OPTIONS: Array<{ value: KnowledgeReviewStatus; label: string }> = [
    { value: "approved", label: "已通过" },
    { value: "pending", label: "待审核" },
    { value: "rejected", label: "已拒绝" },
];

/** 条目类型枚举（严格对齐后端 knowledge/service/helpers.go 规范值，表单允许自由输入扩展）。 */
export const KNOWLEDGE_ENTRY_TYPE_OPTIONS = [
    { value: "platform_rule", label: "platform_rule · 平台规则" },
    { value: "photography", label: "photography · 产品摄影" },
    { value: "visual_style", label: "visual_style · 视觉风格" },
    { value: "quality_rule", label: "quality_rule · 视觉质控" },
    { value: "layout_pattern", label: "layout_pattern · 版式排版" },
    { value: "detail_page_pattern", label: "detail_page_pattern · 详情页结构" },
    { value: "copywriting_pattern", label: "copywriting_pattern · 商业文案" },
    { value: "scene_pattern", label: "scene_pattern · 场景构图" },
    { value: "product_knowledge", label: "product_knowledge · 商品类目" },
];

/** 常见适用平台建议标签。 */
export const KNOWLEDGE_PLATFORM_OPTIONS = [
    { value: "淘宝", label: "淘宝" },
    { value: "天猫", label: "天猫" },
    { value: "京东", label: "京东" },
    { value: "抖音", label: "抖音" },
    { value: "小红书", label: "小红书" },
    { value: "拼多多", label: "拼多多" },
    { value: "亚马逊", label: "亚马逊" },
    { value: "通用", label: "通用" },
];

/** 可信度级别下拉选项（严格对齐后端 knowledge/dto/dto.go Trust* 枚举常量）。 */
export const KNOWLEDGE_TRUST_LEVEL_OPTIONS = [
    { value: "first_party", label: "官方一手（first_party）" },
    { value: "reviewed_community", label: "复核社区（reviewed_community）" },
    { value: "official_taxonomy", label: "官方分类标准（official_taxonomy）" },
    { value: "community", label: "社区来源（community）" },
];

/** 仅放行 http/https 协议的外部链接，拦截 javascript:/data: 等危险协议。 */
export function safeExternalHttpUrl(raw?: string | null): string | null {
    const trimmed = raw?.trim();
    if (!trimmed) return null;
    try {
        const parsed = new URL(trimmed);
        if (parsed.protocol === "http:" || parsed.protocol === "https:") {
            return parsed.href;
        }
        return null;
    } catch {
        return null;
    }
}

/** 根据仓库地址与 commit 哈希构造 GitHub commit 直达链接（非 GitHub 仓库回退安全仓库链接）。 */
export function buildKnowledgeCommitUrl(repoUrl?: string | null, commitRef?: string | null): string | null {
    const safeRepo = safeExternalHttpUrl(repoUrl);
    if (!safeRepo) return null;
    const commit = commitRef?.trim();
    if (!commit) return safeRepo;
    try {
        const parsed = new URL(safeRepo);
        if (parsed.hostname.toLowerCase() === "github.com") {
            const cleanPath = parsed.pathname.replace(/\.git$/i, "").replace(/\/+$/, "");
            return `${parsed.origin}${cleanPath}/commit/${encodeURIComponent(commit)}`;
        }
    } catch {
        return safeRepo;
    }
    return safeRepo;
}

/** 判断知识条目是否已超过有效期。 */
export function isKnowledgeEntryExpired(validUntil?: string | null, nowMs = Date.now()): boolean {
    if (!validUntil) return false;
    const ts = Date.parse(validUntil);
    return Number.isFinite(ts) && ts < nowMs;
}
