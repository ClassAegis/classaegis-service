// SPDX-License-Identifier: AGPL-3.0-only
using System;
using System.Buffers.Binary;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Security.Principal;
using System.Text;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Win32.SafeHandles;

namespace ClassAegis.Widget;

internal sealed record MessageSpec(string Title, string Body, string Mode, int TtlSeconds, string? Display, long ExpiresAt = 0);
internal sealed record Request(string Op, string? Id, MessageSpec? Spec);
internal sealed record Receipt(string Id, string Mode, string State, long CreatedAt, long UpdatedAt, int TtlSeconds, long DisplayedAt = 0);
internal sealed record Response(Receipt? Item = null, Receipt[]? Items = null, string? Code = null, string? Error = null);

internal static class Protocol
{
    internal static readonly JsonSerializerOptions Json = new(JsonSerializerDefaults.Web) { MaxDepth = 12 };
    internal static readonly int Session = Process.GetCurrentProcess().SessionId;
    internal static readonly string Sid = WindowsIdentity.GetCurrent().User!.Value;
    private static readonly string DirectoryId = Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(
        // Keep casing rules identical to Go even for non-ASCII installation paths.
        string.Concat(Path.TrimEndingDirectorySeparator(AppContext.BaseDirectory).SelectAsciiLower()))))[..24].ToLowerInvariant();
    internal static readonly string Scope = $"{Session}.{Sid}.{DirectoryId}";
    internal static readonly string PipeName = $"ClassAegis.Widget.v1.{Scope}";

    private static char[] SelectAsciiLower(this string value)
    {
        var chars = value.ToCharArray();
        for (int i = 0; i < chars.Length; i++)
            if (chars[i] is >= 'A' and <= 'Z')
                chars[i] = (char)(chars[i] + 32);
        return chars;
    }

    internal static async Task Listen(Func<Request, CancellationToken, Task<Response>> handle, CancellationToken stopping)
    {
        // Concurrent connections are capped. Each must finish in five seconds.
        var listeners = new Task[4];
        for (int n = 0; n < listeners.Length; n++)
            listeners[n] = ListenOne(handle, stopping);
        await Task.WhenAll(listeners).ConfigureAwait(false);
    }

    private static async Task ListenOne(Func<Request, CancellationToken, Task<Response>> handle, CancellationToken stopping)
    {
        while (!stopping.IsCancellationRequested)
        {
            using var pipe = CreateLocalPipe();
            try
            {
                await pipe.WaitForConnectionAsync(stopping).ConfigureAwait(false);
                if (!GetNamedPipeClientSessionId(pipe.SafePipeHandle, out uint client) || client != Session)
                    continue;
                using var deadline = CancellationTokenSource.CreateLinkedTokenSource(stopping);
                deadline.CancelAfter(TimeSpan.FromSeconds(5));
                var header = new byte[4];
                await pipe.ReadExactlyAsync(header, deadline.Token).ConfigureAwait(false);
                int length = BinaryPrimitives.ReadInt32LittleEndian(header);
                if (length is < 1 or > 49152)
                    continue;
                var data = new byte[length];
                await pipe.ReadExactlyAsync(data, deadline.Token).ConfigureAwait(false);
                var request = JsonSerializer.Deserialize<Request>(data, Json);
                var response = request is null ? new Response(Code: "E_PARAM", Error: "缺少请求") :
                    await handle(request, deadline.Token).WaitAsync(deadline.Token).ConfigureAwait(false);
                data = JsonSerializer.SerializeToUtf8Bytes(response, Json);
                BinaryPrimitives.WriteInt32LittleEndian(header, data.Length);
                await pipe.WriteAsync(header, deadline.Token).ConfigureAwait(false);
                await pipe.WriteAsync(data, deadline.Token).ConfigureAwait(false);
            }
            catch (Exception e) when (e is IOException or OperationCanceledException or JsonException) { }
        }
    }

    private static NamedPipeServerStream CreateLocalPipe()
    {
        if (!ConvertStringSecurityDescriptorToSecurityDescriptor($"D:P(A;;GA;;;{Sid})", 1, out IntPtr sd, out _))
            throw new System.ComponentModel.Win32Exception();
        try
        {
            var sa = new SecurityAttributes { Length = Marshal.SizeOf<SecurityAttributes>(), Descriptor = sd };
            const uint duplexOverlapped = 0x40000003;
            const uint rejectRemoteClients = 8;
            var pipe = CreateNamedPipe(@"\\.\pipe\" + PipeName, duplexOverlapped, rejectRemoteClients, 4, 65536, 49152, 0, ref sa);
            if (pipe.IsInvalid)
            {
                pipe.Dispose();
                throw new System.ComponentModel.Win32Exception();
            }
            return new NamedPipeServerStream(PipeDirection.InOut, true, false, pipe);
        }
        finally { _ = LocalFree(sd); }
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct SecurityAttributes
    {
        public int Length;
        public IntPtr Descriptor;
        public int InheritHandle;
    }

    [DllImport("advapi32", CharSet = CharSet.Unicode, SetLastError = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool ConvertStringSecurityDescriptorToSecurityDescriptor(string text, uint revision, out IntPtr sd, out uint length);
    [DllImport("kernel32")]
    private static extern IntPtr LocalFree(IntPtr pointer);
    [DllImport("kernel32", CharSet = CharSet.Unicode, SetLastError = true)]
    private static extern SafePipeHandle CreateNamedPipe(string name, uint access, uint mode, uint maxInstances, uint output, uint input, uint timeout, ref SecurityAttributes sa);
    [DllImport("kernel32", SetLastError = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool GetNamedPipeClientSessionId(SafePipeHandle pipe, out uint session);
}
