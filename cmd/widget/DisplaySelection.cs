// SPDX-License-Identifier: AGPL-3.0-only
using System;
using System.Linq;

namespace ClassAegis.Widget;

internal static class DisplaySelection
{
    internal static T[] Select<T>(T[] displays, string name, Func<T, string> key, Func<T, bool> primary) where T : class
    {
        var ordered = displays.OrderByDescending(primary).ThenBy(key, StringComparer.OrdinalIgnoreCase);
        if (name == "all")
            return ordered.ToArray();

        var target = name == "primary" ? null : displays.FirstOrDefault(
            display => string.Equals(name, key(display), StringComparison.OrdinalIgnoreCase));
        target ??= ordered.FirstOrDefault();
        return target is null ? Array.Empty<T>() : new[] { target };
    }
}
