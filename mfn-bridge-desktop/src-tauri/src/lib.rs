mod commands;
mod ipc_client;
mod sidecar;

use sidecar::{spawn_sidecar, BridgeState};
use tauri::menu::{Menu, MenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{Manager, WindowEvent};

/// 显示并聚焦主控制台窗口。
fn focus_main_window<R: tauri::Runtime>(app: &tauri::AppHandle<R>) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.show();
        let _ = w.unminimize();
        let _ = w.set_focus();
    }
}

/// 启动 Tauri 2 桌面控制壳：拉起 mfn-bridge Go Sidecar、装配系统托盘与 20 个本地 IPC 命令。
#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let state = BridgeState::default();
    spawn_sidecar(&state);
    let exit_state = state.clone();

    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_autostart::init(
            tauri_plugin_autostart::MacosLauncher::LaunchAgent,
            Some(vec![]),
        ))
        .manage(state)
        .setup(|app| {
            let show = MenuItem::with_id(app, "show", "打开没烦恼 Bridge", true, None::<&str>)?;
            let quit = MenuItem::with_id(app, "quit", "退出后台服务", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show, &quit])?;

            let mut tray_builder = TrayIconBuilder::new()
                .menu(&menu)
                .tooltip("没烦恼 Bridge")
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "show" => focus_main_window(app),
                    "quit" => app.exit(0),
                    _ => {}
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click {
                        button: MouseButton::Left,
                        button_state: MouseButtonState::Up,
                        ..
                    } = event
                    {
                        focus_main_window(tray.app_handle());
                    }
                });

            if let Some(icon) = app.default_window_icon().cloned() {
                tray_builder = tray_builder.icon(icon);
            }
            let _tray = tray_builder.build(app)?;
            Ok(())
        })
        .on_window_event(|window, event| {
            // 关闭主窗口时隐藏至系统托盘继续保持后台守护，不终止 Go Sidecar。
            if let WindowEvent::CloseRequested { api, .. } = event {
                let _ = window.hide();
                api.prevent_close();
            }
        })
        .invoke_handler(tauri::generate_handler![
            commands::bridge_status,
            commands::bridge_pair_start,
            commands::bridge_unpair,
            commands::bridge_get_mcp,
            commands::bridge_save_mcp,
            commands::bridge_attempts,
            commands::bridge_logs,
            commands::bridge_resolve_elevation,
            commands::bridge_cancel_local,
            commands::bridge_get_adapters,
            commands::bridge_save_adapters,
            commands::bridge_detect_adapters,
            commands::bridge_doctor,
            commands::bridge_cloud_overview,
            commands::bridge_agent_setup_status,
            commands::bridge_install_cli,
            commands::bridge_install_skill,
            commands::bridge_install_mcp,
            commands::bridge_test_cloud,
            commands::bridge_open_url,
        ])
        .build(tauri::generate_context!())
        .expect("error while building MfnCanvas Bridge desktop shell")
        .run(move |_app, event| {
            // 仅在整个应用真正退出时优雅终止并回收 Go Sidecar 子进程及其进程组。
            if matches!(event, tauri::RunEvent::Exit) {
                exit_state.shutdown_sidecar();
            }
        });
}
