class CommentsController < BlogController
  before_action :require_post

  def index
    respond_json(db.execute("SELECT id, post_id, body FROM comments WHERE post_id = ? ORDER BY id", [params[:post_id]]))
  end

  def show
    comment = find_comment(params[:id])
    comment ? respond_json(comment) : not_found
  end

  def create
    body = params[:body]
    return invalid_request unless present_text?(body)

    db.execute("INSERT INTO comments (post_id, body) VALUES (?, ?)", [params[:post_id], body])
    respond_json(find_comment(db.last_insert_row_id), 201)
  end

  def update
    comment = find_comment(params[:id])
    return not_found unless comment

    body = params.fetch(:body, comment["body"])
    return invalid_request unless present_text?(body)

    db.execute("UPDATE comments SET body = ? WHERE id = ? AND post_id = ?", [body, comment["id"], params[:post_id]])
    respond_json(find_comment(comment["id"]))
  end

  def destroy
    db.execute("DELETE FROM comments WHERE id = ? AND post_id = ?", [params[:id], params[:post_id]])
    db.changes.zero? ? not_found : head(204)
  end

  private

  def require_post
    not_found unless db.get_first_row("SELECT id FROM posts WHERE id = ?", [params[:post_id]])
  end

  def find_comment(id)
    db.get_first_row("SELECT id, post_id, body FROM comments WHERE id = ? AND post_id = ?", [id, params[:post_id]])
  end
end
