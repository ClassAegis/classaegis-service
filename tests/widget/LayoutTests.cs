// SPDX-License-Identifier: AGPL-3.0-only
using System.Drawing;
using ClassAegis.Widget;

static void Expect(Rectangle want, Rectangle got)
{
    if (want != got)
        throw new InvalidOperationException($"Expected {want}, got {got}");
}

var primary = new Rectangle(0, 0, 1920, 1080);
var left = new Rectangle(-2560, -220, 2560, 1440);
var workLeft = new Rectangle(-2560, -220, 2560, 1392);
var workPrimary = new Rectangle(48, 0, 1872, 1080);
Expect(new(1646, 14, 260, 148), WindowPlacement.Calculate(primary, workPrimary, 96, 96, "card"));
Expect(new(1136, 723, 756, 336), WindowPlacement.Calculate(primary, workPrimary, 192, 144, "toast"));
Expect(new(-588, 815, 567, 336), WindowPlacement.Calculate(left, workLeft, 144, 144, "toast"));
Expect(new(-1850, 106, 1140, 740), WindowPlacement.Calculate(left, workLeft, 144, 192, "normal"));
Expect(new(-588, 767, 567, 336), WindowPlacement.Calculate(left, workLeft with { Height = 1344 }, 144, 144, "toast"));
Expect(left, WindowPlacement.Calculate(left, workLeft, 192, 192, "fullscreen"));
Expect(new(1646, 14, 260, 148), WindowPlacement.Calculate(primary, Rectangle.Empty, 0, 0, "card"));
Expect(Rectangle.Empty, WindowPlacement.Calculate(Rectangle.Empty, Rectangle.Empty, 144, 192, "marquee"));
var modes = new[] { "card", "toast", "normal", "marquee", "countdown" };
foreach (var mode in modes)
foreach (uint dpi in new uint[] { 96, 144, 192 })
foreach (int width in new[] { 1, 2, 3, 16, 32, 1920 })
foreach (int height in new[] { 1, 2, 3, 16, 32, 1080 })
{
    var area = new Rectangle(-3000, -2000, width, height);
    var window = WindowPlacement.Calculate(area, area, dpi, dpi, mode);
    if (!area.Contains(window) || window.Width <= 0 || window.Height <= 0)
        throw new InvalidOperationException($"{mode} {dpi} DPI: {window} does not fit inside {area}");
}
Console.WriteLine("PASS: placement on mixed DPI, negative origins, resized work areas, fullscreen, and 540 small or full-sized areas.");

var main = new Monitor("DISPLAY2", true);
var other = new Monitor("DISPLAY1", false);
Monitor[] Select(string key, params Monitor[] screens) => DisplaySelection.Select(screens, key, s => s.Name, s => s.Primary);
if (!Select("all", other, main).SequenceEqual(new[] { main, other }) ||
    !Select("all", main, other).SequenceEqual(new[] { main, other }) ||
    !Select("primary", main with { Primary = false }, other with { Primary = true }).Select(s => s.Name).SequenceEqual(new[] { other.Name }) ||
    Select("display1", main, other).Single() != other ||
    Select("display1", main).Single() != main ||
    Select("all").Length != 0)
    throw new InvalidOperationException("Display selection did not follow topology.");
Console.WriteLine("PASS: steady order, primary switch, unplug fallback and empty topology.");
internal sealed record Monitor(string Name, bool Primary);
