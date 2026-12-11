#!/usr/bin/env python3
"""Optional no-providers loopback smoke using real Miru and an installed Mihomo."""
import http.client
import json
import os
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
from contextlib import ExitStack


def local_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def request(port, method, path, body=None, headers=None):
    con = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    try:
        con.request(method, path, body=body, headers=headers or {})
        r = con.getresponse()
        return r.status, dict(r.getheaders()), r.read()
    finally:
        con.close()


def wait(port, path, headers=None):
    until = time.monotonic() + 10
    while time.monotonic() < until:
        try:
            if request(port, "GET", path, headers=headers)[0] == 200:
                return
        except OSError:
            pass
        time.sleep(0.05)
    raise RuntimeError("fixture service did not become ready")


def stop(p):
    p.terminate()
    try:
        p.wait(timeout=5)
    except subprocess.TimeoutExpired:
        p.kill()
        p.wait()


def main(miru, mihomo):
    with tempfile.TemporaryDirectory() as work, ExitStack() as stack:
        root = Path(work)
        mh, ui = local_port(), local_port()
        while ui == mh:
            ui = local_port()
        source = root / "config.yaml"
        source.write_text(f"""external-controller: 127.0.0.1:{mh}
secret: fixture-only
allow-lan: false
tun: {{enable: false}}
dns: {{enable: false}}
profile: {{store-selected: false, store-fake-ip: false}}
proxy-groups: [{{name: Fixture, type: select, proxies: [DIRECT, REJECT]}}]
rules:
  - AND,((NETWORK,udp),(DST-PORT,443)),REJECT
  - IP-CIDR6,2001:db8::/32,DIRECT,no-resolve
  - MATCH,DIRECT
""")
        env = {k: v for k, v in os.environ.items() if not k.startswith("MIRU_")}
        env["HOME"] = work

        def start(args):
            proc = subprocess.Popen(args, cwd=work, env=env, stdout=subprocess.DEVNULL,
                                    stderr=subprocess.DEVNULL)
            stack.callback(stop, proc)

        start([mihomo, "-d", work, "-f", str(source)])
        wait(mh, "/version", {"Authorization": "Bearer fixture-only"})
        start([miru, "-no-auth", "-bind", "127.0.0.1", "-port", str(ui),
               "-config", str(source), "-rules-dir", str(root / "rules"),
               "-github-proxy", "none", "-mihomo-api", f"http://127.0.0.1:{mh}"])
        wait(ui, "/healthz")
        headers = {"Origin": f"http://127.0.0.1:{ui}"}
        status, evidence, data = request(ui, "POST", "/api/reload", headers=headers)
        assert status == 200, (status, data)
        assert evidence.get("X-Miru-Core") == "confirmed", evidence
        assert evidence.get("X-Miru-Providers") == "not-needed", evidence
        _, _, data = request(ui, "GET", "/api/local")
        rev = json.loads(data)["revision"]
        hdr = dict(headers, **{"If-Match": rev, "X-Miru-Expected-Rule": "IP-CIDR6%2C2001%3Adb8%3A%3A%2F32%2CDIRECT%2Cno-resolve"})
        status, evidence, data = request(ui, "DELETE", "/api/raw-rules?index=1", headers=hdr)
        assert status == 200, (status, data)
        _, _, raw = request(mh, "GET", "/rules", headers={"Authorization": "Bearer fixture-only"})
        assert [r["type"] for r in json.loads(raw)["rules"]] == ["AND", "Match"], raw
        print("PASS: real loopback controller, manual reload, core/provider evidence and revisioned deletion")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: check-standalone-readiness.py /path/to/miru /path/to/mihomo")
    main(*(str(Path(a).resolve()) for a in sys.argv[1:]))
