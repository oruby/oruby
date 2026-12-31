/*
** go-aot.h - runtime support for ORuby AOT compiled code (compiler/)
**
** Compiled Ruby methods run as Go functions behind C function trampolines.
** A C-level raise (longjmp) must never cross Go frames, so every mruby API
** that can raise is called from here under mrb_protect_error(), which also
** pops call frames left by the unwinding. On error the pending exception
** stays in mrb->exc and the Go side checks for it.
*/

#ifndef GOAOT_H
#define GOAOT_H

#include "oruby-vm-compat.h"
#include "go-mrb.h"

/* Bodies below run under _aot_protect(); AOT_PROTECT only marks raising code */
#define AOT_PROTECT(expr) do { expr; } while (0)

/* Run body under mrb_protect_error, keep exception pending in mrb->exc */
static mrb_value
_aot_protect(mrb_state *mrb, mrb_protect_error_func *body, void *ud)
{
  mrb_bool err = FALSE;
  mrb_value r = mrb_protect_error(mrb, body, ud, &err);
  if (err) {
    mrb->exc = mrb_obj_ptr(r);
    return mrb_nil_value();
  }
  return r;
}

/* class.c (scripts/mruby_vm_compat.rb, bop_extra_slots): record the core
   operators now in force as the builtins of the extra bop_redefined slots */
void orb_bop_x_arm(mrb_state *mrb);

int _orb_vm_hooked(mrb_state *mrb);
void _orb_vm_poll(mrb_state *mrb);

static mrb_value
_aot_poll_body(mrb_state *mrb, void *ud)
{
  (void)ud;
  __atomic_store_n(&((struct oruby_mrb_state*)mrb)->vm_poll_pending, 0, __ATOMIC_RELAXED);
  _orb_vm_poll(mrb);
  return mrb_nil_value();
}

/* Poll pending signals, timeouts, thread interrupts and preemption ticks */
static void
_aot_poll(mrb_state *mrb)
{
  _aot_protect(mrb, _aot_poll_body, NULL);
}

enum {
  AOT_OP_CONST_GET = 1,   /* a::sym (with ancestors, const_missing) */
  AOT_OP_CONST_SET,       /* a::sym = b */
  AOT_OP_CV_GET,          /* class variable sym of module a */
  AOT_OP_CV_SET,          /* class variable sym of module a = b */
  AOT_OP_IV_SET,          /* a.@sym = b */
  AOT_OP_DEFINE_CLASS,    /* class a::sym < b */
  AOT_OP_DEFINE_MODULE,   /* module a::sym */
  AOT_OP_SINGLETON_CLASS, /* a.singleton_class */
  AOT_OP_ARY_CAT,         /* OP_ARYCAT semantics, returns new a */
  AOT_OP_ARY_PUSH,        /* a << b */
  AOT_OP_ARY_SPLAT,       /* [*a] */
  AOT_OP_ARY_SET,         /* a[c] = b (c is integer) */
  AOT_OP_HASH_SET,        /* a[b] = c */
  AOT_OP_HASH_GET,        /* a[b] */
  AOT_OP_HASH_CAT,        /* a.merge!(b) */
  AOT_OP_STR_CAT,         /* a << b (b converted with to_s) */
  AOT_OP_RANGE_NEW,       /* a..b / a...b (c true for exclusive) */
  AOT_OP_INTERN,          /* a.to_sym (a must be String) */
  AOT_OP_ALIAS,           /* alias in module a: sym (new) = b (old symbol) */
  AOT_OP_UNDEF,           /* undef sym in module a */
  AOT_OP_TO_PROC,         /* block argument conversion */
  AOT_OP_RESCUE_P,        /* a.is_a?(b), TypeError unless b is a class/module */
  AOT_OP_GV_SET,          /* $sym = a */
  AOT_OP_ARGNUM_ERROR,    /* raise ArgumentError (given a, expected b..c) */
  AOT_OP_RAISE,           /* raise exception object a */
  AOT_OP_YIELD,           /* call block a with args from array b */
  AOT_OP_METHOD_ADDED,    /* a.method_added(sym) */
  AOT_OP_NOMATCH,         /* raise NoMatchingPatternError */
  AOT_OP_LOCALJUMP,       /* raise LocalJumpError with message from string a */
  AOT_OP_HASH_DUP,        /* a.dup for keyword hashes */
  AOT_OP_KARG,            /* kdict a: fetch and delete key sym, raise if missing */
  AOT_OP_KEYEND,          /* kdict a: raise if any key left */
  AOT_OP_ENSURE_ARY,      /* raise TypeError unless a is an Array */
  AOT_OP_ENSURE_HASH,     /* raise TypeError unless a is a Hash */
  AOT_OP_ENSURE_STR,      /* raise TypeError unless a is a String */
  AOT_OP_NOBLOCK_ERROR,   /* raise ArgumentError, "no block accepted" */
  AOT_OP_CONST_GET_VM,    /* bare constant lookup in ancestors of a (incl. Object) */
};

/* defined?(Const) ancestor part: like _aot_const_get_vm without raising */
static mrb_bool
_aot_const_defined_vm(mrb_state *mrb, mrb_value mod, mrb_sym sym)
{
  struct RClass *base = mrb_class_ptr(mod);
  for (struct RClass *c = base; c; c = c->super) {
    struct RClass *ivc = (c->tt == MRB_TT_ICLASS) ? c->c : c;
    if (!MRB_FLAG_TEST(c, MRB_FL_CLASS_IS_PREPENDED) && mrb_const_defined_at(mrb, mrb_obj_value(ivc), sym)) {
      return TRUE;
    }
  }
  return mrb_const_defined_at(mrb, mrb_obj_value(mrb->object_class), sym);
}

/* defined?(super) for method mid found in target class tc */
static mrb_bool
_aot_super_defined(mrb_state *mrb, struct RClass *tc, mrb_sym mid)
{
  if (tc == NULL || mid == 0 || tc->super == NULL) return FALSE;
  struct RClass *c = tc->super;
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  return !MRB_METHOD_UNDEF_P(m);
}

/* Does self's method mid come from Kernel (module_function copies on its
   singleton included)? A compiled bare require/load call is only the loader's
   when it does: a class may define its own #require (ActionController::Parameters) */
static mrb_bool
_aot_method_is_kernel(mrb_state *mrb, mrb_value self, mrb_sym mid)
{
  struct RClass *c = mrb_class(mrb, self);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  if (MRB_METHOD_UNDEF_P(m)) return FALSE;
  return c == mrb->kernel_module || (c->tt == MRB_TT_ICLASS && c->c == mrb->kernel_module);
}

/* Ancestor part of OP_GETCONST lookup (lexical scope is searched in Go) */
static mrb_value
_aot_const_get_vm(mrb_state *mrb, mrb_value mod, mrb_sym sym)
{
  struct RClass *base = mrb_class_ptr(mod);
  struct RClass *c = base;

  while (c) {
    struct RClass *ivc = (c->tt == MRB_TT_ICLASS) ? c->c : c;
    if (!MRB_FLAG_TEST(c, MRB_FL_CLASS_IS_PREPENDED) &&
        mrb_const_defined_at(mrb, mrb_obj_value(ivc), sym)) {
      return mrb_const_get(mrb, mrb_obj_value(ivc), sym);
    }
    c = c->super;
  }
  if (base->tt == MRB_TT_MODULE || base->tt == MRB_TT_SCLASS) {
    mrb_value obj = mrb_obj_value(mrb->object_class);
    if (mrb_const_defined_at(mrb, obj, sym)) {
      return mrb_const_get(mrb, obj, sym);
    }
  }
  return mrb_funcall_id(mrb, mod, MRB_SYM(const_missing), 1, mrb_symbol_value(sym));
}

static mrb_value
_aot_op_impl(mrb_state *mrb, int op, mrb_value a, mrb_value b, mrb_value c, mrb_sym sym)
{
  mrb_value result = mrb_nil_value();

  switch (op) {
  case AOT_OP_CONST_GET:
    AOT_PROTECT(result = mrb_const_get(mrb, a, sym));
    break;
  case AOT_OP_CONST_GET_VM:
    AOT_PROTECT(result = _aot_const_get_vm(mrb, a, sym));
    break;
  case AOT_OP_CONST_SET:
    AOT_PROTECT(mrb_const_set(mrb, a, sym, b); result = b);
    break;
  case AOT_OP_CV_GET:
    AOT_PROTECT(result = mrb_mod_cv_get(mrb, mrb_class_ptr(a), sym));
    break;
  case AOT_OP_CV_SET:
    AOT_PROTECT(mrb_mod_cv_set(mrb, mrb_class_ptr(a), sym, b); result = b);
    break;
  case AOT_OP_IV_SET:
    AOT_PROTECT(mrb_iv_set(mrb, a, sym, b); result = b);
    break;
  case AOT_OP_DEFINE_CLASS:
    AOT_PROTECT(result = mrb_obj_value(mrb_vm_define_class(mrb, a, b, sym)));
    break;
  case AOT_OP_DEFINE_MODULE:
    AOT_PROTECT(result = mrb_obj_value(mrb_vm_define_module(mrb, a, sym)));
    break;
  case AOT_OP_SINGLETON_CLASS:
    AOT_PROTECT(result = mrb_singleton_class(mrb, a));
    break;
  case AOT_OP_ARY_CAT:
    AOT_PROTECT(
      if (mrb_nil_p(a)) {
        result = mrb_ary_splat(mrb, b);
      }
      else {
        mrb_value splat = mrb_array_p(b) ? b : mrb_ary_splat(mrb, b);
        mrb_ensure_array_type(mrb, a);
        mrb_ary_concat(mrb, a, splat);
        result = a;
      }
    );
    break;
  case AOT_OP_ARY_PUSH:
    AOT_PROTECT(mrb_ensure_array_type(mrb, a); mrb_ary_push(mrb, a, b); result = a);
    break;
  case AOT_OP_ARY_SPLAT:
    AOT_PROTECT(result = mrb_ary_splat(mrb, a));
    break;
  case AOT_OP_ARY_SET:
    AOT_PROTECT(mrb_ary_set(mrb, a, mrb_integer(c), b); result = b);
    break;
  case AOT_OP_HASH_SET:
    AOT_PROTECT(mrb_ensure_hash_type(mrb, a); mrb_hash_set(mrb, a, b, c); result = c);
    break;
  case AOT_OP_HASH_GET:
    AOT_PROTECT(result = mrb_hash_get(mrb, a, b));
    break;
  case AOT_OP_HASH_CAT:
    AOT_PROTECT(mrb_ensure_hash_type(mrb, a); oruby_hash_splat(mrb, a, b); result = a);
    break;
  case AOT_OP_STR_CAT:
    AOT_PROTECT(mrb_ensure_string_type(mrb, a); mrb_str_concat(mrb, a, b); result = a);
    break;
  case AOT_OP_RANGE_NEW:
    AOT_PROTECT(result = mrb_range_new(mrb, a, b, mrb_test(c)));
    break;
  case AOT_OP_INTERN:
    AOT_PROTECT(mrb_ensure_string_type(mrb, a); result = mrb_symbol_value(mrb_intern_str(mrb, a)));
    break;
  case AOT_OP_ALIAS:
    AOT_PROTECT(
      mrb_alias_method(mrb, mrb_class_ptr(a), sym, mrb_symbol(b));
      mrb_method_added(mrb, mrb_class_ptr(a), sym);
    );
    break;
  case AOT_OP_UNDEF:
    AOT_PROTECT(mrb_undef_method_id(mrb, mrb_class_ptr(a), sym));
    break;
  case AOT_OP_TO_PROC:
    if (mrb_nil_p(a) || mrb_proc_p(a)) return a;
    AOT_PROTECT(result = mrb_type_convert(mrb, a, MRB_TT_PROC, MRB_SYM(to_proc)));
    break;
  case AOT_OP_RESCUE_P:
    AOT_PROTECT(
      switch (mrb_type(b)) {
      case MRB_TT_CLASS:
      case MRB_TT_MODULE:
      case MRB_TT_SCLASS:
        break;
      default:
        mrb_raise(mrb, E_TYPE_ERROR, "class or module required for rescue clause");
      }
      if (mrb_func_basic_p(mrb, b, MRB_OPSYM(eqq), mrb_mod_eqq)) {
        result = mrb_bool_value(mrb_obj_is_kind_of(mrb, a, mrb_class_ptr(b)));
      }
      else {
        /* a class or module with a === of its own picks what it rescues */
        result = mrb_bool_value(mrb_test(mrb_funcall_argv(mrb, b, MRB_OPSYM(eqq), 1, &a)));
      }
    );
    break;
  case AOT_OP_GV_SET:
    AOT_PROTECT(mrb_gv_set(mrb, sym, a); result = a);
    break;
  case AOT_OP_ARGNUM_ERROR:
    AOT_PROTECT(mrb_argnum_error(mrb, mrb_integer(a), (int)mrb_integer(b), (int)mrb_integer(c)));
    break;
  case AOT_OP_RAISE:
    if (mrb_nil_p(a)) mrb->exc = NULL; else mrb->exc = mrb_obj_ptr(a);
    return mrb_nil_value();
  case AOT_OP_YIELD:
    AOT_PROTECT(result = mrb_yield_argv(mrb, a, RARRAY_LEN(b), RARRAY_PTR(b)));
    break;
  case AOT_OP_METHOD_ADDED:
    AOT_PROTECT(mrb_method_added(mrb, mrb_class_ptr(a), sym));
    break;
  case AOT_OP_NOMATCH:
    AOT_PROTECT(mrb_raise(mrb, mrb_exc_get_id(mrb, MRB_ERROR_SYM(NoMatchingPatternError)), "pattern not matched"));
    break;
  case AOT_OP_LOCALJUMP:
    AOT_PROTECT(mrb_raise(mrb, E_LOCALJUMP_ERROR, RSTRING_PTR(a)));
    break;
  case AOT_OP_HASH_DUP:
    AOT_PROTECT(result = mrb_hash_dup(mrb, a));
    break;
  case AOT_OP_KARG:
    AOT_PROTECT(
      mrb_value k = mrb_symbol_value(sym);
      if (!mrb_hash_p(a) || !mrb_hash_key_p(mrb, a, k)) {
        mrb_raisef(mrb, E_ARGUMENT_ERROR, "missing keyword: %v", mrb_inspect(mrb, k));
      }
      result = mrb_hash_delete_key(mrb, a, k);
    );
    break;
  case AOT_OP_KEYEND:
    AOT_PROTECT(
      if (mrb_hash_p(a) && !mrb_hash_empty_p(mrb, a)) {
        /* MRI names every unknown keyword, as Kernel#inspect shows them */
        mrb_value keys = mrb_hash_keys(mrb, a);
        mrb_value msg = mrb_str_new_cstr(mrb, RARRAY_LEN(keys) > 1 ? "unknown keywords: " : "unknown keyword: ");
        for (mrb_int ki = 0; ki < RARRAY_LEN(keys); ki++) {
          if (ki) mrb_str_cat_lit(mrb, msg, ", ");
          mrb_str_cat_str(mrb, msg, mrb_inspect(mrb, RARRAY_PTR(keys)[ki]));
        }
        mrb_raise(mrb, E_ARGUMENT_ERROR, RSTRING_CSTR(mrb, msg));
      }
    );
    break;
  case AOT_OP_ENSURE_ARY:
    AOT_PROTECT(mrb_ensure_array_type(mrb, a); result = a);
    break;
  case AOT_OP_ENSURE_HASH:
    AOT_PROTECT(mrb_ensure_hash_type(mrb, a); result = a);
    break;
  case AOT_OP_ENSURE_STR:
    AOT_PROTECT(mrb_ensure_string_type(mrb, a); result = a);
    break;
  case AOT_OP_NOBLOCK_ERROR:
    AOT_PROTECT(mrb_raise(mrb, E_ARGUMENT_ERROR, "no block accepted"));
    break;
  default:
    break;
  }
  return result;
}

struct aot_op_args {
  int op;
  mrb_value a, b, c;
  mrb_sym sym;
};

static mrb_value
_aot_op_body(mrb_state *mrb, void *ud)
{
  struct aot_op_args *x = (struct aot_op_args*)ud;
  return _aot_op_impl(mrb, x->op, x->a, x->b, x->c, x->sym);
}

static mrb_value
_aot_op(mrb_state *mrb, int op, mrb_value a, mrb_value b, mrb_value c, mrb_sym sym)
{
  switch (op) {
  case AOT_OP_RAISE:
    if (mrb_nil_p(a)) mrb->exc = NULL; else mrb->exc = mrb_obj_ptr(a);
    return mrb_nil_value();
  case AOT_OP_TO_PROC:
    if (mrb_nil_p(a) || mrb_proc_p(a)) return a;
    break;
  }
  struct aot_op_args x = { op, a, b, c, sym };
  return _aot_protect(mrb, _aot_op_body, &x);
}

struct aot_hash_pairs {
  mrb_value hash;
  const mrb_value *kv;
  mrb_int pairs;
  mrb_bool create;
};

static mrb_value
_aot_hash_pairs_body(mrb_state *mrb, void *ud)
{
  struct aot_hash_pairs *x = (struct aot_hash_pairs*)ud;
  mrb_value hash = x->hash;
  if (x->create) hash = mrb_hash_new_capa(mrb, x->pairs);
  else {
    mrb_ensure_hash_type(mrb, hash);
    if (mrb_unlikely(mrb_hash_ptr(hash)->flags & ORUBY_HASH_NOT_PLAIN))
      oruby_hash_plain(mrb, hash);
  }
  for (mrb_int i = 0; i < x->pairs; i++) {
    mrb_hash_set(mrb, hash, x->kv[2*i], x->kv[2*i+1]);
  }
  return hash;
}

static mrb_value
_aot_hash_pairs(mrb_state *mrb, mrb_value hash, const mrb_value *kv, mrb_int pairs, mrb_bool create)
{
  struct aot_hash_pairs x = { hash, kv, pairs, create };
  return _aot_protect(mrb, _aot_hash_pairs_body, &x);
}

/* Protected method call. Error is reported through mrb->exc. */
struct aot_call_args {
  mrb_value self;
  mrb_sym mid;
  mrb_int argc;
  const mrb_value *argv;
  mrb_value blk;
};

static mrb_value
_aot_funcall_body(mrb_state *mrb, void *ud)
{
  struct aot_call_args *x = (struct aot_call_args*)ud;
  mrb_value blk = x->blk;
  if (!mrb_nil_p(blk) && !mrb_proc_p(blk)) {
    blk = mrb_type_convert(mrb, blk, MRB_TT_PROC, MRB_SYM(to_proc));
  }
  return mrb_funcall_with_block(mrb, x->self, x->mid, x->argc, x->argv, blk);
}

static mrb_value
_aot_funcall(mrb_state *mrb, mrb_value self, mrb_sym mid, mrb_int argc, const mrb_value *argv, mrb_value blk)
{
  struct aot_call_args x = { self, mid, argc, argv, blk };
  return _aot_protect(mrb, _aot_funcall_body, &x);
}

static mrb_value
_aot_yield_body(mrb_state *mrb, void *ud)
{
  struct aot_call_args *x = (struct aot_call_args*)ud;
  return mrb_yield_argv(mrb, x->self, x->argc, x->argv);
}

/* Protected block call */
static mrb_value
_aot_yield(mrb_state *mrb, mrb_value blk, mrb_int argc, const mrb_value *argv)
{
  struct aot_call_args x = { blk, 0, argc, argv, mrb_nil_value() };
  return _aot_protect(mrb, _aot_yield_body, &x);
}

/* Visibility check for explicit receiver calls (recv.foo). */
struct aot_vis_args {
  mrb_value self, recv;
  mrb_sym mid;
  mrb_int argc;
  const mrb_value *argv;
};

static mrb_value
_aot_check_visibility_body(mrb_state *mrb, void *ud)
{
  struct aot_vis_args *x = (struct aot_vis_args*)ud;
  struct RClass *c = mrb_class(mrb, x->recv);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, x->mid);
  if (MRB_METHOD_UNDEF_P(m)) return mrb_true_value(); /* method_missing handles it */
  if (m.flags & MRB_METHOD_PRIVATE_FL) {
    mrb_value args = mrb_ary_new_from_values(mrb, x->argc, x->argv);
    mrb_no_method_error(mrb, x->mid, args, "private method '%n' called for %T", x->mid, x->recv);
  }
  if ((m.flags & MRB_METHOD_PROTECTED_FL) && !mrb_obj_is_kind_of(mrb, x->self, c)) {
    mrb_value args = mrb_ary_new_from_values(mrb, x->argc, x->argv);
    mrb_no_method_error(mrb, x->mid, args, "protected method '%n' called for %T", x->mid, x->recv);
  }
  return mrb_true_value();
}

static mrb_bool
_aot_check_visibility(mrb_state *mrb, mrb_value self, mrb_value recv, mrb_sym mid, mrb_int argc, const mrb_value *argv)
{
  /* fast path: public method */
  struct RClass *c = mrb_class(mrb, recv);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  if (MRB_METHOD_UNDEF_P(m) || !(m.flags & (MRB_METHOD_PRIVATE_FL|MRB_METHOD_PROTECTED_FL))) return TRUE;
  struct aot_vis_args x = { self, recv, mid, argc, argv };
  _aot_protect(mrb, _aot_check_visibility_body, &x);
  return mrb->exc == NULL;
}

/* Fused visibility check + protected funcall in a single cgo crossing. */
static mrb_value
_aot_funcall_public(mrb_state *mrb, mrb_value self, mrb_value recv, mrb_sym mid, mrb_int argc, const mrb_value *argv, mrb_value blk)
{
  struct RClass *c = mrb_class(mrb, recv);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  if (!MRB_METHOD_UNDEF_P(m) && (m.flags & (MRB_METHOD_PRIVATE_FL|MRB_METHOD_PROTECTED_FL))) {
    /* A call that breaks the method's visibility is a call of method_missing: the
       default one raises the NoMethodError, a class's own one answers it. */
    mrb_bool violation = (m.flags & MRB_METHOD_PRIVATE_FL) || !mrb_obj_is_kind_of(mrb, self, c);
    if (violation) {
      struct RClass *mc = mrb_class(mrb, recv);
      mrb_method_t mm = mrb_method_search_vm(mrb, &mc, MRB_SYM(method_missing));
      if (!MRB_METHOD_UNDEF_P(mm) && mc != mrb->object_class->super) {
        mrb_value mm_args = mrb_ary_new_capa(mrb, argc + 1);
        mrb_ary_push(mrb, mm_args, mrb_symbol_value(mid));
        for (mrb_int i = 0; i < argc; i++) mrb_ary_push(mrb, mm_args, argv[i]);
        struct aot_call_args mx = { recv, MRB_SYM(method_missing), argc + 1, RARRAY_PTR(mm_args), blk };
        return _aot_protect(mrb, _aot_funcall_body, &mx);
      }
    }
    struct aot_vis_args vx = { self, recv, mid, argc, argv };
    _aot_protect(mrb, _aot_check_visibility_body, &vx);
    if (mrb->exc != NULL) return mrb_nil_value();
  }
  struct aot_call_args cx = { recv, mid, argc, argv, blk };
  return _aot_protect(mrb, _aot_funcall_body, &cx);
}

/*
** __aot_dispatch__(mode, mid, tc, *args, [kdict], &blk)
**
** Re-dispatches a call from inside a C frame, which lets compiled code
** pass keyword arguments (mode & 2) and call super methods (mode & 1)
** starting the method search above target class tc.
*/
static mrb_value
_aot_dispatch_cfunc(mrb_state *mrb, mrb_value self)
{
  mrb_callinfo *ci = mrb->c->ci;
  mrb_int n = ci->n;
  mrb_value *argv;
  mrb_int argc;
  mrb_value blk;

  if (n == 15) {
    mrb_value packed = ci->stack[1];
    argv = RARRAY_PTR(packed);
    argc = RARRAY_LEN(packed);
    blk = ci->stack[2];
  }
  else {
    argv = ci->stack + 1;
    argc = n;
    blk = ci->stack[n + 1];
  }
  if (argc < 3) {
    mrb_raise(mrb, E_ARGUMENT_ERROR, "__aot_dispatch__: bad arguments");
  }

  mrb_int mode = mrb_integer(argv[0]);
  mrb_sym mid = mrb_symbol(argv[1]);
  struct RClass *tc = mrb_nil_p(argv[2]) ? NULL : (struct RClass*)mrb_cptr(argv[2]);
  mrb_int kw = (mode & 2) ? 1 : 0;
  mrb_int pargc = argc - 3 - kw;
  mrb_value kdict = kw ? argv[argc - 1] : mrb_nil_value();
  mrb_value *pargv = argv + 3;

  struct RClass *c;
  if (mode & 1) {
    if (tc == NULL) {
      mrb_raise(mrb, E_NOMETHOD_ERROR, "super called outside of method");
    }
    c = tc->super;
  }
  else {
    c = mrb_class(mrb, self);
  }

  mrb_method_t m;
  mrb_bool found = FALSE;
  if (c != NULL) {
    m = mrb_method_search_vm(mrb, &c, mid);
    found = !MRB_METHOD_UNDEF_P(m);
  }
  /* send, __send__ and public_send entered from C take the funcall path of
     send_method, which drops the keyword hash (funcall does not support
     keywords) and ignores public_send's visibility check. Resolve the name
     here and dispatch the target itself. */
  mrb_bool pub_send = FALSE;
  while (!(mode & 1) && found && pargc >= 1 && MRB_METHOD_FUNC_P(m) &&
         (MRB_METHOD_FUNC(m) == mrb_f_send || MRB_METHOD_FUNC(m) == mrb_f_public_send)) {
    if (MRB_METHOD_FUNC(m) == mrb_f_public_send) pub_send = TRUE;
    mid = mrb_obj_to_sym(mrb, pargv[0]);
    pargv++;
    pargc--;
    c = mrb_class(mrb, self);
    m = mrb_method_search_vm(mrb, &c, mid);
    found = !MRB_METHOD_UNDEF_P(m);
  }
  if (pub_send && found && (m.flags & (MRB_METHOD_PRIVATE_FL | MRB_METHOD_PROTECTED_FL))) {
    mrb_value args = mrb_ary_new_from_values(mrb, pargc, pargv);
    mrb_no_method_error(mrb, mid, args, "%s method '%n' called for %T",
                        (m.flags & MRB_METHOD_PRIVATE_FL) ? "private" : "protected", mid, self);
  }
  if (!found) {
    mrb_value args = mrb_ary_new_from_values(mrb, pargc, pargv);
    if (kw && mrb_hash_p(kdict) && !mrb_hash_empty_p(mrb, kdict)) {
      mrb_ary_push(mrb, args, kdict);
    }
    if (mode & 1) {
      mrb_no_method_error(mrb, mid, args, "super: no superclass method '%n' for %T", mid, self);
    }
    mrb_ary_unshift(mrb, args, mrb_symbol_value(mid));
    return mrb_funcall_with_block(mrb, self, MRB_SYM(method_missing), RARRAY_LEN(args), RARRAY_PTR(args), blk);
  }

  /* Rewrite the current frame so it looks like a direct call of mid. */
  mrb_gc_protect(mrb, blk);
  if (!mrb_nil_p(kdict)) mrb_gc_protect(mrb, kdict);
  if (pargc < 15) {
    mrb_value tmp[16];
    for (mrb_int i = 0; i < pargc; i++) tmp[i] = pargv[i];
    mrb_stack_extend(mrb, pargc + 3);
    ci = mrb->c->ci;
    mrb_value *st = ci->stack;
    for (mrb_int i = 0; i < pargc; i++) st[i + 1] = tmp[i];
    if (kw) st[pargc + 1] = kdict;
    st[pargc + 1 + kw] = blk;
    ci->n = (uint8_t)pargc;
  }
  else {
    mrb_value ary = mrb_ary_new_from_values(mrb, pargc, pargv);
    mrb_stack_extend(mrb, 4);
    ci = mrb->c->ci;
    mrb_value *st = ci->stack;
    st[1] = ary;
    if (kw) st[2] = kdict;
    st[2 + kw] = blk;
    ci->n = 15;
  }
  ci->kw = kw;
  ci->mid = mid;
  ci->blk = mrb_proc_p(blk) ? mrb_proc_ptr(blk) : NULL;
  mrb_vm_ci_target_class_set(ci, c);

  if (MRB_METHOD_FUNC_P(m)) {
    ci->proc = NULL;
    return MRB_METHOD_FUNC(m)(mrb, self);
  }
  return mrb_exec_irep(mrb, self, MRB_METHOD_PROC(m));
}

/*
** Proc#call replacement. mruby implements Proc#call with an OP_CALL iseq,
** which mishandles C function procs when entered from C (mrb_funcall), as
** done by compiled code and e.g. Hash default procs. C function procs are
** called directly here; other procs use the original implementation.
*/
static mrb_value
_aot_proc_call(mrb_state *mrb, mrb_value self)
{
  struct RProc *p = mrb_proc_ptr(self);
  if (MRB_PROC_CFUNC_P(p)) {
    mrb_callinfo *ci = mrb->c->ci;
    ci->proc = p;
    return MRB_PROC_CFUNC(p)(mrb, self);
  }
  const struct RProc *original = ((struct oruby_mrb_state *)mrb)->aot_original_call_proc;
  return mrb_exec_irep(mrb, self, original);
}

static struct RProc*
_aot_init(mrb_state *mrb)
{
  {
    struct RClass *pc = mrb->proc_class;
    mrb_method_t m = mrb_method_search_vm(mrb, &pc, MRB_SYM(call));
    if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_PROC_P(m) && !MRB_PROC_CFUNC_P(MRB_METHOD_PROC(m))) {
      const struct RProc *original = MRB_METHOD_PROC(m);
      mrb_gc_register(mrb, mrb_obj_value((void *)original));
      ((struct oruby_mrb_state *)mrb)->aot_original_call_proc = original;
      const char *names[] = { "call", "[]", "===", "yield" };
      for (int i = 0; i < 4; i++) {
        mrb_define_method_id(mrb, mrb->proc_class, mrb_intern_cstr(mrb, names[i]), _aot_proc_call, MRB_ARGS_ANY());
      }
    }
  }
  struct RProc *dp = mrb_proc_new_cfunc(mrb, _aot_dispatch_cfunc);
  mrb_gc_register(mrb, mrb_obj_value(dp));
  mrb_method_t dm;
  MRB_METHOD_FROM_PROC(dm, dp);
  mrb_define_method_raw(mrb, mrb->object_class, mrb_intern_lit(mrb, "__aot_dispatch__"), dm);
  /* define on BasicObject too so every receiver has it */
  struct RClass *bo = mrb_class_get(mrb, "BasicObject");
  if (bo) {
    mrb_define_method_raw(mrb, bo, mrb_intern_lit(mrb, "__aot_dispatch__"), dm);
  }
  return dp;
}

/* Define compiled method (Go callback idx) using scope default visibility */
struct aot_def_args {
  struct RClass *c;
  mrb_sym mid;
  mrb_int idx;
  mrb_bool known;       /* the signature below is the method's real one */
  uint32_t aspec;
  mrb_int info;         /* aspec | keyreq << 24 | nokey << 25 */
  mrb_value params;     /* the [kind] / [kind, name] pairs Method#parameters shows */
  mrb_bool pub;         /* public whatever the scope's default is: OP_SDEF (def obj.x) */
};

/* The last env slot of a compiled method or block that carries its signature:
   ..., params, info (the argument spec, bit 24 set when a keyword is required,
   bit 25 for **nil),
   ORB_AOT_SIG_MARK. mrb_proc_arity (scripts/mruby_vm_compat.rb) and go-mrb.c's
   orb_params read them. */

/* The array of [kind] / [kind, name] pairs a "kind:name;..." string names. */
static mrb_value
_aot_params_body(mrb_state *mrb, void *ud)
{
  const char *s = (const char*)ud;
  mrb_value out = mrb_ary_new(mrb);
  while (s && *s) {
    const char *end = strchr(s, ';');
    size_t len = end ? (size_t)(end - s) : strlen(s);
    const char *colon = memchr(s, ':', len);
    if (colon) {
      mrb_value pair = mrb_ary_new_capa(mrb, 2);
      mrb_ary_push(mrb, pair, mrb_symbol_value(mrb_intern(mrb, s, (size_t)(colon - s))));
      size_t nlen = len - (size_t)(colon - s) - 1;
      if (nlen > 0) mrb_ary_push(mrb, pair, mrb_symbol_value(mrb_intern(mrb, colon + 1, nlen)));
      mrb_ary_push(mrb, out, pair);
    }
    s = end ? end + 1 : NULL;
  }
  mrb_gc_register(mrb, out);   /* shared by every proc of the signature; Go keeps it */
  return out;
}

static mrb_value
_aot_params_new(mrb_state *mrb, const char *s)
{
  return _aot_protect(mrb, _aot_params_body, (void*)s);
}

static mrb_value
_aot_define_method_body(mrb_state *mrb, void *ud)
{
  struct aot_def_args *x = (struct aot_def_args*)ud;
  mrb_method_t m;
  struct RProc *proc;
  if (x->known) {
    /* The real argument spec makes the VM check argument counts and keywords
       as for a bytecode method. */
    mrb_value env[4];
    env[0] = mrb_fixnum_value(x->idx);
    env[1] = x->params;
    env[2] = mrb_fixnum_value(x->info);
    env[3] = mrb_fixnum_value(ORB_AOT_SIG_MARK);
    proc = mrb_proc_new_cfunc_with_env(mrb, set_mrb_env_callback, 4, env);
    mrb_proc_set_cfunc_aspec(proc, x->aspec);
    proc->flags |= MRB_PROC_STRICT;
  }
  else {
    mrb_value env[] = { mrb_fixnum_value(x->idx), mrb_fixnum_value(ORB_AOT_SIG_MARK) };
    proc = mrb_proc_new_cfunc_with_env(mrb, set_mrb_env_callback, 2, env);
    mrb_proc_set_cfunc_aspec(proc, MRB_ARGS_ANY());
  }
  MRB_METHOD_FROM_PROC(m, proc);
  MRB_METHOD_SET_VISIBILITY(m, x->pub ? MRB_METHOD_PUBLIC_FL : MRB_METHOD_VDEFAULT_FL);
  mrb_define_method_raw(mrb, x->c, x->mid, m);
  mrb_method_added(mrb, x->c, x->mid);
  return mrb_nil_value();
}

static void
_aot_define_method(mrb_state *mrb, struct RClass *c, mrb_sym mid, mrb_int idx, mrb_bool known, uint32_t aspec, mrb_int info, mrb_value params, mrb_bool pub)
{
  struct aot_def_args x = { c, mid, idx, known, aspec, info, params, pub };
  _aot_protect(mrb, _aot_define_method_body, &x);
}

struct aot_def_vm_args {
  struct RClass *c;
  struct RClass **crefs; /* innermost (crefs[0]) to outermost (crefs[ncrefs-1]) */
  mrb_int ncrefs;
  struct RClass *given;  /* non-NULL when cx->DefTarget overrides cref (Class.new / class_eval block) */
  mrb_sym mid;
  const uint8_t *buf;
  size_t len;
  mrb_bool pub;
};

static mrb_value
_aot_define_vm_method_body(mrb_state *mrb, void *ud)
{
  struct aot_def_vm_args *x = (struct aot_def_vm_args*)ud;
  mrb_irep *irep = mrb_read_irep_buf(mrb, x->buf, x->len);
  if (!irep) {
    mrb_raise(mrb, E_RUNTIME_ERROR, "failed to load VM method irep");
  }
  struct RProc *proc = mrb_proc_new(mrb, irep);
  mrb_irep_decref(mrb, irep);

  /* Root sentinel proc (upper == NULL, target_class == Object), matching _go_mrb_load_wrap_body
     and mrb_vm_const_get's `proc && proc->upper` termination rule. */
  struct RProc *up = mrb_proc_new(mrb, NULL);
  up->upper = NULL;
  MRB_PROC_SET_TARGET_CLASS(up, mrb->object_class);
  up->flags |= MRB_PROC_SCOPE | MRB_PROC_STRICT;

  struct RClass *inner = (x->ncrefs > 0 && x->crefs[0]) ? x->crefs[0] : mrb->object_class;
  mrb_bool has_given = (x->given != NULL && x->given != inner);
  mrb_int stop = has_given ? 0 : 1;

  for (mrb_int i = x->ncrefs - 1; i >= stop; i--) {
    if (!x->crefs[i]) continue;
    struct RProc *sp = mrb_proc_new(mrb, NULL);
    sp->upper = up;
    mrb_field_write_barrier(mrb, (struct RBasic*)sp, (struct RBasic*)up);
    MRB_PROC_SET_TARGET_CLASS(sp, x->crefs[i]);
    sp->flags |= MRB_PROC_SCOPE | MRB_PROC_CREF;
    up = sp;
  }

  proc->upper = up;
  mrb_field_write_barrier(mrb, (struct RBasic*)proc, (struct RBasic*)up);
  if (has_given) {
    MRB_PROC_SET_TARGET_CLASS(proc, x->given);
    proc->flags |= MRB_PROC_SCOPE | MRB_PROC_STRICT | MRB_PROC_CREF | MRB_PROC_GIVEN;
  }
  else {
    MRB_PROC_SET_TARGET_CLASS(proc, inner);
    proc->flags |= MRB_PROC_SCOPE | MRB_PROC_STRICT | MRB_PROC_CREF;
  }

  mrb_method_t m;
  MRB_METHOD_FROM_PROC(m, proc);
  MRB_METHOD_SET_VISIBILITY(m, x->pub ? MRB_METHOD_PUBLIC_FL : MRB_METHOD_VDEFAULT_FL);
  mrb_define_method_raw(mrb, x->c, x->mid, m);
  mrb_method_added(mrb, x->c, x->mid);
  return mrb_nil_value();
}

static void
_aot_define_vm_method(mrb_state *mrb, struct RClass *c, struct RClass **crefs, mrb_int ncrefs, struct RClass *given, mrb_sym mid, const uint8_t *buf, size_t len, mrb_bool pub)
{
  struct aot_def_vm_args x = { c, crefs, ncrefs, given, mid, buf, len, pub };
  _aot_protect(mrb, _aot_define_vm_method_body, &x);
}

struct aot_load_args {
  const char *source;
  size_t length;
  const char *file;
  int line;
  mrb_bool bytecode;
  mrb_ccontext *context;
};

static mrb_value
_aot_load_body(mrb_state *mrb, void *data)
{
  struct aot_load_args *load = (struct aot_load_args *)data;
  load->context = mrb_ccontext_new(mrb);
  if (load->file[0]) mrb_ccontext_filename(mrb, load->context, load->file);
  load->context->lineno = (uint16_t)load->line;
  if (load->bytecode) {
    _go_mrb_load_wrap_data w = {
      load->source, load->length, load->context, mrb->object_class, mrb_top_self(mrb), TRUE
    };
    return _go_mrb_load_wrap_body(mrb, &w);
  }
  return mrb_load_nstring_cxt(mrb, load->source, load->length, load->context);
}

static int
_aot_load(mrb_state *mrb, const char *source, size_t length, const char *file,
          int line, mrb_bool bytecode, mrb_value *result)
{
  struct aot_load_args load = { source, length, file, line, bytecode, NULL };
  int status = _go_mrb_protect(mrb, _aot_load_body, &load, result);
  if (load.context) mrb_ccontext_free(mrb, load.context);
  return status;
}

/*
** Compiled top level code and class bodies run in the callinfo of their
** caller. Like VM frames they get their own default visibility scope
** (vis: 0 public, 1 private), restored afterwards. mruby keeps the scope
** either in the env attached to the callinfo or in the callinfo itself;
** neither ci->u nor ci->proc may be replaced: the VM relocates on-stack
** envs through ci->u when the stack is reallocated.
*/
struct aot_scope {
  struct REnv *env;
  uint32_t env_flags;
  uint8_t vis;
};

static void
_aot_scope_push(mrb_state *mrb, int vis, struct aot_scope *s)
{
  mrb_callinfo *ci = mrb->c->ci;
  struct REnv *e = (ci->u.env && ci->u.env->tt == MRB_TT_ENV) ? ci->u.env : NULL;
  s->env = e;
  s->vis = ci->vis;
  if (e) {
    s->env_flags = e->flags;
    MRB_ENV_SET_VISIBILITY(e, vis);
    MRB_ENV_CLEAR_MODFUNC(e);
    MRB_CI_SET_VISIBILITY(ci, vis);
  }
  else {
    s->env_flags = 0;
    ci->vis = 0;
    MRB_CI_SET_VISIBILITY(ci, vis);
  }
}

static void
_aot_scope_pop(mrb_state *mrb, struct aot_scope *s)
{
  mrb_callinfo *ci = mrb->c->ci;
  if (s->env) {
    /* restore only visibility (bits 16-17) and module_function (bit 19) */
    const uint32_t mask = (UINT32_C(3) << 16) | (UINT32_C(1) << 19);
    s->env->flags = (s->env->flags & ~mask) | (s->env_flags & mask);
  }
  else {
    ci->vis = s->vis;
  }
}

/* The class whose compiled body is calling define_method or attr_* (class.c,
   mruby_vm_compat.rb); NULL after the call. */
extern struct RClass *oruby_aot_body;
static void _aot_body_def(mrb_value c) { oruby_aot_body = mrb_class_ptr(c); }
static void _aot_body_def_end(void) { oruby_aot_body = NULL; }

/*
** Fast path for calls between compiled methods: if recv.mid resolves to a
** compiled method (C function with Go callback index env) callable here
** without visibility checks, return its callback index and owner class.
*/
static mrb_int
_aot_lookup_compiled(mrb_state *mrb, mrb_value recv, mrb_sym mid, int fcall, struct RClass **owner)
{
  struct RClass *c = mrb_class(mrb, recv);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  if (MRB_METHOD_UNDEF_P(m) || !MRB_METHOD_PROC_P(m)) return -1;
  if (!fcall && (m.flags & (MRB_METHOD_PRIVATE_FL|MRB_METHOD_PROTECTED_FL))) return -1;
  const struct RProc *p = MRB_METHOD_PROC(m);
  if (!p || !MRB_PROC_CFUNC_P(p) || MRB_PROC_ALIAS_P(p) || !MRB_PROC_ENV_P(p)) return -1;
  if (MRB_PROC_CFUNC(p) != set_mrb_env_callback) return -1;
  struct REnv *e = MRB_PROC_ENV(p);
  /* env: [idx, marker], or [idx, params, info, marker] with a signature */
  mrb_int elen = MRB_ENV_LEN(e);
  if ((elen != 2 && elen != 4) || !mrb_integer_p(e->stack[0])) return -1;
  if (!mrb_integer_p(e->stack[elen-1]) || mrb_integer(e->stack[elen-1]) != ORB_AOT_SIG_MARK) return -1;
  *owner = c;
  return mrb_integer(e->stack[0]);
}

static const struct mrb_data_type _aot_handle_type;

/* Handle id of compiled block proc, or -1 */
static mrb_int
_aot_proc_block_id(mrb_value blk)
{
  if (!mrb_proc_p(blk)) return -1;
  const struct RProc *p = mrb_proc_ptr(blk);
  if (!MRB_PROC_CFUNC_P(p) || !MRB_PROC_ENV_P(p) || MRB_PROC_CFUNC(p) != set_mrb_env_callback) return -1;
  struct REnv *e = MRB_PROC_ENV(p);
  if (MRB_ENV_LEN(e) < 4) return -1;
  mrb_value d = e->stack[1];
  if (!mrb_data_p(d) || DATA_TYPE(d) != &_aot_handle_type) return -1;
  return (mrb_int)(intptr_t)DATA_PTR(d);
}

/* Keyword hash passed to the current C function, or nil */
static mrb_value
_aot_ci_kdict(mrb_state *mrb)
{
  mrb_callinfo *ci = mrb->c->ci;
  if (!ci->kw) return mrb_nil_value();
  mrb_int n = ci->n == 15 ? 1 : ci->n;
  return ci->stack[n + 1];
}

/* Block passed to the current C function, or nil */
static mrb_value
_aot_ci_block(mrb_state *mrb)
{
  mrb_callinfo *ci = mrb->c->ci;
  mrb_int n = ci->n == 15 ? 1 : ci->n;
  return ci->stack[n + 1 + (ci->kw ? 1 : 0)];
}

static struct RClass *
_aot_ci_target_class(mrb_state *mrb)
{
  return mrb_vm_ci_target_class(mrb->c->ci);
}

/* Allocate a GC visible register file: n slots plus a link to parent */
static mrb_value
_aot_frame_new(mrb_state *mrb, mrb_int n, mrb_value parent)
{
  mrb_value ary = mrb_ary_new_capa(mrb, n + 1);
  struct RArray *a = mrb_ary_ptr(ary);
  mrb_value *p = ARY_PTR(a);
  for (mrb_int i = 0; i < n; i++) p[i] = mrb_nil_value();
  p[n] = parent;
  ARY_SET_LEN(a, n + 1);
  return ary;
}

static void
_aot_write_barrier(mrb_state *mrb, mrb_value ary)
{
  mrb_write_barrier(mrb, (struct RBasic*)mrb_obj_ptr(ary));
}

static void
_aot_arena_reset(mrb_state *mrb, int ai, mrb_value frame)
{
  mrb_gc_arena_restore(mrb, ai);
  if (!mrb_nil_p(frame)) {
    mrb_write_barrier(mrb, (struct RBasic*)mrb_obj_ptr(frame));
  }
}

/*
** Compiled blocks: one shared Go trampoline (env[0] is its function index)
** plus a handle Data object (env[1]) referring to per-block Go state, freed
** by GC together with the Proc. env[2] is frame register file, env[3] self.
*/
extern void go_aot_handle_free(mrb_int state_idx, mrb_int id);

static void
_aot_handle_dfree(mrb_state *mrb, void *p)
{
  go_aot_handle_free(_mrb_get_idx(mrb), (mrb_int)(intptr_t)p);
}

static const struct mrb_data_type _aot_handle_type = { "ORubyAotHandle", _aot_handle_dfree };

static struct RProc *
_aot_proc_new(mrb_state *mrb, mrb_int tramp, mrb_int id, mrb_value frame, mrb_value self, mrb_bool lambda,
              mrb_bool known, mrb_int info, mrb_value params)
{
  mrb_value env[7];
  struct RData *d = mrb_data_object_alloc(mrb, mrb->object_class, (void*)(intptr_t)id, &_aot_handle_type);
  env[0] = mrb_fixnum_value(tramp);
  env[1] = mrb_obj_value(d);
  env[2] = frame;
  env[3] = self;
  if (known) {
    env[4] = params;
    env[5] = mrb_fixnum_value(info);
    env[6] = mrb_fixnum_value(ORB_AOT_SIG_MARK);
  }
  struct RProc *p = mrb_proc_new_cfunc_with_env(mrb, set_mrb_env_callback, known ? 7 : 4, env);
  if (lambda) p->flags |= MRB_PROC_STRICT;
  return p;
}

/* Handle id of currently running compiled block */
static mrb_int
_aot_current_block_id(mrb_state *mrb)
{
  const struct RProc *p = mrb->c->ci->proc;
  if (!p || !MRB_PROC_CFUNC_P(p) || !MRB_PROC_ENV_P(p)) return -1;
  struct REnv *e = MRB_PROC_ENV(p);
  if (MRB_ENV_LEN(e) < 4) return -1;
  mrb_value d = e->stack[1];
  if (!mrb_data_p(d) || DATA_TYPE(d) != &_aot_handle_type) return -1;
  return (mrb_int)(intptr_t)DATA_PTR(d);
}

/* Is self given to a block its lexical self (plain yield or Proc#call)? */
static mrb_bool
_aot_block_self_lexical(mrb_state *mrb, mrb_value self)
{
  if (mrb_nil_p(self)) return TRUE;
  if (!mrb_proc_p(self)) return FALSE;
  const struct RProc *cur = mrb->c->ci->proc;
  const struct RProc *sp = mrb_proc_ptr(self);
  if (sp == cur) return TRUE;
  if (cur && MRB_PROC_ENV_P(cur) && MRB_PROC_ENV_P(sp) && MRB_PROC_ENV(cur) == MRB_PROC_ENV(sp)) return TRUE;
  return FALSE;
}

static mrb_value
_aot_exc_value(mrb_state *mrb)
{
  if (mrb->exc == NULL) return mrb_nil_value();
  return mrb_obj_value(mrb->exc);
}

/* Loads which do not allocate keep the value in GC arena: compiled register
   files are not scanned by GC (or are GC objects needing write barriers) */
static inline mrb_value
_aot_protected(mrb_state *mrb, mrb_value v)
{
  if (!mrb_immediate_p(v)) mrb_gc_protect(mrb, v);
  return v;
}

static inline mrb_value
_aot_iv_get(mrb_state *mrb, mrb_value obj, mrb_sym sym)
{
  return _aot_protected(mrb, mrb_iv_get(mrb, obj, sym));
}

static inline mrb_value
_aot_gv_get(mrb_state *mrb, mrb_sym sym)
{
  return _aot_protected(mrb, mrb_gv_get(mrb, sym));
}

static inline mrb_value
_aot_ary_ref(mrb_state *mrb, mrb_value ary, mrb_int i)
{
  return _aot_protected(mrb, mrb_ary_entry(ary, i));
}

/* Allocate an ASCII-8BIT (BINARY) Ruby String from bytes in one call */
static inline mrb_value
_aot_bytes_binary(mrb_state *mrb, const char *p, mrb_int len)
{
  mrb_value v = mrb_str_new(mrb, p, len);
  struct RString *s = mrb_str_ptr(v);
  s->flags = (s->flags & ~MRB_STR_ENCODING_MASK) | (MRB_STR_ENCODING_BINARY << MRB_STR_ENCODING_SHIFT);
  return _aot_protected(mrb, v);
}

/* Lookup method on cls for AOT intrinsic registration (warms mruby method cache) */
static inline mrb_method_t
_aot_intrinsic_method(mrb_state *mrb, struct RClass *cls, mrb_sym mid, mrb_bool *found)
{
  struct RClass *c = cls;
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  *found = !MRB_METHOD_UNDEF_P(m);
  return m;
}

static inline struct RClass *
_aot_singleton_class_ptr(mrb_state *mrb, mrb_value v)
{
  return mrb_class_ptr(mrb_singleton_class(mrb, v));
}

/* Pointer identity of Go method callback trampoline for zero-cgo aotDirect */
static inline void *
_aot_env_callback_ptr(void)
{
  return (void*)set_mrb_env_callback;
}

extern mrb_value mrb_attr_reader(mrb_state *mrb, mrb_value obj);
extern mrb_value mrb_attr_writer(mrb_state *mrb, mrb_value obj);

static inline void *
_aot_attr_reader_ptr(void)
{
  return (void*)mrb_attr_reader;
}

static inline void *
_aot_attr_writer_ptr(void)
{
  return (void*)mrb_attr_writer;
}

static inline void
_aot_struct_data_ref_ptrs(mrb_state *mrb, void **struct_fn, void **data_fn, void **data_direct)
{
  *struct_fn = NULL;
  *data_fn = NULL;
  for (int i = 0; i < 4; i++) data_direct[i] = NULL;
  int ai = mrb_gc_arena_save(mrb);
  mrb_sym mid = mrb_intern_lit(mrb, "_a");
  if (mrb_class_defined_id(mrb, MRB_SYM(Struct))) {
    struct RClass *sc = mrb_class_get_id(mrb, MRB_SYM(Struct));
    mrb_value sub = mrb_funcall_id(mrb, mrb_obj_value(sc), MRB_SYM(new), 1, mrb_symbol_value(mid));
    if (mrb->exc == NULL && mrb_class_p(sub)) {
      struct RClass *c = mrb_class_ptr(sub);
      mrb_method_t m = mrb_vm_find_method(mrb, c, &c, mid);
      if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_PROC_P(m) && MRB_PROC_CFUNC_P(MRB_METHOD_PROC(m))) {
        *struct_fn = (void*)MRB_PROC_CFUNC(MRB_METHOD_PROC(m));
      }
    }
    mrb->exc = NULL;
  }
  if (mrb_class_defined_id(mrb, MRB_SYM(Data))) {
    struct RClass *dc = mrb_class_get_id(mrb, MRB_SYM(Data));
    mrb_value syms[5] = {
      mrb_symbol_value(mid),
      mrb_symbol_value(mrb_intern_lit(mrb, "_b")),
      mrb_symbol_value(mrb_intern_lit(mrb, "_c")),
      mrb_symbol_value(mrb_intern_lit(mrb, "_d")),
      mrb_symbol_value(mrb_intern_lit(mrb, "_e"))
    };
    mrb_value sub = mrb_funcall_argv(mrb, mrb_obj_value(dc), MRB_SYM(define), 5, syms);
    if (mrb->exc == NULL && mrb_class_p(sub)) {
      struct RClass *c = mrb_class_ptr(sub);
      for (int i = 0; i < 4; i++) {
        struct RClass *tc = c;
        mrb_method_t m = mrb_vm_find_method(mrb, tc, &tc, mrb_symbol(syms[i]));
        if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m)) {
          data_direct[i] = (void*)MRB_METHOD_FUNC(m);
        }
      }
      struct RClass *tc = c;
      mrb_method_t m = mrb_vm_find_method(mrb, tc, &tc, mrb_symbol(syms[4]));
      if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_PROC_P(m) && MRB_PROC_CFUNC_P(MRB_METHOD_PROC(m))) {
        *data_fn = (void*)MRB_PROC_CFUNC(MRB_METHOD_PROC(m));
      }
    }
    mrb->exc = NULL;
  }
  mrb_gc_arena_restore(mrb, ai);
}

/* Construct a BigInt literal from irep pool digits + base (matching OP_LOADL) */
static inline mrb_value
_aot_bigint_new_str(mrb_state *mrb, const char *digits, mrb_int len, int8_t base)
{
#ifdef MRB_USE_BIGINT
  return _aot_protected(mrb, mrb_bint_new_str(mrb, digits, len, (mrb_int)base));
#else
  (void)digits; (void)len; (void)base;
  return mrb_nil_value();
#endif
}

/* Ancestor constant lookup that reports whether the result is safe to cache in
   mrb->const_cache (found directly, not deprecated/private, no const_missing). */
struct aot_const_cache_args {
  mrb_value mod;
  mrb_sym sym;
  mrb_bool cacheable;
};

static mrb_value
_aot_const_get_vm_cacheable_body(mrb_state *mrb, void *ud)
{
  struct aot_const_cache_args *x = (struct aot_const_cache_args*)ud;
  struct RClass *base = mrb_class_ptr(x->mod);
  struct RClass *c = base;
  while (c) {
    struct RClass *ivc = (c->tt == MRB_TT_ICLASS) ? c->c : c;
    if (!MRB_FLAG_TEST(c, MRB_FL_CLASS_IS_PREPENDED) &&
        mrb_const_defined_at(mrb, mrb_obj_value(ivc), x->sym)) {
      if (!MRB_FLAG_TEST(ivc, MRB_FL_CLASS_CONST_FLAGS)) {
        x->cacheable = TRUE;
      }
      return mrb_const_get(mrb, mrb_obj_value(ivc), x->sym);
    }
    c = c->super;
  }
  if (base->tt == MRB_TT_MODULE || base->tt == MRB_TT_SCLASS) {
    mrb_value obj = mrb_obj_value(mrb->object_class);
    if (mrb_const_defined_at(mrb, obj, x->sym)) {
      if (!MRB_FLAG_TEST(mrb->object_class, MRB_FL_CLASS_CONST_FLAGS)) {
        x->cacheable = TRUE;
      }
      return mrb_const_get(mrb, obj, x->sym);
    }
  }
  return mrb_funcall_id(mrb, x->mod, MRB_SYM(const_missing), 1, mrb_symbol_value(x->sym));
}

static mrb_value
_aot_const_get_vm_cacheable(mrb_state *mrb, mrb_value mod, mrb_sym sym, mrb_bool *cacheable)
{
  struct aot_const_cache_args x = { mod, sym, FALSE };
  mrb_value v = _aot_protect(mrb, _aot_const_get_vm_cacheable_body, &x);
  *cacheable = (mrb->exc == NULL) ? x.cacheable : FALSE;
  return v;
}

/* Pure-C 1-cgo fast paths for common ASCII/plain String operations */
static inline void
_aot_str_copy_enc(struct RString *dst, const struct RString *src, mrb_bool keep_cr)
{
  uint32_t mask = MRB_STR_ENCODING_MASK | (keep_cr ? MRB_STR_CODERANGE_MASK : 0);
  dst->flags = (dst->flags & ~(MRB_STR_ENCODING_MASK | MRB_STR_CODERANGE_MASK)) | (src->flags & mask);
}

static mrb_value
_aot_str_ascii_op(mrb_state *mrb, mrb_value sv, int op)
{
  const struct RString *src = mrb_str_ptr(sv);
  const char *p = RSTR_PTR(src);
  mrb_int len = RSTR_LEN(src);
  if (op == 0) { /* strip */
    mrb_int beg = 0, end = len;
    while (beg < end) {
      unsigned char c = (unsigned char)p[beg];
      if (c == ' ' || (c >= '\t' && c <= '\r')) beg++;
      else break;
    }
    while (end > beg) {
      unsigned char c = (unsigned char)p[end - 1];
      if (c == ' ' || (c >= '\t' && c <= '\r') || c == '\0') end--;
      else break;
    }
    mrb_value out = mrb_str_new(mrb, p + beg, end - beg);
    _aot_str_copy_enc(mrb_str_ptr(out), src, TRUE);
    return _aot_protected(mrb, out);
  }
  mrb_value out = mrb_str_new_capa(mrb, len);
  struct RString *ds = mrb_str_ptr(out);
  char *q = RSTR_PTR(ds);
  if (op == 1) { /* downcase */
    for (mrb_int i = 0; i < len; i++) {
      unsigned char c = (unsigned char)p[i];
      q[i] = (c >= 'A' && c <= 'Z') ? (char)(c + 32) : (char)c;
    }
  } else { /* upcase */
    for (mrb_int i = 0; i < len; i++) {
      unsigned char c = (unsigned char)p[i];
      q[i] = (c >= 'a' && c <= 'z') ? (char)(c - 32) : (char)c;
    }
  }
  q[len] = '\0';
  RSTR_SET_LEN(ds, len);
  _aot_str_copy_enc(ds, src, TRUE);
  return _aot_protected(mrb, out);
}

static const char *
_aot_memfind(const char *hay, mrb_int hlen, const char *ndl, mrb_int nlen)
{
  if (nlen <= 0 || hlen < nlen) return NULL;
  if (nlen == 1) return (const char*)memchr(hay, (unsigned char)ndl[0], (size_t)hlen);
  const char *p = hay;
  const char *lim = hay + hlen - nlen + 1;
  unsigned char first = (unsigned char)ndl[0];
  while (p < lim) {
    const char *hit = (const char*)memchr(p, first, (size_t)(lim - p));
    if (!hit) return NULL;
    if (memcmp(hit + 1, ndl + 1, (size_t)(nlen - 1)) == 0) return hit;
    p = hit + 1;
  }
  return NULL;
}

static mrb_value
_aot_str_gsub_plain(mrb_state *mrb, mrb_value sv, mrb_value pv, mrb_value rv)
{
  const struct RString *src = mrb_str_ptr(sv);
  const char *s = RSTR_PTR(src);
  mrb_int slen = RSTR_LEN(src);
  const char *pat = RSTRING_PTR(pv);
  mrb_int plen = RSTRING_LEN(pv);
  const char *rep = RSTRING_PTR(rv);
  mrb_int rlen = RSTRING_LEN(rv);

  const char *first = _aot_memfind(s, slen, pat, plen);
  if (!first) {
    mrb_value out = mrb_str_new(mrb, s, slen);
    _aot_str_copy_enc(mrb_str_ptr(out), src, TRUE);
    return _aot_protected(mrb, out);
  }
  /* Count occurrences to allocate exact final size once */
  mrb_int count = 0;
  const char *cur = first;
  const char *end = s + slen;
  while (cur) {
    count++;
    cur = _aot_memfind(cur + plen, (mrb_int)(end - (cur + plen)), pat, plen);
  }
  mrb_int outlen = slen + count * (rlen - plen);
  mrb_value out = mrb_str_new_capa(mrb, outlen);
  struct RString *ds = mrb_str_ptr(out);
  char *q = RSTR_PTR(ds);
  const char *pos = s;
  cur = first;
  while (cur) {
    mrb_int seg = (mrb_int)(cur - pos);
    if (seg > 0) { memcpy(q, pos, (size_t)seg); q += seg; }
    if (rlen > 0) { memcpy(q, rep, (size_t)rlen); q += rlen; }
    pos = cur + plen;
    cur = _aot_memfind(pos, (mrb_int)(end - pos), pat, plen);
  }
  mrb_int tail = (mrb_int)(end - pos);
  if (tail > 0) { memcpy(q, pos, (size_t)tail); q += tail; }
  *q = '\0';
  RSTR_SET_LEN(ds, outlen);
  _aot_str_copy_enc(ds, src, FALSE);
  return _aot_protected(mrb, out);
}

static mrb_value
_aot_str_split_plain(mrb_state *mrb, mrb_value sv, mrb_value sepv)
{
  const struct RString *src = mrb_str_ptr(sv);
  const char *s = RSTR_PTR(src);
  mrb_int slen = RSTR_LEN(src);
  const char *sep = RSTRING_PTR(sepv);
  mrb_int seplen = RSTRING_LEN(sepv);
  uint32_t enc_flags = src->flags & (MRB_STR_ENCODING_MASK | MRB_STR_CODERANGE_MASK);
  uint32_t enc_mask = MRB_STR_ENCODING_MASK | MRB_STR_CODERANGE_MASK;

  if (slen == 0) {
    return _aot_protected(mrb, mrb_ary_new_capa(mrb, 0));
  }
  int ai = mrb_gc_arena_save(mrb);
  mrb_value ary = mrb_ary_new_capa(mrb, 8);
  const char *pos = s;
  const char *end = s + slen;
  while (1) {
    const char *hit = _aot_memfind(pos, (mrb_int)(end - pos), sep, seplen);
    mrb_int seg = hit ? (mrb_int)(hit - pos) : (mrb_int)(end - pos);
    mrb_value part = mrb_str_new(mrb, pos, seg);
    struct RString *ps = mrb_str_ptr(part);
    ps->flags = (ps->flags & ~enc_mask) | enc_flags;
    mrb_ary_push(mrb, ary, part);
    if (!hit) break;
    pos = hit + seplen;
  }
  /* Ruby default split (limit == 0) strips trailing empty strings */
  struct RArray *a = mrb_ary_ptr(ary);
  mrb_int n = ARY_LEN(a);
  mrb_value *elems = ARY_PTR(a);
  while (n > 0 && RSTRING_LEN(elems[n - 1]) == 0) {
    n--;
  }
  ARY_SET_LEN(a, n);
  mrb_gc_arena_restore(mrb, ai);
  return _aot_protected(mrb, ary);
}

#if defined(MRB_64BIT)
mrb_static_assert(offsetof(struct RString, as.heap.len) == 16, "RString.heap.len offset");
mrb_static_assert(offsetof(struct RString, as.heap.aux.capa) == 24, "RString.heap.capa offset");
mrb_static_assert(offsetof(struct RString, as.heap.ptr) == 32, "RString.heap.ptr offset");
mrb_static_assert(offsetof(struct RArray, as) == 16, "RArray.as offset");
mrb_static_assert(offsetof(struct RArray, as.heap.len) == 16, "RArray.heap.len offset");
mrb_static_assert(offsetof(struct RArray, as.heap.ptr) == 32, "RArray.heap.ptr offset");
mrb_static_assert(offsetof(struct RObject, iv) == 16, "RObject.iv offset");
#ifdef MRB_RANGE_EMBED
mrb_static_assert(offsetof(struct RRange, beg) == 16, "RRange.beg offset");
mrb_static_assert(offsetof(struct RRange, end) == 24, "RRange.end offset");
mrb_static_assert(offsetof(struct RRange, excl) == 32, "RRange.excl offset");
#else
mrb_static_assert(offsetof(struct RRange, edges) == 16, "RRange.edges offset");
mrb_static_assert(offsetof(struct RRange, excl) == 24, "RRange.excl offset");
#endif
mrb_static_assert(offsetof(struct RProc, body) == 16, "RProc.body offset");
mrb_static_assert(offsetof(struct RProc, e) == 32, "RProc.e offset");
mrb_static_assert(offsetof(struct REnv, stack) == 16, "REnv.stack offset");
#endif


/* Hash get/set without the protected-call wrapper (setjmp): callers have
   checked what could raise (frozen hash, a key that calls Ruby code), as
   AotAryPushFast does for mrb_ary_push. */
static inline void
_aot_hash_set_raw(mrb_state *mrb, mrb_value h, mrb_value k, mrb_value v)
{
  mrb_hash_set(mrb, h, k, v);
}

/* the value of key, or undef when it is missing (no default is consulted) */
static inline mrb_value
_aot_hash_fetch_raw(mrb_state *mrb, mrb_value h, mrb_value k)
{
  return mrb_hash_fetch(mrb, h, k, mrb_undef_value());
}

/* a new String tagged US-ASCII, as Integer#to_s answers */
static inline mrb_value
_aot_str_new_ascii(mrb_state *mrb, const char *p, mrb_int len)
{
  mrb_value s = mrb_str_new(mrb, p, len);
  RSTR_ENCODING_SET(mrb_str_ptr(s), 2);
  return s;
}

/* mrb_str_cat without the protected-call wrapper: the caller has checked the
   receiver is not frozen (the only way it raises for a short string). */
static inline void
_aot_str_cat_raw(mrb_state *mrb, mrb_value s, const char *p, mrb_int len)
{
  mrb_str_cat(mrb, s, p, len);
}

#endif /* GOAOT_H */
