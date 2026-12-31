import json
from pathlib import Path
import shutil
import tarfile
from provider import digest

def reference(job, manifest, project):
    evidence = json.loads((job / "control-reference.json").read_bytes())
    if (evidence["consumer"] != project or evidence["providerManifestSha256"] != digest(manifest)
            or evidence["installedManifestSha256"] != digest(manifest)):
        raise ValueError("control lacks matching qualification evidence")
    for field in ("configure", "compileHeader", "linkLibrary", "runtimeLibrary"):
        if evidence[field] != "passed":
            raise ValueError("reference did not pass the consumer witness")

def reject(job, project, control, reason):
    (job / "control.json").write_text(json.dumps(
        dict(consumer=project, control=control, rejected=True, reason=reason)) + "\n")
    raise SystemExit(3)

def alter_archive(archive):
    altered = archive.with_name("tampered.tar")
    shutil.copyfile(archive, altered)
    with tarfile.open(altered) as tar:
        offset = next(member.offset_data for member in tar if member.isfile() and member.size)
    with altered.open("r+b") as stream:
        stream.seek(offset)
        original = stream.read(1)
        stream.seek(offset)
        stream.write(bytes([original[0] ^ 1]))
    return altered

def shadow_config(job, package_name):
    root = job / "provider-proof"
    config = next(root.rglob(package_name + "Config.cmake"))
    shadow = job / "shadow"
    shutil.copytree(root, shadow, symlinks=True)
    return shadow / config.parent.relative_to(root)
