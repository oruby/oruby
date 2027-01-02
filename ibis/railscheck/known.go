package railscheck

import . "github.com/oruby/oruby/ibis/railsparts"

// known are the reviewed fingerprints (file#name to fingerprint), with the
// variant a text needs. Reviewed: every release of Rails 8.1.0-8.1.4.1 and
// i18n 1.14.0-1.15.2; the comments name the first and last release of a run.
var known = map[string]map[string]Variant{
	"arel/visitors/to_sql.rb#initialize": {
		"1ae4d4580b76": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#compile": {
		"0c5378d82b1a": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SelectStatement": {
		"6dce160786aa": 0, // 8.1.0-8.1.4.1
		"7e7b3dc42544": 0, // 8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SelectOptions": {
		"71d9a9f4dfbd": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SelectCore": {
		"969c8a72bf05": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_OptimizerHints": {
		"7da53ceec3c4": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#collect_optimizer_hints": {
		"e16b1848ab53": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Comment": {
		"2bf0e1a82d6b": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#collect_nodes_for": {
		"5dc5feaddf89": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_JoinSource": {
		"cb7a93477c3d": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Table": {
		"559b37fa1c3e": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_TableAlias": {
		"60851f06dafa": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Attributes_Attribute": {
		"4bce4fba7c88": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SqlLiteral": {
		"33adc72e7540": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_BoundSqlLiteral": {
		"ce9463b78b60": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Equality": {
		"971c7fb06938": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NotEqual": {
		"ad7bbd2d6deb": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_As": {
		"e8ef6df4b79c": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Between": {
		"001974542089": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_In": {
		"17cd1dbfe680": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NotIn": {
		"6c5fe3152d12": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_HomogeneousIn": {
		"952658f2cd14": 0, // 8.1.0-8.1.4.1
		"05c70e295566": 0, // 8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_And": {
		"6ab5bec98625": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Or": {
		"b78b87760618": 0, // 8.1.0-8.1.4.1
		"a4da64ec005e": 0, // 8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Grouping": {
		"e6d17d2ca3e5": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_On": {
		"1653ff6bdcfc": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Limit": {
		"bb12c04e280f": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Offset": {
		"26eca91fac1d": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Lock": {
		"9de4237b0466": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Group": {
		"074537b8f637": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Ascending": {
		"8f4ee6e154bc": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Descending": {
		"bf57addc52a2": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NullsFirst": {
		"92694ec81610": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NullsLast": {
		"3acbf6333160": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_InnerJoin": {
		"3442b946af94": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_OuterJoin": {
		"e4d24fb706fb": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_RightOuterJoin": {
		"7abb700f717f": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_FullOuterJoin": {
		"821423becf34": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Count": {
		"0418a3f6d21d": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Sum": {
		"2a86dfbc46b5": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Max": {
		"c5b8851d62dd": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Min": {
		"b5cec4a299c5": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Avg": {
		"571a95335c72": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Distinct": {
		"6caf3cbd645a": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_True": {
		"1f1275b9c225": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_False": {
		"60172ef036c1": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_BindParam": {
		"e8b8ce5f7b67": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_ActiveModel_Attribute": {
		"1d3d7b26ec4c": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Integer": {
		"ac096d0d17b7": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#visit_Array": {
		"9a10fe5ae138": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#quote": {
		"07733064bea7": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#quote_table_name": {
		"07598872f09d": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#quote_column_name": {
		"7faee3e418be": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#sanitize_as_sql_comment": {
		"1bf7e456239a": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#unboundable?": {
		"fd5dfdf2500d": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#maybe_visit": {
		"709e5f47bcb3": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#inject_join": {
		"d4be536d9d0a": 0, // 8.1.0-8.1.4.1
		"54de528fa3a2": 0, // 8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#aggregate": {
		"a41fa1ef9e63": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#grouping_parentheses": {
		"f839ba5dcd32": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#bind_block": {
		"84097d4bc304": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/to_sql.rb#BIND_BLOCK": {
		"191eb4cbb508": 0, // 8.1.0-8.1.4.1
		"21faa044dbca": 0, // 8.2.0.alpha
	},
	"arel/visitors/visitor.rb#initialize": {
		"c7c1f387091a": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/visitor.rb#accept": {
		"8143f661020b": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/visitor.rb#dispatch_cache": {
		"84b3a785f88a": 0, // 8.1.0-8.1.4.1
		"64909c5a1225": 0, // 8.2.0.alpha
	},
	"arel/visitors/visitor.rb#get_dispatch_cache": {
		"91f630aef0ad": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/visitor.rb#visit": {
		"e97f4505100e": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/postgresql.rb#visit_Arel_Nodes_InnerJoin": {
		"34c3b8f6e362": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/postgresql.rb#bind_block": {
		"84097d4bc304": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/visitors/postgresql.rb#BIND_BLOCK": {
		"fe5b833aca26": 0, // 8.1.0-8.1.4.1
		"6d526a219cf0": 0, // 8.2.0.alpha
	},
	"arel/visitors/sqlite.rb#visit_Arel_Nodes_SelectStatement": {
		"e1af6f78f94f": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/composite.rb#attr": {
		"56951a214bd8": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/composite.rb#initialize": {
		"893a591faeb4": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/composite.rb#retryable=": {
		"ea7f14256c97": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/composite.rb#<<": {
		"cd8c1a28713b": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/composite.rb#add_bind": {
		"1756f5515211": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/composite.rb#add_binds": {
		"b32b1127d69d": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/composite.rb#value": {
		"8d4d6693dc1c": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/sql_string.rb#attr": {
		"d5d5d9196350": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/sql_string.rb#initialize": {
		"c65b7ddbf6a3": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/sql_string.rb#add_bind": {
		"b3d8b135d318": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/sql_string.rb#add_binds": {
		"42600e666022": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/plain_string.rb#initialize": {
		"30c7e0c13383": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/plain_string.rb#<<": {
		"6e0f82a658d6": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/plain_string.rb#value": {
		"a871534eacb6": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/bind.rb#attr": {
		"754d2653cb22": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/bind.rb#initialize": {
		"131b3260b4be": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/bind.rb#<<": {
		"533efd3c0c21": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/bind.rb#add_bind": {
		"b1f98fdc4919": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/bind.rb#add_binds": {
		"48fb7a97bb51": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/collectors/bind.rb#value": {
		"f94a46fa4c16": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/select_core.rb#attr": {
		"c9caf9d05ce5": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/select_core.rb#initialize": {
		"998b037600dd": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/select_statement.rb#attr": {
		"a1af826b92eb": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/select_statement.rb#initialize": {
		"ac89bfdc753b": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/function.rb#attr": {
		"7970d1b6c5ce": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/function.rb#initialize": {
		"46ced3141d62": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/count.rb#attr": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/count.rb#initialize": {
		"3cf80524ed42": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/binary.rb#attr": {
		"7f52dfbdb379": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/binary.rb#initialize": {
		"aa9b34daefd1": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/unary.rb#attr": {
		"330cc1da34ba": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/unary.rb#initialize": {
		"de32c0fcd149": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/unary_operation.rb#attr": {
		"6c19522774a1": 0, // 8.1.0-8.1.4.1
		"3e52fc59bece": 0, // 8.2.0.alpha
	},
	"arel/nodes/unary_operation.rb#initialize": {
		"9226a9ea4b8a": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/nary.rb#attr": {
		"3e2d902e4e67": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/nary.rb#initialize": {
		"6aa70e8d258d": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/join_source.rb#attr": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/join_source.rb#initialize": {
		"8e0dc006c5d3": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/table_alias.rb#attr": {
		"95270a9e8032": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/table_alias.rb#initialize": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/table_alias.rb#able_to_type_cast?": {
		"47cf20e5fa0f": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/bind_param.rb#attr": {
		"5e83decf4727": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/bind_param.rb#initialize": {
		"3655edcf2c0c": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/bind_param.rb#unboundable?": {
		"7f3745a45b04": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/bind_param.rb#infinite?": {
		"f6d9fc0fdfda": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/bind_param.rb#nil?": {
		"36a2e32ec2d2": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/homogeneous_in.rb#attr": {
		"6467a901a6b3": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/homogeneous_in.rb#initialize": {
		"446bdc327c37": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/homogeneous_in.rb#equality?": {
		"54bb6b689144": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/homogeneous_in.rb#casted_values": {
		"5c7d703004c3": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/homogeneous_in.rb#proc_for_binds": {
		"26c3c8936d8e": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/homogeneous_in.rb#left": {
		"cd0deef65c4b": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/homogeneous_in.rb#right": {
		"cff4ee24fda7": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/bound_sql_literal.rb#attr": {
		"4a22d4c113ca": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/bound_sql_literal.rb#initialize": {
		"5c676f591f65": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/sql_literal.rb#attr": {
		"078aa2bbf138": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/nodes/sql_literal.rb#initialize": {
		"387a4c45e077": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/table.rb#attr": {
		"21cdd3bbbf38": 0, // 8.1.0-8.1.4.1
		"753fc7892c0f": 0, // 8.2.0.alpha
	},
	"arel/table.rb#initialize": {
		"9c6f89782247": 0, // 8.1.0-8.1.4.1
		"96d0cf4f2c16": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#create": {
		"0377dfa91831": 0, // 8.1.0-8.1.4.1
		"0aa4c218dfd7": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#optimize_helper?": {
		"240303b157b7": 0, // 8.1.0-8.1.4.1
		"2a63d6398408": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#initialize": {
		"4063ce5a8980": 0, // 8.1.0-8.1.4.1
		"deed1e531c42": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#call": {
		"6d66cc27a1ec": 0, // 8.1.0-8.1.4.1
		"98bf898c590e": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#optimized_helper": {
		"fee49091f5fe": 0, // 8.1.0-8.1.4.1
		"7b97a301fb91": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#optimize_routes_generation?": {
		"d8147f3ea21a": 0, // 8.1.0-8.1.4.1
		"a2b7b1e36daf": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#parameterize_args": {
		"8b4b2b29789b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#raise_generation_error": {
		"fad8c2719730": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#handle_positional_args": {
		"abefd4fa3f55": 0, // 8.1.0-8.1.4.1
		"bf345fb21716": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#define_url_helper": {
		"6c83849cedf5": 0, // 8.1.0-8.1.4.1
		"5ad71146b0ac": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#PATH": {
		"f81c61da7a5a": 0, // 8.1.0-8.1.4.1
		"ecc4f79d85f1": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#UNKNOWN": {
		"bb554148ebc3": 0, // 8.1.0-8.1.4.1
		"ed0192d42291": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#RESERVED_OPTIONS": {
		"d045afc39933": 0, // 8.1.0-8.1.4.1
		"02c79cf0aaf9": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#OPTIMIZABLE_DEFAULT_URL_OPTIONS": {
		"absent":       0, // 8.1.0-8.1.4.1
		"3ffefa67a254": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#optimizable_default_url_options?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"7fc918da5ac1": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#GENERAL_PATH_OPTIONS": {
		"absent":       0, // 8.1.0-8.1.4.1
		"407ee4336fd1": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#optimizable_options?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"946ec9451d83": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#sole_format?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"e3f81550db4e": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#general_path_option?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"a16df68f746c": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#merge_url_and_query_options!": {
		"absent":       0, // 8.1.0-8.1.4.1
		"658dbe643f98": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#default_url_options?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"28f8586a55e2": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#controller": {
		"50285e56ae58": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#current_controller": {
		"ad29c1cc4f15": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#use_recall_for": {
		"b96306a8fa93": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#normalize_options!": {
		"750ec72a0a98": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#normalize_controller_action_id!": {
		"10ef95f7487b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#normalize_controller!": {
		"f3028a2877df": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#generate": {
		"87b3cb243872": 0, // 8.1.0-8.1.4.1
		"90ae752d7b24": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#different_controller?": {
		"52415854c91d": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#named_route_exists?": {
		"752c718af156": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#segment_keys": {
		"499926dd4c19": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#find_script_name": {
		"499d7e2c9be9": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#path_for": {
		"c059814ab980": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#url_for": {
		"f0757cdaa6f2": 0, // 8.1.0-8.1.4.1
		"66ed42263fd9": 0, // 8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#generate_extras": {
		"7f8f78fbddd0": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/routing/route_set.rb#default_env": {
		"27226f6faf66": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#attr": {
		"86e19d55d7cc": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#initialize": {
		"5a4d5c34115e": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#path": {
		"71522cf52c7a": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#params": {
		"3d2a2cb7c55a": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#generate": {
		"0d77a626e3d9": 0, // 8.1.0-8.1.3.1
		"4c42da5da50b": 0, // 8.1.4-8.1.4.1
		"8fd4fa50dfdf": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#extract_parameterized_parts": {
		"2f7d7bf15e0e": 0, // 8.1.0-8.1.4.1
		"5a03f2802d73": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#named_routes": {
		"ce714a51d9b5": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#match_route": {
		"b517b6089176": 0, // 8.1.0-8.1.4.1
		"c0b6bb78c419": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/formatter.rb#missing_keys": {
		"8698d9baded2": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#ESCAPE_PATH": {
		"f1024f7e6dd5": 0, // 8.1.0-8.1.4.1
		"453dac0cbd21": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#ESCAPE_SEGMENT": {
		"b6f300e434a6": 0, // 8.1.0-8.1.4.1
		"45745e9fa49c": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#Parameter": {
		"dad7e7efa0c9": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#escape": {
		"5531ef660ef3": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#required_path": {
		"f88a6d673b4b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#required_segment": {
		"9b75a23c7cca": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#initialize": {
		"3d4c1d85d20c": 0, // 8.1.0-8.1.4.1
		"24cc11810a84": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#evaluate": {
		"98224f61fa13": 0, // 8.1.0-8.1.4.1
		"df7573284a9a": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#add_to": {
		"absent":       0, // 8.1.0-8.1.4.1
		"1ae390c303f6": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/visitors.rb#join_adjacent_literals": {
		"absent":       0, // 8.1.0-8.1.4.1
		"066bf1848308": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#ENCODE": {
		"60a4b268def8": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#ENCODED": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#DEC2HEX": {
		"75c56d1000a6": 0, // 8.1.0-8.1.4.1
		"a801a853b3ce": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#ALPHA": {
		"7e92b5dabae5": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#DIGIT": {
		"5037f2aac06f": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#UNRESERVED": {
		"ca17bba71d21": 0, // 8.1.0-8.1.4.1
		"ed6848f32e42": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#SUB_DELIMS": {
		"e339794a9694": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#ESCAPED": {
		"1fbeca5af506": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#FRAGMENT": {
		"552a2044af39": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#SEGMENT": {
		"86d79938188c": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#PATH": {
		"c8b94fb6004d": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#ENCODER": {
		"275b2ef13d9e": 0, // 8.1.0-8.1.4.1
		"7890736ff957": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#escape_path": {
		"5bead004d9c5": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#escape_segment": {
		"0dec1b2e5ee3": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#escape": {
		"ba1588715f99": 0, // 8.1.0-8.1.4.1
		"25fde42253ac": 0, // 8.2.0.alpha
	},
	"action_dispatch/journey/router/utils.rb#percent_encode": {
		"b7b60aac9438": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/route.rb#attr": {
		"707ba7610534": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/route.rb#initialize": {
		"f81b17515fef": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/route.rb#parts": {
		"006b831a510b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/route.rb#format": {
		"863e6352c006": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/route.rb#required_parts": {
		"57555dcf5e2e": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/journey/route.rb#segments": {
		"ccbea1729386": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#path_for": {
		"4f30ce9a537c": 0, // 8.1.0-8.1.3.1
		"624f68f26948": 0, // 8.1.4-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#add_params": {
		"3555fd50bc2d": 0, // 8.1.0-8.1.3.1
		"c42d1b9c8035": 0, // 8.1.4-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#add_anchor": {
		"32c9db6cc47b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/core_ext/object/to_query.rb#to_param": {
		"de755baddccd": 0, // 8.1.0-8.1.4.1
		"bca8e73790bc": 0, // 8.2.0.alpha
	},
	"active_support/core_ext/object/to_query.rb#to_query": {
		"b4a529fd812f": 0, // 8.1.0-8.1.4.1
		"c8781f46485e": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#attr": {
		"b75b464a9c27": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/merger.rb#initialize": {
		"4d01b5bdd9c1": 0, // 8.1.0-8.1.4.1
		"d3ad683664f4": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge": {
		"37ecfd5a5191": 0, // 8.1.0-8.1.4.1
		"03da086ff22f": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge_select_values": {
		"b87fffc83285": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge_preloads": {
		"c2af5ef43a52": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge_joins": {
		"b05dbab24804": 0, // 8.1.0-8.1.4.1
		"78308eff680f": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge_outer_joins": {
		"e5f9e0086c89": 0, // 8.1.0-8.1.4.1
		"01428fd13b79": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge_multi_values": {
		"2bd7960fa59f": 0, // 8.1.0-8.1.3.1
		"cf0725ce71c7": 0, // 8.1.4-8.1.4.1
		"acd10be410b6": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge_single_values": {
		"2f4b6955d087": 0, // 8.1.0-8.1.4.1
		"7efacce7dbb9": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#merge_clauses": {
		"891ad4ab425f": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/merger.rb#replace_from_clause?": {
		"9139b3f465a8": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/merger.rb#NORMAL_VALUES": {
		"f2d40b811d7a": 0, // 8.1.0-8.1.4.1
		"036113256753": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#NORMAL_VALUE_BANG_METHODS": {
		"absent":       0, // 8.1.0-8.1.4.1
		"91e9346acf94": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#other_contributes_nothing?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"da13ad1b011d": 0, // 8.2.0.alpha
	},
	"active_record/relation/merger.rb#where_and_having_clauses_empty?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"ddc814e3314b": 0, // 8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#attr": {
		"b438997e1f1b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#initialize": {
		"30563d5cd45a": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#+": {
		"42e510326c5c": 0, // 8.1.0-8.1.4.1
		"c29527b09c04": 0, // 8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#|": {
		"c33db41a8106": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#merge": {
		"198edc54f6dc": 0, // 8.1.0-8.1.4.1
		"0f26679d37c3": 0, // 8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#empty": {
		"485d5fb12c2b": 0, // 8.1.0-8.1.4.1
		"aba5cc2fa345": 0, // 8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#extract_attributes": {
		"2f84f23f8842": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#each_attributes": {
		"2d1c55b38144": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#extract_attribute": {
		"f52a508ce015": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#except_predicates": {
		"61426873b3f8": 0, // 8.1.0-8.1.1
		"fefa741ea52f": 0, // 8.1.2-8.1.4.1
		"65972a1003b6": 0, // 8.2.0.alpha
	},
	"active_record/relation/where_clause.rb#equality_node?": {
		"30d90323c8b5": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#build_where_clause": {
		"f7256951a408": 0, // 8.1.0-8.1.4.1
		"f2dec379936d": 0, // 8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#assert_modifiable!": {
		"82d82e89a7d2": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#null_relation?": {
		"1712a74023a0": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#where!": {
		"eae4c845b20c": 0, // 8.1.0-8.1.4.1
		"68d2e9501bc4": 0, // 8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#_where!": {
		"absent":       0, // 8.1.0-8.1.4.1
		"c4a3093eaa62": 0, // 8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#extending!": {
		"55585759aadd": 0, // 8.1.0-8.1.4.1
		"53b565871b84": 0, // 8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#_extending!": {
		"absent":       0, // 8.1.0-8.1.4.1
		"3f03c38ad374": 0, // 8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#limit!": {
		"dbcdb3dbe0f7": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation.rb#attr": {
		"0a2e67566856": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation.rb#initialize": {
		"2942a16f435b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation.rb#values": {
		"2743175ff089": 0, // 8.1.0-8.1.4.1
		"9fbda45fb5d9": 0, // 8.2.0.alpha
	},
	"active_record/relation.rb#values_for_merge": {
		"absent":       0, // 8.1.0-8.1.4.1
		"aa5684f48552": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#initialize": {
		"5e2cb51595cc": 0, // 8.1.0-8.1.4.1
		"e87df5328522": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#build_from_hash": {
		"534a2cc413b6": 0, // 8.1.0-8.1.4.1
		"4d832be0ca08": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#references": {
		"8a25a9a762b3": 0, // 8.1.0-8.1.4.1
		"7142908a9770": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#register_handler": {
		"02d846320f75": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#[]": {
		"9bb84cdd5827": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#build": {
		"3aa5b557a496": 0,                 // 8.1.0-8.1.4.1
		"15b2391a7b52": AssociationRoutes, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#build_bind_attribute": {
		"a032df5a7c20": 0, // 8.1.0-8.1.4.1
		"a200e78bb61b": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#with": {
		"8f901dc3c6f0": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#expand_from_hash": {
		"8e38e12d8cce": 0, // 8.1.0-8.1.3.1
		"d1e0b9664d49": 0, // 8.1.4-8.1.4.1
		"203eedbac5e7": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#convert_dot_notation_to_hash": {
		"ebb332d9e767": 0, // 8.1.0-8.1.4.1
		"9d36d967c1d2": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#handler_for": {
		"6d3ef576c236": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#NO_MATCH": {
		"absent":       0, // 8.1.0-8.1.4.1
		"ecd1a78368b4": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#register_handlers": {
		"absent":       0, // 8.1.0-8.1.4.1
		"d4bc49ca857e": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#predicate_attribute": {
		"absent":       0, // 8.1.0-8.1.4.1
		"f597ff37830f": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder.rb#predicate_value": {
		"absent":       0, // 8.1.0-8.1.4.1
		"d32d87a80ea6": 0, // 8.2.0.alpha
	},
	"active_record/relation/predicate_builder/basic_object_handler.rb#initialize": {
		"51ebe843d186": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/predicate_builder/basic_object_handler.rb#call": {
		"6b9ff69ff846": 0, // 8.1.0-8.1.4.1
		"00fb4837ef35": 0, // 8.2.0.alpha
	},
	"active_record/table_metadata.rb#attr": {
		"8ff0afa17ce9": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/table_metadata.rb#initialize": {
		"38e5e69cc37b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/table_metadata.rb#type": {
		"66a539afeb38": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_record/table_metadata.rb#has_column?": {
		"338ff1641000": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/table_metadata.rb#associated_with": {
		"6c1a685f3054": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/table_metadata.rb#associated_with?": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/table_metadata.rb#reflect_on_aggregation": {
		"2e5de22f0d3e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_attribute.rb#initialize": {
		"89aed94733b6": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_attribute.rb#==": {
		"949248c6c57a": 0, // 8.1.0-8.2.0.alpha
	},
	"arel/table.rb#[]": {
		"3ae42368929c": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#attr": {
		"230c059e206a": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#initialize": {
		"bf9f4f1759b0": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#scope": {
		"a985bdf98860": 0, // 8.1.0-8.1.4.1
		"89a5d03f5806": 0, // 8.2.0.alpha
	},
	"active_record/associations/association.rb#find_target": {
		"19473ce082c2": 0,                 // 8.1.0-8.1.4.1
		"3a727f186cbf": AssociationRoutes, // 8.2.0.alpha
	},
	"active_record/associations/association.rb#skip_statement_cache?": {
		"c1f1efb4a8f2": 0,                 // 8.1.0-8.1.4.1
		"a5bc12b3e424": AssociationRoutes, // 8.2.0.alpha
	},
	"active_record/associations/association.rb#violates_strict_loading?": {
		"cd26f026f841": 0, // 8.1.0-8.1.3.1
		"23860e7f94f5": 0, // 8.1.4-8.2.0.alpha
	},
	"active_record/associations/association.rb#target_scope": {
		"5e5af09e586b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#association_scope": {
		"9ce993e96f58": 0, // 8.1.0-8.1.4.1
		"6f0555f006e8": 0, // 8.2.0.alpha
	},
	"active_record/associations/singular_association.rb#find_target": {
		"62be61012e16": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/singular_association.rb#scope_for_create": {
		"6b593a64ce42": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/collection_association.rb#scope": {
		"cedb2980791c": 0, // 8.1.0-8.1.4.1
		"db7e0a4f758a": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#INSTANCE": {
		"c325965b4c95": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#attr": {
		"4fdfb30a8fcc": 0, // 8.1.0-8.1.4.1
		"b2242212b667": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#create": {
		"d48fb2f7e23f": 0, // 8.1.0-8.1.4.1
		"c60624af8020": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#initialize": {
		"458bee5410c8": 0, // 8.1.0-8.1.4.1
		"1bfb18b91d24": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#scope": {
		"24701e55999f": 0,                 // 8.1.0-8.1.4.1
		"9a3553a9d891": AssociationRoutes, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#last_chain_scope": {
		"bf51596199f3": 0, // 8.1.0-8.1.4.1
		"b5bc625075aa": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#transform_value": {
		"886ac6c363e3": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#get_chain": {
		"3fd5ee68a776": 0, // 8.1.0-8.1.4.1
		"0dfb6802d2dd": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#add_constraints": {
		"f5f29f8393f8": 0, // 8.1.0-8.1.3.1
		"5fa106e2ed0e": 0, // 8.1.4-8.1.4.1
		"e815b09bd455": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#eval_scope": {
		"11c05e445d01": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#apply_scope": {
		"17ea1b86e04d": 0, // 8.1.0-8.1.4.1
		"71b5b821be17": 0, // 8.2.0.alpha
	},
	"active_record/associations/association_scope.rb#query_constraint": {
		"absent":       0, // 8.1.0-8.1.4.1
		"e9c85548790d": 0, // 8.2.0.alpha
	},
	"active_record/association_route.rb#attr": {
		"absent":       0, // 8.1.0-8.1.4.1
		"d4d3fbdbdfc8": 0, // 8.2.0.alpha
	},
	"active_record/association_route.rb#initialize": {
		"absent":       0, // 8.1.0-8.1.4.1
		"734fd659c8ce": 0, // 8.2.0.alpha
	},
	"active_record/association_route.rb#initialize_keys": {
		"absent":       0, // 8.1.0-8.1.4.1
		"83b03599a703": 0, // 8.2.0.alpha
	},
	"active_record/association_route.rb#each_reference": {
		"absent":       0, // 8.1.0-8.1.4.1
		"49031ae2bb96": 0, // 8.2.0.alpha
	},
	"active_record/association_route.rb#each_constraint": {
		"absent":       0, // 8.1.0-8.1.4.1
		"6f6291f23011": 0, // 8.2.0.alpha
	},
	"active_record/association_route.rb#destination_fixed_values": {
		"absent":       0, // 8.1.0-8.1.4.1
		"69669312624f": 0, // 8.2.0.alpha
	},
	"active_record/association_route.rb#pairs_for": {
		"absent":       0, // 8.1.0-8.1.4.1
		"f4864e51a7d9": 0, // 8.2.0.alpha
	},
	"active_record/type/query_predicates.rb#query_predicates?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"9992219b3d3f": 0, // 8.2.0.alpha
	},
	"active_record/type/query_predicates.rb#type?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"3817b56bdbf6": 0, // 8.2.0.alpha
	},
	"active_record/scoping/default.rb#has_default_scope?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"0416129197c7": 0, // 8.2.0.alpha
	},
	"active_record/reflection.rb#has_scope?": {
		"13465bd7a890": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#strict_loading?": {
		"65e0576689f0": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#chain": {
		"793748960be9": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#collect_join_chain": {
		"af78239f9b11": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#constraints": {
		"5ce31a59ad9e": 0, // 8.1.0-8.1.4.1
		"1fb708264266": 0, // 8.2.0.alpha
	},
	"active_record/reflection.rb#scopes": {
		"137742c422f5": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#extensions": {
		"832db17242e2": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_record/reflection.rb#aliased_table": {
		"023fd359f627": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#join_primary_key": {
		"6ab30bbc7854": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_record/reflection.rb#join_foreign_key": {
		"5f05794deffc": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_record/reflection.rb#all_includes": {
		"eed43a39c326": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#build_scope": {
		"5d46cc69924f": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#association_route_chain": {
		"absent":       0, // 8.1.0-8.1.4.1
		"ad329c0abf26": 0, // 8.2.0.alpha
	},
	"active_record/reflection.rb#keep_owner_conditions": {
		"absent":       0, // 8.1.0-8.1.4.1
		"32c9cee807ac": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/postgresql/database_statements.rb#cast_result": {
		"bebc81bf3ff9": 0,           // 8.1.0-8.1.4.1
		"539f9a202a1a": TypesAtOnce, // 8.2.0.alpha
	},
	"active_record/connection_adapters/postgresql_adapter.rb#get_oid_type": {
		"33a67a0ad692": 0, // 8.1.0-8.1.4.1
		"4db1f70334e3": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/postgresql_adapter.rb#reload_type_map": {
		"1a3fc761a46a": 0, // 8.1.0-8.1.4.1
		"8c696a034e06": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#attr": {
		"293be80060c8": 0, // 8.1.0-8.1.4.1
		"b3cfdd3e0ea9": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#initialize": {
		"038630c00072": 0, // 8.1.0-8.1.4.1
		"082a6fa66d5c": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#column_types": {
		"933c6d4dbbdb": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/result.rb#column_indexes": {
		"477189a68654": 0, // 8.1.0-8.1.4.1
		"983dea5f5ef7": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#initialize_copy": {
		"940fdddaaaf6": 0, // 8.1.0-8.1.4.1
		"eda44347a82d": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#freeze": {
		"ccc96f7c51cd": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/result.rb#indexed_rows": {
		"ad403effd379": 0, // 8.1.0-8.1.4.1
		"a8331382b5b4": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#hash_rows": {
		"a4554be397e1": 0, // 8.1.0-8.2.0.alpha
	},
	"active_model/indexed_row.rb#build_indexes": {
		"absent":       0, // 8.1.0-8.1.4.1
		"bd5e64721a25": 0, // 8.2.0.alpha
	},
	"active_record/type/hash_lookup_type_map.rb#initialize": {
		"c2df8cb7558e": 0, // 8.1.0-8.1.4.1
		"39493302b934": 0, // 8.2.0.alpha
	},
	"active_record/type/hash_lookup_type_map.rb#fetch": {
		"a0d8499aa6a8": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/type/hash_lookup_type_map.rb#fetch_result_type": {
		"absent":       0, // 8.1.0-8.1.4.1
		"d055941da643": 0, // 8.2.0.alpha
	},
	"active_record/type/hash_lookup_type_map.rb#register_type": {
		"8ec7192412d6": 0, // 8.1.0-8.1.4.1
		"d7d93ba562f7": 0, // 8.2.0.alpha
	},
	"active_record/type/hash_lookup_type_map.rb#clear": {
		"91ff17bc00ab": 0, // 8.1.0-8.1.4.1
		"80305f37c9e8": 0, // 8.2.0.alpha
	},
	"active_record/type/hash_lookup_type_map.rb#perform_fetch": {
		"64c283691897": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/type/hash_lookup_type_map.rb#key?": {
		"511337a2349c": 0, // 8.1.0-8.2.0.alpha
	},
	"i18n.rb#RESERVED_KEYS": {
		"260f76c1433b": 0, // 1.14.0-1.14.5
		"8637229f25a2": 0, // 1.14.6-1.15.2
	},
	"i18n.rb#EMPTY_HASH": {
		"fc034c4f40a5": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#reserve_key": {
		"4979588d8458": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#reserved_keys_pattern": {
		"9c6c42bb2a29": 0, // 1.14.0-1.14.4
		"5a24851f686d": 0, // 1.14.5-1.15.2
	},
	"i18n.rb#config": {
		"a082a2104f1d": I18nThreadLocal,    // 1.14.0-1.14.7
		"5051b7fe67ea": I18nThreadVariable, // 1.14.8-1.14.8
		"8ade0805347b": 0,                  // 1.15.0-1.15.1
		"4d0b50deb30d": 0,                  // 1.15.2-1.15.2
	},
	"i18n.rb#translate": {
		"59fffc1e9541": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#attr": {
		"cd007de59e81": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#translate_key": {
		"219213e8f8aa": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#normalize_keys": {
		"dabaf7f0306d": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#normalize_key": {
		"b2768698e26d": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#locale_available?": {
		"590076c2c1ca": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#enforce_available_locales!": {
		"ff866200eb67": 0, // 1.14.0-1.15.2
	},
	"i18n.rb#handle_exception": {
		"2b378c347ea3": 0, // 1.14.0-1.15.2
	},
	"i18n/config.rb#locale": {
		"935585fb1f58": 0, // 1.14.0-1.15.2
	},
	"i18n/config.rb#backend": {
		"4f2332579004": 0, // 1.14.0-1.15.2
	},
	"i18n/config.rb#default_locale": {
		"46eaacfec4ae": 0, // 1.14.0-1.15.2
	},
	"i18n/config.rb#default_separator": {
		"0335275ac780": 0, // 1.14.0-1.15.2
	},
	"i18n/config.rb#available_locales_set": {
		"6be8766279c7": 0, // 1.14.0-1.15.2
	},
	"i18n/config.rb#enforce_available_locales": {
		"62659aadcb06": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/base.rb#translate": {
		"324bcffb528a": 0, // 1.14.0-1.14.1
		"1b6bb7a95f3a": 0, // 1.14.3-1.14.5
		"ac3315b7db75": 0, // 1.14.6-1.15.2
	},
	"i18n/backend/base.rb#default": {
		"9cb6bb6c5024": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/base.rb#resolve": {
		"17bcd006e88d": 0, // 1.14.0-1.14.5
		"1f277b9a2291": 0, // 1.14.6-1.15.2
	},
	"i18n/backend/base.rb#attr": {
		"b9547333a653": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/base.rb#subtrees?": {
		"d43253e65483": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/base.rb#interpolate": {
		"6b7a8e4cb5b2": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/simple.rb#initialized?": {
		"9191d7d06b5f": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/simple.rb#translations": {
		"d4cfc4a0305f": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/simple.rb#lookup": {
		"9317a2ba4623": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/fallbacks.rb#fallbacks": {
		"2c04e07d08b2": I18nFallbacksLocal, // 1.14.0-1.14.8
		"8989105cef89": 0,                  // 1.15.0-1.15.1
		"e9fa9dd4698f": 0,                  // 1.15.2-1.15.2
	},
	"i18n/backend/fallbacks.rb#fallbacks=": {
		"05c37776a597": 0, // 1.14.0-1.14.8
		"a3aae0acfd4d": 0, // 1.15.0-1.15.1
		"f978b02ba4f2": 0, // 1.15.2-1.15.2
	},
	"i18n/backend/fallbacks.rb#translate": {
		"b8b56f0c983a": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/fallbacks.rb#resolve_entry": {
		"391a550b795a": 0, // 1.14.0-1.14.5
		"d865f0fa3521": 0, // 1.14.6-1.15.2
	},
	"i18n/backend/fallbacks.rb#extract_non_symbol_default!": {
		"5f1e4a40fa43": 0, // 1.14.0-1.15.2
	},
	"i18n/backend/fallbacks.rb#on_fallback": {
		"6a107d01a3d9": 0, // 1.14.0-1.15.2
	},
	"i18n/locale/fallbacks.rb#[]": {
		"e6955532744d": 0, // 1.14.0-1.15.2
	},
	"action_view/helpers/translation_helper.rb#translate": {
		"41817ee2dbaa": 0, // 8.1.0-8.1.4.1
		"b660e7319bea": 0, // 8.2.0.alpha
	},
	"action_view/helpers/translation_helper.rb#attr": {
		"3b227c617765": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/translation_helper.rb#MISSING_TRANSLATION": {
		"391903071768": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/translation_helper.rb#NO_DEFAULT": {
		"15c8d2bef3cd": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/translation_helper.rb#scope_key_by_partial": {
		"6df6ff4d3d4c": 0, // 8.1.0-8.1.4.1
		"e01eae0f41dd": 0, // 8.2.0.alpha
	},
	"action_view/helpers/translation_helper.rb#scope_prefix": {
		"absent":       0, // 8.1.0-8.1.4.1
		"b5d36ac2dbe6": 0, // 8.2.0.alpha
	},
	"action_view/helpers/translation_helper.rb#missing_translation": {
		"7a7b16b9afa0": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/rendering.rb#initialize": {
		"682adaa69d59": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/rendering.rb#locale": {
		"2db30ef4bc0f": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/rendering.rb#locale=": {
		"654f2e66939b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/rendering.rb#attr": {
		"45f10fec14c7": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/html_safe_translation.rb#translate": {
		"d4cf9269d6a4": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/html_safe_translation.rb#html_safe_translation_key?": {
		"1d1645dde4fb": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/html_safe_translation.rb#html_escape_translation_options": {
		"702fcc91d17e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/html_safe_translation.rb#i18n_option?": {
		"ff35331d8a9e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/html_safe_translation.rb#html_safe_translation": {
		"8aa7b79142e6": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/calculations.rb#pluck": {
		"e95f232cbdc1": 0, // 8.1.0-8.1.4.1
		"8faf4e1698a4": 0, // 8.2.0.alpha
	},
	"active_record/relation/calculations.rb#pick": {
		"c673738e0a5e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/calculations.rb#type_cast_pluck_values": {
		"b0598f0a559d": 0, // 8.1.0-8.1.4.1
		"d385c2f4b2ef": 0, // 8.2.0.alpha
	},
	"active_record/relation/calculations.rb#has_include?": {
		"412ac14a0cce": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/calculations.rb#all_attributes?": {
		"afe664c2734b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/calculations.rb#possible_aggregation?": {
		"536803e326c6": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#arel": {
		"c1540d13bc00": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#build_arel": {
		"c73c266734e4": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#arel_columns": {
		"ff22c9c19100": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#arel_column": {
		"ece484edce37": 0, // 8.1.0-8.1.4.1
		"1e28e6bd3723": 0, // 8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#build_select": {
		"a1d5c48dbec7": 0, // 8.1.0-8.1.3.1
		"47c58f9453ca": 0, // 8.1.4-8.1.4.1
		"210d9842b448": 0, // 8.2.0.alpha
	},
	"active_record/relation/query_methods.rb#build_cast_value": {
		"b8fa20bb1c91": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation/spawn_methods.rb#spawn": {
		"6fef184f5de5": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation.rb#already_in_scope?": {
		"cd28ac235dc9": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation.rb#skip_query_cache_if_necessary": {
		"75b469ed6e54": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/relation.rb#eager_loading?": {
		"3ef9528036a8": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_handling.rb#with_connection": {
		"54ad215a5c84": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#attr": {
		"babd0934419a": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#Key": {
		"absent":       0, // 8.1.0-8.1.4.1
		"df0aab103630": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#[]": {
		"dfb10bb86715": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#compute_if_absent": {
		"5355b16d2d13": 0, // 8.1.0-8.1.4.1
		"d847a1111c35": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#check_version": {
		"f7938d447569": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#query_cache": {
		"426e23b14691": 0, // 8.1.0-8.1.4.1
		"903840f663ef": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#query_cache_enabled": {
		"0fce5aaca855": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#select_all": {
		"e7553ecfffe2": 0, // 8.1.0-8.1.4.1
		"156cbecb10f5": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#lookup_sql_cache": {
		"7f7d33ffc155": 0, // 8.1.0-8.1.4.1
		"5d9d43619ae5": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#cache_sql": {
		"386617af252b": 0, // 8.1.0-8.1.4.1
		"2d841dadbdee": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#cache_notification_info_result": {
		"1a63db7c9f9b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/query_cache.rb#cache_notification_info": {
		"f1065aca93bb": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/database_statements.rb#to_sql_and_binds": {
		"026b5d8e7a43": 0, // 8.1.0-8.1.4.1
		"c5f47058eb6c": 0, // 8.2.0.alpha
	},
	"active_record/connection_adapters/abstract/database_statements.rb#arel_from_relation": {
		"d9c8b49e82e4": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/connection_adapters/query_intent.rb#shuffle_rows?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"b2cd438294c7": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#cast_values": {
		"01b372380f32": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/result.rb#shuffle_rows": {
		"absent":       0, // 8.1.0-8.1.4.1
		"c240ac557232": 0, // 8.2.0.alpha
	},
	"active_model/type/value.rb#deserialize": {
		"8d5b41d8d867": 0, // 8.1.0-8.2.0.alpha
	},
	"active_model/type/value.rb#cast": {
		"48e75d2141e4": 0, // 8.1.0-8.2.0.alpha
	},
	"active_model/type/value.rb#cast_value": {
		"b50eababa25d": 0, // 8.1.0-8.2.0.alpha
	},
	"active_model/attribute_registration.rb#attribute_types": {
		"d797ad74afa7": 0, // 8.1.0-8.1.4.1
		"f879825688fb": 0, // 8.2.0.alpha
	},
	"action_dispatch/http/url.rb#url_for": {
		"3c7b1a02733b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#full_url_for": {
		"8eafb1d7ae2a": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#build_host_url": {
		"9ee85f23c4cf": 0, // 8.1.0-8.1.4.1
		"fb6d695b3181": 0, // 8.2.0.alpha
	},
	"action_dispatch/http/url.rb#normalize_protocol": {
		"4eb1ba25fce9": 0, // 8.1.0-8.1.4.1
		"b710bbc7eb07": 0, // 8.2.0.alpha
	},
	"action_dispatch/http/url.rb#normalize_host": {
		"129f1e8ca46c": 0, // 8.1.0-8.1.4.1
		"5bcc60da37bd": 0, // 8.2.0.alpha
	},
	"action_dispatch/http/url.rb#normalize_port": {
		"cf8122ff707a": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#named_host?": {
		"357c37d49870": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#extract_domain_from": {
		"ad24f43e5c78": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#extract_subdomains_from": {
		"f39b83c9e0f4": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#domain_from": {
		"e9e09bbee020": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#subdomains_from": {
		"3a251e6928cd": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#HOST_REGEXP": {
		"89ab1733cafa": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#IP_HOST_REGEXP": {
		"74dc105a0a42": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/http/url.rb#PROTOCOL_REGEXP": {
		"098b37f280e7": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#cookie_jar": {
		"1c8f947dda27": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#key_generator": {
		"061b8f3cfcb0": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#signed_cookie_salt": {
		"77f33a7262f6": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#authenticated_encrypted_cookie_salt": {
		"7b8a1573476f": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#use_authenticated_cookie_encryption": {
		"a2b0553365ec": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#encrypted_cookie_cipher": {
		"2522e96bcefb": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#signed_cookie_digest": {
		"622f4cf1be00": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#cookies_serializer": {
		"2ff6b15553f9": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#use_cookies_with_metadata": {
		"5ff5332db07b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#GENERATOR_KEY": {
		"3ef703f5435d": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#SIGNED_COOKIE_SALT": {
		"805ebc360a3b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#AUTHENTICATED_ENCRYPTED_COOKIE_SALT": {
		"5d901fb47c4b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#USE_AUTHENTICATED_COOKIE_ENCRYPTION": {
		"050aa186ebbd": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#ENCRYPTED_COOKIE_CIPHER": {
		"f2daf06ebb1c": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#SIGNED_COOKIE_DIGEST": {
		"986fcfbb3ef7": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#COOKIES_SERIALIZER": {
		"774f2d87290b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#USE_COOKIES_WITH_METADATA": {
		"33c703d0cc1b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#MAX_COOKIE_SIZE": {
		"5f50aa7744d1": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#SERIALIZER": {
		"88940392680d": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#initialize": {
		"dd7e3a51a2b5": 0, // 8.1.0-8.1.4
		"9b45bbe3e6ce": 0, // 8.1.4.1-8.1.4.1
		"3d622a790f87": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#[]": {
		"e8d9ebe30912": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#[]=": {
		"c7ea03027603": 0, // 8.1.0-8.1.4
		"24db3f358fbe": 0, // 8.1.4.1-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#parse": {
		"52b3657c7bac": 0, // 8.1.0-8.1.4
		"802101997b4e": 0, // 8.1.4.1-8.1.4.1
		"c6530f2141a3": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#commit": {
		"b0c9c93e8e06": 0, // 8.1.0-8.1.4.1
		"f6dd38316c78": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#verifier": {
		"absent":       0, // 8.1.0-8.1.4.1
		"0864ece51a0b": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#encryptor": {
		"absent":       0, // 8.1.0-8.1.4.1
		"f8f23125c806": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#serializer": {
		"7c91bd29fad7": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#reserialize?": {
		"e151696a9dba": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#check_for_overflow!": {
		"276a84f67601": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#cookie_metadata": {
		"15c0360052f3": 0, // 8.1.0-8.2.0.alpha
	},
	"action_dispatch/middleware/cookies.rb#expiry_options": {
		"04af5910a5e7": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#AUTH_TAG_LENGTH": {
		"b196e5cb18ff": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#SEPARATOR": {
		"0747882d3791": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#initialize": {
		"d27c20e7d2af": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#encrypt_and_sign": {
		"91ff34cbe044": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#decrypt_and_verify": {
		"5db5545cbe9c": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#create_message": {
		"7396f3c1c607": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#read_message": {
		"d0a4cfb1b52a": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#encrypt": {
		"455dd4275080": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#decrypt": {
		"65aa73fef41e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#length_after_encode": {
		"5f29e0fbb89e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#length_of_encoded_iv": {
		"979ad5a96a7c": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#length_of_encoded_auth_tag": {
		"1cc2d2c272b9": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#join_parts": {
		"4a76f998d133": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#extract_part": {
		"9fdeb697c53e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_encryptor.rb#extract_parts": {
		"3a147419b4c1": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#SEPARATOR": {
		"0747882d3791": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#initialize": {
		"ca5b0bded49e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#verified": {
		"160cec56c26d": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#generate": {
		"6b0992558c6a": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#create_message": {
		"6c5c9e86bbcd": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#read_message": {
		"33221dc4728f": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#decode": {
		"c45e1d96262f": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#sign_encoded": {
		"52e096fb64a1": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#extract_encoded": {
		"5c6aa992358b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#generate_digest": {
		"21ba064b2bf2": 0, // 8.1.0-8.1.4.1
		"1618649c2f8f": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"active_support/message_verifier.rb#digest_length_in_hex": {
		"d8175a530980": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#separator_at?": {
		"8198809545e6": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#separator_index_for": {
		"b2bb41296d93": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/message_verifier.rb#digest_matches_data?": {
		"f68ed61d78cd": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/codec.rb#initialize": {
		"b3c1c2aa0f66": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/codec.rb#encode": {
		"8f0e9cc8ec74": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/codec.rb#decode": {
		"78210e5a1748": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/codec.rb#serialize": {
		"64c6cae386d7": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/codec.rb#deserialize": {
		"1329e17176c1": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/codec.rb#use_message_serializer_for_metadata?": {
		"9d8cd0112f6e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#serialize_with_metadata": {
		"f7661a7f173e": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#deserialize_with_metadata": {
		"cba546a1097f": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#use_message_serializer_for_metadata?": {
		"ed8db5fff664": 0, // 8.1.0-8.1.4.1
		"654feff07b32": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#wrap_in_metadata_legacy_envelope": {
		"72d5ba0cacc8": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#extract_from_metadata_envelope": {
		"c0cb41e9a4e4": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#dual_serialized_metadata_envelope_json?": {
		"9a90afcef55a": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#pick_expiry": {
		"2276a7c04189": 0, // 8.1.0-8.1.4.1
		"8ff54c929dbf": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#parse_expiry": {
		"9317b1082497": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#serialize_to_json": {
		"3262b856e04d": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#deserialize_from_json": {
		"b79a4dc1b894": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#serialize_to_json_safe_string": {
		"6c20bfc157c0": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/metadata.rb#deserialize_from_json_safe_string": {
		"dece5cb3e183": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/rotator.rb#initialize": {
		"b6ed1d72506f": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/rotator.rb#read_message": {
		"5f5a6307ee18": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/serializer_with_fallback.rb#load": {
		"beecc5c025ce": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/serializer_with_fallback.rb#detect_format": {
		"06e60bcdb518": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/serializer_with_fallback.rb#fallback?": {
		"a8ee0bd7b2b2": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/serializer_with_fallback.rb#dump": {
		"ed68b0975ec1": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/serializer_with_fallback.rb#_load": {
		"889e5e8c060b": 0, // 8.1.0-8.1.3.1
		"a66224d15014": 0, // 8.1.4-8.2.0.alpha
	},
	"active_support/messages/serializer_with_fallback.rb#JSON_START_WITH": {
		"1eb0a0338a03": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/messages/serializer_with_fallback.rb#dumped?": {
		"3ba078e18988": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/json/decoding.rb#decode": {
		"adff5c6aa413": 0, // 8.1.0-8.1.3.1
		"bb40ecc49d77": 0, // 8.1.4-8.1.4.1
		"cf4f4027a105": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"active_support/json/encoding.rb#encode": {
		"7928b3df0a50": 0, // 8.1.0-8.1.4.1
		"6a983e220a2b": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"active_support/json/encoding.rb#ESCAPED_CHARS": {
		"b08431e8b679": 0, // 8.1.0-8.1.4.1
		"4d6667f9f290": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"active_support/json/encoding.rb#initialize": {
		"a84ed559591a": 0, // 8.1.0-8.1.4.1
		"ff96abc16bda": 0, // 8.2.0.alpha-8.2.0.alpha
	},
	"active_support/json/encoding.rb#jsonify": {
		"866c4443b1e0": 0, // 8.1.0-8.2.0.alpha
	},
	"rack/utils.rb#parse_cookies_header": {
		"bf60fe248804": 0, // 3.0.0-3.2.9
	},
	"rack/utils.rb#unescape": {
		"bb948c738d6f": 0, // 3.0.0-3.2.9
	},
	"active_record/associations.rb#association": {
		"f085e4b9f798": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations.rb#association_cache": {
		"absent":       0, // 8.1.0-8.1.4.1
		"8c9daa3737d9": 0, // 8.2.0.alpha
	},
	"active_record/associations.rb#association_instance_get": {
		"cc331a672fb3": 0, // 8.1.0-8.1.4.1
		"df1b7531e61b": 0, // 8.2.0.alpha
	},
	"active_record/associations.rb#deprecated_associations_api_guard": {
		"56d5995e1715": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#target": {
		"86700b913efd": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#loaded?": {
		"fcd4ce910113": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#stale_target?": {
		"d9d31142785c": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#stale_state": {
		"550d924958e4": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/association.rb#ensure_klass_exists!": {
		"993cdbaa59bf": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/associations/singular_association.rb#reader": {
		"9bafbc8666c6": 0, // 8.1.0-8.1.4.1
		"df124773962d": 0, // 8.2.0.alpha
	},
	"active_record/associations/singular_association.rb#reset": {
		"d6896cc58fb5": 0, // 8.1.0-8.1.4.1
		"c740e22d3a71": 0, // 8.2.0.alpha
	},
	"active_record/associations/belongs_to_association.rb#attr": {
		"absent":       0, // 8.1.0-8.1.4.1
		"ab71ba438dec": 0, // 8.2.0.alpha
	},
	"active_record/associations/belongs_to_association.rb#initialize": {
		"absent":       0, // 8.1.0-8.1.4.1
		"49165999be94": 0, // 8.2.0.alpha
	},
	"active_record/associations/belongs_to_association.rb#stale_state": {
		"cca775547df6": 0, // 8.1.0-8.1.4.1
		"79006c39e6c5": 0, // 8.2.0.alpha
	},
	"active_record/associations/deprecation.rb#guard": {
		"f89dad34257b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#foreign_key": {
		"89ff5bbd3a7b": 0, // 8.1.0-8.1.4.1
		"3438cfda883b": 0, // 8.2.0.alpha
	},
	"active_record/reflection.rb#deprecated?": {
		"df1d3db4a230": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#through_reflection?": {
		"2ba8398309e7": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/reflection.rb#klass": {
		"6dda5553c5a2": 0, // 8.1.0-8.1.4.1
		"2e7e636aaed3": 0, // 8.2.0.alpha
	},
	"active_record/key.rb#Single": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/key.rb#map_value": {
		"absent":       0, // 8.1.0-8.1.4.1
		"509b6d49289b": 0, // 8.2.0.alpha
	},
	"active_record/key.rb#composite?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"c7d4d652983a": 0, // 8.2.0.alpha
	},
	"active_record/attribute_methods.rb#attributes": {
		"96732dd3fe33": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/attribute_methods/read.rb#_read_attribute": {
		"1339cccef583": 0, // 8.1.0-8.1.4.1
		"740a052e6972": 0, // 8.2.0.alpha
	},
	"active_record/attribute_methods/read.rb#_read_attribute!": {
		"absent":       0, // 8.1.0-8.1.4.1
		"e443c0d1b8d4": 0, // 8.2.0.alpha
	},
	"active_record/attribute_methods/read.rb#_read_attribute_at!": {
		"absent":       0, // 8.1.0-8.1.4.1
		"0b7ab46186f0": 0, // 8.2.0.alpha
	},
	"active_record/result.rb#IndexedRow": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"active_record/result.rb#fetch": {
		"21c5ba490727": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_record/result.rb#keys": {
		"68f58c9e326e": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_record/result.rb#each_key": {
		"df3573e24337": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#attr": {
		"9cb97eec702d": 0, // 8.1.0-8.1.4.1
		"513f174c8a46": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#initialize": {
		"3dbf6aa1aa1b": 0, // 8.1.0-8.1.4.1
		"3a74474911a9": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#UNCAST": {
		"absent":       0, // 8.1.0-8.1.4.1
		"64b7abafc6e3": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#fetch_value": {
		"0c33d1fe8821": 0, // 8.1.0-8.1.4.1
		"c2474092160e": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#fetch_value!": {
		"absent":       0, // 8.1.0-8.1.4.1
		"35377b75c1c3": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#fetch_value_at": {
		"absent":       0, // 8.1.0-8.1.4.1
		"8f014ca86f6b": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#fetch_value_at!": {
		"absent":       0,        // 8.1.0-8.1.4.1
		"c4157c83d926": SlotRows, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#value_at": {
		"absent":       0, // 8.1.0-8.1.4.1
		"5b14d30e8617": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#value_at!": {
		"absent":       0, // 8.1.0-8.1.4.1
		"01cabf2188cf": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#cast_value": {
		"absent":       0, // 8.1.0-8.1.4.1
		"5017cafd699a": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#index_for_name": {
		"absent":       0, // 8.1.0-8.1.4.1
		"57bc7e6f79d7": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#lookup": {
		"absent":       0, // 8.1.0-8.1.4.1
		"975cae9f7b42": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#type_for": {
		"absent":       0, // 8.1.0-8.1.4.1
		"962dd6840e0f": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#to_hash": {
		"c08a8fdb474b": 0, // 8.1.0-8.1.4.1
		"24c3272516a5": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#store": {
		"absent":       0, // 8.1.0-8.1.4.1
		"a49b8801e08b": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set.rb#cache_value_at": {
		"absent":       0, // 8.1.0-8.1.4.1
		"891a1ba64862": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set/builder.rb#initialize": {
		"6924ab89c4e8": 0, // 8.1.0-8.1.4.1
		"f65a9f0f9a3b": 0, // 8.2.0.alpha
	},
	"active_model/attribute_set/builder.rb#fetch_value": {
		"4adeec787a19": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_model/attribute_set/builder.rb#default_attribute": {
		"5019d9bf2ddb": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_model/attribute_set/builder.rb#keys": {
		"0b4e16a0e1d9": 0, // 8.1.0-8.1.4.1
		"absent":       0, // 8.2.0.alpha
	},
	"active_model/attribute_set/builder.rb#type_at": {
		"absent":       0, // 8.1.0-8.1.4.1
		"7be81649be74": 0, // 8.2.0.alpha
	},
	"active_model/indexed_row.rb#UNSET": {
		"absent":       0, // 8.1.0-8.1.4.1
		"6025d36b97aa": 0, // 8.2.0.alpha
	},
	"active_model/indexed_row.rb#unset_row": {
		"absent":       0, // 8.1.0-8.1.4.1
		"9295b993c66f": 0, // 8.2.0.alpha
	},
	"active_model/indexed_row.rb#key_at?": {
		"absent":       0, // 8.1.0-8.1.4.1
		"bb9468ee47cc": 0, // 8.2.0.alpha
	},
	"active_model/type/integer.rb#deserialize": {
		"5b556dd50536": 0, // 8.1.0-8.2.0.alpha
	},
	"active_model/type/string.rb#cast_value": {
		"96224d69f17b": 0, // 8.1.0-8.2.0.alpha
	},
	"active_model/type/boolean.rb#cast_value": {
		"d4c9d9c2f749": 0, // 8.1.0-8.2.0.alpha
	},
	"active_model/type/boolean.rb#FALSE_VALUES": {
		"246a854dd3ae": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#image_loading": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#preload_links_header": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#image_tag": {
		"a800a61ff75c": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#stylesheet_link_tag": {
		"9bc4804e17c9": 0, // 8.1.0-8.1.1
		"b0d57e9abfdf": 0, // 8.1.2-8.1.4.1
		"b280dae62c69": 0, // 8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#resolve_asset_source": {
		"c19d0d1313bd": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#extract_dimensions": {
		"6e0e555fb5b5": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#check_for_image_tag_errors": {
		"19ab6dcea382": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#preload_link_href": {
		"absent":       0, // 8.1.0-8.1.4.1
		"7ce8ea41962f": 0, // 8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#MAX_HEADER_SIZE": {
		"05f313d6e9dc": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_tag_helper.rb#send_preload_links_header": {
		"2702bfc42e9b": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#URI_REGEXP": {
		"56c332a260f2": 0, // 8.1.0-8.1.4.1
		"8014e3593918": 0, // 8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#asset_path": {
		"cea2f7b2c76a": 0, // 8.1.0-8.1.4.1
		"838db901a443": 0, // 8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#path_to_asset": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#compute_asset_extname": {
		"350b801628a4": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#compute_asset_path": {
		"e644111d3825": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#public_compute_asset_path": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#compute_asset_host": {
		"1b8a5a104036": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#stylesheet_path": {
		"29af93a129ff": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/asset_url_helper.rb#image_path": {
		"4ab058cd3462": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/tag_helper.rb#tag": {
		"14734b22c1b9": 0, // 8.1.0-8.1.4.1
		"6d2abda980d8": 0, // 8.2.0.alpha
	},
	"action_view/helpers/tag_helper.rb#tag_builder": {
		"c4b9d19b52fd": 0, // 8.1.0-8.2.0.alpha
	},
	"action_view/helpers/tag_helper.rb#tag_options": {
		"510202501623": 0, // 8.1.0-8.1.2
		"3fc914f66d75": 0, // 8.1.2.1-8.1.4
		"7ec7c7b54eb1": 0, // 8.1.4.1-8.1.4.1
		"e0aab695932b": 0, // 8.2.0.alpha
	},
	"action_view/helpers/tag_helper.rb#tag_option": {
		"c3311b818496": 0, // 8.1.0-8.1.4.1
		"666d50493028": 0, // 8.2.0.alpha
	},
	"action_view/helpers/tag_helper.rb#self_closing_tag_string": {
		"1705da4e6feb": 0, // 8.1.0-8.1.4.1
		"2720035af32b": 0, // 8.2.0.alpha
	},
	"active_support/ordered_options.rb#_get": {
		"absent": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/ordered_options.rb#[]": {
		"e1aa78637c03": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/ordered_options.rb#method_missing": {
		"da7c75af68c2": 0, // 8.1.0-8.1.4.1
		"055c4b108896": 0, // 8.2.0.alpha
	},
	"active_support/ordered_options.rb#initialize": {
		"1cdceecf71b1": 0, // 8.1.0-8.2.0.alpha
	},
	"active_support/ordered_options.rb#freeze": {
		"absent":       0, // 8.1.0-8.1.4.1
		"6554378c414b": 0, // 8.2.0.alpha
	},
	"propshaft/helper.rb#compute_asset_path": {
		"a7006f147a8b": 0, // 1.0.0-1.3.99
	},
	"propshaft/helper.rb#stylesheet_link_tag": {
		"e0e84ab8e64f": 0, // 1.0.0-1.1.0
		"07f69190dd61": 0, // 1.2.0-1.2.0
		"8f9ea4627ad5": 0, // 1.2.1-1.3.99
	},
	"propshaft/helper.rb#all_stylesheets_paths": {
		"39bee5c48e78": 0, // 1.0.0-1.3.2
		"da5f6f930d5c": 0, // 1.3.99-1.3.99
	},
	"propshaft/helper.rb#app_stylesheets_paths": {
		"02e8388b92db": 0, // 1.0.0-1.3.2
		"6215facf476a": 0, // 1.3.99-1.3.99
	},
	"propshaft/helper.rb#_build_asset_tags": {
		"absent":       0, // 1.0.0-1.1.0
		"303b6593c9df": 0, // 1.2.0-1.3.2
		"169e479a9591": 0, // 1.3.99-1.3.99
	},
	"propshaft/helper.rb#_compute_integrity?": {
		"absent":       0, // 1.0.0-1.1.0
		"10b4e45eeb67": 0, // 1.2.0-1.3.2
		"972b7ff95579": 0, // 1.3.99-1.3.99
	},
	"propshaft/helper.rb#_secure_subresource_integrity_context?": {
		"absent":       0, // 1.0.0-1.1.0
		"54475a55eb0e": 0, // 1.2.0-1.3.99
	},
	"propshaft/resolver/static.rb#initialize": {
		"e35463e0a822": 0, // 1.0.0-1.3.2
		"f9fcab0b706d": 0, // 1.3.99-1.3.99
	},
	"propshaft/resolver/static.rb#resolve": {
		"33cdfa171d50": 0, // 1.0.0-1.1.0
		"a3a7152d913b": 0, // 1.2.0-1.3.99
	},
	"propshaft/resolver/static.rb#asset_paths_by_type": {
		"absent":       0, // 1.0.0-1.3.2
		"250fa75f0ef8": 0, // 1.3.99-1.3.99
	},
	"propshaft/resolver/static.rb#app_asset_paths_by_type": {
		"absent":       0, // 1.0.0-1.3.2
		"e25b0410ff12": 0, // 1.3.99-1.3.99
	},
	"propshaft/resolver/static.rb#parsed_manifest": {
		"7f2ae950e852": 0, // 1.0.0-1.1.0
		"absent":       0, // 1.2.0-1.3.99
	},
	"propshaft/resolver/static.rb#manifest": {
		"absent":       0, // 1.0.0-1.1.0
		"561e3162e0d4": 0, // 1.2.0-1.3.2
	},
	"propshaft/resolver/static.rb#digested_path": {
		"absent":       0, // 1.0.0-1.1.0
		"f9595bed8b82": 0, // 1.2.0-1.3.2
		"da026ebbc5fb": 0, // 1.3.99-1.3.99
	},
	"propshaft/assembly.rb#resolver": {
		"ec8b148dc19d": 0, // 1.0.0-1.3.99
	},
	"propshaft/assembly.rb#load_path": {
		"6bbe43cd57f5": 0, // 1.0.0-1.1.0
		"9d88d1a07c8d": 0, // 1.2.0-1.3.2
		"b6b245560658": 0, // 1.3.99-1.3.99
	},
	"propshaft/load_path.rb#asset_paths_by_type": {
		"19fe26e6e42b": 0, // 1.0.0-1.3.2
		"7603d9fbe65b": 0, // 1.3.99-1.3.99
	},
	"propshaft/load_path.rb#asset_paths_by_glob": {
		"68fb9d07580f": 0, // 1.0.0-1.3.2
		"absent":       0, // 1.3.99-1.3.99
	},
	"propshaft/load_path.rb#app_asset_paths_by_type": {
		"absent":       0, // 1.0.0-1.3.2
		"ea54daa99a60": 0, // 1.3.99-1.3.99
	},
	"propshaft/load_path.rb#assets": {
		"1e555e67f9c0": 0, // 1.0.0-1.3.99
	},
	"propshaft/load_path.rb#assets_by_path": {
		"54169d19a212": 0, // 1.0.0-1.3.99
	},
	"propshaft/load_path.rb#clear_cache": {
		"9057c10f17e3": 0, // 1.0.0-1.3.2
		"bcde2615786f": 0, // 1.3.99-1.3.99
	},
	"../app/helpers/importmap/importmap_tags_helper.rb#javascript_importmap_tags": {
		"afbf27cdc199": 0, // 2.0.2-2.0.2
		"dfe8371b1070": 0, // 2.0.3-2.0.3
	},
	"../app/helpers/importmap/importmap_tags_helper.rb#javascript_inline_importmap_tag": {
		"aeeade28d9ab": 0, // 2.0.2-2.2.99
	},
	"../app/helpers/importmap/importmap_tags_helper.rb#javascript_import_module_tag": {
		"45ba4b81a480": 0, // 2.0.2-2.2.99
	},
	"../app/helpers/importmap/importmap_tags_helper.rb#javascript_importmap_module_preload_tags": {
		"68dd0dd66d56": 0, // 2.0.2-2.0.2
		"9fe19370435d": 0, // 2.0.3-2.0.3
		"9c4a0f5ed5ee": 0, // 2.2.0-2.2.99
	},
	"../app/helpers/importmap/importmap_tags_helper.rb#javascript_module_preload_tag": {
		"27cfd00cc779": 0, // 2.0.2-2.1.0
		"ca5f6ae75502": 0, // 2.2.0-2.2.99
	},
	"../app/helpers/importmap/importmap_tags_helper.rb#_generate_preload_tags": {
		"absent":       0, // 2.0.2-2.1.0
		"6699ef768daf": 0, // 2.2.0-2.2.99
	},
	"importmap/map.rb#to_json": {
		"a8964731f3c7": 0, // 2.0.2-2.1.0
		"6beb0771efbe": 0, // 2.2.0-2.2.99
	},
	"importmap/map.rb#preloaded_module_packages": {
		"absent":       0, // 2.0.2-2.1.0
		"1ca2a1b7226c": 0, // 2.2.0-2.2.99
	},
	"importmap/map.rb#preloaded_module_paths": {
		"20928ec68f6a": 0, // 2.0.2-2.0.2
		"9a6f432c7a15": 0, // 2.0.3-2.0.3
		"40015e5e8fb0": 0, // 2.2.0-2.2.99
	},
	"importmap/map.rb#cache": {
		"absent":       0, // 2.0.2-2.2.3
		"c6ae648bf21e": 0, // 2.2.99-2.2.99
	},
	"importmap/map.rb#cache_as": {
		"5635e8746e54": 0, // 2.0.2-2.2.3
		"1aef17415d6f": 0, // 2.2.99-2.2.99
	},
	"importmap/map.rb#clear_cache": {
		"f33399828583": 0, // 2.0.2-2.2.3
		"a84595244ae3": 0, // 2.2.99-2.2.99
	},
}
