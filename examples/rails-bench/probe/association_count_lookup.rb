# Diagnostic only. The seeded fixture does no writes or reader overrides during render.
module IbisCountAblation
  def read(relation, owner, name)
    if (counts = relation.instance_variable_get(:@__ibis_probe_counts))
      return counts.fetch(owner.id, 0)
    end
    Thread.current[:ibis_probe_relation] = relation
    begin
      super
    ensure
      Thread.current[:ibis_probe_relation] = nil
    end
  end

  module Capture
    private
    def internal_exec_query(sql, name = nil, *args, **kwargs, &block)
      result = super
      if name == "Ibis Association Counts" && (relation = Thread.current[:ibis_probe_relation])
        relation.instance_variable_set(:@__ibis_probe_counts, result.rows.to_h)
      end
      result
    end
  end
end
IbisAssociationCounts.singleton_class.prepend(IbisCountAblation)
ActiveSupport.on_load(:active_record_sqlite3adapter) { prepend IbisCountAblation::Capture }
