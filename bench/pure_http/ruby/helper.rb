module PureHTTP
  def self.build_payload(method, path, id)
    sig = Digest::SHA256.hexdigest("#{method}:#{path}:#{id}")
    {
      "ok" => true,
      "method" => method,
      "path" => path,
      "id" => id,
      "sig" => sig
    }
  end
end
