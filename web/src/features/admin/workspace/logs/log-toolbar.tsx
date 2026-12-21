import { Input } from "antd";
import { SearchOutlined } from "@ant-design/icons";
import type { ReactNode } from "react";

type LogToolbarProps = {
    keyword: string;
    onKeywordChange: (value: string) => void;
    onSearch: () => void;
    placeholder?: string;
    children: ReactNode;
};

export function LogToolbar({ keyword, onKeywordChange, onSearch, placeholder, children }: LogToolbarProps) {
    return (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-3 py-1">
            <div className="flex flex-1 flex-wrap items-center gap-3">{children}</div>
            <Input.Search
                className="min-w-[240px] flex-none lg:!w-[300px]"
                value={keyword}
                allowClear
                enterButton={<SearchOutlined />}
                placeholder={placeholder || "搜索用户、模型、渠道、路径或请求号，回车查询"}
                onChange={(event) => onKeywordChange(event.target.value)}
                onSearch={onSearch}
            />
        </div>
    );
}
