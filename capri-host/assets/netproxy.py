# Allowlisting HTTP(S) proxy. Runs in its own container; the job can reach nothing else.
import ipaddress, os, select, socket, threading
ALLOW = [h.strip().lower() for h in os.environ.get("CAPRI_ALLOW", "").split(",") if h.strip()]
def allowed(host): return host.lower().rstrip(".") in ALLOW
def public_ip(host, port):
    for *_, sa in socket.getaddrinfo(host, port, type=socket.SOCK_STREAM):
        if ipaddress.ip_address(sa[0]).is_global: return sa[0]
    return None  # an approved name must not lead into the owner's own network
def clean(h): return "".join(c for c in h if c.isalnum() or c in ".-_:")[:200] or "?"
def serve(c):
    with c:
        c.settimeout(30); buf = b""
        while b"\r\n\r\n" not in buf:
            d = c.recv(4096)
            if not d or len(buf) > 65536: return
            buf += d
        head, rest = buf.split(b"\r\n\r\n", 1); line, _, hdrs = head.partition(b"\r\n")
        try: method, target, ver = line.decode("latin1").split(" ", 2)
        except ValueError: return
        if method == "CONNECT": host, _, port = target.rpartition(":"); path = None
        elif target.lower().startswith("http://"):
            net, _, path = target[7:].partition("/"); host, _, port = net.partition(":"); port = port or "80"
        else: host, port, path = "?", "0", ""
        ip = None
        if allowed(host) and port in ("80", "443"):
            try: ip = public_ip(host, int(port))
            except OSError: ip = None
        print("ALLOW" if ip else "BLOCK", clean(host), flush=True)
        if not ip:
            c.sendall(b"HTTP/1.1 403 Blocked by Capri host\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"); return
        with socket.create_connection((ip, int(port)), 20) as s:
            if path is None: c.sendall(b"HTTP/1.1 200 OK\r\n\r\n"); s.sendall(rest)
            else:
                keep = [h for h in hdrs.split(b"\r\n") if not h.lower().startswith((b"proxy-", b"connection:", b"host:"))]
                s.sendall(f"{method} /{path} HTTP/1.1\r\nHost: {host}\r\nConnection: close\r\n".encode("latin1") + b"".join(h + b"\r\n" for h in keep if h) + b"\r\n" + rest)
            c.settimeout(None); s.settimeout(None)
            while True:
                r, _, _ = select.select([c, s], [], [], 120)
                if not r: return
                for a in r:
                    d = a.recv(65536)
                    if not d: return
                    (s if a is c else c).sendall(d)
def guard(c):
    try: serve(c)
    except OSError: pass
if __name__ == "__main__":
    srv = socket.create_server(("0.0.0.0", 3128)); print("READY", flush=True)
    while True:
        c, _ = srv.accept(); threading.Thread(target=guard, args=(c,), daemon=True).start()
