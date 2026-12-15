# Installed in a staged Rails app only for templates selected at build time.
# This pass uses the Rails 8.1 SQLite query cache and synchronous, bound SQL.
module IbisAssociationCounts
  SUPPORTED = ActiveRecord::VERSION::STRING == "8.1.4.1"
  SLOT = :__ibis_association_count
  def self.read(relation, owner, name, plan = nil)
    return yield unless SUPPORTED && relation.is_a?(ActiveRecord::Relation) && relation.loaded?
    rows = relation.records
    return yield unless rows.length.between?(2, 256) && rows.first.equal?(owner)
    reflection = owner.class.reflect_on_association(name)
    return yield unless reflection && reflection.macro == :has_many && !reflection.scope &&
      (reflection.options.keys - [:dependent, :inverse_of]).empty? &&
      !reflection.has_active_cached_counter? && !reflection.klass.default_scopes? &&
      owner.method(name).owner == owner.class.generated_association_methods
    return yield unless reflection.foreign_key.is_a?(String) &&
      reflection.klass.columns_hash[reflection.foreign_key]&.type == :integer
    key = reflection.active_record_primary_key
    return yield unless key.is_a?(String) && rows.all? { |r| r.instance_of?(owner.class) && r.persisted? && r[key].is_a?(Integer) }

    slot = Thread.current
    old = slot[SLOT]
    begin
      slot[SLOT] = [rows.map { |r| r[key] }, reflection, plan]
      yield
    ensure
      slot[SLOT] = old
    end
  end

  module SQLiteCounts
    private

    def cache_sql(sql, name, binds, &block)
      context = Thread.current[IbisAssociationCounts::SLOT]
      if context && binds.length == 1 && binds.first.instance_of?(ActiveRecord::Relation::QueryAttribute)
        ids, reflection, plan = context
        bind = binds.first
        table = quote_table_name(reflection.klass.table_name)
        column = quote_column_name(reflection.foreign_key)
        predicate = "#{table}.#{column}"
        if sql == "SELECT COUNT(*) FROM #{table} WHERE #{predicate} = ?" &&
            bind.value_for_database == ids.first && bind.type.type == :integer &&
            ActiveRecord.query_transformers.empty? && !query_cache[[sql, binds]]
          ids = ids.uniq
          params = ids.map { |id| bind.with_cast_value(id) }
          return super unless params.each_with_index.all? { |param, i| param.value_for_database == ids[i] }
          grouped = "SELECT #{predicate}, COUNT(*) FROM #{table} WHERE #{predicate} IN (#{(['?'] * ids.length).join(', ')}) GROUP BY #{predicate}"
          counts = internal_exec_query(grouped, "Ibis Association Counts", params).rows.to_h
          plan&.record(self, sql, reflection, bind) { params }
          params.each_with_index do |param, index|
            query_cache.compute_if_absent([sql, [param]]) do
              ActiveRecord::Result.new(["COUNT(*)"], [[counts.fetch(ids[index], 0)]])
            end
          end
        end
      end
      super
    end
  end
end

if IbisAssociationCounts::SUPPORTED
  ActiveSupport.on_load(:active_record_sqlite3adapter) { prepend IbisAssociationCounts::SQLiteCounts }
end
