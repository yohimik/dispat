#!/usr/bin/env python3
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
from urllib.parse import quote
from urllib.request import build_opener, HTTPRedirectHandler, ProxyHandler
import yaml
from vm_image import SMALL_LOCK_SHA256, load as load_vm_image

API = "https://invent.kde.org/api/v4/projects/25919"
ROWS = {"small": ("libkdegames", "kmines", "kfourinline"),
        "large": ("ktexteditor", "kate", "kdevelop")}

class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None

HTTP = build_opener(ProxyHandler({}), NoRedirect())

def digest(path):
    with path.open("rb") as src:
        return hashlib.file_digest(src, "sha256").hexdigest()

def read_json(path):
    return json.loads(path.read_bytes())

def write_json(path, data):
    stage = path.with_suffix(".tmp")
    stage.write_text(json.dumps(data, indent=2, sort_keys=True) + "\n")
    stage.replace(path)

def download(url, path):
    receipt = path.with_name(path.name + ".receipt")
    if path.exists():
        if not receipt.exists():
            raise ValueError(f"cached input has no acquisition receipt: {path.name}")
        record = read_json(receipt)
        if record != {"url": url, "bytes": path.stat().st_size, "sha256": digest(path)}:
            raise ValueError(f"cached input differs from acquisition receipt: {path.name}")
        return record
    if not path.exists():
        stage = path.with_suffix(".part")
        with HTTP.open(url, timeout=180) as response, stage.open("wb") as dst:
            checksum = response.headers.get("X-Checksum-Sha256")
            length = response.headers.get("Content-Length")
            shutil.copyfileobj(response, dst)
        if (checksum and checksum.lower() != digest(stage)) or (length and int(length) != stage.stat().st_size):
            raise ValueError(f"checksum or length mismatch: {url}")
        stage.replace(path)
    record = {"url": url, "bytes": path.stat().st_size, "sha256": digest(path)}
    write_json(receipt, record)
    return record

def main(inputs, row):
    if digest(inputs / "lock-small.json") != SMALL_LOCK_SHA256:
        raise ValueError("original small archive lock bytes changed")
    image = load_vm_image(inputs) if row == "large" else None
    lock_path = inputs / f"lock-{row}.json"
    if lock_path.exists():
        locked = read_json(lock_path)
        if image is not None and locked["image"] != image:
            raise ValueError("existing large archive lock differs from the VM image receipt")
        objects = [("project.json", locked["project"])]
        objects.extend((f"page-{index}.json", entry) for index, entry in enumerate(locked["catalogue"], 1))
        for key, record in locked["archives"].items():
            objects.extend((f"{key}/{file}", record[file]) for file in ("metadata.json", "archive.tar"))
        for name, entry in objects:
            path = inputs / "mirror" / name
            if path.stat().st_size != entry["bytes"] or digest(path) != entry["sha256"]:
                raise ValueError(f"existing locked file changed: {name}")
        print(f"Verified existing archive lock for {row}")
        return
    repo = inputs / "ci-utilities"
    sys.path.insert(0, str(repo))
    os.environ["CI_COMMIT_REF_PROTECTED"] = "true"
    from components import CommonUtils, Dependencies, Package, PlatformFlavor

    script = Path(__file__).parent
    pins = [line.split("\t") for line in (script / "pins.tsv").read_text().splitlines()]
    sources = {}
    for name, upstream, _, revision, branch in pins:
        directory = repo if name == "ci-utilities" else repo / name if name == "repo-metadata" else inputs / "sources" / name
        cmd = ["git", "-c", "safe.directory=" + str(directory), "-C", directory]
        head, tree = subprocess.check_output(cmd + ["rev-parse", "HEAD", "HEAD^{tree}"], text=True).splitlines()
        if head != revision:
            raise ValueError(f"wrong revision for {name}")
        sources[name] = dict(revision=revision, branch=branch, tree=tree, url=f"https://invent.kde.org/{upstream}.git")
    data = {"image": image, "sources": sources,
            "catalogue": [], "archives": {}, "jobs": {}}
    mirror = inputs / "mirror"
    mirror.mkdir(exist_ok=True)
    data["project"] = download(API, mirror / "project.json")
    catalogue = {}
    for page in range(1, 101):
        file = mirror / f"page-{page}.json"
        data["catalogue"].append(download(f"{API}/packages?package_type=generic&per_page=100&page={page}", file))
        entries = read_json(file)
        for item in entries:
            name, version = item["name"], item["version"]
            branch, stamp = version.rsplit("-", 1)
            catalogue.setdefault((name, branch), []).append((int(stamp), version))
        if len(entries) < 100:
            break
    else:
        raise ValueError("catalogue exceeded page budget")
    class Registry(Package.Registry):
        def __init__(self):
            self.provider = None

        def retrieve(self, name, branch):
            if name == self.provider:
                metadata = data["jobs"][name]["providerMetadata"]
                if metadata["branch"] != branch:
                    raise ValueError(f"competing provider branch: {name} {branch}")
                return None, metadata
            stamp, version = max(catalogue.get((name, self._normaliseBranchName(branch)), []), default=(None, None))
            if not version:
                raise ValueError(f"missing archive: {name} {branch}")
            key = name + "/" + version
            prefix = f"{API}/packages/generic/{quote(name, safe='')}/{quote(version, safe='')}"
            dst = mirror / key
            dst.mkdir(parents=True, exist_ok=True)
            meta = dst / "metadata.json"
            archive = dst / "archive.tar"
            if key not in data["archives"]:
                meta_info = download(prefix + "/metadata.json", meta)
                parsed = read_json(meta)
                if (parsed["identifier"], parsed["branch"], parsed["version"], parsed["timestamp"]) != (name, branch, version, stamp):
                    raise ValueError(f"archive metadata disagrees: {key}")
                info = download(prefix + "/archive.tar", archive)
                with tarfile.open(archive) as tar:
                    for entry in tar:
                        filtered = tarfile.data_filter(entry, "/tmp/dispat-kde-archive-validation")
                        original = Path(entry.name)
                        if original.is_absolute() or ".." in original.parts or filtered.name != entry.name:
                            raise ValueError(f"unsafe tar path: {key}/{entry.name}")
                        if entry.issym() and Path(entry.linkname).is_absolute():
                            raise ValueError(f"absolute tar symlink: {key}/{entry.name}")
                        if not (entry.isfile() or entry.isdir() or entry.issym() or entry.islnk()):
                            raise ValueError(f"unsupported tar entry: {key}/{entry.name}")
                data["archives"][key] = {"metadata.json": meta_info, "archive.tar": info, "revision": parsed["gitRevision"], "branch": branch}
            return archive, read_json(meta)

    resolver = Dependencies.Resolver(str(repo / "repo-metadata/projects-invent"),
                                     str(repo / "repo-metadata/branch-rules.yml"),
                                     PlatformFlavor.PlatformFlavor("Linux/Qt6/Shared"))
    registry = Registry()
    provider = ROWS[row][0]
    for name in ROWS[row]:
        settings = yaml.safe_load((repo / "config/global.yml").read_bytes())
        for file in (inputs / "sources" / name / ".kde-ci.yml", repo / "config" / f"{name}.yml"):
            if file.exists():
                CommonUtils.recursiveUpdate(settings, yaml.safe_load(file.read_bytes()))
        pin = sources[name]
        branch = pin["branch"]
        build = resolver.resolve(settings["Dependencies"], branch)
        runtime = resolver.resolve(settings["RuntimeDependencies"], branch)
        registry.provider = provider if name != provider else None
        packages = registry.retrieveDependencies(build)
        runtime_packages = registry.retrieveDependencies(runtime, dependenciesToIgnore=[name], runtime=True)
        if registry.provider:
            provider_branch = sources[provider]["branch"]
            requirements = [build, runtime]
            requirements.extend(meta["dependencies"] for _, meta in packages + runtime_packages)
            requirements.extend(meta.get("runtime-dependencies", {}) for _, meta in runtime_packages)
            if any(provider in req and req[provider] != provider_branch for req in requirements):
                raise ValueError(f"{name}: conflicting archive branches requested for {provider}")
        elif any(meta["identifier"] == provider for _, meta in packages + runtime_packages):
            raise ValueError(f"{provider}: upstream provider archive present in provider job")
        packages += runtime_packages
        data["jobs"][name] = {
            "archives": sorted({f"{meta['identifier']}/{meta['version']}" for file, meta in packages if file}),
            "provider": registry.provider,
            "providerMetadata": dict(identifier=name, branch=branch, timestamp=1,
                                     version=registry._normaliseBranchName(branch) + "-1",
                                     gitRevision=pin["revision"], dependencies=build, **{"runtime-dependencies": runtime}),
        }
    write_json(inputs / f"lock-{row}.json", data)

if __name__ == "__main__":
    main(Path(sys.argv[1]), sys.argv[2])
