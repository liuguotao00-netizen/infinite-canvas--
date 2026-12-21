import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

const fetchAdminUsers = vi.fn();

vi.mock("@/features/admin", () => ({
    fetchAdminUsers: (...args: unknown[]) => fetchAdminUsers(...args),
}));

import { useCreditOperationsUsers } from "./credit-operations/use-credit-operations-users";

function Harness({ active = true }: { active?: boolean }) {
    const { users } = useCreditOperationsUsers({ token: "user-1", active });
    return <div data-testid="count">{users.length}</div>;
}

beforeEach(() => {
    fetchAdminUsers.mockReset();
    vi.spyOn(App, "useApp").mockReturnValue({
        message: { success: vi.fn(), error: vi.fn() },
        modal: {},
        notification: {},
    } as never);
});

afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
});

test("管理端远程搜索 Query 透传 AbortSignal 并在防抖后请求", async () => {
    vi.useFakeTimers();
    fetchAdminUsers.mockResolvedValue({ items: [{ id: "u1", username: "alice" }] });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { unmount } = render(
        <QueryClientProvider client={client}>
            <App>
                <Harness />
            </App>
        </QueryClientProvider>,
    );

    await act(async () => {
        await vi.advanceTimersByTimeAsync(300);
    });

    expect(fetchAdminUsers).toHaveBeenCalledTimes(1);
    const [params, signal] = fetchAdminUsers.mock.calls[0] as [Record<string, unknown>, AbortSignal];
    expect(params).toMatchObject({ page: 1, pageSize: 20 });
    expect(signal).toBeInstanceOf(AbortSignal);

    unmount();
    client.clear();
});
