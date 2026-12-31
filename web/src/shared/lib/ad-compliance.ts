/**
 * 电商与营销文案广告法合规词检（L0 纯域底座，零 React/DOM/feature 依赖）：
 * - 基于《广告法》第 9 条绝对化用语、普通商品禁止宣称医疗/治疗功效、需权威认证宣称及平台虚假紧迫规则，
 *   对商品卖点、口播脚本文案进行离线静态扫描并输出替代建议；
 * - 定位为“提示 + 一键替换建议”工具而非硬阻断，最长匹配去重且高风险优先排序。
 */

export type AdViolationCategory = "绝对化用语" | "医疗/虚假功效" | "需认证宣称" | "虚假紧迫";

export interface AdViolation {
    /** 命中的风险原词。 */
    term: string;
    /** 所属违规类别。 */
    category: AdViolationCategory;
    /** 风险等级：high 为高风险（广告法明令禁止），med 为中风险（需认证或真实凭证）。 */
    severity: "high" | "med";
    /** 面向运营/卖家的合规改写说明。 */
    suggestion: string;
    /** 推荐一键替换词（需直接删除而非替换的高危医疗词可省略）。 */
    replacement?: string;
}

interface SellingPointComplianceResult {
    index: number;
    text: string;
    violations: AdViolation[];
}

interface ComplianceRule {
    category: AdViolationCategory;
    severity: "high" | "med";
    suggestion: string;
    /** 词条与推荐安全替换词映射（undefined 表示建议删除）。 */
    terms: ReadonlyArray<{ term: string; replacement?: string }>;
}

const COMPLIANCE_RULES: readonly ComplianceRule[] = [
    {
        category: "绝对化用语",
        severity: "high",
        suggestion: "《广告法》第9条禁用绝对化用语，改为「之一 / 优选 / 出众 / 深受喜爱」等相对表述",
        terms: [
            { term: "最佳", replacement: "优选" },
            { term: "最好", replacement: "出众" },
            { term: "最优", replacement: "优质" },
            { term: "最强", replacement: "强劲" },
            { term: "最高级", replacement: "高阶" },
            { term: "国家级", replacement: "高标准" },
            { term: "世界级", replacement: "国际水准" },
            { term: "顶级", replacement: "高阶" },
            { term: "顶尖", replacement: "前沿" },
            { term: "极致", replacement: "细腻" },
            { term: "100%", replacement: "高比例" },
            { term: "百分百", replacement: "高比例" },
            { term: "绝对", replacement: "更显" },
            { term: "万能", replacement: "多场景适用" },
            { term: "史上最", replacement: "颇具代表性" },
            { term: "无敌", replacement: "出彩" },
            { term: "销量第一", replacement: "人气热销" },
            { term: "全网第一", replacement: "口碑热销" },
            { term: "排名第一", replacement: "备受认可" },
            { term: "行业第一", replacement: "口碑优选" },
            { term: "独一无二", replacement: "别具特色" },
            { term: "领导品牌", replacement: "实力品牌" },
            { term: "王牌", replacement: "明星单品" },
            { term: "首选品牌", replacement: "口碑之选" },
            { term: "最低价", replacement: "诚意价" },
            { term: "全网最低", replacement: "诚意优惠" },
            { term: "全网最低价", replacement: "诚意好价" },
            { term: "史上最低", replacement: "诚意好价" },
            { term: "历史最低", replacement: "诚意好价" },
            { term: "销量冠军", replacement: "人气热销" },
            { term: "第一品牌", replacement: "人气品牌" },
        ],
    },
    {
        category: "医疗/虚假功效",
        severity: "high",
        suggestion: "普通商品不得宣称医疗 / 治疗 / 根治等功效，删除或改为真实使用体验描述",
        terms: [
            { term: "根治", replacement: "舒缓改善" },
            { term: "包治", replacement: "贴心呵护" },
            { term: "治愈", replacement: "温和舒缓" },
            { term: "药到病除", replacement: "带来舒适体验" },
            { term: "立竿见影", replacement: "体验直观" },
            { term: "三天见效", replacement: "持续使用体验更佳" },
            { term: "七天见效", replacement: "坚持使用感受变化" },
            { term: "永不复发", replacement: "持久稳定体验" },
            { term: "彻底根除", replacement: "深入改善" },
            { term: "疗效", replacement: "使用体验" },
            { term: "抗癌" },
            { term: "消炎", replacement: "舒缓不适" },
            { term: "杀菌", replacement: "洁净呵护" },
            { term: "处方药" },
            { term: "药妆", replacement: "专研护肤" },
            { term: "医学级", replacement: "专研级" },
            { term: "医疗级", replacement: "高洁净标准" },
            { term: "特效药" },
        ],
    },
    {
        category: "需认证宣称",
        severity: "med",
        suggestion: "「纯天然 / 有机 / 零添加」需权威认证或检测依据，无依据请删除或改为成分实述",
        terms: [
            { term: "100%天然", replacement: "甄选自然来源" },
            { term: "纯天然", replacement: "甄选植物来源" },
            { term: "零添加", replacement: "精简配方" },
            { term: "无添加", replacement: "温和精简配方" },
            { term: "有机食品", replacement: "甄选食材" },
        ],
    },
    {
        category: "虚假紧迫",
        severity: "med",
        suggestion: "虚假限时限量属平台违规营销（限流/处罚）；若非真实可举证的活动请删除，真实活动请保留凭证",
        terms: [
            { term: "最后一天", replacement: "限时活动期" },
            { term: "仅此一天", replacement: "活动期间" },
            { term: "错过不再有", replacement: "欢迎了解活动详情" },
            { term: "马上涨价", replacement: "活动期后恢复日常价" },
            { term: "明天恢复原价", replacement: "以活动页展示为准" },
            { term: "最后几件", replacement: "库存以页面显示为准" },
            { term: "最后几单", replacement: "数量以页面显示为准" },
        ],
    },
];

const DEFAULT_REPLACEMENT_MAP = new Map<string, string>(
    COMPLIANCE_RULES.flatMap((rule) =>
        rule.terms
            .filter((item): item is { term: string; replacement: string } => typeof item.replacement === "string")
            .map((item) => [item.term, item.replacement] as const),
    ),
);

/**
 * 扫描单段文案中的广告法风险词：
 * - 执行最长匹配去重（例如命中「全网最低价」时折叠子串「全网最低」「最低价」，命中「100%天然」时折叠「100%」）；
 * - 排序保证高风险（high）优先，同级别按词长降序，便于优先处理最严重风险。
 */
export function scanAdCompliance(text: string): AdViolation[] {
    const clean = String(text || "");
    if (!clean) return [];
    const seen = new Set<string>();
    const matched: AdViolation[] = [];
    for (const rule of COMPLIANCE_RULES) {
        for (const entry of rule.terms) {
            if (!seen.has(entry.term) && clean.includes(entry.term)) {
                seen.add(entry.term);
                matched.push({
                    term: entry.term,
                    category: rule.category,
                    severity: rule.severity,
                    suggestion: rule.suggestion,
                    ...(entry.replacement !== undefined ? { replacement: entry.replacement } : {}),
                });
            }
        }
    }
    const matchedTerms = matched.map((item) => item.term);
    const deduped = matched.filter(
        (item) => !matchedTerms.some((candidate) => candidate !== item.term && candidate.includes(item.term)),
    );
    return deduped.sort((left, right) => {
        if (left.severity !== right.severity) return left.severity === "high" ? -1 : 1;
        return right.term.length - left.term.length;
    });
}

/**
 * 批量扫描商品卖点数组，仅返回命中风险词的卖点条目并保留原始数组索引 `index`，
 * 便于商品卡编辑器同时汇总告警数量并按行高亮对应卖点。
 */
export function scanSellingPointsCompliance(points: readonly string[]): SellingPointComplianceResult[] {
    if (!Array.isArray(points) || points.length === 0) return [];
    const results: SellingPointComplianceResult[] = [];
    points.forEach((raw, index) => {
        const text = String(raw || "");
        const violations = scanAdCompliance(text);
        if (violations.length > 0) {
            results.push({ index, text, violations });
        }
    });
    return results;
}

/**
 * 将文案中的指定风险词替换为安全表述：
 * - 显式传入 `replacement`（包含空串 `""`）时优先使用；
 * - 未传 `replacement` 时自动查找内置词典推荐替换词，若该高危词无替换建议则删除（替换为空串）。
 */
export function replaceAdViolationTerm(text: string, term: string, replacement?: string): string {
    const source = String(text || "");
    const target = String(term || "");
    if (!source || !target) return source;
    const nextValue = replacement !== undefined ? replacement : (DEFAULT_REPLACEMENT_MAP.get(target) ?? "");
    return source.split(target).join(nextValue);
}
