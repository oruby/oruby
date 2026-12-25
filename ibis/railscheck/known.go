package railscheck

import . "github.com/oruby/oruby/ibis/railsparts"

// known are the reviewed fingerprints (file#name to fingerprint), with the
// variant a text needs. Reviewed: every release of Rails 8.1.0-8.1.4.1 and
// i18n 1.14.0-1.15.2; the comments name the first and last release of a run.
var known = map[string]map[string]Variant{
	"arel/visitors/to_sql.rb#initialize": {
		"1ae4d4580b76": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#compile": {
		"0c5378d82b1a": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SelectStatement": {
		"6dce160786aa": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SelectOptions": {
		"71d9a9f4dfbd": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SelectCore": {
		"969c8a72bf05": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_OptimizerHints": {
		"7da53ceec3c4": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#collect_optimizer_hints": {
		"e16b1848ab53": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Comment": {
		"2bf0e1a82d6b": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#collect_nodes_for": {
		"5dc5feaddf89": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_JoinSource": {
		"cb7a93477c3d": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Table": {
		"559b37fa1c3e": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_TableAlias": {
		"60851f06dafa": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Attributes_Attribute": {
		"4bce4fba7c88": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_SqlLiteral": {
		"33adc72e7540": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_BoundSqlLiteral": {
		"ce9463b78b60": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Equality": {
		"971c7fb06938": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NotEqual": {
		"ad7bbd2d6deb": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_As": {
		"e8ef6df4b79c": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Between": {
		"001974542089": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_In": {
		"17cd1dbfe680": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NotIn": {
		"6c5fe3152d12": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_HomogeneousIn": {
		"952658f2cd14": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_And": {
		"6ab5bec98625": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Or": {
		"b78b87760618": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Grouping": {
		"e6d17d2ca3e5": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_On": {
		"1653ff6bdcfc": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Limit": {
		"bb12c04e280f": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Offset": {
		"26eca91fac1d": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Lock": {
		"9de4237b0466": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Group": {
		"074537b8f637": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Ascending": {
		"8f4ee6e154bc": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Descending": {
		"bf57addc52a2": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NullsFirst": {
		"92694ec81610": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_NullsLast": {
		"3acbf6333160": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_InnerJoin": {
		"3442b946af94": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_OuterJoin": {
		"e4d24fb706fb": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_RightOuterJoin": {
		"7abb700f717f": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_FullOuterJoin": {
		"821423becf34": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Count": {
		"0418a3f6d21d": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Sum": {
		"2a86dfbc46b5": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Max": {
		"c5b8851d62dd": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Min": {
		"b5cec4a299c5": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Avg": {
		"571a95335c72": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_Distinct": {
		"6caf3cbd645a": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_True": {
		"1f1275b9c225": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_False": {
		"60172ef036c1": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Arel_Nodes_BindParam": {
		"e8b8ce5f7b67": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_ActiveModel_Attribute": {
		"1d3d7b26ec4c": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Integer": {
		"ac096d0d17b7": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#visit_Array": {
		"9a10fe5ae138": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#quote": {
		"07733064bea7": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#quote_table_name": {
		"07598872f09d": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#quote_column_name": {
		"7faee3e418be": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#sanitize_as_sql_comment": {
		"1bf7e456239a": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#unboundable?": {
		"fd5dfdf2500d": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#maybe_visit": {
		"709e5f47bcb3": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#inject_join": {
		"d4be536d9d0a": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#aggregate": {
		"a41fa1ef9e63": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#grouping_parentheses": {
		"f839ba5dcd32": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#bind_block": {
		"84097d4bc304": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/to_sql.rb#BIND_BLOCK": {
		"191eb4cbb508": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/visitor.rb#initialize": {
		"c7c1f387091a": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/visitor.rb#accept": {
		"8143f661020b": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/visitor.rb#dispatch_cache": {
		"84b3a785f88a": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/visitor.rb#get_dispatch_cache": {
		"91f630aef0ad": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/visitor.rb#visit": {
		"e97f4505100e": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/postgresql.rb#visit_Arel_Nodes_InnerJoin": {
		"34c3b8f6e362": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/postgresql.rb#bind_block": {
		"84097d4bc304": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/postgresql.rb#BIND_BLOCK": {
		"fe5b833aca26": 0, // 8.1.0-8.1.4.1
	},
	"arel/visitors/sqlite.rb#visit_Arel_Nodes_SelectStatement": {
		"e1af6f78f94f": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/composite.rb#attr": {
		"56951a214bd8": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/composite.rb#initialize": {
		"893a591faeb4": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/composite.rb#retryable=": {
		"ea7f14256c97": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/composite.rb#<<": {
		"cd8c1a28713b": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/composite.rb#add_bind": {
		"1756f5515211": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/composite.rb#add_binds": {
		"b32b1127d69d": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/composite.rb#value": {
		"8d4d6693dc1c": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/sql_string.rb#attr": {
		"d5d5d9196350": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/sql_string.rb#initialize": {
		"c65b7ddbf6a3": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/sql_string.rb#add_bind": {
		"b3d8b135d318": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/sql_string.rb#add_binds": {
		"42600e666022": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/plain_string.rb#initialize": {
		"30c7e0c13383": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/plain_string.rb#<<": {
		"6e0f82a658d6": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/plain_string.rb#value": {
		"a871534eacb6": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/bind.rb#attr": {
		"754d2653cb22": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/bind.rb#initialize": {
		"131b3260b4be": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/bind.rb#<<": {
		"533efd3c0c21": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/bind.rb#add_bind": {
		"b1f98fdc4919": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/bind.rb#add_binds": {
		"48fb7a97bb51": 0, // 8.1.0-8.1.4.1
	},
	"arel/collectors/bind.rb#value": {
		"f94a46fa4c16": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/select_core.rb#attr": {
		"c9caf9d05ce5": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/select_core.rb#initialize": {
		"998b037600dd": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/select_statement.rb#attr": {
		"a1af826b92eb": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/select_statement.rb#initialize": {
		"ac89bfdc753b": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/function.rb#attr": {
		"7970d1b6c5ce": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/function.rb#initialize": {
		"46ced3141d62": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/count.rb#attr": {
		"absent": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/count.rb#initialize": {
		"3cf80524ed42": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/binary.rb#attr": {
		"7f52dfbdb379": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/binary.rb#initialize": {
		"aa9b34daefd1": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/unary.rb#attr": {
		"330cc1da34ba": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/unary.rb#initialize": {
		"de32c0fcd149": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/unary_operation.rb#attr": {
		"6c19522774a1": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/unary_operation.rb#initialize": {
		"9226a9ea4b8a": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/nary.rb#attr": {
		"3e2d902e4e67": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/nary.rb#initialize": {
		"6aa70e8d258d": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/join_source.rb#attr": {
		"absent": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/join_source.rb#initialize": {
		"8e0dc006c5d3": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/table_alias.rb#attr": {
		"95270a9e8032": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/table_alias.rb#initialize": {
		"absent": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/table_alias.rb#able_to_type_cast?": {
		"47cf20e5fa0f": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/bind_param.rb#attr": {
		"5e83decf4727": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/bind_param.rb#initialize": {
		"3655edcf2c0c": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/bind_param.rb#unboundable?": {
		"7f3745a45b04": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/bind_param.rb#infinite?": {
		"f6d9fc0fdfda": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/bind_param.rb#nil?": {
		"36a2e32ec2d2": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/homogeneous_in.rb#attr": {
		"6467a901a6b3": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/homogeneous_in.rb#initialize": {
		"446bdc327c37": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/homogeneous_in.rb#equality?": {
		"54bb6b689144": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/homogeneous_in.rb#casted_values": {
		"5c7d703004c3": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/homogeneous_in.rb#proc_for_binds": {
		"26c3c8936d8e": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/homogeneous_in.rb#left": {
		"cd0deef65c4b": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/homogeneous_in.rb#right": {
		"cff4ee24fda7": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/bound_sql_literal.rb#attr": {
		"4a22d4c113ca": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/bound_sql_literal.rb#initialize": {
		"5c676f591f65": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/sql_literal.rb#attr": {
		"078aa2bbf138": 0, // 8.1.0-8.1.4.1
	},
	"arel/nodes/sql_literal.rb#initialize": {
		"387a4c45e077": 0, // 8.1.0-8.1.4.1
	},
	"arel/table.rb#attr": {
		"21cdd3bbbf38": 0, // 8.1.0-8.1.4.1
	},
	"arel/table.rb#initialize": {
		"9c6f89782247": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#create": {
		"0377dfa91831": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#optimize_helper?": {
		"240303b157b7": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#initialize": {
		"4063ce5a8980": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#call": {
		"6d66cc27a1ec": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#optimized_helper": {
		"fee49091f5fe": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#optimize_routes_generation?": {
		"d8147f3ea21a": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#parameterize_args": {
		"8b4b2b29789b": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#raise_generation_error": {
		"fad8c2719730": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#handle_positional_args": {
		"abefd4fa3f55": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#define_url_helper": {
		"6c83849cedf5": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#PATH": {
		"f81c61da7a5a": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#UNKNOWN": {
		"bb554148ebc3": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#RESERVED_OPTIONS": {
		"d045afc39933": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#controller": {
		"50285e56ae58": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#current_controller": {
		"ad29c1cc4f15": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#use_recall_for": {
		"b96306a8fa93": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#normalize_options!": {
		"750ec72a0a98": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#normalize_controller_action_id!": {
		"10ef95f7487b": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#normalize_controller!": {
		"f3028a2877df": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#generate": {
		"87b3cb243872": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#different_controller?": {
		"52415854c91d": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#named_route_exists?": {
		"752c718af156": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#segment_keys": {
		"499926dd4c19": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#find_script_name": {
		"499d7e2c9be9": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#path_for": {
		"c059814ab980": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#url_for": {
		"f0757cdaa6f2": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#generate_extras": {
		"7f8f78fbddd0": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/routing/route_set.rb#default_env": {
		"27226f6faf66": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#attr": {
		"86e19d55d7cc": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#initialize": {
		"5a4d5c34115e": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#path": {
		"71522cf52c7a": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#params": {
		"3d2a2cb7c55a": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#generate": {
		"0d77a626e3d9": 0, // 8.1.0-8.1.3.1
		"4c42da5da50b": 0, // 8.1.4-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#extract_parameterized_parts": {
		"2f7d7bf15e0e": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#named_routes": {
		"ce714a51d9b5": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#match_route": {
		"b517b6089176": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/formatter.rb#missing_keys": {
		"8698d9baded2": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#ESCAPE_PATH": {
		"f1024f7e6dd5": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#ESCAPE_SEGMENT": {
		"b6f300e434a6": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#Parameter": {
		"dad7e7efa0c9": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#escape": {
		"5531ef660ef3": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#required_path": {
		"f88a6d673b4b": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#required_segment": {
		"9b75a23c7cca": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#initialize": {
		"3d4c1d85d20c": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/visitors.rb#evaluate": {
		"98224f61fa13": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#ENCODE": {
		"60a4b268def8": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#ENCODED": {
		"absent": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#DEC2HEX": {
		"75c56d1000a6": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#ALPHA": {
		"7e92b5dabae5": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#DIGIT": {
		"5037f2aac06f": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#UNRESERVED": {
		"ca17bba71d21": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#SUB_DELIMS": {
		"e339794a9694": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#ESCAPED": {
		"1fbeca5af506": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#FRAGMENT": {
		"552a2044af39": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#SEGMENT": {
		"86d79938188c": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#PATH": {
		"c8b94fb6004d": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#ENCODER": {
		"275b2ef13d9e": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#escape_path": {
		"5bead004d9c5": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#escape_segment": {
		"0dec1b2e5ee3": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#escape": {
		"ba1588715f99": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/router/utils.rb#percent_encode": {
		"b7b60aac9438": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/route.rb#attr": {
		"707ba7610534": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/route.rb#initialize": {
		"f81b17515fef": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/route.rb#parts": {
		"006b831a510b": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/route.rb#format": {
		"863e6352c006": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/route.rb#required_parts": {
		"57555dcf5e2e": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/journey/route.rb#segments": {
		"ccbea1729386": 0, // 8.1.0-8.1.4.1
	},
	"action_dispatch/http/url.rb#path_for": {
		"4f30ce9a537c": 0, // 8.1.0-8.1.3.1
		"624f68f26948": 0, // 8.1.4-8.1.4.1
	},
	"action_dispatch/http/url.rb#add_params": {
		"3555fd50bc2d": 0, // 8.1.0-8.1.3.1
		"c42d1b9c8035": 0, // 8.1.4-8.1.4.1
	},
	"action_dispatch/http/url.rb#add_anchor": {
		"32c9db6cc47b": 0, // 8.1.0-8.1.4.1
	},
	"active_support/core_ext/object/to_query.rb#to_param": {
		"de755baddccd": 0, // 8.1.0-8.1.4.1
	},
	"active_support/core_ext/object/to_query.rb#to_query": {
		"b4a529fd812f": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#attr": {
		"b75b464a9c27": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#initialize": {
		"4d01b5bdd9c1": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#merge": {
		"37ecfd5a5191": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#merge_select_values": {
		"b87fffc83285": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#merge_preloads": {
		"c2af5ef43a52": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#merge_joins": {
		"b05dbab24804": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#merge_outer_joins": {
		"e5f9e0086c89": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#merge_multi_values": {
		"2bd7960fa59f": 0, // 8.1.0-8.1.3.1
		"cf0725ce71c7": 0, // 8.1.4-8.1.4.1
	},
	"active_record/relation/merger.rb#merge_single_values": {
		"2f4b6955d087": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#merge_clauses": {
		"891ad4ab425f": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#replace_from_clause?": {
		"9139b3f465a8": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/merger.rb#NORMAL_VALUES": {
		"f2d40b811d7a": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#attr": {
		"b438997e1f1b": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#initialize": {
		"30563d5cd45a": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#+": {
		"42e510326c5c": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#|": {
		"c33db41a8106": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#merge": {
		"198edc54f6dc": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#empty": {
		"485d5fb12c2b": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#extract_attributes": {
		"2f84f23f8842": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#each_attributes": {
		"2d1c55b38144": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#extract_attribute": {
		"f52a508ce015": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/where_clause.rb#except_predicates": {
		"61426873b3f8": 0, // 8.1.0-8.1.1
		"fefa741ea52f": 0, // 8.1.2-8.1.4.1
	},
	"active_record/relation/where_clause.rb#equality_node?": {
		"30d90323c8b5": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_methods.rb#build_where_clause": {
		"f7256951a408": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_methods.rb#assert_modifiable!": {
		"82d82e89a7d2": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_methods.rb#null_relation?": {
		"1712a74023a0": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation.rb#attr": {
		"0a2e67566856": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation.rb#initialize": {
		"2942a16f435b": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation.rb#values": {
		"2743175ff089": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#initialize": {
		"5e2cb51595cc": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#build_from_hash": {
		"534a2cc413b6": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#references": {
		"8a25a9a762b3": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#register_handler": {
		"02d846320f75": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#[]": {
		"9bb84cdd5827": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#build": {
		"3aa5b557a496": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#build_bind_attribute": {
		"a032df5a7c20": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#with": {
		"8f901dc3c6f0": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#expand_from_hash": {
		"8e38e12d8cce": 0, // 8.1.0-8.1.3.1
		"d1e0b9664d49": 0, // 8.1.4-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#convert_dot_notation_to_hash": {
		"ebb332d9e767": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder.rb#handler_for": {
		"6d3ef576c236": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder/basic_object_handler.rb#initialize": {
		"51ebe843d186": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/predicate_builder/basic_object_handler.rb#call": {
		"6b9ff69ff846": 0, // 8.1.0-8.1.4.1
	},
	"active_record/table_metadata.rb#attr": {
		"8ff0afa17ce9": 0, // 8.1.0-8.1.4.1
	},
	"active_record/table_metadata.rb#initialize": {
		"38e5e69cc37b": 0, // 8.1.0-8.1.4.1
	},
	"active_record/table_metadata.rb#type": {
		"66a539afeb38": 0, // 8.1.0-8.1.4.1
	},
	"active_record/table_metadata.rb#has_column?": {
		"338ff1641000": 0, // 8.1.0-8.1.4.1
	},
	"active_record/table_metadata.rb#associated_with": {
		"6c1a685f3054": 0, // 8.1.0-8.1.4.1
	},
	"active_record/table_metadata.rb#associated_with?": {
		"absent": 0, // 8.1.0-8.1.4.1
	},
	"active_record/table_metadata.rb#reflect_on_aggregation": {
		"2e5de22f0d3e": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_attribute.rb#initialize": {
		"89aed94733b6": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_attribute.rb#==": {
		"949248c6c57a": 0, // 8.1.0-8.1.4.1
	},
	"arel/table.rb#[]": {
		"3ae42368929c": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association.rb#attr": {
		"230c059e206a": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association.rb#initialize": {
		"bf9f4f1759b0": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association.rb#scope": {
		"a985bdf98860": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association.rb#find_target": {
		"19473ce082c2": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association.rb#skip_statement_cache?": {
		"c1f1efb4a8f2": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association.rb#violates_strict_loading?": {
		"cd26f026f841": 0, // 8.1.0-8.1.3.1
		"23860e7f94f5": 0, // 8.1.4-8.1.4.1
	},
	"active_record/associations/association.rb#target_scope": {
		"5e5af09e586b": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association.rb#association_scope": {
		"9ce993e96f58": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/singular_association.rb#find_target": {
		"62be61012e16": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/singular_association.rb#scope_for_create": {
		"6b593a64ce42": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/collection_association.rb#scope": {
		"cedb2980791c": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#has_scope?": {
		"13465bd7a890": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#strict_loading?": {
		"65e0576689f0": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_methods.rb#where!": {
		"eae4c845b20c": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_methods.rb#extending!": {
		"55585759aadd": 0, // 8.1.0-8.1.4.1
	},
	"active_record/relation/query_methods.rb#limit!": {
		"dbcdb3dbe0f7": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#INSTANCE": {
		"c325965b4c95": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#attr": {
		"4fdfb30a8fcc": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#create": {
		"d48fb2f7e23f": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#initialize": {
		"458bee5410c8": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#scope": {
		"24701e55999f": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#last_chain_scope": {
		"bf51596199f3": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#transform_value": {
		"886ac6c363e3": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#get_chain": {
		"3fd5ee68a776": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#add_constraints": {
		"f5f29f8393f8": 0, // 8.1.0-8.1.3.1
		"5fa106e2ed0e": 0, // 8.1.4-8.1.4.1
	},
	"active_record/associations/association_scope.rb#apply_scope": {
		"17ea1b86e04d": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#chain": {
		"793748960be9": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#collect_join_chain": {
		"af78239f9b11": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#constraints": {
		"5ce31a59ad9e": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#scopes": {
		"137742c422f5": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#extensions": {
		"832db17242e2": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#aliased_table": {
		"023fd359f627": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#join_primary_key": {
		"6ab30bbc7854": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#join_foreign_key": {
		"5f05794deffc": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#all_includes": {
		"eed43a39c326": 0, // 8.1.0-8.1.4.1
	},
	"active_record/associations/association_scope.rb#eval_scope": {
		"11c05e445d01": 0, // 8.1.0-8.1.4.1
	},
	"active_record/reflection.rb#build_scope": {
		"5d46cc69924f": 0, // 8.1.0-8.1.4.1
	},
	"active_record/connection_adapters/postgresql/database_statements.rb#cast_result": {
		"bebc81bf3ff9": 0, // 8.1.0-8.1.4.1
	},
	"active_record/connection_adapters/postgresql_adapter.rb#get_oid_type": {
		"33a67a0ad692": 0, // 8.1.0-8.1.4.1
	},
	"active_record/connection_adapters/postgresql_adapter.rb#reload_type_map": {
		"1a3fc761a46a": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#attr": {
		"293be80060c8": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#initialize": {
		"038630c00072": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#column_types": {
		"933c6d4dbbdb": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#column_indexes": {
		"477189a68654": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#initialize_copy": {
		"940fdddaaaf6": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#freeze": {
		"ccc96f7c51cd": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#indexed_rows": {
		"ad403effd379": 0, // 8.1.0-8.1.4.1
	},
	"active_record/result.rb#hash_rows": {
		"a4554be397e1": 0, // 8.1.0-8.1.4.1
	},
	"active_record/type/hash_lookup_type_map.rb#initialize": {
		"c2df8cb7558e": 0, // 8.1.0-8.1.4.1
	},
	"active_record/type/hash_lookup_type_map.rb#fetch": {
		"a0d8499aa6a8": 0, // 8.1.0-8.1.4.1
	},
	"active_record/type/hash_lookup_type_map.rb#register_type": {
		"8ec7192412d6": 0, // 8.1.0-8.1.4.1
	},
	"active_record/type/hash_lookup_type_map.rb#clear": {
		"91ff17bc00ab": 0, // 8.1.0-8.1.4.1
	},
	"active_record/type/hash_lookup_type_map.rb#perform_fetch": {
		"64c283691897": 0, // 8.1.0-8.1.4.1
	},
	"active_record/type/hash_lookup_type_map.rb#key?": {
		"511337a2349c": 0, // 8.1.0-8.1.4.1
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
	},
	"action_view/helpers/translation_helper.rb#attr": {
		"3b227c617765": 0, // 8.1.0-8.1.4.1
	},
	"action_view/helpers/translation_helper.rb#MISSING_TRANSLATION": {
		"391903071768": 0, // 8.1.0-8.1.4.1
	},
	"action_view/helpers/translation_helper.rb#NO_DEFAULT": {
		"15c8d2bef3cd": 0, // 8.1.0-8.1.4.1
	},
	"action_view/helpers/translation_helper.rb#scope_key_by_partial": {
		"6df6ff4d3d4c": 0, // 8.1.0-8.1.4.1
	},
	"action_view/helpers/translation_helper.rb#missing_translation": {
		"7a7b16b9afa0": 0, // 8.1.0-8.1.4.1
	},
	"action_view/rendering.rb#initialize": {
		"682adaa69d59": 0, // 8.1.0-8.1.4.1
	},
	"action_view/rendering.rb#locale": {
		"2db30ef4bc0f": 0, // 8.1.0-8.1.4.1
	},
	"action_view/rendering.rb#locale=": {
		"654f2e66939b": 0, // 8.1.0-8.1.4.1
	},
	"action_view/rendering.rb#attr": {
		"45f10fec14c7": 0, // 8.1.0-8.1.4.1
	},
	"active_support/html_safe_translation.rb#translate": {
		"d4cf9269d6a4": 0, // 8.1.0-8.1.4.1
	},
	"active_support/html_safe_translation.rb#html_safe_translation_key?": {
		"1d1645dde4fb": 0, // 8.1.0-8.1.4.1
	},
	"active_support/html_safe_translation.rb#html_escape_translation_options": {
		"702fcc91d17e": 0, // 8.1.0-8.1.4.1
	},
	"active_support/html_safe_translation.rb#i18n_option?": {
		"ff35331d8a9e": 0, // 8.1.0-8.1.4.1
	},
	"active_support/html_safe_translation.rb#html_safe_translation": {
		"8aa7b79142e6": 0, // 8.1.0-8.1.4.1
	},
}
