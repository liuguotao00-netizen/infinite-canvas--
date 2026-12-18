import { Table } from "antd";
import type { ColumnsType } from "antd/es/table";

import type { AdminSmsLog } from "@/services/api/admin";
import { PAGE_SIZES } from "../log-params";

export function SmsLogTable({
    logs,
    loading,
    total,
    page,
    pageSize,
    columns,
    onPageChange,
    emptyText,
}: {
    logs: AdminSmsLog[];
    loading: boolean;
    total: number;
    page: number;
    pageSize: number;
    columns: ColumnsType<AdminSmsLog>;
    onPageChange: (page: number, pageSize: number) => void;
    emptyText: string;
}) {
    return (
        <Table<AdminSmsLog>
            rowKey="id"
            size="small"
            loading={loading}
            columns={columns}
            dataSource={logs}
            scroll={{ x: 960 }}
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
