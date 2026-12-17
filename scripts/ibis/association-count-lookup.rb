# Loaded only in apps with an explicitly selected count site. The plan is a
# template local. It keeps a SQL shape, never the count or a query-cache store.
class IbisCountLookup
  SLOT = :__ibis_active_count_plan

  attr_reader :model, :column, :bind_type, :table

  def record(connection, sql, reflection, bind)
    @connection = connection
    @sql = sql
    @model = reflection.klass
    @table = @model.arel_table
    @column = reflection.foreign_key
    @bind_type = bind.type
  end

  def cached_result(connection, bind)
    if connection.equal?(@connection) && connection.query_cache_enabled && connection.prepared_statements
      connection.send(:lookup_sql_cache, @sql, "#{@model.name} Count", [bind])
    end
  end

  def read(relation, owner, name)
    return IbisAssociationCounts.read(relation, owner, name, self) { yield } unless @connection

    slot = Thread.current
    previous = slot[SLOT]
    begin
      slot[SLOT] = self
      yield
    ensure
      slot[SLOT] = previous
    end
  end

  module Calculation
    private

    def execute_simple_calculation(operation, column_name, distinct)
      plan = Thread.current[IbisCountLookup::SLOT]
      return super unless plan && operation == "count" && column_name == :all && !distinct && !@async &&
        model.equal?(plan.model) && @values.size == 1 && @values.key?(:where) && !@arel &&
        ActiveRecord.query_transformers.empty?

      predicate = where_clause.ast
      return super unless predicate.instance_of?(Arel::Nodes::Equality) &&
        predicate.left.instance_of?(Arel::Attributes::Attribute) &&
        predicate.left.relation.equal?(plan.table) && predicate.left.name == plan.column
      bind = predicate.right
      return super unless bind.instance_of?(ActiveRecord::Relation::QueryAttribute) &&
        bind.name == plan.column && bind.type.equal?(plan.bind_type) && bind.value_for_database.is_a?(Integer)

      result = model.with_connection { |connection| plan.cached_result(connection, bind) }
      return super unless result
      type_cast_calculated_value(result.cast_values.first, operation, nil)
    end
  end
end

ActiveRecord::AssociationRelation.prepend(IbisCountLookup::Calculation) if IbisAssociationCounts::SUPPORTED
