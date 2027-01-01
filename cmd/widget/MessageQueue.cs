// SPDX-License-Identifier: AGPL-3.0-only
using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text.Json;
using System.Windows.Threading;

namespace ClassAegis.Widget;

internal sealed record QueueItem(Receipt Receipt, MessageSpec? Spec, long Deadline);
internal sealed class WidgetState
{
    public List<QueueItem> Messages { get; init; } = new();
    public string Display { get; set; } = "primary";
    public string Theme { get; set; } = "system";
    public bool Card { get; set; }
}

internal sealed class MessageQueue
{
    private const int QueueLimit = 16;
    private const int HistoryLimit = 4096;
    private readonly string file;
    private readonly Action<QueueItem> present;
    private readonly Action dismiss;
    private readonly Func<string, bool> validDisplay;
    private readonly Func<long> now;
    private readonly Func<bool> hasInputDesktop;
    private readonly DispatcherTimer timer = new() { Interval = TimeSpan.FromMilliseconds(250) };
    private string? active;
    private bool stopping;
    internal WidgetState State { get; }
    internal static long Now => DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();

    internal MessageQueue(string file, Action<QueueItem> present, Action dismiss, Func<string, bool> validDisplay,
        Func<long>? clock = null, Func<bool>? hasInputDesktop = null)
    {
        this.file = file;
        this.present = present;
        this.dismiss = dismiss;
        this.validDisplay = validDisplay;
        now = clock ?? (() => Now);
        this.hasInputDesktop = hasInputDesktop ?? Program.HasInputDesktop;
        State = File.Exists(file) ? JsonSerializer.Deserialize<WidgetState>(File.ReadAllBytes(file), Protocol.Json)
            ?? throw new InvalidDataException("Widget state is empty") : new WidgetState();
        // Reserve the ID on disk before creating windows. A crash in that interval is
        // reported as interrupted; displaying it again could repeat an announcement.
        bool interrupted = false;
        for (int i = 0; i < State.Messages.Count; i++)
            if (State.Messages[i].Receipt.State is "starting" or "displayed")
            {
                Set(i, "failed");
                interrupted = true;
            }
        if (interrupted)
            Save();
        timer.Tick += (_, _) => Advance();
    }

    internal Response Handle(Request request)
    {
        if (request.Op == "ping")
            return new Response();
        if (request.Op == "list")
            return new Response(Items: State.Messages.TakeLast(50).Reverse().Select(x => x.Receipt).ToArray());
        if (request.Id is not { Length: > 0 and <= 160 } id || id.Any(char.IsControl))
            return new Response(Code: "E_PARAM", Error: "通知 ID 无效");
        int i = Find(id);
        if (request.Op is "get" or "close")
        {
            if (i < 0)
                return new Response(Code: "E_NOTIFICATION_NOT_FOUND", Error: "找不到通知");
            if (request.Op == "close" && Live(State.Messages[i].Receipt.State))
                Finish(id, "closed");
            return new Response(Item: State.Messages[i].Receipt);
        }
        if (request.Op != "show")
            return new Response(Code: "E_PARAM", Error: "未知的通知操作");
        if (i >= 0)
            return new Response(Item: State.Messages[i].Receipt);
        if (request.Spec is not { } spec || !Valid(spec))
            return new Response(Code: "E_PARAM", Error: "通知内容或参数无效");
        if (!hasInputDesktop())
            return new Response(Code: "E_NO_INTERACTIVE_DESKTOP", Error: "当前会话没有可用的交互桌面");
        if (spec.Display is { } display && !validDisplay(display))
            return new Response(Code: "E_PARAM", Error: "目标显示器不可用");
        long time = now();
        if (spec.ExpiresAt > 0 && spec.ExpiresAt <= time)
            return new Response(Code: "E_NOTIFICATION_EXPIRED", Error: "通知已过期");
        State.Messages.RemoveAll(x => !Live(x.Receipt.State) && x.Receipt.UpdatedAt < time - 7 * 86400000L);
        if (State.Messages.Count >= HistoryLimit || State.Messages.Count(x => Live(x.Receipt.State)) >= QueueLimit)
            return new Response(Code: "E_NOTIFICATION_QUEUE_FULL", Error: "通知队列或历史已满");
        long deadline = Math.Min(spec.ExpiresAt > 0 ? spec.ExpiresAt : long.MaxValue, time + 300000);
        State.Messages.Add(new QueueItem(new Receipt(id, spec.Mode, "queued", time, time, spec.TtlSeconds), spec, deadline));
        Save();
        Advance();
        return new Response(Item: State.Messages[Find(id)].Receipt);
    }

    private static bool Valid(MessageSpec s) => s.Title is not null && s.Title.Length > 0 &&
        s.Title.EnumerateRunes().Count() <= 120 && !s.Title.Contains('\0') &&
        !string.IsNullOrWhiteSpace(s.Body) && s.Body.EnumerateRunes().Count() <= 4000 && !s.Body.Contains('\0') &&
        s.TtlSeconds is >= 1 and <= 300 && s.Mode is "toast" or "normal" or "marquee" or "typewriter" or "blink" or "fullscreen" or "countdown";

    private static bool Live(string state) => state is "queued" or "starting" or "displayed";
    private int Find(string id) => State.Messages.FindIndex(x => x.Receipt.Id == id);
    private void Set(int i, string state, long? deadline = null)
    {
        var item = State.Messages[i];
        State.Messages[i] = item with
        {
            Receipt = item.Receipt with { State = state, UpdatedAt = now(), DisplayedAt = state == "displayed" ? now() : item.Receipt.DisplayedAt },
            Spec = Live(state) ? item.Spec : null,
            Deadline = deadline ?? item.Deadline,
        };
    }

    internal void Advance()
    {
        if (stopping)
            return;
        long time = now();
        bool changed = false;
        for (int i = 0; i < State.Messages.Count; i++)
            if (State.Messages[i].Receipt.State == "queued" && State.Messages[i].Deadline <= time)
            {
                Set(i, "expired");
                changed = true;
            }
        if (changed)
            Save();
        if (active is { } id && State.Messages[Find(id)].Deadline <= time)
        {
            var state = State.Messages[Find(id)].Receipt.State;
            Finish(id, state == "starting" ? "failed" : "expired");
            return;
        }
        if (active is null)
        {
            int i = State.Messages.FindIndex(x => x.Receipt.State == "queued");
            if (i < 0)
            {
                timer.Stop();
                return;
            }
            if (!hasInputDesktop())
            {
                timer.Start();
                return;
            }
            active = State.Messages[i].Receipt.Id;
            Set(i, "starting", Math.Min(State.Messages[i].Deadline, time + 5000));
            Save();
            try { present(State.Messages[i]); }
            catch { Finish(active!, "failed"); }
        }
        timer.Start();
    }

    internal bool CanPresent(string id) => active == id && State.Messages[Find(id)].Deadline > now();

    internal void Rendered(string id)
    {
        if (!CanPresent(id))
            return;
        int i = Find(id);
        if (State.Messages[i].Receipt.State != "starting")
            return;
        var item = State.Messages[i];
        var spec = item.Spec!;
        long expires = now() + spec.TtlSeconds * 1000L;
        if (spec.ExpiresAt > 0)
            expires = Math.Min(expires, spec.ExpiresAt);
        Set(i, "displayed", expires);
        Save();
    }

    internal void Finish(string id, string state)
    {
        int i = Find(id);
        if (i < 0 || !Live(State.Messages[i].Receipt.State))
            return;
        Set(i, state);
        Save();
        if (active == id)
        {
            active = null;
            dismiss();
        }
        // Defer the next Show until Closing/Closed handlers finish.
        if (!stopping)
            timer.Start();
    }

    internal long Remaining(string id)
    {
        int i = Find(id);
        if (i < 0)
            return 0;
        var item = State.Messages[i];
        return item.Receipt.State == "starting" ? item.Receipt.TtlSeconds * 1000L : Math.Max(0, item.Deadline - now());
    }

    internal void Stop()
    {
        stopping = true;
        timer.Stop();
        for (int i = 0; i < State.Messages.Count; i++)
            if (State.Messages[i].Receipt.State == "queued")
                Set(i, "closed");
        if (active is { } id)
            Finish(id, "closed");
        else
            Save();
    }

    internal void Save()
    {
        byte[] contents = JsonSerializer.SerializeToUtf8Bytes(State, Protocol.Json);
        using (var output = new FileStream(file + ".new", FileMode.Create, FileAccess.Write, FileShare.None))
        {
            output.Write(contents);
            output.Flush(true);
        }
        File.Move(file + ".new", file, overwrite: true);
    }
}
