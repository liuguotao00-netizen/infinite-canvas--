import { Checkbox } from "antd";

import { ExternalLink } from "@/shared/components/ui/external-link";
import { sanitizeExternalHref } from "@/shared/lib/safe-url";
import { cn } from "@/shared/lib/utils";

type AuthLegalLinks = {
    termsUrl?: string;
    privacyUrl?: string;
};

export function LegalAgreementLabel({ legal }: { legal?: AuthLegalLinks }) {
    const termsHref = sanitizeExternalHref(legal?.termsUrl);
    const privacyHref = sanitizeExternalHref(legal?.privacyUrl);
    return (
        <span className="text-sm leading-relaxed text-zinc-600 dark:text-zinc-400">
            我已阅读并同意
            {termsHref ? (
                <ExternalLink href={termsHref} className="mx-1 text-zinc-800 underline-offset-2 hover:underline dark:text-zinc-200" onClick={(event) => event.stopPropagation()}>
                    用户协议
                </ExternalLink>
            ) : (
                <span className="mx-1">用户协议</span>
            )}
            与
            {privacyHref ? (
                <ExternalLink href={privacyHref} className="mx-1 text-zinc-800 underline-offset-2 hover:underline dark:text-zinc-200" onClick={(event) => event.stopPropagation()}>
                    隐私政策
                </ExternalLink>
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