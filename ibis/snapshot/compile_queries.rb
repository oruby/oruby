# frozen_string_literal: true

# Compile typed projection specs inside the initialized Rails application.
# No request or relation is executed and no application row is captured.
require "json"

def ibis_compile_query(spec, sample)
  model = spec.fetch("model").constantize
  inputs = {}
  resolve = ->(value) do
    if value.key?("input")
      index = value.fetch("input")
      sentinel = if value.fetch("type") == "int64"
        100_000 + sample * 10_000 + index
      else
        "__ibis_input_#{sample}_#{index}__"
      end
      inputs[index] = sentinel
      sentinel
    else
      value["literal"]
    end
  end

  model.with_connection do |conn|
    raise "adapter changed" unless model.connection_db_config.adapter == spec.fetch("adapter")
    raise "model mapping changed" unless model.table_name == spec.fetch("table") && model.primary_key == spec.fetch("primary_key")
    raise "prepared statements disabled" unless conn.prepared_statements
    parent = conn.quote_table_name(model.table_name)
    col = ->(name) { conn.quote_column_name(name) }
    projections = spec.fetch("columns").map { |name| "#{parent}.#{col.call(name)}" }
    joins = []
    spec.fetch("associations", []).each_with_index do |assoc, i|
      table = conn.quote_table_name(assoc.fetch("table"))
      fk = col.call(assoc.fetch("foreign_key"))
      pk = col.call(assoc.fetch("primary_key"))
      if assoc.fetch("macro") == "belongs_to"
        alias_name = "ibis_join#{i}"
        joins << "LEFT JOIN #{table} AS #{alias_name} ON #{parent}.#{fk} = #{alias_name}.#{pk}"
        assoc.fetch("columns").each { |name| projections << "#{alias_name}.#{col.call(name)}" }
      elsif assoc["count_only"]
        projections << "(SELECT COUNT(*) FROM #{table} AS ibis_child WHERE ibis_child.#{fk} = #{parent}.#{col.call(model.primary_key)})"
      end
    end

    relation = model.all
    if spec["steps"]
      spec.fetch("steps").each do |step|
        case step.fetch("name")
        when "scope"
          relation = relation.public_send(step.fetch("scope"), *step.fetch("args", []).map { |arg| resolve.call(arg) })
          raise "scope did not return a relation for the original model" unless relation.is_a?(ActiveRecord::Relation) && relation.model == model
        when "where"
          relation = relation.where(step.fetch("filters").to_h { |f| [f.fetch("column"), resolve.call(f.fetch("value"))] })
        when "order"
          relation = relation.order(step.fetch("orders").to_h { |o| [o.fetch("column"), o["descending"] ? :desc : :asc] })
        when "limit"
          relation = relation.limit(resolve.call(step.fetch("value")))
        when "offset"
          relation = relation.offset(resolve.call(step.fetch("value")))
        else
          raise "unsupported relation step"
        end
      end
    else
      spec.fetch("filters", []).each do |filter|
        relation = relation.where(filter.fetch("column") => resolve.call(filter.fetch("value")))
      end
      spec.fetch("orders", []).each do |order|
        relation = relation.order(order.fetch("column") => order["descending"] ? :desc : :asc)
      end
      relation = relation.limit(resolve.call(spec["limit"])) if spec["limit"]
      relation = relation.offset(resolve.call(spec["offset"])) if spec["offset"]
    end
    relation = relation.joins(joins.join(" ")) unless joins.empty?
    relation = relation.select(Arel.sql(projections.join(", ")))
    sql, binds, = conn.send(:to_sql_and_binds, relation.arel)
    values = binds.map { |bind| bind.respond_to?(:value_for_database) ? bind.value_for_database : bind }
    [sql, values, inputs]
  end
end

def ibis_capture_query(spec)
  sql, first, inputs = ibis_compile_query(spec, 1)
  other_sql, second, other_inputs = ibis_compile_query(spec, 2)
  raise "SQL depends on sample input values" unless sql == other_sql && first.size == second.size

  seen = []
  binds = first.zip(second).map do |a, b|
    if a == b
      raise "unsupported literal bind" unless a.nil? || a.is_a?(String) || a.is_a?(Integer) || a == true || a == false
      { value: a }
    else
      match = inputs.keys.select { |index| inputs[index] == a && other_inputs[index] == b }
      raise "unrecognized bind dependency" unless match.size == 1
      seen << match.first
      { input: match.first }
    end
  end
  raise "missing request bind" unless seen.uniq.sort == inputs.keys.sort
  { sql: sql, binds: binds }
rescue StandardError => error
  { error: "#{error.class}: #{error.message}" }
end

specs = JSON.parse(File.read(ARGV.fetch(0)))
captured = specs.to_h { |spec| [spec.fetch("key"), ibis_capture_query(spec)] }
File.write(ARGV.fetch(1), JSON.generate(captured))
