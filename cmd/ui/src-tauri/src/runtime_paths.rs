// SPDX-License-Identifier: AGPL-3.0-only
use std::{ffi::OsStr, io, path::{Path, PathBuf}};

// Tauri's PathResolver::executable_dir is the user's executable directory
// (unsupported on Windows), not the directory containing this application.
pub(crate) fn executable_dir() -> io::Result<PathBuf> {
    std::env::current_exe()?.parent().map(Path::to_path_buf)
        .ok_or_else(|| io::Error::new(io::ErrorKind::NotFound, "application directory is missing"))
}

pub(crate) fn config_file(root: &Path, override_path: Option<&OsStr>) -> PathBuf {
    override_path.filter(|value| !value.is_empty()).map(PathBuf::from)
        .unwrap_or_else(|| root.join("conf").join("config.toml"))
}

pub(crate) fn config_path() -> Result<PathBuf, String> {
    let root = executable_dir().map_err(|error| format!("无法定位程序目录：{error}"))?;
    Ok(config_file(&root, std::env::var_os("OCM_CONFIG").as_deref()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn current_executable_directory_is_available_on_windows() {
        let root = executable_dir().unwrap();
        assert!(root.is_absolute());
        assert!(root.is_dir());
        assert_eq!(root, std::env::current_exe().unwrap().parent().unwrap());
    }

    #[test]
    fn installed_config_uses_executable_directory_and_keeps_missing_path_visible() {
        let root = std::env::temp_dir().join(format!("Class Aegis 中文-{}", std::process::id()));
        let expected = root.join("conf").join("config.toml");
        assert_eq!(config_file(&root, None), expected);
        assert_eq!(config_file(&root, Some(OsStr::new(""))), expected);
        std::fs::create_dir_all(expected.parent().unwrap()).unwrap();
        std::fs::write(&expected, "[agent]\nipc_token='test-only'\n").unwrap();
        assert!(std::fs::read_to_string(config_file(&root, None)).unwrap().contains("test-only"));
        std::fs::remove_file(&expected).unwrap();
        std::fs::remove_dir(expected.parent().unwrap()).unwrap();
        std::fs::remove_dir(&root).unwrap();
        assert_eq!(config_file(&root, None), expected);
    }

    #[test]
    fn explicit_deployment_config_is_preserved() {
        let root = Path::new("unused-install-root");
        let custom = Path::new("custom-deployment").join("config.toml");
        assert_eq!(config_file(root, Some(custom.as_os_str())), custom);
    }
}
