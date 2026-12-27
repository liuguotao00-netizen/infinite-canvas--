import type { ComponentPropsWithoutRef, ReactNode } from "react";
import { Streamdown, type Components, type ExtraProps } from "streamdown";

import { ExternalLink } from "@/shared/components/ui/external-link";
import "./plugin-markdown.css";

type PluginMarkdownProps = {
    source: string;
    className?: string;
};

type MarkdownAnchorProps = (ComponentPropsWithoutRef<"a"> | Record<string, unknown>) & ExtraProps;
type MarkdownTableProps = (ComponentPropsWithoutRef<"table"> | Record<string, unknown>) & ExtraProps;

function MarkdownLink(props: MarkdownAnchorProps) {
    const href = typeof props.href === "string" ? props.href : undefined;
    const children = props.children as ReactNode;
    return <ExternalLink href={href}>{children}</ExternalLink>;
}

function MarkdownTable(props: MarkdownTableProps) {
    const children = props.children as ReactNode;
    return (
        <div className="plugin-markdown-table-wrap">
            <table>{children}</table>
        </div>
    );
}

const PLUGIN_MARKDOWN_COMPONENTS: Components = {
    a: MarkdownLink,
    table: MarkdownTable,
};

export function PluginMarkdown({ source, className = "" }: PluginMarkdownProps) {
    return (
        <div className={`plugin-markdown ${className}`.trim()}>
            <Streamdown mode="static" components={PLUGIN_MARKDOWN_COMPONENTS}>
                {source}
            </Streamdown>
        </div>
    );
}