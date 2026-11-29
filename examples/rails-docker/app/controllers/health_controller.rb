class HealthController < BlogController
  def show
    score = db.get_first_row("SELECT 42 AS score").fetch("score")
    respond_json({ status: score == 42 ? "ok" : "error", score: score })
  end
end
