require "json"

class BlogController < ActionController::API
  private

  def db
    BlogStore.db
  end

  def respond_json(data, status = 200)
    render body: JSON.generate(data), content_type: "application/json", status: status
  end

  def not_found
    respond_json({ error: "not found" }, 404)
  end

  def invalid_request
    respond_json({ error: "required fields must be nonempty strings" }, 422)
  end

  def present_text?(value)
    value.is_a?(String) && !value.strip.empty?
  end
end
