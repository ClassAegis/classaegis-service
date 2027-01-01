// SPDX-License-Identifier: AGPL-3.0-only
use serde_json::Value;
use std::{
    future::{poll_fn, Future},
    io,
    os::windows::io::{FromRawHandle, IntoRawHandle, OwnedHandle},
    pin::{pin, Pin},
    ptr::{null, null_mut},
    task::Poll,
    time::Duration,
};
use tokio::{
    io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader},
    net::windows::named_pipe::NamedPipeClient,
    sync::oneshot,
    time::{sleep, timeout},
};
use windows_sys::Win32::{
    Foundation::{LocalFree, ERROR_PIPE_BUSY, HANDLE, INVALID_HANDLE_VALUE},
    Security::{
        Authorization::{ConvertStringSidToSidW, GetSecurityInfo, SE_FILE_OBJECT},
        EqualSid, GetTokenInformation, TokenUser, OWNER_SECURITY_INFORMATION, TOKEN_QUERY,
        TOKEN_USER,
    },
    Storage::FileSystem::{
        CreateFileW, FILE_FLAG_OVERLAPPED, FILE_READ_ATTRIBUTES, FILE_READ_DATA, FILE_WRITE_DATA,
        OPEN_EXISTING, READ_CONTROL, SECURITY_IDENTIFICATION, SECURITY_SQOS_PRESENT, SYNCHRONIZE,
    },
    System::Threading::{GetCurrentProcess, OpenProcessToken},
};

const PIPE: &str = r"\\.\pipe\ClassAegis.Core.Status.v1";
const SERVICE_SID: &str = "S-1-5-80-4050093494-510516246-2702723982-3976995981-3254762198";

fn wide(value: &str) -> Vec<u16> {
    value.encode_utf16().chain([0]).collect()
}

fn open_pipe() -> io::Result<OwnedHandle> {
    let path = wide(PIPE);
    // Use data rights, not GENERIC_WRITE (which includes create-pipe-instance).
    let access =
        READ_CONTROL | SYNCHRONIZE | FILE_READ_ATTRIBUTES | FILE_READ_DATA | FILE_WRITE_DATA;
    let handle = unsafe {
        CreateFileW(
            path.as_ptr(),
            access,
            0,
            null(),
            OPEN_EXISTING,
            FILE_FLAG_OVERLAPPED | SECURITY_SQOS_PRESENT | SECURITY_IDENTIFICATION,
            null_mut(),
        )
    };
    if handle == INVALID_HANDLE_VALUE {
        return Err(io::Error::last_os_error());
    }
    Ok(unsafe { OwnedHandle::from_raw_handle(handle) })
}

fn trusted_owner(pipe: HANDLE) -> bool {
    unsafe {
        let (mut owner, mut desc) = (null_mut(), null_mut());
        if GetSecurityInfo(
            pipe,
            SE_FILE_OBJECT,
            OWNER_SECURITY_INFORMATION,
            &mut owner,
            null_mut(),
            null_mut(),
            null_mut(),
            &mut desc,
        ) != 0
        {
            return false;
        }
        let mut service = null_mut();
        let service_owner = ConvertStringSidToSidW(wide(SERVICE_SID).as_ptr(), &mut service) != 0
            && !owner.is_null()
            && EqualSid(owner, service) != 0;
        if !service.is_null() {
            LocalFree(service);
        }
        let trusted = !owner.is_null() && (service_owner || current_user_is(owner));
        LocalFree(desc);
        trusted
    }
}

unsafe fn current_user_is(owner: *mut std::ffi::c_void) -> bool {
    let mut token = null_mut();
    if OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &mut token) == 0 {
        return false;
    }
    let _token = OwnedHandle::from_raw_handle(token);
    let mut size = 0_u32;
    GetTokenInformation(token, TokenUser, null_mut(), 0, &mut size);
    if size < std::mem::size_of::<TOKEN_USER>() as u32 || size > 8192 {
        return false;
    }
    let mut data = vec![0_usize; (size as usize).div_ceil(std::mem::size_of::<usize>())];
    if GetTokenInformation(token, TokenUser, data.as_mut_ptr().cast(), size, &mut size) == 0 {
        return false;
    }
    EqualSid(owner, (*data.as_ptr().cast::<TOKEN_USER>()).User.Sid) != 0
}

async fn exchange(payload: Value) -> Result<Value, String> {
    let handle = loop {
        match open_pipe() {
            Ok(handle) => break handle,
            Err(e) if e.raw_os_error() == Some(ERROR_PIPE_BUSY as i32) => {
                sleep(Duration::from_millis(40)).await
            }
            Err(_) => return Err("私有 Core 不可达，请检查核心服务".into()),
        }
    };
    use std::os::windows::io::AsRawHandle;
    if !trusted_owner(handle.as_raw_handle()) {
        return Err("私有 Core 管道身份无法确认".into());
    }
    let mut pipe = unsafe { NamedPipeClient::from_raw_handle(handle.into_raw_handle()) }
        .map_err(|_| "无法开启私有 Core 状态管道")?;
    let mut data = payload.to_string().into_bytes();
    data.push(b'\n');
    pipe.write_all(&data)
        .await
        .map_err(|_| "无法发送本机状态请求")?;
    let mut line = Vec::new();
    BufReader::new(pipe.take(65_537))
        .read_until(b'\n', &mut line)
        .await
        .map_err(|_| "无法读取本机状态")?;
    if line.len() > 65_536 || line.last() != Some(&b'\n') {
        return Err("私有 Core 状态响应不完整".into());
    }
    let reply: Value = serde_json::from_slice(&line).map_err(|_| "私有 Core 状态格式错误")?;
    match reply.get("code").and_then(Value::as_u64) {
        Some(200) => reply
            .get("data")
            .cloned()
            .ok_or_else(|| "私有 Core 没有返回状态".into()),
        Some(403) => Err("私有 Core 本机认证失败，请检查当前登录会话和配置".into()),
        _ => Err("私有 Core 无法提供请求的状态".into()),
    }
}

pub async fn request(
    payload: Value,
    mut cancelled: Option<oneshot::Receiver<()>>,
) -> Result<Value, String> {
    let mut request = pin!(timeout(Duration::from_secs(7), exchange(payload)));
    poll_fn(|cx| {
        if let Some(stop) = &mut cancelled {
            if Pin::new(stop).poll(cx).is_ready() {
                return Poll::Ready(Err("窗口已暂停同步".into()));
            }
        }
        request
            .as_mut()
            .poll(cx)
            .map(|value| value.unwrap_or_else(|_| Err("私有 Core 状态请求超时".into())))
    })
    .await
}
