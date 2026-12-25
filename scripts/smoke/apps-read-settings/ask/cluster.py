#!/usr/bin/env python3
"""Start k9s in a terminal beside a stand-in for a cluster that has one pod.

    cluster.py FILE COMMAND     FILE names the cluster at the address of ADDRESS

The stand-in listens on this computer only, and answers what k9s asks for a list of pods.
The last line says how k9s ended.
"""
import json
import os
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ADDRESS = ("127.0.0.1", 18081)
POD = {
    "apiVersion": "v1", "kind": "Pod",
    "metadata": {"name": "invented-pod", "namespace": "default", "uid": "1", "resourceVersion": "1",
                 "creationTimestamp": "2020-01-01T00:00:00Z"},
    "spec": {"containers": [{"name": "one", "image": "invented"}]},
    "status": {"phase": "Running"},
}
VERBS = ["get", "list", "watch"]
ANSWERS = {
    "/version": {"major": "1", "minor": "34", "gitVersion": "v1.34.0"},
    "/api": {"kind": "APIVersions", "versions": ["v1"]},
    "/apis": {"kind": "APIGroupList", "apiVersion": "v1", "groups": []},
    "/api/v1": {"kind": "APIResourceList", "groupVersion": "v1", "resources": [
        {"name": "pods", "singularName": "pod", "namespaced": True, "kind": "Pod", "verbs": VERBS,
         "shortNames": ["po"]},
        {"name": "namespaces", "singularName": "namespace", "namespaced": False,
         "kind": "Namespace", "verbs": VERBS, "shortNames": ["ns"]}]},
}


class Cluster(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def answer(self, value, code=200):
        data = json.dumps(value).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        path, _, query = self.path.partition("?")
        if path in ANSWERS:
            self.answer(ANSWERS[path])
        elif "watch=" in query:
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            time.sleep(60)
        elif path.endswith("/pods"):
            self.answer({"kind": "PodList", "apiVersion": "v1", "metadata": {"resourceVersion": "1"},
                         "items": [POD]})
        elif path.endswith("/namespaces"):
            self.answer({"kind": "NamespaceList", "apiVersion": "v1",
                         "metadata": {"resourceVersion": "1"}, "items": []})
        else:
            self.answer({"kind": "Status", "status": "Failure", "code": 404}, 404)

    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.answer({"kind": "SelfSubjectAccessReview", "apiVersion": "authorization.k8s.io/v1",
                     "status": {"allowed": True}}, 201)


def main():
    cluster, command = sys.argv[1:]
    server = ThreadingHTTPServer(ADDRESS, Cluster)
    server.daemon_threads = True
    threading.Thread(target=server.serve_forever, daemon=True).start()
    run = subprocess.Popen(
        ["timeout", "40", "script", "-qec",
         f"stty cols 120 rows 40; {command} --kubeconfig {cluster} --command pods", "/dev/null"],
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=os.environ)
    shown = []
    reader = threading.Thread(target=lambda: shown.append(run.stdout.read()), daemon=True)
    reader.start()
    for wait, keys in ((10, b"\033[20~"), (4, b":quit\r"), (3, b"")):
        time.sleep(wait)
        try:
            run.stdin.write(keys)
            run.stdin.flush()
        except OSError:
            break
    code = run.wait(timeout=60)
    reader.join(5)
    text = b"".join(shown).decode("utf-8", "replace")
    print("pod shown" if "invented-pod" in text else "no pod")
    print("ended", code)


main()
