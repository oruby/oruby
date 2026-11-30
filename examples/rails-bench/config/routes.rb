Rails.application.routes.draw do
  get "/health", to: proc { [200, { "content-type" => "application/json" }, ['{"status":"ok"}']] }
  root "posts#index"
  resources :posts do
    resources :comments, only: [:create, :destroy]
  end
end
