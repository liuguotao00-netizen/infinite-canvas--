"use client";

import { Checkbox } from "antd";
import Link from "@/lib/rr-compat/link";

import { cn } from "@/lib/utils";

export type AuthLegalLinks = {
    termsUrl?: string;
    privacyUrl?: string;
};

export function LegalAgreementLabel({ legal }: { legal?: AuthLegalLinks }) {
    return (
        <span className="text-sm leading-relaxed text-stone-600 dark:text-stone-400">
            我已阅读并同意
            {legal?.termsUrl ? (
                <Link href={legal.termsUrl} target="_blank" className="mx-1 text-stone-800 underline-offset-2 hover:underline dark:text-stone-200" onClick={(event) => event.stopPropagation()}>
                    用户协议
                </Link>
            ) : (
                <span className="mx-1">用户协议</span>
            )}
            与
            {legal?.privacyUrl ? (
                <Link href={legal.privacyUrl} target="_blank" className="mx-1 text-stone-800 underline-offset-2 hover:underline dark:text-stone-200" onClick={(event) => event.stopPropagation()}>
                    隐私政策
                </Link>
            ) : (
                <span className="mx-1">隐私政策</span>
            )}
        </span>
    );
}

export function LegalAgreementCheckbox({
    legal,
    checked,
    onChange,
    className,
}: {
    legal?: AuthLegalLinks;
    checked: boolean;
    onChange: (next: boolean) => void;
    className?: string;
}) {
    return (
        <div className={cn(className)}>
            <Checkbox checked={checked} onChange={(event) => onChange(event.target.checked)}>
                <LegalAgreementLabel legal={legal} />
            </Checkbox>
        </div>
    );
}