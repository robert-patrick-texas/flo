"""Serve /srv/mirror on 127.0.0.1, HTTP and HTTPS, under the repositories' own host names."""
import functools, http.server, pathlib, ssl, threading


class Handler(http.server.SimpleHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def translate_path(self, path: str) -> str:
        host = self.headers.get("Host", "").split(":")[0]
        return super().translate_path(f"/{host}{path}")


def serve(port: int, tls: bool) -> None:
    handler = functools.partial(Handler, directory="/srv/mirror")
    server = http.server.ThreadingHTTPServer(("127.0.0.1", port), handler)
    if tls:
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.load_cert_chain("/srv/mirror-tls/cert.pem", "/srv/mirror-tls/key.pem")
        server.socket = context.wrap_socket(server.socket, server_side=True)
    server.serve_forever()


if __name__ == "__main__":
    names = sorted(p.name for p in pathlib.Path("/srv/mirror").iterdir())
    hosts = pathlib.Path("/etc/hosts")
    if names[0] not in hosts.read_text():
        with hosts.open("a") as f:
            f.write(f"127.0.0.1 {' '.join(names)}\n")
    threading.Thread(target=serve, args=(80, False), daemon=True).start()
    serve(443, True)
