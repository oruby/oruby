module GoSQL
  class Error < StandardError
    attr_reader :error_number, :sql_state

    # what else the database told of the error, by name: "constraint", "detail"
    def fields
      @fields || {}
    end
  end

  class Result
    def to_h
      cols = columns
      rows.map do |row|
        h = {}
        cols.each_with_index { |col, i| h[col] = row[i] }
        h
      end
    end
  end

  # Up to size connections that threads share. A statement runs on any free
  # one; what needs the same connection for several (a transaction, SET, a
  # temporary table, an advisory lock, a prepared statement) takes one with
  # checkout or transaction. Connections open when needed, and close when idle
  # for idle_timeout or older than max_lifetime. All times are in seconds, nil
  # for none. Waiting longer than checkout_timeout for a free connection
  # raises TimeoutError.
  class Pool
    def initialize(driver, config = nil, size: 5, checkout_timeout: 5, idle_timeout: 300, max_lifetime: nil)
      __open(driver, config, size, checkout_timeout, idle_timeout, max_lifetime)
    end

    # Yields a Connection that is the block's alone, and closed to it after. A
    # transaction left open is rolled back; other settings are the block's to
    # undo.
    def checkout
      connection = __checkout
      begin
        yield connection
      ensure
        connection.close
      end
    end

    # Commits when the block ends; an exception, break, return or throw rolls
    # back. begin_statement: how to begin, e.g. "BEGIN ISOLATION LEVEL SERIALIZABLE".
    def transaction(begin_statement = begin_sql)
      checkout do |connection|
        connection.exec(begin_statement)
        result = yield connection
        connection.commit
        result
      end
    end

    private :__open, :__checkout, :begin_sql
  end

  def self.pool(driver, config = nil, **options)
    Pool.new(driver, config, **options)
  end

  ADAPTERS = {
    "gosql_mysql" => "GoSQLMySQLAdapter",
    "gosql_postgres" => "GoSQLPostgresAdapter",
    "gosql_postgresql" => "GoSQLPostgresAdapter",
    "gosql_sqlite" => "GoSQLSQLiteAdapter",
    "gosql_sqlite3" => "GoSQLSQLiteAdapter"
  }

  # Makes the driver gems' adapters known to ActiveRecord ("adapter:
  # gosql_postgres" in database.yml). Loading gosql does it if ActiveRecord or
  # ActiveSupport is there; call it if ActiveRecord is loaded later.
  def self.register_adapters
    ADAPTERS.each do |name, cls|
      ActiveRecord::ConnectionAdapters.register(name, "ActiveRecord::ConnectionAdapters::#{cls}", "active_record/connection_adapters/#{name}_adapter")
    end
  end
end

if defined?(ActiveRecord::ConnectionAdapters)
  GoSQL.register_adapters
elsif defined?(ActiveSupport) && ActiveSupport.respond_to?(:on_load)
  ActiveSupport.on_load(:active_record) { GoSQL.register_adapters }
end
