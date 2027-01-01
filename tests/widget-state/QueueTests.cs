// SPDX-License-Identifier: AGPL-3.0-only
using System;
using System.IO;

namespace ClassAegis.Widget;

internal static class QueueTests
{
    private static void Expect<T>(T want, T got)
    {
        if (!Equals(want, got))
            throw new InvalidOperationException($"Expected {want}, got {got}");
    }

    [STAThread]
    private static void Main()
    {
        using var root = new TemporaryState();
        long time = 100_000;
        bool desktop = false;
        int present = 0;
        int dismiss = 0;
        var queue = new MessageQueue(root.File, _ => present++, () => dismiss++, _ => true, () => time, () => desktop);
        var spec = new MessageSpec("测试", "多屏变化", "toast", 10, "primary");
        Receipt Get(string id) => queue.Handle(new Request("get", id, null)).Item!;
        Response Show(string id, MessageSpec? input = null) => queue.Handle(new Request("show", id, input ?? spec));

        Expect("E_NO_INTERACTIVE_DESKTOP", Show("unavailable").Code);
        Expect(0, queue.State.Messages.Count);
        desktop = true;

        Expect("starting", Show("restore").Item!.State);
        Expect(1, present);
        time += 4_000;
        Expect(true, queue.CanPresent("restore"));
        queue.Rendered("restore");
        Expect("displayed", Get("restore").State);
        var displayedAt = Get("restore").DisplayedAt;
        time += 200;
        // A replacement window after hot-plug must keep the original TTL and displayed event.
        Expect(true, queue.CanPresent("restore"));
        queue.Rendered("restore");
        Expect(displayedAt, Show("restore").Item!.DisplayedAt);
        Expect(9_800L, queue.Remaining("restore"));
        Expect(1, present);

        queue.Finish("restore", "dismissed");
        Expect("dismissed", Get("restore").State);
        Expect(1, dismiss);
        Expect(false, queue.CanPresent("restore"));
        queue.Rendered("restore");
        Expect("dismissed", Get("restore").State);

        Expect("starting", Show("deadline").Item!.State);
        time += 5_000;
        Expect(false, queue.CanPresent("deadline"));
        queue.Rendered("deadline");
        Expect(0L, Get("deadline").DisplayedAt);
        queue.Advance();
        Expect("failed", Get("deadline").State);
        Expect(2, dismiss);

        Expect("starting", Show("expires", spec with { ExpiresAt = time + 2_000 }).Item!.State);
        queue.Rendered("expires");
        time += 2_000;
        Expect(false, queue.CanPresent("expires"));
        queue.Advance();
        Expect("expired", Get("expires").State);
        Expect(3, dismiss);

        var reopened = new MessageQueue(root.File, _ => throw new InvalidOperationException(), () => { }, _ => true, () => time, () => desktop);
        Expect("dismissed", reopened.Handle(new Request("show", "restore", spec)).Item!.State);
        Expect("failed", reopened.Handle(new Request("show", "deadline", spec)).Item!.State);
        Expect("expired", reopened.Handle(new Request("show", "expires", spec)).Item!.State);
        Expect(3, present);

        Expect("starting", Show("before-lock").Item!.State);
        Expect("queued", Show("wait-for-desktop").Item!.State);
        desktop = false;
        queue.Finish("before-lock", "dismissed");
        queue.Advance();
        Expect("queued", Get("wait-for-desktop").State);
        Expect(4, present);
        desktop = true;
        queue.Advance();
        Expect("starting", Get("wait-for-desktop").State);
        Expect(5, present);
        queue.Stop();
        reopened.Stop();
        Console.WriteLine("PASS: unavailable desktop and reconnect, topology recovery inside deadline, duplicate render, timeout, expiry and persistent state.");
    }

    private sealed class TemporaryState : IDisposable
    {
        private readonly DirectoryInfo root = Directory.CreateTempSubdirectory("classaegis-widget-queue-");
        internal string File => Path.Combine(root.FullName, "notifications.json");
        public void Dispose() => root.Delete(recursive: true);
    }
}
