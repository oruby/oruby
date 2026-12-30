# OpenSSL over Go's crypto packages: what ext/openssl defines for SSL,
# OpenSSL::Digest, OpenSSL::HMAC and secure random bytes.
module OpenSSL
  VERSION = "3.3.0"
  OPENSSL_VERSION = "Go crypto/tls"
  OPENSSL_LIBRARY_VERSION = OPENSSL_VERSION
  OPENSSL_VERSION_NUMBER = 0x30000000

  class OpenSSLError < StandardError; end

  # what is left in OpenSSL's error queue, which Go has none of
  def self.errors = []

  # Go's own cryptography, which has no FIPS provider to switch to
  def self.fips_mode = false

  def self.fips_mode=(on)
    raise OpenSSLError, "Turning on FIPS mode: not available, the cryptography is Go's" if on
  end

  module X509
    {
      PURPOSE_SSL_CLIENT: 1, PURPOSE_SSL_SERVER: 2, PURPOSE_NS_SSL_SERVER: 3, PURPOSE_SMIME_SIGN: 4,
      PURPOSE_SMIME_ENCRYPT: 5, PURPOSE_CRL_SIGN: 6, PURPOSE_ANY: 7, PURPOSE_OCSP_HELPER: 8,
      PURPOSE_TIMESTAMP_SIGN: 9, TRUST_COMPAT: 1, TRUST_SSL_CLIENT: 2, TRUST_SSL_SERVER: 3, TRUST_EMAIL:
      4, TRUST_OBJECT_SIGN: 5, TRUST_OCSP_SIGN: 6, TRUST_OCSP_REQUEST: 7, TRUST_TSA: 8, V_OK: 0,
      V_ERR_UNSPECIFIED: 1, V_ERR_UNABLE_TO_GET_ISSUER_CERT: 2, V_ERR_UNABLE_TO_GET_CRL: 3,
      V_ERR_UNABLE_TO_DECRYPT_CERT_SIGNATURE: 4, V_ERR_UNABLE_TO_DECRYPT_CRL_SIGNATURE: 5,
      V_ERR_UNABLE_TO_DECODE_ISSUER_PUBLIC_KEY: 6, V_ERR_CERT_SIGNATURE_FAILURE: 7,
      V_ERR_CRL_SIGNATURE_FAILURE: 8, V_ERR_CERT_NOT_YET_VALID: 9, V_ERR_CERT_HAS_EXPIRED: 10,
      V_ERR_CRL_NOT_YET_VALID: 11, V_ERR_CRL_HAS_EXPIRED: 12, V_ERR_ERROR_IN_CERT_NOT_BEFORE_FIELD: 13,
      V_ERR_ERROR_IN_CERT_NOT_AFTER_FIELD: 14, V_ERR_ERROR_IN_CRL_LAST_UPDATE_FIELD: 15,
      V_ERR_ERROR_IN_CRL_NEXT_UPDATE_FIELD: 16, V_ERR_OUT_OF_MEM: 17, V_ERR_DEPTH_ZERO_SELF_SIGNED_CERT:
      18, V_ERR_SELF_SIGNED_CERT_IN_CHAIN: 19, V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY: 20,
      V_ERR_UNABLE_TO_VERIFY_LEAF_SIGNATURE: 21, V_ERR_CERT_CHAIN_TOO_LONG: 22, V_ERR_CERT_REVOKED: 23,
      V_ERR_PATH_LENGTH_EXCEEDED: 25, V_ERR_INVALID_PURPOSE: 26, V_ERR_CERT_UNTRUSTED: 27,
      V_ERR_CERT_REJECTED: 28, V_ERR_SUBJECT_ISSUER_MISMATCH: 29, V_ERR_AKID_SKID_MISMATCH: 30,
      V_ERR_AKID_ISSUER_SERIAL_MISMATCH: 31, V_ERR_KEYUSAGE_NO_CERTSIGN: 32,
      V_ERR_UNABLE_TO_GET_CRL_ISSUER: 33, V_ERR_UNHANDLED_CRITICAL_EXTENSION: 34,
      V_ERR_KEYUSAGE_NO_CRL_SIGN: 35, V_ERR_UNHANDLED_CRITICAL_CRL_EXTENSION: 36, V_ERR_INVALID_NON_CA:
      37, V_ERR_PROXY_PATH_LENGTH_EXCEEDED: 38, V_ERR_KEYUSAGE_NO_DIGITAL_SIGNATURE: 39,
      V_ERR_PROXY_CERTIFICATES_NOT_ALLOWED: 40, V_ERR_INVALID_EXTENSION: 41,
      V_ERR_INVALID_POLICY_EXTENSION: 42, V_ERR_NO_EXPLICIT_POLICY: 43, V_ERR_DIFFERENT_CRL_SCOPE: 44,
      V_ERR_UNSUPPORTED_EXTENSION_FEATURE: 45, V_ERR_UNNESTED_RESOURCE: 46, V_ERR_PERMITTED_VIOLATION: 47,
      V_ERR_EXCLUDED_VIOLATION: 48, V_ERR_SUBTREE_MINMAX: 49, V_ERR_APPLICATION_VERIFICATION: 50,
      V_ERR_UNSUPPORTED_CONSTRAINT_TYPE: 51, V_ERR_UNSUPPORTED_CONSTRAINT_SYNTAX: 52,
      V_ERR_UNSUPPORTED_NAME_SYNTAX: 53, V_ERR_CRL_PATH_VALIDATION_ERROR: 54, V_ERR_PATH_LOOP: 55,
      V_ERR_SUITE_B_INVALID_VERSION: 56, V_ERR_SUITE_B_INVALID_ALGORITHM: 57, V_ERR_SUITE_B_INVALID_CURVE:
      58, V_ERR_SUITE_B_INVALID_SIGNATURE_ALGORITHM: 59, V_ERR_SUITE_B_LOS_NOT_ALLOWED: 60,
      V_ERR_SUITE_B_CANNOT_SIGN_P_384_WITH_P_256: 61, V_ERR_HOSTNAME_MISMATCH: 62, V_ERR_EMAIL_MISMATCH:
      63, V_ERR_IP_ADDRESS_MISMATCH: 64, V_ERR_DANE_NO_MATCH: 65, V_ERR_EE_KEY_TOO_SMALL: 66,
      V_ERR_CA_KEY_TOO_SMALL: 67, V_ERR_CA_MD_TOO_WEAK: 68, V_ERR_INVALID_CALL: 69, V_ERR_STORE_LOOKUP:
      70, V_ERR_NO_VALID_SCTS: 71, V_ERR_PROXY_SUBJECT_NAME_VIOLATION: 72, V_ERR_OCSP_VERIFY_NEEDED: 73,
      V_ERR_OCSP_VERIFY_FAILED: 74, V_ERR_OCSP_CERT_UNKNOWN: 75, V_ERR_INVALID_CA: 79
    }.each { |name, value| const_set(name, value) }

    class Extension
      def to_a = [oid, value, critical?]
      def to_h = { "oid" => oid, "value" => value, "critical" => critical? }
      def to_s = "#{oid} = #{"critical, " if critical?}#{value}"

      def to_der
        ASN1::Sequence.new([
          ASN1::ObjectId.new(__oid), (ASN1::Boolean.new(true) if critical?), ASN1::OctetString.new(value_der)
        ].compact).to_der
      end
    end

    class Name
      include Comparable

      # as X509_NAME_cmp: the shorter first
      def <=>(other)
        return unless Name === other
        a, b = __canonical, other.__canonical
        order = a.bytesize <=> b.bytesize
        order == 0 ? a <=> b : order
      end
      alias cmp <=>

      def eql?(other) = Name === other && __canonical == other.__canonical
      def hash = __canonical.hash

    end

    class Certificate
      def find_extension(oid) = extensions.find { |e| e.oid == oid }

      def ==(other) = Certificate === other && to_der == other.to_der

      def check_private_key(key)
        SSL.__check_key(self, key)
        true
      rescue SSL::SSLError
        false
      end
    end

    # what an SSLContext#verify_callback is called with
    class StoreContext
      attr_accessor :error
      attr_reader :error_string, :error_depth, :current_cert, :chain

      def self.__new(error, string, depth, cert, chain)
        ctx = allocate
        ctx.__send__(:__set, error, string, depth, cert, chain)
        ctx
      end
      private_class_method :new

      private def __set(error, string, depth, cert, chain)
        @error, @error_string, @error_depth, @current_cert, @chain = error, string, depth, cert, chain
      end
    end
  end

  # What MRI's ext/openssl/ossl_ssl.c defines, over Go's crypto/tls (ssl.go);
  # the rest is the release's own openssl/ssl.rb and openssl/buffering.rb
  module SSL
    VERIFY_NONE = 0
    VERIFY_PEER = 1
    VERIFY_FAIL_IF_NO_PEER_CERT = 2
    VERIFY_CLIENT_ONCE = 4

    OP_NO_EXTENDED_MASTER_SECRET = 0x1
    OP_CLEANSE_PLAINTEXT = 0x2
    OP_LEGACY_SERVER_CONNECT = 0x4
    OP_ENABLE_KTLS = 0x8
    OP_TLSEXT_PADDING = 0x10
    OP_SAFARI_ECDHE_ECDSA_BUG = 0x40
    OP_IGNORE_UNEXPECTED_EOF = 0x80
    OP_ALLOW_CLIENT_RENEGOTIATION = 0x100
    OP_DISABLE_TLSEXT_CA_NAMES = 0x200
    OP_ALLOW_NO_DHE_KEX = 0x400
    OP_DONT_INSERT_EMPTY_FRAGMENTS = 0x800
    OP_NO_QUERY_MTU = 0x1000
    OP_COOKIE_EXCHANGE = 0x2000
    OP_NO_TICKET = 0x4000
    OP_CISCO_ANYCONNECT = 0x8000
    OP_NO_SESSION_RESUMPTION_ON_RENEGOTIATION = 0x10000
    OP_NO_COMPRESSION = 0x20000
    OP_ALLOW_UNSAFE_LEGACY_RENEGOTIATION = 0x40000
    OP_NO_ENCRYPT_THEN_MAC = 0x80000
    OP_ENABLE_MIDDLEBOX_COMPAT = 0x100000
    OP_PRIORITIZE_CHACHA = 0x200000
    OP_CIPHER_SERVER_PREFERENCE = 0x400000
    OP_TLS_ROLLBACK_BUG = 0x800000
    OP_NO_ANTI_REPLAY = 0x1000000
    OP_NO_SSLv3 = 0x2000000
    OP_NO_TLSv1 = 0x4000000
    OP_NO_TLSv1_2 = 0x8000000
    OP_NO_TLSv1_1 = 0x10000000
    OP_NO_TLSv1_3 = 0x20000000
    OP_NO_RENEGOTIATION = 0x40000000
    OP_CRYPTOPRO_TLSEXT_BUG = 0x80000000
    OP_ALL = 0x80000850
    OP_NO_SSLv2 = OP_SINGLE_DH_USE = OP_SINGLE_ECDH_USE = OP_EPHEMERAL_RSA = 0

    SSL2_VERSION = 0x2
    SSL3_VERSION = 0x300
    TLS1_VERSION = 0x301
    TLS1_1_VERSION = 0x302
    TLS1_2_VERSION = 0x303
    TLS1_3_VERSION = 0x304

    def self.__version(version)
      return version if version.nil? || Integer === version
      names = { "SSL2" => 2, "SSL3" => 0x300, "TLS1" => 0x301, "TLS1_1" => 0x302, "TLS1_2" => 0x303, "TLS1_3" => 0x304 }
      names[version.to_s] or raise ArgumentError, "unrecognized version #{version.to_s.inspect}"
    end

    def self.__certificate(cert, key, extra, level)
      __check_level(cert, level, "ee")
      extra&.each { |c| __check_level(c, level, "ca") }
      begin
        __check_key(cert, key)
      rescue SSLError
        raise ArgumentError, "public key mismatch"
      end
      [cert, key, extra]
    end

    class SSLError < OpenSSLError
      def errors = []
    end
    class SSLErrorWaitReadable < SSLError
      include IO::WaitReadable
    end
    class SSLErrorWaitWritable < SSLError
      include IO::WaitWritable
    end

    class Session
      class SessionError < OpenSSLError; end

      attr_reader :time, :timeout

      # both are whole seconds, as in OpenSSL
      def time=(at)
        @time = Time.at(::Kernel.__implicit(Time === at || Float === at ? at.to_i : at, Integer))
      end

      def timeout=(seconds)
        @timeout = ::Kernel.__implicit(Float === seconds ? seconds.to_i : seconds, Integer)
      end

      # the session of a connected SSLSocket, the last its server sent, or
      # one that #to_der or #to_pem wrote. That is a form of its own: Go's
      # sessions are not OpenSSL's, so neither can read the other's.
      def initialize(from)
        if SSLSocket === from
          __of(from) or raise SessionError, "no session available"
          self.time = Time.now
          @timeout = from.context&.timeout || 7200
        else
          from = from.respond_to?(:read) ? from.read : from.to_str
          if (pem = from.b[/-----BEGIN SSL SESSION PARAMETERS-----(.*?)-----END SSL SESSION PARAMETERS-----/m, 1])
            from = pem.unpack1("m")
          end
          time, @timeout = __load(from) || raise(ArgumentError, "unknown type")
          @time = Time.at(time)
        end
      end

      def initialize_copy(other)
        __load(other.to_der)
        super
      end

      def to_der = __dump(@time.to_i, @timeout.to_i)

      def to_pem
        "-----BEGIN SSL SESSION PARAMETERS-----\n#{[to_der].pack("m48")}-----END SSL SESSION PARAMETERS-----\n"
      end

      def ==(other)
        Session === other && id == other.id
      end
    end

    class SSLContext
      SESSION_CACHE_OFF = 0x0
      SESSION_CACHE_CLIENT = 0x1
      SESSION_CACHE_SERVER = 0x2
      SESSION_CACHE_BOTH = 0x3
      SESSION_CACHE_NO_AUTO_CLEAR = 0x80
      SESSION_CACHE_NO_INTERNAL_LOOKUP = 0x100
      SESSION_CACHE_NO_INTERNAL_STORE = 0x200
      SESSION_CACHE_NO_INTERNAL = 0x300

      # Go's server keeps no sessions (it sends tickets), never renegotiates
      # and has no finite-field Diffie-Hellman: session_get_cb,
      # session_remove_cb, renegotiation_cb and tmp_dh_callback are not called
      attr_accessor :cert, :key, :client_ca, :ca_file, :ca_path, :timeout, :verify_mode, :verify_depth,
        :renegotiation_cb, :verify_callback, :cert_store, :extra_chain_cert, :client_cert_cb,
        :tmp_dh_callback, :session_id_context, :session_get_cb, :session_new_cb, :session_remove_cb,
        :alpn_protocols, :alpn_select_cb, :verify_hostname, :keylog_cb
      attr_writer :session_cache_mode, :session_cache_size

      alias ssl_timeout timeout
      alias ssl_timeout= timeout=

      def session_cache_mode = @session_cache_mode || SESSION_CACHE_SERVER
      def session_cache_size = @session_cache_size || 1024 * 20
      def options = @options || OP_NO_COMPRESSION | OP_ENABLE_MIDDLEBOX_COMPAT

      def options=(value)
        @options = value.nil? ? 0 : Integer(value)
      end

      def min_version=(version)
        @min_version = SSL.__version(version)
      end

      def max_version=(version)
        @max_version = SSL.__version(version)
      end

      def ciphers
        SSL.__ciphers(@ciphers)
      end

      def ciphers=(list)
        list = list.map { |c| Array === c ? c[0] : c }.join(":") if Array === list
        level = list.to_str[/@SECLEVEL=(\d)/, 1] unless list.nil?
        self.security_level = level.to_i if level
        @ciphers = list.nil? ? nil : SSL.__cipher_list(list.to_str)
      end

      def ecdh_curves=(list)
        @groups = SSL.__groups(list.to_str)
      end
      alias groups= ecdh_curves=

      def add_certificate(cert, key, extra = nil)
        (@certificates ||= []) << SSL.__certificate(cert, key, extra, security_level)
        self
      end

      # OpenSSL's levels 0 to 3: the sizes of keys, the protocol versions and
      # the cipher suites allowed. 4 and 5 leave out suites of TLS 1.3, which
      # Go does not let one choose.
      def security_level = @security_level || 2

      def security_level=(level)
        raise FrozenError.new("can't modify frozen #{self.class}: #{inspect}", receiver: self) if frozen?
        level = ::Kernel.__implicit(level, Integer)
        if level > 3
          raise NotImplementedError, "SSLContext#security_level= is not available above 3: TLS is Go's crypto/tls here"
        end
        @security_level = level < 0 ? 0 : level
      end

      # Go uses all three suites of TLS 1.3 it has, in an order of its own
      def ciphersuites=(list)
        raise FrozenError.new("can't modify frozen #{self.class}: #{inspect}", receiver: self) if frozen?
        return if list.nil?
        names = Array === list ? list.map { |c| Array === c ? c[0] : c } : list.to_str.split(":")
        have = %w[TLS_AES_256_GCM_SHA384 TLS_CHACHA20_POLY1305_SHA256 TLS_AES_128_GCM_SHA256]
        unless (names - have - %w[TLS_AES_128_CCM_SHA256 TLS_AES_128_CCM_8_SHA256]).empty?
          raise SSLError, "SSL_CTX_set_ciphersuites: no cipher match"
        end
        unless (have - names).empty?
          raise NotImplementedError, "SSLContext#ciphersuites= cannot leave out #{(have - names).join(", ")}: TLS is Go's crypto/tls here"
        end
      end

      undef_method :initialize_copy
      undef_method :dup
      undef_method :clone

      def self.__own_defaults
        params = DEFAULT_PARAMS.reject { |k, _| k == :min_version || k == :ciphers }.freeze
        remove_const(:DEFAULT_PARAMS)
        const_set(:DEFAULT_PARAMS, params)
      end

      # frozen by the first connection, as MRI's
      def setup
        return nil if frozen?
        if @cert && @key
          SSL.__check_level(@cert, security_level, "ee")
          SSL.__check_key(@cert, @key)
        end
        begin
          X509::Store.new.add_file(@ca_file) if @ca_file
        rescue X509::StoreError
          raise SSLError, "SSL_CTX_load_verify_file: no certificate or crl found"
        end
        __init
        freeze
        true
      end

      %w[sigalgs client_sigalgs tmp_dh srtp_profiles npn_protocols npn_select_cb].each do |name|
        define_method(:"#{name}=") do |value|
          raise NotImplementedError, "SSLContext##{name}= is not available: TLS is Go's crypto/tls here" unless value.nil?
        end
      end
    end

    class SSLSocket
      def initialize(io, context = SSLContext.new, sync_close: (no_sync_close = true; nil))
        unless SSLContext === context
          raise TypeError, "wrong argument type #{context.class} (expected OpenSSL/SSL/CTX)"
        end
        context.setup
        @sync_close = sync_close unless no_sync_close
        @io = io
        @context = context
        # as in MRI the descriptor of a socket is read and written itself;
        # other IOs, and objects like one, through their methods
        __init(context, io, defined?(::BasicSocket) && ::BasicSocket === io ? true : false)
        super()
      end

      attr_reader :io
      alias to_io io

      def hostname=(name)
        @hostname = name&.to_str&.dup&.freeze
      end

      def cert = @context.cert

      def min_version=(version)
        @min_version = SSL.__version(version)
      end

      def max_version=(version)
        @max_version = SSL.__version(version)
      end

      # in place of the context's certificates
      def add_certificate(cert, key, extra = nil)
        (@certificates ||= []) << SSL.__certificate(cert, key, extra, @context.security_level)
        self
      end

      undef_method :dup
      undef_method :clone

      private

      def string_new_capacity(size) = String.new(capacity: size)

      # the socket's side of the TLS records: bytes, nil at its end, or what
      # to wait for
      def __recv
        @io.read_nonblock(32768, exception: false)
      end

      def __send(bytes)
        @io.write_nonblock(bytes, exception: false)
      end

      # ext/openssl's peeraddr= of an error message
      def __peer
        a = @io.remote_address
        a.ip? ? a.inspect_sockaddr : "(null)"
      rescue StandardError
        "(null)"
      end

      def __verify_host(cert, name)
        SSL.verify_certificate_identity(cert, name)
      end

      def __verify(ok, error, string, depth, cert, chain)
        ctx = X509::StoreContext.__new(error, string, depth, cert, chain)
        [@context.verify_callback.call(ok, ctx) ? true : false, ctx.error]
      end

      def __new_session
        @context.session_new_cb&.call([self, Session.new(self)])
      end
    end
  end

  class Digest
    class DigestError < OpenSSLError; end

    ALGORITHMS = {
      "MD5" => "MD5", "SHA1" => "SHA1", "SHA256" => "SHA256",
      "SHA384" => "SHA384", "SHA512" => "SHA512"
    }

    def self.__impl(name)
      key = name.to_s.upcase.delete("-")
      cls = ALGORITHMS[key]
      raise RuntimeError, "Unsupported digest algorithm (#{name}).: unknown object name" unless cls
      ::Digest.const_get(cls)
    end

    attr_reader :name

    def initialize(name, data = nil)
      if OpenSSL::Digest === name
        @name = name.name
      elsif String === name
        @name = name.upcase.delete("-")
      else
        raise TypeError, "wrong argument type #{name.class} (expected String or OpenSSL::Digest)"
      end
      @impl = Digest.__impl(@name).new
      @impl.update(data) if data
    end

    # a copy digests on from the same state, apart from the original
    def initialize_copy(other)
      super
      @impl = @impl.dup
    end

    def update(data)
      @impl.update(data)
      self
    end
    alias << update

    def reset
      @impl.reset
      self
    end

    def digest(data = nil)
      return Digest.__impl(@name).digest(data) if data
      @impl.digest
    end

    def hexdigest(data = nil)
      return Digest.__impl(@name).hexdigest(data) if data
      @impl.hexdigest
    end

    def base64digest(data = nil)
      [digest(data)].pack("m0")
    end

    # Digest::Instance#file: the file's bytes, read in chunks
    def file(path)
      File.open(path, "rb") do |f|
        while (buf = f.read(16384)) && !buf.empty?
          update(buf)
        end
      end
      self
    end

    # Digest::Class.file: OpenSSL::Digest::MD5.file(path)
    def self.file(path, *args)
      new(*args).file(path)
    end

    def digest_length
      @impl.digest_length
    end

    def block_length
      @impl.block_length
    end

    def self.digest(name, data)
      new(name).digest(data)
    end

    def self.hexdigest(name, data)
      new(name).hexdigest(data)
    end

    def self.base64digest(name, data)
      new(name).base64digest(data)
    end

    ALGORITHMS.each_key do |algo|
      klass = Class.new(self) do
        define_method(:initialize) { |data = nil| super(algo, data) }
      end
      const_set(algo, klass)
      klass.define_singleton_method(:digest) { |data| new.digest(data) }
      klass.define_singleton_method(:hexdigest) { |data| new.hexdigest(data) }
      klass.define_singleton_method(:base64digest) { |data| new.base64digest(data) }
    end
  end

  class HMACError < OpenSSLError; end

  class HMAC
    def self.__name(digest)
      digest.is_a?(OpenSSL::Digest) ? digest.name : digest.to_s
    end

    def self.digest(digest, key, data)
      OpenSSL.__hmac(__name(digest), key, data)
    end

    def self.hexdigest(digest, key, data)
      digest(digest, key, data).unpack1("H*")
    end

    def self.base64digest(digest, key, data)
      [digest(digest, key, data)].pack("m0")
    end

    def initialize(key, digest)
      @key = key
      @name = HMAC.__name(digest)
      @data = "".b
    end

    # a copy goes on from the data so far, apart from the original
    def initialize_copy(other)
      super
      @data = @data.dup
    end

    def update(data)
      @data << data
      self
    end
    alias << update

    def reset
      @data = "".b
      self
    end

    def digest
      OpenSSL.__hmac(@name, @key, @data)
    end

    def hexdigest
      digest.unpack1("H*")
    end
    alias to_s hexdigest
    alias inspect hexdigest

    def base64digest
      [digest].pack("m0")
    end

    def ==(other)
      other.is_a?(HMAC) && digest == other.digest
    end
  end

  module Random
    class RandomError < OpenSSLError; end

    # Limit each request to 16 MiB to avoid unbounded allocation.
    def self.random_bytes(n)
      unless n.is_a?(Integer) || n.is_a?(Float)
        unless n.respond_to?(:to_int, true)
          name = n.nil? ? "nil" : (n.equal?(true) || n.equal?(false) ? n.to_s : n.class.to_s)
          message = n.nil? ? "no implicit conversion from nil to integer" : "no implicit conversion of #{name} into Integer"
          raise TypeError, message
        end
        original = n
        n = n.__send__(:to_int)
        unless n.is_a?(Integer)
          raise TypeError, "can't convert #{original.class} into Integer (#{original.class}#to_int gives #{n.class})"
        end
      end
      OpenSSL.__random_bytes(n)
    end
  end

  def self.fixed_length_secure_compare(a, b)
    OpenSSL.__fixed_length_secure_compare(a, b)
  end

  def self.secure_compare(a, b)
    OpenSSL.__secure_compare(a, b)
  end

  class Cipher
    class AES < Cipher
      def initialize(*args)
        case args.length
        when 1 then super("AES-#{args[0]}-CBC")
        when 2 then super("AES-#{args[0]}-#{args[1]}")
        else raise ArgumentError, "wrong number of arguments"
        end
      end
    end

    class AES128 < Cipher
      def initialize(mode = "CBC"); super("AES-128-#{mode}"); end
    end

    class AES192 < Cipher
      def initialize(mode = "CBC"); super("AES-192-#{mode}"); end
    end

    class AES256 < Cipher
      def initialize(mode = "CBC"); super("AES-256-#{mode}"); end
    end
  end

  module ASN1
    TAG_CLASSES = {
      UNIVERSAL: 0,
      APPLICATION: 1,
      CONTEXT_SPECIFIC: 2,
      PRIVATE: 3,
    }.freeze

    class ASN1Data
      attr_accessor :value, :tag, :tag_class

      def initialize(value, tag, tag_class = :UNIVERSAL)
        @value = value
        @tag = tag
        @tag_class = tag_class
      end

      def to_der
        tc = TAG_CLASSES[@tag_class] || 0
        if @value.is_a?(Array)
          body = +"".b
          @value.each { |el| body << el.to_der }
          ASN1.__encode_elem(tc, @tag, true, body)
        else
          ASN1.__encode_elem(tc, @tag, false, @value.to_s.b)
        end
      end
    end

    class Primitive < ASN1Data
      def initialize(value, tag = nil, tagging = nil, tag_class = :UNIVERSAL)
        super(value, tag || self.class::TAG, tag_class)
      end
    end

    class Constructive < ASN1Data
      include Enumerable

      def initialize(value, tag = nil, tagging = nil, tag_class = :UNIVERSAL)
        super(value, tag || self.class::TAG, tag_class)
      end

      def each(&block)
        @value.each(&block)
      end
    end

    class Boolean < Primitive
      TAG = 1
      def to_der
        ASN1.__encode_elem(0, 1, false, @value ? "\xFF".b : "\x00".b)
      end
    end

    class Integer < Primitive
      TAG = 2
      def initialize(value, tag = nil, tagging = nil, tag_class = :UNIVERSAL)
        v = value.is_a?(OpenSSL::BN) ? value : OpenSSL::BN.new(value)
        super(v, tag || 2, tagging, tag_class)
      end

      def to_der
        ASN1.__encode_int(@value)
      end
    end

    class BitString < Primitive
      TAG = 3
      attr_accessor :unused_bits

      def initialize(value, tag = nil, tagging = nil, tag_class = :UNIVERSAL)
        @unused_bits = 0
        super(value, tag || 3, tagging, tag_class)
      end

      def to_der
        ASN1.__encode_elem(0, 3, false, (@unused_bits || 0).chr.b + @value.to_s.b)
      end
    end

    class OctetString < Primitive
      TAG = 4
    end

    class Null < Primitive
      TAG = 5
      def initialize(value = nil, tag = nil, tagging = nil, tag_class = :UNIVERSAL)
        super(nil, tag || 5, tagging, tag_class)
      end
      def to_der
        "\x05\x00".b
      end
    end

    class ObjectId < Primitive
      TAG = 6
      alias oid value
      def to_der
        ASN1.__encode_oid(@value.to_s)
      end
    end

    class UTF8String < Primitive; TAG = 12; end
    class PrintableString < Primitive; TAG = 19; end
    class IA5String < Primitive; TAG = 22; end
    class Sequence < Constructive; TAG = 16; end
    class Set < Constructive; TAG = 17; end
  end
end

class Integer
  def to_bn
    OpenSSL::BN.new(self)
  end
end
