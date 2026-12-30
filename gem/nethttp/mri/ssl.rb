# frozen_string_literal: true

# Ruby 4.1.0's openssl/ssl.rb without its documentation:
# scripts/gen_release_libs.rb writes this file.
if defined?(OpenSSL::SSL)

require "io/wait" if RUBY_VERSION < "3.2"
require "ipaddr"
require "socket"

module OpenSSL
  module SSL
    class SSLContext
      DEFAULT_PARAMS = {
        :verify_mode => OpenSSL::SSL::VERIFY_PEER,
        :verify_hostname => true,
        :options => -> {
          opts = OpenSSL::SSL::OP_ALL
          opts &= ~OpenSSL::SSL::OP_DONT_INSERT_EMPTY_FRAGMENTS
          opts |= OpenSSL::SSL::OP_NO_COMPRESSION
          opts
        }.call
      }

      if !OpenSSL::OPENSSL_VERSION.start_with?("OpenSSL")
        DEFAULT_PARAMS.merge!(
          min_version: OpenSSL::SSL::TLS1_VERSION,
          ciphers: %w{
            ECDHE-ECDSA-AES128-GCM-SHA256
            ECDHE-RSA-AES128-GCM-SHA256
            ECDHE-ECDSA-AES256-GCM-SHA384
            ECDHE-RSA-AES256-GCM-SHA384
            DHE-RSA-AES128-GCM-SHA256
            DHE-DSS-AES128-GCM-SHA256
            DHE-RSA-AES256-GCM-SHA384
            DHE-DSS-AES256-GCM-SHA384
            ECDHE-ECDSA-AES128-SHA256
            ECDHE-RSA-AES128-SHA256
            ECDHE-ECDSA-AES128-SHA
            ECDHE-RSA-AES128-SHA
            ECDHE-ECDSA-AES256-SHA384
            ECDHE-RSA-AES256-SHA384
            ECDHE-ECDSA-AES256-SHA
            ECDHE-RSA-AES256-SHA
            DHE-RSA-AES128-SHA256
            DHE-RSA-AES256-SHA256
            DHE-RSA-AES128-SHA
            DHE-RSA-AES256-SHA
            DHE-DSS-AES128-SHA256
            DHE-DSS-AES256-SHA256
            DHE-DSS-AES128-SHA
            DHE-DSS-AES256-SHA
            AES128-GCM-SHA256
            AES256-GCM-SHA384
            AES128-SHA256
            AES256-SHA256
            AES128-SHA
            AES256-SHA
          }.join(":").freeze,
        )
      end
      DEFAULT_PARAMS.freeze

      DEFAULT_CERT_STORE = OpenSSL::X509::Store.new
      DEFAULT_CERT_STORE.set_default_paths

      attr_accessor :servername_cb

      def initialize(version = nil)
        self.ssl_version = version if version
        self.verify_mode = OpenSSL::SSL::VERIFY_NONE
        self.verify_hostname = false
      end

      def set_params(params={})
        params = DEFAULT_PARAMS.merge(params)
        self.options |= params.delete(:options)
        params.each{|name, value| self.__send__("#{name}=", value) }
        if self.verify_mode != OpenSSL::SSL::VERIFY_NONE
          unless self.ca_file or self.ca_path or self.cert_store
            if not defined?(Ractor) or Ractor.current == Ractor.main
              self.cert_store = DEFAULT_CERT_STORE
            else
              self.cert_store = Ractor.current[:__openssl_default_store__] ||=
                OpenSSL::X509::Store.new.tap { |store|
                  store.set_default_paths
                }
            end
          end
        end
        return params
      end

      def ssl_version=(meth)
        meth = meth.to_s if meth.is_a?(Symbol)
        if /(?<type>_client|_server)\z/ =~ meth
          meth = $`
          if $VERBOSE
            warn "#{caller(1, 1)[0]}: method type #{type.inspect} is ignored"
          end
        end
        version = METHODS_MAP[meth.intern] or
          raise ArgumentError, "unknown SSL method `%s'" % meth
        self.min_version = self.max_version = version
      end

      METHODS_MAP = {
        SSLv23: 0,
        SSLv2: OpenSSL::SSL::SSL2_VERSION,
        SSLv3: OpenSSL::SSL::SSL3_VERSION,
        TLSv1: OpenSSL::SSL::TLS1_VERSION,
        TLSv1_1: OpenSSL::SSL::TLS1_1_VERSION,
        TLSv1_2: OpenSSL::SSL::TLS1_2_VERSION,
      }.freeze
      private_constant :METHODS_MAP

      METHODS = METHODS_MAP.flat_map { |name,|
        [name, :"#{name}_client", :"#{name}_server"]
      }.freeze
      deprecate_constant :METHODS
    end

    module SocketForwarder

      def fileno
        to_io.fileno
      end

      def addr
        to_io.addr
      end

      def peeraddr
        to_io.peeraddr
      end

      def local_address
        to_io.local_address
      end

      def remote_address
        to_io.remote_address
      end

      def setsockopt(level, optname, optval)
        to_io.setsockopt(level, optname, optval)
      end

      def getsockopt(level, optname)
        to_io.getsockopt(level, optname)
      end

      def fcntl(*args)
        to_io.fcntl(*args)
      end

      def closed?
        to_io.closed?
      end

      def do_not_reverse_lookup=(flag)
        to_io.do_not_reverse_lookup = flag
      end

      def close_on_exec=(value)
        to_io.close_on_exec = value
      end

      def close_on_exec?
        to_io.close_on_exec?
      end

      def wait(*args)
        to_io.wait(*args)
      end

      def wait_readable(*args)
        to_io.wait_readable(*args)
      end

      def wait_writable(*args)
        to_io.wait_writable(*args)
      end
    end

    def verify_certificate_identity(cert, hostname)
      should_verify_common_name = true
      cert.extensions.each{|ext|
        next if ext.oid != "subjectAltName"
        sequence = OpenSSL::ASN1.decode(ext.value_der)
        unless sequence.is_a?(OpenSSL::ASN1::Sequence) &&
            sequence.value.is_a?(Array)
          return false
        end
        sequence.value.each{|san|
          return false unless san.tag_class == :CONTEXT_SPECIFIC
          case san.tag
          when 2
            return false unless san.value.is_a?(String)
            should_verify_common_name = false
            return true if verify_hostname(hostname, san.value)
          when 7
            return false unless san.value.is_a?(String)
            should_verify_common_name = false
            if san.value.size == 4 || san.value.size == 16
              begin
                return true if san.value == IPAddr.new(hostname).hton
              rescue IPAddr::InvalidAddressError
              end
            end
          end
        }
      }
      if should_verify_common_name
        cert.subject.to_a.each{|oid, value|
          if oid == "CN"
            return true if verify_hostname(hostname, value)
          end
        }
      end
      return false
    rescue OpenSSL::OpenSSLError

      return false
    end
    module_function :verify_certificate_identity

    def verify_hostname(hostname, san)

      return false unless san.ascii_only?
      return false unless hostname.ascii_only?

      san_parts = san.downcase.split(".", -1)

      host_parts = hostname.downcase.delete_suffix(".").split(".", -1)

      return san_parts == host_parts if san_parts.size < 2

      return false unless san_parts.size == host_parts.size

      return false unless verify_wildcard(host_parts.shift, san_parts.shift)

      san_parts.join(".") == host_parts.join(".")
    end
    module_function :verify_hostname

    def verify_wildcard(domain_component, san_component)
      parts = san_component.split("*", -1)

      return false if parts.size > 2
      return san_component == domain_component if parts.size <= 1

      return false if domain_component.start_with?("xn--") && san_component != "*"

      parts[0].length + parts[1].length < domain_component.length &&
      domain_component.start_with?(parts[0]) &&
      domain_component.end_with?(parts[1])
    end
    module_function :verify_wildcard

    class SSLSocket
      include Buffering
      include SocketForwarder

      attr_reader :hostname

      attr_reader :context

      attr_accessor :sync_close

      def sysclose
        return if closed?
        ssl_shutdown
        nil
      rescue SystemCallError, OpenSSL::SSL::SSLError
      ensure
        io.close if sync_close
      end

      IO_TimeoutError = defined?(IO::TimeoutError) ? IO::TimeoutError : IOError
      private_constant :IO_TimeoutError

      def timeout
        io = self.io
        unless io.respond_to?(:timeout)
          return nil
        end
        io.timeout
      end

      def timeout=(value)
        io = self.io
        unless io.respond_to?(:timeout=)
          raise NotImplementedError,
            "IO#timeout= is not available on this Ruby version"
        end
        io.timeout = value
      end

      private def blocking(timeout = self.timeout)
        if timeout
          remaining = timeout
          start = Process.clock_gettime(Process::CLOCK_MONOTONIC)
        end

        while true
          ret = yield
          if :wait_readable == ret
            io.wait_readable(remaining) or raise IO_TimeoutError,
              "Timed out while waiting to become readable!"
          elsif :wait_writable == ret
            io.wait_writable(remaining) or raise IO_TimeoutError,
              "Timed out while waiting to become writable!"
          else
            return ret
          end

          if timeout
            now = Process.clock_gettime(Process::CLOCK_MONOTONIC)
            remaining = [0, timeout - (now - start)].max
          end
        end
      end

      private def check_nonblock(ret)
        if :wait_readable == ret
          raise SSLErrorWaitReadable, "read would block"
        elsif :wait_writable == ret
          raise SSLErrorWaitWritable, "write would block"
        else
          ret
        end
      end

      def connect(timeout: self.timeout)
        blocking(timeout) { ssl_connect }
      end

      def connect_nonblock(exception: true)
        ret = ssl_connect
        check_nonblock(ret) if exception
        ret
      end

      def accept(timeout: self.timeout)
        blocking(timeout) { ssl_accept }
      end

      def accept_nonblock(exception: true)
        ret = ssl_accept
        check_nonblock(ret) if exception
        ret
      end

      def sysread(length, buffer = nil)
        buffer ||= string_new_capacity(length)
        blocking {
          ssl_read(length, buffer) or raise EOFError, "end of file reached"
        }
      end

      private def sysread_nonblock(length, buffer = nil, exception: true)
        buffer ||= string_new_capacity(length)
        ret = ssl_read(length, buffer)
        if exception
          raise EOFError, "end of file reached" if ret.nil?
          check_nonblock(ret)
        end
        ret
      end

      def syswrite(string)
        blocking { ssl_write(string) }
      end

      private def syswrite_nonblock(string, exception: true)
        ret = ssl_write(string)
        check_nonblock(ret) if exception
        ret
      end

      def post_connection_check(hostname)
        if peer_cert.nil?
          msg = "Peer verification enabled, but no certificate received."
          if using_anon_cipher?
            msg += " Anonymous cipher suite #{cipher[0]} was negotiated. " \
                   "Anonymous suites must be disabled to use peer verification."
          end
          raise SSLError, msg
        end

        unless OpenSSL::SSL.verify_certificate_identity(peer_cert, hostname)
          raise SSLError, "hostname \"#{hostname}\" does not match the server certificate"
        end
        return true
      end

      def session
        SSL::Session.new(self)
      rescue SSL::Session::SessionError
        nil
      end

      def close_read

      end

      def close_write
        ssl_shutdown
        nil
      rescue SystemCallError, OpenSSL::SSL::SSLError
      end

      private def stop
        warn "OpenSSL::SSL::SSLSocket#stop is deprecated; use " \
          "#close_write or #ssl_shutdown instead"
        close_write
      end

      private

      def using_anon_cipher?
        ctx = OpenSSL::SSL::SSLContext.new
        ctx.ciphers = "aNULL"
        ctx.ciphers.include?(cipher)
      end

      class << self

        def open(remote_host, remote_port, local_host=nil, local_port=nil, context: nil)
          sock = ::TCPSocket.open(remote_host, remote_port, local_host, local_port)
          if context.nil?
            return OpenSSL::SSL::SSLSocket.new(sock)
          else
            return OpenSSL::SSL::SSLSocket.new(sock, context)
          end
        end
      end
    end

    if defined?(DTLSSocket)
    class DTLSSocket
      def initialize(io, context = SSLContext.dtls, **kwargs)
        super
      end

      private def blocking(timeout = self.timeout)
        if timeout
          deadline = Process.clock_gettime(Process::CLOCK_MONOTONIC) + timeout
        end

        while true
          ret = yield
          if :wait_readable != ret && :wait_writable != ret
            return ret
          end

          wait = event_timeout
          if deadline
            now = Process.clock_gettime(Process::CLOCK_MONOTONIC)
            remaining = [0, deadline - now].max
            wait = remaining if !wait || remaining < wait
          end
          if :wait_readable == ret
            io.wait_readable(wait)
          else
            io.wait_writable(wait)
          end

          if deadline
            now = Process.clock_gettime(Process::CLOCK_MONOTONIC)
            now < deadline or raise IO_TimeoutError,
              "Timed out while waiting to become " \
              "#{:wait_readable == ret ? "readable" : "writable"}!"
          end
          handle_events
        end
      end
    end
    end

    class SSLServer
      include SocketForwarder

      attr_accessor :start_immediately

      def initialize(svr, ctx)
        @svr = svr
        @ctx = ctx
        if !ctx.frozen? && !ctx.session_id_context

          prng = ::Random.new($0.hash)
          session_id = prng.bytes(16).unpack1('H*')
          @ctx.session_id_context = session_id
        end
        @start_immediately = true
      end

      def to_io
        @svr
      end

      def listen(backlog=Socket::SOMAXCONN)
        @svr.listen(backlog)
      end

      def shutdown(how=Socket::SHUT_RDWR)
        @svr.shutdown(how)
      end

      def accept

        sock, = @svr.accept
        begin
          ssl = OpenSSL::SSL::SSLSocket.new(sock, @ctx)
          ssl.sync_close = true
          ssl.accept if @start_immediately
          ssl
        rescue Exception => ex
          if ssl
            ssl.close
          else
            sock.close
          end
          raise ex
        end
      end

      def close
        @svr.close
      end
    end
  end
end

end
