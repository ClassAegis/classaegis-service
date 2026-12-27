# SPDX-License-Identifier: AGPL-3.0-only
# ClassAegis implementation, inspired by remote-control-platform's display modes.
# Message data comes from base64 JSON on stdin; no text is evaluated as code/XAML.
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName PresentationFramework
Add-Type -AssemblyName PresentationCore
$encoded = [Console]::ReadLine()
$data = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($encoded)) | ConvertFrom-Json
$window = New-Object Windows.Window
$window.Title = 'ClassAegis - ' + $data.title
$window.Topmost = $true
$window.ShowActivated = $false
$window.WindowStyle = 'None'
$window.ResizeMode = 'NoResize'
$window.Background = '#142538'
$window.Foreground = 'White'
$window.WindowStartupLocation = 'CenterScreen'
$window.Width = [Math]::Min(900, [Windows.SystemParameters]::WorkArea.Width - 32)
$window.Height = [Math]::Min(400, [Windows.SystemParameters]::WorkArea.Height - 32)
if ($data.mode -eq 'fullscreen') {
  $window.WindowStartupLocation = 'Manual'
  $window.Left = 0; $window.Top = 0
  $window.Width = [Windows.SystemParameters]::PrimaryScreenWidth
  $window.Height = [Windows.SystemParameters]::PrimaryScreenHeight
}
if ($data.mode -eq 'marquee') { $window.Height = 220 }
$grid = New-Object Windows.Controls.Grid
$grid.Margin = '24'
foreach ($height in @('Auto','*','Auto')) { $row = New-Object Windows.Controls.RowDefinition; $row.Height = $height; [void]$grid.RowDefinitions.Add($row) }
$heading = New-Object Windows.Controls.TextBlock
$heading.Text = $data.title
$heading.FontSize = 22
$heading.FontWeight = 'SemiBold'
$heading.Margin = '0,0,0,16'
[void]$grid.Children.Add($heading)
$scroller = New-Object Windows.Controls.ScrollViewer
[Windows.Controls.Grid]::SetRow($scroller,1)
$scroller.VerticalScrollBarVisibility = 'Auto'
$message = New-Object Windows.Controls.TextBlock
$message.Text = $data.body
$message.FontSize = 30
$message.TextWrapping = 'Wrap'
$message.VerticalAlignment = 'Center'
$scroller.Content = $message
[void]$grid.Children.Add($scroller)
$footer = New-Object Windows.Controls.StackPanel
[Windows.Controls.Grid]::SetRow($footer,2)
$footer.Orientation = 'Horizontal'
$footer.HorizontalAlignment = 'Right'
$remaining = New-Object Windows.Controls.TextBlock
$remaining.Margin = '0,16,20,0'
[void]$footer.Children.Add($remaining)
$close = New-Object Windows.Controls.Button
$close.Content = '  已阅 / 关闭  '
$close.Margin = '0,12,0,0'
$close.Padding = '12,6'
$close.Add_Click({ [Console]::WriteLine('ACKNOWLEDGED'); [Console]::Out.Flush(); $window.Close() })
[void]$footer.Children.Add($close)
[void]$grid.Children.Add($footer)
$window.Content = $grid
$clock = [Diagnostics.Stopwatch]::StartNew()
$script:rendered = $false
$timer = New-Object Windows.Threading.DispatcherTimer
$timer.Interval = [TimeSpan]::FromMilliseconds(40)
$timer.Add_Tick({
  $seconds = [Math]::Max(0, [Math]::Ceiling($data.ttlSeconds - $clock.Elapsed.TotalSeconds))
  $remaining.Text = [string]$seconds + ' s'
  if ($clock.Elapsed.TotalSeconds -ge $data.ttlSeconds) { [Console]::WriteLine('EXPIRED'); [Console]::Out.Flush(); $window.Close(); return }
  if ($data.mode -eq 'typewriter') {
    $length = [Math]::Min($data.body.Length, [int]($clock.Elapsed.TotalMilliseconds / 40))
    if ($length -gt 0 -and $length -lt $data.body.Length -and [char]::IsHighSurrogate($data.body[$length-1])) { $length-- }
    $message.Text = $data.body.Substring(0,$length)
  }
  if ($data.mode -eq 'blink') { $message.Opacity = if ($clock.Elapsed.TotalSeconds -lt 6 -and ([int]($clock.Elapsed.TotalMilliseconds / 600) % 2 -eq 0)) {0.25} else {1} }
  if ($data.mode -eq 'marquee') {
    $travel = $scroller.ActualWidth + $message.ActualWidth
    if ($travel -gt 0) { $message.RenderTransform = [Windows.Media.TranslateTransform]::new(($scroller.ActualWidth - (($clock.Elapsed.TotalSeconds * 100) % $travel)),0) }
  }
})
if ($data.mode -eq 'typewriter') { $message.Text = '' }
if ($data.mode -eq 'marquee') { $message.TextWrapping = 'NoWrap'; $scroller.HorizontalScrollBarVisibility = 'Hidden'; $scroller.VerticalScrollBarVisibility = 'Disabled'; $scroller.ClipToBounds = $true }
$window.Add_ContentRendered({ if (-not $script:rendered) { $script:rendered=$true; $clock.Restart(); $timer.Start(); [Console]::WriteLine('READY'); [Console]::Out.Flush() } })
$window.Add_KeyDown({ param($sender,$event) if ($event.Key -eq 'Escape') { [Console]::WriteLine('DISMISSED'); [Console]::Out.Flush(); $window.Close() } })
$window.Add_Closed({ $timer.Stop() })
[void]$window.ShowDialog()
