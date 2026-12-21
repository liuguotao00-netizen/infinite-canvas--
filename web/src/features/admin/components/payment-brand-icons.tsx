import { AlipayCircleFilled, WechatFilled } from "@ant-design/icons";

/**
 * 支付渠道品牌图标，对齐影策 brand:alipay / brand:wechat-pay。
 */
export function PaymentBrandIcon({
    pluginId,
    icon,
    compact = false,
}: {
    pluginId?: string;
    icon?: string;
    compact?: boolean;
}) {
    const size = compact ? "size-6" : "size-10";
    const key = `${icon || ""} ${pluginId || ""}`.toLowerCase();

    if (icon === "brand:wechat-pay" || key.includes("wechat")) {
        return (
            <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-[#07c160]/10 text-[#07c160]`}>
                <WechatFilled className={compact ? "text-sm" : "text-xl"} aria-hidden />
            </span>
        );
    }
    if (icon === "brand:alipay" || key.includes("alipay")) {
        return (
            <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-[#1677ff]/10 text-[#1677ff]`}>
                <AlipayCircleFilled className={compact ? "text-sm" : "text-xl"} aria-hidden />
            </span>
        );
    }
    return <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-muted text-xs font-semibold`}>PAY</span>;
}
