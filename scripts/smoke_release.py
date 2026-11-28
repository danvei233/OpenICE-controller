"""Exercise one built release, with fresh state, via its actual authenticated API."""
import argparse
import contextlib
import http.cookiejar
import json
import os
import pathlib
import shutil
import socket
import sqlite3
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

def run(binary, bundles):
    with tempfile.TemporaryDirectory(prefix="openice-smoke-") as tmp:
        home = pathlib.Path(tmp)
        shutil.copytree(bundles, home / "plugin")
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        addr = f"127.0.0.1:{port}"
        origin = "http://" + addr
        proc = subprocess.Popen([binary, "serve", "--home", tmp, "--listen", addr],
                                stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        client = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        def request(url, method="GET", data=None, headers=None):
            req = urllib.request.Request(url, method=method, data=data, headers=headers or {})
            try:
                with client.open(req, timeout=22) as res:
                    return res.status, res.read()
            except urllib.error.HTTPError as ex:
                return ex.code, ex.read()
        def token(method, path, body=None):
            cmd = [str(binary), "token", "--home", tmp, "--method", method, "--target", path]
            if body is not None:
                file = home / "payload.json"
                file.write_bytes(body)
                cmd.extend(["--body", str(file)])
            return subprocess.check_output(cmd, text=True).strip()
        def api(method, path, payload=None):
            body = json.dumps(payload, separators=(",", ":")).encode() if payload is not None else None
            status, response = request(origin+path,method,body,{"apikey":token(method,path,body),"Content-Type":"application/json"})
            assert status < 300, (method, path, status, response)
            return json.loads(response)
        try:
            state = home / "data/private/runtime.json"
            for _ in range(200):
                if proc.poll() is not None: raise RuntimeError("kernel exited")
                if state.exists(): break
                time.sleep(.05)
            st = json.loads(state.read_text())
            local = st["Origin"]
            status, raw = request(local+"/launch","POST",b"",{"Authorization":"Bearer "+st["Secret"]})
            assert status == 200
            status, raw = request(local+"/session","POST",raw,{"Origin":local,"Content-Type":"application/json"})
            assert status == 200, (status,raw)
            proof = json.loads(raw)["proof"]
            assert request(local+"/api/v1/plugins")[0] == 401
            assert request(local+"/api/v1/plugins",headers={"X-Openice-Session":proof})[0] == 200
            path="/api/v1/plugins"
            key=token("GET",path)
            assert request(origin+path,headers={"apikey":key})[0] == 200
            assert request(origin+path,headers={"apikey":key})[0] == 401
            p="/api/v1/plugins/com.example.consumer"
            api("PUT",p+"/config",{"source":"release smoke"})
            api("PUT",p+"/state",{"enabled":True})
            assert api("POST","/p/com.example.consumer/echo",{"text":"release smoke"})["text"]=="release smoke"
            api("PUT",p+"/route",{"method":"POST","path":"/echo","enabled":False})
            assert not next(x for x in api("GET","/api/v1/routes") if x["path"]=="/p/com.example.consumer/echo")["available"]
            assert api("GET","/p/com.example.provider/info")["package"]=="com.example.provider"
            api("POST","/api/v1/shutdown")
            assert proc.wait(timeout=8)==0
            with contextlib.closing(sqlite3.connect(home/"data/db/com.example.consumer/main.sqlite")) as db:
                assert db.execute("select count(*) from echo_records").fetchone()[0] == 1
            print(f"PASS: {binary.name} | native plugins, session proof, replay rejection, SQLite, route switch, shutdown")
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()
if __name__ == "__main__":
    p=argparse.ArgumentParser()
    p.add_argument("binary",type=pathlib.Path)
    p.add_argument("bundles",type=pathlib.Path)
    a=p.parse_args()
    run(a.binary.resolve(),a.bundles.resolve())
