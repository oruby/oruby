class PostsController < BlogController
  def index
    respond_json(db.execute("SELECT id, title, body FROM posts ORDER BY id"))
  end

  def show
    post = find_post(params[:id])
    post ? respond_json(post) : not_found
  end

  def create
    title, body = params.values_at(:title, :body)
    return invalid_request unless present_text?(title) && present_text?(body)

    db.execute("INSERT INTO posts (title, body) VALUES (?, ?)", [title, body])
    respond_json(find_post(db.last_insert_row_id), 201)
  end

  def update
    post = find_post(params[:id])
    return not_found unless post

    title = params.fetch(:title, post["title"])
    body = params.fetch(:body, post["body"])
    return invalid_request unless present_text?(title) && present_text?(body)

    db.execute("UPDATE posts SET title = ?, body = ? WHERE id = ?", [title, body, post["id"]])
    respond_json(find_post(post["id"]))
  end

  def destroy
    db.execute("DELETE FROM posts WHERE id = ?", [params[:id]])
    db.changes.zero? ? not_found : head(204)
  end

  private

  def find_post(id)
    db.get_first_row("SELECT id, title, body FROM posts WHERE id = ?", [id])
  end
end
