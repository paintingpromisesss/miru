#!/usr/bin/env python3
"""Opt-in test on Linux: python3 test_mihomo_hot_loopback.py /absolute/path/to/mihomo
Use a trusted real test binary. Creates a fresh private home and loopback-only ports.
Does not use any existing controller, system service, TUN, firewall or outside server.
"""
import contextlib
import http.client
import ipaddress
import json
from pathlib import Path
import secrets
import socket
import socketserver
import struct
import subprocess
import sys
import tempfile
import threading
import time

class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data := self.request.recv(1024):
            self.request.sendall(data)

class EchoServer(socketserver.ThreadingTCPServer):
    daemon_threads = True

def unused_ports(count):
    with contextlib.ExitStack() as stack:
        sockets = [stack.enter_context(socket.socket()) for _ in range(count)]
        for s in sockets:
            s.bind(('127.0.0.1',0))
        return [s.getsockname()[1] for s in sockets]

def req(port, password, method, path, body=None):
    c = http.client.HTTPConnection('127.0.0.1', port, timeout=1)
    try:
        c.request(method,path,body=None if body is None else json.dumps(body),headers={'Authorization':'Bearer '+password,'Content-Type':'application/json'})
        r=c.getresponse(); b=r.read(1<<20)
        return r.status, b
    finally:
        c.close()

def exact(s,n):
    out=b''
    while len(out)<n:
        d=s.recv(n-len(out))
        if not d: raise EOFError('unexpected EOF')
        out+=d
    return out

def dial(s, proxy, target):
    s.settimeout(2)
    s.connect(('127.0.0.1',proxy))
    s.sendall(b'\x05\x01\x00')
    if exact(s,2)!=b'\x05\x00': raise RuntimeError('SOCKS negotiation failed')
    s.sendall(b'\x05\x01\x00\x01'+socket.inet_aton('127.0.0.1')+struct.pack('!H',target))
    header=exact(s,4)
    if header[0]!=5 or header[2]!=0: raise RuntimeError('invalid SOCKS response')
    if header[3]==1: exact(s,6)
    elif header[3]==4: exact(s,18)
    elif header[3]==3: exact(s,exact(s,1)[0]+2)
    else: raise RuntimeError('invalid SOCKS response address')
    return header[1]

def live_identity(proc):
    if proc.poll() is not None: raise RuntimeError('test core has exited')
    return proc.pid, Path(f'/proc/{proc.pid}/stat').read_text().rsplit(') ',1)[1].split()[19]

def main():
    if len(sys.argv)!=2 or not sys.platform.startswith('linux'):
        raise SystemExit('usage (Linux): python3 test_mihomo_hot_loopback.py /path/to/trusted/mihomo')
    binary = str(Path(sys.argv[1]).resolve(strict=True))
    with tempfile.TemporaryDirectory(prefix='miru-core-test-') as td, EchoServer(('127.0.0.1',0), Echo) as echo:
        th=threading.Thread(target=echo.serve_forever,daemon=True); th.start()
        try:
            port, proxy=unused_ports(2); target=echo.server_address[1]; secret=secrets.token_hex(24); home=Path(td); path=home/'config.yaml'
            env={'PATH':'/usr/bin:/bin','HOME':td,'XDG_DATA_HOME':td}
            # JSON is a subset of YAML. Pin listeners, disable external sources and references.
            profile={'socks-port':proxy,'external-controller':f'127.0.0.1:{port}','secret':secret,'bind-address':'127.0.0.1','allow-lan':False,'mode':'rule','dns':{'enable':False},'tun':{'enable':False},'geo-auto-update':False,'log-level':'error','rules':['MATCH,DIRECT']}
            candidate=dict(profile,rules=[f'DST-PORT,{target},REJECT','MATCH,DIRECT'])
            path.write_text(json.dumps(profile)); tmp=home/'candidate.yaml'; tmp.write_text(json.dumps(candidate))
            for f in (path,tmp): subprocess.run([binary,'-d',td,'-f',str(f),'-t'],cwd=td,env=env,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True,timeout=10)
            with open(home/'core.log','wb') as log:
                proc=subprocess.Popen([binary,'-d',td,'-f',str(path)],cwd=td,env=env,stdout=log,stderr=log)
                try:
                    start=live_identity(proc); deadline=time.monotonic()+8
                    while time.monotonic()<deadline:
                        if proc.poll() is not None: raise RuntimeError('Mihomo exited')
                        try:
                            code,body=req(port,secret,'GET','/rules')
                            if code==200 and len(json.loads(body)['rules'])==1: break
                        except OSError: pass
                        time.sleep(.05)
                    else: raise RuntimeError('initial /rules not ready')
                    # Confirm the existing flow goes through our proxy to our test echo listener.
                    with socket.socket() as old:
                        if dial(old,proxy,target)!=0: raise RuntimeError('initial TCP tunnel rejected')
                        old.sendall(b'before\n')
                        if exact(old,7)!=b'before\n': raise RuntimeError('initial echo failed')
                        tmp.replace(path)
                        status,_=req(port,secret,'PUT','/configs?force=false',{'path':str(path)})
                        if status not in (200,204): raise RuntimeError(f'PUT /configs?force=false returned {status}')
                        _,body=req(port,secret,'GET','/rules'); rows=json.loads(body)['rules']
                        if [(r['type'],r['payload'],r['proxy']) for r in rows] != [('DstPort',str(target),'REJECT'),('Match','','DIRECT')]: raise RuntimeError('new rules not active')
                        old.sendall(b'after\n')
                        if exact(old,6)!=b'after\n': raise RuntimeError('established flow failed after reload')
                        with socket.socket() as new:
                            # Some core versions accept CONNECT optimistically before the REJECT adapter closes it.
                            refused=dial(new,proxy,target)!=0
                            if not refused:
                                try:
                                    new.sendall(b'new\n'); refused=(new.recv(4)==b'')
                                except (BrokenPipeError,ConnectionResetError): refused=True
                            if not refused: raise RuntimeError('new connection unexpectedly passed rejected route')
                        if live_identity(proc)!=start: raise RuntimeError('PID/generation changed')
                        print(f'PASS: PUT /configs?force=false -> {status}; /rules changed MATCH,DIRECT -> DST-PORT,fixture,REJECT + MATCH,DIRECT; same PID/starttime {start[0]}/{start[1]}; old loopback flow echoed before and after reload, new flow rejected.')
                finally:
                    proc.terminate()
                    try: proc.wait(timeout=3)
                    except subprocess.TimeoutExpired: proc.kill();proc.wait()
        finally:
            echo.shutdown();th.join()
if __name__=='__main__': main()
