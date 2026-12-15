# Used only at selected sites. Keep the original binds for the page, and
# consult the live Rails cache for each value so clears and writes take effect.
class IbisSizeLookup < IbisCountLookup
  def record(connection, sql, reflection, bind)
    super
    @reflection = reflection
    @key = reflection.active_record_primary_key
    @cache_keys = {}
    yield.each { |param| @cache_keys[param.value_for_database] = [sql, [param]] }
  end

  def positive_size(association)
    reflection = association.reflection
    owner = association.owner
    return unless reflection.equal?(@reflection) && owner.persisted? &&
      !association.loaded? && association.target.empty? &&
      !association.instance_variable_get(:@association_ids) && !association.instance_variable_get(:@association_scope) &&
      !reflection.scope && !reflection.has_active_cached_counter? &&
      !@model.default_scopes? && !@model.current_scope && !@model.global_current_scope &&
      @model.arel_table.equal?(@table) && ActiveRecord.query_transformers.empty?

    # An association can customize its count or its scopes on a single owner.
    ar = ActiveRecord::Associations
    return unless association.method(:count_records).owner == ar::HasManyAssociation &&
      association.method(:scope).owner == ar::CollectionAssociation &&
      association.method(:association_scope).owner == ar::Association &&
      association.method(:target_scope).owner == ar::Association

    key = @cache_keys[owner._read_attribute(@key)]
    return unless key
    @model.with_connection do |connection|
      next unless connection.equal?(@connection) && connection.query_cache_enabled && connection.prepared_statements
      result = connection.lock.synchronize { connection.query_cache[key] }
      count = result&.rows&.first&.first
      next unless count.is_a?(Integer) && count > 0
      payload = connection.send(:cache_notification_info_result, @sql, "#{@model.name} Count", key.last, result)
      ActiveSupport::Notifications.instrument("sql.active_record", payload)
      count
    end
  end

  module Size
    def size
      plan = Thread.current[IbisCountLookup::SLOT]
      if plan.is_a?(IbisSizeLookup) && instance_of?(ActiveRecord::Associations::HasManyAssociation)
        count = plan.positive_size(self)
        return count if count
      end
      super
    end
  end
end

ActiveRecord::Associations::CollectionAssociation.prepend(IbisSizeLookup::Size) if IbisAssociationCounts::SUPPORTED
