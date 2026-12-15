"""Same public black-box probes for each trusted starter, never for agent submissions."""
import json
import os
import socket
import subprocess
import tempfile
import time
from contextlib import contextmanager
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, urlopen

from auth_errors import verify
from scorer import require


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


@contextmanager
def serve(command, cwd, address, **settings):
    with subprocess.Popen(command, cwd=cwd, env={**os.environ, **settings},
                          stdout=subprocess.DEVNULL) as process:
        try:
            for _ in range(200):
                require(process.poll() is None)
                try:
                    with socket.create_connection(("127.0.0.1", address), timeout=1):
                        break
                except OSError:
                    time.sleep(.05)
            else:
                raise TimeoutError("starter failed to listen")
            yield
        finally:
            process.terminate()
            try:
                process.wait(5)
            except subprocess.TimeoutExpired:
                process.kill()


def check(path, arm):
    with tempfile.TemporaryDirectory() as tmp:
        binary = Path(tmp) / "server"
        subprocess.run(["go", "build", "-mod=readonly", "-o", binary, "./cmd/server"],
                       cwd=path / "backend", check=True, env={**os.environ, "GOWORK": "off"})
        api = port()
        url = f"http://127.0.0.1:{api}"
        with serve([binary, f"--addr=127.0.0.1:{api}"], path, api):
            observed = []
            errors = []
            for tenant, user, expected in [
                ("alpha", "", 401), ("alpha", "invalid", 401), ("alpha", "alpha-limited", 403),
                ("alpha", "beta-reader", 403), ("beta", "alpha-reader", 403),
                ("alpha", "alpha-reader", 200), ("beta", "beta-reader", 200)
            ]:
                request = Request(f"{url}/tenants/tenant-{tenant}/tasks")
                if user:
                    request.add_header("Authorization", "Bearer fixture-token-" + user)
                try:
                    response = urlopen(request, timeout=5)
                except HTTPError as err:
                    response = err
                with response:
                    body = response.read()
                    require(response.status == expected)
                    require(b"fixture-token-" not in body and b"@example" not in body)
                    if expected == 200:
                        require(f"task-{tenant}-1".encode() in body)
                        require((b"task-beta-" if tenant == "alpha" else b"task-alpha-") not in body)
                        observed.append(json.loads(body))
                    else:
                        require(b"task-alpha-" not in body and b"task-beta-" not in body)
                        errors.append(verify(arm, path, expected, response.status,
                                             response.headers.get_content_type(), body))
            require(errors == ["unauthenticated"] * 2 + ["forbidden"] * 3)
            print(f"T-A {arm} 401x2 unauthenticated, 403x3 forbidden, declaration and wire negatives OK",
                  flush=True)
            ui = port()
            with serve(["node", "node_modules/vite/bin/vite.js"], path / "frontend", ui,
                       VITE_PORT=str(ui), GOORT_BACKEND_URL=url):
                chrome = os.environ.get("GOORT_CHROME_BIN",
                                        "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
                require(subprocess.check_output([chrome, "--version"]).strip() ==
                        b"Google Chrome 158.0.8127.109")
                subprocess.run(["node", Path(__file__).with_name("browser.mjs"), chrome,
                                f"{tmp}/profile", f"http://127.0.0.1:{ui}/"],
                               timeout=35, check=True)
            print("HTTP 401/401/403/403/403/200/200 and Chrome tenant list OK", flush=True)
            return observed
