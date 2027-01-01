# SPDX-License-Identifier: AGPL-3.0-only
"""Write the public peripheral manifest using the actual output files."""
import hashlib
import json
import os
from pathlib import Path

out = Path("out")
files = (
    "ClassAegisAbility.exe",
    "ClassAegisLauncher.exe",
    "ClassAegisScreen.exe",
    "ClassAegisSetup.exe",
    "ClassAegisService.exe",
    "ClassAegisWidget.exe",
    "ClassAegisWidget.dll",
    "ClassAegisWidget.deps.json",
    "ClassAegisWidget.runtimeconfig.json",
    "LICENSE",
    "AGPL-3.0-ONLY.txt",
    "COPYRIGHT",
)
data = {
    "schema": 1,
    "repository": os.environ["GITHUB_REPOSITORY"],
    "commit": os.environ["GITHUB_SHA"],
    "run_id": int(os.environ["GITHUB_RUN_ID"]),
    "platform": "windows",
    "architecture": "amd64",
    "files": {},
}
for name in files:
    path = out / name
    size = path.stat().st_size
    if not size:
        raise ValueError(f"Empty build output: {name}")
    with path.open("rb") as stream:
        digest = hashlib.file_digest(stream, "sha256").hexdigest()
    data["files"][name] = {"size": size, "sha256": digest}
(out / "manifest.json").write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8")
