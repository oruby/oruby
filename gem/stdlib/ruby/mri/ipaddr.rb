# frozen_string_literal: true

# Ruby 4.1.0's ipaddr.rb without its documentation:
# scripts/gen_release_libs.rb writes this file.
require 'socket'

class IPAddr

  VERSION = "1.3.2"

  IN4MASK = 0xffffffff

  IN6MASK = 0xffffffffffffffffffffffffffffffff

  IN6FORMAT = (["%.4x"] * 8).join(':').freeze

  RE_IPV4ADDRLIKE = %r{
    \A
    \d+ \. \d+ \. \d+ \. \d+
    \z
  }x

  RE_IPV6ADDRLIKE_FULL = %r{
    \A
    (?:
      (?: [\da-f]{1,4} : ){7} [\da-f]{1,4}
    |
      ( (?: [\da-f]{1,4} : ){6} )
      (\d+) \. (\d+) \. (\d+) \. (\d+)
    )
    \z
  }xi

  RE_IPV6ADDRLIKE_COMPRESSED = %r{
    \A
    ( (?: (?: [\da-f]{1,4} : )* [\da-f]{1,4} )? )
    ::
    ( (?:
      ( (?: [\da-f]{1,4} : )* )
      (?:
        [\da-f]{1,4}
      |
        (\d+) \. (\d+) \. (\d+) \. (\d+)
      )
    )? )
    \z
  }xi

  class Error < ArgumentError; end

  class InvalidAddressError < Error; end

  class AddressFamilyError < Error; end

  class InvalidPrefixError < InvalidAddressError; end

  attr_reader :family

  def self.new_ntoh(addr)
    return new(ntop(addr))
  end

  def self.ntop(addr)
    if addr.is_a?(String) && addr.encoding != Encoding::BINARY
      raise InvalidAddressError, "invalid encoding (given #{addr.encoding}, expected BINARY)"
    end

    case addr.bytesize
    when 4
      addr.unpack('C4').join('.')
    when 16
      IN6FORMAT % addr.unpack('n8')
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def self.netmask(prefix, family = Socket::AF_UNSPEC)
    unless prefix.is_a?(Integer)
      raise InvalidPrefixError, "prefix must be an integer"
    end

    new(0, family).mask(prefix).netmask
  end

  def &(other)
    return clone_for_update.set(@addr & coerce_other(other).to_i)
  end

  def |(other)
    return clone_for_update.set(@addr | coerce_other(other).to_i)
  end

  def >>(num)
    return clone_for_update.set(@addr >> num)
  end

  def <<(num)
    return clone_for_update.set(addr_mask(@addr << num))
  end

  def ~
    return clone_for_update.set(addr_mask(~@addr))
  end

  def +(offset)
    clone_for_update.set(@addr + offset, @family)
  end

  def -(offset)
    clone_for_update.set(@addr - offset, @family)
  end

  def ==(other)
    if other.nil?
      return false
    end

    other = coerce_other(other)
  rescue
    false
  else
    @family == other.family && @addr == other.to_i
  end

  def mask(prefixlen)
    return clone_for_update.mask!(prefixlen)
  end

  def include?(other)
    other = coerce_other(other)
    return false unless other.family == family
    begin_addr <= other.begin_addr && end_addr >= other.end_addr
  end
  alias === include?

  def to_i
    return @addr
  end

  def to_bits
    case @family
    when Socket::AF_INET
      @addr.to_s(2).rjust(32, '0')
    when Socket::AF_INET6
      @addr.to_s(2).rjust(128, '0')
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def to_hex
    case @family
    when Socket::AF_INET
      @addr.to_s(16).rjust(8, '0')
    when Socket::AF_INET6
      @addr.to_s(16).rjust(32, '0')
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def to_s
    str = _to_string(@addr)
    return str if ipv4?

    str.gsub!(/\b0{1,3}([\da-f]+)\b/i, '\1')
    loop do
      break if str.sub!(/\A0:0:0:0:0:0:0:0\z/, '::')
      break if str.sub!(/\b0:0:0:0:0:0:0\b/, ':')
      break if str.sub!(/\b0:0:0:0:0:0\b/, ':')
      break if str.sub!(/\b0:0:0:0:0\b/, ':')
      break if str.sub!(/\b0:0:0:0\b/, ':')
      break if str.sub!(/\b0:0:0\b/, ':')
      break if str.sub!(/\b0:0\b/, ':')
      break
    end
    str.sub!(/:{3,}/, '::')

    if /\A::(ffff:)?([\da-f]{1,4}):([\da-f]{1,4})\z/i =~ str
      str = sprintf('::%s%d.%d.%d.%d', $1, $2.hex / 256, $2.hex % 256, $3.hex / 256, $3.hex % 256)
    end

    str << @zone_id if @zone_id
    str
  end

  def to_string
    str = _to_string(@addr)

    if @family == Socket::AF_INET6
      str << zone_id.to_s
    end

    return str
  end

  def as_json(*)
    if ipv4? && prefix == 32
      to_s
    elsif ipv6? && prefix == 128
      to_s
    else
      cidr
    end
  end

  def to_json(*a)
    %Q{"#{as_json(*a)}"}
  end

  def cidr
    "#{to_s}/#{prefix}"
  end

  def hton
    case @family
    when Socket::AF_INET, Socket::AF_INET6
      value = to_hex
      return [value].pack("H#{value.length}")
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def ipv4?
    return @family == Socket::AF_INET
  end

  def ipv6?
    return @family == Socket::AF_INET6
  end

  def loopback?
    case @family
    when Socket::AF_INET
      (@addr & 0xff000000 == 0x7f000000) && prefix >= 8
    when Socket::AF_INET6
      @addr == 1 ||
        (@addr >> 32 == 0xffff && (
          (@addr & 0xff000000 == 0x7f000000) && prefix >= 104
        ))
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def private?
    case @family
    when Socket::AF_INET
      (@addr & 0xff000000 == 0x0a000000) && prefix >= 8 ||
        (@addr & 0xfff00000 == 0xac100000) && prefix >= 12 ||
        (@addr & 0xffff0000 == 0xc0a80000) && prefix >= 16
    when Socket::AF_INET6
      (@addr & 0xfe00_0000_0000_0000_0000_0000_0000_0000 == 0xfc00_0000_0000_0000_0000_0000_0000_0000) && prefix >= 7 ||
        (@addr >> 32 == 0xffff && (
          (@addr & 0xff000000 == 0x0a000000) && prefix >= 104 ||
          (@addr & 0xfff00000 == 0xac100000) && prefix >= 108 ||
          (@addr & 0xffff0000 == 0xc0a80000) && prefix >= 112
        ))
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def link_local?
    case @family
    when Socket::AF_INET
      (@addr & 0xffff0000 == 0xa9fe0000) && prefix >= 16
    when Socket::AF_INET6
      (@addr & 0xffc0_0000_0000_0000_0000_0000_0000_0000 == 0xfe80_0000_0000_0000_0000_0000_0000_0000) && prefix >= 10 ||
        (@addr >> 32 == 0xffff && (
          (@addr & 0xffff0000 == 0xa9fe0000) && prefix >= 112
        ))
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  alias link_local_unicast? link_local?

  def unspecified?
    case @family
    when Socket::AF_INET
      @addr == 0 && prefix == 32
    when Socket::AF_INET6
      @addr == 0 && prefix == 128 ||
        (@addr >> 32 == 0xffff && (@addr & IN4MASK) == 0) && prefix == 128
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def multicast?
    case @family
    when Socket::AF_INET
      (@addr & 0xf0000000 == 0xe0000000) && prefix >= 4
    when Socket::AF_INET6
      (@addr & 0xff00_0000_0000_0000_0000_0000_0000_0000 == 0xff00_0000_0000_0000_0000_0000_0000_0000) && prefix >= 8 ||
        (@addr >> 32 == 0xffff &&
          (@addr & 0xf0000000 == 0xe0000000) && prefix >= 100
        )
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def link_local_multicast?
    case @family
    when Socket::AF_INET
      (@addr & 0xffffff00 == 0xe0000000) && prefix >= 24
    when Socket::AF_INET6
      (@addr & 0xffff_0000_0000_0000_0000_0000_0000_0000 == 0xff02_0000_0000_0000_0000_0000_0000_0000) && prefix >= 16 ||
        (@addr >> 32 == 0xffff && (
          (@addr & 0xffffff00 == 0xe0000000) && prefix >= 120
        ))
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def ipv4_mapped?
    return ipv6? && (@addr >> 32) == 0xffff
  end

  def ipv4_compat?
    warn "IPAddr\##{__callee__} is obsolete", uplevel: 1 if $VERBOSE
    _ipv4_compat?
  end

  def _ipv4_compat?
    if !ipv6? || (@addr >> 32) != 0
      return false
    end
    a = (@addr & IN4MASK)
    return a != 0 && a != 1
  end

  private :_ipv4_compat?

  def ipv4_mapped
    if !ipv4?
      raise InvalidAddressError, "not an IPv4 address: #{to_s}"
    end
    clone = clone_for_update.set(@addr | 0xffff00000000, Socket::AF_INET6)
    clone.instance_variable_set(:@mask_addr, @mask_addr | 0xffffffffffffffffffffffff00000000)
    clone
  end

  def ipv4_compat
    warn "IPAddr\##{__callee__} is obsolete", uplevel: 1 if $VERBOSE
    if !ipv4?
      raise InvalidAddressError, "not an IPv4 address: #{to_s}"
    end
    clone = clone_for_update.set(@addr, Socket::AF_INET6)
    clone.instance_variable_set(:@mask_addr, @mask_addr | 0xffffffffffffffffffffffff00000000)
    clone
  end

  def native
    if !ipv4_mapped? && !_ipv4_compat?
      return self
    end
    return clone_for_update.set(@addr & IN4MASK, Socket::AF_INET)
  end

  def reverse
    case @family
    when Socket::AF_INET
      return _reverse + ".in-addr.arpa"
    when Socket::AF_INET6
      return ip6_arpa
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def ip6_arpa
    if !ipv6?
      raise InvalidAddressError, "not an IPv6 address: #{to_s}"
    end
    return _reverse + ".ip6.arpa"
  end

  def ip6_int
    if !ipv6?
      raise InvalidAddressError, "not an IPv6 address: #{to_s}"
    end
    return _reverse + ".ip6.int"
  end

  def succ
    return clone_for_update.set(@addr + 1, @family)
  end

  def <=>(other)
    other = coerce_other(other)
  rescue
    nil
  else
    @addr <=> other.to_i if other.family == @family
  end
  include Comparable

  def eql?(other)
    return self.class == other.class && self.hash == other.hash && self == other
  end

  def hash
    return ([@addr, @mask_addr, @zone_id].hash << 1) | (ipv4? ? 0 : 1)
  end

  def to_range
    self.class.new(begin_addr, @family)..self.class.new(end_addr, @family)
  end

  def prefix
    case @family
    when Socket::AF_INET
      n = IN4MASK ^ @mask_addr
      i = 32
    when Socket::AF_INET6
      n = IN6MASK ^ @mask_addr
      i = 128
    else
      raise AddressFamilyError, "unsupported address family"
    end
    while n.positive?
      n >>= 1
      i -= 1
    end
    i
  end

  def prefix=(prefix)
    case prefix
    when Integer
      mask!(prefix)
    else
      raise InvalidPrefixError, "prefix must be an integer"
    end
  end

  def inspect
    case @family
    when Socket::AF_INET
      af = "IPv4"
    when Socket::AF_INET6
      af = "IPv6"
      zone_id = @zone_id.to_s
    else
      raise AddressFamilyError, "unsupported address family"
    end
    return sprintf("#<%s: %s:%s%s/%s>", self.class.name,
                   af, _to_string(@addr), zone_id, _to_string(@mask_addr))
  end

  def netmask
    _to_string(@mask_addr)
  end

  def wildcard_mask
    case @family
    when Socket::AF_INET
      mask = IN4MASK ^ @mask_addr
    when Socket::AF_INET6
      mask = IN6MASK ^ @mask_addr
    else
      raise AddressFamilyError, "unsupported address family"
    end

    _to_string(mask)
  end

  def zone_id
    if @family == Socket::AF_INET6
      @zone_id
    else
      raise InvalidAddressError, "not an IPv6 address"
    end
  end

  def zone_id=(zid)
    if @family == Socket::AF_INET6
      case zid
      when nil, /\A%[-0-9A-Za-z._~]+\z/
        @zone_id = zid
      else
        raise InvalidAddressError, "invalid zone identifier for address"
      end
    else
      raise InvalidAddressError, "not an IPv6 address"
    end
  end

  protected

  def begin_addr
    @addr & @mask_addr
  end

  def end_addr
    case @family
    when Socket::AF_INET
      @addr | (IN4MASK ^ @mask_addr)
    when Socket::AF_INET6
      @addr | (IN6MASK ^ @mask_addr)
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def set(addr, *family)
    case family[0] ? family[0] : @family
    when Socket::AF_INET
      if addr < 0 || addr > IN4MASK
        raise InvalidAddressError, "invalid address: #{addr}"
      end
    when Socket::AF_INET6
      if addr < 0 || addr > IN6MASK
        raise InvalidAddressError, "invalid address: #{addr}"
      end
    else
      raise AddressFamilyError, "unsupported address family"
    end
    @addr = addr
    if family[0]
      @family = family[0]
      if @family == Socket::AF_INET
        @mask_addr &= IN4MASK

        @zone_id = nil
      end
    end
    return self
  end

  def mask!(mask)
    case mask
    when String
      case mask
      when /\A(0|[1-9]\d*)\z/
        prefixlen = mask.to_i
      when /\A\d+\z/
        raise InvalidPrefixError, "leading zeros in prefix"
      when %r{[/%]}
        raise InvalidAddressError, "invalid mask #{mask}"
      else
        m = IPAddr.new(mask)
        if m.family != @family
          raise InvalidPrefixError, "address family is not same"
        end
        @mask_addr = m.to_i
        n = @mask_addr ^ m.instance_variable_get(:@mask_addr)
        unless ((n + 1) & n).zero?
          raise InvalidPrefixError, "invalid mask #{mask}"
        end
        @addr &= @mask_addr
        return self
      end
    else
      prefixlen = mask
    end
    case @family
    when Socket::AF_INET
      if prefixlen < 0 || prefixlen > 32
        raise InvalidPrefixError, "invalid length"
      end
      masklen = 32 - prefixlen
      @mask_addr = ((IN4MASK >> masklen) << masklen)
    when Socket::AF_INET6
      if prefixlen < 0 || prefixlen > 128
        raise InvalidPrefixError, "invalid length"
      end
      masklen = 128 - prefixlen
      @mask_addr = ((IN6MASK >> masklen) << masklen)
    else
      raise AddressFamilyError, "unsupported address family"
    end
    @addr = ((@addr >> masklen) << masklen)
    return self
  end

  private

  def clone_for_update

    frozen? ? self.clone(freeze: false) : self.clone
  end

  def initialize(addr = '::', family = Socket::AF_UNSPEC)
    @mask_addr = nil
    if !addr.kind_of?(String)
      case family
      when Socket::AF_INET, Socket::AF_INET6
        set(addr.to_i, family)
        @mask_addr = (family == Socket::AF_INET) ? IN4MASK : IN6MASK
        return
      when Socket::AF_UNSPEC
        raise AddressFamilyError, "address family must be specified"
      else
        raise AddressFamilyError, "unsupported address family: #{family}"
      end
    end
    requested_family = family
    prefix, prefixlen = addr.split('/', 2)
    if prefix =~ /\A\[(.*)\]\z/i
      prefix = $1
      family = Socket::AF_INET6
      bracketed = true
    end
    if prefix =~ /\A(.*)(%[-0-9A-Za-z._~]+)\z/
      prefix = $1
      zone_id = $2
      family = Socket::AF_INET6
    end

    @addr = @family = nil
    if family == Socket::AF_UNSPEC || family == Socket::AF_INET
      @addr = in_addr(prefix)
      if @addr
        @family = Socket::AF_INET
      end
    end
    if !@addr && (family == Socket::AF_UNSPEC || family == Socket::AF_INET6)
      @addr = in6_addr(prefix)
      @family = Socket::AF_INET6
    end
    @zone_id = zone_id
    if requested_family != Socket::AF_UNSPEC && @family != requested_family
      raise AddressFamilyError, "address family mismatch"
    end
    if prefixlen
      mask!(prefixlen)

      if bracketed
        warn "bracketed IPv6 address with a prefix length is an invalid address " \
             "and will raise IPAddr::InvalidAddressError in a future version: #{addr}",
             uplevel: 1
      end
    else
      @mask_addr = (@family == Socket::AF_INET) ? IN4MASK : IN6MASK
    end
  end

  def coerce_other(other)
    case other
    when IPAddr
      other
    when String
      self.class.new(other)
    else
      self.class.new(other, @family)
    end
  end

  def in_addr(addr)
    case addr
    when Array
      octets = addr
    else
      RE_IPV4ADDRLIKE.match?(addr) or return nil
      octets = addr.split('.')
    end
    octets.inject(0) { |i, s|
      (n = s.to_i) < 256 or raise InvalidAddressError, "invalid address: #{addr}"
      (s != '0') && s.start_with?('0') and raise InvalidAddressError, "zero-filled number in IPv4 address is ambiguous: #{addr}"
      i << 8 | n
    }
  end

  def in6_addr(left)
    case left
    when RE_IPV6ADDRLIKE_FULL
      if $2
        addr = in_addr($~[2,4])
        left = $1 + ':'
      else
        addr = 0
      end
      right = ''
    when RE_IPV6ADDRLIKE_COMPRESSED
      if $4
        left.count(':') <= ($1.empty? ? 7 : 6) or raise InvalidAddressError, "invalid address: #{left}"
        addr = in_addr($~[4,4])
        left = $1
        right = $3 + '0:0'
      else
        left.count(':') <= ($1.empty? || $2.empty? ? 8 : 7) or
          raise InvalidAddressError, "invalid address: #{left}"
        left = $1
        right = $2
        addr = 0
      end
    else
      raise InvalidAddressError, "invalid address: #{left}"
    end
    l = left.split(':')
    r = right.split(':')
    rest = 8 - l.size - r.size
    (l + Array.new(rest, '0') + r).inject(0) { |i, s|
      i << 16 | s.hex
    } | addr
  end

  def addr_mask(addr)
    case @family
    when Socket::AF_INET
      return addr & IN4MASK
    when Socket::AF_INET6
      return addr & IN6MASK
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def _reverse
    case @family
    when Socket::AF_INET
      return (0..3).map { |i|
        (@addr >> (8 * i)) & 0xff
      }.join('.')
    when Socket::AF_INET6
      return to_hex.reverse.chars.join('.')
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

  def _to_string(addr)
    case @family
    when Socket::AF_INET
      return (0..3).map { |i|
        (addr >> (24 - 8 * i)) & 0xff
      }.join('.')
    when Socket::AF_INET6
      return (("%.32x" % addr).gsub!(/.{4}(?!$)/, '\&:'))
    else
      raise AddressFamilyError, "unsupported address family"
    end
  end

end

unless Socket.const_defined? :AF_INET6
  class Socket < BasicSocket

    AF_INET6 = Object.new.freeze
  end

  class << IPSocket
    private

    def valid_v6?(addr)
      case addr
      when IPAddr::RE_IPV6ADDRLIKE_FULL
        if $2
          $~[2,4].all? {|i| i.to_i < 256 }
        else
          true
        end
      when IPAddr::RE_IPV6ADDRLIKE_COMPRESSED
        if $4
          addr.count(':') <= 6 && $~[4,4].all? {|i| i.to_i < 256}
        else
          addr.count(':') <= 7
        end
      else
        false
      end
    end

    alias getaddress_orig getaddress

    public

    def getaddress(s)
      if valid_v6?(s)
        s
      else
        getaddress_orig(s)
      end
    end
  end
end
