import hashlib
import json
from pathlib import Path
import stat
import sys
import tarfile

MANIFEST = "kde-provider.json"

def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()

def file_entry(file, root):
    path = file.relative_to(root).as_posix()
    if file.is_symlink():
        target = file.readlink()
        if target.is_absolute() or not file.resolve().is_relative_to(root.resolve()):
            raise ValueError(f"provider symlink escapes: {path}")
        return {"type": "link", "target": str(target)}
    if file.is_file():
        return {"type": "file", "bytes": file.stat().st_size,
                "sha256": digest(file), "mode": stat.S_IMODE(file.stat().st_mode)}
    return None

def entries(root):
    result = {}
    for file in sorted(root.rglob("*")):
        value = file_entry(file, root)
        if value:
            result[file.relative_to(root).as_posix()] = value
        elif not file.is_dir():
            raise ValueError(f"unsupported provider path: {file}")
    if not result:
        raise ValueError("empty provider tree")
    return result

def verify(root, expected):
    for name, value in expected.items():
        if Path(name).is_absolute() or ".." in Path(name).parts:
            raise ValueError(f"invalid manifest path: {name}")
        if file_entry(root / name, root) != value:
            raise ValueError(f"wrong provider file: {name}")

def prepare(source, target):
    target.mkdir(exist_ok=True)
    manifest = source / MANIFEST
    expected = json.loads(manifest.read_bytes())["files"]
    root = source / "kde-install"
    if entries(root) != expected:
        raise ValueError("provider install tree differs from manifest")
    with tarfile.open(target / "archive.tar", "w") as tar:
        for path in sorted(root.iterdir()):
            tar.add(path, arcname=path.name)
    if source != target:
        (target / MANIFEST).write_bytes(manifest.read_bytes())
