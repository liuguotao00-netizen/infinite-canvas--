use crate::ipc_client::ipc_call;
use crate::sidecar::BridgeState;
use serde_json::{json, Value};
use tauri::State;

#[tauri::command]
pub async fn bridge_status(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/status", None).await
}

#[tauri::command]
pub async fn bridge_pair_start(
    state: State<'_, BridgeState>,
    server_origin: String,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(
        &hs,
        "POST",
        "/pair/start",
        Some(json!({ "serverOrigin": server_origin })),
    )
    .await
}

#[tauri::command]
pub async fn bridge_unpair(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "POST", "/unpair", None).await
}

#[tauri::command]
pub async fn bridge_get_mcp(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/mcp", None).await
}

#[tauri::command]
pub async fn bridge_save_mcp(
    state: State<'_, BridgeState>,
    config: Value,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "PUT", "/mcp", Some(config)).await
}

#[tauri::command]
pub async fn bridge_attempts(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/attempts", None).await
}

#[tauri::command]
pub async fn bridge_logs(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/logs", None).await
}

#[tauri::command]
pub async fn bridge_resolve_elevation(
    state: State<'_, BridgeState>,
    attempt_id: String,
    decision: String,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(
        &hs,
        "POST",
        "/elevations/resolve",
        Some(json!({ "attemptId": attempt_id, "decision": decision })),
    )
    .await
}

#[tauri::command]
pub async fn bridge_cancel_local(
    state: State<'_, BridgeState>,
    attempt_id: String,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(
        &hs,
        "POST",
        "/jobs/cancel",
        Some(json!({ "attemptId": attempt_id })),
    )
    .await
}

#[tauri::command]
pub async fn bridge_get_adapters(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/adapters", None).await
}

#[tauri::command]
pub async fn bridge_save_adapters(
    state: State<'_, BridgeState>,
    config: Value,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "PUT", "/adapters", Some(config)).await
}

#[tauri::command]
pub async fn bridge_detect_adapters(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/adapters/detect", None).await
}

#[tauri::command]
pub async fn bridge_doctor(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/doctor", None).await
}

#[tauri::command]
pub async fn bridge_cloud_overview(
    state: State<'_, BridgeState>,
    force: Option<bool>,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    let path = if force.unwrap_or(false) {
        "/cloud/overview?force=1"
    } else {
        "/cloud/overview"
    };
    ipc_call(&hs, "GET", path, None).await
}

#[tauri::command]
pub async fn bridge_agent_setup_status(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "GET", "/agent-setup/status", None).await
}

#[tauri::command]
pub async fn bridge_install_cli(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "POST", "/agent-setup/install-cli", Some(json!({}))).await
}

#[tauri::command]
pub async fn bridge_install_skill(
    state: State<'_, BridgeState>,
    target: String,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(
        &hs,
        "POST",
        "/agent-setup/install-skill",
        Some(json!({ "target": target })),
    )
    .await
}

#[tauri::command]
pub async fn bridge_install_mcp(
    state: State<'_, BridgeState>,
    target: String,
) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(
        &hs,
        "POST",
        "/agent-setup/install-mcp",
        Some(json!({ "target": target })),
    )
    .await
}

#[tauri::command]
pub async fn bridge_test_cloud(state: State<'_, BridgeState>) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "POST", "/agent-setup/test-cloud", Some(json!({}))).await
}

#[tauri::command]
pub async fn bridge_open_url(state: State<'_, BridgeState>, url: String) -> Result<Value, String> {
    let hs = state.current_handshake()?;
    ipc_call(&hs, "POST", "/open-url", Some(json!({ "url": url }))).await
}
