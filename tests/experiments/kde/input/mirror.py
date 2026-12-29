from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import re
import shutil
from threading import Thread
from urllib.parse import unquote, urlsplit

PROJECT = "teams/ci-artifacts/suse-qt6.12"
PROJECT_ID = "25919"

def start(inputs, keys, overlay):
    routes = {}
    provider_gets = []
    project = inputs / "mirror/project.json"
    catalogue = []
    for key in keys:
        name, version = key.split("/")
        catalogue.append({"id": len(catalogue) + 1, "name": name, "version": version, "package_type": "generic"})
        for leaf in ("archive.tar", "metadata.json"):
            routes[f"{key}/{leaf}"] = inputs / "mirror" / key / leaf
    overlay_key = None
    if overlay:
        metadata, archive = overlay
        overlay_key = metadata["identifier"] + "/" + metadata["version"]
        catalogue.append({"id": len(catalogue) + 1, "name": metadata["identifier"],
                          "version": metadata["version"], "package_type": "generic"})
        routes[f"{overlay_key}/archive.tar"] = archive
        routes[f"{overlay_key}/metadata.json"] = json.dumps(metadata).encode()

    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            path = unquote(urlsplit(self.path).path)
            if path in (f"/api/v4/projects/{PROJECT}", f"/api/v4/projects/{PROJECT_ID}"):
                payload = project
            elif path in (f"/api/v4/projects/{PROJECT}/packages", f"/api/v4/projects/{PROJECT_ID}/packages"):
                payload = json.dumps(catalogue).encode()
            else:
                pattern = rf"/api/v4/projects/(?:{PROJECT_ID}|{re.escape(PROJECT)})/packages/generic/(.*)"
                match = re.fullmatch(pattern, path)
                payload = routes.get(match[1]) if match else None
                if payload is None:
                    self.send_error(404)
                    return
            self.send_response(200)
            content_type = "application/octet-stream" if path.endswith(".tar") else "application/json"
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(payload) if isinstance(payload, bytes) else payload.stat().st_size))
            self.end_headers()
            if isinstance(payload, bytes):
                self.wfile.write(payload)
            else:
                with payload.open("rb") as src:
                    shutil.copyfileobj(src, self.wfile)
            if overlay_key and path.endswith(f"/{overlay_key}/archive.tar"):
                provider_gets.append(path)

    server = ThreadingHTTPServer(("127.0.0.1", 8080), Handler)
    Thread(target=server.serve_forever, daemon=True).start()
    return server, provider_gets
