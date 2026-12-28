import type { MouseEvent } from "react";
import { cn } from "@/shared/lib/utils";
import { formatCurrencyFen } from "@/shared/lib/currency";
import type { TopupProduct } from "@/features/account/services/api/recharge";

const MICRO = 1_000_000;

/** 格式化发售起止时间为紧凑的 MM/DD HH:mm。 */
function formatSaleWindowTime(raw?: string): string {
    if (!raw) return "";
    const date = new Date(raw);
    if (Number.isNaN(date.getTime())) return raw;
    const month = String(date.getMonth() + 1).padStart(2, "0");
    const day = String(date.getDate()).padStart(2, "0");
    const hours = String(date.getHours()).padStart(2, "0");
    const minutes = String(date.getMinutes()).padStart(2, "0");
    return `${month}/${day} ${hours}:${minutes}`;
}

/** 拆分货币符号与数字，供大号价格上标排版；整数金额自动省略 .00。 */
export function splitDisplayPrice(
    amountFen: number,
    currency = "CNY",
    trimZeroDecimals = true,
): { symbol: string; number: string } {
    const formatted = formatCurrencyFen(amountFen, currency);
    const match = /^([^0-9-]+)?(-?[0-9.,]+)$/.exec(formatted.trim());
    if (!match) return { symbol: "", number: formatted };
    const symbol = (match[1] || "").trim();
    const rawNum = match[2] || "";
    const number = trimZeroDecimals && rawNum.endsWith(".00") ? rawNum.slice(0, -3) : rawNum;
    return { symbol, number };
}

/** 根据算力包的售价与微算力额度推算简洁单价参考。 */
export function formatCreditUnitPrice(amountFen: number, currency: string, creditsMicrocredits: number): string {
    const credits = creditsMicrocredits / MICRO;
    if (!Number.isFinite(credits) || credits <= 0 || amountFen <= 0) return "";
    if (credits >= 100) {
        const perHundredFen = Math.round((amountFen / credits) * 100);
        return `约 ${formatCurrencyFen(perHundredFen, currency)} / 百算力`;
    }
    const perCreditFen = Math.round(amountFen / credits);
    return `约 ${formatCurrencyFen(perCreditFen, currency)} / 算力`;
}

/** 供双栏收银弹窗左侧展示的简洁发售规则摘要。 */
export function formatProductRuleSummary(product: TopupProduct): string {
    const strategy = product.saleStrategy || "unlimited";
    if (product.saleStatus === "sold_out") return "已售罄";
    if (product.saleStatus === "ended") return "发售已结束";
    if (product.saleStatus === "disabled") return "已停售";
    if (product.saleStatus === "upcoming") {
        const start = formatSaleWindowTime(product.saleStartAt);
        return start ? `${start} 开售` : "尚未开售";
    }
    if (strategy === "periodic") {
        return `每 ${product.periodDays || 0} 天限购 ${product.periodPurchaseLimit || 1} 次`;
    }
    if (strategy === "inventory") {
        return `剩余 ${product.stockRemaining ?? 0} / ${product.stockTotal ?? 0} 份`;
    }
    if (strategy === "timed") {
        const end = formatSaleWindowTime(product.saleEndAt);
        return end ? `限时截止 ${end}` : "限时发售";
    }
    return product.kind === "storage" ? "购买后立即扩容" : "购买后即时到账";
}

export type RechargeCardItem = {
    id: string;
    product: TopupProduct;
    name: string;
    amountFen: number;
    currency: string;
    subline?: string;
    primaryValue: string;
    primaryUnit: string;
    description?: string;
    featured?: boolean;
    disabled: boolean;
    buying: boolean;
    onBuy: () => void;
};

/** 卡片右上角仅在不可购状态展示极轻纯文字，彻底摒弃彩色边框药丸。 */
function renderTopRightStatus(product: TopupProduct) {
    if (product.saleStatus === "sold_out") return <span className="text-[11px] text-zinc-400 dark:text-zinc-500">已售罄</span>;
    if (product.saleStatus === "ended") return <span className="text-[11px] text-zinc-400 dark:text-zinc-500">已结束</span>;
    if (product.saleStatus === "upcoming") return <span className="text-[11px] text-zinc-500 dark:text-zinc-400">待发售</span>;
    if (product.saleStatus === "disabled") return <span className="text-[11px] text-zinc-400 dark:text-zinc-500">已停售</span>;
    return null;
}

/** 按钮上方固定高度的精密策略规格行：信息零重复，全排底部严格齐平。 */
function renderStrategyMeta(product: TopupProduct) {
    const strategy = product.saleStrategy || "unlimited";

    if (strategy === "inventory") {
        const total = product.stockTotal ?? 0;
        const remaining = product.stockRemaining ?? 0;
        const pct = total > 0 ? Math.max(0, Math.min(100, (remaining / total) * 100)) : 0;
        const low = remaining > 0 && pct <= 25;
        return (
            <div className="relative z-10 mt-5 flex h-7 flex-col justify-end gap-1.5">
                <div className="flex items-center justify-between text-[11px] tabular-nums">
                    <span className="text-zinc-400 dark:text-zinc-500">剩余库存</span>
                    <span
                        className={
                            remaining === 0
                                ? "text-zinc-400 dark:text-zinc-500"
                                : low
                                  ? "text-amber-600 dark:text-amber-300/90"
                                  : "text-zinc-700 dark:text-zinc-300"
                        }
                    >
                        {remaining} / {total}
                    </span>
                </div>
                <div className="h-[2px] w-full overflow-hidden rounded-full bg-zinc-200 dark:bg-white/[0.08]">
                    <div
                        className={cn(
                            "h-full rounded-full",
                            low ? "bg-amber-500 dark:bg-amber-300/90" : "bg-zinc-900 dark:bg-white/75",
                        )}
                        style={{ width: `${pct}%` }}
                    />
                </div>
            </div>
        );
    }

    if (strategy === "periodic") {
        return (
            <div className="relative z-10 mt-5 flex h-7 items-end justify-between text-[11px]">
                <span className="text-zinc-400 dark:text-zinc-500">周期限购</span>
                <span className="tabular-nums text-zinc-700 dark:text-zinc-300">
                    每 {product.periodDays || 0} 天限 {product.periodPurchaseLimit || 1} 次
                </span>
            </div>
        );
    }

    if (strategy === "timed") {
        const end = formatSaleWindowTime(product.saleEndAt);
        const value =
            product.saleStatus === "ended"
                ? "已结束"
                : product.saleStatus === "upcoming"
                  ? end
                      ? `至 ${end}`
                      : "即将开售"
                  : end
                    ? `截止 ${end}`
                    : "限时在售";
        return (
            <div className="relative z-10 mt-5 flex h-7 items-end justify-between text-[11px]">
                <span className="text-zinc-400 dark:text-zinc-500">限时发售</span>
                <span
                    className={cn(
                        "tabular-nums",
                        product.saleStatus === "upcoming"
                            ? "text-zinc-500 dark:text-zinc-400"
                            : "text-zinc-700 dark:text-zinc-300",
                    )}
                >
                    {value}
                </span>
            </div>
        );
    }

    return (
        <div className="relative z-10 mt-5 flex h-7 items-end justify-between text-[11px]">
            <span className="text-zinc-400 dark:text-zinc-500">到账方式</span>
            <span className="text-zinc-500 dark:text-zinc-400">{product.kind === "storage" ? "立即扩容" : "即时到账"}</span>
        </div>
    );
}

function buyActionLabel(item: RechargeCardItem): string {
    if (item.buying) return "创建订单中…";
    const status = item.product.saleStatus;
    if (status === "upcoming") {
        const start = formatSaleWindowTime(item.product.saleStartAt);
        return start ? `${start} 开售` : "尚未开售";
    }
    if (status === "sold_out") return "已售罄";
    if (status === "ended") return "已结束";
    if (status === "disabled" || item.product.canPurchase === false) return "不可购买";
    return "立即购买";
}

/** 双主题精密微点阵聚光灯套餐矩阵。 */
export function PackageGrid({
    compact,
    empty,
    emptyText = "暂无可用套餐",
    items,
}: {
    compact?: boolean;
    empty: boolean;
    emptyText?: string;
    items: RechargeCardItem[];
}) {
    const handleGridMouseMove = (event: MouseEvent<HTMLDivElement>) => {
        const cards = event.currentTarget.querySelectorAll<HTMLElement>("[data-spotlight-card]");
        for (const card of cards) {
            const rect = card.getBoundingClientRect();
            card.style.setProperty("--mx", `${event.clientX - rect.left}px`);
            card.style.setProperty("--my", `${event.clientY - rect.top}px`);
        }
    };

    if (empty) {
        return (
            <div className="rounded-2xl border border-dashed border-zinc-200 px-6 py-16 text-center text-sm text-zinc-400 dark:border-white/10 dark:text-zinc-500">
                {emptyText}
            </div>
        );
    }

    const colClass = compact
        ? "sm:grid-cols-2 lg:grid-cols-3"
        : "sm:grid-cols-2 lg:grid-cols-4";

    return (
        <div
            onMouseMove={handleGridMouseMove}
            className={cn("recharge-spotlight-grid grid grid-cols-1 gap-5", colClass)}
        >
            {items.map((item, idx) => {
                const price = splitDisplayPrice(item.amountFen, item.currency, true);
                const unavailable = item.product.canPurchase === false;
                const featured = Boolean(item.featured && !unavailable);
                return (
                    <article
                        key={item.id}
                        data-spotlight-card
                        style={{ animationDelay: `${idx * 55}ms` }}
                        className={cn(
                            "recharge-spotlight-card recharge-card-stagger flex h-[348px] flex-col rounded-2xl p-6",
                            unavailable ? "is-disabled" : featured && "is-featured",
                        )}
                    >
                        {featured ? <div className="recharge-top-sheen" /> : null}

                        <div className="relative z-10 flex items-center justify-between gap-2 text-xs">
                            <h2
                                className={cn(
                                    "m-0 truncate text-xs font-medium",
                                    featured
                                        ? "text-zinc-950 dark:text-white"
                                        : "text-zinc-500 dark:text-zinc-400",
                                )}
                            >
                                {item.name}
                            </h2>
                            {renderTopRightStatus(item.product)}
                        </div>

                        <div className="relative z-10 mt-5 flex items-baseline gap-1">
                            {price.symbol ? (
                                <span className="text-sm text-zinc-400 dark:text-zinc-500">{price.symbol}</span>
                            ) : null}
                            <span className="font-mono text-4xl font-semibold tracking-tight tabular-nums text-zinc-950 dark:text-white">
                                {price.number}
                            </span>
                        </div>
                        <div className="relative z-10 mt-1 min-h-[16px] truncate text-xs tabular-nums text-zinc-400 dark:text-zinc-500">
                            {item.subline || "\u00A0"}
                        </div>

                        <div className="relative z-10 my-4 border-t border-zinc-200/80 dark:border-white/[0.08]" />

                        <div className="relative z-10 flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
                            <span className="text-xl font-semibold tracking-tight tabular-nums text-zinc-900 dark:text-zinc-100">
                                {item.primaryValue}
                            </span>
                            <span className="text-xs text-zinc-500 dark:text-zinc-400">{item.primaryUnit}</span>
                        </div>

                        <div className="relative z-10 mt-2 min-h-0 flex-1 overflow-hidden">
                            {item.description ? (
                                <p
                                    title={item.description}
                                    className="m-0 line-clamp-3 whitespace-pre-wrap text-xs leading-5 text-zinc-500 dark:text-zinc-400"
                                >
                                    {item.description}
                                </p>
                            ) : null}
                        </div>

                        {renderStrategyMeta(item.product)}

                        <button
                            type="button"
                            disabled={item.disabled || item.buying}
                            onClick={item.onBuy}
                            className={cn(
                                "recharge-btn-tactile relative z-10 mt-4 flex h-10 w-full items-center justify-center rounded-xl text-xs font-semibold",
                                item.disabled || item.buying
                                    ? "cursor-not-allowed border border-zinc-200/80 !bg-zinc-100 !text-zinc-400 dark:border-white/[0.06] dark:!bg-white/[0.03] dark:!text-zinc-500"
                                    : featured
                                      ? "cursor-pointer border-0 !bg-zinc-950 !text-white hover:!bg-zinc-800 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                                      : "cursor-pointer border border-zinc-200 !bg-white !text-zinc-900 hover:border-zinc-950 hover:!bg-zinc-950 hover:!text-white dark:border-white/15 dark:!bg-white/[0.05] dark:!text-white dark:hover:!bg-white dark:hover:!text-zinc-950",
                            )}
                        >
                            {buyActionLabel(item)}
                        </button>
                    </article>
                );
            })}
        </div>
    );
}
