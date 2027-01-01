// SPDX-License-Identifier: AGPL-3.0-only
use std::{
    net::{Shutdown, TcpStream},
    sync::{mpsc, Mutex},
    time::{Duration, Instant},
};
use tauri::{
    AppHandle, Emitter, Manager, WebviewWindow, WebviewWindowBuilder, Window, WindowEvent,
};

const LABEL: &str = "main";
const RELEASE_DELAY: Duration = Duration::from_secs(5 * 60);

#[derive(Default)]
struct Lifecycle {
    active: bool,
    hidden: Option<HiddenWindow>,
    generation: u32,
    creating: bool,
    ready: bool,
    destroying: bool,
    reopen: bool,
    snapshot: Option<serde_json::Value>,
}

struct HiddenWindow {
    generation: u32,
    deadline: Instant,
}

impl Lifecycle {
    fn can_release(&self, generation: u32, now: Instant) -> bool {
        !self.destroying
            && self
                .hidden
                .as_ref()
                .is_some_and(|hidden| hidden.generation == generation && now >= hidden.deadline)
    }
}

pub struct MainWindow {
    lifecycle: Mutex<Lifecycle>,
    timer: mpsc::Sender<TimerCommand>,
    core_watch: Mutex<Option<(String, Box<dyn FnOnce() + Send>)>>,
}

pub(crate) struct CoreWatchGuard<'a>(&'a MainWindow);

impl Drop for CoreWatchGuard<'_> {
    fn drop(&mut self) {
        self.0.core_watch.lock().unwrap().take();
    }
}

enum TimerCommand {
    Schedule(u32, Instant),
    Cancel,
    Create,
}

impl MainWindow {
    pub fn install(app: &AppHandle) -> std::io::Result<()> {
        let (timer, commands) = mpsc::channel();
        let handle = app.clone();
        std::thread::Builder::new()
            .name("main-window-timer".into())
            .spawn(move || {
                let mut pending: Option<(u32, Instant)> = None;
                loop {
                    let command = if let Some((generation, deadline)) = pending {
                        match commands
                            .recv_timeout(deadline.saturating_duration_since(Instant::now()))
                        {
                            Ok(command) => command,
                            Err(mpsc::RecvTimeoutError::Timeout) => {
                                pending = None;
                                let app = handle.clone();
                                let _ = handle
                                    .run_on_main_thread(move || ask_to_release(&app, generation));
                                continue;
                            }
                            Err(mpsc::RecvTimeoutError::Disconnected) => break,
                        }
                    } else if let Ok(command) = commands.recv() {
                        command
                    } else {
                        break;
                    };
                    match command {
                        TimerCommand::Schedule(generation, deadline) => {
                            pending = Some((generation, deadline))
                        }
                        TimerCommand::Cancel => pending = None,
                        TimerCommand::Create => create_window(&handle),
                    }
                }
            })?;
        app.manage(Self {
            lifecycle: Mutex::default(),
            timer,
            core_watch: Mutex::default(),
        });
        Ok(())
    }

    pub(crate) fn begin_core_watch(&self, key: &str, socket: &TcpStream) -> Result<CoreWatchGuard<'_>, String> {
        let socket = socket.try_clone().map_err(|err| err.to_string())?;
        self.attach_core_watch(key, move || { let _ = socket.shutdown(Shutdown::Both); })
    }

    pub(crate) fn attach_core_watch(&self, key: &str, cancel: impl FnOnce() + Send + 'static) -> Result<CoreWatchGuard<'_>, String> {
        let state = self.lifecycle.lock().unwrap();
        if !state.active || state.destroying {
            return Err("窗口已暂停同步".into());
        }
        let mut watch = self.core_watch.lock().unwrap();
        if watch.is_some() {
            return Err("已有状态同步请求".into());
        }
        *watch = Some((key.into(), Box::new(cancel)));
        Ok(CoreWatchGuard(self))
    }

    pub(crate) fn cancel_core_watch(&self, key: Option<&str>) {
        let mut watch = self.core_watch.lock().unwrap();
        if let Some((current, cancel)) = watch.as_mut() {
            if key.is_none() || key == Some(current.as_str()) {
                // Reserve this slot until the in-flight guard drops.
                std::mem::replace(cancel, Box::new(|| {}))();
            }
        }
    }
}

fn update_activity(app: &AppHandle, window: &Window) {
    let active = window.is_visible().unwrap_or(false) && !window.is_minimized().unwrap_or(true);
    let state = app.state::<MainWindow>();
    let changed = {
        let mut lifecycle = state.lifecycle.lock().unwrap();
        let active = active && lifecycle.hidden.is_none() && !lifecycle.destroying;
        if lifecycle.active == active {
            return;
        }
        lifecycle.active = active;
        if !active {
            state.cancel_core_watch(None);
        }
        active
    };
    let _ = app.emit_to(LABEL, "main-window-active", changed);
}

pub fn on_window_event(window: &Window, event: &WindowEvent) {
    if window.label() != LABEL {
        return;
    }
    let app = window.app_handle();
    match event {
        WindowEvent::CloseRequested { api, .. } => {
            api.prevent_close();
            if let Err(error) = hide(app, window) {
                eprintln!("收起主窗口失败：{error}");
            }
        }
        WindowEvent::Resized(_) | WindowEvent::Focused(_) => {
            if matches!(event, WindowEvent::Resized(_)) {
                if window.is_fullscreen().unwrap_or(false) {
                    let _ = window.set_fullscreen(false);
                }
                if window.is_maximized().unwrap_or(false) {
                    let _ = window.unmaximize();
                }
            }
            update_activity(app, window);
        }
        _ => {}
    }
}

fn hide(app: &AppHandle, window: &Window) -> tauri::Result<()> {
    window.hide()?;
    let state = app.state::<MainWindow>();
    {
        let mut lifecycle = state.lifecycle.lock().unwrap();
        if lifecycle.hidden.is_none() && !lifecycle.destroying {
            lifecycle.generation = lifecycle.generation.wrapping_add(1);
            schedule_release(&state, &mut lifecycle);
        }
    }
    update_activity(app, window);
    Ok(())
}

pub fn show(app: &AppHandle) {
    let handle = app.clone();
    let _ = app.run_on_main_thread(move || {
        if let Err(error) = show_on_main_thread(&handle) {
            eprintln!("打开主窗口失败：{error}");
        }
    });
}

fn show_on_main_thread(app: &AppHandle) -> tauri::Result<()> {
    let Some(state) = app.try_state::<MainWindow>() else {
        return Ok(());
    };
    let window = app.get_webview_window(LABEL);
    {
        let mut lifecycle = state.lifecycle.lock().unwrap();
        if lifecycle.destroying {
            lifecycle.reopen = true;
            return Ok(());
        }
        if lifecycle.hidden.take().is_some() {
            let _ = state.timer.send(TimerCommand::Cancel);
        }
        if lifecycle.creating {
            return Ok(());
        }
        if window.is_none() {
            lifecycle.creating = true;
            lifecycle.ready = false;
            let _ = state.timer.send(TimerCommand::Create);
            return Ok(());
        }
        if !lifecycle.ready {
            return Ok(());
        }
    }
    if let Some(window) = window {
        reveal(&window.as_ref().window())?;
    }
    Ok(())
}

fn create_window(app: &AppHandle) {
    // WebView2 creation outside the main thread's window event callbacks avoids deadlocks.
    let result = (|| -> tauri::Result<()> {
        let config = app
            .config()
            .app
            .windows
            .iter()
            .find(|config| config.label == LABEL)
            .expect("missing main window configuration");
        let window = WebviewWindowBuilder::from_config(app, config)?.build()?;
        fit_to_work_area(&window, config.width, config.height);
        Ok(())
    })();
    let handle = app.clone();
    let _ = app.run_on_main_thread(move || {
        let state = handle.state::<MainWindow>();
        let ready = {
            let mut lifecycle = state.lifecycle.lock().unwrap();
            lifecycle.creating = false;
            lifecycle.ready
        };
        if let Err(error) = result {
            eprintln!("创建主窗口失败：{error}");
        } else if ready {
            show(&handle);
        }
    });
}

fn reveal(window: &Window) -> tauri::Result<()> {
    window.unminimize()?;
    window.show()?;
    update_activity(window.app_handle(), window);
    window.set_focus()
}

fn ask_to_release(app: &AppHandle, generation: u32) {
    let state = app.state::<MainWindow>();
    if state
        .lifecycle
        .lock()
        .unwrap()
        .can_release(generation, Instant::now())
    {
        // The webview must acknowledge that it can be discarded without losing input.
        let _ = app.emit_to(LABEL, "main-window-release", generation);
    }
}

fn schedule_release(state: &MainWindow, lifecycle: &mut Lifecycle) {
    let generation = lifecycle.generation;
    let deadline = Instant::now() + RELEASE_DELAY;
    lifecycle.hidden = Some(HiddenWindow {
        generation,
        deadline,
    });
    let _ = state
        .timer
        .send(TimerCommand::Schedule(generation, deadline));
}

pub fn on_destroyed(app: &AppHandle) {
    let state = app.state::<MainWindow>();
    let reopen = {
        let mut lifecycle = state.lifecycle.lock().unwrap();
        lifecycle.active = false;
        state.cancel_core_watch(None);
        lifecycle.hidden = None;
        lifecycle.destroying = false;
        std::mem::take(&mut lifecycle.reopen)
    };
    let _ = state.timer.send(TimerCommand::Cancel);
    if reopen {
        show(app);
    }
}

#[tauri::command]
pub fn window_minimize(window: Window) -> Result<(), String> {
    window.minimize().map_err(|error| error.to_string())?;
    update_activity(window.app_handle(), &window);
    Ok(())
}

#[tauri::command]
pub fn window_close(window: Window) -> Result<(), String> {
    hide(window.app_handle(), &window).map_err(|error| error.to_string())
}

#[tauri::command]
pub fn window_ready(window: Window) -> bool {
    let state = window.app_handle().state::<MainWindow>();
    let reveal_now = {
        let mut lifecycle = state.lifecycle.lock().unwrap();
        let first_ready = !lifecycle.ready;
        lifecycle.ready = true;
        first_ready && !lifecycle.creating && lifecycle.hidden.is_none()
    };
    if reveal_now {
        let _ = reveal(&window);
    }
    update_activity(window.app_handle(), &window);
    let active = state.lifecycle.lock().unwrap().active;
    active
}

#[tauri::command]
pub fn window_snapshot(app: AppHandle) -> Option<serde_json::Value> {
    app.state::<MainWindow>()
        .lifecycle
        .lock()
        .unwrap()
        .snapshot
        .take()
}

#[tauri::command]
pub fn window_release(
    window: Window,
    generation: u32,
    snapshot: Option<serde_json::Value>,
) -> Result<(), String> {
    let state = window.app_handle().state::<MainWindow>();
    {
        let mut lifecycle = state.lifecycle.lock().unwrap();
        if !lifecycle.can_release(generation, Instant::now()) {
            return Ok(());
        }
        if snapshot.is_none() {
            schedule_release(&state, &mut lifecycle);
            return Ok(());
        }
        lifecycle.destroying = true;
        lifecycle.snapshot = snapshot;
    }
    if let Err(error) = window.destroy() {
        let mut lifecycle = state.lifecycle.lock().unwrap();
        lifecycle.destroying = false;
        lifecycle.snapshot = None;
        schedule_release(&state, &mut lifecycle);
        return Err(error.to_string());
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_the_current_completed_hide_period_allows_release() {
        let deadline = Instant::now();
        let mut lifecycle = Lifecycle {
            hidden: Some(HiddenWindow {
                generation: 2,
                deadline,
            }),
            ..Lifecycle::default()
        };
        assert!(!lifecycle.can_release(2, deadline - Duration::from_millis(1)));
        assert!(!lifecycle.can_release(1, deadline));
        assert!(lifecycle.can_release(2, deadline));
        lifecycle.destroying = true;
        assert!(!lifecycle.can_release(2, deadline));
        lifecycle.destroying = false;
        lifecycle.hidden = None;
        assert!(!lifecycle.can_release(2, deadline));
    }
}

fn fit_to_work_area(window: &WebviewWindow, width: f64, height: f64) {
    let monitor = window
        .current_monitor()
        .ok()
        .flatten()
        .or_else(|| window.primary_monitor().ok().flatten());
    if let Some(monitor) = monitor {
        let scale = monitor.scale_factor().max(f64::EPSILON);
        let work_area = monitor.work_area().size;
        let work_area_margin = 0.96;
        let fit = ((f64::from(work_area.width) / (scale * width))
            .min(f64::from(work_area.height) / (scale * height))
            * work_area_margin)
            .clamp(0.01, 1.0);
        if fit < 1.0 {
            let _ = window.set_size(tauri::LogicalSize::new(width * fit, height * fit));
        }
    }
    let _ = window.center();
}
