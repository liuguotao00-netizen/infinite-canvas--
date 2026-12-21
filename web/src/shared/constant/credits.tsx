"use client";

import type { ComponentProps } from "react";
import { useId } from "react";

import { cn } from "@/shared/lib/utils";

/** 算力金额内部统一以 1e6 微单位表示，展示/输入时按该比例换算。 */
export const ADMIN_CREDIT_SCALE = 1_000_000;

/** 与后端 MaxTopupCreditsMicrocredits 对齐：单笔/单码额度上限（微积分）。 */
export const MAX_TOPUP_CREDITS_MICROCREDITS = 1_000_000_000 * ADMIN_CREDIT_SCALE;

/** 算力图标渐变 */


/** lucide Zap 路径 */
const ZAP_PATH =
    "M15.914 4a1.5 1.5 0 00-2.474-1.561l-9 9A1.5 1.5 0 005.5 14h4.002a.5.5 0 01.471.666L8.086 20a1.5 1.5 0 002.475 1.56l9-9A1.5 1.5 0 0018.5 10h-3.997a.5.5 0 01-.472-.667z";

export function CreditSymbol({ className, ...props }: ComponentProps<"span">) {
    const gradId = `credit-grad-${useId().replace(/:/g, "")}`;
    return (
        <span {...props} className={cn("inline-flex items-center justify-center", className)} aria-hidden>
            <svg className="size-[1em] overflow-visible" viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
                <defs>
                    <linearGradient id={gradId} x1="0" y1="0" x2="24" y2="24" gradientUnits="userSpaceOnUse">
                        <stop offset="0%" stopColor="#00f3ff" />
                        <stop offset="21%" stopColor="#00a4ff" />
                        <stop offset="100%" stopColor="#006eff" />
                    </linearGradient>
                </defs>
                <path d={ZAP_PATH} fill={`url(#${gradId})`} />
            </svg>
        </span>
    );
}
