import { Link as RouterLink, type LinkProps as RouterLinkProps } from "react-router";
import type { CSSProperties, MouseEventHandler, ReactNode, Ref } from "react";

type CompatLinkProps = Omit<RouterLinkProps, "to"> & {
    href: string;
    children?: ReactNode;
    className?: string;
    style?: CSSProperties;
    onClick?: MouseEventHandler<HTMLAnchorElement>;
    target?: string;
    rel?: string;
    ref?: Ref<HTMLAnchorElement>;
};

/** Next.js `next/link` shape (`href`) backed by React Router. */
export default function Link({ href, ...props }: CompatLinkProps) {
    return <RouterLink to={href} {...props} />;
}
