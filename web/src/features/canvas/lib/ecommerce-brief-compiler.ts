/**
 * 电商视觉企划起手纯域编译器（L1 纯域，零 React/DOM 依赖）：
 * 提供目标平台、交付类型、内置风格兜底目录、色板 HEX 解析与结构化起手指令构造。
 */
import type {
    EcommerceBriefCharacterCard,
    EcommerceBriefProductCard,
} from "@/features/canvas/lib/canvas-anchor-cards";
import type { CanvasAgentPermissionMode } from "@/features/canvas/services/api/agent-control";
import type { KnowledgePreset, KnowledgeStylePreset } from "@/shared/types/knowledge";

type EcommerceBriefImageRef = {
    nodeId: string;
    label: string;
    title?: string;
};

type EcommerceBriefDraft = {
    platform: string;
    deliverableType: string;
    count: number;
    style: KnowledgeStylePreset;
    extraNotes?: string;
    selectedImages: ReadonlyArray<EcommerceBriefImageRef>;
    selectedProductCards?: readonly EcommerceBriefProductCard[];
    selectedCharacterCards?: readonly EcommerceBriefCharacterCard[];
    permissionMode?: CanvasAgentPermissionMode;
};

export const TARGET_PLATFORMS = [
    "淘宝 / 天猫",
    "京东",
    "抖音",
    "小红书",
    "拼多多",
    "Amazon",
    "Shopify",
] as const;

export const DELIVERABLE_TYPES = [
    "主图 + 卖点套图",
    "主图",
    "详情长图",
    "白底图",
    "多角度套图",
    "场景图",
] as const;

export const OUTPUT_COUNTS = [3, 4, 6] as const;

export const STYLE_GROUPS = [
    "全部",
    "静谧治愈",
    "电音燃动",
    "潮流先锋",
    "都市质感",
    "活力趣味",
] as const;

const FALLBACK_HEX_PALETTE = ["#94A3B8", "#CBD5E1", "#E2E8F0"] as const;

/**
 * 轻量兜底商业视觉风格目录（与内置系统知识库 5 组 20 套对齐，仅在接口离线/空库时兜底防空白）。
 */
export const FALLBACK_STYLE_PRESETS: readonly KnowledgeStylePreset[] = [
    {
        key: "quiet-healing",
        group: "静谧治愈",
        label: "安静治愈",
        palette: ["雾白 #F4F1EC", "燕麦 #D9CBB4", "鼠尾草绿 #A3B18A"],
        summary: "晨光窗边亚麻与原木托盘，大面积留白，侧窗柔光低对比，节奏舒缓。",
        entryId: "fallback-quiet-healing",
    },
    {
        key: "warm-companion",
        group: "静谧治愈",
        label: "温情陪伴",
        palette: ["奶油杏 #F6E3C8", "蜜桃粉 #F4B6A6", "暖木棕 #A9744F"],
        summary: "暖色家居真实生活片刻，午后暖窗逆光勾勒轮廓，亲切温暖。",
        entryId: "fallback-warm-companion",
    },
    {
        key: "nature-organic",
        group: "静谧治愈",
        label: "自然有机",
        palette: ["苔藓绿 #6B8F4E", "陶土橘 #C9734A", "亚麻米 #EDE3D1"],
        summary: "苔藓、石块与林间斑驳叶影自然布景，突出天然原料与有机质感。",
        entryId: "fallback-nature-organic",
    },
    {
        key: "minimal-white",
        group: "静谧治愈",
        label: "极简留白",
        palette: ["纯白 #FFFFFF", "浅雾灰 #E6E7E9", "原木 #C8A97E"],
        summary: "无缝浅色背景与几何石膏台座，大面积柔光均匀照明，克制纯粹。",
        entryId: "fallback-minimal-white",
    },
    {
        key: "electro-cyber",
        group: "电音燃动",
        label: "电音赛博",
        palette: ["午夜黑 #0B0B12", "霓虹紫 #8B5CF6", "电光青 #22D3EE"],
        summary: "暗场黑色反光地面与霓虹轮廓光，商品居中悬浮，强氛围视觉冲击。",
        entryId: "fallback-electro-cyber",
    },
    {
        key: "future-tech",
        group: "电音燃动",
        label: "科技未来",
        palette: ["深空蓝 #0A1A33", "极光青 #3DE0D0", "冷白 #E8F1FF"],
        summary: "深空蓝悬浮空间与冷色边缘光高对比，发布会级科技拆解质感。",
        entryId: "fallback-future-tech",
    },
    {
        key: "hardcore-proof",
        group: "电音燃动",
        label: "硬核实证",
        palette: ["石墨黑 #1C1C1E", "钢蓝 #3A6EA5", "信号橙 #FF6A13"],
        summary: "实验舱深灰棚拍，左右分栏大特写配理性信息卡，冷硬顶光突出结构细节。",
        entryId: "fallback-hardcore-proof",
    },
    {
        key: "sport-power",
        group: "电音燃动",
        label: "运动机能",
        palette: ["荧光绿 #C6FF00", "碳黑 #111111", "冰川白 #F2F5F7"],
        summary: "高速动感斜向构图与高速快门硬光，强明暗对比呈现爆发力。",
        entryId: "fallback-sport-power",
    },
    {
        key: "street-trend",
        group: "潮流先锋",
        label: "潮流街头",
        palette: ["荧光黄 #E8FF3A", "混凝土灰 #8A8D91", "纯黑 #000000"],
        summary: "涂鸦墙与混凝土地面偏轴拼贴，闪光灯直打干脆硬光，街头潮流态度。",
        entryId: "fallback-street-trend",
    },
    {
        key: "dopamine-pop",
        group: "潮流先锋",
        label: "多巴胺撞色",
        palette: ["活力橙 #FF7A00", "电光紫 #7B2FF7", "草莓粉 #FF4FA3"],
        summary: "高饱和大色块对撞分区，彩色几何台座与明亮高调光，抓眼吸睛。",
        entryId: "fallback-dopamine-pop",
    },
    {
        key: "guochao",
        group: "潮流先锋",
        label: "国潮新中式",
        palette: ["朱砂红 #C8102E", "鎏金 #C9A45C", "墨黑 #1A1A1A"],
        summary: "朱红与鎏金东方布景，窗棂云纹与戏剧化暖金侧光，中轴对称构图。",
        entryId: "fallback-guochao",
    },
    {
        key: "y2k",
        group: "潮流先锋",
        label: "Y2K 千禧",
        palette: ["镭射银 #C0C6D0", "泡泡粉 #FF8AD8", "电子蓝 #3A7BFF"],
        summary: "镭射银与泡泡粉千禧未来感，强高光反射叠加彩虹折射质感。",
        entryId: "fallback-y2k",
    },
    {
        key: "urban-modern",
        group: "都市质感",
        label: "都市摩登",
        palette: ["石墨灰 #3C3F44", "冷白 #F2F4F7", "克莱因蓝 #002FA7"],
        summary: "落地窗城市天际线与通勤桌面，冷调日光配玻璃反射，高效从容。",
        entryId: "fallback-urban-modern",
    },
    {
        key: "light-luxury",
        group: "都市质感",
        label: "轻奢质感",
        palette: ["香槟金 #D4B98C", "墨黑 #141414", "象牙白 #F6F1E7"],
        summary: "暗场洞石与丝绒台面配金属托盘，轮廓光加顶部柔光，细腻沉稳。",
        entryId: "fallback-light-luxury",
    },
    {
        key: "retro-film",
        group: "都市质感",
        label: "复古胶片",
        palette: ["焦糖棕 #A0522D", "橄榄绿 #6B7F3A", "米黄 #EADBC0"],
        summary: "午后低角度暖硬光与胶片颗粒，相册拼贴排版，温暖怀旧氛围。",
        entryId: "fallback-retro-film",
    },
    {
        key: "magazine-editorial",
        group: "都市质感",
        label: "杂志编辑",
        palette: ["墨黑 #111111", "纸白 #FAFAF7", "番茄红 #E63B2E"],
        summary: "时尚刊物纯色背景棚拍，大衬线标题与细栏排版，硬光干净投影。",
        entryId: "fallback-magazine-editorial",
    },
    {
        key: "cute-playful",
        group: "活力趣味",
        label: "活力萌趣",
        palette: ["柠檬黄 #FFD93D", "糖果粉 #FF8FB1", "天空蓝 #6EC6FF"],
        summary: "明亮糖果色布景配气泡贴纸环绕居中商品，高调柔光元气满满。",
        entryId: "fallback-cute-playful",
    },
    {
        key: "hand-drawn",
        group: "活力趣味",
        label: "手绘童趣",
        palette: ["蜡笔橙 #F7A35C", "蜡笔蓝 #7FB3E6", "奶白 #FFF8EC"],
        summary: "商品实拍叠加蜡笔手绘插画与纸张纹理，柔和平光温暖叙事。",
        entryId: "fallback-hand-drawn",
    },
    {
        key: "pain-contrast",
        group: "活力趣味",
        label: "痛点对比",
        palette: ["警示红 #E53935", "冷灰 #9AA0A6", "清新绿 #2BB673"],
        summary: "分栏对比旧痛点与新方案，均匀平光保证前后细节真实可比。",
        entryId: "fallback-pain-contrast",
    },
    {
        key: "festival-gift",
        group: "活力趣味",
        label: "节日礼赠",
        palette: ["礼盒红 #B71C1C", "香槟金 #D4AF37", "奶白 #FFF6E9"],
        summary: "礼盒、丝带与暖色散景光斑，居中对称突出赠礼仪式感。",
        entryId: "fallback-festival-gift",
    },
];

const HEX_COLOR_RE = /#(?:[0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b/;

/**
 * 从知识库风格 `palette` 字符串数组解析最多 3 个真实 `#HEX` 色值；
 * 当某项无合法 `#HEX` 或总数不足 3 个时安全降级为中性色，保证三联叠球色票稳定展示。
 */
export function parseStylePaletteHexes(palette: readonly string[] | undefined): [string, string, string] {
    const parsed: string[] = [];
    for (const token of palette ?? []) {
        const match = HEX_COLOR_RE.exec(token);
        if (match) parsed.push(match[0].toUpperCase());
        if (parsed.length >= 3) break;
    }
    return [
        parsed[0] ?? FALLBACK_HEX_PALETTE[0],
        parsed[1] ?? FALLBACK_HEX_PALETTE[1],
        parsed[2] ?? FALLBACK_HEX_PALETTE[2],
    ];
}

/** 提炼单行氛围短评，保持 2 列色票行视觉轻盈齐整。 */
export function formatBriefMood(summary: string): string {
    const clean = summary.trim().replace(/[。！!]+$/, "");
    const firstClause = clean.split(/[，,；;]/)[0] ?? clean;
    return firstClause.length > 14 ? `${firstClause.slice(0, 14)}…` : firstClause;
}

/** 按出图类型映射对应的系统知识库预设场景。 */
export function resolveKnowledgePresetForDeliverable(deliverableType: string): KnowledgePreset {
    return deliverableType === "详情长图" ? "ecommerce_detail" : "ecommerce_main";
}

/**
 * 构造结构化电商企划起手指令：
 * - 原生直通已绑定商品卡（`product`）与角色卡（`character`）的已填结构化事实；
 * - 按当前会话权限档位（`permissionMode`）与商品卡事实完备度自适应输出执行要求，消除 `auto` 模式死板停顿。
 */
export function buildEcommerceBriefPrompt(draft: EcommerceBriefDraft): string {
    const paletteText = draft.style.palette.length
        ? draft.style.palette.join(" / ")
        : parseStylePaletteHexes(draft.style.palette).join(" / ");
    const productCards = draft.selectedProductCards ?? [];
    const characterCards = draft.selectedCharacterCards ?? [];
    const permissionMode: CanvasAgentPermissionMode = draft.permissionMode ?? "request_approval";

    const lines = [
        "请按以下结构化电商企划配置启动创作：",
        `- 目标平台：${draft.platform}`,
        `- 出图类型：${draft.deliverableType}`,
        `- 计划张数：${draft.count} 张`,
        `- 锁定视觉风格：${draft.style.label}（${draft.style.group}）`,
        `- 锁定色板：${paletteText}`,
        `- 风格光影与氛围基准：${draft.style.summary}`,
    ];

    for (const card of productCards) {
        lines.push(`- 绑定商品卡：「${card.name}」（节点 ID: ${card.nodeId}，已激活参考图 ${card.activeImageCount} 张）`);
        if (card.visualAnchor) {
            lines.push(`  - 外观视觉锚点：${card.visualAnchor}`);
        }
        if (card.verifiedSpecs) {
            lines.push(`  - 已核对规格：${card.verifiedSpecs}`);
        }
        if (card.sellingPoints.length > 0) {
            lines.push(`  - 核心卖点：${card.sellingPoints.join("；")}`);
        }
        if (card.avoidClaims) {
            lines.push(`  - 禁编造约束：${card.avoidClaims}`);
        }
    }

    for (const char of characterCards) {
        const outfitNote = char.outfitLabel ? `，当前造型：${char.outfitLabel}` : "";
        lines.push(`- 绑定模特/角色卡：「${char.name}」（节点 ID: ${char.nodeId}，已激活参考图 ${char.activeImageCount} 张${outfitNote}）`);
        if (char.role) {
            lines.push(`  - 身份定位：${char.role}`);
        }
        if (char.appearance) {
            lines.push(`  - 外貌特征：${char.appearance}`);
        }
        if (char.clothing) {
            lines.push(`  - 服装造型：${char.clothing}`);
        }
        if (char.consistencyLock) {
            lines.push(`  - 一致性锁词：${char.consistencyLock}`);
        }
    }

    if (draft.selectedImages.length > 0) {
        const referenceDesc = draft.selectedImages
            .map((img) => `「${img.title || img.label}」（节点 ID: ${img.nodeId}）`)
            .join("、");
        lines.push(`- 商品参考图：${referenceDesc}`);
    } else if (productCards.length === 0 && characterCards.length === 0) {
        lines.push("- 商品参考图：暂未附带参考图（本次先按文字企划起手，确认方案后可再补充商品实拍图）");
    }

    const extra = draft.extraNotes?.trim();
    if (extra) {
        lines.push(`- 补充说明：${extra}`);
    }

    const hasVisualInputs =
        draft.selectedImages.length > 0
        || productCards.some((card) => card.activeImageCount > 0)
        || characterCards.some((char) => char.activeImageCount > 0);
    const hasCompleteProductFacts =
        productCards.length > 0
        && productCards.some((card) => card.sellingPoints.length > 0 || Boolean(card.verifiedSpecs?.trim()));

    if (permissionMode === "auto") {
        if (hasCompleteProductFacts) {
            lines.push(
                "",
                "【自动模式直通执行要求】",
                `1. 看图与查规范：${hasVisualInputs ? "先调用 `canvas_inspect_image` 看清已绑定商品卡/参考图中的包装外观与材质细节，并" : "先"}调用 \`knowledge_search\` 核查「${draft.platform}」的平台规范、安全区要求与对应行业品类视觉方法；`,
                `2. 锁定风格与事实边界：整套 ${draft.count} 张画面全程严格锁定「${draft.style.label}」风格名称、色板（${paletteText}）与统一光影版式体系；直接以已绑定商品卡已填事实与包装可见信息为准（无需再弹重复的卖点询问表单打断流程；严禁虚构卡外未确认的材质、功效、检测数据、规格参数或价格）；`,
                `3. 建分镜并直接批量出图：在画布创建 ${draft.count} 张分镜规划与占位节点并连线绑定锚点卡后，直接调用 \`generate_media_batch\`（传入 \`items\` 与 \`groupTitle\`，锁定当前风格与色板）一气呵成批量出图；`,
                "4. 成图质检总结：整批出图完成后，调用 `canvas_inspect_image` 做成图外观一致性与文字可读性质检总结。",
            );
        } else {
            lines.push(
                "",
                "【自动模式一次确认直通执行要求】",
                `1. 看图与查规范：${hasVisualInputs ? "先调用 `canvas_inspect_image` 仔细观察已附带的商品图像（主体外观、颜色、结构与包装文字），并" : "先"}调用 \`knowledge_search\` 核查「${draft.platform}」的平台规范、安全区要求与对应行业品类视觉方法；`,
                `2. 锁定风格体系：整套 ${draft.count} 张画面全程严格锁定「${draft.style.label}」风格名称、色板（${paletteText}）与统一光影版式体系，禁止不同分屏串风格；`,
                `3. 仅一次表单确认核心卖点：仅通过 1 次 \`present_choices\` 交互表单确认核心卖点与 ${draft.count} 张屏序方向；严禁虚构未经我确认的材质、功效、检测数据、规格参数或价格；`,
                `4. 提交表单后自动建卡与批量出图：在我提交表单后，自动建卡、建 ${draft.count} 张分镜规划并直接调用 \`generate_media_batch\`（传入 \`items\` 与 \`groupTitle\`，锁定当前风格与色板）批量出图，中间绝不再停下来要求我二次输入“开始生成”；整批出图完成后调用 \`canvas_inspect_image\` 做成图一致性与文字可读性质检总结。`,
            );
        }
    } else {
        lines.push(
            "",
            "【强制按以下 4 步执行，严禁跳步】",
            `1. 看图与查规范：${hasVisualInputs ? "先调用 `canvas_inspect_image` 仔细观察已附带的商品参考图（主体外观、颜色、结构与包装文字），并" : "先"}调用 \`knowledge_search\` 核查「${draft.platform}」的平台规范、安全区要求与对应行业品类视觉方法；`,
            `2. 锁定风格体系：整套 ${draft.count} 张画面全程严格锁定「${draft.style.label}」风格名称、色板（${paletteText}）与统一光影版式体系，禁止不同分屏串风格；`,
            `3. 交互表单确认真实卖点：${hasCompleteProductFacts ? "结合已绑定商品卡内的卖点与规格，先通过 `present_choices` 交互表单向我确认每张画面的屏序重点与补充要求" : "先通过 `present_choices` 交互表单向我确认商品的真实核心卖点、受众定位与每张画面方向"}；严禁虚构未经我确认的材质、功效、检测数据、规格参数或价格；`,
            `4. 审批后批量生成：在我确认企划表单并审阅完 ${draft.count} 张分镜规划后，调用 \`generate_media_batch\` 发起生成审批，待我明确批准再执行批量生成。`,
        );
    }

    return lines.join("\n");
}
