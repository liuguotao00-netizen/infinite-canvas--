use serde::{Deserialize, Serialize};
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

/// Go Sidecar (`mfn-bridge desktop-serve`) 在标准输出首行输出的 IPC 握手凭据。
#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct IpcHandshake {
    pub network: String,
    pub address: String,
    pub secret: String,
}

/// 进程级共享的 Sidecar 握手状态、子进程句柄、最近启动/崩溃错误与退出标志。
#[derive(Clone, Default)]
pub struct BridgeState {
    pub handshake: Arc<Mutex<Option<IpcHandshake>>>,
    pub sidecar: Arc<Mutex<Option<Child>>>,
    pub last_error: Arc<Mutex<Option<String>>>,
    pub shutting_down: Arc<AtomicBool>,
}

impl BridgeState {
    /// 获取当前已完成握手的 IPC 连接信息；若 Sidecar 启动或运行失败则透出真实 stderr 错误。
    pub fn current_handshake(&self) -> Result<IpcHandshake, String> {
        if let Ok(guard) = self.handshake.lock() {
            if let Some(hs) = guard.clone() {
                return Ok(hs);
            }
        } else {
            return Err("IPC 状态锁异常".to_string());
        }
        if let Ok(err_guard) = self.last_error.lock() {
            if let Some(msg) = err_guard.clone() {
                return Err(msg);
            }
        }
        Err("mfn-bridge 核心仍在启动，请稍候".to_string())
    }

    fn set_error(&self, msg: Option<String>) {
        if let Ok(mut guard) = self.last_error.lock() {
            *guard = msg;
        }
    }

    fn clear_handshake(&self) {
        if let Ok(mut guard) = self.handshake.lock() {
            *guard = None;
        }
    }

    /// 应用退出时优雅停止 Go Sidecar（先尝试发送 SIGTERM 触发 Go 侧 Gate.Shutdown，超时再强杀回收）。
    pub fn shutdown_sidecar(&self) {
        self.shutting_down.store(true, Ordering::SeqCst);
        self.clear_handshake();

        let child_opt = self.sidecar.lock().ok().and_then(|mut guard| guard.take());
        let Some(mut child) = child_opt else {
            return;
        };

        #[cfg(unix)]
        {
            let pid = child.id().to_string();
            let _ = Command::new("kill").args(["-TERM", &pid]).status();
            let deadline = Instant::now() + Duration::from_millis(1500);
            while Instant::now() < deadline {
                match child.try_wait() {
                    Ok(Some(_)) => return,
                    Ok(None) => std::thread::sleep(Duration::from_millis(50)),
                    Err(_) => break,
                }
            }
        }

        let _ = child.kill();
        let _ = child.wait();
    }
}

/// 按跨平台约定顺序探测随包附带的 `mfn-bridge` Sidecar 可执行文件。
pub fn find_sidecar_path() -> Result<PathBuf, String> {
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let exe_dir = exe.parent().ok_or("无法解析应用所在目录")?;

    let names: &[&str] = if cfg!(windows) {
        &[
            "mfn-bridge.exe",
            "mfn-bridge-x86_64-pc-windows-msvc.exe",
        ]
    } else {
        &[
            "mfn-bridge",
            "mfn-bridge-aarch64-apple-darwin",
            "mfn-bridge-x86_64-apple-darwin",
            "mfn-bridge-x86_64-unknown-linux-gnu",
        ]
    };

    let mut search_dirs = vec![exe_dir.to_path_buf(), exe_dir.join("binaries")];
    if let Ok(manifest_dir) = std::env::var("CARGO_MANIFEST_DIR") {
        search_dirs.push(PathBuf::from(manifest_dir).join("binaries"));
    }

    for dir in search_dirs {
        for name in names {
            let candidate = dir.join(name);
            if candidate.is_file() && candidate.metadata().map(|m| m.len() > 0).unwrap_or(false) {
                return Ok(candidate);
            }
        }
    }

    Err("未找到随包附带的 mfn-bridge sidecar 可执行文件".to_string())
}

/// 启动后台守护线程拉起并监控 `mfn-bridge desktop-serve`：
/// - 解析首行 `MFN_BRIDGE_IPC=` 握手并持续排空 stdout 防止 SIGPIPE；
/// - 捕获 stderr 尾部摘要透出给前端错误态；
/// - 非主动退出时按 1s -> 2s -> 5s 指数退避自动重拉。
pub fn spawn_sidecar(state: &BridgeState) {
    let supervisor_state = state.clone();
    std::thread::spawn(move || {
        const BACKOFF_SECS: [u64; 3] = [1, 2, 5];
        let mut attempt: usize = 0;

        while !supervisor_state.shutting_down.load(Ordering::SeqCst) {
            let started_at = Instant::now();
            match run_sidecar_once(&supervisor_state) {
                Ok(exit_summary) => {
                    if supervisor_state.shutting_down.load(Ordering::SeqCst) {
                        break;
                    }
                    if started_at.elapsed() >= Duration::from_secs(30) {
                        attempt = 0;
                    }
                    let wait_sec = BACKOFF_SECS[attempt.min(BACKOFF_SECS.len() - 1)];
                    attempt = attempt.saturating_add(1);
                    supervisor_state.clear_handshake();
                    supervisor_state.set_error(Some(format!(
                        "mfn-bridge 核心意外退出（{exit_summary}），将在 {wait_sec} 秒后自动重启"
                    )));
                    sleep_with_shutdown(&supervisor_state.shutting_down, Duration::from_secs(wait_sec));
                }
                Err(err_msg) => {
                    if supervisor_state.shutting_down.load(Ordering::SeqCst) {
                        break;
                    }
                    let wait_sec = BACKOFF_SECS[attempt.min(BACKOFF_SECS.len() - 1)];
                    attempt = attempt.saturating_add(1);
                    supervisor_state.clear_handshake();
                    supervisor_state.set_error(Some(format!(
                        "{err_msg}（将在 {wait_sec} 秒后重试）"
                    )));
                    sleep_with_shutdown(&supervisor_state.shutting_down, Duration::from_secs(wait_sec));
                }
            }
        }
    });
}

fn sleep_with_shutdown(shutting_down: &AtomicBool, total: Duration) {
    let deadline = Instant::now() + total;
    while Instant::now() < deadline {
        if shutting_down.load(Ordering::SeqCst) {
            return;
        }
        std::thread::sleep(Duration::from_millis(100));
    }
}

fn run_sidecar_once(state: &BridgeState) -> Result<String, String> {
    let bin = find_sidecar_path()?;
    let mut cmd = Command::new(&bin);
    cmd.arg("desktop-serve")
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());

    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }

    let mut child = cmd
        .spawn()
        .map_err(|e| format!("启动 mfn-bridge 核心失败: {e}"))?;
    let stdout = child
        .stdout
        .take()
        .ok_or_else(|| "无法读取 mfn-bridge 标准输出管道".to_string())?;
    let stderr = child
        .stderr
        .take()
        .ok_or_else(|| "无法读取 mfn-bridge 错误输出管道".to_string())?;

    if let Ok(mut guard) = state.sidecar.lock() {
        *guard = Some(child);
    }

    let stderr_tail: Arc<Mutex<Vec<String>>> = Arc::new(Mutex::new(Vec::new()));
    let stderr_tail_writer = stderr_tail.clone();
    let stderr_handle = std::thread::spawn(move || {
        let reader = BufReader::new(stderr);
        for line in reader.lines().map_while(Result::ok) {
            let trimmed = line.trim();
            if trimmed.is_empty() {
                continue;
            }
            if let Ok(mut lines) = stderr_tail_writer.lock() {
                lines.push(trimmed.to_string());
                if lines.len() > 6 {
                    let excess = lines.len() - 6;
                    lines.drain(0..excess);
                }
            }
        }
    });

    let hs_slot = state.handshake.clone();
    let err_slot = state.last_error.clone();
    let stdout_handle = std::thread::spawn(move || {
        let reader = BufReader::new(stdout);
        let mut ready = false;
        for line in reader.lines().map_while(Result::ok) {
            if !ready {
                if let Some(json_str) = line.strip_prefix("MFN_BRIDGE_IPC=") {
                    if let Ok(hs) = serde_json::from_str::<IpcHandshake>(json_str) {
                        if let Ok(mut guard) = hs_slot.lock() {
                            *guard = Some(hs);
                        }
                        if let Ok(mut eguard) = err_slot.lock() {
                            *eguard = None;
                        }
                        ready = true;
                    }
                }
            }
            // 握手完成后继续排空 stdout 直至 EOF，防止 Go Sidecar 日志输出触发 SIGPIPE。
        }
    });

    // 轮询等待子进程退出（不长期持锁，确保 shutdown_sidecar 可随时接管终止）。
    let status_desc = loop {
        if state.shutting_down.load(Ordering::SeqCst) {
            break "应用退出".to_string();
        }
        let waited = {
            let mut guard = state.sidecar.lock().map_err(|_| "Sidecar 状态锁异常".to_string())?;
            match guard.as_mut() {
                Some(child) => match child.try_wait() {
                    Ok(Some(st)) => {
                        *guard = None;
                        Some(format!("退出码 {}", st))
                    }
                    Ok(None) => None,
                    Err(e) => {
                        *guard = None;
                        Some(format!("等待进程异常: {e}"))
                    }
                },
                None => Some("进程已停止".to_string()),
            }
        };
        if let Some(desc) = waited {
            break desc;
        }
        std::thread::sleep(Duration::from_millis(150));
    };

    let _ = stdout_handle.join();
    let _ = stderr_handle.join();

    let tail_text = stderr_tail
        .lock()
        .ok()
        .map(|lines| lines.join(" | "))
        .unwrap_or_default();
    if tail_text.is_empty() {
        Ok(status_desc)
    } else {
        Ok(format!("{status_desc}；stderr: {tail_text}"))
    }
}
