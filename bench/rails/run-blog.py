#!/usr/bin/env python3
"""Start the staged blog on MRI+YJIT and Ibis and benchmark native routes."""

import argparse
from concurrent.futures import ThreadPoolExecutor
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
             ("/articles/999999", "GET", {}, False), ("/articles/1", "HEAD", {}, True),
             ("/articles/1", "GET", {"Turbo-Frame": "article"}, False),
             ("/articles/1", "GET", {"If-None-Match": 'W/"unknown"'}, True)]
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
                if name == "content-length" and method == "HEAD":
                    continue
                if reference[1].get(name) != actual[1].get(name):
                    raise RuntimeError(f"MRI header differs: {path} {name}")
            if method == "GET":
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


def verify_catalog_queries(mri, after, relation_routes=False, optional_routes=False, locale_routes=False):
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
    if relation_routes:
        cases.extend([
            ("/catalog/organization-items?organization_id=1", True, ["Birds", "Cookbook", "Archived"]),
            ("/catalog/organization-items?organization_id=2", True, ["Atlas", "Dictionary"]),
            ("/catalog/organization-items?organization_id=01", False, ["Birds", "Cookbook"]),
            ("/catalog/unreviewed", True, ["Archived", "0 reviews"]),
            ("/catalog/filtered-reviews", False, ["Birds", "1 review"]),
        ])
    if optional_routes:
        cases.extend([
            ("/catalog/optional-items", True, ["Birds", "Atlas", "Pencil"]),
            ("/catalog/optional-items?show_archived=1", True, ["Archived"]),
            ("/catalog/optional-items?category=book", True, ["Birds", "Atlas"]),
            ("/catalog/optional-items?show_archived=0&category=book", True, ["Archived"]),
            ("/catalog/optional-items?price=900", True, ["Birds"]),
            ("/catalog/optional-items?show_archived=1&price=2500", True, ["Archived"]),
            ("/catalog/optional-items?category=book&price=900", True, ["Birds"]),
            ("/catalog/optional-items?show_archived=1&category=book&price=2500", True, ["Archived"]),
            ("/catalog/optional-items?show_archived=&category=%20", True, ["Birds", "Pencil"]),
            ("/catalog/optional-items?category=book&price=00900", False, ["Birds"]),
            ("/catalog/optional-items?category=book&category=office", False, ["Pencil"]),
            ("/catalog/optional-items?category[]=book", False, ["Birds"]),
            ("/catalog/optional-items?category=%C2%A0", False, ["Birds", "Pencil"]),
            ("/catalog/optional-items?show_archived=1&unknown=1", False, ["Archived"]),
        ])
    if locale_routes:
        cases.extend([
            ("/catalog/localized", True, ["Welcome to the catalog", "Store &amp; service"]),
            ("/catalog/localized?locale=fr", True, ["Bienvenue au catalogue", "Boutique &amp; service"]),
            ("/catalog/localized/fr", True, ["Bienvenue au catalogue", "<p>fr</p>"]),
            ("/catalog/localized/en", True, ["Welcome to the catalog", "<p>en</p>"]),
            ("/catalog/localized?locale=%20", True, ["Welcome to the catalog"]),
            ("/catalog/localized/fr?locale=en", False, ["Bienvenue au catalogue"]),
            ("/catalog/localized?locale=fr&locale=en", False, ["Welcome to the catalog"]),
            ("/catalog/localized/de", False, ["Willkommen"]),
            ("/about", True, ["About the catalog"]),
        ])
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
        if path == "/catalog/dynamic-helper" and reference[1].get("x-catalog-dynamic") != actual[1].get("x-catalog-dynamic"):
            raise RuntimeError("dynamic callback response header differs from MRI")
        if path == "/catalog/organization-items?organization_id=1" and ("Atlas" in actual[2] or "Pencil" in actual[2]):
            raise RuntimeError("joined scope ignored its organization predicate")
        if path == "/catalog/unreviewed" and ("Birds" in actual[2] or "Atlas" in actual[2]):
            raise RuntimeError("left join admitted a reviewed product")
        if path in ("/catalog/optional-items", "/catalog/optional-items?show_archived=&category=%20") and "Archived" in actual[2]:
            raise RuntimeError("blank flag incorrectly included archived products")
        if path == "/catalog/optional-items?category=book&price=900" and ("Atlas" in actual[2] or "Cookbook" in actual[2]):
            raise RuntimeError("conditional query omitted a required predicate")
        if path == "/catalog/available" and "Archived" in actual[2]:
            raise RuntimeError("boolean scope included an inactive record")
    if locale_routes:
        paths = ["/catalog/localized/en", "/catalog/localized/fr", "/catalog/localized/de", "/about"] * 3
        references = {path: masked(browser_request(mri, path, extra_headers=headers)) for path in set(paths)}
        with ThreadPoolExecutor(max_workers=6) as executor:
            for path, response in zip(paths, executor.map(lambda path: browser_request(after, path, extra_headers=headers), paths)):
                if masked(response) != references[path]:
                    raise RuntimeError(f"concurrent locale leaked between requests: {path}")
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


def verify_catalog_session(mri, after, cookie, session, signed_context=False, empty_account=False, context_routes=False, overview=False, context_update=None, policy_routes=False, policy_update=None, slug_routes=False, conditional_auth=False, relation_routes=False, optional_routes=False, notice_update=None, locale_routes=False, locale_update=None, brand_update=None):
    def parity(path, cookies, native, status, extra_headers=None):
        reference = browser_request(mri, path, cookie=cookies, extra_headers=extra_headers)
        actual = browser_request(after, path, cookie=cookies, extra_headers=extra_headers)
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
        if conditional_auth:
            conditional_path = "/catalog/conditional-items"
            member = parity(conditional_path, cookie + "; theme=dark", True, 200)
            if "Birds" not in member[2] or "Atlas" in member[2] or member[1].get("x-catalog-api"):
                raise RuntimeError("cookie authentication selected the wrong identity or API callback")
            parity(conditional_path, other_cookie, True, 200)
            parity(conditional_path, cookie, True, 200,
                   {"Accept": "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7"})
            parity(conditional_path, cookie, False, 200,
                   {"Accept": "text/html,application/json;q=0.1"})
            parity(conditional_path, None, False, 401)
            token = parity(conditional_path, cookie, False, 200,
                           {"Authorization": "Bearer catalog-fixture-token"})
            if "Atlas" not in token[2] or "Birds" in token[2] or token[1].get("x-catalog-api") != "1":
                raise RuntimeError("API token did not take precedence over the cookie")
            parity(conditional_path, None, False, 200,
                   {"Authorization": "Bearer catalog-fixture-token"})
            parity(conditional_path, cookie, False, 401,
                   {"Authorization": "Bearer invalid"})
            content = parity(conditional_path, cookie, False, 200,
                             {"Content-Type": "application/json"})
            if content[1].get("x-catalog-api") != "1":
                raise RuntimeError("API content-type callback was skipped")
        owned = parity("/catalog/signed-items/3", cookie, True, 200)
        other_owned = parity("/catalog/signed-items/2", other_cookie, True, 200)
        if "Birds" not in owned[2] or "Atlas" not in other_owned[2]:
            raise RuntimeError("native scoped resource lookup returned the wrong record")
        parity("/catalog/signed-items/6", cookie, True, 200)  # parent with no children
        if empty_account:
            empty_cookie, _ = catalog_login(mri, "catalog-fixture-empty")
            empty = parity(signed_path, empty_cookie, True, 200)
            if "Empty Account" not in empty[2] or "No products" not in empty[2]:
                raise RuntimeError("empty authenticated collection lost its request context")
            details = parity("/catalog/signed-details", cookie, True, 200)
            empty_details = parity("/catalog/signed-details", empty_cookie, True, 200)
            if "Empty Account" not in empty_details[2] or "No products" not in empty_details[2]:
                raise RuntimeError("empty authenticated detail collection lost its request context")
            if details[2].count("Second Reader") != 1 or details[2].count("Another Seller") != 1:
                raise RuntimeError("collection child projection lost or duplicated rows")
            if owned[2].count("Second Reader") != 1 or owned[2].count("Another Seller") != 1:
                raise RuntimeError("dependent child projection lost or duplicated rows")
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
    if relation_routes:
        member_paths = [
            "/catalog/linked-projects", "/catalog/subquery-projects",
            "/catalog/association-subquery-projects", "/catalog/joined-projects",
        ]
        owned_projects = "/catalog/owned-projects"
        joined_items = "/catalog/projects/1/joined-items"
        for path in member_paths:
            owner_projects = parity(path, cookie, True, 200)
            guest_projects = parity(path, other_cookie, True, 200)
            if ("Atlas Project" in owner_projects[2] or owner_projects[2].count("Bird Project") != 1 or
                    guest_projects[2].count("Bird Project") != 1 or guest_projects[2].count("Atlas Project") != 1):
                raise RuntimeError("membership relation returned duplicate or unauthorized projects")
            parity(path, None, False, 401)
            if empty_account:
                empty_projects = parity(path, empty_cookie, True, 200)
                if "Bird Project" in empty_projects[2] or "Empty Project" not in empty_projects[2]:
                    raise RuntimeError("inactive membership was included in a native relation")
        owned_projects_page = parity(owned_projects, cookie, True, 200)
        if "Bird Project" not in owned_projects_page[2] or "Duplicate Project" in owned_projects_page[2] or "Atlas Project" in owned_projects_page[2]:
            raise RuntimeError("through ownership relation or negated filter failed")
        parity(owned_projects, None, False, 401)
        parity(joined_items, cookie, True, 200)
        parity(joined_items, other_cookie, True, 200)
        parity(joined_items, None, False, 401)
        if empty_account:
            parity(joined_items, empty_cookie, False, 403)
    if optional_routes:
        optional_projects = "/catalog/optional-projects"
        notices = "/catalog/notices"
        read_notices = "/catalog/read-notices"
        owner = parity(optional_projects, cookie, True, 200)
        if "Bird Project" not in owner[2] or "Duplicate Project" in owner[2] or "Atlas Project" in owner[2]:
            raise RuntimeError("unfiltered conditional project branch selected incorrect projects")
        duplicates = parity(optional_projects + "?org=1", cookie, True, 200)
        if duplicates[2].count("Duplicate Project") != 2:
            raise RuntimeError("alternate organization branch lost valid rows")
        parity(optional_projects + "?nickname=roadmap", cookie, True, 200)
        both = parity(optional_projects + "?org=1&nickname=duplicate", cookie, True, 200)
        if both[2].count("Duplicate Project") != 2 or "Bird Project" in both[2]:
            raise RuntimeError("combined optional filters were not applied")
        empty_org = parity(optional_projects + "?org=2", cookie, True, 200)
        if "No projects" not in empty_org[2]:
            raise RuntimeError("optional organization filter bypassed membership")
        parity(optional_projects + "?org=&nickname=%20", cookie, True, 200)
        parity(optional_projects + "?org=01", cookie, False, 200)
        parity(optional_projects + "?org=1&org=2", cookie, False, 200)
        parity(optional_projects, None, False, 401)

        unread = parity(notices, cookie, True, 200)
        if ("Unread Bird" not in unread[2] or "Read Bird" in unread[2] or "Unread Atlas" in unread[2] or
                unread[2].index("New Bird") > unread[2].index("Unread Bird")):
            raise RuntimeError("default scope lost filtering or ordering")
        all_notices = parity(notices + "?all=1", cookie, True, 200)
        if "Read Bird" not in all_notices[2] or "Read Atlas" in all_notices[2]:
            raise RuntimeError("unscope did not preserve the account predicate")
        read = parity(read_notices, cookie, True, 200)
        if "Read Bird" not in read[2] or "Unread Bird" in read[2] or "New Bird" in read[2]:
            raise RuntimeError("read-notices scope did not replace the default predicate")
        parity(notices + "?all=%20", cookie, True, 200)
        other_notices = parity(notices + "?all=1", other_cookie, True, 200)
        if "Read Atlas" not in other_notices[2] or "Read Bird" in other_notices[2]:
            raise RuntimeError("default scope query returned another account's notices")
        parity(notices, None, False, 401)
        parity("/catalog/dynamic-notices", cookie, False, 200)
        if notice_update:
            try:
                notice_update(True)
                updated = parity(notices, cookie, True, 200)
                changed = parity(read_notices, cookie, True, 200)
                if "Unread Bird" in updated[2] or "Unread Bird" not in changed[2]:
                    raise RuntimeError("compiled default scope did not observe a live read-state change")
            finally:
                notice_update(False)
    if locale_routes:
        localized = "/catalog/localized-member"
        branded = "/catalog/branded"
        organization_brand = "/catalog/organization-branded/1"
        default_member = parity(localized, cookie, True, 200)
        french_member = parity(localized, other_cookie, True, 200)
        if "Your books" not in default_member[2] or "Birds" not in default_member[2] or "Vos livres" not in french_member[2] or "Atlas" not in french_member[2]:
            raise RuntimeError("persisted locale selected an incorrect language or account")
        override = parity(localized + "/fr", cookie, True, 200)
        if "Vos livres" not in override[2] or "Birds" not in override[2]:
            raise RuntimeError("explicit locale did not override the account preference")
        parity(localized + "?locale=en", other_cookie, True, 200)
        disallowed = parity(localized + "?locale=zz", other_cookie, True, 200)
        if "Vos livres" not in disallowed[2]:
            raise RuntimeError("locale allowlist did not retain the account preference")
        parity(localized + "/de", cookie, False, 200)
        parity(localized, None, False, 401)
        north = parity(branded, cookie, True, 200)
        local = parity(branded + "/fr", cookie, True, 200, {"Host": "localhost"})
        if "North Store &amp; Co" not in north[2] or "ocean" not in north[2] or "Local Brand &lt;Demo&gt;" not in local[2] or "Boutique &amp; service" not in local[2]:
            raise RuntimeError("request host or locale did not select the correct branding")
        parity(branded, cookie, False, 200, {"X-Forwarded-Host": "localhost"})
        parity(branded, cookie, False, 200, {"Host": "LOCALHOST"})
        parity(branded, cookie, False, 404, {"Host": "unknown.example"})
        parity(branded, None, False, 401)
        owned_brand = parity(organization_brand, cookie, True, 200)
        if "North Store &amp; Co" not in owned_brand[2]:
            raise RuntimeError("organization branding projection was incorrect")
        parity("/catalog/organization-branded/2", cookie, False, 404)
        parity("/catalog/organization-branded/2", other_cookie, True, 200)
        if locale_update:
            try:
                locale_update("fr")
                changed = parity(localized, cookie, True, 200)
                if "Vos livres" not in changed[2] or "Birds" not in changed[2]:
                    raise RuntimeError("native locale cached the old account preference")
                locale_update(None)
                reset = parity(localized, cookie, True, 200)
                if "Your books" not in reset[2]:
                    raise RuntimeError("nullable language failed to select the default locale")
            finally:
                locale_update("en")
        if brand_update:
            try:
                brand_update(True)
                for path in (branded, organization_brand):
                    changed = parity(path, cookie, True, 200)
                    if "Updated &amp; Store" not in changed[2] or "garden" not in changed[2]:
                        raise RuntimeError("native branding cached old values")
            finally:
                brand_update(False)
        parity("/about", cookie, True, 200)
    if context_routes:
        workspace = "/catalog/organizations/1/projects/1/items"
        project = "/catalog/projects/1/items"
        for path in (workspace, project):
            authorized = parity(path, cookie, True, 200)
            if ("Bird Organization / Bird Project" not in authorized[2] or
                    "Birds" not in authorized[2] or "Atlas" in authorized[2]):
                raise RuntimeError("request context selected another organization's resources")
            parity(path, None, False, 401)
        parity("/catalog/organizations/2/projects/2/items", other_cookie, True, 200)
        parity("/catalog/projects/2/items", other_cookie, True, 200)
        parity("/catalog/organizations/2/projects/2/items", cookie, False, 404)
        parity("/catalog/organizations/1/projects/2/items", cookie, False, 403)
        parity("/catalog/projects/2/items", cookie, False, 403)
        parity(project, other_cookie, False, 403)
        parity("/catalog/projects/999999/items", cookie, False, 404)
        parity("/catalog/projects/01/items", cookie, False, 200)
        parity(workspace + "?project_id=2", cookie, False, 200)
        if overview:
            overview_path = "/catalog/organizations/1/projects/1/overview"
            summary = parity(overview_path, cookie, True, 200)
            if "Bird Organization / Bird Project" not in summary[2]:
                raise RuntimeError("context-only page lost its request records")
            parity(overview_path, other_cookie, False, 404)
        if context_update:
            try:
                context_update(7)
                if relation_routes:
                    lost = parity(owned_projects, cookie, True, 200)
                    gained = parity(owned_projects, other_cookie, True, 200)
                    if "No projects" not in lost[2] or "Bird Project" not in gained[2]:
                        raise RuntimeError("through association did not observe the current owner")
                parity(workspace, cookie, False, 404)
                parity(project, cookie, False, 403)
                parity(workspace, other_cookie, True, 200)
                parity(project, other_cookie, True, 200)
                if slug_routes:
                    parity("/catalog/tenants/bird/projects/roadmap/items", cookie, False, 404)
                    parity("/catalog/tenants/bird/projects/roadmap/items", other_cookie, True, 200)
            finally:
                context_update(42)
            parity(workspace, cookie, True, 200)
            parity(project, cookie, True, 200)
        if empty_account:
            empty = parity("/catalog/organizations/3/projects/3/items", empty_cookie, True, 200)
            if "Empty Organization / Empty Project" not in empty[2] or "No products" not in empty[2]:
                raise RuntimeError("empty context-scoped collection lost its request context")
            parity("/catalog/projects/3/items", empty_cookie, True, 200)
    if policy_routes:
        shared = "/catalog/projects/1/shared-items"
        shared_overview = "/catalog/projects/1/shared-overview"
        for path in (shared, shared_overview):
            parity(path, cookie, True, 200)
            guest = parity(path, other_cookie, True, 200)
            if "Bird Organization / Bird Project" not in guest[2] or "Atlas Member" not in guest[2]:
                raise RuntimeError("active shared membership did not grant the correct context")
            parity(path, None, False, 401)
            parity(path, empty_cookie, False, 403)
        parity("/catalog/projects/2/shared-items", cookie, False, 403)
        parity("/catalog/projects/2/shared-items", other_cookie, True, 200)
        parity("/catalog/projects/3/shared-items", empty_cookie, True, 200)
        parity("/catalog/projects/999999/shared-items", cookie, False, 404)
        if policy_update:
            try:
                policy_update(False)
                if optional_routes:
                    no_membership = parity(optional_projects + "?org=1", other_cookie, True, 200)
                    if "No projects" not in no_membership[2]:
                        raise RuntimeError("conditional route cached a revoked membership")
                if relation_routes:
                    parity(joined_items, other_cookie, False, 403)
                    for path in member_paths:
                        revoked = parity(path, other_cookie, True, 200)
                        if "Bird Project" in revoked[2] or "Atlas Project" not in revoked[2]:
                            raise RuntimeError("native relation cached a revoked membership")
                parity(shared, other_cookie, False, 403)
                parity(shared_overview, other_cookie, False, 403)
                parity(shared, cookie, True, 200)
                if slug_routes:
                    parity("/catalog/lookup/bird/roadmap/shared-items", other_cookie, False, 403)
                    parity("/catalog/lookup/bird/roadmap/shared-items", cookie, True, 200)
            finally:
                policy_update(True)
            parity(shared, other_cookie, True, 200)
            parity(shared_overview, other_cookie, True, 200)
            if relation_routes:
                parity(joined_items, other_cookie, True, 200)
                for path in member_paths:
                    restored = parity(path, other_cookie, True, 200)
                    if "Bird Project" not in restored[2]:
                        raise RuntimeError("restored membership was not visible")
            if slug_routes:
                try:
                    policy_update(False, 42)
                    parity("/catalog/lookup/bird/roadmap/shared-items", cookie, True, 200)
                    parity(shared, cookie, False, 403)
                finally:
                    policy_update(True, 42)
    if slug_routes:
        tenant = "/catalog/tenants/bird/projects/roadmap/items"
        slug = "/catalog/lookup/bird/roadmap/shared-items"
        for path in (tenant, slug):
            response = parity(path, cookie, True, 200)
            if "Bird Organization / Bird Project" not in response[2] or "Birds" not in response[2] or "Atlas" in response[2]:
                raise RuntimeError("slug lookup returned the wrong scoped resources")
            parity(path, None, False, 401)
        parity("/catalog/tenants/BIRD/projects/ROADMAP/items", cookie, True, 200)
        parity("/catalog/lookup/BIRD/ROADMAP/shared-items", cookie, True, 200)
        parity("/catalog/tenants/atlas/projects/roadmap/items", other_cookie, True, 200)
        parity("/catalog/tenants/atlas/projects/roadmap/items", cookie, False, 404)
        parity(tenant, other_cookie, False, 404)
        parity(slug, other_cookie, True, 200)
        parity(slug, empty_cookie, False, 403)
        parity("/catalog/lookup/atlas/roadmap/shared-items", cookie, False, 403)
        parity("/catalog/tenants/empty/projects/roadmap/items", empty_cookie, True, 200)
        parity("/catalog/tenants/bird/projects/missing/items", cookie, False, 404)
        parity("/catalog/lookup/bird/missing/shared-items", cookie, False, 404)
        parity("/catalog/tenants/bird/projects/duplicate/items", cookie, False, 200)
        parity("/catalog/lookup/bird/duplicate/shared-items", cookie, False, 200)
        parity(tenant + "?shortcode=atlas", cookie, False, 200)
        parity("/catalog/tenants/%62ird/projects/roadmap/items", cookie, False, 200)
        earlier = parity("/catalog/tenants/help/projects/info/items", cookie, False, 200)
        if "Request-dependent" not in earlier[2]:
            raise RuntimeError("native slug route shadowed an earlier literal Rails route")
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
        if conditional_auth:
            parity("/catalog/conditional-items", cookie, False, 401)
            parity("/catalog/conditional-items", other_cookie, True, 200)
    if context_routes:
        parity(workspace, cookie, False, 401)
        parity(project, cookie, False, 401)
    if policy_routes:
        parity(shared, cookie, False, 401)
        parity(shared_overview, cookie, False, 401)
    if locale_routes:
        for path in (localized, branded, organization_brand):
            parity(path, cookie, False, 401)
    if optional_routes:
        for path in (optional_projects, notices, notices + "?all=1", read_notices):
            parity(path, cookie, False, 401)
    if relation_routes:
        for path in member_paths + [owned_projects, joined_items]:
            parity(path, cookie, False, 401)
    if slug_routes:
        parity(tenant, cookie, False, 401)
        parity(slug, cookie, False, 401)
    print("Rails login, multiple cookies, native session and CurrentAttributes pages, account isolation, invalid/duplicate cookies, flash and live revocation verified.", flush=True)
    if context_routes:
        print("Scoped tenant/project lookups, authorization guards, live ownership transfer and empty contexts verified.", flush=True)
    if policy_routes:
        print("Direct and scoped membership predicates, shared access and live permission revocation verified.", flush=True)
    if locale_routes:
        print("Runtime locale selection, missing translations, host and organization branding, and live preference/branding changes verified.", flush=True)
    if optional_routes:
        print("Optional query branches, default scope ordering, unscope, malformed query fallback and live read-state changes verified.", flush=True)
    if relation_routes:
        print("Through associations, nested joins, explicit and implicit subqueries, distinct rows and live membership/ownership changes verified.", flush=True)
    if conditional_auth:
        print("Conditional cookie/API authentication, token precedence, API callback and live revocation verified.", flush=True)
    if slug_routes:
        print("Association-scoped and composite slug lookups, ambiguous rows and Rails route precedence verified.", flush=True)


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
        relation_routes = (app / "app/views/catalog/linked_projects.html.erb").exists()
        optional_routes = (app / "app/views/catalog/optional_items.html.erb").exists()
        locale_routes = (app / "app/views/catalog/localized.html.erb").exists()
        if args.verify_catalog and workers == 1:
            verify_catalog_queries(mri, after, relation_routes, optional_routes, locale_routes)
        compare_env = None
        if args.catalog_login:
            cookie, session = catalog_login(mri)
            if workers == 1:
                signed_context = (app / "app/views/catalog/signed_members.html.erb").exists()
                catalog_controller = app / "app/controllers/catalog_controller.rb"
                empty_account = catalog_controller.exists() and "catalog-fixture-empty" in catalog_controller.read_text()
                context_routes = (app / "app/views/catalog/workspace_items.html.erb").exists()
                overview = (app / "app/views/catalog/workspace_overview.html.erb").exists()
                def context_update(account_id):
                    subprocess.run(
                        ["ruby", "-S", "bundle", "exec", "rails", "runner",
                         f"Organization.find(1).update!(account_id: {account_id})"],
                        cwd=app, env=env, check=True, stdout=subprocess.DEVNULL,
                    )
                policy_routes = (app / "app/views/catalog/shared_items.html.erb").exists()
                def policy_update(active, account_id=7):
                    value = "true" if active else "false"
                    subprocess.run(
                        ["ruby", "-S", "bundle", "exec", "rails", "runner",
                         f"Membership.find_by!(project_id: 1, account_id: {account_id}).update!(active: {value})"],
                        cwd=app, env=env, check=True, stdout=subprocess.DEVNULL,
                    )
                slug_routes = (app / "app/views/catalog/tenant_items.html.erb").exists()
                conditional_auth = (app / "app/views/catalog/conditional_items.html.erb").exists()
                def notice_update(read):
                    value = "Time.utc(2026, 1, 1)" if read else "nil"
                    subprocess.run(
                        ["ruby", "-S", "bundle", "exec", "rails", "runner",
                         f'Notice.unscoped.find_by!(account_id: 42, title: "Unread Bird").update!(read_at: {value})'],
                        cwd=app, env=env, check=True, stdout=subprocess.DEVNULL,
                    )
                def locale_update(language):
                    value = "nil" if language is None else repr(language)
                    subprocess.run(["ruby", "-S", "bundle", "exec", "rails", "runner",
                                    f"Account.find(42).update!(language: {value})"],
                                   cwd=app, env=env, check=True, stdout=subprocess.DEVNULL)
                def brand_update(updated):
                    name, theme = ("Updated & Store", "garden") if updated else ("North Store & Co", "ocean")
                    subprocess.run(["ruby", "-S", "bundle", "exec", "rails", "runner",
                                    f'Branding.find_by!(domain: "127.0.0.1").update!(name: {name!r}, theme: {theme!r})'],
                                   cwd=app, env=env, check=True, stdout=subprocess.DEVNULL)
                verify_catalog_session(mri, after, cookie, session, signed_context, empty_account,
                                       context_routes, overview, context_update if context_routes else None,
                                       policy_routes, policy_update if policy_routes else None, slug_routes, conditional_auth, relation_routes, optional_routes, notice_update if optional_routes else None,
                                       locale_routes, locale_update if locale_routes else None, brand_update if locale_routes else None)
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
