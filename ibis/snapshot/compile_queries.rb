# frozen_string_literal: true

# Compile typed projection specs inside the initialized Rails application.
# No request or relation is executed and no application row is captured.
require "json"

def ibis_query_conditions(filters, resolve)
  conditions = {}
  filters.each do |filter|
    key = filter.fetch("column")
    value = resolve.call(filter.fetch("value"))
    if table = filter["table"]
      (conditions[table] ||= {})[key] = value
    else
      conditions[key] = value
    end
  end
  conditions
end

def ibis_relation(spec, conn, resolve, adapter)
  model = spec.fetch("model").constantize
  raise "adapter changed" unless model.connection_db_config.adapter == adapter && spec.fetch("adapter") == adapter
  raise "model mapping changed" unless model.table_name == spec.fetch("table") && model.primary_key.to_s == spec.fetch("primary_key")
  parent = conn.quote_table_name(model.table_name)
  col = ->(name) { conn.quote_column_name(name) }
  projections = Array(spec.fetch("columns")).map { |name| "#{parent}.#{col.call(name)}" }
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

  relation = if source = spec["source"]
    owner_model = source.fetch("model").constantize
    raise "association database changed" unless owner_model.connection_db_config.adapter == adapter &&
      owner_model.connection_db_config.name == model.connection_db_config.name && owner_model.primary_key == "id"
    reflection = owner_model.reflect_on_association(source.fetch("association"))
    raise "association mapping changed" unless reflection && reflection.klass == model && reflection.collection?
    # Instantiate only the proved primary key. An unscoped association chain
    # needs no other owner attributes and builds its relation without a read.
    owner = owner_model.instantiate("id" => resolve.call(source.fetch("id")))
    owner.public_send(reflection.name).scope
  else
    model.all
  end
  raise "source did not return the expected model relation" unless relation.is_a?(ActiveRecord::Relation) && relation.model == model

  if spec["exists_direct"]
    relation = relation.send(:construct_relation_for_exists, ibis_query_conditions(spec.fetch("filters"), resolve))
  elsif spec["steps"] || spec["default_scoped"]
    spec.fetch("steps", []).each do |step|
      case step.fetch("name")
      when "scope"
        relation = relation.public_send(step.fetch("scope"), *step.fetch("args", []).map { |arg| resolve.call(arg) })
        raise "scope did not return a relation for the original model" unless relation.is_a?(ActiveRecord::Relation) && relation.model == model
      when "joins"
        relation = relation.joins(*step.fetch("joins").map(&:to_sym))
      when "left_joins", "left_outer_joins"
        relation = relation.public_send(step.fetch("name"), *step.fetch("joins").map(&:to_sym))
      when "distinct"
        relation = relation.distinct
      when "where"
        relation = relation.where(ibis_query_conditions(step.fetch("filters"), resolve))
      when "where_not"
        relation = relation.where.not(ibis_query_conditions(step.fetch("filters"), resolve))
      when "where_lower"
        step.fetch("filters").each do |filter|
          c = col.call(filter.fetch("column"))
          relation = relation.where("LOWER(#{parent}.#{c}) = ?", resolve.call(filter.fetch("value")))
        end
      when "where_slug_or_id"
        filters = step.fetch("filters")
        raise "where_slug_or_id requires 2 filters" unless filters.size == 2
        slug_filter, id_filter = filters[0], filters[1]
        slug_col = col.call(slug_filter.fetch("column"))
        pk_col = col.call(model.primary_key)
        relation = relation.where("(LOWER(#{parent}.#{slug_col}) = ? OR #{parent}.#{pk_col} = ?)", resolve.call(slug_filter.fetch("value")), resolve.call(id_filter.fetch("value")))
      when "unscope_where"
        relation = relation.unscope(where: resolve.call(step.fetch("value")).to_sym)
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
  if spec["exists"]
    # Use Rails' actual exists? relation constructor, including its constant
    # projection and LIMIT 1, without executing the authorization query.
    relation = relation.send(:construct_relation_for_exists, :none) unless spec["exists_direct"]
  elsif agg = spec["aggregate"]
    relation = relation.select(Arel.sql(agg))
  else
    relation = relation.joins(joins.join(" ")) unless joins.empty?
    relation = relation.select(Arel.sql(projections.join(", ")))
  end
  relation
end

def ibis_compile_query(spec, sample)
  model = spec.fetch("model").constantize
  adapter = spec.fetch("adapter")
  inputs = {}
  model.with_connection do |conn|
    raise "prepared statements disabled" unless conn.prepared_statements
    resolve = ->(value) do
      if subquery = value["subquery"]
        ibis_relation(subquery, conn, resolve, adapter)
      elsif value.key?("input")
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
    relation = ibis_relation(spec, conn, resolve, adapter)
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
