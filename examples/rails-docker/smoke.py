"""Exercise the blog against a running container with a fresh database."""

import json
import sys
from time import perf_counter
from urllib.error import HTTPError
from urllib.request import Request, urlopen


def request(method, path, expected_status, payload=None):
    data = None if payload is None else json.dumps(payload).encode()
    headers = {"Accept": "application/json"}
    if data is not None:
        headers["Content-Type"] = "application/json"

    req = Request(sys.argv[1].rstrip("/") + path, data, headers, method=method)
    try:
        response = urlopen(req, timeout=5)
    except HTTPError as error:
        response = error
    with response:
        body = response.read()
        assert response.status == expected_status, (method, path, response.status, body)
        if expected_status == 204:
            assert body == b"", (method, path, body)
            return None
        assert response.headers.get_content_type() == "application/json", (method, path, body)
        return json.loads(body)


start = perf_counter()
assert request("GET", "/health", 200) == {"status": "ok", "score": 42}
assert request("GET", "/posts", 200) == []
assert "error" in request("POST", "/posts", 422, {"title": ""})

post_fields = {"title": "Rails' first post", "body": "SQLite-backed content"}
post = request("POST", "/posts", 201, post_fields)
post_path = f"/posts/{post['id']}"
assert post == {"id": post["id"], **post_fields}
assert request("GET", "/posts", 200) == [post]
assert request("GET", post_path, 200) == post
post["title"] = "Updated title"
assert request("PATCH", post_path, 200, {"title": post["title"]}) == post
assert request("GET", post_path, 200) == post

comments_path = post_path + "/comments"
assert request("GET", comments_path, 200) == []
comment = request("POST", comments_path, 201, {"body": "First comment"})
comment_path = f"{comments_path}/{comment['id']}"
assert comment == {"id": comment["id"], "post_id": post["id"], "body": "First comment"}
assert request("GET", comments_path, 200) == [comment]
assert request("GET", comment_path, 200) == comment
comment["body"] = "Edited comment"
assert request("PATCH", comment_path, 200, {"body": comment["body"]}) == comment
assert request("GET", comment_path, 200) == comment
request("DELETE", comment_path, 204)
assert request("GET", comment_path, 404) == {"error": "not found"}
assert request("GET", comments_path, 200) == []

request("POST", comments_path, 201, {"body": "Deleted with the post"})
request("DELETE", post_path, 204)
assert request("GET", post_path, 404) == {"error": "not found"}
assert request("GET", comments_path, 404) == {"error": "not found"}
assert request("GET", "/posts", 200) == []
print(f"Health and JSON CRUD passed in {perf_counter() - start:.3f}s")
