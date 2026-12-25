require "active_record"
require "active_record/connection_adapters/abstract_mysql_adapter"

module ActiveRecord
  module ConnectionAdapters
    # Rails' MySQL adapter over GoSQL, as its Trilogy and Mysql2 adapters are
    # over their clients.
    class GoSQLMySQLAdapter < AbstractMysqlAdapter
      # Rails and gems compare it with the names they know
      ADAPTER_NAME = "Mysql2"

      ER_BAD_DB_ERROR = 1049
      ER_DBACCESS_DENIED_ERROR = 1044
      ER_ACCESS_DENIED_ERROR = 1045

      class << self
        def new_client(config)
          ::GoSQL.connect("mysql", config)
        rescue ::GoSQL::Error => error
          case error.error_number
          when ER_DBACCESS_DENIED_ERROR, ER_BAD_DB_ERROR
            raise ActiveRecord::NoDatabaseError.db_error(config[:database])
          when ER_ACCESS_DENIED_ERROR
            raise ActiveRecord::DatabaseConnectionError.username_error(config[:username])
          else
            raise ActiveRecord::ConnectionNotEstablished, error.message
          end
        end

        private
          def initialize_type_map(m)
            super

            m.register_type(/char/i) do |sql_type|
              Type.lookup(:string, adapter: :gosql_mysql, limit: extract_limit(sql_type))
            end
            m.register_type(/^enum/i, Type.lookup(:string, adapter: :gosql_mysql))
            m.register_type(/^set/i, Type.lookup(:string, adapter: :gosql_mysql))
          end
      end

      ActiveRecord::Type.register(:immutable_string, adapter: :gosql_mysql) do |_, **args|
        Type::ImmutableString.new(true: "1", false: "0", **args)
      end
      ActiveRecord::Type.register(:string, adapter: :gosql_mysql) do |_, **args|
        Type::String.new(true: "1", false: "0", **args)
      end
      ActiveRecord::Type.register(:unsigned_integer, Type::UnsignedInteger, adapter: :gosql_mysql)

      TYPE_MAP = Type::TypeMap.new.tap { |m| initialize_type_map(m) }

      def initialize(config, *)
        # rows matched, not rows changed: what Rails counts
        super(config.merge(found_rows: true))
      end

      def supports_json?
        !mariadb? && database_version >= "5.7.8"
      end

      def supports_comments?
        true
      end

      def supports_comments_in_create?
        true
      end

      def supports_savepoints?
        true
      end

      def savepoint_errors_invalidate_transactions?
        true
      end

      def supports_lazy_transactions?
        true
      end

      def connected?
        !(@raw_connection.nil? || @raw_connection.closed?)
      end

      def active?
        return false unless connected?
        @lock.synchronize { @raw_connection.active? && (verified!; true) }
      end

      alias reset! reconnect!

      def disconnect!
        @lock.synchronize do
          super
          @raw_connection&.close
          @raw_connection = nil
        end
      end

      def discard!
        @lock.synchronize do
          super
          @raw_connection = nil
        end
      end

      def exec_insert(sql, name, binds, pk = nil, sequence_name = nil, returning: nil) # :nodoc:
        sql, binds = sql_for_insert(sql, pk, binds, returning)
        internal_execute(sql, name, binds)
      end

      private
        def text_type?(type)
          type = TYPE_MAP.lookup(type)
          type.is_a?(Type::String) || type.is_a?(Type::Text)
        end

        def error_number(exception)
          number = exception.error_number if exception.is_a?(::GoSQL::Error)
          number unless number == 0
        end

        def default_prepared_statements
          false
        end

        def connect
          @raw_connection = self.class.new_client(@config)
        rescue ConnectionNotEstablished => ex
          raise ex.set_pool(@pool)
        end

        def reconnect
          @raw_connection&.close
          @raw_connection = nil
          connect
        end

        def full_version
          database_version.full_version_string
        end

        def get_full_version
          with_raw_connection(allow_retry: true, materialize_transactions: false) do |conn|
            conn.query("SELECT VERSION()").rows[0][0]
          end
        end

        def translate_exception(exception, message:, sql:, binds:)
          if exception.is_a?(::GoSQL::Error::ConnectionError)
            return ConnectionFailed.new(message, connection_pool: @pool)
          end
          super
        end

        def perform_query(raw_connection, sql, binds, type_casted_binds, prepare:, notification_payload:, batch: false)
          result = if binds.nil? || binds.empty?
            raw_connection.execute(sql)
          else
            raw_connection.execute(sql, type_casted_binds)
          end
          verified!
          notification_payload[:affected_rows] = result.affected_rows
          notification_payload[:row_count] = result.length
          result
        end

        def cast_result(result)
          columns = result.columns
          return ActiveRecord::Result.empty(affected_rows: result.affected_rows) if columns.empty?

          rows = result.rows
          result.column_types.each_with_index do |type, i|
            cast = ruby_cast(type) or next
            rows.each { |row| row[i] = cast.call(row[i]) if row[i] }
          end
          ActiveRecord::Result.new(columns, rows, affected_rows: result.affected_rows)
        end

        # what mysql2 makes of the types GoSQL gives as text
        def ruby_cast(type)
          case type
          when "DECIMAL"
            ->(text) { BigDecimal(text) }
          when "DATE"
            type = Type::Date.new
            ->(text) { type.deserialize(text) }
          when "DATETIME", "TIMESTAMP"
            type = Type::DateTime.new(precision: 6)
            ->(text) { type.deserialize(text) }
          when "TIME"
            type = Type::Time.new(precision: 6)
            ->(text) { type.deserialize(text) }
          end
        end

        def affected_rows(result)
          result.affected_rows
        end

        def last_inserted_id(result)
          supports_insert_returning? ? super : result.last_insert_id
        end

        def execute_batch(statements, name = nil, **kwargs)
          statements.each { |statement| raw_execute(statement, name, batch: true, **kwargs) }
        end

        def multi_statements_enabled?
          false
        end

        def handle_warnings(_result, sql)
          return if ActiveRecord.db_warnings_action.nil?

          @raw_connection.query("SHOW WARNINGS").each do |level, code, message|
            warning = SQLWarning.new(message, code, level, sql, @pool)
            ActiveRecord.db_warnings_action.call(warning) unless warning_ignored?(warning)
          end
        end
    end

    ActiveSupport.run_load_hooks(:active_record_gosqlmysqladapter, GoSQLMySQLAdapter)
  end
end
