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
        shutil.copytree(pathlib.Path(__file__).resolve().parents[1] / "Interface", home / "Interface")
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
            if (bundles / "presentation.zip").is_file():
                pkg = "com.example.presentation"
                panel = "/api/v1/plugins/" + pkg
                assert api("GET", panel)["license"] == "MIT License"
                api("PUT", panel + "/state", {"enabled": True})
                info = api("GET", panel)
                if "vm_manager" in info["types"]:
                    contract = next(x for x in api("GET", "/api/v1/contracts") if x["name"] == "vm_manager")
                    assert contract["active_provider"] == pkg
                    assert len(api("GET", "/c/vm_manager/vms")) == 6
                    power_route = "/c/vm_manager/vms/:id/power"
                    assert next(x for x in api("GET", "/api/v1/routes") if x["path"] == power_route)["contract"] == "vm_manager"
                    vm_power = "/c/vm_manager/vms/backup-node/power"
                    assert api("POST", vm_power, {"action":"start"})["ok"] is True
                    assert any(vm["id"] == "backup-node" and vm["state"] == "running"
                               for vm in api("GET", "/c/vm_manager/vms"))
                    api("POST", vm_power, {"action":"shutdown"})
                    assert request(origin + "/c/vm_manager/vms")[0] == 401
                    denied = "/c/vm_manager/status"
                    assert request(origin + denied, headers={"apikey": token("GET", denied)})[0] == 404
                    editable = {k: v for k, v in contract.items() if k in
                                ("name", "description", "prefix", "routes", "functions", "unique",
                                 "proto_descriptor", "proto_functions")}
                    contract_path = "/api/v1/contracts/vm_manager"
                    vms = "/c/vm_manager/vms"
                    api("PUT", contract_path, {**editable, "unique": False})
                    assert request(origin + vms, headers={"apikey": token("GET", vms)})[0] == 404
                    assert len(api("GET", "/p/" + pkg + "/vms")) == 6
                    api("PUT", contract_path, {**editable, "unique": True})
                    assert len(api("GET", vms)) == 6
                    if "vm_lookup" in info["types"]:
                        typed = next(x for x in api("GET", "/api/v1/contracts") if x["name"] == "vm_lookup")
                        assert typed["active_provider"] == pkg and typed["proto_descriptor"] == "vm_lookup.pb"
                        lookup = "/c/vm_lookup/vms/lookup"
                        proto_input = {"vmId":"backup-node", "requestId":"18446744073709551615"}
                        proto_output = api("POST", lookup, proto_input)
                        assert proto_output == {**proto_input, "name":"BACKUP-NODE-01", "state":"off"}
                        malformed = b'{"vmId":"backup-node","requestId":"18446744073709551616"}'
                        assert request(origin + lookup, "POST", malformed, {
                            "apikey": token("POST", lookup, malformed), "Content-Type":"application/json",
                        })[0] == 400
                assert api("GET", "/p/" + pkg + "/status")["limit"] == 12
                api("PUT", panel + "/config", {"limit": 18, "mode": "compact"})
                assert api("GET", "/p/" + pkg + "/status")["limit"] == 18
                assert request(local + "/plugin-media/" + pkg + "/" + info["logo_digest"])[1].startswith(b"\x89PNG\r\n\x1a\n")
                rev = info["web_revision"]
                assets = local + "/plugin-ui/" + pkg + "/" + rev + "/_openice-pages/"
                assert request(assets + "home/remoteEntry.js")[0] == 200
                assert request(assets + "guide/_openice.html")[0] == 200
                assert request(assets + "unknown/_openice.html")[0] == 404
                def page_call(page, function, input):
                    payload = json.dumps({"revision": rev, "page": page, "function": function, "input": input}).encode()
                    return request(local + panel + "/web-call", "POST", payload,
                                    {"Origin": local, "X-Openice-Session": proof, "Content-Type": "application/json"})
                status, reply = page_call("home", "echo", {"text": "panel smoke"})
                assert status == 200 and json.loads(reply) == {"text": "panel smoke"}, (status, reply)
                if "lookup_vm" in {f["name"] for f in info["functions"]}:
                    status, reply = page_call("home", "lookup_vm", proto_input)
                    assert status == 200 and json.loads(reply) == proto_output, (status, reply)
                assert page_call("guide", "echo", {})[0] >= 400
                power = {"id": "backup-node", "action": "start"}
                assert page_call("home", "power_vm", power)[0] >= 400
                status, reply = page_call("guide", "power_vm", power)
                assert status == 200 and any(vm["id"] == "backup-node" and vm["state"] == "running"
                                             for vm in json.loads(reply)), (status, reply)
            api("POST","/api/v1/shutdown")
            assert proc.wait(timeout=8)==0
            with contextlib.closing(sqlite3.connect(home/"data/db/com.example.consumer/main.sqlite")) as db:
                assert db.execute("select count(*) from echo_records").fetchone()[0] == 1
            print(f"PASS: {binary.name} | native plugins, session proof, replay rejection, SQLite, route switch, contract forwarding, plugin pages, shutdown")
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
