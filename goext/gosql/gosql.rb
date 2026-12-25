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
