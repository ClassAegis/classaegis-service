// SPDX-License-Identifier: AGPL-3.0-only
using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Threading;
using Microsoft.Win32;
using Forms = System.Windows.Forms;

namespace ClassAegis.Widget;

internal static class Program
{
    private sealed record MaintenanceLease(int OwnerPid, long OwnerStartUnixMs, long ExpiresUnixMs);

    [STAThread]
    private static int Main()
    {
        if (Protocol.Session == 0 || !Environment.UserInteractive)
            return 2;
        string root = Path.GetFullPath(Path.Combine(AppContext.BaseDirectory, "..", ".."));
        if (MaintenanceActive(root))
            return 2;
        using var single = new Mutex(true, @"Local\" + Protocol.PipeName, out bool owns);
        if (!owns)
            return 0;
        string data = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "ClassAegis", "Widget", Protocol.Scope);
        Directory.CreateDirectory(data);
        var app = new Application { ShutdownMode = ShutdownMode.OnExplicitShutdown };
        using var cancellation = new CancellationTokenSource();
        try
        {
            using var host = new DesktopHost(app, Path.Combine(data, "notifications.json"));
            void Fatal(Exception error)
            {
                try { File.WriteAllText(Path.Combine(data, "last-error.txt"), error.ToString()); }
                catch (IOException) { }
                app.Shutdown(1);
            }
            app.DispatcherUnhandledException += (_, e) => { e.Handled = true; Fatal(e.Exception); };
            _ = Protocol.Listen((request, deadline) => app.Dispatcher.InvokeAsync(() =>
            {
                try { return host.Queue.Handle(request); }
                catch (Exception error)
                {
                    app.Dispatcher.BeginInvoke(() => Fatal(error));
                    return new Response(Code: "E_WIDGET_STORAGE", Error: "无法处理或保存桌面通知状态");
                }
            }, DispatcherPriority.Normal, deadline).Task, cancellation.Token)
                .ContinueWith(task => app.Dispatcher.InvokeAsync(() => Fatal(task.Exception!.GetBaseException())),
                    CancellationToken.None, TaskContinuationOptions.OnlyOnFaulted, TaskScheduler.Default);
            app.Dispatcher.BeginInvoke(() => { host.SyncCard(); host.Queue.Advance(); });
            app.Exit += (_, _) => cancellation.Cancel();
            return app.Run();
        }
        catch (Exception error)
        {
            try { File.WriteAllText(Path.Combine(data, "last-error.txt"), error.ToString()); }
            catch (IOException) { }
            return 1;
        }
    }

    private static bool MaintenanceActive(string root)
    {
        try
        {
            var lease = JsonSerializer.Deserialize<MaintenanceLease>(File.ReadAllBytes(
                Path.Combine(root, ".classaegis-maintenance.json")), Protocol.Json);
            if (lease is not { OwnerPid: > 0 } || lease.ExpiresUnixMs <= MessageQueue.Now)
                return false;
            using var owner = Process.GetProcessById(lease.OwnerPid);
            long actualStart = new DateTimeOffset(owner.StartTime).ToUnixTimeMilliseconds();
            return Math.Abs(actualStart - lease.OwnerStartUnixMs) <= 1 && !owner.HasExited;
        }
        catch (Win32Exception e) when (e.NativeErrorCode == 5) { return true; }
        catch (UnauthorizedAccessException) { return true; }
        catch (Exception e) when (e is IOException or JsonException or ArgumentException or InvalidOperationException) { return false; }
    }

    internal static bool HasInputDesktop()
    {
        // OpenInputDesktop can return the future input desktop of a disconnected
        // session. Match Ability's WTSActive requirement before testing its name.
        const int connectState = 8;
        const int active = 0;
        if (Protocol.Session == 0 ||
            !WTSQuerySessionInformationW(IntPtr.Zero, Protocol.Session, connectState, out var state, out uint bytes))
            return false;
        try
        {
            if (state == IntPtr.Zero || bytes < sizeof(int) || Marshal.ReadInt32(state) != active)
                return false;
        }
        finally { WTSFreeMemory(state); }

        IntPtr desktop = OpenInputDesktop(0, false, 1);
        if (desktop == IntPtr.Zero)
            return false;
        try
        {
            var name = new StringBuilder(128);
            return GetUserObjectInformation(desktop, 2, name, 256, out _) &&
                string.Equals(name.ToString(), "Default", StringComparison.OrdinalIgnoreCase);
        }
        finally { _ = CloseDesktop(desktop); }
    }

    [DllImport("wtsapi32")]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool WTSQuerySessionInformationW(IntPtr server, int session, int infoClass, out IntPtr data, out uint bytes);
    [DllImport("wtsapi32")]
    private static extern void WTSFreeMemory(IntPtr data);

    [DllImport("user32")]
    private static extern IntPtr OpenInputDesktop(uint flags, bool inherit, uint access);
    [DllImport("user32", CharSet = CharSet.Unicode)]
    private static extern bool GetUserObjectInformation(IntPtr handle, int index, StringBuilder buffer, uint length, out uint needed);
    [DllImport("user32")]
    private static extern bool CloseDesktop(IntPtr desktop);
}

internal sealed class DesktopHost : IDisposable
{
    private readonly Application app;
    private readonly Forms.NotifyIcon tray;
    private readonly Forms.ContextMenuStrip menu = new();
    private readonly System.Drawing.Icon icon = System.Drawing.Icon.ExtractAssociatedIcon(Environment.ProcessPath!) ?? (System.Drawing.Icon)System.Drawing.SystemIcons.Application.Clone();
    private readonly DispatcherTimer topologyRetry = new(DispatcherPriority.Background) { Interval = TimeSpan.FromMilliseconds(250) };
    private readonly Dictionary<string, DisplayWindow> windows = new(StringComparer.OrdinalIgnoreCase);
    private QueueItem? showing;
    private DisplayWindow? card;
    internal MessageQueue Queue { get; }

    internal DesktopHost(Application app, string stateFile)
    {
        this.app = app;
        Queue = new MessageQueue(stateFile, Show, Dismiss, IsDisplay);
        topologyRetry.Tick += (_, _) => Relayout();
        tray = new Forms.NotifyIcon { Text = "课佑桌面通知", Icon = icon, ContextMenuStrip = menu, Visible = true };
        BuildMenu();
        menu.Opening += (_, _) => BuildMenu();
        tray.DoubleClick += (_, _) => ToggleCard();
        SystemEvents.DisplaySettingsChanged += Changed;
        SystemEvents.UserPreferenceChanged += PreferenceChanged;
    }

    private static Forms.Screen[] Screens() => Forms.Screen.AllScreens.Where(screen => screen.Bounds.Width > 0 && screen.Bounds.Height > 0).ToArray();
    private static bool IsDisplay(string name) => name is "primary" or "all" || Screens().Any(s => string.Equals(s.DeviceName, name, StringComparison.OrdinalIgnoreCase));
    private static Forms.Screen[] SelectDisplays(string name) =>
        DisplaySelection.Select(Screens(), name, screen => screen.DeviceName, screen => screen.Primary);
    private bool Dark() => Queue.State.Theme == "dark" || Queue.State.Theme == "system" && Registry.GetValue(
        @"HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize", "AppsUseLightTheme", 1) is 0;

    private void BuildMenu()
    {
        while (menu.Items.Count != 0)
        {
            var item = menu.Items[0];
            menu.Items.RemoveAt(0);
            item.Dispose();
        }
        menu.Items.Add(Queue.State.Card ? "隐藏桌面卡片" : "显示桌面卡片", null, (_, _) => ToggleCard());
        var displays = new Forms.ToolStripMenuItem("默认通知显示器");
        void DisplayOption(string label, string key)
        {
            var option = new Forms.ToolStripMenuItem(label) { Checked = Queue.State.Display == key };
            option.Click += (_, _) => { Queue.State.Display = key; Queue.Save(); Relayout(); };
            displays.DropDownItems.Add(option);
        }
        DisplayOption("主显示器", "primary");
        DisplayOption("所有显示器", "all");
        foreach (var screen in Screens())
            DisplayOption($"{screen.DeviceName} · {screen.Bounds.Width} × {screen.Bounds.Height}", screen.DeviceName);
        menu.Items.Add(displays);
        var styles = new Forms.ToolStripMenuItem("外观");
        foreach (var (key, label) in new[] { ("system", "跟随系统"), ("light", "浅色"), ("dark", "深色") })
        {
            var style = new Forms.ToolStripMenuItem(label) { Checked = Queue.State.Theme == key };
            style.Click += (_, _) => { Queue.State.Theme = key; Queue.Save(); ApplyThemes(); };
            styles.DropDownItems.Add(style);
        }
        menu.Items.Add(styles);
        menu.Items.Add("退出课佑桌面通知", null, (_, _) => { Queue.Stop(); app.Shutdown(); });
    }

    private void ToggleCard()
    {
        Queue.State.Card = !Queue.State.Card;
        Queue.Save();
        SyncCard();
    }

    private void Changed(object? sender, EventArgs args) => app.Dispatcher.InvokeAsync(Relayout, DispatcherPriority.Background);
    private void PreferenceChanged(object? sender, UserPreferenceChangedEventArgs args) => app.Dispatcher.InvokeAsync(() =>
    {
        ApplyThemes();
        Relayout();
    }, DispatcherPriority.Background);
    private void ApplyThemes()
    {
        bool dark = Dark();
        card?.ApplyTheme(dark);
        foreach (var window in windows.Values)
            window.ApplyTheme(dark);
    }

    private void Show(QueueItem item)
    {
        showing = item;
        CloseCard();
        Relayout();
    }

    private void Dismiss()
    {
        showing = null;
        topologyRetry.Stop();
        foreach (var window in windows.Values)
            window.CloseSilently();
        windows.Clear();
        if (!app.Dispatcher.HasShutdownStarted)
            SyncCard();
    }

    private void Relayout()
    {
        if (showing is not { } item)
        {
            SyncCard();
            return;
        }
        var displays = SelectDisplays(item.Spec!.Display ?? Queue.State.Display);
        foreach (string stale in windows.Keys.Where(k => !displays.Any(s => string.Equals(s.DeviceName, k, StringComparison.OrdinalIgnoreCase))).ToArray())
        {
            windows[stale].CloseSilently();
            windows.Remove(stale);
        }
        var id = item.Receipt.Id;
        if (!Queue.CanPresent(id))
        {
            topologyRetry.Stop();
            return;
        }
        if (displays.Length == 0)
        {
            // Keep the same queue item and deadline while Windows enumerates screens.
            topologyRetry.Start();
            return;
        }
        topologyRetry.Stop();
        foreach (var display in displays)
        {
            if (!windows.TryGetValue(display.DeviceName, out var window))
            {
                window = new DisplayWindow(display, item.Spec, () => Queue.Remaining(id), state =>
                    app.Dispatcher.BeginInvoke(() => Queue.Finish(id, state)));
                window.ContentRendered += (_, _) => Queue.Rendered(id);
                window.ApplyTheme(Dark());
                windows.Add(display.DeviceName, window);
                window.Show();
            }
            window.Monitor = display;
            window.Relayout();
        }
    }

    internal void SyncCard()
    {
        var monitor = SelectDisplays(Queue.State.Display).FirstOrDefault();
        if (!Queue.State.Card || showing is not null || monitor is null)
        {
            CloseCard();
            return;
        }
        if (card is null)
        {
            card = new DisplayWindow(monitor, null, () => 0, _ => app.Dispatcher.BeginInvoke(() =>
            {
                Queue.State.Card = false;
                Queue.Save();
                // An OS close may already have disposed the window.
                if (card is { IsLoaded: false })
                    card = null;
                CloseCard();
            }));
            card.ApplyTheme(Dark());
            card.Show();
        }
        card.Monitor = monitor;
        card.Relayout();
    }

    private void CloseCard()
    {
        var old = card;
        card = null;
        if (old is { IsLoaded: true })
            old.CloseSilently();
    }

    public void Dispose()
    {
        topologyRetry.Stop();
        SystemEvents.DisplaySettingsChanged -= Changed;
        SystemEvents.UserPreferenceChanged -= PreferenceChanged;
        tray.Visible = false;
        tray.Dispose();
        menu.Dispose();
        icon.Dispose();
    }
}
