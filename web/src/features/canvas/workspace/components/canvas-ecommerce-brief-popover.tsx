import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ArrowUp, Check, ChevronDown, Image as ImageIcon, Palette, X } from "lucide-react";
import { Button, Spin, Tooltip } from "antd";

import { fetchKnowledgeStylePresets } from "@/shared/api/knowledge";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { KnowledgePreset, KnowledgeStylePreset } from "@/shared/types/knowledge";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";

type EcommerceBriefDraft = {
    platform: string;
    deliverableType: string;
    count: number;
    style: KnowledgeStylePreset;
    extraNotes?: string;
    selectedImages: ReadonlyArray<Pick<CanvasResourceReference, "nodeId" | "label" | "title">>;
};

type CanvasEcommerceBriefPopoverProps = {
    projectId: string;
    selectedImageReferences?: CanvasResourceReference[];
    disabled?: boolean;
    onSubmitBrief: (prompt: string, referenceNodeIds: string[]) => void | Promise<void>;
};

type OpenDropdownKey = "platform" | "deliverable" | "count" | null;

const TARGET_PLATFORMS = [
    "淘宝 / 天猫",
    "京东",
    "抖音",
    "小红书",
    "拼多多",
    "Amazon",
    "Shopify",
] as const;

const DELIVERABLE_TYPES = [
    "主图 + 卖点套图",
    "主图",
    "详情长图",
    "白底图",
    "多角度套图",
    "场景图",
] as const;

const OUTPUT_COUNTS = [3, 4, 6] as const;

const STYLE_GROUPS = [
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
const FALLBACK_STYLE_PRESETS: readonly KnowledgeStylePreset[] = [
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
function formatBriefMood(summary: string): string {
    const clean = summary.trim().replace(/[。！!]+$/, "");
    const firstClause = clean.split(/[，,；;]/)[0] ?? clean;
    return firstClause.length > 14 ? `${firstClause.slice(0, 14)}…` : firstClause;
}

/** 按出图类型映射对应的系统知识库预设场景。 */
function resolveKnowledgePresetForDeliverable(deliverableType: string): KnowledgePreset {
    return deliverableType === "详情长图" ? "ecommerce_detail" : "ecommerce_main";
}

/**
 * 构造强约束 4 步电商企划起手指令：
 * 解决弱模型跳步、画风打架与虚构卖点问题，直接驱动通用画布助手按标准企划流推进。
 */
export function buildEcommerceBriefPrompt(draft: EcommerceBriefDraft): string {
    const paletteText = draft.style.palette.length
        ? draft.style.palette.join(" / ")
        : parseStylePaletteHexes(draft.style.palette).join(" / ");
    const referenceDesc = draft.selectedImages.length
        ? draft.selectedImages
              .map((img) => `「${img.title || img.label}」（节点 ID: ${img.nodeId}）`)
              .join("、")
        : "暂未附带参考图（本次先按文字企划起手，确认方案后可再补充商品实拍图）";

    const lines = [
        "请按以下结构化电商企划配置启动创作：",
        `- 目标平台：${draft.platform}`,
        `- 出图类型：${draft.deliverableType}`,
        `- 计划张数：${draft.count} 张`,
        `- 锁定视觉风格：${draft.style.label}（${draft.style.group}）`,
        `- 锁定色板：${paletteText}`,
        `- 风格光影与氛围基准：${draft.style.summary}`,
        `- 商品参考图：${referenceDesc}`,
    ];

    const extra = draft.extraNotes?.trim();
    if (extra) {
        lines.push(`- 补充说明：${extra}`);
    }

    lines.push(
        "",
        "【强制按以下 4 步执行，严禁跳步】",
        `1. 看图与查规范：${draft.selectedImages.length ? "先调用 `canvas_inspect_image` 仔细观察已附带的商品参考图（主体外观、颜色、结构与包装文字），并" : "先"}调用 \`knowledge_search\` 核查「${draft.platform}」的平台规范、安全区要求与对应行业品类视觉方法；`,
        `2. 锁定风格体系：整套 ${draft.count} 张画面全程严格锁定「${draft.style.label}」风格名称、色板（${paletteText}）与统一光影版式体系，禁止不同分屏串风格；`,
        "3. 交互表单确认真实卖点：先通过交互表单向我确认商品的真实核心卖点、受众定位与每张画面方向；严禁虚构未经我确认的材质、功效、检测数据、规格参数或价格；",
        `4. 审批后批量生成：在我确认企划表单并审阅完 ${draft.count} 张分镜规划后，发起生成审批，待我明确批准再执行批量生成。`,
    );

    return lines.join("\n");
}

/**
 * 可视化风格色板 & 电商企划起手浮层（方案 E · 苹果 / Linear 极致原生克制流）：
 * - 496px 宽，砍掉冗余标题栏，顶部直接由 3 枚轻柔参数词槽（平台 / 类型 / 张数）+ 已选参考图叠放缩略图开篇；
 * - 极简下划线分组导航 + 2 列去边框三联叠球色票行，选态柔和克制，全界面严格 12px 统一字号；
 * - 底部一体化无框输入即发条，回车或点击箭头直接切换知识库预设并提交强约束 4 步企划指令。
 */
export function CanvasEcommerceBriefPopover({
    projectId,
    selectedImageReferences = [],
    disabled = false,
    onSubmitBrief,
}: CanvasEcommerceBriefPopoverProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";
    const setKnowledgePreset = useKnowledgeStore((state) => state.setPreset);

    const buttonRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const hasFetchedRef = useRef(false);

    const [open, setOpen] = useState(false);
    const [openDropdown, setOpenDropdown] = useState<OpenDropdownKey>(null);
    const [buttonRect, setButtonRect] = useState<DOMRect | null>(null);
    const [loadingStyles, setLoadingStyles] = useState(false);
    const [styles, setStyles] = useState<KnowledgeStylePreset[]>(() => [...FALLBACK_STYLE_PRESETS]);

    const [platform, setPlatform] = useState<string>(TARGET_PLATFORMS[0]);
    const [deliverableType, setDeliverableType] = useState<string>(DELIVERABLE_TYPES[0]);
    const [count, setCount] = useState<number>(OUTPUT_COUNTS[1]);
    const [activeGroup, setActiveGroup] = useState<string>("全部");
    const [selectedStyleKey, setSelectedStyleKey] = useState<string>(FALLBACK_STYLE_PRESETS[0]!.key);
    const [extraNotes, setExtraNotes] = useState("");

    // 打开时懒加载后台视觉风格预设，成功且非空则替换兜底目录；失败/空库静默保留兜底避免空白
    useEffect(() => {
        if (!open || hasFetchedRef.current) return;
        let cancelled = false;
        setLoadingStyles(true);
        void fetchKnowledgeStylePresets()
            .then((items) => {
                if (cancelled) return;
                hasFetchedRef.current = true;
                if (Array.isArray(items) && items.length > 0) {
                    setStyles(items);
                    setSelectedStyleKey((current) =>
                        items.some((item) => item.key === current) ? current : items[0]!.key,
                    );
                }
            })
            .catch(() => {
                // 保持兜底默认风格，不中断用户企划起手
            })
            .finally(() => {
                if (!cancelled) setLoadingStyles(false);
            });
        return () => {
            cancelled = true;
        };
    }, [open]);

    useEffect(() => {
        if (!open) {
            setOpenDropdown(null);
            return;
        }
        const syncPosition = () => setButtonRect(buttonRef.current?.getBoundingClientRect() || null);
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (buttonRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            if (document.activeElement instanceof HTMLElement && panelRef.current?.contains(document.activeElement)) {
                document.activeElement.blur();
            }
            setOpen(false);
        };
        const closeOnEsc = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            if (openDropdown) {
                setOpenDropdown(null);
            } else {
                setOpen(false);
            }
        };

        syncPosition();
        window.addEventListener("resize", syncPosition);
        window.addEventListener("scroll", syncPosition, true);
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        window.addEventListener("keydown", closeOnEsc);
        return () => {
            window.removeEventListener("resize", syncPosition);
            window.removeEventListener("scroll", syncPosition, true);
            window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
            window.removeEventListener("keydown", closeOnEsc);
        };
    }, [open, openDropdown]);

    const filteredStyles = useMemo(() => {
        if (activeGroup === "全部") return styles;
        return styles.filter((item) => item.group === activeGroup);
    }, [activeGroup, styles]);

    const selectedStyle = useMemo(
        () => styles.find((item) => item.key === selectedStyleKey) ?? styles[0] ?? FALLBACK_STYLE_PRESETS[0]!,
        [selectedStyleKey, styles],
    );

    const targetKnowledgePreset = resolveKnowledgePresetForDeliverable(deliverableType);

    const handleSendBrief = () => {
        if (disabled) return;
        setKnowledgePreset(projectId, targetKnowledgePreset);
        const prompt = buildEcommerceBriefPrompt({
            platform,
            deliverableType,
            count,
            style: selectedStyle,
            extraNotes,
            selectedImages: selectedImageReferences,
        });
        const referenceNodeIds = selectedImageReferences.map((item) => item.nodeId);
        setOpenDropdown(null);
        setOpen(false);
        void onSubmitBrief(prompt, referenceNodeIds);
    };

    const hairline = isDark ? "rgba(255, 255, 255, 0.09)" : "rgba(15, 23, 42, 0.08)";
    const borderStrong = isDark ? "rgba(255, 255, 255, 0.28)" : "rgba(15, 23, 42, 0.22)";
    const trackBg = isDark ? "rgba(255, 255, 255, 0.065)" : "rgba(15, 23, 42, 0.048)";
    const hoverBg = isDark ? "rgba(255, 255, 255, 0.06)" : "rgba(15, 23, 42, 0.045)";
    const activeSoftBg = isDark ? "rgba(255, 255, 255, 0.105)" : "rgba(15, 23, 42, 0.075)";
    const solidBg = isDark ? "#16161a" : "#ffffff";
    const accentBg = isDark ? "#f4f4f5" : "#18181b";
    const accentFg = isDark ? "#111113" : "#ffffff";
    const swatchRing = isDark ? "rgba(255, 255, 255, 0.18)" : "rgba(15, 23, 42, 0.12)";
    const menuShadow = isDark
        ? "0 20px 48px rgba(0, 0, 0, 0.65), 0 2px 10px rgba(0, 0, 0, 0.4)"
        : "0 18px 44px rgba(15, 23, 42, 0.13), 0 2px 8px rgba(15, 23, 42, 0.05)";

    const renderTokenDropdown = <T extends string | number>(
        key: Exclude<OpenDropdownKey, null>,
        ariaLabel: string,
        displayValue: string,
        options: readonly T[],
        formatOption: (opt: T) => string,
        isOptionActive: (opt: T) => boolean,
        onSelect: (opt: T) => void,
    ) => {
        const isOpen = openDropdown === key;
        return (
            <span className="relative inline-flex">
                <button
                    type="button"
                    aria-label={ariaLabel}
                    aria-haspopup="listbox"
                    aria-expanded={isOpen}
                    className="inline-flex h-[26px] cursor-pointer items-center gap-1 rounded-[7px] px-2.5 text-[12px] font-medium leading-[18px] transition-colors"
                    style={{
                        background: isOpen ? activeSoftBg : trackBg,
                        color: theme.node.text,
                        boxShadow: isOpen ? `inset 0 0 0 1px ${borderStrong}` : "none",
                    }}
                    onClick={(event) => {
                        event.stopPropagation();
                        setOpenDropdown((current) => (current === key ? null : key));
                    }}
                >
                    <span>{displayValue}</span>
                    <ChevronDown className="size-3 shrink-0" style={{ color: theme.node.faint }} />
                </button>
                {isOpen ? (
                    <div
                        role="listbox"
                        aria-label={ariaLabel}
                        className="absolute top-[calc(100%+6px)] left-0 z-50 min-w-[148px] rounded-[12px] border p-1"
                        style={{
                            background: solidBg,
                            borderColor: hairline,
                            boxShadow: menuShadow,
                        }}
                        onClick={(event) => event.stopPropagation()}
                    >
                        {options.map((opt) => {
                            const active = isOptionActive(opt);
                            const label = formatOption(opt);
                            return (
                                <button
                                    key={String(opt)}
                                    type="button"
                                    role="option"
                                    aria-selected={active}
                                    className="flex h-8 w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 text-left text-[12px] leading-[18px] transition-colors"
                                    style={{
                                        background: active ? trackBg : "transparent",
                                        color: active ? theme.node.text : theme.node.muted,
                                        fontWeight: active ? 500 : 400,
                                    }}
                                    onMouseEnter={(event) => {
                                        if (!active) event.currentTarget.style.background = hoverBg;
                                    }}
                                    onMouseLeave={(event) => {
                                        if (!active) event.currentTarget.style.background = "transparent";
                                    }}
                                    onClick={() => {
                                        onSelect(opt);
                                        setOpenDropdown(null);
                                    }}
                                >
                                    <span>{label}</span>
                                    {active ? <Check className="size-3 shrink-0" strokeWidth={2.5} /> : null}
                                </button>
                            );
                        })}
                    </div>
                ) : null}
            </span>
        );
    };

    const refSummaryTitle = selectedImageReferences.length > 0
        ? `已自动附带 ${selectedImageReferences.length} 张参考图：${selectedImageReferences
              .map((img) => img.title || img.label)
              .join("、")}`
        : "当前未选中参考图，可在画布点选商品图或直接文字起手";

    const panel = open && buttonRect ? (() => {
        const width = 496;
        const gap = 8;
        const margin = 12;
        const maxHeight = Math.min(520, Math.max(320, buttonRect.top - margin * 2));
        const style = {
            position: "fixed" as const,
            zIndex: 1200,
            width,
            maxWidth: "calc(100vw - 24px)",
            left: Math.max(margin, Math.min(window.innerWidth - width - margin, buttonRect.left)),
            bottom: window.innerHeight - buttonRect.top + gap,
            maxHeight,
            background: isDark ? "rgba(22, 22, 26, 0.97)" : "rgba(255, 255, 255, 0.97)",
            border: `1px solid ${hairline}`,
            borderRadius: 16,
            boxShadow: isDark
                ? "0 32px 72px rgba(0, 0, 0, 0.66), 0 2px 12px rgba(0, 0, 0, 0.42)"
                : "0 28px 68px rgba(15, 23, 42, 0.12), 0 2px 10px rgba(15, 23, 42, 0.05)",
            overflow: "visible",
            color: theme.node.text,
            fontSize: 12,
            lineHeight: "18px",
        };

        return createPortal(
            <div
                ref={panelRef}
                data-canvas-ecommerce-brief-popover="true"
                className={`flex flex-col ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={style}
                onPointerDown={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={() => {
                    if (openDropdown) setOpenDropdown(null);
                }}
            >
                {/* 顶栏直接融合参数词槽（零多余标题栏与套框） */}
                <div
                    className="flex shrink-0 items-center justify-between gap-2 border-b px-4 py-3"
                    style={{ borderColor: hairline }}
                >
                    <div className="flex flex-wrap items-center gap-1.5">
                        {renderTokenDropdown(
                            "platform",
                            "选择目标平台",
                            platform,
                            TARGET_PLATFORMS,
                            (opt) => opt,
                            (opt) => opt === platform,
                            (opt) => setPlatform(opt),
                        )}
                        {renderTokenDropdown(
                            "deliverable",
                            "选择出图类型",
                            deliverableType,
                            DELIVERABLE_TYPES,
                            (opt) => opt,
                            (opt) => opt === deliverableType,
                            (opt) => setDeliverableType(opt),
                        )}
                        {renderTokenDropdown(
                            "count",
                            "选择生成张数",
                            `${count} 张`,
                            OUTPUT_COUNTS,
                            (opt) => `${opt} 张`,
                            (opt) => opt === count,
                            (opt) => setCount(opt),
                        )}
                    </div>

                    <div className="flex shrink-0 items-center gap-2">
                        {selectedImageReferences.length > 0 ? (
                            <Tooltip title={refSummaryTitle}>
                                <span
                                    className="inline-flex items-center -space-x-1.5"
                                    aria-label={refSummaryTitle}
                                >
                                    {selectedImageReferences.slice(0, 3).map((ref) =>
                                        ref.previewUrl ? (
                                            <img
                                                key={ref.nodeId}
                                                src={ref.previewUrl}
                                                alt={ref.title || ref.label}
                                                className="size-5 rounded-full object-cover"
                                                style={{ boxShadow: `0 0 0 1.5px ${solidBg}` }}
                                            />
                                        ) : (
                                            <span
                                                key={ref.nodeId}
                                                className="grid size-5 place-items-center rounded-full"
                                                style={{
                                                    background: trackBg,
                                                    color: theme.node.muted,
                                                    boxShadow: `0 0 0 1.5px ${solidBg}`,
                                                }}
                                            >
                                                <ImageIcon className="size-3" />
                                            </span>
                                        ),
                                    )}
                                </span>
                            </Tooltip>
                        ) : (
                            <Tooltip title={refSummaryTitle}>
                                <span
                                    className="inline-flex items-center text-[12px] leading-[18px]"
                                    style={{ color: theme.node.faint }}
                                    aria-label={refSummaryTitle}
                                >
                                    <ImageIcon className="size-3.5" />
                                </span>
                            </Tooltip>
                        )}
                        <button
                            type="button"
                            aria-label="关闭风格企划浮层"
                            onClick={() => setOpen(false)}
                            className="inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-lg opacity-55 transition-opacity hover:opacity-100"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-3.5" />
                        </button>
                    </div>
                </div>

                {/* 极简下划线分组导航 */}
                <div
                    className="flex shrink-0 items-center gap-4 overflow-x-auto border-b px-4"
                    style={{ borderColor: hairline }}
                    role="tablist"
                    aria-label="视觉风格分组"
                >
                    {STYLE_GROUPS.map((group) => {
                        const active = activeGroup === group;
                        return (
                            <button
                                key={group}
                                type="button"
                                role="tab"
                                aria-selected={active}
                                className="relative shrink-0 cursor-pointer py-2.5 text-[12px] leading-[18px] transition-colors"
                                style={{
                                    color: active ? theme.node.text : theme.node.muted,
                                    fontWeight: active ? 600 : 400,
                                }}
                                onClick={() => setActiveGroup(group)}
                            >
                                <span>{group}</span>
                                {active ? (
                                    <span
                                        aria-hidden="true"
                                        className="absolute inset-x-0 bottom-0 h-[1.5px] rounded-full"
                                        style={{ background: theme.node.text }}
                                    />
                                ) : null}
                            </button>
                        );
                    })}
                </div>

                {/* 2 列去边框纯净三联叠球色票行 */}
                <div className="min-h-0 flex-1 overflow-y-auto p-2.5" style={{ maxHeight: 288 }}>
                    <Spin spinning={loadingStyles} size="small">
                        <div
                            className="grid grid-cols-2 gap-1"
                            role="listbox"
                            aria-label="商业视觉风格色板"
                        >
                            {filteredStyles.map((preset) => {
                                const active = selectedStyle.key === preset.key;
                                const swatches = parseStylePaletteHexes(preset.palette);
                                return (
                                    <button
                                        key={preset.key}
                                        type="button"
                                        role="option"
                                        aria-selected={active}
                                        aria-label={preset.label}
                                        title={preset.summary}
                                        className="flex cursor-pointer items-center gap-3 rounded-[10px] px-2.5 py-2 text-left transition-colors"
                                        style={{
                                            background: active ? activeSoftBg : "transparent",
                                        }}
                                        onMouseEnter={(event) => {
                                            if (!active) event.currentTarget.style.background = hoverBg;
                                        }}
                                        onMouseLeave={(event) => {
                                            if (!active) event.currentTarget.style.background = "transparent";
                                        }}
                                        onClick={() => setSelectedStyleKey(preset.key)}
                                    >
                                        {/* 三色圆润叠球色票 */}
                                        <span className="relative flex h-6 w-10 shrink-0 items-center" aria-hidden="true">
                                            {swatches.map((hex, index) => (
                                                <span
                                                    key={`${preset.key}-swatch-${index}`}
                                                    data-swatch-hex={hex}
                                                    className="absolute size-5 rounded-full"
                                                    style={{
                                                        left: index * 10,
                                                        backgroundColor: hex,
                                                        boxShadow: `0 0 0 1.5px ${solidBg}, 0 0 0 2.2px ${swatchRing}`,
                                                    }}
                                                />
                                            ))}
                                        </span>
                                        <span className="min-w-0 flex-1 flex flex-col">
                                            <span
                                                className="truncate text-[12px] font-medium leading-[18px]"
                                                style={{ color: theme.node.text }}
                                            >
                                                {preset.label}
                                            </span>
                                            <span
                                                className="truncate text-[12px] leading-[18px]"
                                                style={{ color: theme.node.faint }}
                                            >
                                                {formatBriefMood(preset.summary)}
                                            </span>
                                        </span>
                                        <span
                                            className="grid w-4 shrink-0 place-items-center"
                                            style={{ color: theme.node.text }}
                                            aria-hidden="true"
                                        >
                                            {active ? <Check className="size-3.5" strokeWidth={2.4} /> : null}
                                        </span>
                                    </button>
                                );
                            })}
                        </div>
                    </Spin>
                </div>

                {/* 底部极简输入即发条 */}
                <div
                    className="flex shrink-0 items-center gap-2 border-t px-3 py-2.5"
                    style={{ borderColor: hairline }}
                >
                    <input
                        type="text"
                        value={extraNotes}
                        onChange={(event) => setExtraNotes(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                                event.preventDefault();
                                handleSendBrief();
                            }
                        }}
                        placeholder="补充商品名或要求，回车开始企划…"
                        aria-label="补充企划说明"
                        className="h-8 min-w-0 flex-1 border-0 bg-transparent px-2 text-[12px] leading-[18px] outline-none"
                        style={{ color: theme.node.text }}
                    />
                    <button
                        type="button"
                        disabled={disabled}
                        aria-label="发送企划"
                        title="开始企划"
                        onClick={handleSendBrief}
                        className="inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-[9px] border-0 transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-40"
                        style={{ background: accentBg, color: accentFg }}
                    >
                        <ArrowUp className="size-4" strokeWidth={2.1} aria-hidden="true" />
                    </button>
                </div>
            </div>,
            document.body,
        );
    })() : null;

    return (
        <>
            <span ref={buttonRef} className="relative inline-flex">
                <Tooltip title="电商视觉企划与风格色板" open={open ? false : undefined}>
                    <Button
                        type="text"
                        disabled={disabled}
                        className="!h-7 !min-w-7 !rounded-lg !px-1.5"
                        style={{
                            color: open ? theme.node.text : theme.node.muted,
                            background: open ? trackBg : undefined,
                        }}
                        aria-label="风格企划"
                        aria-expanded={open}
                        onClick={() => setOpen((current) => !current)}
                    >
                        <Palette className="size-3.5" />
                    </Button>
                </Tooltip>
            </span>
            {panel}
        </>
    );
}
