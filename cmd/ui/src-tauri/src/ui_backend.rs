// SPDX-License-Identifier: AGPL-3.0-only
use std::{fs, io::{Read, Write}, net::{SocketAddr, TcpStream}, time::Duration};
use serde_json::{json, Value};
use tauri::{AppHandle, Manager};

#[cfg(windows)]
#[path = "status_pipe.rs"]
mod status_pipe;

pub(crate) fn local_token(content: &str) -> Result<String, String> {
    let cfg: toml::Value = toml::from_str(content).map_err(|_| "配置文件 TOML 格式错误".to_string())?;
    let token = cfg.get("agent").and_then(|x| x.get("ipc_token")).and_then(|x| x.as_str())
        .filter(|x| !x.is_empty()).map(str::to_owned)
        .or_else(|| cfg.get("device").and_then(|x| x.get("mqtt_token")).and_then(|x| x.as_str())
            .filter(|x| !x.is_empty()).map(|x| format!("ocm-{x}")))
        .ok_or_else(|| "配置中未设置 IPC 凭据".to_string())?;
    if token.bytes().any(|ch| ch < 32 || ch == 127) { return Err("IPC 凭据包含非法字符".into()); }
    Ok(token)
}

async fn request(app: AppHandle, method: &'static str, path: String, body: Value, watch: Option<String>) -> Result<Value, String> {
    let content = tauri::async_runtime::spawn_blocking(|| {
        let config = super::runtime_paths::config_path()?;
        fs::read_to_string(&config).map_err(|error| format!("无法读取配置文件 {}：{error}", config.display()))
    }).await.map_err(|e| e.to_string())??;
    let cfg: toml::Value = toml::from_str(&content).map_err(|_| "配置文件 TOML 格式错误".to_string())?;
    if cfg.get("agent").and_then(|x| x.get("external_core")).and_then(toml::Value::as_bool) == Some(true) {
        return external_request(&app, method, &path, &cfg, watch.as_deref()).await;
    }
    let token = local_token(&content)?;
    tauri::async_runtime::spawn_blocking(move || request_impl(&app, method, &path, body, watch.as_deref(), &token))
        .await.map_err(|e| e.to_string())?
}

#[cfg(windows)]
async fn external_request(app: &AppHandle, method: &str, path: &str, cfg: &toml::Value, watch: Option<&str>) -> Result<Value, String> {
    let token = cfg.get("agent").and_then(|x| x.get("ipc_token")).and_then(toml::Value::as_str)
        .filter(|x| (32..=128).contains(&x.len()) && x.bytes().all(|ch| ch.is_ascii_alphanumeric() || ch == b'_' || ch == b'-'))
        .ok_or("私有 Core 需要单独配置本机 IPC 凭据")?;
    let payload = match (method, path) {
        ("GET", "/status") => json!({"op":"status","token":token}),
        ("GET", p) if p.starts_with("/ui/changes?cursor=") =>
            json!({"op":"changes","cursor":p.trim_start_matches("/ui/changes?cursor="),"token":token}),
        _ => return Err("私有 Core 当前只开放本机状态查询，任务功能尚不可用".into()),
    };
    let main = app.try_state::<super::main_window::MainWindow>();
    let (stop, stopped) = tokio::sync::oneshot::channel();
    let _guard = match watch {
        Some(key) => Some(main.as_ref().ok_or("主窗口不可用")?.attach_core_watch(key, move || { let _ = stop.send(()); })?),
        None => None,
    };
    status_pipe::request(payload, watch.map(|_| stopped)).await
}

#[cfg(not(windows))]
async fn external_request(_: &AppHandle, _: &str, _: &str, _: &toml::Value, _: Option<&str>) -> Result<Value, String> {
    Err("私有 Core 本机接口仅支持 Windows".into())
}

fn request_impl(app: &AppHandle, method: &str, path: &str, body: Value, watch: Option<&str>, token: &str) -> Result<Value, String> {
    let address = SocketAddr::from(([127, 0, 0, 1], super::CORE_PORT));
    let mut stream = TcpStream::connect_timeout(&address, Duration::from_secs(3)).map_err(|_| "Core 不可达，请检查核心服务".to_string())?;
    let main = app.try_state::<super::main_window::MainWindow>();
    let _guard = match watch {
        Some(key) => Some(main.as_ref().ok_or("主窗口不可用")?.begin_core_watch(key, &stream)?),
        None => None,
    };
    stream.set_read_timeout(Some(Duration::from_secs(8))).map_err(|e| e.to_string())?;
    stream.set_write_timeout(Some(Duration::from_secs(3))).map_err(|e| e.to_string())?;
    let body = if method == "GET" { String::new() } else { body.to_string() };
    // HTTP/1.0 prevents chunked framing; authentication never enters the WebView.
    write!(stream, "{method} {path} HTTP/1.0\r\nHost: 127.0.0.1\r\nX-Ocm-Token: {token}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}", body.len()).map_err(|e| e.to_string())?;
    let mut response = String::new();
    stream.take(16 * 1024 * 1024 + 1).read_to_string(&mut response).map_err(|e| e.to_string())?;
    if response.len() > 16 * 1024 * 1024 { return Err("Core 响应超过大小限制".into()); }
    decode_response(&response)
}

fn decode_response(response: &str) -> Result<Value, String> {
    let (headers, body) = response.split_once("\r\n\r\n").ok_or("Core 返回格式错误")?;
    let status = headers.lines().next().and_then(|x| x.split_whitespace().nth(1)).ok_or("Core 缺少状态码")?;
    if status == "403" { return Err("Core 认证失败，请检查本机配置与核心服务使用的凭据".into()); }
    let data: Value = serde_json::from_str(body).map_err(|_| "Core 返回非 JSON 数据".to_string())?;
    if !status.starts_with('2') {
        return Err(data.get("error").and_then(Value::as_str).unwrap_or("Core 请求失败").into());
    }
    Ok(data)
}

fn allowed(action: &str) -> bool {
    matches!(action,
        "SEND_MESSAGE" | "MESSAGE_STATUS" | "MESSAGE_CLOSE" |
        "AV_STATUS" | "AV_DB_INFO" | "AV_SCAN" | "AV_DB_UPDATE" |
        "AV_QUARANTINE_LIST" | "AV_QUARANTINE_RESTORE" | "AV_QUARANTINE_DELETE" |
        "CLEAN_STATUS" | "CLEAN_SCAN" | "CLEAN_RUN" | "POPUP_STATUS" |
        "POPUP_SET_ENABLED" | "POPUP_RULES_UPDATE" | "POPUP_GET_EVENTS" |
        "PROC_LIST" | "PROC_SPEEDUP" | "PROC_USAGE_STATUS" | "DEVICE_INFO" |
        "DISPLAY_LIST" | "DISPLAY_EDID" | "DISPLAY_ADAPTERS" | "AUDIO_LIST_DEVICES" |
        "CAMERA_LIST" | "WOL_ARP" | "WOL_WAKE" | "SOFTWARE_LIST" | "SOFTWARE_OPEN" | "SOFTWARE_UNINSTALL")
}

#[tauri::command]
pub async fn get_status(app: AppHandle) -> Result<Value, String> {
    request(app, "GET", "/status".into(), Value::Null, None).await
        .map(|data| json!({"ok":true,"data":data}))
}

#[tauri::command]
pub async fn get_hardware_usage(app: AppHandle) -> Result<Value, String> {
    request(app, "GET", "/ui/hardware/usage".into(), Value::Null, None).await
}

#[tauri::command]
pub async fn start_local_task(app: AppHandle, action: String, payload: Value, confirmed: bool, request_id: Option<String>) -> Result<Value, String> {
    if !allowed(&action) { return Err("此操作尚未接入桌面程序".into()); }
    if !payload.is_object() || payload.to_string().len() > 60 * 1024 { return Err("操作参数无效或过大".into()); }
    request(app, "POST", "/ui/tasks".into(), json!({"type":action,"payload":payload,"confirmed":confirmed,"requestId":request_id.unwrap_or_default()}), None).await
}

fn watch_key(key: &str) -> bool {
    key.len() == 32 && key.bytes().all(|ch| ch.is_ascii_hexdigit())
}

#[tauri::command]
pub async fn wait_core_change(app: AppHandle, key: String, cursor: String) -> Result<Value, String> {
    if !watch_key(&key) || cursor.len() > 100 || !cursor.bytes().all(|ch| ch.is_ascii_hexdigit() || ch == b'-') {
        return Err("状态同步参数无效".into());
    }
    request(app, "GET", format!("/ui/changes?cursor={cursor}"), Value::Null, Some(key)).await
}

#[tauri::command]
pub fn stop_core_watch(app: AppHandle, key: String) {
    if watch_key(&key) {
        if let Some(main) = app.try_state::<super::main_window::MainWindow>() {
            main.cancel_core_watch(Some(&key));
        }
    }
}

#[tauri::command]
pub async fn list_local_tasks(app: AppHandle) -> Result<Value, String> {
    request(app, "GET", "/ui/tasks".into(), Value::Null, None).await
}

#[tauri::command]
pub async fn cancel_local_task(app: AppHandle, id: String) -> Result<Value, String> {
    if id.len()>100 || !id.starts_with("ui-") { return Err("非法任务编号".into()); }
    request(app, "POST", "/ui/tasks/cancel".into(), json!({"id":id}), None).await
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test] fn token_uses_sections_comments_and_fallback() {
        assert_eq!(local_token("[agent]\nipc_token = 'local' # hello\n[device]\nmqtt_token='other'").unwrap(),"local");
        assert_eq!(local_token("[agent]\nipc_token=\"\"\n[device]\nmqtt_token='mqtt'").unwrap(),"ocm-mqtt");
        assert!(local_token("[other]\nipc_token='wrong'").is_err());
        assert!(local_token("[agent]\nipc_token=\"x\\r\\nInjected\"").is_err());
    }
    #[test] fn fixed_actions_and_http_errors() {
        assert!(allowed("SOFTWARE_LIST")); assert!(allowed("SOFTWARE_OPEN")); assert!(allowed("SOFTWARE_UNINSTALL")); assert!(allowed("AV_SCAN")); assert!(!allowed("REBOOT")); assert!(!allowed("APP_LAUNCH"));
        assert!(decode_response("HTTP/1.0 403 Forbidden\r\n\r\nforbidden").unwrap_err().contains("认证失败"));
        assert_eq!(decode_response("HTTP/1.0 202 Accepted\r\n\r\n{\"id\":\"ui-1\"}").unwrap()["id"],"ui-1");
    }
}
