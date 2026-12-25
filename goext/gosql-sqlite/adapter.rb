require "active_record"
require "active_record/connection_adapters/sqlite3_adapter"

module ActiveRecord
  module ConnectionAdapters
    # Rails' SQLite adapter with its statements run by GoSQL. The sqlite3
    # library is loaded for the names Rails' code uses, not connected with.
    class GoSQLSQLiteAdapter < SQLite3Adapter
      class << self
        def new_client(config)
          ::GoSQL.connect("sqlite", config)
        rescue ::GoSQL::Error => error
          raise ActiveRecord::NoDatabaseError if error.error_number & 0xff == 14 # SQLITE_CANTOPEN
          raise ActiveRecord::ConnectionNotEstablished, error.message
        end
      end

      def initialize(...)
        super
        unless @config.fetch(:extensions, []).empty?
          raise ArgumentError, "gosql_sqlite cannot load SQLite extensions"
        end
      end

      def encoding
        query_value("PRAGMA encoding", "SCHEMA")
      end

      private
        # GoSQL.connect has set the timeout and the pragmas, Rails' defaults
        # among them
        def configure_connection
          check_version
        end

        def perform_query(raw_connection, sql, binds, type_casted_binds, prepare:, notification_payload:, batch: false)
          raw = if batch
            raw_connection.exec(sql)
          elsif binds.nil? || binds.empty?
            raw_connection.execute(sql)
          else
            raw_connection.execute(sql, type_casted_binds)
          end
          verified!

          affected_rows = write_query?(sql) ? raw.affected_rows : 0
          columns = raw.columns
          result = if columns.empty?
            ActiveRecord::Result.empty(affected_rows: affected_rows)
          else
            types = raw.column_types.map { |t| type_map.lookup(t) }
            ActiveRecord::Result.new(columns, raw.rows, types, affected_rows: affected_rows)
          end
          notification_payload[:affected_rows] = affected_rows
          notification_payload[:row_count] = result.length
          result
        end

        def translate_exception(exception, message:, sql:, binds:)
          case exception
          when ::GoSQL::Error::ConnectionError
            return ConnectionNotEstablished.new(exception, connection_pool: @pool)
          when ::GoSQL::Error
            if exception.error_number & 0xff == 5 # SQLITE_BUSY
              return StatementTimeout.new(message, sql: sql, binds: binds, connection_pool: @pool)
            end
          end
          super
        end
    end
  end
end
