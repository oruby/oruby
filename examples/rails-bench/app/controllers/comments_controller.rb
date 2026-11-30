class CommentsController < ApplicationController
  def create
    @post = Post.find(params[:post_id])
    @comment = @post.comments.build(params.expect(comment: [:body]))
    respond_to do |format|
      if @comment.save
        format.html { redirect_to @post, notice: "Comment added." }
        format.json { render json: @comment, status: :created }
      else
        format.html { redirect_to @post, alert: "Comment can't be blank." }
        format.json { render json: { errors: @comment.errors }, status: :unprocessable_entity }
      end
    end
  end

  def destroy
    @post = Post.find(params[:post_id])
    @post.comments.find(params[:id]).destroy
    respond_to do |format|
      format.html { redirect_to @post, notice: "Comment deleted." }
      format.json { head :no_content }
    end
  end
end
