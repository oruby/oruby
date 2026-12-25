# class: Enumerator
E123 = Enumerator.new { |y| y << 1; y << 2; y << 3 }

t("+: chain") { (E123 + [4, 5]).to_a }
t("each: block and no block") { r = []; [1, 2].to_enum.each { |x| r << x }; [r, [1, 2].to_enum.each.to_a] }
t("each_with_index: basic") { [10, 20].to_enum.each_with_index.to_a }
t("each_with_object: basic") { [1, 2].to_enum.each_with_object([]) { |x, a| a << x * 2 } }
t("feed: basic") { e = Enumerator.new { |y| r = y.yield(1); y.yield(r) }; [e.next, (e.feed(99)), e.next] }
t("inspect: string") { [1, 2].to_enum.inspect.include?("Enumerator") }
t("next: basic and stop") { e = [1, 2].to_enum; [e.next, e.next, (begin; e.next; rescue => ex; ex.class; end)] }
t("next_values: basic") { e = [1, 2].to_enum; [e.next_values, e.next_values] }
t("peek: basic") { e = [1, 2].to_enum; [e.peek, e.peek, e.next, e.peek] }
t("peek_values: basic") { e = [1, 2].to_enum; [e.peek_values, e.peek_values] }
t("produce: missing check") { Enumerator.respond_to?(:produce) }
t("product: missing check") { Enumerator.respond_to?(:product) }
t("rewind: basic") { e = [1, 2].to_enum; [e.next, e.next, e.rewind.class, e.next] }
t("size: basic") { [[1, 2, 3].to_enum.size, E123.size] }
t("with_index: offset") { [:a, :b].to_enum.with_index(10).to_a }
t("with_object: basic") { [1, 2].to_enum.with_object({}) { |x, h| h[x] = x * 2 } }
