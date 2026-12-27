import type { LucideIcon } from "lucide-react";
import { Clock, Hash, Proportions, ScanLine } from "lucide-react";

function CompactParamIcon({ icon: Icon }: { icon: LucideIcon }) {
    return <Icon className="size-4 shrink-0 opacity-85" strokeWidth={2} aria-hidden="true" />;
}

export function ResolutionParamIcon() {
    return <CompactParamIcon icon={ScanLine} />;
}

export function AspectParamIcon() {
    return <CompactParamIcon icon={Proportions} />;
}

export function DurationParamIcon() {
    return <CompactParamIcon icon={Clock} />;
}

export function CountParamIcon() {
    return <CompactParamIcon icon={Hash} />;
}