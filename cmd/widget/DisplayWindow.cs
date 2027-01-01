// SPDX-License-Identifier: AGPL-3.0-only
using System;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Interop;
using System.Windows.Media;
using System.Windows.Threading;
using Forms = System.Windows.Forms;


namespace ClassAegis.Widget;

internal sealed class DisplayWindow : Window
{
    private readonly DispatcherTimer refresh;
    private readonly Stopwatch clock = Stopwatch.StartNew();
    private readonly TextBlock message;
    private readonly TextBlock remaining;
    private readonly TranslateTransform translation = new();
    private readonly Canvas? track;
    private readonly Border surface;
    private readonly Border pill;
    private readonly bool card;
    private readonly bool fullscreen;
    private readonly string mode;
    private readonly string body;
    private readonly Func<long> timeLeft;
    private readonly Action<string> finish;
    private bool silent;
    private bool closed;
    private DispatcherOperation? dpiRelayout;
    internal Forms.Screen Monitor { get; set; }

    internal DisplayWindow(Forms.Screen monitor, MessageSpec? spec, Func<long> timeLeft, Action<string> finish)
    {
        Monitor = monitor;
        this.finish = finish;
        this.timeLeft = timeLeft;
        card = spec is null;
        mode = spec?.Mode ?? "card";
        body = spec?.Body ?? "桌面通知已就绪";
        fullscreen = mode == "fullscreen";
        Title = card ? "课佑桌面卡片" : $"课佑通知 · {spec!.Title}";
        ShowInTaskbar = false;
        ShowActivated = false;
        WindowStyle = WindowStyle.None;
        ResizeMode = ResizeMode.NoResize;
        Topmost = !card;
        WindowStartupLocation = WindowStartupLocation.Manual;
        Background = Brushes.Transparent;
        AllowsTransparency = !fullscreen;
        UseLayoutRounding = true;
        Focusable = true;
        FontFamily = new FontFamily("Microsoft YaHei UI, Segoe UI");
        var shell = new Grid();
        surface = new Border { CornerRadius = new CornerRadius(fullscreen ? 0 : 18), BorderThickness = new Thickness(fullscreen ? 0 : 1), Padding = new Thickness(card || mode == "toast" ? 18 : 28) };
        shell.Children.Add(surface);
        var rows = new Grid();
        surface.Child = rows;
        foreach (var height in new[] { GridLength.Auto, GridLength.Auto, new GridLength(1, GridUnitType.Star), GridLength.Auto })
            rows.RowDefinitions.Add(new RowDefinition { Height = height });

        var header = new DockPanel { LastChildFill = true, Margin = new Thickness(0, 0, 0, 9) };
        var close = new Button { Content = "×", Width = 32, Height = 28, Padding = new Thickness(0), FontSize = 18 };
        AutomationProperties.SetName(close, "关闭");
        close.Click += (_, _) => finish("dismissed");
        DockPanel.SetDock(close, Dock.Right);
        header.Children.Add(close);
        pill = new Border { CornerRadius = new CornerRadius(7), Padding = new Thickness(8, 4, 8, 4), HorizontalAlignment = HorizontalAlignment.Left };
        pill.Child = new TextBlock { Text = card ? "课佑管家" : mode == "countdown" ? "课佑 · 倒计时" : "课佑 · 课堂通知", FontSize = 12, FontWeight = FontWeights.SemiBold };
        header.Children.Add(pill);
        rows.Children.Add(header);

        var heading = new TextBlock { Text = spec?.Title ?? "设备与课堂", FontSize = fullscreen ? 38 : card ? 20 : 23, FontWeight = FontWeights.SemiBold, TextTrimming = TextTrimming.CharacterEllipsis, Margin = new Thickness(0,0,0,8) };
        Grid.SetRow(heading, 1);
        rows.Children.Add(heading);

        message = new TextBlock
        {
            Text = mode == "typewriter" ? "" : body,
            FontSize = fullscreen ? 45 : mode is "marquee" or "countdown" ? 32 : mode is "toast" or "card" ? 15 : 23,
            TextWrapping = mode == "marquee" ? TextWrapping.NoWrap : TextWrapping.Wrap,
            VerticalAlignment = VerticalAlignment.Center,
        };
        if (mode == "marquee")
        {
            track = new Canvas { ClipToBounds = true };
            message.RenderTransform = translation;
            Canvas.SetTop(message, 8);
            track.Children.Add(message);
            Grid.SetRow(track, 2);
            rows.Children.Add(track);
        }
        else
        {
            var scroller = new ScrollViewer { Content = message, VerticalScrollBarVisibility = ScrollBarVisibility.Auto };
            Grid.SetRow(scroller, 2);
            rows.Children.Add(scroller);
        }

        var footer = new DockPanel { Margin = new Thickness(0, 10, 0, 0) };
        if (!card)
        {
            var ack = new Button { Content = "已阅 / 关闭", Padding = new Thickness(12, 5, 12, 5), MinWidth = 94, MinHeight = 28 };
            ack.Click += (_, _) => finish("acknowledged");
            DockPanel.SetDock(ack, Dock.Right);
            footer.Children.Add(ack);
        }
        remaining = new TextBlock { FontSize = 12, VerticalAlignment = VerticalAlignment.Center };
        footer.Children.Add(remaining);
        Grid.SetRow(footer, 3);
        rows.Children.Add(footer);
        Content = shell;
        KeyDown += (_, e) => { if (e.Key == Key.Escape) { e.Handled = true; finish("dismissed"); } };
        refresh = new DispatcherTimer { Interval = TimeSpan.FromMilliseconds(mode is "marquee" or "typewriter" ? 33 : card ? 15000 : mode == "blink" ? 250 : 500) };
        refresh.Tick += (_, _) => Paint();
        SourceInitialized += (_, _) => Relayout();
        // WPF can apply the suggested DPI rectangle while processing the move.
        // Restore our anchor after that adjustment, using the latest monitor.
        DpiChanged += (_, _) =>
        {
            if (dpiRelayout is not { Status: DispatcherOperationStatus.Pending })
                dpiRelayout = Dispatcher.InvokeAsync(Relayout, DispatcherPriority.Loaded);
        };
        ContentRendered += (_, _) => { clock.Restart(); Paint(); refresh.Start(); };
        Closed += (_, _) => { closed = true; dpiRelayout?.Abort(); refresh.Stop(); if (!silent) finish("dismissed"); };
    }

    internal void ApplyTheme(bool dark)
    {
        var highContrast = SystemParameters.HighContrast;
        surface.Background = highContrast ? SystemColors.WindowBrush : Brush(dark ? "#172638" : "#F8FAFF");
        surface.BorderBrush = highContrast ? SystemColors.WindowTextBrush : Brush(dark ? "#334B62" : "#C9D9EE");
        Foreground = highContrast ? SystemColors.WindowTextBrush : Brush(dark ? "#EFF6FF" : "#14283F");
        pill.Background = highContrast ? SystemColors.HighlightBrush : Brush(dark ? "#233D57" : "#E4EEFF");
        ((TextBlock)pill.Child).Foreground = highContrast ? SystemColors.HighlightTextBrush : Brush(dark ? "#B4D7FF" : "#245CA5");
    }

    private static Brush Brush(string hex) => new SolidColorBrush((Color)ColorConverter.ConvertFromString(hex));

    private void Paint()
    {
        if (card)
        {
            remaining.Text = DateTime.Now.ToString("yyyy-MM-dd  HH:mm");
            return;
        }
        remaining.Text = $"{Math.Ceiling(timeLeft() / 1000d):0} 秒";
        var elapsed = clock.Elapsed.TotalSeconds;
        if (mode == "typewriter")
        {
            int chars = Math.Min(body.Length, (int)(elapsed * 25));
            if (chars > 0 && chars < body.Length && char.IsHighSurrogate(body[chars - 1]))
                chars--;
            if (message.Text.Length != chars)
                message.Text = body[..chars];
        }
        if (mode == "blink")
            message.Opacity = elapsed < 6 && (int)(elapsed / 0.6) % 2 == 0 ? 0.35 : 1;
        if (track is { ActualWidth: > 0 })
            translation.X = track.ActualWidth - elapsed * 105 % (track.ActualWidth + message.ActualWidth);
    }

    internal void Relayout()
    {
        if (closed)
            return;
        var hwnd = new WindowInteropHelper(this).Handle;
        if (hwnd == IntPtr.Zero)
            return;
        var bounds = Monitor.Bounds;
        var target = MonitorFromPoint(new PointNative { X = bounds.Left + bounds.Width / 2, Y = bounds.Top + bounds.Height / 2 }, 2);
        if (GetDpiForMonitor(target, 0, out uint dpiX, out uint dpiY) != 0)
            dpiX = dpiY = 96;
        var rect = WindowPlacement.Calculate(bounds, Monitor.WorkingArea, dpiX, dpiY, mode);
        if (rect.Width <= 0 || rect.Height <= 0)
            return;
        if (GetWindowRect(hwnd, out var current) && rect.Left == current.Left && rect.Top == current.Top &&
            rect.Right == current.Right && rect.Bottom == current.Bottom)
            return;
        // Keep the current Z order and activation state when moving an HWND.
        _ = SetWindowPos(hwnd, IntPtr.Zero, rect.X, rect.Y, rect.Width, rect.Height, 0x0014);
    }

    internal void CloseSilently()
    {
        if (closed)
            return;
        silent = true;
        Close();
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct PointNative { public int X, Y; }
    [StructLayout(LayoutKind.Sequential)]
    private struct RectNative { public int Left, Top, Right, Bottom; }
    [DllImport("user32")]
    private static extern bool GetWindowRect(IntPtr hwnd, out RectNative rect);
    [DllImport("user32")]
    private static extern IntPtr MonitorFromPoint(PointNative point, uint flags);
    [DllImport("shcore")]
    private static extern int GetDpiForMonitor(IntPtr monitor, int type, out uint x, out uint y);
    [DllImport("user32")]
    private static extern bool SetWindowPos(IntPtr hwnd, IntPtr after, int x, int y, int cx, int cy, uint flags);
}
