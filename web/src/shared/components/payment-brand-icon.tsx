import { useEffect, useState } from "react";

/** 微信品牌剪影图标（纯 SVG 内联实现）。 */
function WechatBrandSvg({ className }: { className?: string }) {
    return (
        <svg viewBox="0 0 24 24" fill="currentColor" className={className} aria-hidden="true">
            <path d="M9.5 4C5.36 4 2 6.69 2 10c0 1.89 1.09 3.57 2.8 4.67L4.1 17l2.58-1.29c.88.24 1.83.38 2.82.38.28 0 .56-.02.83-.04a5.36 5.36 0 0 1-.28-1.72c0-3.11 2.95-5.63 6.59-5.63.33 0 .65.02.97.06C16.95 5.99 13.56 4 9.5 4zm-2.45 4.8a1 1 0 1 1 0-2 1 1 0 0 1 0 2zm4.9 0a1 1 0 1 1 0-2 1 1 0 0 1 0 2zM16.5 9.7c-3.04 0-5.5 2.07-5.5 4.62s2.46 4.62 5.5 4.62c.72 0 1.42-.12 2.06-.33L20.5 19.6l-.52-1.76c1.24-.85 2.02-2.11 2.02-3.52 0-2.55-2.46-4.62-5.5-4.62zm-1.85 3.7a.85.85 0 1 1 0-1.7.85.85 0 0 1 0 1.7zm3.7 0a.85.85 0 1 1 0-1.7.85.85 0 0 1 0 1.7z" />
        </svg>
    );
}

/** 支付宝品牌剪影图标（纯 SVG 内联实现）。 */
function AlipayBrandSvg({ className }: { className?: string }) {
    return (
        <svg viewBox="0 0 24 24" fill="currentColor" className={className} aria-hidden="true">
            <path d="M12 2a10 10 0 1 0 10 10A10 10 0 0 0 12 2zm5.62 14.37c-.45.14-2.56-.83-4.38-1.73a9.18 9.18 0 0 1-4.82 2.45c-1.84.22-3.08-.8-2.97-2.29.11-1.36 1.44-2.44 3.41-2.58 1.56-.11 3.16.38 4.46.94a10.67 10.67 0 0 0 1.18-2.26H8.35v-.86h3.22V8.81H7.56v-.94h4.01V6.15h1.22v1.72h4.08v.94h-4.08v1.23h3.27a11.77 11.77 0 0 1-1.64 3.55c1.49.68 3.16 1.38 3.92 1.67a7.83 7.83 0 0 1-.72 1.11zM9.22 13.1c-1.3.09-2.27.7-2.34 1.56-.07.82.61 1.41 1.78 1.29 1.41-.14 2.75-.91 3.63-1.87-1.01-.47-2.06-.9-3.07-.98z" />
        </svg>
    );
}

/** 易支付品牌图标（纯 SVG 内联实现）。 */
function EpayBrandSvg({ className }: { className?: string }) {
    return (
        <svg viewBox="0 0 64 64" fill="currentColor" className={className} aria-hidden="true">
            <path d="M15 15h26v7.5H23.5v7H39v7.5H23.5v12H15V15zm29 0h7.5v34H44V15z" />
        </svg>
    );
}

/** 虎皮椒品牌图标（纯 SVG 内联实现）。 */
function XunHuPayBrandSvg({ className }: { className?: string }) {
    return (
        <svg viewBox="0 0 64 64" fill="none" className={className} aria-hidden="true">
            <path d="M16 42c7 9 25 9 32 0 2.2-9-4.5-18.5-16-25.5C20.5 23.5 13.8 33 16 42Z" fill="#F59E0B" />
            <path d="M32 10c2.2 4.2 3.2 8.2 2.2 12.2" stroke="#16A34A" strokeWidth="4.5" strokeLinecap="round" />
            <circle cx="32" cy="37" r="6.5" fill="currentColor" />
        </svg>
    );
}

/** 支付FM 品牌图标（纯 SVG 内联实现）。 */
function ZhiFuFmBrandSvg({ className }: { className?: string }) {
    return (
        <svg viewBox="0 0 64 64" fill="currentColor" className={className} aria-hidden="true">
            <path d="M11 19h19v6H17.5v6H28v6H17.5v10H11V19zm23 0h6.2l5.8 14.2L51.8 19H58v28h-6.2V31.5L46 45h-4l-5.8-13.5V47H34V19z" />
        </svg>
    );
}

/** 解析插件声明的安全图标地址（支持 https://、站内绝对路径或插件相对路径 assets/...，阻断危险协议与路径穿越）。 */
function resolveSafePluginIconUrl(icon?: string): string | null {
    const trimmed = (icon || "").trim();
    if (!trimmed || trimmed.startsWith("brand:") || trimmed.includes("..")) return null;
    if (/^https:\/\//i.test(trimmed)) {
        try {
            const parsed = new URL(trimmed);
            return parsed.protocol === "https:" ? parsed.toString() : null;
        } catch {
            return null;
        }
    }
    if (/^\/(?!\/)/.test(trimmed)) {
        return trimmed;
    }
    if (/^(?:\.\/)?assets\/[a-zA-Z0-9._/-]+\.(?:svg|png|jpe?g|webp)$/i.test(trimmed)) {
        return `/${trimmed.replace(/^\.\/+/, "")}`;
    }
    return null;
}

/**
 * 支付渠道品牌图标：优先识别微信/支付宝/易支付/虎皮椒/支付FM，并支持自定义插件安全图标路径及优雅回退。
 * bare=true 时不渲染背景容器，适用于深色紧凑按钮与收银台渠道切换。
 */
export function PaymentBrandIcon({
    pluginId,
    icon,
    compact = false,
    bare = false,
}: {
    pluginId?: string;
    icon?: string;
    compact?: boolean;
    bare?: boolean;
}) {
    const [imgFailed, setImgFailed] = useState(false);
    useEffect(() => {
        setImgFailed(false);
    }, [icon, pluginId]);

    const size = compact ? "size-6" : "size-10";
    const iconSize = bare ? "size-4" : compact ? "size-3.5" : "size-5";
    const key = `${icon || ""} ${pluginId || ""}`.toLowerCase();

    if (icon === "brand:wechat-pay" || key.includes("wechat") || key.includes("wxpay")) {
        return bare ? (
            <WechatBrandSvg className={`${iconSize} shrink-0 text-[#07c160]`} />
        ) : (
            <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-[#07c160]/10 text-[#07c160]`}>
                <WechatBrandSvg className={iconSize} />
            </span>
        );
    }
    if (icon === "brand:alipay" || key.includes("alipay")) {
        return bare ? (
            <AlipayBrandSvg className={`${iconSize} shrink-0 text-[#1677ff]`} />
        ) : (
            <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-[#1677ff]/10 text-[#1677ff]`}>
                <AlipayBrandSvg className={iconSize} />
            </span>
        );
    }
    if (icon === "brand:epay" || key.includes("epay")) {
        return bare ? (
            <EpayBrandSvg className={`${iconSize} shrink-0 text-[#1677ff]`} />
        ) : (
            <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-[#1677ff]/10 text-[#1677ff]`} aria-label="易支付">
                <EpayBrandSvg className={iconSize} />
            </span>
        );
    }
    if (icon === "brand:xunhupay" || key.includes("xunhupay") || key.includes("hupijiao")) {
        return bare ? (
            <XunHuPayBrandSvg className={`${iconSize} shrink-0 text-[#e23c2f]`} />
        ) : (
            <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-[#e23c2f]/10 text-[#e23c2f]`} aria-label="虎皮椒聚合支付">
                <XunHuPayBrandSvg className={iconSize} />
            </span>
        );
    }
    if (icon === "brand:zhifufm" || key.includes("zhifufm")) {
        return bare ? (
            <ZhiFuFmBrandSvg className={`${iconSize} shrink-0 text-[#818cf8]`} />
        ) : (
            <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-[#4f46e5]/10 text-[#4f46e5]`} aria-label="支付FM">
                <ZhiFuFmBrandSvg className={iconSize} />
            </span>
        );
    }

    const safeIconUrl = resolveSafePluginIconUrl(icon);
    if (safeIconUrl && !imgFailed) {
        return bare ? (
            <img
                src={safeIconUrl}
                alt=""
                className={`${iconSize} shrink-0 rounded object-contain`}
                onError={() => setImgFailed(true)}
            />
        ) : (
            <span className={`grid ${size} shrink-0 place-items-center overflow-hidden rounded-lg bg-muted`}>
                <img
                    src={safeIconUrl}
                    alt=""
                    className={`${iconSize} object-contain`}
                    onError={() => setImgFailed(true)}
                />
            </span>
        );
    }

    return bare ? (
        <span className="inline-flex size-4 shrink-0 items-center justify-center rounded bg-white/10 text-[9px] font-semibold text-zinc-300">
            ¥
        </span>
    ) : (
        <span className={`grid ${size} shrink-0 place-items-center rounded-lg bg-muted text-xs font-semibold`}>PAY</span>
    );
}
