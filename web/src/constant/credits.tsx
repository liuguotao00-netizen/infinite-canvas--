"use client";

import type { ComponentProps } from "react";
import { useId } from "react";

import { normalizeVideoResolutionValue } from "@/components/video-settings-panel";
import { cn } from "@/lib/utils";

/** 算力图标渐变 */
export const CREDIT_GRADIENT = "linear-gradient(121deg,#00f3ff,#00a4ff 21%,#006eff)";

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

export type ModelCreditCost = {
    model: string;
    resolution?: string;
    credits: number;
};

export function modelCreditCost(modelCosts: ModelCreditCost[] | undefined, model: string, resolution = "") {
    const items = modelCosts?.filter((item) => item.model === model) || [];
    const value = normalizeVideoResolutionValue(resolution).toLowerCase();
    const credits = items.find((item) => item.resolution && normalizeVideoResolutionValue(item.resolution).toLowerCase() === value)?.credits;
    if (credits !== undefined) return credits;
    return items.find((item) => !item.resolution)?.credits || 0;
}

export function requestCreditCost(options: {
    channelMode: string;
    modelCosts?: ModelCreditCost[];
    model: string;
    resolution?: string;
    count?: string | number;
    seconds?: string | number;
}) {
    // channelMode 应由调用方按选中渠道 resolve 后传入；非云端不计费
    if (options.channelMode !== "remote") return 0;
    const seconds = Number(options.seconds);
    const count =
        options.seconds !== undefined && seconds === -1 ? 15 : Math.max(1, Math.floor(Math.abs(Number(options.seconds ?? options.count)) || 1));
    return Math.round(modelCreditCost(options.modelCosts, options.model, options.resolution) * count * 100) / 100;
}
