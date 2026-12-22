# The Ruby half of the sqlite3 Go gem: constants, Pragmas, FunctionProxy.
# cgo evaluates it at load time; the pure runtime loads sqlite3_ruby.mrb,
# compiled from it by the go:generate line in sqlite3_pure.go.
module SQLite3
  module Constants
    module TextRep
      UTF8          = 1
      UTF16LE       = 2
      UTF16BE       = 3
      UTF16         = 4
      ANY           = 5
      DETERMINISTIC = 0x800
    end

    module Open
      READONLY      = 0x00000001
      READWRITE     = 0x00000002
      CREATE        = 0x00000004
      URI           = 0x00000040
      MEMORY        = 0x00000080
      NOMUTEX       = 0x00008000
      FULLMUTEX     = 0x00010000
      SHAREDCACHE   = 0x00020000
      PRIVATECACHE  = 0x00040000
      NOFOLLOW      = 0x01000000
    end
  end

  module Pragmas
    def get_boolean_pragma(name)
      val = get_first_value("PRAGMA #{name}")
      val == 1 || val == true || val.to_s.downcase == "on"
    end

    def set_boolean_pragma(name, mode)
      case mode
      when true, 1, "1", "on", "ON", "yes", "YES", "true", "TRUE", :on
        execute("PRAGMA #{name} = ON")
      when false, 0, "0", "off", "OFF", "no", "NO", "false", "FALSE", :off
        execute("PRAGMA #{name} = OFF")
      else
        raise SQLite3::Exception, "unrecognized #{name} #{mode.inspect}"
      end
    end

    def get_int_pragma(name)
      get_first_value("PRAGMA #{name}").to_i
    end

    def set_int_pragma(name, value)
      execute("PRAGMA #{name} = #{value.to_i}")
    end

    def get_enum_pragma(name)
      get_first_value("PRAGMA #{name}")
    end

    def set_enum_pragma(name, value)
      execute("PRAGMA #{name} = #{value}")
    end

    %w[
      automatic_index case_sensitive_like cell_size_check checkpoint_fullfsync
      defer_foreign_keys foreign_keys fullfsync ignore_check_constraints
      legacy_alter_table legacy_file_format query_only read_uncommitted
      recursive_triggers reverse_unordered_selects trusted_schema
    ].each do |p|
      define_method(p) { get_boolean_pragma(p) }
      define_method("#{p}=") { |v| set_boolean_pragma(p, v) }
    end

    %w[
      analysis_limit application_id busy_timeout cache_size cache_spill
      hard_heap_limit incremental_vacuum journal_size_limit max_page_count
      mmap_size page_size schema_version soft_heap_limit threads user_version
      wal_autocheckpoint
    ].each do |p|
      define_method(p) { get_int_pragma(p) }
      define_method("#{p}=") { |v| set_int_pragma(p, v) }
    end

    %w[
      auto_vacuum encoding journal_mode locking_mode secure_delete
      synchronous temp_store
    ].each do |p|
      define_method(p) { get_enum_pragma(p) }
      define_method("#{p}=") { |v| set_enum_pragma(p, v) }
    end
  end

  class Database
    include Pragmas
  end
end

module SQLite3
  class FunctionProxy
    def result=(v)
      @__set = true
      @__res = v
    end

    def result
      @__res
    end

    def __set?
      @__set
    end
  end
end
