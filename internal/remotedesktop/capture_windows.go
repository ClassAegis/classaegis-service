// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package remotedesktop

import (
	"encoding/base64"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

var ErrUnsupported = fmt.Errorf("desktop capture is unavailable")

type WindowsCapturer struct{}

func NewCapturer() *WindowsCapturer { return &WindowsCapturer{} }

func (c *WindowsCapturer) Capture(width, quality int) ([]byte, image.Point, error) {
	if width < 320 || width > 1920 || quality < 20 || quality > 90 {
		return nil, image.Point{}, fmt.Errorf("invalid capture settings")
	}
	dir := filepath.Join(os.TempDir(), "classaegis-screen")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, image.Point{}, err
	}
	path := filepath.Join(dir, fmt.Sprintf("frame-%d.jpg", time.Now().UnixNano()))
	defer os.Remove(path)

	// PowerShell is used here as a dependency-free first local implementation.
	// It runs in the current interactive session and never opens a network socket.
	script := `Add-Type -AssemblyName System.Drawing; Add-Type -AssemblyName System.Windows.Forms; $b=[System.Windows.Forms.Screen]::PrimaryScreen.Bounds; $src=New-Object System.Drawing.Bitmap($b.Width,$b.Height); $g=[System.Drawing.Graphics]::FromImage($src); $g.CopyFromScreen($b.Left,$b.Top,0,0,$src.Size); $ow=WIDTH; $oh=[Math]::Max(1,[int]($b.Height*$ow/$b.Width)); $dst=New-Object System.Drawing.Bitmap($ow,$oh); $d=[System.Drawing.Graphics]::FromImage($dst); $d.InterpolationMode=[System.Drawing.Drawing2D.InterpolationMode]::HighQualityBilinear; $d.DrawImage($src,0,0,$ow,$oh); $enc=[System.Drawing.Imaging.ImageCodecInfo]::GetImageEncoders() | Where-Object {$_.MimeType -eq 'image/jpeg'} | Select-Object -First 1; $ep=New-Object System.Drawing.Imaging.EncoderParameters(1); $ep.Param[0]=New-Object System.Drawing.Imaging.EncoderParameter([System.Drawing.Imaging.Encoder]::Quality,[long]QUALITY); $dst.Save('OUTPATH',$enc,$ep); $d.Dispose();$dst.Dispose();$g.Dispose();$src.Dispose()`
	script = strings.ReplaceAll(script, "WIDTH", fmt.Sprint(width))
	script = strings.ReplaceAll(script, "QUALITY", fmt.Sprint(quality))
	script = strings.ReplaceAll(script, "OUTPATH", "'"+strings.ReplaceAll(path, "'", "''")+"'")
	encoded := base64.StdEncoding.EncodeToString(utf16LE(script))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encoded)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, image.Point{}, fmt.Errorf("capture failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, image.Point{}, err
	}
	return data, image.Point{X: width}, nil
}

func utf16LE(s string) []byte {
	u, _ := windows.UTF16FromString(s)
	b := make([]byte, len(u)*2)
	for i, v := range u {
		b[2*i], b[2*i+1] = byte(v), byte(v>>8)
	}
	return b
}
