# SPDX-License-Identifier: AGPL-3.0-only
param([string]$Source = (Join-Path $PSScriptRoot 'icons\icon.png'))
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Drawing
$sourcePath = (Resolve-Path -LiteralPath $Source).Path
$inputStream = [IO.File]::OpenRead($sourcePath)
try {
  $original = [Drawing.Image]::FromStream($inputStream)
  try { $image = New-Object Drawing.Bitmap($original) } finally { $original.Dispose() }
} finally { $inputStream.Dispose() }
$iconsRoot = Join-Path $PSScriptRoot 'icons'
$tauriIcons = Join-Path (Split-Path -Parent $PSScriptRoot) 'src-tauri\icons'
New-Item -ItemType Directory -Force $iconsRoot, $tauriIcons | Out-Null
$frames = @()
try {
  foreach ($size in @(16, 24, 32, 48, 64, 128, 256, 512)) {
    $bitmap = New-Object Drawing.Bitmap($size, $size, [Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $graphics = [Drawing.Graphics]::FromImage($bitmap)
    $buffer = New-Object IO.MemoryStream
    try {
      $graphics.Clear([Drawing.Color]::Transparent)
      $graphics.InterpolationMode = [Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
      $ratio = [Math]::Min($size / $image.Width, $size / $image.Height)
      $width = [int][Math]::Max(1, [Math]::Round($image.Width * $ratio))
      $height = [int][Math]::Max(1, [Math]::Round($image.Height * $ratio))
      $graphics.DrawImage($image, [int](($size - $width) / 2), [int](($size - $height) / 2), $width, $height)
      $bitmap.Save($buffer, [Drawing.Imaging.ImageFormat]::Png)
      $bytes = $buffer.ToArray()
      [IO.File]::WriteAllBytes((Join-Path $iconsRoot ('{0}x{0}.png' -f $size)), $bytes)
      if ($size -eq 512) { [IO.File]::WriteAllBytes((Join-Path $iconsRoot 'icon.png'), $bytes) }
      if ($size -le 256) { $frames += [pscustomobject]@{ Size = $size; Bytes = $bytes } }
    } finally { $graphics.Dispose(); $bitmap.Dispose(); $buffer.Dispose() }
  }
} finally { $image.Dispose() }
$icoStream = New-Object IO.MemoryStream
$writer = New-Object IO.BinaryWriter($icoStream)
try {
  $writer.Write([uint16]0); $writer.Write([uint16]1); $writer.Write([uint16]$frames.Count)
  $offset = 6 + 16 * $frames.Count
  foreach ($frame in $frames) {
    $dimension = [byte]($frame.Size % 256)
    $writer.Write($dimension); $writer.Write($dimension)
    $writer.Write([byte]0); $writer.Write([byte]0)
    $writer.Write([uint16]1); $writer.Write([uint16]32)
    $writer.Write([uint32]$frame.Bytes.Length); $writer.Write([uint32]$offset)
    $offset += $frame.Bytes.Length
  }
  foreach ($frame in $frames) { $writer.Write([byte[]]$frame.Bytes) }
  $writer.Flush()
  [IO.File]::WriteAllBytes((Join-Path $PSScriptRoot 'icon.ico'), $icoStream.ToArray())
  [IO.File]::WriteAllBytes((Join-Path $tauriIcons 'icon.ico'), $icoStream.ToArray())
} finally { $writer.Dispose(); $icoStream.Dispose() }
Write-Output 'Generated installer/application ICO and tray PNG icons. Rebuild the installer to apply.'
