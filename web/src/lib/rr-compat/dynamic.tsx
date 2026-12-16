import { ComponentType, LazyExoticComponent, Suspense, lazy, type ReactNode } from "react";

type DynamicOptions = {
    ssr?: boolean;
    loading?: ComponentType;
};

type LoaderResult = ComponentType<any> | { default: ComponentType<any> };

/**
 * Next.js `next/dynamic` stand-in: `loader` may resolve to a component or `{ default }`.
 */
export default function dynamic(loader: () => Promise<LoaderResult>, options?: DynamicOptions) {
    const LazyComponent: LazyExoticComponent<ComponentType<any>> = lazy(async () => {
        const mod = await loader();
        if (mod && typeof mod === "object" && "default" in mod && mod.default) {
            return mod as { default: ComponentType<any> };
        }
        return { default: mod as ComponentType<any> };
    });

    const Fallback = options?.loading;

    function DynamicComponent(props: Record<string, unknown>) {
        const fallback: ReactNode = Fallback ? <Fallback /> : null;
        return (
            <Suspense fallback={fallback}>
                <LazyComponent {...props} />
            </Suspense>
        );
    }

    DynamicComponent.displayName = "DynamicComponent";
    return DynamicComponent;
}
