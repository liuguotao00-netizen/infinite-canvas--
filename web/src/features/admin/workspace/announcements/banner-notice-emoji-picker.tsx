"use client";

import { Button, Input, Popover } from "antd";
import { Search, SmilePlus } from "lucide-react";
import { useMemo, useState } from "react";

import { BANNER_NOTICE_EMOJI_GROUPS, searchBannerNoticeEmojis } from "@/shared/lib/announcements/banner-notice";

function BannerNoticeEmojiPanel({ onPick }: { onPick: (emoji: string) => void }) {
    const [keyword, setKeyword] = useState("");
    const matched = useMemo(() => new Set(searchBannerNoticeEmojis(keyword).map((item) => item.char)), [keyword]);
    const groups = useMemo(
        () =>
            BANNER_NOTICE_EMOJI_GROUPS.map((group) => ({
                ...group,
                emoji: group.emoji.filter((item) => matched.has(item.char)),
            })).filter((group) => group.emoji.length > 0),
        [matched],
    );

    return (
        <div className="admin-banner-icon-picker">
            <div className="admin-banner-icon-picker-search">
                <Input
                    size="small"
                    allowClear
                    aria-label="搜索图标素材"
                    placeholder="搜索素材（如 礼物、火箭）"
                    prefix={<Search className="size-3.5 opacity-40" aria-hidden="true" />}
                    value={keyword}
                    onChange={(event) => setKeyword(event.target.value)}
                />
            </div>
            <div className="admin-banner-icon-picker-body">
                {groups.length ? (
                    groups.map((group) => (
                        <div key={group.key}>
                            <span className="admin-banner-icon-picker-group-label">{group.label}</span>
                            <div className="admin-banner-icon-picker-grid" role="listbox" aria-label={`${group.label}素材`}>
                                {group.emoji.map((item) => (
                                    <button
                                        key={item.char}
                                        type="button"
                                        role="option"
                                        aria-selected="false"
                                        aria-label={item.label}
                                        title={item.label}
                                        className="admin-banner-icon-picker-option admin-banner-icon-picker-option-emoji"
                                        onClick={() => onPick(item.char)}
                                    >
                                        {item.char}
                                    </button>
                                ))}
                            </div>
                        </div>
                    ))
                ) : (
                    <p className="admin-banner-icon-picker-empty">没有匹配「{keyword.trim()}」的素材</p>
                )}
            </div>
        </div>
    );
}

export function BannerNoticeEmojiPopover({ onPick }: { onPick: (emoji: string) => void }) {
    return (
        <Popover trigger="click" placement="bottomLeft" arrow={false} content={<BannerNoticeEmojiPanel onPick={onPick} />} styles={{ container: { padding: 0 } }}>
            <Button size="small" type="text" title="在光标处插入 emoji 图标素材" icon={<SmilePlus className="size-3.5" />} aria-label="插入图标素材">
                图标
            </Button>
        </Popover>
    );
}
