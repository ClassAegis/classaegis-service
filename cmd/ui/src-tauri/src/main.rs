// SPDX-License-Identifier: AGPL-3.0-only
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::{fs, path::PathBuf, process::Command};
mod ui_backend;
mod runtime_paths;

use serde_json::Value;
use tauri::{
    image::Image,
    menu::{Menu, MenuItem, PredefinedMenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, LogicalSize, Manager, WebviewWindow,
};

const APP_NAME: &str = "ClassAegisService";
const CORE_PORT: u16 = 39817;
const DESIGN_WIDTH: f64 = 980.0;
const DESIGN_HEIGHT: f64 = 660.0;
const WORK_AREA_MARGIN: f64 = 0.96;

fn logs_dir() -> PathBuf {
    PathBuf::from(std::env::var_os("ProgramData").unwrap_or_else(|| ".".into()))
        .join("ClassAegis")
        .join("logs")
}

#[tauri::command]
fn get_app_info() -> Value {
    let config = runtime_paths::config_path();
    serde_json::json!({
        "name": APP_NAME,
        "version": env!("CARGO_PKG_VERSION"),
        "protocol": "0.1",
        "configPath": config.as_ref().ok().map(|path| path.display().to_string()),
        "configError": config.err()
    })
}

#[tauri::command]
fn window_minimize(window: WebviewWindow) -> Result<(), String> {
    window.minimize().map_err(|error| error.to_string())
}

#[tauri::command]
fn window_close(window: WebviewWindow) -> Result<(), String> {
    window.hide().map_err(|error| error.to_string())
}

#[tauri::command]
fn open_logs() -> Result<(), String> {
    let directory = logs_dir();
    fs::create_dir_all(&directory).map_err(|error| error.to_string())?;
    Command::new("explorer.exe").arg(directory).spawn().map(|_| ()).map_err(|error| error.to_string())
}

#[tauri::command]
fn list_logs() -> Value {
    let mut files = Vec::new();
    if let Ok(entries) = fs::read_dir(logs_dir()) {
        for entry in entries.flatten() {
            let path = entry.path();
            let Some(name) = path.file_name().and_then(|name| name.to_str()) else { continue };
            if !name.ends_with(".log") && !name.contains(".log.") { continue }
            if let Ok(metadata) = entry.metadata() {
                files.push(serde_json::json!({ "name": name, "backup": name.contains(".log."), "size": metadata.len() }));
            }
        }
    }
    serde_json::json!({ "ok": true, "files": files })
}

#[tauri::command]
fn read_log(name: String) -> Value {
    if name.len() > 180 || !name.chars().all(|ch| ch.is_ascii_alphanumeric() || "_.-".contains(ch)) {
        return serde_json::json!({ "ok": false, "error": "非法文件名" });
    }
    match fs::read_to_string(logs_dir().join(&name)) {
        Ok(text) => serde_json::json!({ "ok": true, "text": text, "size": text.len() }),
        Err(error) => serde_json::json!({ "ok": false, "error": error.to_string() }),
    }
}

fn show_main(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, args, _cwd| {
            if !args.iter().any(|arg| arg == "--background") { show_main(app); }
        }))
        .setup(|app| {
            let background = std::env::args_os().any(|arg| arg == "--background");
            start_packaged_backend(background);
            let main_window = app.get_webview_window("main").ok_or("main window is missing")?;
            fit_window_to_work_area(&main_window);
            if !background { main_window.show()?; }
            let main_window_for_close = main_window.clone();
            main_window.on_window_event(move |event| {
                if matches!(event, tauri::WindowEvent::Resized(_)) {
                    if main_window_for_close.is_fullscreen().unwrap_or(false) {
                        let _ = main_window_for_close.set_fullscreen(false);
                    }
                    if main_window_for_close.is_maximized().unwrap_or(false) {
                        let _ = main_window_for_close.unmaximize();
                    }
                }
                if let tauri::WindowEvent::CloseRequested { api, .. } = event {
                    api.prevent_close();
                    let _ = main_window_for_close.hide();
                }
            });
            let show = MenuItem::with_id(app, "show", "显示 ClassAegisService", true, None::<&str>)?;
            let separator = PredefinedMenuItem::separator(app)?;
            let quit = MenuItem::with_id(app, "quit", "退出", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show, &separator, &quit])?;
            let icon_bytes = include_bytes!("../../build/icons/32x32.png");
            let icon_bitmap = image::load_from_memory(icon_bytes)?.to_rgba8();
            let (icon_width, icon_height) = icon_bitmap.dimensions();
            let icon = Image::new_owned(icon_bitmap.into_raw(), icon_width, icon_height);
            TrayIconBuilder::new()
                .icon(icon)
                .tooltip("ClassAegisService · 后台运行中")
                .menu(&menu)
                .on_menu_event(|app, event| match event.id().as_ref() {
                    "show" => show_main(app),
                    "quit" => app.exit(0),
                    _ => {}
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
                        show_main(tray.app_handle());
                    }
                })
                .build(app)?;
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![ui_backend::get_status, ui_backend::get_hardware_usage, ui_backend::start_local_task, ui_backend::list_local_tasks, ui_backend::cancel_local_task, get_app_info, window_minimize, window_close, open_logs, list_logs, read_log])
        .run(tauri::generate_context!())
        .expect("failed to run ClassAegisService");
}

fn fit_window_to_work_area(window: &WebviewWindow) {
    let monitor = window
        .current_monitor()
        .ok()
        .flatten()
        .or_else(|| window.primary_monitor().ok().flatten());
    if let Some(monitor) = monitor {
        let scale = monitor.scale_factor().max(f64::EPSILON);
        let work_area = monitor.work_area().size;
        let available_width = f64::from(work_area.width) / scale * WORK_AREA_MARGIN;
        let available_height = f64::from(work_area.height) / scale * WORK_AREA_MARGIN;
        let fit = (available_width / DESIGN_WIDTH)
            .min(available_height / DESIGN_HEIGHT)
            .min(1.0)
            .max(0.01);
        let width = DESIGN_WIDTH * fit;
        let height = DESIGN_HEIGHT * fit;

        if fit < 1.0 {
            let _ = window.set_size(LogicalSize::new(width, height));
        }
    }
    let _ = window.center();
}

fn start_packaged_backend(background: bool) {
    use std::net::{SocketAddr, TcpStream};
    use std::time::Duration;
    if TcpStream::connect_timeout(&SocketAddr::from(([127, 0, 0, 1], CORE_PORT)), Duration::from_millis(300)).is_ok() { return; }
    let Ok(root) = runtime_paths::executable_dir() else { return };
    if background {
        let mut launcher = Command::new(root.join("bin").join("ClassAegisLauncher.exe"));
        launcher.current_dir(&root).arg("-config").arg(root.join("conf").join("config.toml"));
        #[cfg(windows)]
        { use std::os::windows::process::CommandExt; launcher.creation_flags(0x08000000); }
        if let Err(error) = launcher.spawn() { eprintln!("启动课佑服务失败：{error}"); }
        return;
    }
    let script = root.join("bin").join("ClassAegisSetup.exe");
    if !script.is_file() { return; }
    let mut cmd = Command::new(script);
    cmd.args(["-action", "start", "-backend-only", "-root"]).arg(&root);
    #[cfg(windows)]
    { use std::os::windows::process::CommandExt; cmd.creation_flags(0x08000000); }
    let _ = cmd.spawn();
}
