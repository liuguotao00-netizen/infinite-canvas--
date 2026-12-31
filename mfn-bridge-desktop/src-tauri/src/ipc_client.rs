use crate::sidecar::IpcHandshake;
use serde_json::Value;

#[cfg(unix)]
use tokio::io::{AsyncReadExt, AsyncWriteExt};

/// 解析 Sidecar IPC 返回的 HTTP 状态码与 JSON 正文；当状态码 >= 400 时提取业务错误消息。
fn parse_ipc_response(status_code: u16, body_text: &str) -> Result<Value, String> {
    let parsed = serde_json::from_str::<Value>(body_text)
        .map_err(|e| format!("解析本地 Bridge IPC 响应失败 ({e}): {body_text}"))?;

    if status_code >= 400 {
        if let Some(err_msg) = parsed.get("error").and_then(Value::as_str) {
            if !err_msg.trim().is_empty() {
                return Err(err_msg.to_string());
            }
        }
        return Err(format!("本地 Bridge 请求失败 (HTTP {status_code}): {body_text}"));
    }
    Ok(parsed)
}

/// 向本地 `mfn-bridge` Sidecar 发起鉴权 IPC 请求，支持 Unix Domain Socket（macOS/Linux）与 Loopback TCP（Windows）。
pub async fn ipc_call(
    hs: &IpcHandshake,
    method: &str,
    path: &str,
    body: Option<Value>,
) -> Result<Value, String> {
    if hs.network == "tcp" {
        let client = reqwest::Client::builder()
            .no_proxy()
            .build()
            .map_err(|e| format!("初始化本地 HTTP 客户端失败: {e}"))?;
        let url = format!("http://{}{}", hs.address, path);
        let mut req = match method {
            "POST" => client.post(url),
            "PUT" => client.put(url),
            _ => client.get(url),
        };
        req = req.header("X-Bridge-IPC-Secret", &hs.secret);
        if let Some(payload) = body {
            req = req.json(&payload);
        }
        let resp = req
            .send()
            .await
            .map_err(|e| format!("请求本地 Bridge IPC 失败: {e}"))?;
        let status = resp.status().as_u16();
        let text = resp
            .text()
            .await
            .map_err(|e| format!("读取本地 Bridge 响应失败: {e}"))?;
        return parse_ipc_response(status, &text);
    }

    #[cfg(unix)]
    {
        let mut stream = tokio::net::UnixStream::connect(&hs.address)
            .await
            .map_err(|e| format!("连接本地 Bridge Unix Socket 失败: {e}"))?;
        let payload_bytes = match body {
            Some(v) => serde_json::to_vec(&v).map_err(|e| e.to_string())?,
            None => Vec::new(),
        };
        let req = format!(
            "{method} {path} HTTP/1.0\r\nHost: localhost\r\nX-Bridge-IPC-Secret: {}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
            hs.secret,
            payload_bytes.len()
        );
        stream
            .write_all(req.as_bytes())
            .await
            .map_err(|e| format!("发送本地 IPC 请求头失败: {e}"))?;
        if !payload_bytes.is_empty() {
            stream
                .write_all(&payload_bytes)
                .await
                .map_err(|e| format!("发送本地 IPC 请求体失败: {e}"))?;
        }
        let mut buf = Vec::new();
        stream
            .read_to_end(&mut buf)
            .await
            .map_err(|e| format!("读取本地 IPC 响应流失败: {e}"))?;
        let raw = String::from_utf8_lossy(&buf);
        let (head, body_str) = raw.split_once("\r\n\r\n").unwrap_or(("", ""));
        let status_code = head
            .lines()
            .next()
            .and_then(|line| line.split_whitespace().nth(1))
            .and_then(|code| code.parse::<u16>().ok())
            .unwrap_or(200);
        parse_ipc_response(status_code, body_str)
    }

    #[cfg(not(unix))]
    {
        Err("当前平台不支持 Unix Domain Socket IPC".to_string())
    }
}
