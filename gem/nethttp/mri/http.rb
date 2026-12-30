# frozen_string_literal: true

# Ruby 4.1.0's net/http.rb and net/http/*.rb without its documentation:
# scripts/gen_release_libs.rb writes this file.
require 'net/protocol'
require 'uri'
autoload :OpenSSL, 'openssl'

module Net

  class HTTPBadResponse < StandardError; end
  class HTTPHeaderSyntaxError < StandardError; end

  class HTTP < Protocol

    VERSION = "0.11.1"
    HTTPVersion = '1.1'
    begin
      require 'zlib'
      HAVE_ZLIB=true
    rescue LoadError
      HAVE_ZLIB=false
    end

    def HTTP.version_1_2
      true
    end

    def HTTP.version_1_2?
      true
    end

    def HTTP.version_1_1?
      false
    end

    class << HTTP
      alias is_version_1_1? version_1_1?
      alias is_version_1_2? version_1_2?
    end

    def HTTP.get_print(uri_or_host, path_or_headers = nil, port = nil)
      get_response(uri_or_host, path_or_headers, port) {|res|
        res.read_body do |chunk|
          $stdout.print chunk
        end
      }
      nil
    end

    def HTTP.get(uri_or_host, path_or_headers = nil, port = nil)
      get_response(uri_or_host, path_or_headers, port).body
    end

    def HTTP.get_response(uri_or_host, path_or_headers = nil, port = nil, &block)
      if path_or_headers && !path_or_headers.is_a?(Hash)
        host = uri_or_host
        path = path_or_headers
        new(host, port || HTTP.default_port).start {|http|
          return http.request_get(path, &block)
        }
      else
        uri = uri_or_host
        headers = path_or_headers
        start(uri.hostname, uri.port,
              :use_ssl => uri.scheme == 'https') {|http|
          return http.request_get(uri, headers, &block)
        }
      end
    end

    def HTTP.post(url, data, header = nil)
      start(url.hostname, url.port,
            :use_ssl => url.scheme == 'https' ) {|http|
        http.post(url, data, header)
      }
    end

    def HTTP.post_form(url, params)
      req = Post.new(url)
      req.form_data = params
      req.basic_auth url.user, url.password if url.user
      start(url.hostname, url.port,
            :use_ssl => url.scheme == 'https' ) {|http|
        http.request(req)
      }
    end

    def HTTP.put(url, data, header = nil)
      start(url.hostname, url.port,
            :use_ssl => url.scheme == 'https' ) {|http|
        http.put(url, data, header)
      }
    end

    def HTTP.default_port
      http_default_port()
    end

    def HTTP.http_default_port
      80
    end

    def HTTP.https_default_port
      443
    end

    def HTTP.socket_type
      BufferedIO
    end

    def HTTP.start(address, *arg, &block)
      arg.pop if opt = Hash.try_convert(arg[-1])
      port, p_addr, p_port, p_user, p_pass = *arg
      p_addr = :ENV if arg.size < 2
      port = https_default_port if !port && opt && opt[:use_ssl]
      http = new(address, port, p_addr, p_port, p_user, p_pass)
      http.ipaddr = opt[:ipaddr] if opt && opt[:ipaddr]

      if opt
        if opt[:use_ssl]
          opt = {verify_mode: OpenSSL::SSL::VERIFY_PEER}.update(opt)
        end
        http.methods.grep(/\A(\w+)=\z/) do |meth|
          key = $1.to_sym
          opt.key?(key) or next
          http.__send__(meth, opt[key])
        end
      end

      http.start(&block)
    end

    class << HTTP
      alias newobj new
    end

    def HTTP.new(address, port = nil, p_addr = :ENV, p_port = nil, p_user = nil, p_pass = nil, p_no_proxy = nil, p_use_ssl = nil)
      http = super address, port

      if proxy_class? then
        http.proxy_from_env = @proxy_from_env
        http.proxy_address  = @proxy_address
        http.proxy_port     = @proxy_port
        http.proxy_user     = @proxy_user
        http.proxy_pass     = @proxy_pass
        http.proxy_use_ssl  = @proxy_use_ssl
      elsif p_addr == :ENV then
        http.proxy_from_env = true
      else
        if p_addr && p_no_proxy && !URI::Generic.use_proxy?(address, address, port, p_no_proxy)
          p_addr = nil
          p_port = nil
          p_user = nil
          p_pass = nil
        end
        http.proxy_address = p_addr
        http.proxy_port    = p_port || default_port
        http.proxy_user    = p_user
        http.proxy_pass    = p_pass
        http.proxy_use_ssl = p_use_ssl
      end

      http
    end

    class << HTTP

      attr_accessor :default_configuration
    end

    def initialize(address, port = nil)
      defaults = {
        keep_alive_timeout: 2,
        close_on_empty_response: false,
        open_timeout: 60,
        read_timeout: 60,
        write_timeout: 60,
        continue_timeout: nil,
        max_retries: 1,
        debug_output: nil,
        response_body_encoding: false,
        ignore_eof: true
      }
      options = defaults.merge(self.class.default_configuration || {})

      @address = address
      @port    = (port || HTTP.default_port)
      @ipaddr = nil
      @local_host = nil
      @local_port = nil
      @curr_http_version = HTTPVersion
      @keep_alive_timeout = options[:keep_alive_timeout]
      @last_communicated = nil
      @close_on_empty_response = options[:close_on_empty_response]
      @socket  = nil
      @started = false
      @open_timeout = options[:open_timeout]
      @read_timeout = options[:read_timeout]
      @write_timeout = options[:write_timeout]
      @continue_timeout = options[:continue_timeout]
      @max_retries = options[:max_retries]
      @debug_output = options[:debug_output]
      @response_body_encoding = options[:response_body_encoding]
      @ignore_eof = options[:ignore_eof]
      @tcpsocket_supports_open_timeout = nil

      @proxy_from_env = false
      @proxy_uri      = nil
      @proxy_address  = nil
      @proxy_port     = nil
      @proxy_user     = nil
      @proxy_pass     = nil
      @proxy_use_ssl  = nil

      @use_ssl = false
      @ssl_context = nil
      @ssl_session = nil
      @sspi_enabled = false
      SSL_IVNAMES.each do |ivname|
        instance_variable_set ivname, nil
      end
    end

    def inspect
      "#<#{self.class} #{@address}:#{@port} open=#{started?}>"
    end

    def set_debug_output(output)
      warn 'Net::HTTP#set_debug_output called after HTTP started', uplevel: 1 if started?
      @debug_output = output
    end

    attr_reader :address

    attr_reader :port

    attr_accessor :local_host

    attr_accessor :local_port

    attr_reader :response_body_encoding

    def response_body_encoding=(value)
      value = Encoding.find(value) if value.is_a?(String)
      @response_body_encoding = value
    end

    attr_writer :proxy_from_env

    attr_writer :proxy_address

    attr_writer :proxy_port

    attr_writer :proxy_user

    attr_writer :proxy_pass

    attr_writer :proxy_use_ssl

    def ipaddr
      started? ?  @socket.io.peeraddr[3] : @ipaddr
    end

    def ipaddr=(addr)
      raise IOError, "ipaddr value changed, but session already started" if started?
      @ipaddr = addr
    end

    attr_accessor :open_timeout

    attr_reader :read_timeout

    attr_reader :write_timeout

    def max_retries=(retries)
      retries = retries.to_int
      if retries < 0
        raise ArgumentError, 'max_retries should be non-negative integer number'
      end
      @max_retries = retries
    end

    attr_reader :max_retries

    def read_timeout=(sec)
      @socket.read_timeout = sec if @socket
      @read_timeout = sec
    end

    def write_timeout=(sec)
      @socket.write_timeout = sec if @socket
      @write_timeout = sec
    end

    attr_reader :continue_timeout

    def continue_timeout=(sec)
      @socket.continue_timeout = sec if @socket
      @continue_timeout = sec
    end

    attr_accessor :keep_alive_timeout

    attr_accessor :ignore_eof

    def started?
      @started
    end

    alias active? started?

    attr_accessor :close_on_empty_response

    def use_ssl?
      @use_ssl
    end

    def use_ssl=(flag)
      flag = flag ? true : false
      if started? and @use_ssl != flag
        raise IOError, "use_ssl value changed, but session already started"
      end
      @use_ssl = flag
    end

    SSL_ATTRIBUTES = [
      :ca_file,
      :ca_path,
      :cert,
      :cert_store,
      :ciphers,
      :extra_chain_cert,
      :key,
      :ssl_timeout,
      :ssl_version,
      :min_version,
      :max_version,
      :verify_callback,
      :verify_depth,
      :verify_mode,
      :verify_hostname,
    ].freeze

    SSL_IVNAMES = SSL_ATTRIBUTES.map { |a| "@#{a}".to_sym }.freeze

    ipv4_octet = /0|1(?:[0-9][0-9]?)?|2(?:[0-4][0-9]?|5[0-5]?|[6-9])?|[3-9][0-9]?/
    hex16 = /[0-9A-Fa-f]{1,4}/
    hex16_group = /(?:#{hex16}(?::#{hex16})*)?/
    dotted_quad = /\d+\.\d+\.\d+\.\d+/
    zone_id = /%[-0-9A-Za-z._~]+/

    IPV4_ADDRESS = /\A(?:#{ipv4_octet})\.(?:#{ipv4_octet})\.(?:#{ipv4_octet})\.(?:#{ipv4_octet})\z/

    IPV6_ADDRESS = /\A(?:
        (?:#{hex16}:){7}#{hex16}                                            # a:b:c:d:e:f:g:h
      | #{hex16_group}::#{hex16_group}                                      # a::b
      | (?:#{hex16}:){6}#{dotted_quad}                                      # a:b:c:d:e:f:w.x.y.z
      | #{hex16_group}::(?:#{hex16}:)*#{dotted_quad}                        # a::b:w.x.y.z
      | [Ff][Ee]80(?::#{hex16}){7}#{zone_id}                                # fe80:b:c:d:e:f:g:h%em1
      | [Ff][Ee]80:(?:#{hex16_group}::#{hex16_group}|:#{hex16_group})?:#{hex16}#{zone_id} # fe80::b%em1
    )\z/x

    private_constant :IPV4_ADDRESS, :IPV6_ADDRESS

    attr_accessor :ca_file

    attr_accessor :ca_path

    attr_accessor :cert

    attr_accessor :cert_store

    attr_accessor :ciphers

    attr_accessor :extra_chain_cert

    attr_accessor :key

    attr_accessor :ssl_timeout

    attr_accessor :ssl_version

    attr_accessor :min_version

    attr_accessor :max_version

    attr_accessor :verify_callback

    attr_accessor :verify_depth

    attr_accessor :verify_mode

    attr_accessor :verify_hostname

    def peer_cert
      if not use_ssl? or not @socket
        return nil
      end
      @socket.io.peer_cert
    end

    def start
      raise IOError, 'HTTP session already opened' if @started
      if block_given?
        begin
          do_start
          return yield(self)
        ensure
          do_finish
        end
      end
      do_start
      self
    end

    def finish
      raise IOError, 'HTTP session not yet started' unless started?
      do_finish
    end

    def do_start
      connect
      @started = true
    end
    private :do_start

    def connect
      if use_ssl?

        @ssl_context = OpenSSL::SSL::SSLContext.new
      end

      if proxy? then
        conn_addr = proxy_address
        conn_port = proxy_port
      else
        conn_addr = conn_address
        conn_port = port
      end

      debug "opening connection to #{conn_addr}:#{conn_port}..."
      begin
        s = timeouted_connect(conn_addr, conn_port)
      rescue => e
        if (defined?(IO::TimeoutError) && e.is_a?(IO::TimeoutError)) || e.is_a?(Errno::ETIMEDOUT)
          e = Net::OpenTimeout.new(e)
        end
        raise e, "Failed to open TCP connection to " +
          "#{conn_addr}:#{conn_port} (#{e.message})"
      end
      s.setsockopt(Socket::IPPROTO_TCP, Socket::TCP_NODELAY, 1)
      debug "opened"
      if use_ssl?
        if proxy?
          if @proxy_use_ssl
            proxy_sock = OpenSSL::SSL::SSLSocket.new(s)
            ssl_socket_connect(proxy_sock, @open_timeout)
          else
            proxy_sock = s
          end
          proxy_sock = BufferedIO.new(proxy_sock, read_timeout: @read_timeout,
                                      write_timeout: @write_timeout,
                                      continue_timeout: @continue_timeout,
                                      debug_output: @debug_output)
          if /[\r\n]/.match?("#{conn_address}:#{@port}")
            raise ArgumentError, "address and port cannot include CR/LF"
          end
          if /[\r\n]/.match?(@address)
            raise ArgumentError, "address cannot include CR/LF"
          end
          buf = +"CONNECT #{conn_address}:#{@port} HTTP/#{HTTPVersion}\r\n" \
            "Host: #{@address}:#{@port}\r\n"
          if proxy_user
            credential = ["#{proxy_user}:#{proxy_pass}"].pack('m0')
            buf << "Proxy-Authorization: Basic #{credential}\r\n"
          end
          buf << "\r\n"
          proxy_sock.write(buf)
          HTTPResponse.read_new(proxy_sock).value

        end

        ssl_parameters = Hash.new
        iv_list = instance_variables
        SSL_IVNAMES.each_with_index do |ivname, i|
          if iv_list.include?(ivname)
            value = instance_variable_get(ivname)
            unless value.nil?
              ssl_parameters[SSL_ATTRIBUTES[i]] = value
            end
          end
        end
        @ssl_context.set_params(ssl_parameters)
        unless @ssl_context.session_cache_mode.nil?
          @ssl_context.session_cache_mode =
              OpenSSL::SSL::SSLContext::SESSION_CACHE_CLIENT |
                  OpenSSL::SSL::SSLContext::SESSION_CACHE_NO_INTERNAL_STORE
        end
        if @ssl_context.respond_to?(:session_new_cb)
          @ssl_context.session_new_cb = proc {|sock, sess| @ssl_session = sess }
        end

        verify_hostname = @ssl_context.verify_hostname

        case @address
        when IPV4_ADDRESS, IPV6_ADDRESS

          @ssl_context.verify_hostname = false
        else
          ssl_host_address = @address
        end

        debug "starting SSL for #{conn_addr}:#{conn_port}..."
        s = OpenSSL::SSL::SSLSocket.new(s, @ssl_context)
        s.sync_close = true
        s.hostname = ssl_host_address if s.respond_to?(:hostname=) && ssl_host_address

        if @ssl_session and
           Process.clock_gettime(Process::CLOCK_REALTIME) < @ssl_session.time.to_f + @ssl_session.timeout
          s.session = @ssl_session
        end
        ssl_socket_connect(s, @open_timeout)
        if (@ssl_context.verify_mode != OpenSSL::SSL::VERIFY_NONE) && verify_hostname
          s.post_connection_check(@address)
        end
        debug "SSL established, protocol: #{s.ssl_version}, cipher: #{s.cipher[0]}"
      end
      @socket = BufferedIO.new(s, read_timeout: @read_timeout,
                               write_timeout: @write_timeout,
                               continue_timeout: @continue_timeout,
                               debug_output: @debug_output)
      @last_communicated = nil
      on_connect
    rescue => exception
      if s
        debug "Conn close because of connect error #{exception}"
        s.close
      end
      raise
    end
    private :connect

    tcp_socket_parameters = TCPSocket.instance_method(:initialize).parameters
    TCP_SOCKET_NEW_HAS_OPEN_TIMEOUT = if tcp_socket_parameters != [[:rest]]
      tcp_socket_parameters.include?([:key, :open_timeout])
    else

      Socket.method(:tcp).parameters.include?([:key, :open_timeout])
    end
    private_constant :TCP_SOCKET_NEW_HAS_OPEN_TIMEOUT

    def timeouted_connect(conn_addr, conn_port)
      if TCP_SOCKET_NEW_HAS_OPEN_TIMEOUT
        TCPSocket.open(conn_addr, conn_port, @local_host, @local_port, open_timeout: @open_timeout)
      else
        Timeout.timeout(@open_timeout, Net::OpenTimeout) {
          TCPSocket.open(conn_addr, conn_port, @local_host, @local_port)
        }
      end
    end
    private :timeouted_connect

    def on_connect
    end
    private :on_connect

    def do_finish
      @started = false
      @socket.close if @socket
      @socket = nil
    end
    private :do_finish

    public

    @is_proxy_class = false
    @proxy_from_env = false
    @proxy_addr = nil
    @proxy_port = nil
    @proxy_user = nil
    @proxy_pass = nil
    @proxy_use_ssl = nil

    def HTTP.Proxy(p_addr = :ENV, p_port = nil, p_user = nil, p_pass = nil, p_use_ssl = nil)
      return self unless p_addr

      Class.new(self) {
        @is_proxy_class = true

        if p_addr == :ENV then
          @proxy_from_env = true
          @proxy_address = nil
          @proxy_port    = nil
        else
          @proxy_from_env = false
          @proxy_address = p_addr
          @proxy_port    = p_port || default_port
        end

        @proxy_user = p_user
        @proxy_pass = p_pass
        @proxy_use_ssl = p_use_ssl
      }
    end

    class << HTTP

      def proxy_class?
        defined?(@is_proxy_class) ? @is_proxy_class : false
      end

      attr_reader :proxy_address

      attr_reader :proxy_port

      attr_reader :proxy_user

      attr_reader :proxy_pass

      attr_reader :proxy_use_ssl
    end

    def proxy?
      !!(@proxy_from_env ? proxy_uri : @proxy_address)
    end

    def proxy_from_env?
      @proxy_from_env
    end

    def proxy_uri
      return if @proxy_uri == false
      @proxy_uri ||= URI::HTTP.new(
        "http", nil, address, port, nil, nil, nil, nil, nil
      ).find_proxy || false
      @proxy_uri || nil
    end

    def proxy_address
      if @proxy_from_env then
        proxy_uri&.hostname
      else
        @proxy_address
      end
    end

    def proxy_port
      if @proxy_from_env then
        proxy_uri&.port
      else
        @proxy_port
      end
    end

    def proxy_user
      if @proxy_from_env
        user = proxy_uri&.user
        unescape(user) if user
      else
        @proxy_user
      end
    end

    def proxy_pass
      if @proxy_from_env
        pass = proxy_uri&.password
        unescape(pass) if pass
      else
        @proxy_pass
      end
    end

    alias proxyaddr proxy_address
    alias proxyport proxy_port

    private

    def unescape(value)
      require 'cgi/escape'
      require 'cgi/util' unless defined?(CGI::EscapeExt)
      CGI.unescape(value)
    end

    def conn_address
      @ipaddr || address()
    end

    def conn_port
      port()
    end

    def edit_path(path)
      if proxy?
        if path.start_with?("ftp://") || use_ssl?
          path
        else
          "http://#{addr_port}#{path}"
        end
      else
        path
      end
    end

    public

    def get(path, initheader = nil, dest = nil, &block)
      res = nil

      request(Get.new(path, initheader)) {|r|
        r.read_body dest, &block
        res = r
      }
      res
    end

    def head(path, initheader = nil)
      request(Head.new(path, initheader))
    end

    def post(path, data, initheader = nil, dest = nil, &block)
      send_entity(path, data, initheader, dest, Post, &block)
    end

    def patch(path, data, initheader = nil, dest = nil, &block)
      send_entity(path, data, initheader, dest, Patch, &block)
    end

    def query(path, data, initheader = nil, dest = nil, &block)
      send_entity(path, data, initheader, dest, Query, &block)
    end

    def put(path, data, initheader = nil)
      request(Put.new(path, initheader), data)
    end

    def proppatch(path, body, initheader = nil)
      request(Proppatch.new(path, initheader), body)
    end

    def lock(path, body, initheader = nil)
      request(Lock.new(path, initheader), body)
    end

    def unlock(path, body, initheader = nil)
      request(Unlock.new(path, initheader), body)
    end

    def options(path, initheader = nil)
      request(Options.new(path, initheader))
    end

    def propfind(path, body = nil, initheader = {'Depth' => '0'})
      request(Propfind.new(path, initheader), body)
    end

    def delete(path, initheader = {'Depth' => 'Infinity'})
      request(Delete.new(path, initheader))
    end

    def move(path, initheader = nil)
      request(Move.new(path, initheader))
    end

    def copy(path, initheader = nil)
      request(Copy.new(path, initheader))
    end

    def mkcol(path, body = nil, initheader = nil)
      request(Mkcol.new(path, initheader), body)
    end

    def trace(path, initheader = nil)
      request(Trace.new(path, initheader))
    end

    def request_get(path, initheader = nil, &block)
      request(Get.new(path, initheader), &block)
    end

    def request_head(path, initheader = nil, &block)
      request(Head.new(path, initheader), &block)
    end

    def request_post(path, data, initheader = nil, &block)
      request Post.new(path, initheader), data, &block
    end

    def request_put(path, data, initheader = nil, &block)
      request Put.new(path, initheader), data, &block
    end

    def request_query(path, data, initheader = nil, &block)
      request Query.new(path, initheader), data, &block
    end

    alias get2   request_get
    alias head2  request_head
    alias post2  request_post
    alias put2   request_put

    def send_request(name, path, data = nil, header = nil)
      has_response_body = name != 'HEAD'
      r = HTTPGenericRequest.new(name,(data ? true : false),has_response_body,path,header)
      request r, data
    end

    def request(req, body = nil, &block)
      unless started?
        start {
          req['connection'] ||= 'close'
          return request(req, body, &block)
        }
      end
      if proxy? && proxy_user()
        req.proxy_basic_auth proxy_user(), proxy_pass() unless use_ssl?
      end
      req.set_body_internal body
      res = transport_request(req, &block)
      if sspi_auth?(res)
        sspi_auth(req)
        res = transport_request(req, &block)
      end
      res
    end

    private

    def send_entity(path, data, initheader, dest, type, &block)
      res = nil
      request(type.new(path, initheader), data) {|r|
        r.read_body dest, &block
        res = r
      }
      res
    end

    IDEMPOTENT_METHODS_ = %w/GET HEAD PUT DELETE OPTIONS TRACE QUERY/.freeze

    def transport_request(req)
      count = 0
      finished = false
      begin
        body_sent = false
        begin_transport req
        res = catch(:response) {
          begin
            req.exec @socket, @curr_http_version, edit_path(req.path)
            body_sent = true
          rescue Errno::EPIPE

          end

          informational_count = 0
          begin
            res = HTTPResponse.read_new(@socket)
            res.decode_content = req.decode_content
            res.body_encoding = @response_body_encoding
            res.ignore_eof = @ignore_eof
            if res.kind_of?(HTTPInformation)
              informational_count += 1
              raise HTTPBadResponse, 'too many informational responses' if
                informational_count > HTTPResponse::MAX_INFORMATIONAL_RESPONSES
            end
          end while res.kind_of?(HTTPInformation)

          res.uri = req.uri

          res
        }
        res.reading_body(@socket, req.response_body_permitted?) {
          if block_given?
            count = max_retries
            yield res
          end
        }
      rescue Net::OpenTimeout
        raise
      rescue Net::ReadTimeout, IOError, EOFError,
             Errno::ECONNRESET, Errno::ECONNABORTED, Errno::EPIPE, Errno::ETIMEDOUT,

             defined?(OpenSSL::SSL) ? OpenSSL::SSL::SSLError : IOError,
             Timeout::Error => exception
        if count < max_retries && IDEMPOTENT_METHODS_.include?(req.method) && req.body_replayable?
          count += 1
          @socket.close if @socket
          debug "Conn close because of error #{exception}, and retry"
          retry
        end
        debug "Conn close because of error #{exception}"
        raise
      end

      @socket.close unless body_sent
      end_transport req, res
      finished = true
      res
    rescue => exception
      debug "Conn close because of error #{exception}"
      raise exception
    ensure
      @socket.close if !finished && @socket && !@socket.closed?
    end

    def begin_transport(req)
      if @socket.closed?
        connect
      elsif @last_communicated
        if @last_communicated + @keep_alive_timeout < Process.clock_gettime(Process::CLOCK_MONOTONIC)
          debug 'Conn close because of keep_alive_timeout'
          @socket.close
          connect
        elsif @socket.io.to_io.wait_readable(0)

          if eof_without_blocking?
            debug "Conn close because of EOF"
            @socket.close
            connect
          end
        end
      end

      if not req.response_body_permitted? and @close_on_empty_response
        req['connection'] ||= 'close'
      end

      req.update_uri address, port, use_ssl?
      req['host'] ||= addr_port()
    end

    def end_transport(req, res)
      @curr_http_version = res.http_version
      @last_communicated = nil
      if @socket.closed?
        debug 'Conn socket closed'
      elsif not res.body and @close_on_empty_response
        debug 'Conn close'
        @socket.close
      elsif keep_alive?(req, res)
        debug 'Conn keep-alive'
        @last_communicated = Process.clock_gettime(Process::CLOCK_MONOTONIC)
      else
        debug 'Conn close'
        @socket.close
      end
    end

    def eof_without_blocking?
      result = @socket.io.read_nonblock(1, exception: false)
      case result
      when nil
        true
      when :wait_readable, :wait_writable
        false
      when String
        @socket.io.ungetc(result)
        false
      end
    end

    def keep_alive?(req, res)
      return false if req.connection_close?
      if @curr_http_version <= '1.0'
        res.connection_keep_alive?
      else
        not res.connection_close?
      end
    end

    def sspi_auth?(res)
      return false unless @sspi_enabled
      if res.kind_of?(HTTPProxyAuthenticationRequired) and
          proxy? and res["Proxy-Authenticate"].include?("Negotiate")
        begin
          require 'win32/sspi'
          true
        rescue LoadError
          false
        end
      else
        false
      end
    end

    def sspi_auth(req)
      n = Win32::SSPI::NegotiateAuth.new
      req["Proxy-Authorization"] = "Negotiate #{n.get_initial_token}"

      req["Connection"] = "Keep-Alive"
      req["Proxy-Connection"] = "Keep-Alive"
      res = transport_request(req)
      authphrase = res["Proxy-Authenticate"]  or return res
      req["Proxy-Authorization"] = "Negotiate #{n.complete_authentication(authphrase)}"
    rescue => err
      raise HTTPAuthenticationError.new('HTTP authentication failed', err)
    end

    private

    def addr_port
      addr = address
      addr = "[#{addr}]" if addr.include?(":")
      default_port = use_ssl? ? HTTP.https_default_port : HTTP.http_default_port
      default_port == port ? addr : "#{addr}:#{port}"
    end

    def debug(msg)
      return unless @debug_output
      @debug_output << msg
      @debug_output << "\n"
    end

    alias_method :D, :debug
  end

  HTTPSession = HTTP
  deprecate_constant :HTTPSession
end

module Net

  module HTTPExceptions
    def initialize(msg, res)
      super msg
      @response = res
    end
    attr_reader :response
    alias data response
  end

  class HTTPError < ProtocolError
    include HTTPExceptions
  end

  class HTTPRetriableError < ProtoRetriableError
    include HTTPExceptions
  end

  class HTTPClientException < ProtoServerError
    include HTTPExceptions
  end

  class HTTPFatalError < ProtoFatalError
    include HTTPExceptions
  end

  HTTPServerException = HTTPClientException
  deprecate_constant(:HTTPServerException)
end

module Net::HTTPHeader

  MAX_KEY_LENGTH = 1024

  MAX_FIELD_LENGTH = 65536

  def initialize_http_header(initheader)
    @header = {}
    return unless initheader
    initheader.each do |key, value|
      warn "net/http: duplicated HTTP header: #{key}", uplevel: 3 if key?(key) and $VERBOSE
      if value.nil?
        warn "net/http: nil HTTP header: #{key}", uplevel: 3 if $VERBOSE
      else
        value = value.strip
        validate_field_name(key)
        if value.to_s.bytesize > MAX_FIELD_LENGTH
          raise ArgumentError, "header #{key} has too long field value: #{value.bytesize} bytes (limit #{MAX_FIELD_LENGTH})"
        end
        if value.count("\r\n") > 0
          raise ArgumentError, "header #{key} has field value #{value.inspect}, this cannot include CR/LF"
        end
        @header[key.downcase.to_s] = [value]
      end
    end
  end

  def size
    @header.size
  end

  alias length size

  def [](key)
    a = @header[key.downcase.to_s] or return nil
    a.join(', ')
  end

  def []=(key, val)
    unless val
      @header.delete key.downcase.to_s
      return val
    end
    set_field(key, val)
  end

  def add_field(key, val)
    stringified_downcased_key = key.downcase.to_s
    if @header.key?(stringified_downcased_key)
      append_field_value(@header[stringified_downcased_key], val, key)
    else
      set_field(key, val)
    end
  end

  private def validate_field_name(key)
    if key.to_s.bytesize > MAX_KEY_LENGTH
      raise ArgumentError, "too long (#{key.to_s.bytesize} bytes) header: #{key.to_s[0, 30].inspect}..."
    end
    if /[\x00-\x1f\x7f:]/n.match?(key.to_s.b)
      raise ArgumentError, "header field name cannot include control characters or colon: #{key.to_s[0, 30].inspect}"
    end
  end

  private def set_field(key, val)
    validate_field_name(key)
    case val
    when Enumerable
      ary = []
      append_field_value(ary, val, key)
      @header[key.downcase.to_s] = ary
    else
      val = val.to_s
      if val.bytesize > MAX_FIELD_LENGTH
        raise ArgumentError, "header #{key} has too long field value: #{val.bytesize} bytes (limit #{MAX_FIELD_LENGTH})"
      end
      if val.b.count("\r\n") > 0
        raise ArgumentError, 'header field value cannot include CR/LF'
      end
      @header[key.downcase.to_s] = [val]
    end
  end

  private def append_field_value(ary, val, key)
    case val
    when Enumerable
      val.each{|x| append_field_value(ary, x, key)}
    else
      val = val.to_s
      if val.bytesize > MAX_FIELD_LENGTH
        raise ArgumentError, "header #{key} has too long field value: #{val.bytesize} bytes (limit #{MAX_FIELD_LENGTH})"
      end
      if /[\r\n]/n.match?(val.b)
        raise ArgumentError, 'header field value cannot include CR/LF'
      end
      ary.push val
    end
  end

  def get_fields(key)
    stringified_downcased_key = key.downcase.to_s
    return nil unless @header[stringified_downcased_key]
    @header[stringified_downcased_key].dup
  end

  def fetch(key, *args, &block)
    a = @header.fetch(key.downcase.to_s, *args, &block)
    a.kind_of?(Array) ? a.join(', ') : a
  end

  def each_header
    block_given? or return enum_for(__method__) { @header.size }
    @header.each do |k,va|
      yield k, va.join(', ')
    end
  end

  alias each each_header

  def each_name(&block)
    block_given? or return enum_for(__method__) { @header.size }
    @header.each_key(&block)
  end

  alias each_key each_name

  def each_capitalized_name
    block_given? or return enum_for(__method__) { @header.size }
    @header.each_key do |k|
      yield capitalize(k)
    end
  end

  def each_value
    block_given? or return enum_for(__method__) { @header.size }
    @header.each_value do |va|
      yield va.join(', ')
    end
  end

  def delete(key)
    @header.delete(key.downcase.to_s)
  end

  def key?(key)
    @header.key?(key.downcase.to_s)
  end

  def to_hash
    @header.dup
  end

  def each_capitalized
    block_given? or return enum_for(__method__) { @header.size }
    @header.each do |k,v|
      yield capitalize(k), v.join(', ')
    end
  end

  alias canonical_each each_capitalized

  def capitalize(name)
    name.to_s.split('-'.freeze, -1).map {|s| s.capitalize(:ascii) }.join('-'.freeze)
  end
  private :capitalize

  def range
    return nil unless @header['range']

    value = self['Range']

    unless /\Abytes=((?:,[ \t]*)*(?:\d+-\d*|-\d+)(?:[ \t]*,(?:[ \t]*\d+-\d*|-\d+)?)*)\z/ =~ value
      raise Net::HTTPHeaderSyntaxError, "invalid syntax for byte-ranges-specifier: '#{value}'"
    end

    byte_range_set = $1
    result = byte_range_set.split(/,/).map {|spec|
      m = /(\d+)?\s*-\s*(\d+)?/i.match(spec) or
              raise Net::HTTPHeaderSyntaxError, "invalid byte-range-spec: '#{spec}'"
      d1 = m[1].to_i
      d2 = m[2].to_i
      if m[1] and m[2]
        if d1 > d2
          raise Net::HTTPHeaderSyntaxError, "last-byte-pos MUST greater than or equal to first-byte-pos but '#{spec}'"
        end
        d1..d2
      elsif m[1]
        d1..-1
      elsif m[2]
        -d2..-1
      else
        raise Net::HTTPHeaderSyntaxError, 'range is not specified'
      end
    }

    if result.size == 1 && result[0].begin == 0 && result[0].end == -1
      raise Net::HTTPHeaderSyntaxError, 'only one suffix-byte-range-spec with zero suffix-length'
    end
    result
  end

  def set_range(r, e = nil)
    unless r
      @header.delete 'range'
      return r
    end
    r = (r...r+e) if e
    case r
    when Numeric
      n = r.to_i
      rangestr = (n > 0 ? "0-#{n-1}" : "-#{-n}")
    when Range
      first = r.first
      last = r.end
      last -= 1 if r.exclude_end?
      if last == -1
        rangestr = (first > 0 ? "#{first}-" : "-#{-first}")
      else
        raise Net::HTTPHeaderSyntaxError, 'range.first is negative' if first < 0
        raise Net::HTTPHeaderSyntaxError, 'range.last is negative' if last < 0
        raise Net::HTTPHeaderSyntaxError, 'must be .first < .last' if first > last
        rangestr = "#{first}-#{last}"
      end
    else
      raise TypeError, 'Range/Integer is required'
    end
    @header['range'] = ["bytes=#{rangestr}"]
    r
  end

  alias range= set_range

  def content_length
    values = @header['content-length']
    return nil if values.nil?

    lengths = []
    values.each do |value|
      value = value.strip
      if value.empty?
        raise Net::HTTPHeaderSyntaxError,
              "empty Content-Length value"
      end
      lengths.concat(value.split(/\s*,\s*/, -1))
    end
    if lengths.uniq.size != 1
      raise Net::HTTPHeaderSyntaxError,
            "Content-Length has multiple different values: " +
            values.join(", ")
    end
    length = lengths.first
    unless /\A\d+\z/.match?(length)
      raise Net::HTTPHeaderSyntaxError,
            "wrong Content-Length format: #{length}"
    end
    length.to_i
  end

  def content_length=(len)
    unless len
      @header.delete 'content-length'
      return nil
    end
    @header['content-length'] = [len.to_i.to_s]
  end

  def chunked?
    return false unless @header['transfer-encoding']
    field = self['Transfer-Encoding']
    (/(?:\A|[,)])\s*chunked\s*(?:,\s*)*\z/i =~ field) ? true : false
  end

  def content_range
    return nil unless @header['content-range']
    m = %r<\A\s*(\w+)\s+(\d+)-(\d+)/(\d+|\*)>.match(self['Content-Range']) or
        raise Net::HTTPHeaderSyntaxError, 'wrong Content-Range format'
    return unless m[1] == 'bytes'
    m[2].to_i .. m[3].to_i
  end

  def range_length
    r = content_range() or return nil
    r.end - r.begin + 1
  end

  def content_type
    main = main_type()
    return nil unless main

    sub = sub_type()
    if sub
      "#{main}/#{sub}"
    else
      main
    end
  end

  def main_type
    return nil unless @header['content-type']
    self['Content-Type'].split(';').first.to_s.split('/')[0].to_s.strip
  end

  def sub_type
    return nil unless @header['content-type']
    _, sub = *self['Content-Type'].split(';').first.to_s.split('/')
    return nil unless sub
    sub.strip
  end

  def type_params
    result = {}
    list = self['Content-Type'].to_s.split(';')
    list.shift
    list.each do |param|
      k, v = *param.split('=', 2)
      result[k.strip] = v.strip
    end
    result
  end

  def set_content_type(type, params = {})
    set_field('Content-Type', type + params.map{|k,v|"; #{k}=#{v}"}.join(''))
  end

  alias content_type= set_content_type

  def set_form_data(params, sep = '&')
    query = URI.encode_www_form(params)
    query.gsub!(/&/, sep) if sep != '&'
    self.body = query
    self.content_type = 'application/x-www-form-urlencoded'
  end

  alias form_data= set_form_data

  def set_form(params, enctype='application/x-www-form-urlencoded', formopt={})
    @body_data = params
    @body = nil
    @body_stream = nil
    @form_option = formopt
    case enctype
    when /\Aapplication\/x-www-form-urlencoded\z/i,
      /\Amultipart\/form-data\z/i
      self.content_type = enctype
    else
      raise ArgumentError, "invalid enctype: #{enctype}"
    end
  end

  def basic_auth(account, password)
    @header['authorization'] = [basic_encode(account, password)]
  end

  def proxy_basic_auth(account, password)
    @header['proxy-authorization'] = [basic_encode(account, password)]
  end

  def basic_encode(account, password)
    'Basic ' + ["#{account}:#{password}"].pack('m0')
  end
  private :basic_encode

  def connection_close?
    token = /(?:\A|,)\s*close\s*(?:\z|,)/i
    @header['connection']&.grep(token) {return true}
    @header['proxy-connection']&.grep(token) {return true}
    false
  end

  def connection_keep_alive?
    token = /(?:\A|,)\s*keep-alive\s*(?:\z|,)/i
    @header['connection']&.grep(token) {return true}
    @header['proxy-connection']&.grep(token) {return true}
    false
  end

end

class Net::HTTPGenericRequest

  include Net::HTTPHeader

  def initialize(m, reqbody, resbody, uri_or_path, initheader = nil)
    @method = m
    @request_has_body = reqbody
    @response_has_body = resbody

    if URI === uri_or_path then
      raise ArgumentError, "not an HTTP URI" unless URI::HTTP === uri_or_path
      hostname = uri_or_path.host
      raise ArgumentError, "no host component for URI" unless (hostname && hostname.length > 0)
      @uri = uri_or_path.dup
      @path = uri_or_path.request_uri
      raise ArgumentError, "no HTTP request path given" unless @path
    else
      @uri = nil
      raise ArgumentError, "no HTTP request path given" unless uri_or_path
      raise ArgumentError, "HTTP request path is empty" if uri_or_path.empty?
      @path = uri_or_path.dup
    end

    @decode_content = false

    if Net::HTTP::HAVE_ZLIB then
      if !initheader ||
         !initheader.keys.any? { |k|
           %w[accept-encoding range].include? k.downcase
         } then
        @decode_content = true if @response_has_body
        initheader = initheader ? initheader.dup : {}
        initheader["accept-encoding"] =
          "gzip;q=1.0,deflate;q=0.6,identity;q=0.3"
      end
    end

    initialize_http_header initheader
    self['Accept'] ||= '*/*'
    self['User-Agent'] ||= 'Ruby'
    self['Host'] ||= @uri.authority if @uri
    @body = nil
    @body_stream = nil
    @body_data = nil
  end

  attr_reader :method

  attr_reader :path

  attr_reader :uri

  attr_reader :decode_content

  def inspect
    "\#<#{self.class} #{@method}>"
  end

  def pretty_print(q)
    q.object_group(self) {
      q.breakable
      q.text @method
      q.breakable
      q.text "path="; q.pp @path
      q.breakable
      q.text "headers="; q.pp to_hash
    }
  end

  def []=(key, val)
    @decode_content = false if key.downcase == 'accept-encoding'

    super key, val
  end

  def request_body_permitted?
    @request_has_body
  end

  def response_body_permitted?
    @response_has_body
  end

  def body_exist?
    warn "Net::HTTPRequest#body_exist? is obsolete; use response_body_permitted?", uplevel: 1 if $VERBOSE
    response_body_permitted?
  end

  attr_reader :body

  def body=(str)
    @body = str
    @body_stream = nil
    @body_data = nil
    str
  end

  attr_reader :body_stream

  def body_stream=(input)
    @body = nil
    @body_stream = input
    @body_data = nil
    input
  end

  def body_replayable?
    return false if @body_stream
    return true unless @body_data
    @body_data.each { |_key, value| return false if value.respond_to?(:read) }
    true
  end

  def set_body_internal(str)
    raise ArgumentError, "both of body argument and HTTPRequest#body set" if str and (@body or @body_stream)
    self.body = str if str
    if @body.nil? && @body_stream.nil? && @body_data.nil? && request_body_permitted?
      self.body = ''
    end
  end

  def exec(sock, ver, path)
    if @body
      send_request_with_body sock, ver, path, @body
    elsif @body_stream
      send_request_with_body_stream sock, ver, path, @body_stream
    elsif @body_data
      send_request_with_body_data sock, ver, path, @body_data
    else
      write_header sock, ver, path
    end
  end

  def update_uri(addr, port, ssl)

    return unless @uri

    if ssl
      scheme = 'https'
      klass = URI::HTTPS
    else
      scheme = 'http'
      klass = URI::HTTP
    end

    if host = self['host']
      host = URI.parse("//#{host}").host
    elsif host = @uri.host
    else
     host = addr
    end

    if @uri.is_a?(klass)
      @uri.host = host
      @uri.port = port
    else
      @uri = klass.new(
        scheme, @uri.userinfo,
        host, port, nil,
        @uri.path, nil, @uri.query, nil)
    end
  end

  private

  def validate_field_name(key)
    super
    unless /\A[\w!$%&'*+\-.^`|~#]+\z/n.match?(key.to_s.b)
      uplevel = caller_locations(1).index { |loc| !loc.path.start_with?(__dir__) }
      warn "net/http: header field name should be a token: #{key.to_s[0, 30].inspect}; this will be an error in a future version", uplevel: uplevel ? uplevel + 1 : 1
    end
  end

  class Chunker
    def initialize(sock)
      @sock = sock
      @prev = nil
    end

    def write(buf)

      rv = buf.bytesize
      @sock.write("#{rv.to_s(16)}\r\n", buf, "\r\n")
      rv
    end

    def finish
      @sock.write("0\r\n\r\n")
    end
  end

  def send_request_with_body(sock, ver, path, body)
    self.content_length = body.bytesize
    delete 'Transfer-Encoding'
    write_header sock, ver, path
    wait_for_continue sock, ver if sock.continue_timeout
    sock.write body
  end

  def send_request_with_body_stream(sock, ver, path, f)
    unless content_length() or chunked?
      raise ArgumentError,
          "Content-Length not given and Transfer-Encoding is not `chunked'"
    end

    delete 'Content-Length' if chunked?
    write_header sock, ver, path
    wait_for_continue sock, ver if sock.continue_timeout
    if chunked?
      chunker = Chunker.new(sock)
      IO.copy_stream(f, chunker)
      chunker.finish
    else
      IO.copy_stream(f, sock)
    end
  end

  def send_request_with_body_data(sock, ver, path, params)
    if /\Amultipart\/form-data\z/i !~ self.content_type
      self.content_type = 'application/x-www-form-urlencoded'
      return send_request_with_body(sock, ver, path, URI.encode_www_form(params))
    end

    opt = @form_option.dup
    require 'securerandom' unless defined?(SecureRandom)
    opt[:boundary] ||= SecureRandom.urlsafe_base64(40)
    self.set_content_type(self.content_type, boundary: opt[:boundary])
    if chunked?
      delete 'Content-Length'
      write_header sock, ver, path
      encode_multipart_form_data(sock, params, opt)
    else
      require 'tempfile'
      file = Tempfile.new('multipart')
      file.binmode
      encode_multipart_form_data(file, params, opt)
      file.rewind
      self.content_length = file.size
      write_header sock, ver, path
      IO.copy_stream(file, sock)
      file.close(true)
    end
  end

  def encode_multipart_form_data(out, params, opt)
    charset = opt[:charset]
    boundary = opt[:boundary]
    require 'securerandom' unless defined?(SecureRandom)
    boundary ||= SecureRandom.urlsafe_base64(40)
    if /[\r\n]/.match?(boundary.to_s)
      raise ArgumentError, "multipart boundary cannot include CR/LF"
    end
    chunked_p = chunked?

    buf = +''
    params.each do |key, value, h={}|
      key = quote_string(key, charset)
      filename =
        h.key?(:filename) ? h[:filename] :
        value.respond_to?(:to_path) ? File.basename(value.to_path) :
        nil

      buf << "--#{boundary}\r\n"
      if filename
        filename = quote_string(filename, charset)
        type = (h[:content_type] || 'application/octet-stream').to_s
        if /[\r\n]/.match?(type)
          raise ArgumentError, "field content type cannot include CR/LF"
        end
        buf << "Content-Disposition: form-data; " \
          "name=\"#{key}\"; filename=\"#{filename}\"\r\n" \
          "Content-Type: #{type}\r\n\r\n"
        if !out.respond_to?(:write) || !value.respond_to?(:read)

          buf << (value.respond_to?(:read) ? value.read : value)
        elsif value.respond_to?(:size) && chunked_p

          flush_buffer(out, buf, chunked_p)
          size = value.size
          if size > 0
            out << "%x\r\n" % size
            IO.copy_stream(value, out)
            out << "\r\n"
          end
        else

          flush_buffer(out, buf, chunked_p)
          1 while flush_buffer(out, value.read(4096), chunked_p)
        end
      else

        buf << "Content-Disposition: form-data; name=\"#{key}\"\r\n\r\n"
        buf << (value.respond_to?(:read) ? value.read : value)
      end
      buf << "\r\n"
    end
    buf << "--#{boundary}--\r\n"
    flush_buffer(out, buf, chunked_p)
    out << "0\r\n\r\n" if chunked_p
  end

  def quote_string(str, charset)
    str = str.encode(charset, fallback:->(c){'&#%d;'%c.encode("UTF-8").ord}) if charset
    if /[\r\n]/.match?(str)
      raise ArgumentError, "multipart field name or filename cannot include CR/LF"
    end
    str.gsub(/[\\"]/, '\\\\\&')
  end

  def flush_buffer(out, buf, chunked_p)
    return unless buf
    out << "%x\r\n"%buf.bytesize if chunked_p
    out << buf
    out << "\r\n" if chunked_p
    buf.clear
  end

  def wait_for_continue(sock, ver)
    if ver >= '1.1' and @header['expect'] and
        @header['expect'].include?('100-continue')
      timeout = sock.continue_timeout
      deadline = Process.clock_gettime(Process::CLOCK_MONOTONIC) + timeout if timeout
      informational_count = 0
      while response_available?(sock, timeout)
        res = Net::HTTPResponse.read_new(sock)
        break if res.kind_of?(Net::HTTPContinue)
        if res.kind_of?(Net::HTTPInformation) && !res.kind_of?(Net::HTTPSwitchProtocol)
          informational_count += 1
          raise Net::HTTPBadResponse, 'too many informational responses' if
            informational_count > Net::HTTPResponse::MAX_INFORMATIONAL_RESPONSES
          if deadline
            timeout = deadline - Process.clock_gettime(Process::CLOCK_MONOTONIC)
            break if timeout <= 0
          end
          next
        end
        res.decode_content = @decode_content
        throw :response, res
      end
    end
  end

  def response_available?(sock, timeout)
    return sock.wait_readable(timeout) if sock.respond_to?(:wait_readable)
    sock.__send__(:rbuf_size) > 0 ||
      (sock.io.respond_to?(:pending) && sock.io.pending > 0) ||
      sock.io.to_io.wait_readable(timeout)
  end

  def write_header(sock, ver, path)
    reqline = "#{@method} #{path} HTTP/#{ver}"
    if /[\r\n]/ =~ reqline
      raise ArgumentError, "A Request-Line must not contain CR or LF"
    end
    buf = +''
    buf << reqline << "\r\n"
    each_capitalized do |k,v|
      buf << "#{k}: #{v}\r\n"
    end
    buf << "\r\n"
    sock.write buf
  end

end

class Net::HTTPRequest < Net::HTTPGenericRequest

  def initialize(path, initheader = nil)
    super self.class::METHOD,
          self.class::REQUEST_HAS_BODY,
          self.class::RESPONSE_HAS_BODY,
          path, initheader
  end
end

class Net::HTTP::Get < Net::HTTPRequest

  METHOD = 'GET'
  REQUEST_HAS_BODY  = false
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Head < Net::HTTPRequest

  METHOD = 'HEAD'
  REQUEST_HAS_BODY = false
  RESPONSE_HAS_BODY = false
end

class Net::HTTP::Post < Net::HTTPRequest

  METHOD = 'POST'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Put < Net::HTTPRequest

  METHOD = 'PUT'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Delete < Net::HTTPRequest

  METHOD = 'DELETE'
  REQUEST_HAS_BODY = false
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Options < Net::HTTPRequest

  METHOD = 'OPTIONS'
  REQUEST_HAS_BODY = false
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Trace < Net::HTTPRequest

  METHOD = 'TRACE'
  REQUEST_HAS_BODY = false
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Patch < Net::HTTPRequest

  METHOD = 'PATCH'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Query < Net::HTTPRequest

  METHOD = 'QUERY'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Propfind < Net::HTTPRequest

  METHOD = 'PROPFIND'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Proppatch < Net::HTTPRequest

  METHOD = 'PROPPATCH'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Mkcol < Net::HTTPRequest

  METHOD = 'MKCOL'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Copy < Net::HTTPRequest

  METHOD = 'COPY'
  REQUEST_HAS_BODY = false
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Move < Net::HTTPRequest

  METHOD = 'MOVE'
  REQUEST_HAS_BODY = false
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Lock < Net::HTTPRequest

  METHOD = 'LOCK'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTP::Unlock < Net::HTTPRequest

  METHOD = 'UNLOCK'
  REQUEST_HAS_BODY = true
  RESPONSE_HAS_BODY = true
end

class Net::HTTPResponse

  MAX_RESPONSE_HEADER_LENGTH = 1024 * 1024

  MAX_INFORMATIONAL_RESPONSES = 100

  class << self

    def body_permitted?
      self::HAS_BODY
    end

    def exception_type
      self::EXCEPTION_TYPE
    end

    def read_new(sock)
      httpv, code, msg = read_status_line(sock)
      res = response_class(code).new(httpv, code, msg)
      each_response_header(sock) do |k,v|
        res.add_field k, v
      end
      res
    end

    def read_line(sock, limit, ignore_eof = false)
      sock.readuntil("\n", ignore_eof, limit: limit)
    rescue Net::ReadLimitExceeded
      raise Net::HTTPBadResponse, 'response line too long'
    end

    private

    def read_status_line(sock)
      str = read_line(sock, MAX_RESPONSE_HEADER_LENGTH).chop
      m = /\AHTTP(?:\/(\d+\.\d+))?\s+(\d\d\d)(?:\s+(.*))?\z/in.match(str) or
        raise Net::HTTPBadResponse, "wrong status line: #{str.dump}"
      m.captures
    end

    def response_class(code)
      CODE_TO_OBJ[code] or
      CODE_CLASS_TO_OBJ[code[0,1]] or
      Net::HTTPUnknownResponse
    end

    def each_response_header(sock)
      key = value = nil
      remaining = MAX_RESPONSE_HEADER_LENGTH
      while true
        line = read_line(sock, MAX_RESPONSE_HEADER_LENGTH, true)
        remaining -= line.bytesize
        raise Net::HTTPBadResponse, 'response header too large' if remaining < 0
        line = line.chomp
        break if line.empty?
        if line[0] == ?\s or line[0] == ?\t and value
          folded = line.strip
          unless folded.empty?
            value << ' ' unless value.empty?
            value << folded
          end
        else
          yield key, value if key
          key, value = line.strip.split(/\s*:\s*/, 2)
          raise Net::HTTPBadResponse, 'wrong header line format' if value.nil?
        end
      end
      yield key, value if key
    end
  end

  public

  include Net::HTTPHeader

  def initialize(httpv, code, msg)
    @http_version = httpv
    @code         = code
    @message      = msg
    initialize_http_header nil
    @body = nil
    @read = false
    @uri  = nil
    @decode_content = false
    @body_encoding = false
    @ignore_eof = true
  end

  attr_reader :http_version

  attr_reader :code

  attr_reader :message
  alias msg message

  attr_reader :uri

  attr_accessor :decode_content

  attr_reader :body_encoding

  def body_encoding=(value)
    value = Encoding.find(value) if value.is_a?(String)
    @body_encoding = value
  end

  attr_accessor :ignore_eof

  def inspect
    "#<#{self.class} #{@code} #{@message} readbody=#{@read}>"
  end

  def code_type
    self.class
  end

  def error!
    message = @code
    message = "#{message} #{@message.dump}" if @message
    raise error_type().new(message, self)
  end

  def error_type
    self.class::EXCEPTION_TYPE
  end

  def value
    error! unless self.kind_of?(Net::HTTPSuccess)
  end

  def uri= uri
    @uri = uri.dup if uri
  end

  def response
    warn "Net::HTTPResponse#response is obsolete", uplevel: 1 if $VERBOSE
    self
  end

  def header
    warn "Net::HTTPResponse#header is obsolete", uplevel: 1 if $VERBOSE
    self
  end

  def read_header
    warn "Net::HTTPResponse#read_header is obsolete", uplevel: 1 if $VERBOSE
    self
  end

  def reading_body(sock, reqmethodallowbody)
    @socket = sock
    @body_exist = reqmethodallowbody && self.class.body_permitted?
    begin
      yield
      self.body
    ensure
      @socket = nil
    end
  end

  def read_body(dest = nil, &block)
    if @read
      raise IOError, "#{self.class}\#read_body called twice" if dest or block
      return @body
    end
    to = procdest(dest, block)
    stream_check
    if @body_exist
      read_body_0 to
      @body = to
    else
      @body = nil
    end
    @read = true
    return if @body.nil?

    case enc = @body_encoding
    when Encoding, false, nil

    else

      enc = detect_encoding(@body)
    end

    @body.force_encoding(enc) if enc

    @body
  end

  def body
    read_body()
  end

  def body=(value)
    @body = value
  end

  alias entity body

  private

  def detect_encoding(str, encoding=nil)
    if encoding
    elsif encoding = type_params['charset']
    elsif encoding = check_bom(str)
    else
      encoding = case content_type&.downcase
      when %r{text/x(?:ht)?ml|application/(?:[^+]+\+)?xml}
        /\A<xml[ \t\r\n]+
          version[ \t\r\n]*=[ \t\r\n]*(?:"[0-9.]+"|'[0-9.]*')[ \t\r\n]+
          encoding[ \t\r\n]*=[ \t\r\n]*
          (?:"([A-Za-z][\-A-Za-z0-9._]*)"|'([A-Za-z][\-A-Za-z0-9._]*)')/x =~ str
        encoding = $1 || $2 || Encoding::UTF_8
      when %r{text/html.*}
        sniff_encoding(str)
      end
    end
    return encoding
  end

  def sniff_encoding(str, encoding=nil)

    if enc = scanning_meta(str)
      enc

    elsif str.ascii_only?
      Encoding::US_ASCII
    elsif str.dup.force_encoding(Encoding::UTF_8).valid_encoding?
      Encoding::UTF_8
    end

  end

  def check_bom(str)
    case str.byteslice(0, 2)
    when "\xFE\xFF"
      return Encoding::UTF_16BE
    when "\xFF\xFE"
      return Encoding::UTF_16LE
    end
    if "\xEF\xBB\xBF" == str.byteslice(0, 3)
      return Encoding::UTF_8
    end
    nil
  end

  def scanning_meta(str)
    require 'strscan'
    ss = StringScanner.new(str)
    if ss.scan_until(/<meta[\t\n\f\r ]*/)
      attrs = {}
      got_pragma = false
      need_pragma = nil
      charset = nil

      while attr = get_attribute(ss)
        name, value = *attr
        next if attrs[name]
        attrs[name] = true
        case name
        when 'http-equiv'
          got_pragma = true if value == 'content-type'
        when 'content'
          encoding = extracting_encodings_from_meta_elements(value)
          unless charset
            charset = encoding
          end
          need_pragma = true
        when 'charset'
          need_pragma = false
          charset = value
        end
      end

      return if need_pragma.nil?
      return if need_pragma && !got_pragma

      charset = Encoding.find(charset) rescue nil
      return unless charset
      charset = Encoding::UTF_8 if charset == Encoding::UTF_16
      return charset
    end
    nil
  end

  def get_attribute(ss)
    ss.scan(/[\t\n\f\r \/]*/)
    if ss.peek(1) == '>'
      ss.getch
      return nil
    end
    name = ss.scan(/[^=\t\n\f\r \/>]*/)
    name.downcase!
    raise if name.empty?
    ss.skip(/[\t\n\f\r ]*/)
    if ss.getch != '='
      value = ''
      return [name, value]
    end
    ss.skip(/[\t\n\f\r ]*/)
    case ss.peek(1)
    when '"'
      ss.getch
      value = ss.scan(/[^"]+/)
      value.downcase!
      ss.getch
    when "'"
      ss.getch
      value = ss.scan(/[^']+/)
      value.downcase!
      ss.getch
    when '>'
      value = ''
    else
      value = ss.scan(/[^\t\n\f\r >]+/)
      value.downcase!
    end
    [name, value]
  end

  def extracting_encodings_from_meta_elements(value)

    if /charset[\t\n\f\r ]*=(?:"([^"]*)"|'([^']*)'|["']|\z|([^\t\n\f\r ;]+))/i =~ value
      return $1 || $2 || $3
    end
    return nil
  end

  def inflater
    return yield @socket unless Net::HTTP::HAVE_ZLIB
    return yield @socket unless @decode_content
    return yield @socket if self['content-range']

    v = self['content-encoding']
    case v&.downcase
    when 'deflate', 'gzip', 'x-gzip' then
      self.delete 'content-encoding'

      inflate_body_io = Inflater.new(@socket)

      begin
        yield inflate_body_io
        success = true
      ensure
        begin
          inflate_body_io.finish
          if self['content-length']
            self['content-length'] = inflate_body_io.bytes_inflated.to_s
          end
        rescue => err

          raise err if success
        end
      end
    when 'none', 'identity' then
      self.delete 'content-encoding'

      yield @socket
    else
      yield @socket
    end
  end

  def read_body_0(dest)
    inflater do |inflate_body_io|
      if chunked?
        read_chunked dest, inflate_body_io
        return
      end

      @socket = inflate_body_io

      unless @header['transfer-encoding']
        clen = content_length()
        if clen
          @socket.read clen, dest, @ignore_eof
          return
        end
        clen = range_length()
        if clen
          @socket.read clen, dest
          return
        end
      end
      @socket.read_all dest
    end
  end

  def read_chunked(dest, chunk_data_io)
    total = 0
    while true
      line = self.class.read_line(@socket, MAX_RESPONSE_HEADER_LENGTH).chop
      hexlen = line.slice(/\A\h+(?=[ \t]*(?:;|\r?\z))/) or
          raise Net::HTTPBadResponse, "wrong chunk size line: #{line}"
      len = hexlen.hex
      break if len == 0
      begin
        chunk_data_io.read len, dest
      ensure
        total += len
        @socket.read 2
      end
    end
    until self.class.read_line(@socket, MAX_RESPONSE_HEADER_LENGTH).chop.empty?

    end
  end

  def stream_check
    raise IOError, 'attempt to read body out of block' if @socket.nil? || @socket.closed?
  end

  def procdest(dest, block)
    raise ArgumentError, 'both arg and block given for HTTP method' if
      dest and block
    if block
      Net::ReadAdapter.new(block)
    else
      dest || +''
    end
  end

  class Inflater

    def initialize socket
      @socket = socket

      @inflate = Zlib::Inflate.new(32 + Zlib::MAX_WBITS)
    end

    def finish
      return if @inflate.total_in == 0
      @inflate.finish
    end

    def bytes_inflated
      @inflate.total_out
    end

    def inflate_adapter(dest)
      if dest.respond_to?(:set_encoding)
        dest.set_encoding(Encoding::ASCII_8BIT)
      elsif dest.respond_to?(:force_encoding)
        dest.force_encoding(Encoding::ASCII_8BIT)
      end
      block = proc do |compressed_chunk|
        @inflate.inflate(compressed_chunk) do |chunk|
          compressed_chunk.clear
          dest << chunk
        end
      end

      Net::ReadAdapter.new(block)
    end

    def read clen, dest, ignore_eof = false
      temp_dest = inflate_adapter(dest)

      @socket.read clen, temp_dest, ignore_eof
    end

    def read_all dest
      temp_dest = inflate_adapter(dest)

      @socket.read_all temp_dest
    end

  end

end

module Net

  class HTTPUnknownResponse < HTTPResponse

    HAS_BODY = true
    EXCEPTION_TYPE = HTTPError
  end

  class HTTPInformation < HTTPResponse

    HAS_BODY = false
    EXCEPTION_TYPE = HTTPError
  end

  class HTTPSuccess < HTTPResponse

    HAS_BODY = true
    EXCEPTION_TYPE = HTTPError
  end

  class HTTPRedirection < HTTPResponse

    HAS_BODY = true
    EXCEPTION_TYPE = HTTPRetriableError
  end

  class HTTPClientError < HTTPResponse

    HAS_BODY = true
    EXCEPTION_TYPE = HTTPClientException
  end

  class HTTPServerError < HTTPResponse

    HAS_BODY = true
    EXCEPTION_TYPE = HTTPFatalError
  end

  class HTTPContinue < HTTPInformation

    HAS_BODY = false
  end

  class HTTPSwitchProtocol < HTTPInformation

    HAS_BODY = false
  end

  class HTTPProcessing < HTTPInformation

    HAS_BODY = false
  end

  class HTTPEarlyHints < HTTPInformation

    HAS_BODY = false
  end

  class HTTPOK < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPCreated < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPAccepted < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPNonAuthoritativeInformation < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPNoContent < HTTPSuccess

    HAS_BODY = false
  end

  class HTTPResetContent < HTTPSuccess

    HAS_BODY = false
  end

  class HTTPPartialContent < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPMultiStatus < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPAlreadyReported < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPIMUsed < HTTPSuccess

    HAS_BODY = true
  end

  class HTTPMultipleChoices < HTTPRedirection

    HAS_BODY = true
  end
  HTTPMultipleChoice = HTTPMultipleChoices

  class HTTPMovedPermanently < HTTPRedirection

    HAS_BODY = true
  end

  class HTTPFound < HTTPRedirection

    HAS_BODY = true
  end
  HTTPMovedTemporarily = HTTPFound

  class HTTPSeeOther < HTTPRedirection

    HAS_BODY = true
  end

  class HTTPNotModified < HTTPRedirection

    HAS_BODY = false
  end

  class HTTPUseProxy < HTTPRedirection

    HAS_BODY = false
  end

  class HTTPTemporaryRedirect < HTTPRedirection

    HAS_BODY = true
  end

  class HTTPPermanentRedirect < HTTPRedirection

    HAS_BODY = true
  end

  class HTTPBadRequest < HTTPClientError

    HAS_BODY = true
  end

  class HTTPUnauthorized < HTTPClientError

    HAS_BODY = true
  end

  class HTTPPaymentRequired < HTTPClientError

    HAS_BODY = true
  end

  class HTTPForbidden < HTTPClientError

    HAS_BODY = true
  end

  class HTTPNotFound < HTTPClientError

    HAS_BODY = true
  end

  class HTTPMethodNotAllowed < HTTPClientError

    HAS_BODY = true
  end

  class HTTPNotAcceptable < HTTPClientError

    HAS_BODY = true
  end

  class HTTPProxyAuthenticationRequired < HTTPClientError

    HAS_BODY = true
  end

  class HTTPRequestTimeout < HTTPClientError

    HAS_BODY = true
  end
  HTTPRequestTimeOut = HTTPRequestTimeout

  class HTTPConflict < HTTPClientError

    HAS_BODY = true
  end

  class HTTPGone < HTTPClientError

    HAS_BODY = true
  end

  class HTTPLengthRequired < HTTPClientError

    HAS_BODY = true
  end

  class HTTPPreconditionFailed < HTTPClientError

    HAS_BODY = true
  end

  class HTTPPayloadTooLarge < HTTPClientError

    HAS_BODY = true
  end
  HTTPRequestEntityTooLarge = HTTPPayloadTooLarge

  class HTTPURITooLong < HTTPClientError

    HAS_BODY = true
  end
  HTTPRequestURITooLong = HTTPURITooLong
  HTTPRequestURITooLarge = HTTPRequestURITooLong

  class HTTPUnsupportedMediaType < HTTPClientError

    HAS_BODY = true
  end

  class HTTPRangeNotSatisfiable < HTTPClientError

    HAS_BODY = true
  end
  HTTPRequestedRangeNotSatisfiable = HTTPRangeNotSatisfiable

  class HTTPExpectationFailed < HTTPClientError

    HAS_BODY = true
  end

  class HTTPMisdirectedRequest < HTTPClientError

    HAS_BODY = true
  end

  class HTTPUnprocessableEntity < HTTPClientError

    HAS_BODY = true
  end

  class HTTPLocked < HTTPClientError

    HAS_BODY = true
  end

  class HTTPFailedDependency < HTTPClientError

    HAS_BODY = true
  end

  class HTTPUpgradeRequired < HTTPClientError

    HAS_BODY = true
  end

  class HTTPPreconditionRequired < HTTPClientError

    HAS_BODY = true
  end

  class HTTPTooManyRequests < HTTPClientError

    HAS_BODY = true
  end

  class HTTPRequestHeaderFieldsTooLarge < HTTPClientError

    HAS_BODY = true
  end

  class HTTPUnavailableForLegalReasons < HTTPClientError

    HAS_BODY = true
  end

  class HTTPInternalServerError < HTTPServerError

    HAS_BODY = true
  end

  class HTTPNotImplemented < HTTPServerError

    HAS_BODY = true
  end

  class HTTPBadGateway < HTTPServerError

    HAS_BODY = true
  end

  class HTTPServiceUnavailable < HTTPServerError

    HAS_BODY = true
  end

  class HTTPGatewayTimeout < HTTPServerError

    HAS_BODY = true
  end
  HTTPGatewayTimeOut = HTTPGatewayTimeout

  class HTTPVersionNotSupported < HTTPServerError

    HAS_BODY = true
  end

  class HTTPVariantAlsoNegotiates < HTTPServerError

    HAS_BODY = true
  end

  class HTTPInsufficientStorage < HTTPServerError

    HAS_BODY = true
  end

  class HTTPLoopDetected < HTTPServerError

    HAS_BODY = true
  end

  class HTTPNotExtended < HTTPServerError

    HAS_BODY = true
  end

  class HTTPNetworkAuthenticationRequired < HTTPServerError

    HAS_BODY = true
  end

end

class Net::HTTPResponse

  CODE_CLASS_TO_OBJ = {
    '1' => Net::HTTPInformation,
    '2' => Net::HTTPSuccess,
    '3' => Net::HTTPRedirection,
    '4' => Net::HTTPClientError,
    '5' => Net::HTTPServerError
  }.freeze
  CODE_TO_OBJ = {
    '100' => Net::HTTPContinue,
    '101' => Net::HTTPSwitchProtocol,
    '102' => Net::HTTPProcessing,
    '103' => Net::HTTPEarlyHints,

    '200' => Net::HTTPOK,
    '201' => Net::HTTPCreated,
    '202' => Net::HTTPAccepted,
    '203' => Net::HTTPNonAuthoritativeInformation,
    '204' => Net::HTTPNoContent,
    '205' => Net::HTTPResetContent,
    '206' => Net::HTTPPartialContent,
    '207' => Net::HTTPMultiStatus,
    '208' => Net::HTTPAlreadyReported,
    '226' => Net::HTTPIMUsed,

    '300' => Net::HTTPMultipleChoices,
    '301' => Net::HTTPMovedPermanently,
    '302' => Net::HTTPFound,
    '303' => Net::HTTPSeeOther,
    '304' => Net::HTTPNotModified,
    '305' => Net::HTTPUseProxy,
    '307' => Net::HTTPTemporaryRedirect,
    '308' => Net::HTTPPermanentRedirect,

    '400' => Net::HTTPBadRequest,
    '401' => Net::HTTPUnauthorized,
    '402' => Net::HTTPPaymentRequired,
    '403' => Net::HTTPForbidden,
    '404' => Net::HTTPNotFound,
    '405' => Net::HTTPMethodNotAllowed,
    '406' => Net::HTTPNotAcceptable,
    '407' => Net::HTTPProxyAuthenticationRequired,
    '408' => Net::HTTPRequestTimeout,
    '409' => Net::HTTPConflict,
    '410' => Net::HTTPGone,
    '411' => Net::HTTPLengthRequired,
    '412' => Net::HTTPPreconditionFailed,
    '413' => Net::HTTPPayloadTooLarge,
    '414' => Net::HTTPURITooLong,
    '415' => Net::HTTPUnsupportedMediaType,
    '416' => Net::HTTPRangeNotSatisfiable,
    '417' => Net::HTTPExpectationFailed,
    '421' => Net::HTTPMisdirectedRequest,
    '422' => Net::HTTPUnprocessableEntity,
    '423' => Net::HTTPLocked,
    '424' => Net::HTTPFailedDependency,
    '426' => Net::HTTPUpgradeRequired,
    '428' => Net::HTTPPreconditionRequired,
    '429' => Net::HTTPTooManyRequests,
    '431' => Net::HTTPRequestHeaderFieldsTooLarge,
    '451' => Net::HTTPUnavailableForLegalReasons,

    '500' => Net::HTTPInternalServerError,
    '501' => Net::HTTPNotImplemented,
    '502' => Net::HTTPBadGateway,
    '503' => Net::HTTPServiceUnavailable,
    '504' => Net::HTTPGatewayTimeout,
    '505' => Net::HTTPVersionNotSupported,
    '506' => Net::HTTPVariantAlsoNegotiates,
    '507' => Net::HTTPInsufficientStorage,
    '508' => Net::HTTPLoopDetected,
    '510' => Net::HTTPNotExtended,
    '511' => Net::HTTPNetworkAuthenticationRequired,
  }.freeze
end

module Net::HTTP::ProxyDelta
  private

  def conn_address
    proxy_address()
  end

  def conn_port
    proxy_port()
  end

  def edit_path(path)
    use_ssl? ? path : "http://#{addr_port()}#{path}"
  end
end
