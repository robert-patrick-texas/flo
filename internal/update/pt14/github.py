"""Stand in for GitHub inside the test container: serve the releases in /srv/github over HTTPS on 127.0.0.2.

Each folder there, such as v90.1.0, is a release: its files, and the text notes.md. GitHub writes a dot for the ~ in the
name of a file, so this does too.
"""

import http.server
import json
import pathlib
import ssl

ROOT = pathlib.Path("/srv/github")
RELEASES = "/repos/robert-patrick-texas/flo/releases"


def release(folder: pathlib.Path) -> dict[str, object]:
    """Describe a release as the API does."""
    names = [file.name for file in folder.iterdir() if file.name != "notes.md"]
    return {
        "tag_name": folder.name,
        "body": (folder / "notes.md").read_text(),
        "assets": [
            {
                "name": name.replace("~", "."),
                "browser_download_url": f"https://api.github.com/get/{folder.name}/{name.replace('~', '.')}",
            }
            for name in names
        ],
    }


class Handler(http.server.BaseHTTPRequestHandler):
    """Answer the two questions of the API, and the downloads."""

    def do_GET(self) -> None:
        """Find the answer by the path."""
        path = self.path.partition("?")[0]
        folders = {folder.name: folder for folder in ROOT.iterdir()}
        parts = path.split("/")
        if path == RELEASES:
            self.answer(json.dumps([release(folder) for folder in folders.values()]).encode())
        elif path.startswith(RELEASES + "/tags/") and parts[-1] in folders:
            self.answer(json.dumps(release(folders[parts[-1]])).encode())
        elif path.startswith("/get/") and parts[2] in folders:
            found = [file for file in folders[parts[2]].iterdir() if file.name.replace("~", ".") == parts[3]]
            self.answer(found[0].read_bytes())
        else:
            self.send_error(404)

    def answer(self, body: bytes) -> None:
        """Send a whole answer."""
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


server = http.server.ThreadingHTTPServer(("127.0.0.2", 443), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/pt14/tls/cert.pem", "/pt14/tls/key.pem")
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
