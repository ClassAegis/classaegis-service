// SPDX-License-Identifier: AGPL-3.0-only
using System;
using System.Drawing;

namespace ClassAegis.Widget;

internal static class WindowPlacement
{
    // Monitor geometry and the result are in physical pixels. The preferred size
    // is expressed in DIPs so each dimension follows the target monitor's DPI.
    internal static Rectangle Calculate(Rectangle bounds, Rectangle workingArea, uint dpiX, uint dpiY, string mode)
    {
        if (mode == "fullscreen")
            return bounds;
        var area = Rectangle.Intersect(bounds, workingArea);
        if (area.Width <= 0 || area.Height <= 0)
            area = bounds; // Work-area information can be temporarily empty.
        if (area.Width <= 0 || area.Height <= 0)
            return Rectangle.Empty;

        int Px(int dip, uint dpi) => (int)Math.Round(dip * ((dpi == 0 ? 96 : dpi) / 96d));
        int padX = Math.Min(Math.Max(4, Px(14, dpiX)), (area.Width - 1) / 2);
        int padY = Math.Min(Math.Max(4, Px(14, dpiY)), (area.Height - 1) / 2);
        int width = Math.Clamp(Px(mode is "card" ? 260 : mode is "toast" ? 378 : 760, dpiX), 1, area.Width - padX * 2);
        int height = Math.Clamp(Px(mode switch { "card" => 148, "toast" => 224, "marquee" => 228, _ => 370 }, dpiY), 1, area.Height - padY * 2);
        int x = mode is "card" or "toast" ? area.Right - width - padX : area.Left + (area.Width - width) / 2;
        int y = mode switch
        {
            "card" => area.Top + padY,
            "toast" => area.Bottom - height - padY,
            _ => area.Top + (area.Height - height) / 2,
        };
        return new Rectangle(x, y, width, height);
    }
}
