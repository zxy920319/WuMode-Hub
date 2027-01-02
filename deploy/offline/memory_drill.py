"""Owner API checks for a disposable kit. Never log cookies, bodies, or keys."""
import base64
import hashlib
import http.client
import ipaddress
import json
import ssl
from urllib.parse import urlsplit
from uuid import uuid4

from smoke import require


def verify_library(origin, cert, password, fresh, stage):
    url = urlsplit(origin)
    require(url.scheme == "https" and url.port and not url.username and not url.path)
    address = ipaddress.IPv4Address(url.hostname)
    require(address.is_private or address in ipaddress.ip_network("100.64.0.0/10"))
    context = ssl.create_default_context(cafile=str(cert))
    headers = {"Origin": origin, "Content-Type": "application/json"}

    def call(path, body=None, expected=(200,)):
        conn = http.client.HTTPSConnection(url.hostname, url.port, context=context, timeout=30)
        try:
            conn.request("GET" if body is None else "POST", path,
                         None if body is None else json.dumps(body).encode(), headers)
            r = conn.getresponse()
            raw = r.read()
            if r.status not in expected:
                stage("unexpected_http_" + str(r.status))
                raise ValueError("unexpected status")
            if path == "/owner/login":
                headers["Cookie"] = r.getheader("Set-Cookie").split(";")[0]
            if r.status >= 400:
                require(not raw)
                return None
            return json.loads(raw) if raw else None
        finally:
            conn.close()

    stage("login")
    call("/owner/login", {"password": password.decode()}, (204,))
    session = call("/owner/sessions")
    headers["X-CSRF-Token"] = session["csrf"]
    board = "/app/board"
    endpoint = "/owner/personal-memory"
    names = ("Orchard", "Garden")
    stage("projects")
    if fresh:
        require(not call(board))
        for name in names:
            call(board + "/workspace", dict(Action="project", Project=str(uuid4()), Name=name,
                                            Key=name.upper(), Version=0, Kind="general"), (200, 201, 204))
    projects = call(board)
    require(len(projects) == 2 and sorted(x["Name"] for x in projects) == sorted(names))
    ids = {x["Name"]: x["ID"] for x in projects}
    results = []
    previous = None
    for name in names:
        project = ids[name]

        def memory(action, expected=(200,), **params):
            return call(endpoint, dict(Project=project, Action=action, **params), expected)

        def permission(action):
            call(board + "/memory", dict(Project=project, Action=action), (204,))

        stage("denied")
        memory("lessons", (403,))
        permission("enable")
        if previous:
            memory("history", (404,), ID=previous)
            require(not memory("lessons", Query=names[0])["Items"])
        stage("write" if fresh else "recover")
        if fresh:
            lesson = str(uuid4())
            for revision in (1, 2):
                saved = memory("save", Version=memory("file_list")["Version"], ID=lesson, RequestID=str(uuid4()), Revision=revision-1,
                               Category="lesson", Title=name, Body=f"{name} marker {revision}",
                               Context="disposable", Evidence=f"source/{name}/{revision}")
                require(saved["Status"] == "searchable" and saved["Revision"] == revision)
        stage("search")
        items = memory("lessons", Query=name + " marker 2")["Items"]
        require(len(items) == 1 and items[0]["Revision"] == 2 and items[0]["Scope"] == "project")
        lesson = items[0]["ID"]
        stage("history")
        history = memory("history", ID=lesson)
        require(not history["More"] and len(history["Items"]) == len(history["Trace"]) == 2)
        for row, trace, version in zip(history["Items"], history["Trace"], (2, 1)):
            require(row["ID"] == lesson and row["Revision"] == trace["Revision"] == version)
            require(row["Title"] == name and row["Body"] == f"{name} marker {version}")
            require(row["Evidence"] == trace["Evidence"] == f"source/{name}/{version}")
            require(row["Commit"] == trace["Commit"] and row["Commit"].startswith("dir:"))
        require(history["Items"][0] == items[0])
        stage("export")
        bundle = memory("export", ID=lesson)
        require(bundle == {"format": "wumode-lessons-v1", "entries": items})
        raw = json.dumps(bundle).encode()
        check = memory("preview", Data=base64.b64encode(raw).decode())
        require([c["Action"] for c in check["Changes"]] == ["same"])
        for bad in (b"", raw[:-1]):
            memory("preview", (400,), Data=base64.b64encode(bad).decode())
        require(memory("history", ID=lesson) == history)
        permission("disable")
        memory("export", (403,), ID=lesson)
        results.append([project, history, bundle])
        previous = lesson
    stage("index")
    status = call("/owner/maintenance")
    require(status["memory"] == "ready")
    digest = hashlib.sha256(json.dumps(results, sort_keys=True).encode()).hexdigest()
    return digest, session["current"]
