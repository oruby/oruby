require "active_record"
require "active_record/connection_adapters/postgresql_adapter"

module ActiveRecord
  module ConnectionAdapters
    # Rails' PostgreSQL adapter with its statements run by GoSQL. The pg
    # library is loaded for the names and decoders Rails' code uses, not
    # connected with. LISTEN/NOTIFY and COPY need pg's own connection
    # (adapter: postgresql).
    class GoSQLPostgresAdapter < PostgreSQLAdapter
      # The part of PG::Result Rails uses.
      class Result
        include Enumerable

        def initialize(result, decoders)
          @result = result
          @decoders = decoders
        end

        def fields
          @fields ||= @result.columns
        end

        def values
          @values ||= ::GoSQL::Postgres.decode_rows(@result, @decoders)
        end

        def decode(rows, decoders)
          fields.size.times do |i|
            decoder = decoders[ftype(i)] or next
            rows.each { |row| row[i] = decoder.decode(row[i]) if row[i] }
          end
          rows
        end

        def ftype(i)
          @result.type_oid(i)
        end

        def fmod(i)
          @result.type_mod(i)
        end

        def cmd_tuples
          @result.affected_rows
        end

        def ntuples
          @result.length
        end
        alias num_tuples ntuples
        alias count ntuples
        alias size ntuples
        alias length ntuples

        def nfields
          fields.size
        end

        def getvalue(row, column)
          values[row][column]
        end

        def [](row)
          (row = values[row]) && fields.zip(row).to_h
        end

        def each
          return to_enum(:each) unless block_given?
          names = fields
          values.each { |row| yield names.zip(row).to_h }
          self
        end

        def each_row(&block)
          values.each(&block)
        end

        def column_values(i)
          values.map { |row| row[i] }
        end

        def clear
        end
      end

      # What a PG::Error's result answers.
      class ErrorResult
        FIELDS = {
          PG::PG_DIAG_SEVERITY => "severity",
          PG::PG_DIAG_MESSAGE_PRIMARY => "message",
          PG::PG_DIAG_MESSAGE_DETAIL => "detail",
          PG::PG_DIAG_MESSAGE_HINT => "hint",
          PG::PG_DIAG_SCHEMA_NAME => "schema",
          PG::PG_DIAG_TABLE_NAME => "table",
          PG::PG_DIAG_COLUMN_NAME => "column",
          PG::PG_DIAG_CONSTRAINT_NAME => "constraint",
          PG::PG_DIAG_SOURCE_FUNCTION => "routine"
        }

        def initialize(error)
          @error = error
        end

        def error_field(field)
          field == PG::PG_DIAG_SQLSTATE ? @error.sql_state : @error.fields[FIELDS[field]]
        end
        alias result_error_field error_field

        def error_message
          @error.message
        end
      end

      # The part of PG::Connection Rails uses, over a GoSQL::Connection. Its
      # errors are PG's, which Rails' code rescues.
      class Connection
        TX_STATUS = { idle: PG::PQTRANS_IDLE, active: PG::PQTRANS_INTRANS, failed: PG::PQTRANS_INERROR }

        # decoders by type OID, applied to a result's values
        attr_reader :decoders

        def initialize(config)
          @config = config
          @decoders = {}
          open
        end

        def exec(sql)
          run { @db.execute(sql) }
        end
        alias async_exec exec
        alias query exec

        def exec_params(sql, binds)
          run { @db.execute(sql, encode(binds)) }
        end

        def prepare(name, sql)
          run { @db.prepare(name, sql) }
        end

        def exec_prepared(name, binds)
          run { @db.exec_prepared(name, encode(binds)) }
        end

        def get_last_result
        end

        def escape(string)
          @db.escape(string)
        end

        def escape_bytea(string)
          PG::Connection.escape_bytea(string)
        end

        def unescape_bytea(string)
          PG::Connection.unescape_bytea(string)
        end

        def set_client_encoding(encoding)
          exec("SET client_encoding TO '#{escape(encoding.to_s)}'")
        end

        # notices are not delivered
        def set_notice_receiver
        end

        def server_version
          exec("SHOW server_version_num").getvalue(0, 0).to_i
        end

        def status
          finished? ? PG::CONNECTION_BAD : PG::CONNECTION_OK
        end

        def transaction_status
          TX_STATUS.fetch(@db.transaction_status, PG::PQTRANS_UNKNOWN)
        end

        # a statement that was interrupted has ended the session, so there is
        # nothing to cancel
        def cancel
        end

        def block(*)
          true
        end

        def reset
          @db.close
          open
        end

        def finished?
          @db.closed?
        end

        def close
          @db.close
        end
        alias finish close

        def socket_io
        end

        private
          def open
            @db = guard { ::GoSQL.connect("postgres", @config) }
            @db.raw_bytea = true # Rails decodes them
          end

          def run(&block)
            Result.new(guard(&block), @decoders)
          end

          # Rails marks a binary value { value:, format: 1 }; any other String is
          # text, whatever its encoding
          def encode(binds)
            binds.map do |bind|
              case bind
              when Hash
                bind[:format] == 1 ? bind[:value].b : bind[:value]
              when String
                bind.encoding == Encoding::BINARY ? bind.dup.force_encoding(Encoding::UTF_8) : bind
              else
                bind
              end
            end
          end

          def guard
            yield
          rescue ::GoSQL::Error::ConnectionError => error
            state = error.sql_state
            raise PG::ConnectionBad, error.message, cause: error if state.nil? || state.empty?
            raise pg_error(error)
          rescue ::GoSQL::Error => error
            raise pg_error(error)
          end

          def pg_error(error)
            state = error.sql_state
            return PG::Error.new(error.message) if state.nil? || state.empty?

            classes = PG::ERROR_CLASSES
            cls = classes[state] || classes[state[0, 2]] || PG::ServerError
            cls.new(error.message, result: ErrorResult.new(error))
          end
      end

      # Rails looks column types up by the adapter's name in database.yml
      [:gosql_postgres, :gosql_postgresql].each do |adapter|
        ActiveRecord::Type.add_modifier({ array: true }, OID::Array, adapter: adapter)
        ActiveRecord::Type.add_modifier({ range: true }, OID::Range, adapter: adapter)
        {
          bit: OID::Bit, bit_varying: OID::BitVarying, binary: OID::Bytea, cidr: OID::Cidr, date: OID::Date,
          datetime: OID::DateTime, decimal: OID::Decimal, enum: OID::Enum, hstore: OID::Hstore, inet: OID::Inet,
          interval: OID::Interval, jsonb: OID::Jsonb, money: OID::Money, point: OID::Point,
          legacy_point: OID::LegacyPoint, uuid: OID::Uuid, vector: OID::Vector, xml: OID::Xml
        }.each { |name, type| ActiveRecord::Type.register(name, type, adapter: adapter) }
      end

      class << self
        def new_client(config)
          Connection.new(config)
        rescue PG::Error => error
          case error.respond_to?(:result) && error.result && error.result.error_field(PG::PG_DIAG_SQLSTATE)
          when "3D000"
            raise ActiveRecord::NoDatabaseError.db_error(config[:database])
          when "28P01", "28000"
            raise ActiveRecord::DatabaseConnectionError.username_error(config[:username])
          else
            raise ActiveRecord::ConnectionNotEstablished, error.message
          end
        end
      end

      def initialize(...)
        super
        # Rails keeps the options libpq knows; GoSQL takes database.yml's own.
        # The session settings are left to configure_connection.
        @connection_parameters = @config.except(:variables, :encoding, :min_messages, :schema_search_path, :schema_order)
      end

      def query(sql, name = nil, allow_retry: true, materialize_transactions: true) # :nodoc:
        result = internal_execute(sql, name, allow_retry: allow_retry, materialize_transactions: materialize_transactions)
        result.decode(result.values, QUERY_DECODERS)
      end

      def supports_close_prepared? # :nodoc:
        false
      end

      QUERY_DECODERS = { 17 => PG::TextDecoder::Bytea.new, 790 => MoneyDecoder.new }
      private_constant :QUERY_DECODERS

      private
        def add_pg_encoders
        end

        def add_pg_decoders
          decoders = @raw_connection.decoders
          decoders.clear
          decoders[1700] = PG::TextDecoder::Numeric.new
          decoders[1184] = PG::TextDecoder::TimestampWithTimeZone.new
          decoders[1082] = PG::TextDecoder::Date.new if decode_dates
          @mapped_default_timezone = nil
          update_typemap_for_default_timezone
        end

        def update_typemap_for_default_timezone
          return if @raw_connection.nil? || @raw_connection.decoders.empty? || @mapped_default_timezone == default_timezone

          @raw_connection.decoders[1114] =
            (default_timezone == :utc ? PG::TextDecoder::TimestampUtc : PG::TextDecoder::TimestampWithoutTimeZone).new
          @mapped_default_timezone = default_timezone
          reconfigure_connection_timezone
          true
        end
    end
  end
end

ActiveRecord::Tasks::DatabaseTasks.register_task(/gosql_postgres/, "ActiveRecord::Tasks::PostgreSQLDatabaseTasks")
