import { Table } from "antd";

import type { ApiCallLog } from "@/services/api/admin";
import type { LogColumn } from "../log-columns";
import { PAGE_SIZES } from "../log-params";

export function ApiLogTable({
    logs,
    loading,
    total,
    page,
    pageSize,
    columns,
    selectedIds,
    onSelectedChange,
    onPageChange,
    onRowClick,
    emptyText,
}: {
    logs: ApiCallLog[];
    loading: boolean;
    total: number;
    page: number;
    pageSize: number;
    columns: LogColumn[];
    selectedIds: string[];
    onSelectedChange: (ids: string[]) => void;
    onPageChange: (page: number, pageSize: number) => void;
    onRowClick: (log: ApiCallLog) => void;
    emptyText: string;
}) {
    return (
        <Table<ApiCallLog>
            rowKey="id"
            size="small"
            loading={loading}
            columns={columns}
            dataSource={logs}
            scroll={{ x: 1600 }}
            rowSelection={{
                columnWidth: 36,
                selectedRowKeys: selectedIds,
                preserveSelectedRowKeys: false,
                onChange: (keys) => onSelectedChange(keys.map(String)),
            }}
            onRow={(log) => ({
                onClick: (event) => {
                    if ((event.target as HTMLElement).closest("button,a,input,.ant-checkbox-wrapper")) return;
                    onRowClick(log);
                },
                style: { cursor: "pointer" },
            })}
            pagination={{
                current: page,
                pageSize,
                total,
                showSizeChanger: true,
                pageSizeOptions: PAGE_SIZES,
                showTotal: (count) => `共 ${count} 条`,
                onChange: (nextPage, nextSize) => onPageChange(nextSize !== pageSize ? 1 : nextPage, nextSize),
            }}
            locale={{ emptyText }}
        />
    );
}
