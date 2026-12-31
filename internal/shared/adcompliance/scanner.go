// Package adcompliance 提供与前端 ad-compliance.ts 同源的《广告法》极限词、虚假医疗功效、
// 需认证宣称及虚假紧迫词离线静态扫描与安全替换建议（零外部依赖，纯内存计算）。
package adcompliance

import (
	"sort"
	"strings"
)

// Violation 表示单条命中的广告法风险词及其改写建议。
type Violation struct {
	// Term 命中的风险原词。
	Term string `json:"term"`
	// Category 所属违规类别（绝对化用语 / 医疗/虚假功效 / 需认证宣称 / 虚假紧迫）。
	Category string `json:"category"`
	// Level 风险等级：high 为高风险（明令禁止），med 为中风险（需权威凭证）。
	Level string `json:"level"`
	// Suggestion 面向运营/商家的合规改写说明。
	Suggestion string `json:"suggestion"`
	// Replacement 推荐安全替换词（无合适替代的高危医疗词为空字符串，表示建议删除）。
	Replacement string `json:"replacement,omitempty"`
}

// FieldViolation 表示带字段来源标注的广告法风险词命中记录，用于工具回执结构化提示。
type FieldViolation struct {
	Field       string `json:"field"`
	Text        string `json:"text"`
	Term        string `json:"term"`
	Category    string `json:"category"`
	Level       string `json:"level"`
	Suggestion  string `json:"suggestion"`
	Replacement string `json:"replacement,omitempty"`
}

// TextEntry 表示待批量扫描的命名文本片段。
type TextEntry struct {
	Field string
	Text  string
}

type ruleTerm struct {
	term        string
	replacement string
}

type complianceRule struct {
	category   string
	level      string
	suggestion string
	terms      []ruleTerm
}

// archtest:immutable 只读广告法合规词典，与 web/src/shared/lib/ad-compliance.ts 保持 100% 同步。
var rules = []complianceRule{
	{
		category:   "绝对化用语",
		level:      "high",
		suggestion: "《广告法》第9条禁用绝对化用语，改为「之一 / 优选 / 出众 / 深受喜爱」等相对表述",
		terms: []ruleTerm{
			{term: "最佳", replacement: "优选"},
			{term: "最好", replacement: "出众"},
			{term: "最优", replacement: "优质"},
			{term: "最强", replacement: "强劲"},
			{term: "最高级", replacement: "高阶"},
			{term: "国家级", replacement: "高标准"},
			{term: "世界级", replacement: "国际水准"},
			{term: "顶级", replacement: "高阶"},
			{term: "顶尖", replacement: "前沿"},
			{term: "极致", replacement: "细腻"},
			{term: "100%", replacement: "高比例"},
			{term: "百分百", replacement: "高比例"},
			{term: "绝对", replacement: "更显"},
			{term: "万能", replacement: "多场景适用"},
			{term: "史上最", replacement: "颇具代表性"},
			{term: "无敌", replacement: "出彩"},
			{term: "销量第一", replacement: "人气热销"},
			{term: "全网第一", replacement: "口碑热销"},
			{term: "排名第一", replacement: "备受认可"},
			{term: "行业第一", replacement: "口碑优选"},
			{term: "独一无二", replacement: "别具特色"},
			{term: "领导品牌", replacement: "实力品牌"},
			{term: "王牌", replacement: "明星单品"},
			{term: "首选品牌", replacement: "口碑之选"},
			{term: "最低价", replacement: "诚意价"},
			{term: "全网最低", replacement: "诚意优惠"},
			{term: "全网最低价", replacement: "诚意好价"},
			{term: "史上最低", replacement: "诚意好价"},
			{term: "历史最低", replacement: "诚意好价"},
			{term: "销量冠军", replacement: "人气热销"},
			{term: "第一品牌", replacement: "人气品牌"},
		},
	},
	{
		category:   "医疗/虚假功效",
		level:      "high",
		suggestion: "普通商品不得宣称医疗 / 治疗 / 根治等功效，删除或改为真实使用体验描述",
		terms: []ruleTerm{
			{term: "根治", replacement: "舒缓改善"},
			{term: "包治", replacement: "贴心呵护"},
			{term: "治愈", replacement: "温和舒缓"},
			{term: "药到病除", replacement: "带来舒适体验"},
			{term: "立竿见影", replacement: "体验直观"},
			{term: "三天见效", replacement: "持续使用体验更佳"},
			{term: "七天见效", replacement: "坚持使用感受变化"},
			{term: "永不复发", replacement: "持久稳定体验"},
			{term: "彻底根除", replacement: "深入改善"},
			{term: "疗效", replacement: "使用体验"},
			{term: "抗癌"},
			{term: "消炎", replacement: "舒缓不适"},
			{term: "杀菌", replacement: "洁净呵护"},
			{term: "处方药"},
			{term: "药妆", replacement: "专研护肤"},
			{term: "医学级", replacement: "专研级"},
			{term: "医疗级", replacement: "高洁净标准"},
			{term: "特效药"},
		},
	},
	{
		category:   "需认证宣称",
		level:      "med",
		suggestion: "「纯天然 / 有机 / 零添加」需权威认证或检测依据，无依据请删除或改为成分实述",
		terms: []ruleTerm{
			{term: "100%天然", replacement: "甄选自然来源"},
			{term: "纯天然", replacement: "甄选植物来源"},
			{term: "零添加", replacement: "精简配方"},
			{term: "无添加", replacement: "温和精简配方"},
			{term: "有机食品", replacement: "甄选食材"},
		},
	},
	{
		category:   "虚假紧迫",
		level:      "med",
		suggestion: "虚假限时限量属平台违规营销（限流/处罚）；若非真实可举证的活动请删除，真实活动请保留凭证",
		terms: []ruleTerm{
			{term: "最后一天", replacement: "限时活动期"},
			{term: "仅此一天", replacement: "活动期间"},
			{term: "错过不再有", replacement: "欢迎了解活动详情"},
			{term: "马上涨价", replacement: "活动期后恢复日常价"},
			{term: "明天恢复原价", replacement: "以活动页展示为准"},
			{term: "最后几件", replacement: "库存以页面显示为准"},
			{term: "最后几单", replacement: "数量以页面显示为准"},
		},
	},
}

// ScanText 扫描单段文案中的广告法风险词：
// 执行最长匹配去重（如命中「全网最低价」折叠「全网最低」「最低价」，命中「100%天然」折叠「100%」），
// 并按 high 高风险优先、同级别按词长降序排序。
func ScanText(text string) []Violation {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return nil
	}
	seen := make(map[string]struct{})
	matched := make([]Violation, 0)
	for _, rule := range rules {
		for _, entry := range rule.terms {
			if _, exists := seen[entry.term]; exists {
				continue
			}
			if strings.Contains(clean, entry.term) {
				seen[entry.term] = struct{}{}
				matched = append(matched, Violation{
					Term:        entry.term,
					Category:    rule.category,
					Level:       rule.level,
					Suggestion:  rule.suggestion,
					Replacement: entry.replacement,
				})
			}
		}
	}
	if len(matched) == 0 {
		return nil
	}
	// 最长匹配去重：若某命中词是另一更长命中词的子串，则折叠该短词。
	deduped := make([]Violation, 0, len(matched))
	for _, item := range matched {
		shadowed := false
		for _, other := range matched {
			if other.Term != item.Term && strings.Contains(other.Term, item.Term) {
				shadowed = true
				break
			}
		}
		if !shadowed {
			deduped = append(deduped, item)
		}
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		if deduped[i].Level != deduped[j].Level {
			return deduped[i].Level == "high"
		}
		return len([]rune(deduped[i].Term)) > len([]rune(deduped[j].Term))
	})
	return deduped
}

// ScanTexts 批量扫描命名文本字段，返回扁平化的带字段名告警列表。
func ScanTexts(entries []TextEntry) []FieldViolation {
	if len(entries) == 0 {
		return nil
	}
	out := make([]FieldViolation, 0)
	for _, entry := range entries {
		violations := ScanText(entry.Text)
		for _, v := range violations {
			out = append(out, FieldViolation{
				Field:       entry.Field,
				Text:        strings.TrimSpace(entry.Text),
				Term:        v.Term,
				Category:    v.Category,
				Level:       v.Level,
				Suggestion:  v.Suggestion,
				Replacement: v.Replacement,
			})
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
