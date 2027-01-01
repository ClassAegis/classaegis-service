// SPDX-License-Identifier: AGPL-3.0-only
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::{fs, path::PathBuf, process::Command};
mod ui_backend;
mod runtime_paths;

use serde_json::Value;
mod main_window;

use tauri::{
    image::Image,
    menu::{Menu, MenuItem, PredefinedMenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    RunEvent, WindowEvent,
};

const APP_NAME: &str = "ClassAegisService";
const CORE_PORT: u16 = 39817;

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

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, args, _cwd| {
            if !args.iter().any(|arg| arg == "--background") { main_window::show(app); }
        }))
        .on_window_event(main_window::on_window_event)
        .setup(|app| {
            main_window::MainWindow::install(app.handle())?;
            let background = std::env::args_os().any(|arg| arg == "--background");
            start_packaged_backend(background);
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
                    "show" => main_window::show(app),
                    "quit" => app.exit(0),
                    _ => {}
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
                        main_window::show(tray.app_handle());
                    }
                })
                .build(app)?;
            if !background { main_window::show(app.handle()); }
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![ui_backend::get_status, ui_backend::get_hardware_usage, ui_backend::start_local_task, ui_backend::list_local_tasks, ui_backend::cancel_local_task, ui_backend::wait_core_change, ui_backend::stop_core_watch, get_app_info, main_window::window_minimize, main_window::window_close, main_window::window_ready, main_window::window_snapshot, main_window::window_release, open_logs, list_logs, read_log])
        .build(tauri::generate_context!())
        .expect("failed to build ClassAegisService")
        .run(|app, event| match event {
            // Tauri requests exit when the last window is destroyed. Tray Quit has an explicit code.
            RunEvent::ExitRequested { code: None, api, .. } => api.prevent_exit(),
            RunEvent::WindowEvent { label, event: WindowEvent::Destroyed, .. } if label == "main" => {
                main_window::on_destroyed(app);
            }
            _ => {}
        });
}

fn start_packaged_backend(background: bool) {
    use std::net::{SocketAddr, TcpStream};
    use std::time::Duration;
    let ready = |port| TcpStream::connect_timeout(
        &SocketAddr::from(([127, 0, 0, 1], port)), Duration::from_millis(300)
    ).is_ok();
    if ready(CORE_PORT) && ready(39818) { return; }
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
