"use client";

import { useServerInsertedHTML } from "next/navigation";
import { useRef } from "react";

const THEME_INIT_SCRIPT = `try{var s=JSON.parse(localStorage.getItem("mfncanvas:theme_store")||"{}");var t=s.state&&s.state.theme==="light"?"light":"dark";document.documentElement.classList.toggle("dark",t==="dark");document.documentElement.style.colorScheme=t}catch(e){}`;

/** 首屏前应用 localStorage 主题；经 useServerInsertedHTML 注入，避免 React 19 客户端 script 警告。 */
export function ThemeInitScript() {
    const inserted = useRef(false);
    useServerInsertedHTML(() => {
        if (inserted.current) return null;
        inserted.current = true;
        return <script id="theme-script" dangerouslySetInnerHTML={{ __html: THEME_INIT_SCRIPT }} />;
    });
    return null;
}