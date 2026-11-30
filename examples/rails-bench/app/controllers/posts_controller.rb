class PostsController < ApplicationController
  before_action :set_post, only: %i[show edit update destroy]

  def index
    @posts = Post.order(:id).limit(20)
    respond_to do |format|
      format.html
      format.json { render json: @posts }
    end
  end

  def show
    @comments = @post.comments.order(:id)
    respond_to do |format|
      format.html
      format.json { render json: @post.as_json.merge("comments" => @comments.as_json) }
    end
  end

  def new
    @post = Post.new
  end

  def edit; end

  def create
    @post = Post.new(post_params)
    respond_to do |format|
      if @post.save
        format.html { redirect_to @post, notice: "Post created." }
        format.json { render json: @post, status: :created }
      else
        format.html { render :new, status: :unprocessable_entity }
        format.json { render json: { errors: @post.errors }, status: :unprocessable_entity }
      end
    end
  end

  def update
    respond_to do |format|
      if @post.update(post_params)
        format.html { redirect_to @post, notice: "Post updated." }
        format.json { render json: @post }
      else
        format.html { render :edit, status: :unprocessable_entity }
        format.json { render json: { errors: @post.errors }, status: :unprocessable_entity }
      end
    end
  end

  def destroy
    @post.destroy
    respond_to do |format|
      format.html { redirect_to posts_path, notice: "Post deleted." }
      format.json { head :no_content }
    end
  end

  private

  def set_post
    @post = Post.find(params[:id])
  end

  def post_params
    params.expect(post: %i[title body])
  end
end
