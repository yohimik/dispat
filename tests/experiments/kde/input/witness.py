"""Consumer assertions over CMake, compiler dependencies and loaded ELF files."""
import json
import os
from pathlib import Path
import re
import subprocess
from build_records import generator, header_paths, library_arguments, link_commands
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

def owned_file(path, prefix, expected):
    resolved = path.resolve()
    if not resolved.is_relative_to(prefix):
        raise ValueError(f"provider file resolves outside its prefix: {path}")
    relative = resolved.relative_to(prefix).as_posix()
    file = expected.get(relative, {})
    if file.get("type") != "file" or digest(resolved) != file["sha256"]:
        raise ValueError(f"provider file hash differs: {path}")
    return {"path": str(resolved), "sha256": file["sha256"]}


def provider_headers(build, kind, env, install, expected):
    headers = {name for name in expected if name.startswith("include/")}
    evidence = {}
    for path in header_paths(build, kind, env):
        normalized = Path(os.path.normpath(path.absolute()))
        if normalized.is_relative_to(install) and normalized.relative_to(install).as_posix() in headers:
            evidence[str(normalized)] = owned_file(normalized, install, expected)
        else:
            for index, part in enumerate(normalized.parts):
                if part == "include" and "/".join(normalized.parts[index:]) in headers:
                    raise ValueError(f"compiler dependency shadows provider header: {normalized}")
    if not evidence:
        raise ValueError("compiler dependency records contain no provider header")
    return evidence


def dynamic_tags(file, tag, env):
    out = subprocess.run(["readelf", "-d", str(file)], env=env, check=True,
                         capture_output=True, text=True, timeout=30).stdout
    return set(re.findall(rf"\({tag}\).*?\[([^]]+)\]", out))


def loaded_libraries(target, env):
    loaded = subprocess.run(["ldd", str(target)], env=env, check=True,
                            capture_output=True, text=True, timeout=30)
    if "not found" in loaded.stdout:
        raise ValueError(f"unresolved runtime dependency: {target}")
    return dict(re.findall(r"^\s*(\S+)\s+=>\s+(/.*?)\s+\(0x[0-9a-f]+\)", loaded.stdout, re.MULTILINE))


def provider_links(build, kind, env, install, expected):
    library_names = {Path(name).name for name in expected if re.search(r"\.so(?:\.[^/]+)?$", name)}
    evidence = {}
    for cwd, target, arguments in link_commands(build, kind, env):
        libraries = {}
        for selected, name in library_arguments(cwd, arguments):
            if name not in library_names:
                continue
            if selected is None:
                raise ValueError(f"provider library lacks an explicit link location: {name}")
            linked = owned_file(selected, install, expected)
            sonames = dynamic_tags(linked["path"], "SONAME", env)
            if len(sonames) != 1:
                raise ValueError(f"provider library lacks one SONAME: {selected}")
            soname, = sonames
            libraries[soname] = linked
        if not libraries:
            continue
        needed = dynamic_tags(target, "NEEDED", env)
        loaded = loaded_libraries(target, env)
        resolved = {}
        for soname, linked in libraries.items():
            if soname not in needed or soname not in loaded:
                raise ValueError(f"{target} does not directly need and load {soname}")
            runtime = owned_file(Path(loaded[soname]), install, expected)
            if runtime != linked:
                raise ValueError(f"{target} resolves {soname} differently at runtime")
            resolved[soname] = {"link": linked, "runtime": runtime}
        evidence[str(target)] = resolved
    if not evidence:
        raise ValueError("link records contain no target linked to the provider")
    return evidence


def observe(provider, source, job, expected, env):
    install = (source / "_install").resolve()
    build = source / "_build"
    verify(install, expected)
    config = CONFIG[provider]
    location = verify_config_location(build / "CMakeCache.txt", config, install)
    trace = (build / "cmake-trace.log").read_text()
    if not any(contains_path(trace, install / name) and "/cmake/" in name and config in name for name in expected):
        raise ValueError(f"{config} package files not observed in CMake")
    kind = generator(build)
    evidence = {
        "method": "build-records-and-post-test-loader-probe",
        "generator": kind,
        "cmakeDirectory": str(location),
        "headers": provider_headers(build, kind, env, install, expected),
        "targets": provider_links(build, kind, env, install, expected),
    }
    (job / "witness-detail.json").write_text(json.dumps(evidence, indent=2, sort_keys=True) + "\n")
    return "post-test-probe"
