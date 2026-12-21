/** 路由懒加载期间的最小加载骨架，避免空白闪烁。 */
export function RouteFallback() {
    return (
        <div role="status" aria-live="polite" aria-busy="true" className="flex min-h-[40vh] items-center justify-center">
            <span className="size-5 animate-spin rounded-full border-2 border-current border-t-transparent text-zinc-400" />
            <span className="sr-only">页面加载中</span>
        </div>
    );
}
