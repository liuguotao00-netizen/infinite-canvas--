fn main() {
    // 在 macOS 外置非 APFS 分区上自动清理 capabilities 目录可能产生的 `._*` AppleDouble 文件。
    if let Ok(entries) = std::fs::read_dir("capabilities") {
        for entry in entries.flatten() {
            if entry.file_name().to_string_lossy().starts_with("._") {
                let _ = std::fs::remove_file(entry.path());
            }
        }
    }

    // 若尚未注入真实编译的 mfn-bridge Go Sidecar，为当前 TARGET 自动准备占位文件以保证 `cargo check` 跨平台通过。
    if let Ok(target) = std::env::var("TARGET") {
        let ext = if target.contains("windows") { ".exe" } else { "" };
        let bin_dir = std::path::Path::new("binaries");
        let _ = std::fs::create_dir_all(bin_dir);
        let bin_path = bin_dir.join(format!("mfn-bridge-{target}{ext}"));
        if !bin_path.exists() {
            let _ = std::fs::write(&bin_path, b"");
        }
    }

    tauri_build::build()
}
