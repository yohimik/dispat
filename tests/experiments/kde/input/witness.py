"""Consumer assertions over CMake, compiler dependencies and loaded ELF files."""
import json
from pathlib import Path
import re
import subprocess
from provider import digest, verify

CONFIG = {"ktexteditor": "KF6TextEditor", "libkdegames": "KDEGames6"}

def contains_path(text, path):
    return re.search(r"(?<![\w/.-])" + re.escape(str(path)) + r"(?![\w/.-])", text) is not None

class ProviderPrefixMismatch(ValueError):
    def __init__(self, config, selected):
        self.selected = selected
        super().__init__(f"{config} resolved outside the provider prefix: {selected}")

def verify_config_location(cache, config, prefix):
    match = re.search(rf"^{re.escape(config)}_DIR:[^=]*=(.+)$", cache.read_text(), re.MULTILINE)
    if not match or not Path(match[1]).is_absolute():
        raise ValueError(f"{config} did not resolve to an absolute package directory")
    selected = Path(match[1]).resolve()
    if not selected.is_relative_to(prefix.resolve()):
        raise ProviderPrefixMismatch(config, selected)
    return selected

def observe(provider, source, job, expected, env, cache):
    install = source / "_install"
    build = source / "_build"
    verify(install, expected)
    config = CONFIG[provider]
    verify_config_location(build / "CMakeCache.txt", config, install)
    trace = (build / "cmake-trace.log").read_text()
    if not any(contains_path(trace, install / name) and "/cmake/" in name and config in name for name in expected):
        raise ValueError(f"{config} package files not observed in CMake")
    headers = [name for name in expected if name.startswith("include/")]
    libraries = [name for name in expected if ".so" in Path(name).name]
    deps = [p.read_text(errors="replace") for p in build.rglob("*.d")]
    if not any(contains_path(item, install / name) for item in deps for name in headers):
        raise ValueError(f"compiler dependency files do not identify a {provider} header")
    if cache == "clean" and not read_seen(job, install, headers, r"(?:^|/)(?:cc1plus|cc1|clang(?:-[0-9]+)?)$"):
        raise ValueError(f"compiler did not open a {provider} header")
    if not read_seen(job, install, libraries, r"(?:^|[-/])(?:ld(?:\.bfd|\.gold|\.lld)?|lld)$"):
        raise ValueError(f"linker did not read a {provider} library")
    library_paths = {str((install / name).resolve()) for name in libraries}
    for candidate in sorted(build.rglob("*")):
        if "CMakeFiles" in candidate.relative_to(build).parts or not candidate.is_file() or not candidate.stat().st_mode & 0o111:
            continue
        with candidate.open("rb") as stream:
            if stream.read(4) != b"\x7fELF":
                continue
        loaded = subprocess.run(["ldd", str(candidate)], env=env, capture_output=True, text=True, timeout=30)
        if loaded.returncode or "not found" in loaded.stdout:
            continue
        for _, location in re.findall(r"([^\s]+)\s+=>\s+(/[^\s]+)", loaded.stdout):
            if str(Path(location).resolve()) in library_paths:
                verify(install, expected)
                return "post-test-probe"
    raise ValueError(f"no built dependant resolved the {provider} runtime library")

def read_seen(job, install, paths, executable):
    for trace in job.glob("strace.*"):
        linker = False
        for line in trace.read_text(errors="replace").splitlines():
            if line.startswith("execve(") and line.endswith("= 0"):
                binary = re.search(r'^execve\("([^"]+)"', line)
                linker = bool(binary and re.search(executable, binary[1]))
            if linker and line.startswith(("open(", "openat(")) and re.search(r"= [0-9]+$", line):
                if any(f'"{install / name}"' in line for name in paths):
                    return True
    return False
