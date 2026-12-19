#!/usr/bin/env python3
"""Start the staged blog on MRI+YJIT and Ibis and benchmark native routes."""

import argparse
import hashlib
import http.client
import os
from pathlib import Path
import signal
import socket
import sqlite3
import subprocess
import sys
import time
import re
import urllib.parse
import uuid

sys.dont_write_bytecode = True
from compare import CSRF


def open_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def wait_ready(process, port):
    deadline = time.monotonic() + 90
    while time.monotonic() < deadline:
        if process.poll() is not None:
            raise RuntimeError(f"server on port {port} exited with status {process.returncode}")
        connection = http.client.HTTPConnection("127.0.0.1", port, timeout=2)
        try:
            connection.request("GET", "/", headers={"Accept": "text/html"})
            response = connection.getresponse()
            response.read()
            if response.status == 200:
                return
        except OSError:
            pass
        finally:
            connection.close()
        time.sleep(0.2)
    raise RuntimeError(f"server on port {port} did not become ready")


def stop(process):
    if process.poll() is not None:
        return
    process.terminate()
    try:
        process.wait(timeout=10)
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        process.wait()


MODERN_BROWSER = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"
BROWSER_ACCEPT = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"


def browser_request(port, path, method="GET", cookie=None, form=None, browser=MODERN_BROWSER, extra_headers=None, collect_cookies=False):
    headers = {"User-Agent": browser, "Accept": BROWSER_ACCEPT}
    data = None
    if cookie:
        headers["Cookie"] = cookie
    if form is not None:
        data = urllib.parse.urlencode(form)
        headers.update({"Content-Type": "application/x-www-form-urlencoded", "Origin": f"http://127.0.0.1:{port}"})
    if extra_headers:
        headers.update(extra_headers)
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=15)
    try:
        connection.request(method, path, body=data, headers=headers)
        response = connection.getresponse()
        result_headers = {key.lower(): value for key, value in response.getheaders()}
        if collect_cookies:
            result_headers["set-cookie-values"] = response.headers.get_all("Set-Cookie", [])
        return response.status, result_headers, response.read().decode()
    finally:
        connection.close()


def form_token(html, action):
    for form in re.findall(r"<form\b.*?</form>", html, re.S):
        if f'action="{action}"' in form:
            match = re.search(r'name="authenticity_token" value="([^"]+)"', form)
            if match:
                return match[1]
    raise RuntimeError(f"missing authenticity token for {action}")


def verify_interoperability(app, mri, after):
    """Use a disposable record to exercise native sessions and Rails mutations."""
    marker = "Ibis verification " + uuid.uuid4().hex
    db_path = app / "storage/production.sqlite3"

    def comment_id():
        with sqlite3.connect(db_path) as db:
            row = db.execute("SELECT id FROM comments WHERE commenter = ?", (marker,)).fetchone()
            return row[0] if row else None

    def require_native(response):
        if response[0] != 200 or response[1].get("x-ibis-native") != "1":
            raise RuntimeError("expected a native HTML response")

    page = browser_request(after, "/articles/1")
    require_native(page)
    cookie = page[1]["set-cookie"].split(";", 1)[0]
    require_native(browser_request(after, "/articles/1", cookie=cookie))
    mri_page = browser_request(mri, "/articles/1")
    mri_cookie = mri_page[1]["set-cookie"].split(";", 1)[0]
    require_native(browser_request(after, "/articles/1", cookie=mri_cookie))
    cookies = mri_cookie + "; session_id=unrelated; preferences=compact; _ga=GA1.1.1"
    multi = browser_request(after, "/articles/1", cookie=cookies)
    require_native(multi)
    reference = browser_request(mri, "/articles/1", cookie=cookies)
    if multi[1].get("set-cookie") or CSRF.sub(rb"\g<1>TOKEN", multi[2].encode()) != CSRF.sub(rb"\g<1>TOKEN", reference[2].encode()):
        raise RuntimeError("native page with multiple cookies differs from Rails")
    obsolete = browser_request(after, "/articles/1", browser=MODERN_BROWSER.replace("Chrome/130", "Chrome/90"))
    if obsolete[0] != 406 or obsolete[1].get("x-ibis-native"):
        raise RuntimeError("unsupported browser did not fall back")
    cases = [("/", "GET", {}, True), ("/articles", "GET", {}, True), ("/articles/1", "GET", {}, True),
             ("/articles/2", "GET", {}, True), ("/articles/new", "GET", {}, True), ("/articles/1/edit", "GET", {}, True),
             ("/articles.json", "GET", {}, True), ("/articles/1.json", "GET", {"Accept": "application/json"}, True), ("/articles?query=example", "GET", {}, False),
             ("/articles/999999", "GET", {}, False), ("/articles/1", "HEAD", {}, False),
             ("/articles/1", "GET", {"Turbo-Frame": "article"}, False),
             ("/articles/1", "GET", {"If-None-Match": 'W/"unknown"'}, False)]
    for path, method, extras, native in cases:
        headers = dict(extras, Host="127.0.0.1")
        reference = browser_request(mri, path, method=method, extra_headers=headers)
        actual = browser_request(after, path, method=method, extra_headers=headers)
        if (actual[1].get("x-ibis-native") == "1") != native:
            raise RuntimeError(f"unexpected execution path: {method} {path}")
        def masked(response):
            return response[0], response[1].get("content-type"), CSRF.sub(rb"\g<1>TOKEN", response[2].encode())
        if masked(reference) != masked(actual):
            raise RuntimeError(f"MRI response differs: {method} {path}")
        if native:
            for name in ("cache-control", "vary", "link", "content-length", "x-frame-options",
                         "x-content-type-options", "x-xss-protection", "x-permitted-cross-domain-policies",
                         "referrer-policy"):
                if reference[1].get(name) != actual[1].get(name):
                    raise RuntimeError(f"MRI header differs: {path} {name}")
            digest = hashlib.sha256(actual[2].encode()).hexdigest()[:32]
            if actual[1].get("etag") != f'W/"{digest}"':
                raise RuntimeError(f"invalid native ETag: {path}")

    try:
        action = "/articles/1/comments"
        payload = {"authenticity_token": form_token(page[2], action), "comment[commenter]": marker,
                   "comment[body]": "Native Ibis CSRF verification"}
        created = browser_request(after, action, method="POST", cookie=cookie, form=payload)
        record_id = comment_id()
        if created[0] not in (302, 303) or record_id is None or created[1].get("x-ibis-native"):
            raise RuntimeError(f"Rails fallback failed to create comment: {created[0]}")
        page = browser_request(after, "/articles/1")
        require_native(page)
        if marker not in page[2]:
            raise RuntimeError("native view did not observe the inserted comment")
        action = f"/articles/1/comments/{record_id}"
        deleted = browser_request(after, action, method="POST", cookie=page[1]["set-cookie"].split(";", 1)[0],
                                  form={"_method": "delete", "authenticity_token": form_token(page[2], action)})
        if deleted[0] not in (302, 303) or comment_id() is not None or deleted[1].get("x-ibis-native"):
            raise RuntimeError(f"Rails fallback failed to delete comment: {deleted[0]}")
        print("Native browser/session interoperability and Rails comment create/delete verified.", flush=True)
    finally:
        # A failed verification can leave its unique disposable test row behind.
        with sqlite3.connect(db_path) as db:
            db.execute("DELETE FROM comments WHERE commenter = ?", (marker,))


    # Exercise GET-generated form tokens through Rails' real validation,
    # persistence, redirects and Turbo callbacks on the staged application.
    def article_record():
        with sqlite3.connect(db_path) as db:
            return db.execute("SELECT id, body FROM articles WHERE title = ?", (marker,)).fetchone()

    try:
        page = browser_request(after, "/articles/new")
        require_native(page)
        cookie = page[1]["set-cookie"].split(";", 1)[0]
        token = form_token(page[2], "/articles")
        invalid = browser_request(after, "/articles", method="POST", cookie=cookie,
                                  form={"authenticity_token": token, "article[title]": "", "article[body]": ""})
        if invalid[0] != 422 or "error_explanation" not in invalid[2] or invalid[1].get("x-ibis-native"):
            raise RuntimeError(f"Rails validation fallback failed: {invalid[0]}")
        created = browser_request(after, "/articles", method="POST", cookie=cookie,
                                  form={"authenticity_token": token, "article[title]": marker,
                                        "article[body]": "Created through the native form"})
        record = article_record()
        if created[0] not in (302, 303) or not record or created[1].get("x-ibis-native"):
            raise RuntimeError(f"Rails article creation failed: {created[0]}")
        action = f"/articles/{record[0]}"
        page = browser_request(after, action + "/edit")
        require_native(page)
        if marker not in page[2] or "Created through the native form" not in page[2]:
            raise RuntimeError("native edit form did not read the new record")
        cookie = page[1]["set-cookie"].split(";", 1)[0]
        updated_body = "Updated through the native form & <tag> " + chr(0x2028) + r" \u2028"
        updated = browser_request(after, action, method="POST", cookie=cookie,
                                  form={"_method": "patch", "authenticity_token": form_token(page[2], action),
                                        "article[title]": marker, "article[body]": updated_body})
        if updated[0] not in (302, 303) or article_record()[1] != updated_body:
            raise RuntimeError(f"Rails article update failed: {updated[0]}")
        page = browser_request(after, action)
        require_native(page)
        if "Updated through the native form" not in page[2]:
            raise RuntimeError("native show did not read the updated record")
        json_headers = {"Accept":"application/json", "Host":"127.0.0.1"}
        reference_json = browser_request(mri, action + ".json", extra_headers=json_headers)
        native_json = browser_request(after, action + ".json", extra_headers=json_headers)
        require_native(native_json)
        if reference_json[2] != native_json[2] or native_json[1].get("set-cookie"):
            raise RuntimeError("native JSON did not match MRI on live updated data")
        deleted = browser_request(after, action, method="POST", cookie=page[1]["set-cookie"].split(";", 1)[0],
                                  form={"_method": "delete", "authenticity_token": form_token(page[2], action)})
        if deleted[0] not in (302, 303) or article_record():
            raise RuntimeError(f"Rails article destroy failed: {deleted[0]}")
        print("Native article forms and JSON, plus Rails validation/create/update/destroy verified.", flush=True)
    finally:
        with sqlite3.connect(db_path) as db:
            db.execute("DELETE FROM articles WHERE title = ?", (marker,))

    # Ruby link_to uses the URL as its label when the supplied text is nil.
    # Exercise older database records directly in the disposable fixture.
    with sqlite3.connect(db_path) as db:
        original_title = db.execute("SELECT title FROM articles WHERE id = 1").fetchone()[0]
        db.execute("UPDATE articles SET title = NULL WHERE id = 1")
    try:
        headers = {"Host": "127.0.0.1"}
        reference = browser_request(mri, "/", extra_headers=headers)
        native = browser_request(after, "/", extra_headers=headers)
        require_native(native)
        if CSRF.sub(rb"\g<1>TOKEN",reference[2].encode()) != CSRF.sub(rb"\g<1>TOKEN",native[2].encode()):
            raise RuntimeError("native helper did not preserve nil label semantics")
        print("Native nil link label matches Rails.", flush=True)
    finally:
        with sqlite3.connect(db_path) as db:
            db.execute("UPDATE articles SET title = ? WHERE id = 1", (original_title,))


def verify_catalog_queries(mri, after):
    headers = {"Host": "127.0.0.1"}
    cases = [
        ("/catalog/search?category=book&limit=2&offset=1", True, ["Birds", "Cookbook", 'class="catalog-badge" title="North &amp; Co"', "Item: Birds — North &amp; Co"]),
        ("/catalog/search?category=office&limit=1&offset=0", True, ["Pencil", 'class="supplier">Office Co', 'class="catalog-badge" title="Office Co"']),
        ("/catalog/search?category=book&limit=0&offset=0", True, ["No products"]),
        ("/catalog/search?category=book&limit=2&offset=9", True, ["No products"]),
        ("/catalog/search?category=book%27%20OR%201%3D1&limit=2&offset=0", True, ["No products"]),
        ("/catalog/filter?category=book&price=900", True, ["Birds", "North &amp; Co"]),
        ("/catalog/filter?category=office&price=500", True, ["No products"]),
        ("/catalog/search?category=book&limit=02&offset=0", False, ["Atlas", "Birds"]),
        ("/catalog/search?category=book&limit=2&offset=0&extra=1", False, ["Atlas", "Birds"]),
        ("/catalog/search?category=office&category=book&limit=2&offset=0", False, ["Atlas", "Birds"]),
        ("/catalog/search?category[]=book&limit=2&offset=0", False, []),
        ("/catalog/search?category=book&limit=2", False, ["Atlas", "Birds"]),
        ("/catalog/filter?category=book&price=00900", False, ["Birds"]),
        ("/catalog/filter?category=book", False, []),
        ("/about?category=book", False, ["About the catalog"]),
        ("/catalog/dynamic-helper", False, ['title="/catalog/dynamic-helper"','Request-dependent']),
        ("/catalog/dynamic-scope", False, ["Atlas", "Birds"]),
        ("/catalog/available", True, ["Atlas", "Birds", "Cookbook", "Dictionary"]),
        ("/catalog/details?category=book", True, ["Atlas", "Birds", "Archived", "A useful &lt;Atlas&gt;.", "Books &amp; Co"]),
        ("/catalog/details?category=office", True, ["Pencil", "A useful &lt;Pencil&gt;."]),
        ("/catalog/details?category=missing", True, ["No products"]),
        ("/catalog/6", True, ["Archived book"]),
        ("/catalog/999999", False, []),
    ]
    for path, native, fragments in cases:
        reference = browser_request(mri, path, extra_headers=headers)
        actual = browser_request(after, path, extra_headers=headers)
        if (actual[1].get("x-ibis-native") == "1") != native:
            raise RuntimeError(f"unexpected query execution path: {path}")
        def masked(response):
            return (response[0], response[1].get("content-type"),
                    CSRF.sub(rb"\g<1>TOKEN", response[2].encode()))
        if masked(reference) != masked(actual):
            raise RuntimeError(f"MRI query response differs: {path}")
        for fragment in fragments:
            if fragment not in actual[2]:
                raise RuntimeError(f"missing expected result {fragment}: {path}")
        if path == "/catalog/available" and "Archived" in actual[2]:
            raise RuntimeError("boolean scope included an inactive record")
    print("Native dynamic query values, SQL binding and guarded parameter fallback verified.", flush=True)


def catalog_post(port, path, page, cookie, form=None):
    token = re.search(r'<meta name="csrf-token" content="([^"]+)"', page[2]).group(1)
    return browser_request(port, path, method="POST", cookie=cookie,
                           form=dict(form or {}, authenticity_token=token), collect_cookies=True)


def catalog_login(port, password="catalog-fixture"):
    page = browser_request(port, "/about")
    fresh = page[1]["set-cookie"].split(";", 1)[0]
    response = catalog_post(port, "/catalog/login", page, fresh, {"password": password})
    if response[0] != 204:
        raise RuntimeError(f"catalog login failed: {response[0]}")
    cookies = [value.split(";", 1)[0] for value in response[1]["set-cookie-values"]]
    session = next((cookie for cookie in cookies if cookie.split("=", 1)[0] == fresh.split("=", 1)[0]), None)
    if session is None or len(cookies) < 3:
        raise RuntimeError("expected Rails session, signed login cookie and preference cookie")
    return "; ".join(cookies), session


def verify_catalog_session(mri, after, cookie, session, signed_context=False):
    def parity(path, cookies, native, status):
        reference = browser_request(mri, path, cookie=cookies)
        actual = browser_request(after, path, cookie=cookies)
        if actual[0] != status or (actual[1].get("x-ibis-native") == "1") != native:
            raise RuntimeError(f"unexpected session response: {path}, {actual[0]}, native={actual[1].get('x-ibis-native')}")
        if (reference[0], CSRF.sub(rb"\g<1>TOKEN", reference[2].encode())) != (actual[0], CSRF.sub(rb"\g<1>TOKEN", actual[2].encode())):
            raise RuntimeError(f"session response differs from MRI: {path}")
        return actual

    for cookies in (cookie, session, cookie + "; _ga=GA1.1.1; theme=dark"):
        response = parity("/catalog/members", cookies, True, 200)
        if response[1].get("set-cookie"):
            raise RuntimeError("native handler unexpectedly replaced the login session")
        parity("/", cookies, True, 200)
    other_cookie, _ = catalog_login(mri, "catalog-fixture-other")
    other = parity("/catalog/members", other_cookie, True, 200)
    member = parity("/catalog/members", cookie, True, 200)
    if ("Birds" not in member[2] or "Cookbook" not in member[2] or "Atlas" in member[2] or
            "Atlas" not in other[2] or "Dictionary" not in other[2] or "Birds" in other[2]):
        raise RuntimeError("native session-bound query returned another member's records")
    overridden = parity("/catalog/members?member_id=7", cookie, False, 200)
    if "Atlas" in overridden[2] or "Birds" not in overridden[2]:
        raise RuntimeError("request parameter overrode the authenticated member's session")
    parity("/catalog/members", None, False, 401)
    parity("/catalog/members", "session_id=42; preferences=compact", False, 401)
    anonymous = browser_request(mri, "/about")[1]["set-cookie"].split(";", 1)[0]
    parity("/catalog/members", anonymous, False, 401)
    name, value = session.split("=", 1)
    damaged = name + "=" + ("A" if value[0] != "A" else "B") + value[1:]
    parity("/catalog/members", damaged, False, 401)
    parity("/catalog/members", name + '="' + value + '"', False, 401)
    parity("/catalog/members", cookie + "; " + session, False, 200)
    if signed_context:
        signed_path = "/catalog/signed-members"
        signed_member = parity(signed_path, cookie, True, 200)
        signed_other = parity(signed_path, other_cookie, True, 200)
        parity("/catalog/signed-profile", cookie, True, 200)
        parity("/catalog/signed-profile", None, False, 401)
        owned = parity("/catalog/signed-items/3", cookie, True, 200)
        other_owned = parity("/catalog/signed-items/2", other_cookie, True, 200)
        if "Birds" not in owned[2] or "Atlas" not in other_owned[2]:
            raise RuntimeError("native scoped resource lookup returned the wrong record")
        parity("/catalog/signed-items/2", cookie, False, 404)
        parity("/catalog/signed-items/3", other_cookie, False, 404)
        parity("/catalog/signed-items/3", None, False, 401)
        if ("Bird &amp; Book Member" not in signed_member[2] or "Birds" not in signed_member[2] or
                "Atlas" in signed_member[2] or "Atlas Member" not in signed_other[2] or "Birds" in signed_other[2]):
            raise RuntimeError("native CurrentAttributes query or view leaked another account's records")
        signed = next(part for part in cookie.split("; ") if part.startswith("session_id="))
        signed_name, signed_value = signed.split("=", 1)
        parity(signed_path, None, False, 401)
        parity(signed_path, session, False, 401)
        parity(signed_path, session + "; " + signed_name + "=" + ("A" if signed_value[0] != "A" else "B") + signed_value[1:], False, 401)
        parity(signed_path, cookie + "; " + signed, False, 200)
        parity(signed_path, session + "; " + signed_name + '="' + signed_value + '"', False, 401)
        parity(signed_path + "?member_id=7", cookie, False, 200)
    page = parity("/catalog/members", cookie, True, 200)
    flashed = catalog_post(after, "/catalog/flash", page, cookie)
    if flashed[0] != 204:
        raise RuntimeError("native CSRF token failed Rails flash mutation")
    flash_cookie = next(value.split(";", 1)[0] for value in flashed[1]["set-cookie-values"] if value.startswith(name + "="))
    parity("/catalog/members", flash_cookie, False, 200)
    logout = catalog_post(after, "/catalog/logout", page, cookie)
    if logout[0] != 204 or logout[1].get("x-ibis-native"):
        raise RuntimeError("Rails logout failed")
    logged_out = next((value.split(";", 1)[0] for value in logout[1]["set-cookie-values"] if value.startswith(name + "=")), None)
    parity("/catalog/members", logged_out, False, 401)
    if signed_context:
        parity(signed_path, cookie, False, 401)  # replay the original, valid signed cookie after revocation
        parity(signed_path, other_cookie, True, 200)
    print("Rails login, multiple cookies, native session and CurrentAttributes pages, account isolation, invalid/duplicate cookies, flash and live revocation verified.", flush=True)


def benchmark(app, binary, compiler, workers, args):
    postgres = args.database_url and args.database_url.startswith(("postgres://", "postgresql://"))
    independent_mri = workers > 1 and (args.mri_independent_workers or
                                       (postgres and sys.platform == "darwin"))
    count = workers + 2 if independent_mri else 3
    ports = [open_port() for _ in range(count)]
    while len(set(ports)) < len(ports):
        ports = [open_port() for _ in range(count)]
    mri_ports, before, after = ports[:-2], ports[-2], ports[-1]
    mri = mri_ports[0]
    env = dict(os.environ, RAILS_ENV="production", RACK_ENV="production",
               SECRET_KEY_BASE="a" * 128, ORUBY_EVAL_COMPILER=str(compiler),
               ORUBY_WORKERS=str(workers), RAILS_MAX_THREADS="1",
               WEB_CONCURRENCY=str(workers), ORUBY_IBIS_TRACE="1")
    for name in ("", "cache", "queue", "cable"):
        key = f"{name.upper()}_DATABASE_URL" if name else "DATABASE_URL"
        suffix = f"_{name}" if name else ""
        env[key] = f"sqlite3:{app}/storage/production{suffix}.sqlite3"

    if args.database_url:
        env["DATABASE_URL"] = args.database_url

    ruby_workers = str(workers if workers > 1 and not independent_mri else 0)
    commands = [
        (f"mri-{i+1}" if independent_mri else "mri", port,
         ["ruby", "--yjit", "-S", "bundle", "exec", "puma", "-b",
          f"tcp://127.0.0.1:{port}", "-w", ruby_workers, "-t", "1:1"], "0")
        for i, port in enumerate(mri_ports)
    ]
    commands.extend([
        ("before", before, [str(args.before_native_binary.resolve() if args.before_native_binary else binary)],
         "1" if args.before_native_binary else "0"),
        ("after", after, [str(binary)], "1"),
    ])
    if independent_mri:
        print(f"MRI+YJIT: {workers} independent single-worker Puma servers.", flush=True)
    processes = []
    try:
        for name, port, command, fast in commands:
            log_path = app.parent / f"{name}-{workers}w.log"
            with log_path.open("wb") as log:
                process = subprocess.Popen(command, cwd=app,
                                           env=dict(env, PORT=str(port), ORUBY_IBIS_FAST=fast,
                                                    WEB_CONCURRENCY="1" if independent_mri and name.startswith("mri") else str(workers)),
                                           stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
            processes.append(process)
        for process, port in zip(processes, ports):
            wait_ready(process, port)
        time.sleep(2)
        if args.verify and workers == 1:
            verify_interoperability(app, mri, after)
        if args.verify_catalog and workers == 1:
            verify_catalog_queries(mri, after)
        compare_env = None
        if args.catalog_login:
            cookie, session = catalog_login(mri)
            if workers == 1:
                verify_catalog_session(mri, after, cookie, session, (app / "app/views/catalog/signed_members.html.erb").exists())
                cookie, session = catalog_login(mri)
            compare_env = dict(os.environ, IBIS_BENCH_COOKIE=cookie)
        print(f"\n## {workers} worker(s), {workers} concurrent connections", flush=True)
        subprocess.run([
            sys.executable, str(Path(__file__).with_name("compare.py")),
            "--mri", str(mri), "--before", str(before), "--after", str(after),
            *[arg for port in mri_ports[1:] for arg in ("--mri-worker-port", str(port))],
            *[arg for path in args.paths for arg in ("--path", path)], "--host", "127.0.0.1", "--mask-csrf", "--require-native",
            *(["--require-before-native"] if args.before_native_binary else []),
            "--concurrency", str(workers), "--samples", str(args.samples),
            "--warmup", str(args.warmup), "--rounds", str(args.rounds),
        ], check=True, env=compare_env)
    finally:
        for process in processes:
            stop(process)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--app", type=Path, required=True, help="staged Rails blog directory")
    parser.add_argument("--before-native-binary", type=Path, help="compare another already compiled native Ibis binary")
    parser.add_argument("--binary", type=Path, required=True, help="compiled Ibis executable")
    parser.add_argument("--compiler", type=Path, required=True, help="ORuby eval compiler")
    parser.add_argument("--mri-independent-workers", action="store_true", help="use separately booted MRI processes instead of Puma fork workers")
    parser.add_argument("--database-url", help="override staged primary database URL")
    parser.add_argument("--path", action="append", dest="paths", help="native route to benchmark (repeatable)")
    parser.add_argument("--workers", type=int, nargs="+", default=[1, 4, 8])
    parser.add_argument("--samples", type=int, default=200)
    parser.add_argument("--warmup", type=int, default=50)
    parser.add_argument("--rounds", type=int, default=5)
    parser.add_argument("--verify-catalog", action="store_true", help="verify dynamic catalog searches and parameter fallback at 1W")
    parser.add_argument("--catalog-login", action="store_true", help="benchmark with a Rails-generated catalog login session and multiple cookies")
    parser.add_argument("--verify", action="store_true", help="exercise native session tokens and temporary comment CRUD at 1W")
    args = parser.parse_args()
    if args.paths is None:
        args.paths = ["/", "/articles/1", "/articles/new", "/articles/1/edit", "/articles.json", "/articles/1.json"]
    if min(*args.workers, args.samples, args.warmup, args.rounds) < 1:
        parser.error("worker and sample counts must be positive")
    subprocess.run(["ruby", "--yjit", "-e", 'abort "YJIT disabled" unless RubyVM::YJIT.enabled?; puts RUBY_DESCRIPTION'], check=True)
    for workers in args.workers:
        benchmark(args.app.resolve(), args.binary.resolve(), args.compiler.resolve(), workers, args)


if __name__ == "__main__":
    main()
