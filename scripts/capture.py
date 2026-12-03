"""Optional screenshot of the live read-only dashboard using Chromium CDP."""
import base64
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
from urllib.request import urlopen

def capture(state, target, tab=None):
    import websocket
    # Windows canonical state key matches pathkey in the portable executable.
    key = hashlib.sha256(Path(state).resolve().as_posix().lower().encode()).hexdigest()[:20]
    cfg = json.loads((Path(os.environ["APPDATA"])/"CodexNoclip"/key/"connection.json").read_text())
    browser = os.environ.get("NOCLIP_CHROME", r"C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe")
    with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as tmp:
        p = subprocess.Popen([browser,"--headless","--disable-gpu","--disable-extensions","--no-first-run",
            "--remote-debugging-port=0","--user-data-dir="+tmp,"--window-size=1520,1080","about:blank"],
            stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,creationflags=getattr(subprocess,"CREATE_NO_WINDOW",0))
        try:
            portfile=Path(tmp)/"DevToolsActivePort"
            for _ in range(100):
                if portfile.exists(): break
                time.sleep(.1)
            port=portfile.read_text().splitlines()[0]
            tabs=json.load(urlopen("http://127.0.0.1:"+port+"/json"))
            ws=websocket.create_connection(next(t["webSocketDebuggerUrl"] for t in tabs if t["type"]=="page"),suppress_origin=True,timeout=10)
            seq=0
            def rpc(method,params):
                nonlocal seq
                seq+=1
                ws.send(json.dumps({"id":seq,"method":method,"params":params}))
                while True:
                    m=json.loads(ws.recv())
                    if m.get("id")==seq:
                        if "error" in m: raise RuntimeError("Chromium capture failed")
                        return m["result"]
            rpc("Emulation.setDeviceMetricsOverride",{"width":1520,"height":1080,"deviceScaleFactor":1,"mobile":False})
            rpc("Page.navigate",{"url":cfg["url"]+"/#"+cfg["reader"]})
            for _ in range(60):
                time.sleep(.2)
                if rpc("Runtime.evaluate",{"expression":"document.querySelectorAll('.agent').length"})["result"].get("value",0)>=2: break
            else: raise RuntimeError("Live dashboard did not display both sessions")
            if tab in ("Inbox","Activity"):
                rpc("Runtime.evaluate",{"expression":"[...document.querySelectorAll('#tabs button')].find(b=>b.textContent==="+json.dumps(tab)+").click()"})
                rpc("Emulation.setDeviceMetricsOverride",{"width":1520,"height":1500,"deviceScaleFactor":1,"mobile":False})
            data=rpc("Page.captureScreenshot",{"format":"png","captureBeyondViewport":False})["data"]
            target.parent.mkdir(parents=True,exist_ok=True)
            target.write_bytes(base64.b64decode(data))
            ws.close()
        finally:
            p.terminate()
            p.wait(timeout=15)
