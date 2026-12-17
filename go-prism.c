// Prism-based scan for ORuby's source rewriter (prism.go): parses Ruby source
// with the Prism parser linked into libmruby and records the nodes mruby's code
// generator rejects, with the byte spans the Go side needs to rewrite them.
#include <stdlib.h>
#include <string.h>
#include <stdatomic.h>
#include <mruby.h>
#include <mruby/compile.h>
#include "prism.h"
#define MRC_TARGET_MRUBY 1
#include "mrc_ccontext.h"
#include "mrc_compile.h"
#include "go-prism.h"

struct mrb_parser_state *oruby_parse_nstring_hook(mrb_state *mrb, const char *s, size_t len, mrb_ccontext *c,
                                                  mrc_ast_hook_f hook, void *user_data);

typedef struct {
  orb_rec *recs;
  int n, cap;
  bool frozen; /* frozen_string_literal: true for this source */
  bool nonutf8; /* source encoding other than UTF-8: literals are tagged */
  bool relits;  /* regexp literals get a per-site object (ORB_REGEXP_LITERAL) */
  bool regexp_ranges;
  bool eval;    /* eval'd code: anonymous forwarding arguments are rewritten (ORB_ANON_ARG) */
  const pm_node_t *keep_re; /* the literal of a named-capture =~ (assigns locals) */
  const pm_node_t *defined_target; /* the direct operand of defined? */
  /* warnings MRI's compiler gives that Prism does not (ORB_PARSE_WARN) */
  struct { int32_t s, e; const char *msg; int verbose; } xw[16];
  int nxw;
  const char *src;                 /* the source, the locations' base */
  const pm_node_t *alias_dsym[8];  /* dsyms ORB_ALIAS/UNDEF_DYNAMIC render themselves */
  int nalias_dsym;
  /* multiple assignments whose value nothing uses (ORB_MASGN_VALUE flags 1):
     statements before the last of a list, the last of a loop body */
  const pm_node_t **void_masgn;
  int nvoid, capvoid;
  int in_def; /* scope_visit: defs around the node */
  int in_class; /* scope_visit: directly in a class, module or sclass body */
  const pm_node_t *ret_sclass; /* scope_visit: the class << obj in a def a return leaves */
  int32_t first_stmt; /* the program's first statement (ORB_BEGIN_BLOCK) */
  bool has_using; /* the source calls using (ORB_REFINED_BLOCK_ARG) */
} orb_scan;

static void
void_statement(orb_scan *sc, const pm_node_t *n)
{
  if (!n || PM_NODE_TYPE(n) != PM_MULTI_WRITE_NODE) return;
  if (sc->nvoid == sc->capvoid) {
    int cap = sc->capvoid ? sc->capvoid * 2 : 16;
    const pm_node_t **v = (const pm_node_t **)realloc(sc->void_masgn, sizeof(*v) * cap);
    if (!v) return;
    sc->void_masgn = v;
    sc->capvoid = cap;
  }
  sc->void_masgn[sc->nvoid++] = n;
}

static bool
void_masgn_p(const orb_scan *sc, const pm_node_t *n)
{
  for (int i = sc->nvoid - 1; i >= 0; i--) if (sc->void_masgn[i] == n) return true;
  return false;
}

static void
void_loop_body(orb_scan *sc, const pm_statements_node_t *st)
{
  if (st && st->body.size > 0) void_statement(sc, st->body.nodes[st->body.size - 1]);
}

static bool is_dsym(const pm_node_t *n);

static void
keep_dsym(orb_scan *sc, const pm_node_t *n)
{
  if (is_dsym(n) && sc->nalias_dsym < 8) sc->alias_dsym[sc->nalias_dsym++] = n;
}

static void
compile_warn(orb_scan *sc, const pm_node_t *n, const char *msg, int verbose)
{
  if (sc->nxw >= 16) return;
  sc->xw[sc->nxw].s = (int32_t)n->location.start;
  sc->xw[sc->nxw].e = (int32_t)(n->location.start + n->location.length);
  sc->xw[sc->nxw].msg = msg;
  sc->xw[sc->nxw].verbose = verbose;
  sc->nxw++;
}

/* a return with an argument at the top level of a file (not in a method,
   block, lambda or class body): MRI ignores the argument and says so */
static pm_visit_result_t
toplevel_return_visit(const pm_node_t *node, void *data)
{
  switch (PM_NODE_TYPE(node)) {
  case PM_DEF_NODE: case PM_BLOCK_NODE: case PM_LAMBDA_NODE:
  case PM_CLASS_NODE: case PM_MODULE_NODE: case PM_SINGLETON_CLASS_NODE:
    return PM_VISIT_SKIP;
  case PM_RETURN_NODE:
    if (((const pm_return_node_t *)node)->arguments)
      compile_warn((orb_scan *)data, node, "argument of top-level return is ignored", 0);
    return PM_VISIT_DESCEND;
  default:
    return PM_VISIT_DESCEND;
  }
}

static orb_rec *
add(orb_scan *sc, int kind)
{
  if (sc->n == sc->cap) {
    sc->cap = sc->cap ? sc->cap * 2 : 64;
    sc->recs = (orb_rec *)realloc(sc->recs, sizeof(orb_rec) * sc->cap);
  }
  orb_rec *r = &sc->recs[sc->n++];
  memset(r, 0, sizeof(*r));
  r->kind = kind;
  for (int i = 0; i < ORB_SPANS; i++) r->s[i] = r->e[i] = -1;
  return r;
}

static void
span(orb_rec *r, int i, const pm_node_t *n)
{
  if (!n) return;
  r->s[i] = (int32_t)n->location.start;
  r->e[i] = (int32_t)(n->location.start + n->location.length);
}

static void
lspan(orb_rec *r, int i, pm_location_t loc)
{
  if (loc.length == 0 && loc.start == 0) return;
  r->s[i] = (int32_t)loc.start;
  r->e[i] = (int32_t)(loc.start + loc.length);
}

static bool
has_bytes(const char *s, size_t len, const char *w, size_t wl)
{
  for (size_t i = 0; i + wl <= len; i++) if (s[i] == w[0] && memcmp(s + i, w, wl) == 0) return true;
  return false;
}

/* A bare super (implicit arguments) with no def around it, only blocks:
   mruby compiles it as super(), so a define_method body passed none and
   raised ArgumentError. MRI raises at run time (ORB_ZSUPER_NODEF). A class
   body starts afresh: its blocks have no def either. The same walk gives
   MRI's "END in method" parse warning. */
static pm_visit_result_t
scope_visit(const pm_node_t *node, void *data)
{
  orb_scan *sc = (orb_scan *)data;
  switch (PM_NODE_TYPE(node)) {
  case PM_DEF_NODE: {
    int saved_class = sc->in_class;
    const pm_node_t *saved_sclass = sc->ret_sclass;
    sc->in_def++;
    sc->in_class = 0;
    sc->ret_sclass = NULL;
    pm_visit_child_nodes(node, scope_visit, data);
    sc->in_def--;
    sc->in_class = saved_class;
    sc->ret_sclass = saved_sclass;
    return PM_VISIT_SKIP;
  }
  case PM_CLASS_NODE: case PM_MODULE_NODE: case PM_SINGLETON_CLASS_NODE: {
    int saved = sc->in_def, saved_class = sc->in_class;
    const pm_node_t *saved_sclass = sc->ret_sclass;
    /* return in class << obj inside a def returns from the method
       (ORB_SCLASS_RETURN); the walk keeps the sclass that owns it */
    sc->ret_sclass = (PM_NODE_TYPE(node) == PM_SINGLETON_CLASS_NODE && sc->in_def > 0 && !sc->eval) ? node : NULL;
    sc->in_def = 0;
    sc->in_class = 1;
    pm_visit_child_nodes(node, scope_visit, data);
    sc->in_def = saved;
    sc->in_class = saved_class;
    sc->ret_sclass = saved_sclass;
    return PM_VISIT_SKIP;
  }
  case PM_BLOCK_NODE: case PM_LAMBDA_NODE: {
    const pm_node_t *saved_sclass = sc->ret_sclass;
    sc->ret_sclass = NULL;
    pm_visit_child_nodes(node, scope_visit, data);
    sc->ret_sclass = saved_sclass;
    return PM_VISIT_SKIP;
  }
  case PM_DEFINED_NODE:
    return PM_VISIT_SKIP; /* defined?(super) evaluates nothing */
  case PM_POST_EXECUTION_NODE:
    if (sc->in_def > 0 && !sc->eval) compile_warn(sc, node, "END in method; use at_exit", 0);
    return PM_VISIT_DESCEND;
  case PM_FORWARDING_SUPER_NODE:
    if (sc->in_def == 0 && !sc->eval) {
      orb_rec *r = add(sc, ORB_ZSUPER_NODEF);
      span(r, 0, node);
      return PM_VISIT_SKIP;
    }
    return PM_VISIT_DESCEND;
  case PM_YIELD_NODE:
    /* eval'd code is parsed as in a method, so Prism allows a yield in a
       class body there; MRI's compiler rejects it (ORB_INVALID_YIELD) */
    if (sc->eval && sc->in_class && sc->in_def == 0) {
      orb_rec *r = add(sc, ORB_INVALID_YIELD);
      span(r, 0, node);
      return PM_VISIT_SKIP;
    }
    return PM_VISIT_DESCEND;
  case PM_RETURN_NODE:
    if (sc->ret_sclass) {
      const pm_return_node_t *rn = (const pm_return_node_t *)node;
      orb_rec *r = add(sc, ORB_SCLASS_RETURN);
      span(r, 0, node);
      span(r, 1, sc->ret_sclass);
      if (rn->arguments) {
        span(r, 2, (const pm_node_t *)rn->arguments);
        const pm_node_list_t *l = &rn->arguments->arguments;
        r->flags = (l->size == 1 && PM_NODE_TYPE(l->nodes[0]) != PM_SPLAT_NODE) ? 1 : 0;
      }
    }
    return PM_VISIT_DESCEND;
  default:
    return PM_VISIT_DESCEND;
  }
}

static bool
safe_nav_target(const pm_node_t *n)
{
  return n && PM_NODE_TYPE(n) == PM_CALL_TARGET_NODE && PM_NODE_FLAG_P(n, PM_CALL_NODE_FLAGS_SAFE_NAVIGATION);
}

/* a range end MRI's compiler folds into a literal Range: none, nil, or a
   (signed) numeric literal */
static bool
static_range_end(const pm_node_t *n)
{
  if (!n) return true;
  switch (PM_NODE_TYPE(n)) {
  case PM_NIL_NODE: case PM_INTEGER_NODE: case PM_FLOAT_NODE:
    return true;
  default:
    return false;
  }
}

static bool
is_dsym(const pm_node_t *n)
{
  return n && PM_NODE_TYPE(n) == PM_INTERPOLATED_SYMBOL_NODE;
}

static void
cpath_write(orb_scan *sc, int kind, const pm_node_t *node, const pm_constant_path_node_t *t, const pm_node_t *value, pm_location_t op)
{
  orb_rec *r = add(sc, kind);
  span(r, 0, node);
  span(r, 1, t->parent);
  lspan(r, 2, t->name_loc);
  span(r, 3, value);
  lspan(r, 4, op);
}

static pm_visit_result_t visit(const pm_node_t *node, void *data);

/* What mruby's codegen gets wrong in a pattern: a lambda in it (ORB_PAT_LAMBDA)
   and an anonymous ** after keys (ORB_PAT_ANON_REST) */
static void
walk_pattern(orb_scan *sc, const pm_node_t *n)
{
  if (!n) return;
  switch (PM_NODE_TYPE(n)) {
  case PM_LAMBDA_NODE: {
    orb_rec *r = add(sc, ORB_PAT_LAMBDA);
    span(r, 0, n);
    break;
  }
  case PM_IF_NODE: {
    const pm_statements_node_t *st = ((const pm_if_node_t *)n)->statements;
    if (st && st->body.size > 0) walk_pattern(sc, st->body.nodes[0]);
    break;
  }
  case PM_UNLESS_NODE: {
    const pm_statements_node_t *st = ((const pm_unless_node_t *)n)->statements;
    if (st && st->body.size > 0) walk_pattern(sc, st->body.nodes[0]);
    break;
  }
  case PM_ALTERNATION_PATTERN_NODE:
    walk_pattern(sc, ((const pm_alternation_pattern_node_t *)n)->left);
    walk_pattern(sc, ((const pm_alternation_pattern_node_t *)n)->right);
    break;
  case PM_CAPTURE_PATTERN_NODE:
    walk_pattern(sc, ((const pm_capture_pattern_node_t *)n)->value);
    break;
  case PM_ARRAY_PATTERN_NODE: {
    const pm_array_pattern_node_t *a = (const pm_array_pattern_node_t *)n;
    for (size_t i = 0; i < a->requireds.size; i++) walk_pattern(sc, a->requireds.nodes[i]);
    for (size_t i = 0; i < a->posts.size; i++) walk_pattern(sc, a->posts.nodes[i]);
    break;
  }
  case PM_FIND_PATTERN_NODE: {
    const pm_find_pattern_node_t *f = (const pm_find_pattern_node_t *)n;
    for (size_t i = 0; i < f->requireds.size; i++) walk_pattern(sc, f->requireds.nodes[i]);
    break;
  }
  case PM_HASH_PATTERN_NODE: {
    const pm_hash_pattern_node_t *h = (const pm_hash_pattern_node_t *)n;
    for (size_t i = 0; i < h->elements.size; i++) {
      const pm_node_t *e = h->elements.nodes[i];
      if (PM_NODE_TYPE(e) == PM_ASSOC_NODE) walk_pattern(sc, ((const pm_assoc_node_t *)e)->value);
    }
    if (h->rest && PM_NODE_TYPE(h->rest) == PM_ASSOC_SPLAT_NODE && !((const pm_assoc_splat_node_t *)h->rest)->value &&
        h->elements.size > 0) {
      const pm_node_t *last = h->elements.nodes[h->elements.size - 1];
      if (last->location.start + last->location.length <= h->rest->location.start) {
        orb_rec *r = add(sc, ORB_PAT_ANON_REST);
        r->s[0] = (int32_t)(last->location.start + last->location.length);
        r->e[0] = (int32_t)(h->rest->location.start + h->rest->location.length);
      }
    }
    break;
  }
  default:
    break;
  }
}

/* eval'd code's anonymous *, ** and ... arguments among l (ORB_ANON_ARG) */
static void
anon_args(orb_scan *sc, const pm_node_list_t *l)
{
  if (!sc->eval) return;
  for (size_t i = 0; i < l->size; i++) {
    const pm_node_t *a = l->nodes[i];
    int kind = 0;
    if (PM_NODE_TYPE(a) == PM_SPLAT_NODE && !((const pm_splat_node_t *)a)->expression) kind = 1;
    else if (PM_NODE_TYPE(a) == PM_ASSOC_SPLAT_NODE && !((const pm_assoc_splat_node_t *)a)->value) kind = 2;
    else if (PM_NODE_TYPE(a) == PM_FORWARDING_ARGUMENTS_NODE) kind = 4;
    if (kind) {
      orb_rec *r = add(sc, ORB_ANON_ARG);
      r->flags = kind;
      span(r, 0, a);
    }
  }
}

/* the nested targets ((a, b)) in t, outer ones first */
static void
nested_targets(orb_scan *sc, const pm_node_t *t, int32_t s1, int32_t e1)
{
  if (!t || PM_NODE_TYPE(t) != PM_MULTI_TARGET_NODE) return;
  const pm_multi_target_node_t *mt = (const pm_multi_target_node_t *)t;
  if (mt->lparen_loc.length == 0) return;
  orb_rec *r = add(sc, ORB_MASGN_NESTED);
  span(r, 0, t);
  r->s[1] = s1;
  r->e[1] = e1;
  r->s[2] = (int32_t)(mt->lparen_loc.start + mt->lparen_loc.length);
  r->e[2] = (int32_t)mt->rparen_loc.start;
  for (size_t i = 0; i < mt->lefts.size; i++) nested_targets(sc, mt->lefts.nodes[i], s1, e1);
  for (size_t i = 0; i < mt->rights.size; i++) nested_targets(sc, mt->rights.nodes[i], s1, e1);
}

/* the constant path targets (A::B) among t's targets: mruby's code
   generator rejects them in a multiple assignment and a for loop */
static void
cpath_targets(orb_scan *sc, const pm_node_t *t, int kind, int32_t s1, int32_t e1)
{
  if (!t) return;
  switch (PM_NODE_TYPE(t)) {
  case PM_CONSTANT_PATH_TARGET_NODE: {
    orb_rec *r = add(sc, kind);
    span(r, 0, t);
    r->s[1] = s1;
    r->e[1] = e1;
    break;
  }
  case PM_MULTI_TARGET_NODE: {
    const pm_multi_target_node_t *m = (const pm_multi_target_node_t *)t;
    for (size_t i = 0; i < m->lefts.size; i++) cpath_targets(sc, m->lefts.nodes[i], kind, s1, e1);
    cpath_targets(sc, m->rest, kind, s1, e1);
    for (size_t i = 0; i < m->rights.size; i++) cpath_targets(sc, m->rights.nodes[i], kind, s1, e1);
    break;
  }
  case PM_SPLAT_NODE:
    cpath_targets(sc, ((const pm_splat_node_t *)t)->expression, kind, s1, e1);
    break;
  default:
    break;
  }
}

static pm_visit_result_t
masgn_operand_layout(const pm_node_t *node, void *data)
{
  orb_scan *sc = data;
  pm_location_t opening = {0};
  switch (PM_NODE_TYPE(node)) {
  case PM_SOURCE_LINE_NODE:
  case PM_DEF_NODE:
  case PM_LAMBDA_NODE:
    return PM_VISIT_STOP;
  case PM_STRING_NODE: opening = ((const pm_string_node_t *)node)->opening_loc; break;
  case PM_INTERPOLATED_STRING_NODE: opening = ((const pm_interpolated_string_node_t *)node)->opening_loc; break;
  case PM_X_STRING_NODE: opening = ((const pm_x_string_node_t *)node)->opening_loc; break;
  case PM_INTERPOLATED_X_STRING_NODE: opening = ((const pm_interpolated_x_string_node_t *)node)->opening_loc; break;
  default: break;
  }
  if (opening.length >= 2 && memcmp(sc->src + opening.start, "<<", 2) == 0) return PM_VISIT_STOP;
  return PM_VISIT_DESCEND;
}

static bool
masgn_operand(orb_scan *sc, const pm_node_t *operand, const pm_node_t *owner)
{
  if (!operand || PM_NODE_TYPE(operand) == PM_SELF_NODE) return true;
  const char *s = sc->src + operand->location.start;
  size_t n = operand->location.length;
  if (PM_NODE_TYPE(operand) == PM_LOCAL_VARIABLE_READ_NODE &&
      n >= 12 && memcmp(s, "__oruby_mop", 11) == 0) return true;
  /* A new line here could carry a comment or a heredoc; keep its location. */
  if (memchr(s, '\n', n) || PM_NODE_TYPE(operand) == PM_SPLAT_NODE ||
      PM_NODE_TYPE(operand) == PM_KEYWORD_HASH_NODE ||
      PM_NODE_TYPE(operand) == PM_FORWARDING_ARGUMENTS_NODE) return false;
  if (!pm_visit_node(operand, masgn_operand_layout, sc)) return false;
  orb_rec *r = add(sc, ORB_MASGN_OPERAND);
  span(r, 0, operand);
  span(r, 1, owner);
  return true;
}

static bool masgn_operands(orb_scan *, const pm_node_t *, const pm_node_t *);

static bool
masgn_operand_list(orb_scan *sc, const pm_node_list_t *list, const pm_node_t *owner)
{
  for (size_t i = 0; i < list->size; i++) {
    if (!masgn_operands(sc, list->nodes[i], owner)) return false;
  }
  return true;
}

static bool
masgn_operands(orb_scan *sc, const pm_node_t *t, const pm_node_t *owner)
{
  if (!t) return true;
  switch (PM_NODE_TYPE(t)) {
  case PM_CALL_TARGET_NODE:
    return !safe_nav_target(t) && masgn_operand(sc, ((const pm_call_target_node_t *)t)->receiver, owner);
  case PM_INDEX_TARGET_NODE: {
    const pm_index_target_node_t *index = (const pm_index_target_node_t *)t;
    if (index->block || !masgn_operand(sc, index->receiver, owner)) return false;
    if (!index->arguments) return true;
    const pm_node_list_t *args = &index->arguments->arguments;
    for (size_t i = 0; i < args->size; i++) {
      if (!masgn_operand(sc, args->nodes[i], owner)) return false;
    }
    return true;
  }
  case PM_CONSTANT_PATH_TARGET_NODE:
    return masgn_operand(sc, ((const pm_constant_path_target_node_t *)t)->parent, owner);
  case PM_MULTI_TARGET_NODE: {
    const pm_multi_target_node_t *nested = (const pm_multi_target_node_t *)t;
    return masgn_operand_list(sc, &nested->lefts, owner) && masgn_operands(sc, nested->rest, owner) &&
      masgn_operand_list(sc, &nested->rights, owner);
  }
  case PM_SPLAT_NODE:
    return masgn_operands(sc, ((const pm_splat_node_t *)t)->expression, owner);
  default:
    return true;
  }
}

static void
visit_child(const pm_node_t *node, void *data)
{
  if (node) pm_visit_node(node, visit, data);
}

// the embedded code of "a" "b#{x}": adjacent literals are parts of one
// literal, so only the code inside them is visited
static void
visit_string_parts(const pm_interpolated_string_node_t *is, void *data)
{
  for (size_t i = 0; i < is->parts.size; i++) {
    const pm_node_t *part = is->parts.nodes[i];
    switch (PM_NODE_TYPE(part)) {
    case PM_STRING_NODE:
      break;
    case PM_INTERPOLATED_STRING_NODE:
      visit_string_parts((const pm_interpolated_string_node_t *)part, data);
      break;
    default:
      visit_child(part, data);
    }
  }
}

static pm_visit_result_t
visit(const pm_node_t *node, void *data)
{
  orb_scan *sc = (orb_scan *)data;
  orb_rec *r;
  switch (PM_NODE_TYPE(node)) {
  case PM_STATEMENTS_NODE: {
    const pm_node_list_t *l = &((const pm_statements_node_t *)node)->body;
    for (size_t i = 0; i + 1 < l->size; i++) void_statement(sc, l->nodes[i]);
    break;
  }
  case PM_WHILE_NODE:
    void_loop_body(sc, ((const pm_while_node_t *)node)->statements);
    break;
  case PM_UNTIL_NODE:
    void_loop_body(sc, ((const pm_until_node_t *)node)->statements);
    break;
  case PM_DEFINED_NODE: {
    // defined?(A::B ||= v) is answered without generating the assignment
    const pm_node_t *v = ((const pm_defined_node_t *)node)->value;
    while (v && PM_NODE_TYPE(v) == PM_PARENTHESES_NODE) {
      const pm_node_t *body = ((const pm_parentheses_node_t *)v)->body;
      if (!body || PM_NODE_TYPE(body) != PM_STATEMENTS_NODE) break;
      const pm_node_list_t *statements = &((const pm_statements_node_t *)body)->body;
      if (statements->size != 1) break;
      v = statements->nodes[0];
    }
    switch (v ? PM_NODE_TYPE(v) : 0) {
    case PM_CONSTANT_PATH_OR_WRITE_NODE:
    case PM_CONSTANT_PATH_AND_WRITE_NODE:
    case PM_CONSTANT_PATH_OPERATOR_WRITE_NODE:
    case PM_MULTI_WRITE_NODE:
    case PM_INTERPOLATED_REGULAR_EXPRESSION_NODE:
      return PM_VISIT_SKIP;
    case PM_CALL_NODE: {
      const pm_node_t *previous = sc->defined_target;
      sc->defined_target = v;
      visit_child(v, data);
      sc->defined_target = previous;
      return PM_VISIT_SKIP;
    }
    default:
      break;
    }
    break;
  }
  case PM_CALL_NODE: {
    const pm_call_node_t *call = (const pm_call_node_t *)node;
    if (node != sc->defined_target && call->receiver &&
        PM_NODE_TYPE(call->receiver) == PM_STRING_NODE &&
        !PM_NODE_FLAG_P(node, PM_CALL_NODE_FLAGS_SAFE_NAVIGATION) &&
        (!call->arguments || call->arguments->arguments.size == 0) && !call->block &&
        call->message_loc.length == 6 &&
        memcmp(sc->src + call->message_loc.start, "freeze", 6) == 0) {
      r = add(sc, ORB_LITERAL_FREEZE);
      span(r, 0, node);
      span(r, 1, call->receiver);
    }
    /* f(&x) in a source that activates refinements: x.to_proc is called in
       the caller's frame, which sees them (mruby's VM converts unrefined)
       (ORB_REFINED_BLOCK_ARG) */
    if (sc->has_using && call->block && PM_NODE_TYPE(call->block) == PM_BLOCK_ARGUMENT_NODE) {
      const pm_node_t *x = ((const pm_block_argument_node_t *)call->block)->expression;
      if (x && PM_NODE_TYPE(x) != PM_SYMBOL_NODE && PM_NODE_TYPE(x) != PM_NIL_NODE &&
          PM_NODE_TYPE(x) != PM_LOCAL_VARIABLE_READ_NODE) {
        r = add(sc, ORB_REFINED_BLOCK_ARG);
        span(r, 0, x);
      }
    }
    /* lambda(&pr): MRI takes a lambda only from a literal block, which
       mruby cannot tell from a block argument (ORB_LAMBDA_BLOCK_ARG) */
    if (call->block && PM_NODE_TYPE(call->block) == PM_BLOCK_ARGUMENT_NODE &&
        call->message_loc.length == 6 && memcmp(sc->src + call->message_loc.start, "lambda", 6) == 0 &&
        (!call->receiver || (PM_NODE_TYPE(call->receiver) == PM_CONSTANT_READ_NODE &&
                             call->receiver->location.length == 6 &&
                             memcmp(sc->src + call->receiver->location.start, "Kernel", 6) == 0))) {
      const pm_node_t *x = ((const pm_block_argument_node_t *)call->block)->expression;
      if (x && PM_NODE_TYPE(x) != PM_NIL_NODE) {
        r = add(sc, ORB_LAMBDA_BLOCK_ARG);
        span(r, 0, x);
      }
    }
    break;
  }
  case PM_CLASS_NODE: case PM_MODULE_NODE: {
    /* class expr::Foo: mruby takes a nil base for no base at all (it loads
       nil for an unqualified class too); MRI raises (ORB_CLASS_BASE). A
       constant base is looked up as before. */
    const pm_node_t *cp = PM_NODE_TYPE(node) == PM_CLASS_NODE ? ((const pm_class_node_t *)node)->constant_path
                                                             : ((const pm_module_node_t *)node)->constant_path;
    if (cp && PM_NODE_TYPE(cp) == PM_CONSTANT_PATH_NODE) {
      const pm_node_t *parent = ((const pm_constant_path_node_t *)cp)->parent;
      if (parent && PM_NODE_TYPE(parent) != PM_CONSTANT_READ_NODE && PM_NODE_TYPE(parent) != PM_CONSTANT_PATH_NODE) {
        r = add(sc, ORB_CLASS_BASE);
        span(r, 0, parent);
      }
    }
    break;
  }
  case PM_X_STRING_NODE: {
    /* `cmd`, %x(cmd): MRI passes the method a frozen String
       (ORB_XSTRING_FROZEN); a heredoc's opening is left alone */
    pm_location_t o = ((const pm_x_string_node_t *)node)->opening_loc;
    if (o.length >= 1 && (sc->src[o.start] == '`' || (o.length >= 3 && sc->src[o.start] == '%'))) {
      r = add(sc, ORB_XSTRING_FROZEN);
      span(r, 0, node);
      lspan(r, 1, o);
    }
    break;
  }
  case PM_ALIAS_METHOD_NODE: {
    const pm_alias_method_node_t *a = (const pm_alias_method_node_t *)node;
    if (is_dsym(a->new_name) || is_dsym(a->old_name)) {
      r = add(sc, ORB_ALIAS_DYNAMIC);
      keep_dsym(sc, a->new_name);
      keep_dsym(sc, a->old_name);
      span(r, 0, node);
      span(r, 1, a->new_name);
      span(r, 2, a->old_name);
    }
    else if (sc->nonutf8) return PM_VISIT_SKIP; /* names stay literals (ORB_SYMBOL_ENCODING) */
    break;
  }
  case PM_UNDEF_NODE: {
    const pm_undef_node_t *u = (const pm_undef_node_t *)node;
    bool dyn = false;
    for (size_t i = 0; i < u->names.size; i++) dyn = dyn || is_dsym(u->names.nodes[i]);
    if (dyn) {
      r = add(sc, ORB_UNDEF_DYNAMIC);
      span(r, 0, node);
      for (size_t i = 0; i < u->names.size; i++) {
        orb_rec *nr = add(sc, ORB_LIST_ITEM);
        span(nr, 0, u->names.nodes[i]);
        keep_dsym(sc, u->names.nodes[i]);
      }
    }
    else if (sc->nonutf8) return PM_VISIT_SKIP; /* names stay literals (ORB_SYMBOL_ENCODING) */
    break;
  }
  case PM_SYMBOL_NODE: {
    /* MRI gives a non-ASCII symbol the source's encoding; mruby symbols have
       no encoding, so it is made by String#to_sym, which records one. Only
       :sym and :"sym": a label or a %i[] element is not an expression. */
    const pm_symbol_node_t *sym = (const pm_symbol_node_t *)node;
    if (!sc->nonutf8 || sym->opening_loc.length == 0 || sc->src[sym->opening_loc.start] != ':') break;
    if (PM_NODE_FLAG_P(node, PM_SYMBOL_FLAGS_FORCED_UTF8_ENCODING)) break;
    const uint8_t *bs = pm_string_source(&sym->unescaped);
    size_t bl = pm_string_length(&sym->unescaped);
    for (size_t j = 0; j < bl; j++) {
      if (bs[j] < 0x80) continue;
      r = add(sc, ORB_SYMBOL_ENCODING);
      span(r, 0, node);
      r->s[1] = (int32_t)sym->content_loc.start;
      r->e[1] = r->s[1] + (int32_t)sym->content_loc.length;
      break;
    }
    break;
  }
  case PM_INTERPOLATED_SYMBOL_NODE: {
    /* :"a#{x}": checked as String#to_sym (mruby's OP_INTERN takes any
       bytes); a %I[] element is checked by its array */
    const pm_interpolated_symbol_node_t *is = (const pm_interpolated_symbol_node_t *)node;
    bool kept = false;
    for (int i = 0; i < sc->nalias_dsym; i++) kept = kept || sc->alias_dsym[i] == node;
    if (!kept && is->opening_loc.length == 2 && sc->src[is->opening_loc.start] == ':' && sc->src[is->opening_loc.start + 1] == '"' &&
        is->closing_loc.length == 1) {
      r = add(sc, ORB_DSYM);
      span(r, 0, node);
    }
    break;
  }
  case PM_RESCUE_NODE: {
    const pm_rescue_node_t *rn = (const pm_rescue_node_t *)node;
    /* rescue => obj.attr / obj[k] / a&.b: mruby's code generator assigns
       the receiver instead; the exception goes through a local */
    if (rn->reference && (PM_NODE_TYPE(rn->reference) == PM_CALL_TARGET_NODE ||
                          PM_NODE_TYPE(rn->reference) == PM_INDEX_TARGET_NODE)) {
      r = add(sc, ORB_RESCUE_SAFE_NAV);
      span(r, 0, rn->reference);
    }
    break;
  }
  case PM_FOR_NODE: {
    const pm_for_node_t *f = (const pm_for_node_t *)node;
    if (safe_nav_target(f->index)) {
      r = add(sc, ORB_FOR_SAFE_NAV);
      span(r, 0, f->index);
      span(r, 1, f->collection);
      lspan(r, 2, f->do_keyword_loc);
    }
    {
      int32_t at = f->statements ? (int32_t)f->statements->base.location.start : (int32_t)f->end_keyword_loc.start;
      cpath_targets(sc, f->index, ORB_FOR_CPATH, at, at);
    }
    break;
  }
  case PM_BLOCK_NODE: case PM_LAMBDA_NODE: {
    // a block of `it`: mruby gives its parameter no name, so it is marked
    // by a hidden local for Binding#implicit_parameters (go-mrb.c)
    const pm_node_t *params;
    pm_location_t open;
    if (PM_NODE_TYPE(node) == PM_BLOCK_NODE) {
      params = ((const pm_block_node_t *)node)->parameters;
      open = ((const pm_block_node_t *)node)->opening_loc;
    } else {
      params = ((const pm_lambda_node_t *)node)->parameters;
      open = ((const pm_lambda_node_t *)node)->opening_loc;
    }
    if (params && PM_NODE_TYPE(params) == PM_IT_PARAMETERS_NODE && open.length > 0) {
      r = add(sc, ORB_IT_BLOCK);
      r->s[0] = r->e[0] = (int32_t)(open.start + open.length);
    }
    // |a, b| given one object: MRI spreads it by #to_ary, mruby only an
    // Array; a nested |(a, b)| destructures by #to_ary too (prism.go)
    if (params && PM_NODE_TYPE(params) == PM_BLOCK_PARAMETERS_NODE) {
      const pm_block_parameters_node_t *bp = (const pm_block_parameters_node_t *)params;
      const pm_parameters_node_t *pp = bp->parameters;
      int lambda = PM_NODE_TYPE(node) == PM_LAMBDA_NODE;
      int32_t body_at = lambda ? (int32_t)(open.start + open.length)
                               : (int32_t)(bp->closing_loc.start + bp->closing_loc.length);
      if (pp && (lambda ? open.length > 0 : bp->closing_loc.length > 0)) {
        int nested = 0, named_rest = 1;
        size_t n = pp->requireds.size + pp->posts.size;
        for (size_t i = 0; i < pp->requireds.size; i++) nested |= PM_NODE_TYPE(pp->requireds.nodes[i]) == PM_MULTI_TARGET_NODE;
        for (size_t i = 0; i < pp->posts.size; i++) nested |= PM_NODE_TYPE(pp->posts.nodes[i]) == PM_MULTI_TARGET_NODE;
        if (pp->rest && PM_NODE_TYPE(pp->rest) == PM_REST_PARAMETER_NODE && ((const pm_rest_parameter_node_t *)pp->rest)->name == 0)
          named_rest = 0;
        int plain = pp->optionals.size == 0 && pp->keywords.size == 0 && !pp->keyword_rest && named_rest;
        int spread = !lambda && plain && pp->requireds.size > 0 && (n >= 2 || pp->rest);
        if (spread || nested) {
          r = add(sc, ORB_BLOCK_PARAMS);
          r->s[0] = r->e[0] = body_at;
          r->flags = spread;
          for (size_t i = 0; i < pp->requireds.size; i++) {
            const pm_node_t *p = pp->requireds.nodes[i];
            orb_rec *it = add(sc, ORB_LIST_ITEM);
            span(it, 0, p);
            it->flags = PM_NODE_TYPE(p) == PM_MULTI_TARGET_NODE ? 8 : 0;
          }
          if (pp->rest) {
            orb_rec *it = add(sc, ORB_LIST_ITEM);
            if (PM_NODE_TYPE(pp->rest) == PM_IMPLICIT_REST_NODE) {
              it->flags = 3;
            } else {
              const pm_rest_parameter_node_t *rp = (const pm_rest_parameter_node_t *)pp->rest;
              lspan(it, 0, rp->name_loc);
              it->flags = 1;
            }
          }
          for (size_t i = 0; i < pp->posts.size; i++) {
            const pm_node_t *p = pp->posts.nodes[i];
            orb_rec *it = add(sc, ORB_LIST_ITEM);
            span(it, 0, p);
            it->flags = 2 | (PM_NODE_TYPE(p) == PM_MULTI_TARGET_NODE ? 8 : 0);
          }
        }
      }
    }
    break;
  }
  case PM_PRE_EXECUTION_NODE: {
    const pm_pre_execution_node_t *p = (const pm_pre_execution_node_t *)node;
    r = add(sc, ORB_BEGIN_BLOCK);
    lspan(r, 0, p->keyword_loc);
    lspan(r, 1, p->opening_loc);
    lspan(r, 2, p->closing_loc);
    r->s[3] = r->e[3] = sc->first_stmt;
    break;
  }
  case PM_FLIP_FLOP_NODE: {
    const pm_flip_flop_node_t *ff = (const pm_flip_flop_node_t *)node;
    if (ff->left && ff->right) {
      r = add(sc, ORB_FLIP_FLOP);
      r->flags = PM_NODE_FLAG_P(node, PM_RANGE_FLAGS_EXCLUDE_END) ? 1 : 0;
      if (PM_NODE_TYPE(ff->left) == PM_INTEGER_NODE) r->flags |= 2;
      if (PM_NODE_TYPE(ff->right) == PM_INTEGER_NODE) r->flags |= 4;
      /* one warning per Integer end, as MRI's */
      if (r->flags & 2) compile_warn(sc, node, "integer literal in flip-flop", 1);
      if (r->flags & 4) compile_warn(sc, node, "integer literal in flip-flop", 1);
      span(r, 0, node);
      span(r, 1, ff->left);
      span(r, 2, ff->right);
    }
    break;
  }
  case PM_CONSTANT_PATH_OR_WRITE_NODE: {
    const pm_constant_path_or_write_node_t *w = (const pm_constant_path_or_write_node_t *)node;
    cpath_write(sc, ORB_CPATH_OR_WRITE, node, w->target, w->value, w->operator_loc);
    break;
  }
  case PM_CONSTANT_PATH_AND_WRITE_NODE: {
    const pm_constant_path_and_write_node_t *w = (const pm_constant_path_and_write_node_t *)node;
    cpath_write(sc, ORB_CPATH_AND_WRITE, node, w->target, w->value, w->operator_loc);
    break;
  }
  case PM_CONSTANT_PATH_OPERATOR_WRITE_NODE: {
    const pm_constant_path_operator_write_node_t *w = (const pm_constant_path_operator_write_node_t *)node;
    cpath_write(sc, ORB_CPATH_OP_WRITE, node, w->target, w->value, w->binary_operator_loc);
    break;
  }
  case PM_ALIAS_GLOBAL_VARIABLE_NODE: {
    const pm_alias_global_variable_node_t *a = (const pm_alias_global_variable_node_t *)node;
    r = add(sc, ORB_ALIAS_GVAR);
    span(r, 0, node);
    span(r, 1, a->new_name);
    span(r, 2, a->old_name);
    break;
  }
  case PM_GLOBAL_VARIABLE_READ_NODE:
    r = add(sc, ORB_GVAR_REF);
    span(r, 0, node);
    break;
  case PM_GLOBAL_VARIABLE_WRITE_NODE:
    r = add(sc, ORB_GVAR_REF);
    lspan(r, 0, ((const pm_global_variable_write_node_t *)node)->name_loc);
    span(r, 1, node);
    span(r, 2, ((const pm_global_variable_write_node_t *)node)->value);
    break;
  case PM_GLOBAL_VARIABLE_OPERATOR_WRITE_NODE:
    r = add(sc, ORB_GVAR_REF);
    lspan(r, 0, ((const pm_global_variable_operator_write_node_t *)node)->name_loc);
    break;
  case PM_GLOBAL_VARIABLE_OR_WRITE_NODE:
    r = add(sc, ORB_GVAR_REF);
    lspan(r, 0, ((const pm_global_variable_or_write_node_t *)node)->name_loc);
    break;
  case PM_GLOBAL_VARIABLE_AND_WRITE_NODE:
    r = add(sc, ORB_GVAR_REF);
    lspan(r, 0, ((const pm_global_variable_and_write_node_t *)node)->name_loc);
    break;
  case PM_GLOBAL_VARIABLE_TARGET_NODE:
    r = add(sc, ORB_GVAR_REF);
    span(r, 0, node);
    break;
  case PM_POST_EXECUTION_NODE: {
    const pm_post_execution_node_t *p = (const pm_post_execution_node_t *)node;
    r = add(sc, ORB_END_BLOCK);
    lspan(r, 0, p->keyword_loc);
    lspan(r, 1, p->opening_loc);
    lspan(r, 2, p->closing_loc);
    break;
  }
  case PM_STRING_NODE: {
    const pm_string_node_t *sn = (const pm_string_node_t *)node;
    // %w elements have no opening; they can't take a method call
    if (sc->nonutf8 && sn->opening_loc.length > 0) {
      r = add(sc, ORB_LITERAL_ENCODING);
      span(r, 0, node);
      if (PM_NODE_FLAG_P(node, PM_STRING_FLAGS_FORCED_UTF8_ENCODING)) r->flags = 1;
      else if (PM_NODE_FLAG_P(node, PM_STRING_FLAGS_FORCED_BINARY_ENCODING)) r->flags = 2;
    }
    if (sc->frozen && PM_NODE_FLAG_P(node, PM_STRING_FLAGS_FROZEN) && sn->opening_loc.length > 0) {
      r = add(sc, ORB_FROZEN_STRING);
      span(r, 0, node);
    }
    break;
  }
  case PM_INTERPOLATED_STRING_NODE: {
    // the parts of "a" "b" or "a#{x}" are not literals of their own
    const pm_interpolated_string_node_t *is = (const pm_interpolated_string_node_t *)node;
    if (sc->nonutf8 && is->opening_loc.length > 0) {
      int has_embed = 0, has_nonascii_lit = 0;
      for (size_t i = 0; i < is->parts.size; i++) {
        const pm_node_t *pt = is->parts.nodes[i];
        if (pt->type == PM_STRING_NODE) {
          const pm_string_node_t *ps = (const pm_string_node_t *)pt;
          const uint8_t *bs = pm_string_source(&ps->unescaped);
          size_t bl = pm_string_length(&ps->unescaped);
          for (size_t j = 0; j < bl; j++) {
            if (bs[j] >= 0x80) { has_nonascii_lit = 1; break; }
          }
        } else {
          has_embed = 1;
        }
      }
      r = add(sc, ORB_LITERAL_ENCODING);
      span(r, 0, node);
      if (has_embed && !has_nonascii_lit) r->flags = 4;
    }
    if (sc->frozen && PM_NODE_FLAG_P(node, PM_INTERPOLATED_STRING_NODE_FLAGS_FROZEN) && is->opening_loc.length > 0) {
      r = add(sc, ORB_FROZEN_STRING);
      span(r, 0, node);
    }
    visit_string_parts(is, data);
    return PM_VISIT_SKIP;
  }
  // patterns take literals only: leave their strings alone
  case PM_IN_NODE:
    walk_pattern(sc, ((const pm_in_node_t *)node)->pattern);
    visit_child((const pm_node_t *)((const pm_in_node_t *)node)->statements, data);
    return PM_VISIT_SKIP;
  case PM_MATCH_PREDICATE_NODE:
    walk_pattern(sc, ((const pm_match_predicate_node_t *)node)->pattern);
    visit_child(((const pm_match_predicate_node_t *)node)->value, data);
    return PM_VISIT_SKIP;
  case PM_MATCH_REQUIRED_NODE:
    walk_pattern(sc, ((const pm_match_required_node_t *)node)->pattern);
    visit_child(((const pm_match_required_node_t *)node)->value, data);
    return PM_VISIT_SKIP;
  case PM_MULTI_WRITE_NODE: {
    // a, b = obj: MRI converts a single value with #to_ary
    const pm_node_t *v = ((const pm_multi_write_node_t *)node)->value;
    if (v && PM_NODE_TYPE(v) != PM_ARRAY_NODE && PM_NODE_TYPE(v) != PM_SPLAT_NODE) {
      r = add(sc, ORB_MASGN_VALUE);
      span(r, 0, v);
      span(r, 1, node);
      if (void_masgn_p(sc, node)) r->flags = 1;
    }
    {
      const pm_multi_write_node_t *m = (const pm_multi_write_node_t *)node;
      int32_t s1 = (int32_t)node->location.start, e1 = (int32_t)(node->location.start + node->location.length);
      int first_operand = sc->n;
      if (!masgn_operand_list(sc, &m->lefts, node) || !masgn_operands(sc, m->rest, node) ||
          !masgn_operand_list(sc, &m->rights, node)) sc->n = first_operand;
      /* (a, b), c = obj, 1: MRI converts a nested target's value with
         #to_ary, mruby does not; nested targets are assigned after, outer
         ones first, then the constant paths among them */
      for (size_t i = 0; i < m->lefts.size; i++) nested_targets(sc, m->lefts.nodes[i], s1, e1);
      for (size_t i = 0; i < m->rights.size; i++) nested_targets(sc, m->rights.nodes[i], s1, e1);
      for (size_t i = 0; i < m->lefts.size; i++) cpath_targets(sc, m->lefts.nodes[i], ORB_MASGN_CPATH, s1, e1);
      cpath_targets(sc, m->rest, ORB_MASGN_CPATH, s1, e1);
      for (size_t i = 0; i < m->rights.size; i++) cpath_targets(sc, m->rights.nodes[i], ORB_MASGN_CPATH, s1, e1);
    }
    break;
  }

  case PM_MATCH_WRITE_NODE: {
    /* /(?<name>..)/ =~ s assigns the captures to locals: mruby does that for
       a literal receiver only, so the literal stays */
    const pm_call_node_t *call = ((const pm_match_write_node_t *)node)->call;
    if (call) sc->keep_re = call->receiver;
    break;
  }
  case PM_MATCH_LAST_LINE_NODE:
    compile_warn(sc, node, "regex literal in condition", 0);
    r = add(sc, ORB_REGEXP_LAST_LINE);
    span(r, 0, node);
    /* The plain last-line node has the same literal fields as a regexp. */
    if (sc->relits) {
      r = add(sc, ORB_REGEXP_LITERAL);
      span(r, 0, node);
    }
    break;
  case PM_REGULAR_EXPRESSION_NODE:
    if (sc->regexp_ranges) {
      const pm_regular_expression_node_t *re = (const pm_regular_expression_node_t *)node;
      r = add(sc, ORB_REGEXP_RANGE);
      lspan(r, 0, re->content_loc);
      r->flags = (node->flags & PM_REGULAR_EXPRESSION_FLAGS_EXTENDED) != 0;
    }
    if (sc->relits && node != sc->keep_re) {
      r = add(sc, ORB_REGEXP_LITERAL);
      span(r, 0, node);
    }
    break;
  case PM_ARRAY_NODE: {
    // [a, k: v]: mruby's code generator drops a brace-less trailing Hash
    const pm_node_list_t *el = &((const pm_array_node_t *)node)->elements;
    anon_args(sc, el);
    {
      const pm_array_node_t *an = (const pm_array_node_t *)node;
      bool interp = false;
      for (size_t i = 0; i < el->size; i++) interp = interp || is_dsym(el->nodes[i]);
      if (interp && an->opening_loc.length == 3 && sc->src[an->opening_loc.start] == '%' && sc->src[an->opening_loc.start + 1] == 'I') {
        r = add(sc, ORB_DSYM);
        r->flags = 1;
        span(r, 0, node);
        r->s[1] = (int32_t)an->opening_loc.start;
        r->e[1] = r->s[1] + 2;
      }
    }
    if (el->size > 0 && PM_NODE_TYPE(el->nodes[el->size - 1]) == PM_KEYWORD_HASH_NODE) {
      const pm_keyword_hash_node_t *kh = (const pm_keyword_hash_node_t *)el->nodes[el->size - 1];
      r = add(sc, ORB_ARRAY_KWHASH);
      span(r, 0, el->nodes[el->size - 1]);
      /* [**h]: no element at all when h is empty, as MRI's */
      r->flags = 1;
      for (size_t i = 0; i < kh->elements.size; i++) {
        if (PM_NODE_TYPE(kh->elements.nodes[i]) != PM_ASSOC_SPLAT_NODE) r->flags = 0;
      }
    }
    break;
  }
  case PM_ASSOC_SPLAT_NODE: {
    // f(**obj), {**obj}: MRI converts obj with #to_hash (mruby wants a Hash)
    const pm_node_t *v = ((const pm_assoc_splat_node_t *)node)->value;
    if (v && PM_NODE_TYPE(v) != PM_HASH_NODE) {
      r = add(sc, ORB_KWSPLAT);
      span(r, 0, v);
    }
    break;
  }
  case PM_INTERPOLATED_MATCH_LAST_LINE_NODE:
    compile_warn(sc, node, "regex literal in condition", 0);
    r = add(sc, ORB_REGEXP_LAST_LINE);
    span(r, 0, node);
    /* fall through to the identical interpolated-literal layout */
  case PM_INTERPOLATED_REGULAR_EXPRESSION_NODE: {
    /* Keep the encodings of the interpolated strings until Regexp.compile. */
    const pm_interpolated_regular_expression_node_t *re = (const pm_interpolated_regular_expression_node_t *)node;
    pm_node_flags_t f = node->flags;
    if (f & PM_REGULAR_EXPRESSION_FLAGS_ONCE) {
      r = add(sc, ORB_REGEXP_LITERAL);
      span(r, 0, node);
    }
    char letter = 0;
    if (f & PM_REGULAR_EXPRESSION_FLAGS_EUC_JP) letter = 'e';
    else if (f & PM_REGULAR_EXPRESSION_FLAGS_ASCII_8BIT) letter = 'n';
    else if (f & PM_REGULAR_EXPRESSION_FLAGS_WINDOWS_31J) letter = 's';
    else if (f & PM_REGULAR_EXPRESSION_FLAGS_UTF_8) letter = 'u';
    r = add(sc, ORB_REGEXP_ENC);
    span(r, 0, node);
    r->flags = (unsigned char)letter;
    if (f & PM_REGULAR_EXPRESSION_FLAGS_IGNORE_CASE) r->flags |= 1 << 8;
    if (f & PM_REGULAR_EXPRESSION_FLAGS_EXTENDED) r->flags |= 2 << 8;
    if (f & PM_REGULAR_EXPRESSION_FLAGS_MULTI_LINE) r->flags |= 4 << 8;
    for (size_t i = 0; i < re->parts.size; i++) {
      const pm_node_t *part = re->parts.nodes[i];
      orb_rec *pr = add(sc, ORB_LIST_ITEM);
      span(pr, 0, part);
      pr->flags = PM_NODE_TYPE(part) == PM_STRING_NODE;
    }
    break;
  }
  case PM_ARGUMENTS_NODE:
    anon_args(sc, &((const pm_arguments_node_t *)node)->arguments);
    break;
  case PM_KEYWORD_HASH_NODE:
    anon_args(sc, &((const pm_keyword_hash_node_t *)node)->elements);
    break;
  case PM_HASH_NODE: {
    const pm_node_list_t *elements = &((const pm_hash_node_t *)node)->elements;
    anon_args(sc, elements);
    if (!sc->nonutf8) break;
    for (size_t i = 0; i < elements->size; i++) {
      const pm_node_t *elem = elements->nodes[i];
      if (PM_NODE_TYPE(elem) != PM_ASSOC_NODE) continue;
      const pm_assoc_node_t *assoc = (const pm_assoc_node_t *)elem;
      if (assoc->value && PM_NODE_TYPE(assoc->value) == PM_IMPLICIT_NODE) continue;
      const pm_node_t *key = assoc->key;
      if (PM_NODE_TYPE(key) != PM_SYMBOL_NODE) continue;
      const pm_symbol_node_t *sym = (const pm_symbol_node_t *)key;
      if (sym->opening_loc.length != 0 || sym->closing_loc.length != 1 ||
          sc->src[sym->closing_loc.start] != ':') continue;
      for (size_t j = 0; j < sym->content_loc.length; j++) {
        if ((unsigned char)sc->src[sym->content_loc.start + j] < 0x80) continue;
        r = add(sc, ORB_HASH_LABEL_ENCODING);
        span(r, 0, key);
        r->s[1] = (int32_t)sym->content_loc.start;
        r->e[1] = r->s[1] + (int32_t)sym->content_loc.length;
        break;
      }
    }
    break;
  }
  case PM_BLOCK_ARGUMENT_NODE:
    if (sc->eval && !((const pm_block_argument_node_t *)node)->expression) {
      r = add(sc, ORB_ANON_ARG);
      r->flags = 3;
      span(r, 0, node);
    }
    break;
  case PM_RANGE_NODE: {
    const pm_range_node_t *rg = (const pm_range_node_t *)node;
    if (sc->relits && static_range_end(rg->left) && static_range_end(rg->right) && (rg->left || rg->right)) {
      r = add(sc, ORB_RANGE_LITERAL);
      span(r, 0, node);
    }
    break;
  }
  case PM_CASE_NODE: {
    const pm_case_node_t *cn = (const pm_case_node_t *)node;
    if (cn->predicate) break;
    for (size_t i = 0; i < cn->conditions.size; i++) {
      const pm_node_t *w = cn->conditions.nodes[i];
      if (PM_NODE_TYPE(w) != PM_WHEN_NODE) continue;
      const pm_node_list_t *cl = &((const pm_when_node_t *)w)->conditions;
      for (size_t j = 0; j < cl->size; j++) {
        if (PM_NODE_TYPE(cl->nodes[j]) == PM_SPLAT_NODE && ((const pm_splat_node_t *)cl->nodes[j])->expression) {
          r = add(sc, ORB_WHEN_SPLAT);
          span(r, 0, cl->nodes[j]);
        }
      }
    }
    break;
  }
  case PM_CASE_MATCH_NODE: {
    // case/in without else: MRI's NoMatchingPatternError names the subject
    const pm_case_match_node_t *cm = (const pm_case_match_node_t *)node;
    if (!cm->else_clause && cm->predicate) {
      r = add(sc, ORB_CASE_IN);
      span(r, 0, cm->predicate);
      r->s[1] = r->e[1] = (int32_t)cm->end_keyword_loc.start;
      /* one clause, a Hash pattern: a missing key is a NoMatchingPatternKeyError */
      if (cm->conditions.size == 1 && PM_NODE_TYPE(cm->conditions.nodes[0]) == PM_IN_NODE) {
        const pm_node_t *pat = ((const pm_in_node_t *)cm->conditions.nodes[0])->pattern;
        if (pat && PM_NODE_TYPE(pat) == PM_HASH_PATTERN_NODE && !((const pm_hash_pattern_node_t *)pat)->constant) {
          const pm_hash_pattern_node_t *h = (const pm_hash_pattern_node_t *)pat;
          r->flags = 1;
          for (size_t i = 0; i < h->elements.size; i++) {
            const pm_node_t *e = h->elements.nodes[i];
            if (PM_NODE_TYPE(e) != PM_ASSOC_NODE) continue;
            orb_rec *k = add(sc, ORB_CASE_IN_KEY);
            span(k, 0, ((const pm_assoc_node_t *)e)->key);
            k->s[1] = k->e[1] = (int32_t)cm->end_keyword_loc.start;
          }
        }
      }
    }
    break;
  }
  case PM_SOURCE_ENCODING_NODE:
    r = add(sc, ORB_SOURCE_ENCODING);
    span(r, 0, node);
    break;
  case PM_INTEGER_NODE:
    if (node->location.length > 255) {
      r = add(sc, ORB_BIG_INTEGER);
      span(r, 0, node);
    }
    break;
  default:
    break;
  }
  return PM_VISIT_DESCEND;
}

/* The offset of the data after a script's __END__ line (Prism's data_loc,
   past that line), or -1 without one */
long
_oruby_prism_data_offset(const char *src, size_t len)
{
  static mrb_state *data_mrb = NULL;
  if (!data_mrb) data_mrb = mrb_open_core();
  void *cc = mrc_ccontext_new(data_mrb);
  pm_arena_t *arena = pm_arena_new();
  pm_parser_t *parser = pm_parser_new(arena, (const uint8_t *)src, len, NULL);
  pm_parse(parser);
  const pm_location_t *d = pm_parser_data_loc(parser);
  long off = -1;
  if (d && d->length > 0) {
    size_t p = (size_t)d->start + 7; /* __END__ */
    if (p < len && src[p] == '\r') p++;
    if (p < len && src[p] == '\n') p++;
    off = (long)p;
  }
  pm_parser_free(parser);
  pm_arena_free(arena);
  mrc_ccontext_free(cc);
  return off;
}

typedef struct {
  orb_rec *recs;
  int count;
  char *msgs;
} orb_scan_out;

static void
orb_scan_tree(pm_parser_t *parser, const pm_node_t *root, const char *src, size_t len, int errors,
              const orb_scan_opts *opts, char *encname, size_t encname_len, int collect_msgs, orb_scan_out *out)
{
  orb_scan sc = {0};
  const char *en = pm_parser_encoding_name(parser);
  if (encname && encname_len > 0) {
    strncpy(encname, en ? en : "", encname_len - 1);
    encname[encname_len - 1] = 0;
  }
  int8_t fsl = pm_parser_frozen_string_literal(parser);
  if (fsl > 0) {
    sc.frozen = true;
  } else if (fsl < 0) {
    sc.frozen = false;
  } else {
    sc.frozen = opts && opts->frozen > 0;
  }
  sc.relits = !(opts && opts->no_regexp_literals);
  sc.regexp_ranges = opts && opts->check_regexp_ranges;
  sc.eval = opts && opts->no_regexp_literals;
  sc.src = src;
  sc.nonutf8 = en && strcmp(en, "UTF-8") != 0;
  sc.first_stmt = -1;
  sc.has_using = has_bytes(src, len, "using", 5);
  if (root && PM_NODE_TYPE(root) == PM_PROGRAM_NODE) {
    const pm_statements_node_t *st = ((const pm_program_node_t *)root)->statements;
    if (st && st->body.size > 0) sc.first_stmt = (int32_t)st->body.nodes[0]->location.start;
  }
  if (root && errors == 0) pm_visit_node(root, visit, &sc);
  if (root && errors == 0 && !sc.eval) pm_visit_node(root, toplevel_return_visit, &sc);
  if (root && errors == 0 &&
      (sc.eval ? has_bytes(src, len, "yield", 5)
               : (has_bytes(src, len, "super", 5) || has_bytes(src, len, "END", 3) || has_bytes(src, len, "return", 6))))
    pm_visit_node(root, scope_visit, &sc);
  /* the parse warnings MRI prints (mruby's compiler prints none), for
     prism.go to have the program print them as it starts: their texts in
     msgs, NUL separated, one ORB_PARSE_WARN each */
  out->msgs = NULL;
  if (collect_msgs && root && errors == 0 && PM_NODE_TYPE(root) == PM_PROGRAM_NODE) {
    const pm_statements_node_t *st = ((const pm_program_node_t *)root)->statements;
    int32_t first = (st && st->body.size > 0) ? (int32_t)st->body.nodes[0]->location.start : -1;
    size_t mlen = 0;
    char *mbuf = NULL;
    for (const pm_diagnostic_t *w = pm_parser_warnings_first(parser); w && first >= 0; w = pm_diagnostic_next(w)) {
      const char *ty = pm_diagnostic_type(w);
      int verbose;
      if (strcmp(ty, "duplicated_hash_key") == 0) verbose = 0;
      else if (strcmp(ty, "invalid_numbered_reference") == 0) verbose = 0;
      else if (strcmp(ty, "duplicated_when_clause") == 0) verbose = 1;
      else if (strcmp(ty, "void_statement") == 0) verbose = 1;
      else if (strcmp(ty, "ignored_frozen_string_literal") == 0) verbose = 1;
      else continue;
      const char *m = pm_diagnostic_message(w);
      size_t ml = strlen(m);
      char *nb = (char *)realloc(mbuf, mlen + ml + 1);
      if (!nb) break;
      mbuf = nb;
      memcpy(mbuf + mlen, m, ml + 1);
      mlen += ml + 1;
      orb_rec *r = add(&sc, ORB_PARSE_WARN);
      if (!r) break;
      r->s[0] = r->e[0] = first;
      pm_location_t loc = pm_diagnostic_location(w);
      r->s[1] = (int32_t)loc.start;
      r->e[1] = (int32_t)(loc.start + loc.length);
      r->flags = verbose;
    }
    for (int i = 0; i < sc.nxw && first >= 0; i++) {
      const char *m = sc.xw[i].msg;
      size_t ml = strlen(m);
      char *nb = (char *)realloc(mbuf, mlen + ml + 1);
      if (!nb) break;
      mbuf = nb;
      memcpy(mbuf + mlen, m, ml + 1);
      mlen += ml + 1;
      orb_rec *r = add(&sc, ORB_PARSE_WARN);
      if (!r) break;
      r->s[0] = r->e[0] = first;
      r->s[1] = sc.xw[i].s;
      r->e[1] = sc.xw[i].e;
      r->flags = sc.xw[i].verbose;
    }
    out->msgs = mbuf;
  }
  free(sc.void_masgn);
  out->recs = sc.recs;
  out->count = sc.n;
}

orb_rec *
_oruby_prism_scan(mrb_state *mrb, const char *src, size_t len, const orb_scan_opts *opts, int *count, int *errors, char *encname, size_t encname_len, char **msgs)
{
  static mrb_state *scan_mrb = NULL; // allocator state when no mrb is given
  if (!mrb) {
    if (!scan_mrb) scan_mrb = mrb_open_core();
    mrb = scan_mrb;
  }
  mrc_ccontext *cc = mrc_ccontext_new(mrb);
  pm_arena_t *arena = pm_arena_new();
  pm_options_t *options = NULL;
  mrb_bool eval_src = opts && opts->no_regexp_literals;
  if (opts && (opts->frozen >= 0 || (opts->encoding && opts->encoding[0]) || eval_src)) {
    options = pm_options_new();
    if (opts->frozen >= 0) pm_options_frozen_string_literal_set(options, opts->frozen != 0);
    if (opts->encoding && opts->encoding[0]) pm_options_encoding_set(options, opts->encoding);
    if (eval_src) {
      /* eval'd code may forward the method's anonymous parameters (*, **,
         &, ...): parsed as in such a method, rewritten (ORB_ANON_ARG) */
      pm_options_scopes_init(options, 1);
      pm_options_scope_t *scope = pm_options_scope_mut(options, 0);
      pm_options_scope_init(scope, 0);
      pm_options_scope_forwarding_set(scope, PM_OPTIONS_SCOPE_FORWARDING_POSITIONALS | PM_OPTIONS_SCOPE_FORWARDING_KEYWORDS |
                                             PM_OPTIONS_SCOPE_FORWARDING_BLOCK | PM_OPTIONS_SCOPE_FORWARDING_ALL);
    }
  }
  pm_parser_t *parser = pm_parser_new(arena, (const uint8_t *)src, len, options);
  pm_node_t *root = pm_parse(parser);
  *errors = (int)pm_parser_errors_size(parser);
  orb_scan_out out = {0};
  orb_scan_tree(parser, root, src, len, *errors, opts, encname, encname_len, msgs != NULL, &out);
  if (msgs) *msgs = out.msgs;
  pm_parser_free(parser);
  pm_arena_free(arena);
  if (options) pm_options_free(options);
  mrc_ccontext_free(cc);
  *count = out.count;
  return out.recs;
}

static _Atomic uint64_t orb_hook_calls;
static _Atomic uint64_t orb_hook_aborts;

typedef struct {
  const char *src;
  size_t len;
  const orb_scan_opts *opts;
  char *encname;
  size_t encname_len;
  int aborted;
  orb_scan_out out;
} orb_hook_data;

static mrc_bool
orb_ast_hook(mrc_ccontext *c, const mrc_node *root, void *user_data)
{
  orb_hook_data *ud = (orb_hook_data *)user_data;
  atomic_fetch_add(&orb_hook_calls, 1);
  orb_scan_tree(c->p, (const pm_node_t *)root, ud->src, ud->len, 0,
                ud->opts, ud->encname, ud->encname_len, 1, &ud->out);
  if (ud->out.count == 0) {
    free(ud->out.recs);
    free(ud->out.msgs);
    ud->out.recs = NULL;
    ud->out.msgs = NULL;
    return TRUE;
  }
  ud->aborted = 1;
  atomic_fetch_add(&orb_hook_aborts, 1);
  return FALSE;
}

void
_oruby_parse_nstring_scan(mrb_state *mrb, const char *src, size_t len, mrb_ccontext *cxt,
                           const orb_scan_opts *opts, struct mrb_parser_state **out_parser,
                           int *aborted, orb_rec **out_recs, int *count,
                           char *encname, size_t encname_len, char **msgs)
{
  orb_hook_data ud = { src, len, opts, encname, encname_len, 0, {0} };
  if (encname && encname_len > 0) encname[0] = 0;
  struct mrb_parser_state *p = oruby_parse_nstring_hook(mrb, src, len, cxt, orb_ast_hook, &ud);
  if (ud.aborted && p) {
    mrb_parser_free(p);
    *out_parser = NULL;
    *aborted = 1;
    *out_recs = ud.out.recs;
    *count = ud.out.count;
    if (msgs) *msgs = ud.out.msgs;
    else free(ud.out.msgs);
    return;
  }
  if (ud.out.recs) free(ud.out.recs);
  if (ud.out.msgs) free(ud.out.msgs);
  *out_parser = p;
  *aborted = 0;
  *out_recs = NULL;
  *count = 0;
  if (msgs) *msgs = NULL;
}

void
_oruby_prism_hook_stats(uint64_t *calls, uint64_t *aborts)
{
  if (calls) *calls = atomic_load(&orb_hook_calls);
  if (aborts) *aborts = atomic_load(&orb_hook_aborts);
}
