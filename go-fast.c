// C front ends for core methods that core_ext redefines in Ruby.
//
// core_ext's Ruby makes mruby's methods behave as MRI's: argument
// conversion, coercion, error messages, encodings, rare argument forms. In
// the common case most of those definitions end in the builtin they wrap, but
// the Ruby frames (and the splats, the bind_call of 00_convert's implicit
// wrappers) cost 2-100x the builtin; a Ruby Array#[] also turns off the VM's
// inline indexing.
//
// Each entry of fast_defs gets, once all of core_ext is loaded
// (_orb_fast_install), a C method in place of the Ruby one, which is kept as
// __oruby_slow_<name>. The C method tests a predicate on the arguments: when
// it holds, the builtin mruby had at startup (captured by _orb_fast_capture,
// before any Ruby redefined it) or a C version of our own answers, as the
// Ruby chain would; otherwise the call goes on, in the same frame
// (mrb_exec_irep, as send does), to the Ruby method, arguments, keywords and
// block as given. A predicate must only accept arguments for which the Ruby
// definition returns what the fast path returns.
//
// The C method takes the Ruby method's argument spec (its OP_ENTER operand),
// so arity errors, #arity and #parameters stay as they were.
#include <string.h>
#include <stdio.h>
#include <stdlib.h>
#include <math.h>
#include <float.h>
#include "go-mrb.h"
#include "oruby-vm-compat.h"
#include <mruby/opcode.h>
#include <mruby/proc.h>
#include <mruby/hash.h>
#include <mruby/variable.h>
#include <mruby/throw.h>

mrb_value mrb_exec_irep(mrb_state *mrb, mrb_value self, const struct RProc *p);
mrb_int mrb_ci_bidx(mrb_callinfo *ci);
void mrb_idx_op_rearm(mrb_state *mrb, enum mrb_idx_op_slot slot);

typedef mrb_bool fast_pred_fn(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk);
typedef fast_pred_fn *fast_pred_f;

typedef struct {
  const char *cls;     /* class name */
  mrb_bool single;     /* a singleton method of the class */
  const char *name;
  fast_pred_f pred;    /* the fast path answers */
  mrb_func_t direct;   /* our own C for the fast path; NULL: the builtin */
  int slot;            /* VM inline slot (MRB_IDX_OP_*) re-armed after install, or -1 */
  mrb_bool hiter;      /* direct iterates over a Hash receiver: hash_iter_call */
} fast_def;

/* ---- predicates ---- */

static inline mrb_bool int_p(mrb_value v) { return mrb_integer_p(v) || mrb_bigint_p(v); }
static inline mrb_bool num_p(mrb_value v) { return int_p(v) || mrb_float_p(v); }

#define ARGC_IS(n) (argc == (n))
static mrb_bool p_int1(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return ARGC_IS(1) && int_p(argv[0]) && mrb_nil_p(blk);
}
static mrb_bool p_num1(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return ARGC_IS(1) && num_p(argv[0]) && mrb_nil_p(blk);
}
static mrb_bool p_none(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_nil_p(blk);
}
/* no arguments, or a zero digit count */
static mrb_bool p_ndigits0(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk)) return FALSE;
  return argc == 0 || (argc == 1 && mrb_integer_p(argv[0]) && mrb_integer(argv[0]) == 0);
}
/* an Integer's round/floor/ceil/truncate: no digits, or digits >= 0 */
static mrb_bool p_int_ndigits(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk)) return FALSE;
  return argc == 0 || (argc == 1 && mrb_integer_p(argv[0]) && mrb_integer(argv[0]) >= 0 &&
                       mrb_integer(argv[0]) <= 2147483647);
}
static mrb_value d_self(mrb_state *mrb, mrb_value self) { return self; }

/* Integer#fdiv: Integers both within 53 bits (exact as doubles), or a Float */
#define FDIV_MAX ((mrb_int)1 << 53)
static mrb_bool p_fdiv(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !mrb_nil_p(blk) || !mrb_integer_p(self)) return FALSE;
  mrb_int s = mrb_integer(self);
  if (s > FDIV_MAX || s < -FDIV_MAX) return FALSE;
  if (mrb_integer_p(argv[0])) {
    mrb_int o = mrb_integer(argv[0]);
    return o != 0 && o <= FDIV_MAX && o >= -FDIV_MAX;
  }
  return mrb_float_p(argv[0]) && mrb_float(argv[0]) != 0.0;
}

/* Integer#**: a non-negative Integer, or a Float for a non-negative self */
static mrb_bool p_int_pow(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !mrb_nil_p(blk) || !mrb_integer_p(self)) return FALSE;
  mrb_value o = argv[0];
  if (mrb_integer_p(o)) {
    /* not past mruby's bigint pow limit of a million result bits (18_numeric.rb
       computes those in Go) */
    mrb_int e = mrb_integer(o), b = mrb_integer(self);
    if (e < 0) return FALSE;
    if (b < 0) b = -b;
    int bits = 0;
    while (b) { bits++; b >>= 1; }
    return bits <= 1 || e <= 1000000 / bits;
  }
  if (mrb_float_p(o)) return mrb_integer(self) >= 0;
  return FALSE;
}

/* Integer#[]: one Integer bit index of a fixnum */
static mrb_bool p_int_aref(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_integer_p(self) && mrb_integer_p(argv[0]) && mrb_nil_p(blk);
}
static mrb_value d_int_aref(mrb_state *mrb, mrb_value self) {
  mrb_int v = mrb_integer(self), i = mrb_integer(mrb_get_argv(mrb)[0]);
  if (i < 0) return mrb_fixnum_value(0);
  if (i >= 63) return mrb_fixnum_value(v < 0 ? 1 : 0);
  return mrb_fixnum_value((v >> i) & 1);
}

static mrb_value d_int_coerce(mrb_state *mrb, mrb_value self) {
  mrb_value pair[2] = {mrb_get_argv(mrb)[0], self};
  return mrb_ary_new_from_values(mrb, 2, pair);
}

static mrb_bool p_fixnum_self(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_nil_p(blk) && mrb_integer_p(self);
}
static mrb_value d_int_zero_p(mrb_state *mrb, mrb_value self) { return mrb_bool_value(mrb_integer(self) == 0); }
static mrb_value d_int_pred(mrb_state *mrb, mrb_value self) {
  mrb_int v = mrb_integer(self);
  if (v == MRB_INT_MIN) return mrb_funcall_id(mrb, self, MRB_OPSYM(sub), 1, mrb_fixnum_value(1));
  return mrb_int_value(mrb, v - 1);
}
static mrb_value d_int_uminus(mrb_state *mrb, mrb_value self) {
  mrb_int v = mrb_integer(self);
  if (v == MRB_INT_MIN) return mrb_funcall_id(mrb, mrb_fixnum_value(0), MRB_OPSYM(sub), 1, self);
  return mrb_int_value(mrb, -v);
}
static mrb_bool p_flo_self(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_nil_p(blk) && mrb_float_p(self);
}
static mrb_value d_flo_uminus(mrb_state *mrb, mrb_value self) { return mrb_float_value(mrb, -mrb_float(self)); }

/* Float#%: a number, unless self is -0.0 (MRI keeps the sign) */
static mrb_bool p_flo_mod(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !mrb_nil_p(blk) || !num_p(argv[0])) return FALSE;
  mrb_float f = mrb_float(self);
  return !(f == 0.0 && signbit(f));
}

/* Float#**: an Integer, or a Float that gives a real result */
static mrb_bool p_flo_pow(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !mrb_nil_p(blk)) return FALSE;
  mrb_value o = argv[0];
  if (mrb_integer_p(o)) return TRUE;
  if (!mrb_float_p(o)) return FALSE;
  mrb_float s = mrb_float(self), e = mrb_float(o);
  return !(s < 0 && isfinite(e) && e != floor(e));
}

/* Float#round: MRI's (numeric.c flo_round) for no digits within the
   Integer range, and for 1..14 digits rounding half up */
static mrb_bool p_flo_round(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk)) return FALSE;
  mrb_float f = mrb_float(self);
  if (argc == 0 || (argc == 1 && mrb_integer_p(argv[0]) && mrb_integer(argv[0]) == 0)) {
    return isfinite(f) && fabs(f) < 4.0e18;
  }
  if (argc != 1 || !mrb_integer_p(argv[0])) return FALSE;
  mrb_int nd = mrb_integer(argv[0]);
  return nd > 0 && nd <= 14 && isfinite(f);
}

static mrb_func_t flo_round_builtin;

/* MRI's round_half_up(x, s) */
static double round_half_up(double x, double s) {
  double f, xs = x * s;
  f = round(xs);
  if (s == 1.0) return f;
  if (x > 0) {
    if ((double)((f + 0.5) / s) <= x) f += 1;
    x = f;
  }
  else {
    if ((double)((f - 0.5) / s) >= x) f -= 1;
    x = f;
  }
  return x;
}

/* MRI's float_round_overflow / float_round_underflow */
static int float_round_overflow(int ndigits, int binexp) {
  enum { float_dig = DBL_DIG + 2 };
  return ndigits >= float_dig - (binexp > 0 ? binexp / 4 : binexp / 3 - 1);
}
static int float_round_underflow(int ndigits, int binexp) {
  return ndigits < -(binexp > 0 ? binexp / 3 + 1 : binexp / 4);
}

static mrb_value d_flo_round(mrb_state *mrb, mrb_value self) {
  mrb_int argc = mrb_get_argc(mrb);
  if (argc == 0 || mrb_integer(mrb_get_argv(mrb)[0]) == 0) return flo_round_builtin(mrb, self);
  int nd = (int)mrb_integer(mrb_get_argv(mrb)[0]);
  double number = mrb_float(self);
  if (number == 0.0) return self;
  int binexp;
  frexp(number, &binexp);
  if (float_round_overflow(nd, binexp)) return self;
  if (float_round_underflow(nd, binexp)) return mrb_float_value(mrb, 0.0);
  double f = pow(10, nd);
  return mrb_float_value(mrb, round_half_up(number, f) / f);
}

/* ---- Array ---- */

/* Array#[] / #[]=: an Integer index (and value) — what the builtin and the VM's
   inline indexing answer alike */
static mrb_bool p_ary_aref(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_integer_p(argv[0]) && mrb_nil_p(blk);
}
static mrb_bool p_ary_aset(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 2 && mrb_integer_p(argv[0]) && mrb_nil_p(blk) && !mrb_frozen_p(mrb_basic_ptr(self));
}

/* Array iteration, in C as MRI's (array.c, enum.c): a block yielded each
   element in turn, the length read again at each step. Without a block, a
   lambda block for #map (MRI forces its arguments), or arguments core_ext's
   Ruby handles, the call goes on to that Ruby. */

/* A block may Fiber.yield (an Enumerator's #next runs the iteration in a
   fiber), which mruby cannot do across a C frame: the C iterators run only
   on the thread's root fiber; in a fiber the Ruby ones do. */
static inline mrb_bool root_fiber(mrb_state *mrb) { return mrb->c == mrb->root_c; }

/* the block of the call (a frame of a yield has no block slot) */
static inline mrb_value ci_blk(mrb_callinfo *ci) {
  return ci->blk ? mrb_obj_value(ci->blk) : mrb_nil_value();
}
static mrb_value cur_blk(mrb_state *mrb) {
  return ci_blk(mrb->c->ci);
}

static mrb_bool p_blk0(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_proc_p(blk) && root_fiber(mrb);
}
static mrb_bool symproc_p(const struct RProc *p);
/* a block, not a lambda (MRI forces a lambda's arguments for #map); a
   Symbol#to_proc lambda takes a yielded Array as one argument already */
static mrb_bool p_blk0_proc(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_proc_p(blk) && (!MRB_PROC_STRICT_P(mrb_proc_ptr(blk)) || symproc_p(mrb_proc_ptr(blk))) &&
         root_fiber(mrb);
}

static mrb_func_t ary_each_fn; /* our Array#each, once installed */
static mrb_func_t int_times_fn, ary_map_fn, ary_each_slice_fn, ary_each_cons_fn;
static mrb_func_t ary_first_fn, ary_last_fn, ary_first_builtin, ary_last_builtin;
static mrb_func_t range_map_fn, range_each_slice_fn, range_each_cons_fn;

/* a Symbol#to_proc block yielded one value: its public method, called
   directly (no frame for the lambda); undef when it cannot be */
static mrb_value symproc_call(mrb_state *mrb, mrb_value self);
static mrb_sym blk_sym(mrb_value blk) {
  if (!mrb_proc_p(blk)) return 0;
  struct RProc *p = mrb_proc_ptr(blk);
  if (!MRB_PROC_CFUNC_P(p) || MRB_PROC_CFUNC(p) != symproc_call || !MRB_PROC_ENV_P(p)) return 0;
  mrb_value s = MRB_PROC_ENV(p)->stack[0];
  return mrb_symbol_p(s) ? mrb_symbol(s) : 0;
}
static mrb_value yield1(mrb_state *mrb, mrb_value blk, mrb_sym sym, mrb_value e) {
  if (sym) {
    struct RClass *c = mrb_class(mrb, e);
    mrb_method_t m = mrb_method_search_vm(mrb, &c, sym);
    if (!MRB_METHOD_UNDEF_P(m)) {
      int vis = MRB_METHOD_VISIBILITY(m);
      if (vis != MRB_METHOD_PRIVATE_FL && vis != MRB_METHOD_PROTECTED_FL) {
        return mrb_funcall_with_block(mrb, e, sym, 0, NULL, mrb_nil_value());
      }
    }
  }
  return mrb_yield(mrb, blk, e);
}

/* an Array whose #each is Array's (an Enumerable method may skip calling it) */
static mrb_bool ary_plain_each(mrb_state *mrb, mrb_value self) {
  if (!mrb_array_p(self)) return FALSE;
  struct RClass *c = mrb_class(mrb, self);
  if (c == mrb->array_class && ary_each_fn) {
    mrb_method_t m = mrb_method_search_vm(mrb, &c, MRB_SYM(each));
    return MRB_METHOD_FUNC_P(m) && MRB_METHOD_FUNC(m) == ary_each_fn;
  }
  if (!ary_each_fn) return FALSE;
  mrb_method_t m = mrb_method_search_vm(mrb, &c, MRB_SYM(each));
  return MRB_METHOD_FUNC_P(m) && MRB_METHOD_FUNC(m) == ary_each_fn;
}
static mrb_bool p_enum_blk0(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_proc_p(blk) && root_fiber(mrb) && ary_plain_each(mrb, self);
}

/* ---- Enumerable over a plain Array, Hash or Integer Range ----
   core_ext's Enumerable methods (39_enum_range.rb, 04_enumerable.rb, mruby's
   enum.rb) are Ruby loops over #each; core_ext's Hash#each (07_hash.rb) and
   Range#each (17_range.rb) are Ruby too. For a receiver whose #each is one of
   our C ones, an eiter walks what that #each would yield, in the same order
   and as it does: an Array's elements (its length read again each step), a
   Hash's [key, value] pairs (of the keys it had at the start, skipping the
   ones deleted since, the value read when reached), a Range's Integers. */
enum { EK_NONE, EK_ARY, EK_HASH, EK_RANGE };
static mrb_func_t hash_each_fn, range_each_fn; /* ours, once installed */

static mrb_bool each_is(mrb_state *mrb, mrb_value self, mrb_func_t fn) {
  if (!fn) return FALSE;
  struct RClass *c = mrb_class(mrb, self);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, MRB_SYM(each));
  return !MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m) && MRB_METHOD_FUNC(m) == fn;
}
static mrb_bool int_range(mrb_value self) {
  if (!mrb_range_p(self)) return FALSE;
  struct RRange *r = mrb_range_raw_ptr(self);
  return RANGE_INITIALIZED_P(r) && mrb_fixnum_p(RANGE_BEG(r)) && mrb_fixnum_p(RANGE_END(r));
}
static int enum_kind(mrb_state *mrb, mrb_value self) {
  if (mrb_array_p(self)) return ary_plain_each(mrb, self) ? EK_ARY : EK_NONE;
  if (mrb_hash_p(self)) return each_is(mrb, self, hash_each_fn) ? EK_HASH : EK_NONE;
  if (int_range(self)) return each_is(mrb, self, range_each_fn) ? EK_RANGE : EK_NONE;
  return EK_NONE;
}

typedef struct {
  int kind;
  mrb_bool done, has_val;
  mrb_bool pair2; /* a Hash's pair goes to the block as two values */
  mrb_value src, keys, vals; /* a Hash's keys and values at the start */
  mrb_value k, v, val; /* a Hash's key and value; the element */
  mrb_int i, cur, last;
  struct oruby_hash_cursor hcur;
} eiter;

/* a block that takes a yielded [key, value] as it takes key, value: a proc
   (not a lambda) of 2 or more required parameters and no keywords */
static mrb_bool blk_pair2(mrb_value blk) {
  if (!mrb_proc_p(blk)) return FALSE;
  const struct RProc *p = mrb_proc_ptr(blk);
  if (MRB_PROC_CFUNC_P(p) || MRB_PROC_STRICT_P(p)) return FALSE;
  const mrb_irep *irep = p->body.irep;
  if (!irep || irep->ilen < 4 || irep->iseq[0] != OP_ENTER) return FALSE;
  mrb_aspec a = (mrb_aspec)PEEK_W(irep->iseq + 1);
  return MRB_ASPEC_REQ(a) >= 2 && MRB_ASPEC_KEY(a) == 0 && !MRB_ASPEC_KDICT(a);
}

/* before the caller's arena save: a Hash's keys stay protected */
static void eiter_init(mrb_state *mrb, eiter *it, mrb_value self, int kind) {
  it->kind = kind;
  it->src = self;
  it->keys = it->vals = mrb_nil_value();
  it->i = 0;
  it->done = FALSE;
  it->has_val = FALSE;
  it->pair2 = FALSE;
  it->k = it->v = it->val = mrb_nil_value();
  if (kind == EK_HASH) {
    it->keys = mrb_hash_keys(mrb, self);
    it->vals = mrb_hash_values(mrb, self);
    memset(&it->hcur, 0, sizeof(it->hcur));
  }
  if (kind == EK_RANGE) {
    struct RRange *r = mrb_range_raw_ptr(self);
    it->cur = mrb_integer(RANGE_BEG(r));
    it->last = mrb_integer(RANGE_END(r));
    if (RANGE_EXCL(r)) {
      if (it->last == MRB_INT_MIN) it->done = TRUE;
      else it->last--;
    }
    if (it->cur > it->last) it->done = TRUE;
  }
}
/* a Hash iterated over (hash_iter_call) that has its keys and values of
   the start: with a key added, replaced or rehashed raising, a size of the
   start means none was deleted, and ORUBY_HASH_ITER_WRITTEN tells of a value
   stored (hash.c, ORubyVMCompat.hash_iteration). Otherwise each key's value
   is read again. */
static inline mrb_bool hash_unchanged(mrb_state *mrb, mrb_value h, mrb_int n) {
  uint32_t f = mrb_hash_ptr(h)->flags;
  return (f & (ORUBY_HASH_ITERATING | ORUBY_HASH_ITER_WRITTEN)) == ORUBY_HASH_ITERATING && mrb_hash_size(mrb, h) == n;
}

/* the next element; a Hash's pair is made when asked for (eiter_val) */
/* a Hash's next pair, of the keys it had at the start (out of line: it keeps
   eiter_step small enough to inline for Arrays and Ranges) */
static __attribute__((noinline)) mrb_bool eiter_hash_step(mrb_state *mrb, eiter *it) {
  while (it->i < RARRAY_LEN(it->keys)) {
    mrb_int i = it->i++;
    mrb_value k = RARRAY_PTR(it->keys)[i];
    if (hash_unchanged(mrb, it->src, RARRAY_LEN(it->keys))) {
      it->k = k;
      it->v = RARRAY_PTR(it->vals)[i];
      it->has_val = FALSE;
      return TRUE;
    }
    mrb_value v = mrb_undef_value();
    if (mrb_hash_ptr(it->src)->flags & ORUBY_HASH_ITERATING) oruby_hash_iter_value(mrb, it->src, it->keys, i, &it->hcur, &v);
    else v = mrb_hash_fetch(mrb, it->src, k, v);
    if (!mrb_undef_p(v)) {
      it->k = k;
      it->v = v;
      it->has_val = FALSE;
      /* the block may delete it: the pair can still be made after */
      if (!mrb_immediate_p(v)) mrb_gc_protect(mrb, v);
      return TRUE;
    }
  }
  return FALSE;
}
static mrb_bool eiter_step(mrb_state *mrb, eiter *it) {
  switch (it->kind) {
  case EK_ARY:
    if (it->i >= RARRAY_LEN(it->src)) return FALSE;
    it->val = RARRAY_PTR(it->src)[it->i++];
    it->has_val = TRUE;
    return TRUE;
  case EK_HASH:
    return eiter_hash_step(mrb, it);
  case EK_RANGE:
    if (it->done) return FALSE;
    it->val = mrb_int_value(mrb, it->cur);
    it->has_val = TRUE;
    if (it->cur == it->last) it->done = TRUE;
    else it->cur++;
    return TRUE;
  }
  return FALSE;
}
static mrb_value eiter_val(mrb_state *mrb, eiter *it) {
  if (!it->has_val) {
    it->val = mrb_assoc_new(mrb, it->k, it->v);
    it->has_val = TRUE;
  }
  return it->val;
}
static mrb_bool eiter_next(mrb_state *mrb, eiter *it, mrb_value *out) {
  if (!eiter_step(mrb, it)) return FALSE;
  *out = eiter_val(mrb, it);
  return TRUE;
}
/* yield the element, as #each yields it */
static mrb_value eiter_yield(mrb_state *mrb, eiter *it, mrb_value blk, mrb_sym sym) {
  if (it->pair2 && !it->has_val) {
    mrb_value kv[2] = {it->k, it->v};
    return mrb_yield_argv(mrb, blk, 2, kv);
  }
  return yield1(mrb, blk, sym, eiter_val(mrb, it));
}
static inline void protect2(mrb_state *mrb, int ai, mrb_value a, mrb_value b) {
  mrb_gc_arena_restore(mrb, ai);
  if (!mrb_immediate_p(a)) mrb_gc_protect(mrb, a);
  if (!mrb_immediate_p(b)) mrb_gc_protect(mrb, b);
}

/* predicates: a plain receiver, on the root fiber, and ... */
static mrb_bool p_e_blk(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_proc_p(blk) && root_fiber(mrb) && enum_kind(mrb, self) != EK_NONE;
}
/* (#map calls the block as a proc, by its arity: a lambda goes to Ruby) */
static mrb_bool p_e_map(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_blk0_proc(mrb, self, argc, argv, blk) && enum_kind(mrb, self) != EK_NONE;
}
/* (any?/all?/none? without a pattern, with or without a block) */
static mrb_bool p_e_quant(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && (mrb_nil_p(blk) || (mrb_proc_p(blk) && root_fiber(mrb))) && enum_kind(mrb, self) != EK_NONE;
}
static mrb_bool p_e_obj(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_proc_p(blk) && root_fiber(mrb) && enum_kind(mrb, self) != EK_NONE;
}
/* (each_slice/each_cons of an Integer size: another is converted, or raises, in Ruby) */
static mrb_bool p_e_n(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_fixnum_p(argv[0]) && mrb_integer(argv[0]) > 0 && mrb_proc_p(blk) && root_fiber(mrb) &&
         enum_kind(mrb, self) != EK_NONE;
}
static mrb_bool p_hash_each(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_proc_p(blk) && root_fiber(mrb) && mrb_hash_p(self);
}
/* Hash#first: the first pair, without the keys and values of all */
static mrb_bool p_hash_first(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_hash_p(self) && each_is(mrb, self, hash_each_fn);
}
static mrb_value d_hash_first(mrb_state *mrb, mrb_value self) {
  mrb_value k, v;
  if (!oruby_hash_first(mrb, self, &k, &v)) return mrb_nil_value();
  return mrb_assoc_new(mrb, k, v);
}
static mrb_bool p_range_each(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_proc_p(blk) && root_fiber(mrb) && int_range(self);
}

static mrb_value e_each(mrb_state *mrb, mrb_value self, int kind) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  eiter it;
  eiter_init(mrb, &it, self, kind);
  if (kind == EK_HASH && !sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    mrb_bool p2 = blk_pair2(blk);
    vit.kind = ORB_ITER_HASH_EACH;
    vit.i = 0;
    vit.mode = p2 ? 1 : 0;
    vit.yield_argc = p2 ? 2 : 1;
    vit.src = self;
    vit.keys = it.keys;
    vit.vals = it.vals;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  it.pair2 = blk_pair2(blk);
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_step(mrb, &it)) {
    eiter_yield(mrb, &it, blk, sym);
    mrb_gc_arena_restore(mrb, ai);
  }
  return self;
}
static mrb_value d_hash_each(mrb_state *mrb, mrb_value self) { return e_each(mrb, self, EK_HASH); }
/* Hash#each_key (0) / #each_value (1): the one or the other of each pair */
static mrb_value hash_each_kv(mrb_state *mrb, mrb_value self, int which) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  eiter it;
  eiter_init(mrb, &it, self, EK_HASH);
  if (!sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_HASH_EACH;
    vit.i = 0;
    vit.mode = which ? 3 : 2;
    vit.yield_argc = 1;
    vit.src = self;
    vit.keys = it.keys;
    vit.vals = it.vals;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_step(mrb, &it)) {
    yield1(mrb, blk, sym, which ? it.v : it.k);
    mrb_gc_arena_restore(mrb, ai);
  }
  return self;
}
static mrb_value d_hash_each_key(mrb_state *mrb, mrb_value self) { return hash_each_kv(mrb, self, 0); }
static mrb_value d_hash_each_value(mrb_state *mrb, mrb_value self) { return hash_each_kv(mrb, self, 1); }

/* MRI's iter_lev: while a block iterates over a Hash, adding a key to it
   raises (hash.c, ORubyVMCompat.hash_iteration). The outermost iteration
   sets ORUBY_HASH_ITERATING and clears it however it ends; a nested one
   over the same Hash leaves it to that one. core_ext's Ruby iterators do the
   same with Hash#__oruby_iter_lock / __oruby_iter_unlock. */
static mrb_value hash_iter_call(mrb_state *mrb, mrb_value self, mrb_func_t fn) {
  if (!mrb_hash_p(self)) return fn(mrb, self);
  struct RHash *h = mrb_hash_ptr(self);
  if (h->flags & ORUBY_HASH_ITERATING) return fn(mrb, self);
  h->flags |= ORUBY_HASH_ITERATING;
  struct mrb_jmpbuf *prev = mrb->jmp, c_jmp;
  mrb_value r = mrb_nil_value();
  MRB_TRY(&c_jmp) {
    mrb->jmp = &c_jmp;
    r = fn(mrb, self);
    mrb->jmp = prev;
  }
  MRB_CATCH(&c_jmp) {
    mrb->jmp = prev;
    h->flags &= ~(ORUBY_HASH_ITERATING | ORUBY_HASH_ITER_WRITTEN);
    MRB_THROW(prev);
  }
  MRB_END_EXC(&c_jmp);
  h->flags &= ~(ORUBY_HASH_ITERATING | ORUBY_HASH_ITER_WRITTEN);
  return r;
}
/* true when this call set the flag: the caller's ensure clears it then */
static mrb_value hash_iter_lock_m(mrb_state *mrb, mrb_value self) {
  struct RHash *h = mrb_hash_ptr(self);
  if (h->flags & ORUBY_HASH_ITERATING) return mrb_false_value();
  h->flags |= ORUBY_HASH_ITERATING;
  return mrb_true_value();
}
static mrb_value hash_iter_unlock_m(mrb_state *mrb, mrb_value self) {
  mrb_hash_ptr(self)->flags &= ~(ORUBY_HASH_ITERATING | ORUBY_HASH_ITER_WRITTEN);
  return mrb_nil_value();
}
/* __oruby_iter_value(keys, i, cur): keys[i]'s value now, or cur when it was
   deleted; cur keeps the place in the entries (oruby_hash_iter_value) */
static mrb_value hash_iter_value_m(mrb_state *mrb, mrb_value self) {
  mrb_value keys, cur, v;
  mrb_int i;
  mrb_get_args(mrb, "AiA", &keys, &i, &cur);
  if (!(mrb_hash_ptr(self)->flags & ORUBY_HASH_ITERATING)) return mrb_hash_fetch(mrb, self, mrb_ary_ref(mrb, keys, i), cur);
  struct oruby_hash_cursor c = {NULL, 0, 0, 0};
  oruby_hash_cursor_at(self, &c, (uint32_t)mrb_integer(mrb_ary_ref(mrb, cur, 0)), mrb_integer(mrb_ary_ref(mrb, cur, 1)));
  mrb_bool found = oruby_hash_iter_value(mrb, self, keys, i, &c, &v);
  mrb_ary_set(mrb, cur, 0, mrb_fixnum_value(c.entry));
  mrb_ary_set(mrb, cur, 1, mrb_fixnum_value(c.key));
  return found ? v : cur;
}
static mrb_value d_range_each(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  if (!sym) {
    struct RRange *r = mrb_range_raw_ptr(self);
    mrb_int beg = mrb_integer(RANGE_BEG(r));
    mrb_int last = mrb_integer(RANGE_END(r));
    if (RANGE_EXCL(r)) {
      if (last == MRB_INT_MIN) return self;
      last--;
    }
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_INT_UPTO;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.cur = beg;
    vit.last = last;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  return e_each(mrb, self, EK_RANGE);
}

static mrb_value d_e_map(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  int kind = enum_kind(mrb, self);
  if (!sym && kind == EK_RANGE) {
    struct RRange *r = mrb_range_raw_ptr(self);
    mrb_int beg = mrb_integer(RANGE_BEG(r));
    mrb_int last = mrb_integer(RANGE_END(r));
    mrb_bool done = FALSE;
    if (RANGE_EXCL(r)) {
      if (last == MRB_INT_MIN) done = TRUE;
      else last--;
    }
    if (beg > last) done = TRUE;
    mrb_value out = mrb_ary_new(mrb);
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_RANGE_MAP;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.out = out;
    vit.cur = beg;
    vit.last = last;
    vit.done = done;
    vit.cur_elem = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  mrb_value out = mrb_ary_new(mrb);
  eiter it;
  eiter_init(mrb, &it, self, kind);
  it.pair2 = blk_pair2(blk);
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_step(mrb, &it)) {
    mrb_ary_push(mrb, out, eiter_yield(mrb, &it, blk, sym));
    mrb_gc_arena_restore(mrb, ai);
  }
  return out;
}

/* select/reject (0, 1) and partition (2) */
static mrb_value e_filter(mrb_state *mrb, mrb_value self, int mode) {
  mrb_value blk = cur_blk(mrb), e;
  mrb_sym sym = blk_sym(blk);
  int kind = enum_kind(mrb, self);
  if (!sym && kind == EK_RANGE) {
    struct RRange *r = mrb_range_raw_ptr(self);
    mrb_int beg = mrb_integer(RANGE_BEG(r));
    mrb_int last = mrb_integer(RANGE_END(r));
    mrb_bool done = FALSE;
    if (RANGE_EXCL(r)) {
      if (last == MRB_INT_MIN) done = TRUE;
      else last--;
    }
    if (beg > last) done = TRUE;
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_RANGE_FILTER;
    vit.i = 0;
    vit.mode = mode;
    vit.yield_argc = 1;
    vit.src = self;
    vit.out = mrb_ary_new(mrb);
    vit.out2 = mode == 2 ? mrb_ary_new(mrb) : mrb_nil_value();
    vit.cur = beg;
    vit.last = last;
    vit.done = done;
    vit.cur_elem = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  if (!sym && kind == EK_ARY && mode == 2) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_FILTER;
    vit.i = 0;
    vit.mode = 2;
    vit.yield_argc = 1;
    vit.src = self;
    vit.out = mrb_ary_new(mrb);
    vit.out2 = mrb_ary_new(mrb);
    vit.cur_elem = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  mrb_value t = mrb_ary_new(mrb), f = mode == 2 ? mrb_ary_new(mrb) : mrb_nil_value();
  eiter it;
  eiter_init(mrb, &it, self, kind);
  int ai = mrb_gc_arena_save(mrb);
  it.pair2 = blk_pair2(blk);
  while (eiter_step(mrb, &it)) {
    mrb_bool ok = mrb_test(eiter_yield(mrb, &it, blk, sym));
    e = eiter_val(mrb, &it);
    if (mode == 2) mrb_ary_push(mrb, ok ? t : f, e);
    else if (ok == (mode == 0)) mrb_ary_push(mrb, t, e);
    mrb_gc_arena_restore(mrb, ai);
  }
  if (mode == 2) return mrb_assoc_new(mrb, t, f);
  return t;
}
static mrb_value d_e_select(mrb_state *mrb, mrb_value self) { return e_filter(mrb, self, 0); }
static mrb_value d_e_reject(mrb_state *mrb, mrb_value self) { return e_filter(mrb, self, 1); }
static mrb_value d_e_partition(mrb_state *mrb, mrb_value self) { return e_filter(mrb, self, 2); }

static mrb_value d_e_find(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  int kind = enum_kind(mrb, self);
  if (!sym && kind == EK_RANGE) {
    struct RRange *r = mrb_range_raw_ptr(self);
    mrb_int beg = mrb_integer(RANGE_BEG(r));
    mrb_int last = mrb_integer(RANGE_END(r));
    mrb_bool done = FALSE;
    if (RANGE_EXCL(r)) {
      if (last == MRB_INT_MIN) done = TRUE;
      else last--;
    }
    if (beg > last) done = TRUE;
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_RANGE_FIND;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.cur = beg;
    vit.last = last;
    vit.done = done;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  eiter it;
  eiter_init(mrb, &it, self, kind);
  int ai = mrb_gc_arena_save(mrb);
  it.pair2 = blk_pair2(blk);
  while (eiter_step(mrb, &it)) {
    if (mrb_test(eiter_yield(mrb, &it, blk, sym))) return eiter_val(mrb, &it);
    mrb_gc_arena_restore(mrb, ai);
  }
  return mrb_nil_value();
}

/* any? (0), all? (1), none? (2) */
static mrb_value e_quant(mrb_state *mrb, mrb_value self, int mode) {
  mrb_value blk = cur_blk(mrb);
  mrb_bool has_blk = mrb_proc_p(blk);
  mrb_sym sym = has_blk ? blk_sym(blk) : 0;
  int kind = enum_kind(mrb, self);
  if (has_blk && !sym) {
    if (kind == EK_ARY) {
      struct oruby_vm_iter vit;
      mrb_value res;
      vit.kind = ORB_ITER_ARY_QUANT;
      vit.i = 0;
      vit.mode = mode;
      vit.yield_argc = 1;
      vit.src = self;
      vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
      if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
    }
    else if (kind == EK_RANGE) {
      struct RRange *r = mrb_range_raw_ptr(self);
      mrb_int beg = mrb_integer(RANGE_BEG(r));
      mrb_int last = mrb_integer(RANGE_END(r));
      mrb_bool done = FALSE;
      if (RANGE_EXCL(r)) {
        if (last == MRB_INT_MIN) done = TRUE;
        else last--;
      }
      if (beg > last) done = TRUE;
      struct oruby_vm_iter vit;
      mrb_value res;
      vit.kind = ORB_ITER_RANGE_QUANT;
      vit.i = 0;
      vit.mode = mode;
      vit.yield_argc = 1;
      vit.src = self;
      vit.cur = beg;
      vit.last = last;
      vit.done = done;
      vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
      if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
    }
  }
  eiter it;
  eiter_init(mrb, &it, self, kind);
  int ai = mrb_gc_arena_save(mrb);
  it.pair2 = blk_pair2(blk);
  while (eiter_step(mrb, &it)) {
    /* (a Hash's pair is true) */
    mrb_bool t = has_blk ? mrb_test(eiter_yield(mrb, &it, blk, sym)) : (it.kind == EK_HASH || mrb_test(it.val));
    if (mode == 0 && t) return mrb_true_value();
    if (mode == 1 && !t) return mrb_false_value();
    if (mode == 2 && t) return mrb_false_value();
    mrb_gc_arena_restore(mrb, ai);
  }
  return mrb_bool_value(mode != 0);
}
static mrb_value d_e_any(mrb_state *mrb, mrb_value self) { return e_quant(mrb, self, 0); }
static mrb_value d_e_all(mrb_state *mrb, mrb_value self) { return e_quant(mrb, self, 1); }
static mrb_value d_e_none(mrb_state *mrb, mrb_value self) { return e_quant(mrb, self, 2); }

static mrb_value d_e_each_with_index(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb), e;
  int kind = enum_kind(mrb, self);
  if (kind == EK_RANGE) {
    struct RRange *r = mrb_range_raw_ptr(self);
    mrb_int beg = mrb_integer(RANGE_BEG(r));
    mrb_int last = mrb_integer(RANGE_END(r));
    mrb_bool done = FALSE;
    if (RANGE_EXCL(r)) {
      if (last == MRB_INT_MIN) done = TRUE;
      else last--;
    }
    if (beg > last) done = TRUE;
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_RANGE_EACH_INDEX;
    vit.i = 0;
    vit.yield_argc = 2;
    vit.src = self;
    vit.cur = beg;
    vit.last = last;
    vit.count = 0;
    vit.done = done;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  eiter it;
  eiter_init(mrb, &it, self, kind);
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; eiter_next(mrb, &it, &e); i++) {
    mrb_value v[2] = {e, mrb_fixnum_value(i)};
    mrb_yield_argv(mrb, blk, 2, v);
    mrb_gc_arena_restore(mrb, ai);
  }
  return self;
}
static mrb_value d_e_each_with_object(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb), e;
  mrb_value memo = mrb_get_argv(mrb)[0];
  int kind = enum_kind(mrb, self);
  if (kind == EK_ARY) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_EACH_OBJ;
    vit.i = 0;
    vit.yield_argc = 2;
    vit.src = self;
    vit.out = memo;
    vit.cur_elem = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  else if (kind == EK_RANGE) {
    struct RRange *r = mrb_range_raw_ptr(self);
    mrb_int beg = mrb_integer(RANGE_BEG(r));
    mrb_int last = mrb_integer(RANGE_END(r));
    mrb_bool done = FALSE;
    if (RANGE_EXCL(r)) {
      if (last == MRB_INT_MIN) done = TRUE;
      else last--;
    }
    if (beg > last) done = TRUE;
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_RANGE_EACH_OBJ;
    vit.i = 0;
    vit.yield_argc = 2;
    vit.src = self;
    vit.out = memo;
    vit.cur = beg;
    vit.last = last;
    vit.done = done;
    vit.cur_elem = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  eiter it;
  eiter_init(mrb, &it, self, kind);
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_next(mrb, &it, &e)) {
    mrb_value v[2] = {e, memo};
    mrb_yield_argv(mrb, blk, 2, v);
    mrb_gc_arena_restore(mrb, ai);
  }
  return memo;
}

static mrb_value d_e_group_by(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb), e;
  mrb_sym sym = blk_sym(blk);
  mrb_value h = mrb_hash_new(mrb);
  eiter it;
  eiter_init(mrb, &it, self, enum_kind(mrb, self));
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_next(mrb, &it, &e)) {
    mrb_value k = yield1(mrb, blk, sym, e);
    mrb_value g = mrb_hash_fetch(mrb, h, k, mrb_undef_value());
    if (mrb_undef_p(g)) {
      g = mrb_ary_new(mrb);
      mrb_hash_set(mrb, h, k, g);
    }
    mrb_ary_push(mrb, g, e);
    mrb_gc_arena_restore(mrb, ai);
  }
  return h;
}

/* rb_cmperr for a <=> that answered nil (build-time array.c,
   mruby_vm_compat.rb) */
mrb_noreturn void oruby_cmperr(mrb_state *mrb, mrb_value a, mrb_value b);

/* min_by (-1) / max_by (1): the first element of the least/greatest key */
static mrb_value e_by(mrb_state *mrb, mrb_value self, int dir) {
  mrb_value blk = cur_blk(mrb), e;
  mrb_sym sym = blk_sym(blk);
  mrb_value best = mrb_nil_value(), best_k = mrb_nil_value();
  mrb_bool found = FALSE;
  eiter it;
  eiter_init(mrb, &it, self, enum_kind(mrb, self));
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_next(mrb, &it, &e)) {
    mrb_value k = yield1(mrb, blk, sym, e);
    if (!found) {
      best = e;
      best_k = k;
      found = TRUE;
    }
    else {
      mrb_value c = mrb_funcall_argv(mrb, k, MRB_OPSYM(cmp), 1, &best_k);
      if (mrb_nil_p(c)) oruby_cmperr(mrb, k, best_k);
      mrb_bool better;
      if (mrb_integer_p(c)) better = dir < 0 ? mrb_integer(c) < 0 : mrb_integer(c) > 0;
      else {
        mrb_value zero = mrb_fixnum_value(0);
        better = mrb_test(mrb_funcall_argv(mrb, c, dir < 0 ? MRB_OPSYM(lt) : MRB_OPSYM(gt), 1, &zero));
      }
      if (better) {
        best = e;
        best_k = k;
      }
    }
    protect2(mrb, ai, best, best_k);
  }
  return best;
}
static mrb_value d_e_min_by(mrb_state *mrb, mrb_value self) { return e_by(mrb, self, -1); }
static mrb_value d_e_max_by(mrb_state *mrb, mrb_value self) { return e_by(mrb, self, 1); }

/* as MRI, an Array's slices are no larger than it is at the start (which only
   shows when the block adds to it) */
static mrb_int slice_size(mrb_value ary, mrb_int n) {
  mrb_int len = RARRAY_LEN(ary);
  return len > 0 && n > len ? len : n;
}
/* each_slice(n): n at a time, a new Array each; the rest last */
static mrb_value d_e_each_slice(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb), e;
  mrb_sym sym = blk_sym(blk);
  mrb_int n = mrb_integer(mrb_get_argv(mrb)[0]);
  int kind = enum_kind(mrb, self);
  if (kind == EK_ARY) {
    n = slice_size(self, n);
    if (!sym) {
      struct oruby_vm_iter vit;
      mrb_value res;
      vit.kind = ORB_ITER_ARY_EACH_SLICE;
      vit.i = 0;
      vit.yield_argc = 1;
      vit.src = self;
      vit.step_n = n;
      vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
      if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
    }
    int ai = mrb_gc_arena_save(mrb);
    for (mrb_int i = 0, chunk = n; chunk == n && i < RARRAY_LEN(self); i += n) {
      mrb_int rem = RARRAY_LEN(self) - i;
      chunk = rem < n ? rem : n;
      yield1(mrb, blk, sym, mrb_ary_new_from_values(mrb, chunk, RARRAY_PTR(self) + i));
      mrb_gc_arena_restore(mrb, ai);
    }
    return self;
  }
  if (kind == EK_RANGE && !sym) {
    struct RRange *r = mrb_range_raw_ptr(self);
    mrb_int beg = mrb_integer(RANGE_BEG(r));
    mrb_int last = mrb_integer(RANGE_END(r));
    mrb_bool done = FALSE;
    if (RANGE_EXCL(r)) {
      if (last == MRB_INT_MIN) done = TRUE;
      else last--;
    }
    if (beg > last) done = TRUE;
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_RANGE_EACH_SLICE;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.cur = beg;
    vit.last = last;
    vit.step_n = n;
    vit.done = done;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  eiter it;
  eiter_init(mrb, &it, self, kind);
  int ai = mrb_gc_arena_save(mrb);
  mrb_int capa = n < 1024 ? n : 1024; /* n is only the most there can be */
  mrb_value buf = mrb_ary_new_capa(mrb, capa);
  while (eiter_next(mrb, &it, &e)) {
    mrb_ary_push(mrb, buf, e);
    if (RARRAY_LEN(buf) == n) {
      yield1(mrb, blk, sym, buf);
      mrb_gc_arena_restore(mrb, ai);
      buf = mrb_ary_new_capa(mrb, capa);
    }
  }
  if (RARRAY_LEN(buf) > 0) yield1(mrb, blk, sym, buf);
  return self;
}
/* each_cons(n) of Enumerable: a copy of the last n each step */
static mrb_value d_e_each_cons(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb), e;
  mrb_sym sym = blk_sym(blk);
  mrb_int n = mrb_integer(mrb_get_argv(mrb)[0]);
  int kind = enum_kind(mrb, self);
  if (kind == EK_ARY && !sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_EACH_CONS;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.step_n = n;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  eiter it;
  eiter_init(mrb, &it, self, kind);
  mrb_value buf = mrb_ary_new(mrb);
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_next(mrb, &it, &e)) {
    mrb_ary_push(mrb, buf, e);
    if (RARRAY_LEN(buf) > n) mrb_ary_shift(mrb, buf);
    if (RARRAY_LEN(buf) == n) yield1(mrb, blk, sym, mrb_ary_new_from_values(mrb, n, RARRAY_PTR(buf)));
    mrb_gc_arena_restore(mrb, ai);
  }
  return self;
}
static mrb_bool p_int_times(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_proc_p(blk) && root_fiber(mrb) && mrb_fixnum_p(self);
}
static mrb_value d_int_times(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_int n = mrb_integer(self);
  if (n <= 0) return self;
  struct oruby_vm_iter vit;
  mrb_value res;
  vit.kind = ORB_ITER_INT_TIMES;
  vit.i = 0;
  vit.yield_argc = 1;
  vit.src = self;
  vit.last = n;
  vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
  if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < n; i++) {
    mrb_yield(mrb, blk, mrb_int_value(mrb, i));
    if ((i & 63) == 63) mrb_gc_arena_restore(mrb, ai);
  }
  return self;
}

static mrb_bool p_int_upto_downto(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_proc_p(blk) && root_fiber(mrb) && mrb_fixnum_p(self) && mrb_fixnum_p(argv[0]);
}
static mrb_value d_int_upto(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_int beg = mrb_integer(self);
  mrb_int lim = mrb_integer(mrb_get_argv(mrb)[0]);
  if (beg > lim) return self;
  struct oruby_vm_iter vit;
  mrb_value res;
  vit.kind = ORB_ITER_INT_UPTO;
  vit.i = 0;
  vit.yield_argc = 1;
  vit.src = self;
  vit.cur = beg;
  vit.last = lim;
  vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
  if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = beg; i <= lim; i++) {
    mrb_yield(mrb, blk, mrb_int_value(mrb, i));
    if ((i & 63) == 63) mrb_gc_arena_restore(mrb, ai);
    if (i == lim) break;
  }
  return self;
}
static mrb_value d_int_downto(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_int beg = mrb_integer(self);
  mrb_int lim = mrb_integer(mrb_get_argv(mrb)[0]);
  if (beg < lim) return self;
  struct oruby_vm_iter vit;
  mrb_value res;
  vit.kind = ORB_ITER_INT_DOWNTO;
  vit.i = 0;
  vit.yield_argc = 1;
  vit.src = self;
  vit.cur = beg;
  vit.last = lim;
  vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
  if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = beg; i >= lim; i--) {
    mrb_yield(mrb, blk, mrb_int_value(mrb, i));
    if ((i & 63) == 63) mrb_gc_arena_restore(mrb, ai);
    if (i == lim) break;
  }
  return self;
}

static mrb_value d_ary_each(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  if (!sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_EACH;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) yield1(mrb, blk, sym, RARRAY_PTR(self)[i]);
  return self;
}
static mrb_value d_ary_map(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  mrb_value out = mrb_ary_new_capa(mrb, RARRAY_LEN(self));
  if (!sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_MAP;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.out = out;
    vit.cur_elem = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value v = yield1(mrb, blk, sym, RARRAY_PTR(self)[i]);
    mrb_ary_push(mrb, out, v);
  }
  return out;
}
static mrb_value ary_filter(mrb_state *mrb, mrb_value self, mrb_bool keep) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  mrb_value out = mrb_ary_new(mrb);
  if (!sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_FILTER;
    vit.i = 0;
    vit.mode = keep ? 0 : 1;
    vit.yield_argc = 1;
    vit.src = self;
    vit.out = out;
    vit.cur_elem = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value e = RARRAY_PTR(self)[i];
    if (mrb_test(yield1(mrb, blk, sym, e)) == keep) mrb_ary_push(mrb, out, e);
  }
  return out;
}
static mrb_value d_ary_select(mrb_state *mrb, mrb_value self) { return ary_filter(mrb, self, TRUE); }
static mrb_value d_ary_reject(mrb_state *mrb, mrb_value self) { return ary_filter(mrb, self, FALSE); }

static mrb_value d_ary_each_with_index(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  struct oruby_vm_iter vit;
  mrb_value res;
  vit.kind = ORB_ITER_ARY_EACH_INDEX;
  vit.i = 0;
  vit.yield_argc = 2;
  vit.src = self;
  vit.count = 0;
  vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
  if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value v[2] = {RARRAY_PTR(self)[i], mrb_fixnum_value(i)};
    mrb_yield_argv(mrb, blk, 2, v);
  }
  return self;
}
static mrb_value d_ary_find(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  if (!sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_FIND;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value e = RARRAY_PTR(self)[i];
    if (mrb_test(yield1(mrb, blk, sym, e))) return e;
  }
  return mrb_nil_value();
}

/* Array#count: no argument (its size), or a block */
static mrb_bool p_ary_count(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && (mrb_nil_p(blk) || root_fiber(mrb));
}
static mrb_value d_ary_count(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  if (mrb_nil_p(blk)) return mrb_fixnum_value(RARRAY_LEN(self));
  mrb_sym sym = blk_sym(blk);
  if (!sym) {
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_COUNT;
    vit.i = 0;
    vit.yield_argc = 1;
    vit.src = self;
    vit.count = 0;
    vit.cur_elem = vit.out = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  mrb_int n = 0;
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    if (mrb_test(yield1(mrb, blk, sym, RARRAY_PTR(self)[i]))) n++;
  }
  return mrb_fixnum_value(n);
}

#define ORB_ENC_UTF8 0
#define ORB_ENC_BINARY 1
static mrb_bool str_tagged(mrb_state *mrb, mrb_value s);
static mrb_bool str_tagged_us_ascii(mrb_state *mrb, mrb_value s);
static mrb_bool ascii_only(mrb_value s);

/* Array#uniq without a block: the first of each eql? group (as MRI, by a Hash) */
/* elements whose #hash and #eql? mruby's Hash uses as MRI's would */
static mrb_bool plain_key(mrb_state *mrb, mrb_value v) {
  switch (mrb_type(v)) {
  case MRB_TT_FALSE: case MRB_TT_TRUE: case MRB_TT_INTEGER: case MRB_TT_FLOAT: case MRB_TT_SYMBOL:
    return TRUE;
  case MRB_TT_STRING:
    /* mruby's Hash compares the bytes alone: "é" is not eql? to "é".b */
    return mrb_obj_class(mrb, v) == mrb->string_class && (RSTR_ENCODING(mrb_str_ptr(v)) != ORB_ENC_BINARY || ascii_only(v));
  default:
    return FALSE;
  }
}
static mrb_bool p_ary_uniq(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 0 || !mrb_nil_p(blk)) return FALSE;
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) if (!plain_key(mrb, RARRAY_PTR(self)[i])) return FALSE;
  return TRUE;
}
static mrb_value d_ary_uniq(mrb_state *mrb, mrb_value self) {
  mrb_value h = mrb_hash_new(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value e = RARRAY_PTR(self)[i];
    if (!mrb_hash_key_p(mrb, h, e)) mrb_hash_set(mrb, h, e, e);
  }
  return mrb_hash_values(mrb, h);
}

/* Array#| of two Arrays: the first of each eql? group. Floats go to Ruby: a
   NaN is eql? only to itself, which a Hash does not see. */
static mrb_bool p_ary_or(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !mrb_nil_p(blk) || !mrb_array_p(argv[0])) return FALSE;
  for (int k = 0; k < 2; k++) {
    mrb_value a = k ? argv[0] : self;
    for (mrb_int i = 0; i < RARRAY_LEN(a); i++) {
      mrb_value e = RARRAY_PTR(a)[i];
      if (mrb_float_p(e) || !plain_key(mrb, e)) return FALSE;
    }
  }
  return TRUE;
}
static mrb_value d_ary_or(mrb_state *mrb, mrb_value self) {
  mrb_value other = mrb_get_argv(mrb)[0];
  mrb_value h = mrb_hash_new(mrb), out = mrb_ary_new_capa(mrb, RARRAY_LEN(self) + RARRAY_LEN(other));
  int ai = mrb_gc_arena_save(mrb);
  for (int k = 0; k < 2; k++) {
    mrb_value a = k ? other : self;
    for (mrb_int i = 0; i < RARRAY_LEN(a); i++) {
      mrb_value e = RARRAY_PTR(a)[i];
      if (mrb_hash_key_p(mrb, h, e)) continue;
      mrb_hash_set(mrb, h, e, mrb_true_value());
      mrb_ary_push(mrb, out, e); /* the element itself, not the key's copy */
      mrb_gc_arena_restore(mrb, ai);
    }
  }
  return out;
}

/* Array#concat of one other Array */
static mrb_bool p_ary_concat(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_array_p(argv[0]) && !mrb_obj_eq(mrb, argv[0], self) && !mrb_frozen_p(mrb_basic_ptr(self));
}
static mrb_value d_ary_concat(mrb_state *mrb, mrb_value self) {
  mrb_ary_concat(mrb, self, mrb_get_argv(mrb)[0]);
  return self;
}

/* Array#fetch(Integer), Hash#fetch(key): with a default or a block, not
   both (a warning); a miss without either raises in Ruby */
static mrb_bool p_fetch(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (mrb_nil_p(blk)) return argc == 1 || argc == 2;
  return argc == 1 && mrb_proc_p(blk) && root_fiber(mrb);
}
static mrb_value fetch_miss(mrb_state *mrb, mrb_value key) {
  mrb_value blk = cur_blk(mrb);
  if (!mrb_nil_p(blk)) return mrb_yield(mrb, blk, key);
  return mrb_get_argc(mrb) == 2 ? mrb_get_argv(mrb)[1] : mrb_undef_value();
}
static mrb_bool p_ary_fetch(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_fetch(mrb, self, argc, argv, blk) && mrb_integer_p(argv[0]);
}
static mrb_value d_ary_fetch(mrb_state *mrb, mrb_value self) {
  mrb_value idx = mrb_get_argv(mrb)[0];
  mrb_int i = mrb_integer(idx), len = RARRAY_LEN(self);
  if (i < 0) i += len;
  if (i >= 0 && i < len) return RARRAY_PTR(self)[i];
  return fetch_miss(mrb, idx);
}
static mrb_value d_hash_fetch(mrb_state *mrb, mrb_value self) {
  mrb_value key = mrb_get_argv(mrb)[0];
  mrb_value v = mrb_hash_fetch(mrb, self, key, mrb_undef_value());
  return mrb_undef_p(v) ? fetch_miss(mrb, mrb_get_argv(mrb)[0]) : v;
}

/* Array#flat_map: what the block returns, an Array's elements one by one (as
   they are then: the block may go on filling the same Array) */
static mrb_value d_ary_flat_map(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  mrb_value out = mrb_ary_new_capa(mrb, RARRAY_LEN(self));
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value v = yield1(mrb, blk, sym, RARRAY_PTR(self)[i]);
    if (!mrb_array_p(v)) {
      mrb_value a = plain_key(mrb, v) ? mrb_nil_value()
        : mrb_funcall_id(mrb, mrb_obj_value(mrb->array_class), MRB_SYM(__check_to_ary), 1, v);
      if (mrb_nil_p(a)) {
        mrb_ary_push(mrb, out, v);
        mrb_gc_arena_restore(mrb, ai);
        continue;
      }
      v = a;
    }
    mrb_ary_concat(mrb, out, v);
    mrb_gc_arena_restore(mrb, ai);
  }
  return out;
}

/* Enumerable#tally / #group_by of an Array */
static mrb_bool p_enum_none0(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 0 || !mrb_nil_p(blk) || !ary_plain_each(mrb, self)) return FALSE;
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) if (!plain_key(mrb, RARRAY_PTR(self)[i])) return FALSE;
  return TRUE;
}
static mrb_value d_ary_tally(mrb_state *mrb, mrb_value self) {
  mrb_value h = mrb_hash_new(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value e = RARRAY_PTR(self)[i];
    mrb_value c = mrb_hash_fetch(mrb, h, e, mrb_fixnum_value(0));
    mrb_hash_set(mrb, h, e, mrb_integer_p(c) ? mrb_int_value(mrb, mrb_integer(c) + 1)
                                             : mrb_funcall_id(mrb, c, MRB_OPSYM(add), 1, mrb_fixnum_value(1)));
  }
  return h;
}
static mrb_value d_ary_group_by(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_value h = mrb_hash_new(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) {
    mrb_value e = RARRAY_PTR(self)[i];
    mrb_value k = yield1(mrb, blk, blk_sym(blk), e);
    mrb_value g = mrb_hash_fetch(mrb, h, k, mrb_undef_value());
    if (mrb_undef_p(g)) {
      g = mrb_ary_new(mrb);
      mrb_hash_set(mrb, h, k, g);
    }
    mrb_ary_push(mrb, g, e);
  }
  return h;
}

/* Enumerable#inject / #reduce of a plain Array, Hash or Integer Range: a
   block (and an initial value), or an operator Symbol (and an initial value) */
static mrb_bool p_ary_inject(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (enum_kind(mrb, self) == EK_NONE) return FALSE;
  if (mrb_proc_p(blk)) return argc <= 1 && root_fiber(mrb);
  if (argc == 1) return mrb_symbol_p(argv[0]);
  return argc == 2 && mrb_symbol_p(argv[1]);
}
static mrb_value d_ary_inject(mrb_state *mrb, mrb_value self) {
  mrb_int argc = mrb_get_argc(mrb);
  const mrb_value *argv = mrb_get_argv(mrb);
  mrb_value blk = cur_blk(mrb);
  mrb_bool by_block = mrb_proc_p(blk);
  mrb_sym op = 0;
  int kind = enum_kind(mrb, self);
  if (by_block && kind == EK_ARY) {
    mrb_value memo;
    mrb_int start_i;
    if (argc == 1) {
      memo = argv[0];
      start_i = 0;
    }
    else {
      if (RARRAY_LEN(self) == 0) return mrb_nil_value();
      memo = RARRAY_PTR(self)[0];
      start_i = 1;
    }
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = ORB_ITER_ARY_INJECT;
    vit.yield_argc = 2;
    vit.src = self;
    vit.out = memo;
    vit.i = start_i;
    vit.cur_elem = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  }
  mrb_value memo, e;
  eiter it;
  eiter_init(mrb, &it, self, kind);
  if (by_block) {
    if (argc == 1) memo = argv[0];
    else if (!eiter_next(mrb, &it, &memo)) return mrb_nil_value();
  }
  else {
    op = mrb_symbol(argv[argc - 1]);
    if (argc == 2) memo = argv[0];
    else if (!eiter_next(mrb, &it, &memo)) return mrb_nil_value();
  }
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_next(mrb, &it, &e)) {
    if (by_block) {
      mrb_value v[2] = {memo, e};
      memo = mrb_yield_argv(mrb, blk, 2, v);
    }
    else if (op == MRB_OPSYM(add) && mrb_integer_p(memo) && mrb_integer_p(e) &&
             !(mrb->bop_redefined & (1u << MRB_BOP_ADD))) {
      mrb_int r;
      if (mrb_int_add_overflow(mrb_integer(memo), mrb_integer(e), &r)) memo = mrb_funcall_id(mrb, memo, op, 1, e);
      else memo = mrb_int_value(mrb, r);
    }
    else {
      memo = mrb_funcall_argv(mrb, memo, op, 1, &e);
    }
    protect2(mrb, ai, memo, mrb_nil_value());
  }
  return memo;
}

/* Array#sum, and Enumerable#sum of a plain Hash or Integer Range: MRI's
   (array.c ary_sum, enum.c enum_sum) for Integers and Floats (with or
   without a block): Integers exactly, Floats by Kahan-Babuska summation,
   else + */
static mrb_bool p_ary_sum(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc > 1) return FALSE;
  if (!mrb_nil_p(blk) && !(mrb_proc_p(blk) && root_fiber(mrb) && ary_plain_each(mrb, self))) return FALSE;
  return argc == 0 || mrb_integer_p(argv[0]) || mrb_float_p(argv[0]);
}
/* a Hash, or a Range with a block (core_ext's closed form answers one without) */
static mrb_bool p_e_sum(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc > 1 || enum_kind(mrb, self) == EK_NONE) return FALSE;
  if (mrb_nil_p(blk) ? mrb_range_p(self) : !(mrb_proc_p(blk) && root_fiber(mrb))) return FALSE;
  return argc == 0 || mrb_integer_p(argv[0]) || mrb_float_p(argv[0]);
}
static mrb_bool sum_next(mrb_state *mrb, eiter *it, mrb_value blk, mrb_sym sym, mrb_value *e) {
  if (!eiter_next(mrb, it, e)) return FALSE;
  if (mrb_proc_p(blk)) *e = yield1(mrb, blk, sym, *e);
  return TRUE;
}
static mrb_value enum_sum(mrb_state *mrb, mrb_value self, int kind) {
  mrb_value v = mrb_get_argc(mrb) == 1 ? mrb_get_argv(mrb)[0] : mrb_fixnum_value(0);
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = mrb_proc_p(blk) ? blk_sym(blk) : 0;
  mrb_value e = mrb_nil_value();
  mrb_bool have_e = FALSE; /* e is the next term, already through the block */
  mrb_int n_it = 0;
  eiter it;
  eiter_init(mrb, &it, self, kind);
  int ai = mrb_gc_arena_save(mrb);
  /* Integers */
  if (mrb_integer_p(v) && !(mrb->bop_redefined & (1u << MRB_BOP_ADD))) {
    mrb_int n = mrb_integer(v);
    while (sum_next(mrb, &it, blk, sym, &e)) {
      mrb_int r;
      if (!mrb_integer_p(e) || mrb_int_add_overflow(n, mrb_integer(e), &r)) {
        have_e = TRUE;
        break;
      }
      n = r;
      if ((++n_it & 63) == 0) mrb_gc_arena_restore(mrb, ai);
    }
    v = mrb_int_value(mrb, n);
  }
  /* Floats (and the Integers among them) */
  if (!have_e) have_e = sum_next(mrb, &it, blk, sym, &e);
  if (have_e && (mrb_float_p(v) || mrb_float_p(e)) && (mrb_integer_p(v) || mrb_float_p(v)) &&
      !(mrb->bop_redefined & (1u << MRB_BOP_ADD)) && !(mrb->bop_redefined & MRB_BOP_FLOAT(MRB_BOP_ADD))) {
    double f = mrb_float_p(v) ? mrb_float(v) : (double)mrb_integer(v), c = 0.0;
    for (;;) {
      double x;
      if (mrb_float_p(e)) x = mrb_float(e);
      else if (mrb_integer_p(e)) x = (double)mrb_integer(e);
      else break; /* e stays the next term */
      if (isnan(f)) {
      }
      else if (isnan(x)) f = x;
      else if (isinf(x)) {
        if (isinf(f) && signbit(x) != signbit(f)) f = NAN;
        else f = x;
      }
      else if (!isinf(f)) {
        double t = f + x;
        if (fabs(f) >= fabs(x)) c += ((f - t) + x);
        else c += ((x - t) + f);
        f = t;
      }
      if ((++n_it & 63) == 0) mrb_gc_arena_restore(mrb, ai);
      if (!(have_e = sum_next(mrb, &it, blk, sym, &e))) break;
    }
    f += c;
    v = mrb_float_value(mrb, f);
  }
  /* the rest */
  while (have_e) {
    v = mrb_funcall_argv(mrb, v, MRB_OPSYM(add), 1, &e);
    if ((++n_it & 63) == 0) protect2(mrb, ai, v, mrb_nil_value());
    have_e = sum_next(mrb, &it, blk, sym, &e);
  }
  return v;
}
static mrb_value d_ary_sum(mrb_state *mrb, mrb_value self) { return enum_sum(mrb, self, EK_ARY); }
static mrb_value d_e_sum(mrb_state *mrb, mrb_value self) { return enum_sum(mrb, self, enum_kind(mrb, self)); }

#define RSTR_SET_ENCODING_FLAG_FOR(s, e) RSTR_ENCODING_SET(mrb_str_ptr(s), (e))

/* Array#+ of two Arrays */
static mrb_bool p_ary_plus(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_array_p(argv[0]) && mrb_obj_class(mrb, self) == mrb->array_class;
}

/* Array#join of Strings, Integers, Symbols, nil, true, false and Arrays of
   them, by a String or no separator: MRI's (array.c rb_ary_join). The result
   is US-ASCII, takes the encoding of a String first element, and that of the
   first non-ASCII piece after ASCII-only ones; two non-ASCII encodings, $,
   set, Floats, recursive Arrays and other objects go to core_ext's Ruby. */
#define JOIN_DEPTH 16
static mrb_bool join_str_p(mrb_state *mrb, mrb_value v) {
  return !str_tagged(mrb, v) || str_tagged_us_ascii(mrb, v);
}
static mrb_bool join_pieces_p(mrb_state *mrb, mrb_value ary, int depth) {
  for (mrb_int i = 0; i < RARRAY_LEN(ary); i++) {
    mrb_value v = RARRAY_PTR(ary)[i];
    switch (mrb_type(v)) {
    case MRB_TT_FALSE: case MRB_TT_TRUE: case MRB_TT_INTEGER: case MRB_TT_SYMBOL:
      break;
    case MRB_TT_STRING:
      if (!join_str_p(mrb, v)) return FALSE;
      break;
    case MRB_TT_ARRAY:
      if (depth >= JOIN_DEPTH || !join_pieces_p(mrb, v, depth + 1)) return FALSE;
      break;
    default:
      return FALSE;
    }
  }
  return TRUE;
}
static mrb_bool p_ary_join(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk) || argc > 1) return FALSE;
  if (argc == 1) {
    if (!mrb_string_p(argv[0]) || !join_str_p(mrb, argv[0])) return FALSE;
  }
  else if (!mrb_nil_p(mrb_gv_get(mrb, mrb_intern_lit(mrb, "$,")))) {
    return FALSE;
  }
  return join_pieces_p(mrb, self, 0);
}
#define ORB_ENC_US_ASCII 2
struct join_buf {
  mrb_value out, sep;
  int enc;
  mrb_bool ascii; /* the result so far */
  mrb_bool first; /* no element yet: a String gives the result its encoding */
};
/* FALSE: two non-ASCII encodings, for Ruby to refuse */
static mrb_bool join_piece(mrb_state *mrb, struct join_buf *b, mrb_value piece, mrb_bool str) {
  int penc = str_tagged(mrb, piece) ? ORB_ENC_US_ASCII : RSTR_ENCODING(mrb_str_ptr(piece));
  mrb_bool pascii = ascii_only(piece);
  if (b->first && str) {
    b->enc = penc;
  }
  else if (!pascii) {
    if (b->ascii) b->enc = penc;
    else if (penc != b->enc && !(penc != ORB_ENC_BINARY && b->enc != ORB_ENC_BINARY)) return FALSE;
  }
  b->ascii = b->ascii && pascii;
  mrb_str_cat(mrb, b->out, RSTRING_PTR(piece), RSTRING_LEN(piece));
  return TRUE;
}
static mrb_bool join_ary(mrb_state *mrb, struct join_buf *b, mrb_value ary) {
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(ary); i++) {
    mrb_value e = RARRAY_PTR(ary)[i], piece;
    if (i > 0 && !mrb_nil_p(b->sep) && !join_piece(mrb, b, b->sep, FALSE)) return FALSE;
    switch (mrb_type(e)) {
    case MRB_TT_STRING: piece = e; break;
    case MRB_TT_INTEGER: piece = mrb_integer_to_str(mrb, e, 10); break;
    case MRB_TT_SYMBOL: piece = mrb_sym_str(mrb, mrb_symbol(e)); break;
    case MRB_TT_TRUE: piece = mrb_str_new_lit(mrb, "true"); break;
    case MRB_TT_FALSE:
      if (mrb_nil_p(e)) piece = mrb_str_new_lit(mrb, "");
      else piece = mrb_str_new_lit(mrb, "false");
      break;
    case MRB_TT_ARRAY:
      b->first = FALSE; /* the Strings in it do not count */
      if (!join_ary(mrb, b, e)) return FALSE;
      continue;
    default: return FALSE;
    }
    if (!join_piece(mrb, b, piece, mrb_string_p(e))) return FALSE;
    b->first = FALSE;
    mrb_gc_arena_restore(mrb, ai);
  }
  return TRUE;
}
static mrb_value d_ary_join(mrb_state *mrb, mrb_value self) {
  struct join_buf b;
  b.sep = mrb_get_argc(mrb) == 1 ? mrb_get_argv(mrb)[0] : mrb_nil_value();
  b.out = mrb_str_new_capa(mrb, RARRAY_LEN(self) * 4);
  b.enc = ORB_ENC_US_ASCII;
  b.ascii = b.first = TRUE;
  if (!join_ary(mrb, &b, self)) return mrb_funcall_id(mrb, self, MRB_SYM(__oruby_slow_join), 1, b.sep);
  /* US-ASCII with non-ASCII bytes is UTF-8 (both are flag 0 or 2 here) */
  if (b.enc == ORB_ENC_US_ASCII && !b.ascii) b.enc = ORB_ENC_UTF8;
  RSTR_SET_ENCODING_FLAG_FOR(b.out, b.enc);
  return b.out;
}

/* ---- String / Symbol ---- */

static mrb_bool str_tagged(mrb_state *mrb, mrb_value s) {
  /* an encoding other than UTF-8, BINARY or US-ASCII: a binary string with
     the hidden tag (go-mrb.c) */
  return RSTR_ENCODING(mrb_str_ptr(s)) == ORB_ENC_BINARY && mrb_iv_defined(mrb, s, MRB_SYM(__encoding));
}

/* one tagged US-ASCII (force_encoding, an ASCII literal's encode) that is
   ASCII: the same as a String with the US-ASCII flag */
static mrb_bool str_tagged_us_ascii(mrb_state *mrb, mrb_value s) {
  if (!str_tagged(mrb, s) || !ascii_only(s)) return FALSE;
  mrb_value enc = mrb_obj_value(mrb_class_get_id(mrb, MRB_SYM(Encoding)));
  return mrb_obj_eq(mrb, mrb_iv_get(mrb, s, MRB_SYM(__encoding)), mrb_const_get(mrb, enc, MRB_SYM(US_ASCII)));
}

/* the answer is left on the String for the next to ask, as mruby's own
   str_ascii_p does: s[i] = c in a loop asks each time */
static mrb_bool ascii_only(mrb_value s) {
  struct RString *str = mrb_str_ptr(s);
  if (RSTR_CODERANGE(str) == MRB_STR_CODERANGE_7BIT) return TRUE;
  const unsigned char *p = (const unsigned char *)RSTR_PTR(str);
  mrb_int n = RSTR_LEN(str);
  for (mrb_int i = 0; i < n; i++) if (p[i] & 0x80) return FALSE;
  RSTR_CODERANGE_SET(str, MRB_STR_CODERANGE_7BIT);
  return TRUE;
}

/* String#encode("UTF-8" or Encoding::UTF_8) of a UTF-8 or ASCII String: a
   copy (MRI's str_transcode0 has nothing to convert) */
static mrb_bool p_str_encode(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !mrb_nil_p(blk) || mrb_obj_class(mrb, self) != mrb->string_class) return FALSE;
  if (mrb_string_p(argv[0])) {
    if (RSTRING_LEN(argv[0]) != 5 || memcmp(RSTRING_PTR(argv[0]), "UTF-8", 5) != 0 || str_tagged(mrb, argv[0])) return FALSE;
  }
  else {
    mrb_value enc = mrb_obj_value(mrb_class_get_id(mrb, MRB_SYM(Encoding)));
    if (!mrb_obj_eq(mrb, argv[0], mrb_const_get(mrb, enc, MRB_SYM(UTF_8)))) return FALSE;
  }
  if (mrb_obj_ptr(self)->flags & MRB_FL_HAS_GIV) return FALSE; /* a tag, or ivars of its own */
  return RSTR_ENCODING(mrb_str_ptr(self)) == ORB_ENC_UTF8 || ascii_only(self);
}
static mrb_value d_str_encode(mrb_state *mrb, mrb_value self) {
  mrb_value s = mrb_str_dup(mrb, self);
  RSTR_SET_ENCODING_FLAG_FOR(s, ORB_ENC_UTF8);
  return s;
}

/* the two compare as bytes: same flag, or one of them ASCII */
static mrb_bool str_compatible(mrb_value a, mrb_value b) {
  int ea = RSTR_ENCODING(mrb_str_ptr(a)) == ORB_ENC_BINARY, eb = RSTR_ENCODING(mrb_str_ptr(b)) == ORB_ENC_BINARY;
  return ea == eb || ascii_only(a) || ascii_only(b);
}

/* start_with?/end_with?: Strings of the plain encodings */
static mrb_bool p_str_affix(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk) || str_tagged(mrb, self)) return FALSE;
  for (mrb_int i = 0; i < argc; i++) {
    if (!mrb_string_p(argv[i]) || str_tagged(mrb, argv[i]) || !str_compatible(self, argv[i])) return FALSE;
  }
  return TRUE;
}

static inline mrb_bool utf8_cont(unsigned char c) { return (c & 0xc0) == 0x80; }

static mrb_value d_str_start_with(mrb_state *mrb, mrb_value self) {
  mrb_int argc = mrb_get_argc(mrb);
  const mrb_value *argv = mrb_get_argv(mrb);
  const char *p = RSTRING_PTR(self);
  mrb_int len = RSTRING_LEN(self);
  mrb_bool utf8 = RSTR_ENCODING(mrb_str_ptr(self)) != ORB_ENC_BINARY;
  for (mrb_int i = 0; i < argc; i++) {
    mrb_int n = RSTRING_LEN(argv[i]);
    if (n > len) continue;
    if (memcmp(p, RSTRING_PTR(argv[i]), n) != 0) continue;
    /* ends on a character boundary */
    if (utf8 && n < len && n > 0 && utf8_cont((unsigned char)p[n])) continue;
    return mrb_true_value();
  }
  return mrb_false_value();
}

static mrb_value d_str_end_with(mrb_state *mrb, mrb_value self) {
  mrb_int argc = mrb_get_argc(mrb);
  const mrb_value *argv = mrb_get_argv(mrb);
  const char *p = RSTRING_PTR(self);
  mrb_int len = RSTRING_LEN(self);
  mrb_bool utf8 = RSTR_ENCODING(mrb_str_ptr(self)) != ORB_ENC_BINARY;
  for (mrb_int i = 0; i < argc; i++) {
    mrb_int n = RSTRING_LEN(argv[i]);
    if (n > len) continue;
    mrb_int s = len - n;
    if (memcmp(p + s, RSTRING_PTR(argv[i]), n) != 0) continue;
    /* starts at a character boundary */
    if (utf8 && n > 0 && s > 0 && utf8_cont((unsigned char)p[s])) continue;
    return mrb_true_value();
  }
  return mrb_false_value();
}

/* a Range of Integer (or nil) bounds */
static mrb_bool int_range_p(mrb_value v) {
  if (!mrb_range_p(v)) return FALSE;
  struct RRange *r = mrb_range_raw_ptr(v);
  if (!RANGE_INITIALIZED_P(r)) return FALSE;
  mrb_value b = RANGE_BEG(r), e = RANGE_END(r);
  return (mrb_nil_p(b) || mrb_integer_p(b)) && (mrb_nil_p(e) || mrb_integer_p(e));
}

/* String#[] / #slice: Integer, Range or String arguments (a Regexp goes to
   gem/regexp, another type to the implicit conversion) */
static mrb_bool p_str_aref(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk)) return FALSE;
  if (argc == 1) return mrb_integer_p(argv[0]) || mrb_string_p(argv[0]) || int_range_p(argv[0]);
  return argc == 2 && mrb_integer_p(argv[0]) && mrb_integer_p(argv[1]);
}
/* String#index and the like: a String, and an Integer offset */
static mrb_bool p_str_index(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk) || argc < 1 || argc > 2 || !mrb_string_p(argv[0])) return FALSE;
  return argc == 1 || mrb_integer_p(argv[1]);
}

/* String#[]=(i, str) of an ASCII String: one character replaced, as the
   builtin does, the encodings agreeing */
static mrb_bool p_str_aset(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 2 || !mrb_nil_p(blk) || !mrb_integer_p(argv[0]) || !mrb_string_p(argv[1])) return FALSE;
  if (mrb_frozen_p(mrb_basic_ptr(self)) || str_tagged(mrb, self) || str_tagged(mrb, argv[1])) return FALSE;
  if (!ascii_only(self)) return FALSE;
  mrb_int i = mrb_integer(argv[0]), n = RSTRING_LEN(self);
  if (i < -n || i >= n) return FALSE;
  return RSTR_ENCODING(mrb_str_ptr(self)) == RSTR_ENCODING(mrb_str_ptr(argv[1])) || ascii_only(argv[1]);
}

/* String#upcase and the like without options */
static mrb_bool p_str_case(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  /* a tagged string (UTF-16 and the like) maps in Ruby (22_missing.rb) */
  if (!mrb_nil_p(blk) || str_tagged(mrb, self)) return FALSE;
  return argc == 0 || (argc == 1 && mrb_symbol_p(argv[0]) && mrb_symbol(argv[0]) == MRB_SYM(ascii));
}
/* ASCII bytes here, which is all there is to map with :ascii; the builtin
   maps the rest */
enum { CASE_UP = 1, CASE_DOWN = 2 };
static mrb_value str_case(mrb_state *mrb, mrb_value self, int first, int rest) {
  if (mrb_get_argc(mrb) == 0 && !ascii_only(self)) return mrb_undef_value();
  struct RString *s = mrb_str_ptr(self);
  mrb_value out = mrb_str_new(mrb, RSTR_PTR(s), RSTR_LEN(s));
  RSTR_ENCODING_SET(mrb_str_ptr(out), RSTR_ENCODING(s));
  unsigned char *p = (unsigned char *)RSTRING_PTR(out);
  for (mrb_int i = 0, n = RSTRING_LEN(out); i < n; i++) {
    int how = i ? rest : first;
    if ((how & CASE_UP) && p[i] >= 'a' && p[i] <= 'z') p[i] -= 32;
    else if ((how & CASE_DOWN) && p[i] >= 'A' && p[i] <= 'Z') p[i] += 32;
  }
  return out;
}
static mrb_value d_str_upcase(mrb_state *mrb, mrb_value self) { return str_case(mrb, self, CASE_UP, CASE_UP); }
static mrb_value d_str_downcase(mrb_state *mrb, mrb_value self) { return str_case(mrb, self, CASE_DOWN, CASE_DOWN); }
static mrb_value d_str_capitalize(mrb_state *mrb, mrb_value self) { return str_case(mrb, self, CASE_UP, CASE_DOWN); }
static mrb_value d_str_swapcase(mrb_state *mrb, mrb_value self) { return str_case(mrb, self, CASE_UP | CASE_DOWN, CASE_UP | CASE_DOWN); }

/* ---- Kernel#format / #sprintf, String#% ----
   A simple format string goes to mruby-sprintf's C (a port of MRI's
   sprintf.c): %% and %[-+ 0]*[width][.prec] with d i u x X o b s f e E g G,
   as many arguments as conversions, each of a plain kind. Anything else (*,
   $, <name>, {name}, #, c, p, a, an encoding to negotiate) runs 19_format.rb. */
#define FMT_FAST_MAX 16
static mrb_func_t sprintf_builtin; /* mruby-sprintf's Kernel#sprintf */

/* a %s String the C copies as MRI would: plain UTF-8 (ASCII under a width or
   precision, which count characters), or ASCII-only US-ASCII/BINARY */
static mrb_bool fmt_str_arg_p(mrb_state *mrb, mrb_value v, mrb_bool sized) {
  if (RSTR_ENCODING(mrb_str_ptr(v)) == ORB_ENC_UTF8 && !sized) return TRUE;
  return !str_tagged(mrb, v) && ascii_only(v);
}

static mrb_bool fmt_simple_p(mrb_state *mrb, mrb_value fmt, mrb_int argc, const mrb_value *argv) {
  if (!mrb_string_p(fmt) || RSTR_ENCODING(mrb_str_ptr(fmt)) != ORB_ENC_UTF8 || argc > FMT_FAST_MAX) return FALSE;
  const char *p = RSTRING_PTR(fmt), *e = p + RSTRING_LEN(fmt);
  mrb_int ai = 0;
  while (p < e) {
    const char *q = (const char *)memchr(p, '%', (size_t)(e - p));
    if (!q) break;
    p = q + 1;
    if (p >= e) return FALSE; /* a lone % at the end raises */
    if (*p == '%') {
      p++;
      continue;
    }
    while (p < e && (*p == '-' || *p == '+' || *p == ' ' || *p == '0')) p++;
    mrb_bool sized = FALSE;
    while (p < e && *p >= '0' && *p <= '9') {
      p++;
      sized = TRUE;
    }
    int prec = -1;
    if (p < e && *p == '.') {
      p++;
      sized = TRUE;
      prec = 0;
      while (p < e && *p >= '0' && *p <= '9') {
        if (prec < 100) prec = prec * 10 + (*p - '0');
        p++;
      }
    }
    if (p >= e || ai >= argc) return FALSE;
    mrb_value a = argv[ai++];
    switch (*p++) {
    case 'd': case 'i': case 'u':
      if (!mrb_integer_p(a)) return FALSE;
      break;
    case 'x': case 'X': case 'o': case 'b':
      if (!mrb_integer_p(a) || mrb_integer(a) < 0) return FALSE; /* MRI's "..f" two's complement */
      break;
    case 'f': case 'e': case 'E': case 'g': case 'G': {
      /* the C prints at most 17 significant digits and pads with zeros, MRI
         the exact ones: only up to 15 digits here. (MRI prints "%.2f" % 2.675
         as "2.68"; this C and 19_format.rb both "2.67".) */
      static const double p10[16] = {1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8,
                                     1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15};
      double x;
      if (mrb_float_p(a)) x = mrb_float(a);
      else if (mrb_integer_p(a)) x = (double)mrb_integer(a);
      else return FALSE;
      if (!isfinite(x)) return FALSE;
      int pr = prec < 0 ? 6 : prec;
      if (p[-1] == 'f') {
        if (pr > 15 || fabs(x) >= p10[15 - pr]) return FALSE;
      } else if (pr > 14) {
        return FALSE;
      }
      break;
    }
    case 's':
      if (mrb_string_p(a)) {
        if (!fmt_str_arg_p(mrb, a, sized)) return FALSE;
      } else if (mrb_symbol_p(a)) {
        if (sized) return FALSE;
      } else if (!(mrb_integer_p(a) || mrb_nil_p(a) || mrb_true_p(a) || mrb_false_p(a))) {
        return FALSE;
      }
      break;
    default:
      return FALSE;
    }
  }
  return ai == argc;
}

static mrb_bool p_format(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc >= 1 && fmt_simple_p(mrb, argv[0], argc - 1, argv + 1);
}

/* String#%: an Array is the arguments, a Hash names them (19_format.rb) */
static mrb_bool p_str_mod(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !sprintf_builtin) return FALSE;
  if (mrb_array_p(argv[0])) return fmt_simple_p(mrb, self, RARRAY_LEN(argv[0]), RARRAY_PTR(argv[0]));
  return fmt_simple_p(mrb, self, 1, argv);
}

static mrb_value d_str_mod(mrb_state *mrb, mrb_value self) {
  mrb_value a = mrb_get_argv(mrb)[0];
  mrb_value buf[FMT_FAST_MAX + 1];
  mrb_int n = 1;
  buf[0] = self;
  if (mrb_array_p(a)) {
    n = RARRAY_LEN(a); /* at most FMT_FAST_MAX: p_str_mod */
    for (mrb_int i = 0; i < n; i++) buf[i + 1] = RARRAY_PTR(a)[i];
  } else {
    buf[1] = a;
  }
  return mrb_funcall_argv(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_csprintf), n + 1, buf);
}

/* String#to_sym: an encoding a Symbol need not record (core_ext interns the
   others in their encoding, String#__oruby_intern_enc) */
static mrb_bool p_str_to_sym(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 0 || !mrb_nil_p(blk)) return FALSE;
  if (RSTR_ENCODING(mrb_str_ptr(self)) != ORB_ENC_BINARY) return TRUE;
  return !mrb_iv_defined(mrb, self, MRB_SYM(__encoding)) && ascii_only(self);
}

/* Symbol#inspect: an ASCII name of no recorded encoding, which mruby quotes as
   MRI does (not &&, ||, nor a constant name ending in ? or !) */
static mrb_bool p_sym_inspect(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 0 || !mrb_nil_p(blk)) return FALSE;
  mrb_int len;
  const char *s = mrb_sym_name_len(mrb, mrb_symbol(self), &len);
  if (!s) return FALSE;
  for (mrb_int i = 0; i < len; i++) if ((unsigned char)s[i] & 0x80) return FALSE;
  if (len == 2 && (memcmp(s, "&&", 2) == 0 || memcmp(s, "||", 2) == 0)) return FALSE;
  if (len >= 2 && (s[len - 1] == '?' || s[len - 1] == '!') && ((s[0] >= 'A' && s[0] <= 'Z') || s[0] == '_')) return FALSE;
  if (oruby_sym_slot_of(mrb, mrb_symbol(self))) return FALSE;
  return TRUE;
}

/* ---- Symbol#to_proc ----
   A C lambda per Symbol (cached, as MRI's): its first argument is the
   receiver of a public method call with the rest. Anything else (a private
   or missing method, keywords, no receiver) goes to core_ext's Ruby lambda
   (Symbol#__oruby_slow_to_proc), in the same frame. */

static mrb_value symproc_call(mrb_state *mrb, mrb_value self) {
  mrb_value sym = mrb_proc_cfunc_env_get(mrb, 0);
  mrb_callinfo *ci = mrb->c->ci;
  mrb_int argc = mrb_get_argc(mrb);
  if (!ci->kw && argc >= 1) {
    const mrb_value *argv = mrb_get_argv(mrb);
    mrb_value recv = argv[0];
    struct RClass *c = mrb_class(mrb, recv);
    mrb_method_t m = mrb_method_search_vm(mrb, &c, mrb_symbol(sym));
    if (!MRB_METHOD_UNDEF_P(m)) {
      int vis = MRB_METHOD_VISIBILITY(m);
      if (vis != MRB_METHOD_PRIVATE_FL && vis != MRB_METHOD_PROTECTED_FL) {
        if (ci->n < 15 && ci->cci == 0 /* CINFO_NONE: called from the VM */) {
          /* this frame becomes the call (as send does): the receiver as
             self, the arguments moved down, the block after them */
          mrb_value *regs = ci->stack;
          int n = ci->n;
          regs[0] = recv;
          for (int i = 1; i < n; i++) regs[i] = regs[i + 1];
          regs[n] = ci->blk ? mrb_obj_value(ci->blk) : mrb_nil_value();
          ci->n = n - 1;
          ci->mid = mrb_symbol(sym);
          ci->u.target_class = c;
          if (MRB_METHOD_FUNC_P(m)) {
            mrb_aspec aspec = MRB_MT_ASPEC(m.flags);
            int min = MRB_ASPEC_REQ(aspec) + MRB_ASPEC_POST(aspec);
            int max = MRB_ASPEC_REST(aspec) ? -1 : min + MRB_ASPEC_OPT(aspec);
            if (n - 1 < min || (max >= 0 && n - 1 > max)) mrb_argnum_error(mrb, n - 1, min, max);
            return MRB_METHOD_FUNC(m)(mrb, recv);
          }
          return mrb_exec_irep(mrb, recv, MRB_METHOD_PROC(m));
        }
        mrb_value blk = ci->blk ? mrb_obj_value(ci->blk) : mrb_nil_value();
        return mrb_funcall_with_block(mrb, recv, mrb_symbol(sym), argc - 1, argv + 1, blk);
      }
    }
  }
  mrb_value lam = mrb_funcall_id(mrb, sym, MRB_SYM(__oruby_slow_to_proc), 0);
  if (!mrb_proc_p(lam)) mrb_raise(mrb, E_TYPE_ERROR, "Symbol#to_proc");
  ci = mrb->c->ci;
  /* the lambda takes its block from the block slot: a yield leaves none */
  ci->stack[mrb_ci_bidx(ci)] = ci->blk ? mrb_obj_value(ci->blk) : mrb_nil_value();
  return mrb_exec_irep(mrb, sym, mrb_proc_ptr(lam));
}

static mrb_value d_sym_to_proc(mrb_state *mrb, mrb_value self) {
#ifdef MRB_USE_REFINEMENTS
  mrb_callinfo *ci = mrb->c->ci;
  if (mrb->refscopes_len && ci > mrb->c->cibase && mrb_refined_mid_p(mrb, mrb_symbol(self))) {
    struct RArray *scope = mrb_vm_refinements(mrb, ci - 1);
    if (scope) {
      /* The Ruby lambda's public_send looks up the name in its own scope. */
      mrb_value pr = mrb_funcall_id(mrb, self, MRB_SYM(__oruby_slow_to_proc), 0);
      if (!mrb_proc_p(pr)) mrb_raise(mrb, E_TYPE_ERROR, "Symbol#to_proc");
      mrb_proc_set_refscope(mrb, mrb_proc_ptr(pr), scope);
      mrb_iv_set(mrb, pr, mrb_intern_lit(mrb, "@__oruby_symproc"), self);
      return pr;
    }
  }
#endif
  mrb_value sc = mrb_obj_value(mrb->symbol_class);
  mrb_sym iv = MRB_SYM(__oruby_sym_procs);
  mrb_value cache = mrb_iv_get(mrb, sc, iv);
  if (!mrb_hash_p(cache)) {
    cache = mrb_hash_new(mrb);
    mrb_iv_set(mrb, sc, iv, cache);
  }
  mrb_value pr = mrb_hash_get(mrb, cache, self);
  if (mrb_proc_p(pr)) return pr;
  struct RProc *p = mrb_proc_new_cfunc_with_env(mrb, symproc_call, 1, &self);
  p->flags |= MRB_PROC_STRICT; /* a lambda: a yielded Array is not spread */
  pr = mrb_obj_value(p);
  mrb_hash_set(mrb, cache, self, pr);
  return pr;
}

static mrb_bool symproc_p(const struct RProc *p) {
  return MRB_PROC_CFUNC_P(p) && MRB_PROC_CFUNC(p) == symproc_call;
}
static mrb_value d_proc_symproc_p(mrb_state *mrb, mrb_value self) {
  return mrb_bool_value(symproc_p(mrb_proc_ptr(self)) ||
    (mrb->refscopes_len && mrb_symbol_p(mrb_iv_get(mrb, self, MRB_IVSYM(__oruby_symproc)))));
}

/* ---- Proc ---- */

/* Proc#arity: -2 for a Symbol#to_proc lambda (core_ext's, told by its code) */
static mrb_bool p_proc_arity(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  /* a Method#to_proc lambda answers its method's arity (Ruby) */
  return argc == 0 && mrb_nil_p(blk) && !mrb_iv_defined(mrb, self, MRB_IVSYM(__oruby_method));
}
static mrb_func_t proc_arity_builtin;
static mrb_value d_proc_arity(mrb_state *mrb, mrb_value self) {
  struct RProc *p = mrb_proc_ptr(self);
  if (symproc_p(p)) return mrb_fixnum_value(-2);
  if (mrb->refscopes_len && mrb_symbol_p(mrb_iv_get(mrb, self, MRB_IVSYM(__oruby_symproc)))) {
    return mrb_fixnum_value(-2);
  }
  if (!MRB_PROC_CFUNC_P(p) && p->body.irep) {
    mrb_value pc = mrb_obj_value(mrb->proc_class);
    mrb_sym iv = MRB_SYM(__oruby_symproc);
    mrb_value sample = mrb_iv_get(mrb, pc, iv);
    if (!mrb_proc_p(sample)) {
      sample = mrb_funcall_id(mrb, mrb_symbol_value(MRB_SYM(to_s)), MRB_SYM(to_proc), 0);
      if (mrb_proc_p(sample)) mrb_iv_set(mrb, pc, iv, sample);
    }
    if (mrb_proc_p(sample) && !MRB_PROC_CFUNC_P(mrb_proc_ptr(sample)) &&
        mrb_proc_ptr(sample)->body.irep == p->body.irep) {
      return mrb_fixnum_value(-2);
    }
  }
  return proc_arity_builtin(mrb, self);
}

/* ---- Hash ---- */

static mrb_bool plain_hash(mrb_state *mrb, mrb_value h) {
  return mrb_hash_p(h) && mrb_obj_class(mrb, h) == mrb->hash_class;
}
static mrb_bool hash_no_ivars(mrb_value h) {
  return mrb_hash_ptr(h)->iv == NULL;
}

/* Hash#initialize: a default value, or no arguments for a Hash without a
   default (core_ext's resets one: h.send(:initialize)) */
static mrb_bool p_hash_init(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk) || mrb_frozen_p(mrb_basic_ptr(self))) return FALSE;
  if (argc == 1) return TRUE;
  return argc == 0 && !(mrb_hash_ptr(self)->flags & (MRB_HASH_DEFAULT | MRB_HASH_PROC_DEFAULT));
}

/* Hash.[](hash): a Hash of its pairs */
static mrb_bool p_hash_s_aref(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_nil_p(blk) && mrb_class_ptr(self) == mrb->hash_class && plain_hash(mrb, argv[0]) &&
         !(mrb_hash_ptr(argv[0])->flags & MRB_HASH_COMPARE_BY_IDENTITY);
}
static mrb_value d_hash_s_aref(mrb_state *mrb, mrb_value self) {
  mrb_value h = mrb_hash_new(mrb);
  mrb_hash_merge(mrb, h, mrb_get_argv(mrb)[0]);
  return h;
}

/* Hash#merge(hash) / #update(hash): a Hash, no block */
static mrb_bool p_hash_merge(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_nil_p(blk) && plain_hash(mrb, argv[0]) && plain_hash(mrb, self) && hash_no_ivars(self);
}
static mrb_value d_hash_merge(mrb_state *mrb, mrb_value self) {
  mrb_value h = mrb_hash_dup(mrb, self);
  mrb_hash_merge(mrb, h, mrb_get_argv(mrb)[0]);
  return h;
}
static mrb_bool p_hash_update(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_nil_p(blk) && plain_hash(mrb, argv[0]) && !mrb_frozen_p(mrb_basic_ptr(self));
}
static mrb_value d_hash_update(mrb_state *mrb, mrb_value self) {
  mrb_hash_merge(mrb, self, mrb_get_argv(mrb)[0]);
  return self;
}

/* Hash#to_h of a Hash, without a block: itself */
static mrb_bool p_hash_to_h(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_nil_p(blk) && mrb_obj_class(mrb, self) == mrb->hash_class;
}

/* Hash#select / #filter / #reject with a block: a new Hash (MRI's: plain,
   identity kept, no default), pairs yielded as two values */
static mrb_bool p_hash_blk(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && !mrb_nil_p(blk) && mrb->c == mrb->root_c;
}
static mrb_value hash_filter(mrb_state *mrb, mrb_value self, mrb_bool keep) {
  mrb_callinfo *ci = mrb->c->ci;
  mrb_value blk = ci_blk(ci);
  mrb_value keys = mrb_hash_keys(mrb, self), vals = mrb_hash_values(mrb, self);
  mrb_value out = mrb_hash_new(mrb);
  if (mrb_hash_ptr(self)->flags & MRB_HASH_COMPARE_BY_IDENTITY) {
    mrb_funcall_id(mrb, out, MRB_SYM(compare_by_identity), 0);
  }
  struct oruby_vm_iter vit;
  mrb_value res;
  vit.kind = ORB_ITER_HASH_FILTER;
  vit.i = 0;
  vit.mode = keep ? 0 : 1;
  vit.yield_argc = 2;
  vit.src = self;
  vit.out = out;
  vit.keys = keys;
  vit.vals = vals;
  vit.cur_elem = vit.out2 = mrb_nil_value();
  if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(keys); i++) {
    mrb_value kv[2] = {RARRAY_PTR(keys)[i], RARRAY_PTR(vals)[i]};
    if (mrb_test(mrb_yield_argv(mrb, blk, 2, kv)) == keep) mrb_hash_set(mrb, out, kv[0], kv[1]);
    mrb_gc_arena_restore(mrb, ai);
  }
  return out;
}
static mrb_value d_hash_select(mrb_state *mrb, mrb_value self) { return hash_filter(mrb, self, TRUE); }
static mrb_value d_hash_reject(mrb_state *mrb, mrb_value self) { return hash_filter(mrb, self, FALSE); }

/* ---- #hash of Array, Struct and Hash ----
   core_ext's algorithm (06_array.rb, 36_struct_data.rb, 07_hash.rb), in C: the
   elements' #hash combined in 30 bits; an object met again while its own
   hash is computed answers :cycle to its container, and a value with a
   cycle in it hashes to 0. The objects being hashed are kept per fiber
   context; deeper than HASH_DEPTH, the Ruby definition goes on. */

#define HASH_DEPTH 128
#define HASH_MASK 0x3fffffffULL
typedef struct {
  const struct mrb_context *c;
  const void *objs[HASH_DEPTH];
  int depth;
} hash_stack;
static hash_stack hash_stacks[8];

static hash_stack *hash_stack_of(mrb_state *mrb) {
  hash_stack *free_one = NULL;
  for (int i = 0; i < 8; i++) {
    if (hash_stacks[i].c == mrb->c) return &hash_stacks[i];
    if (hash_stacks[i].depth == 0 && !free_one) free_one = &hash_stacks[i];
  }
  if (free_one) {
    free_one->c = mrb->c;
    free_one->depth = 0;
  }
  return free_one;
}

/* #hash of Kernel, Integer, Float and String: the builtin ^ Kernel.__hash_salt
   (34_hash_salt.rb) */
static mrb_func_t obj_hash_builtin, int_hash_builtin, flo_hash_builtin, str_hash_builtin;
static mrb_value salted_hash(mrb_state *mrb, mrb_value self, mrb_func_t f) {
  if (!f) return mrb_undef_value();
  mrb_value h = f(mrb, self);
  mrb_value salt = mrb_iv_get(mrb, mrb_obj_value(mrb->kernel_module), mrb_intern_lit(mrb, "@__hash_salt"));
  if (!mrb_integer_p(h) || !mrb_integer_p(salt)) return mrb_undef_value();
  return mrb_int_value(mrb, mrb_integer(h) ^ mrb_integer(salt));
}
static mrb_value d_obj_hash(mrb_state *mrb, mrb_value self) { return salted_hash(mrb, self, obj_hash_builtin); }
static mrb_value d_int_hash(mrb_state *mrb, mrb_value self) { return salted_hash(mrb, self, int_hash_builtin); }
static mrb_value d_flo_hash(mrb_state *mrb, mrb_value self) { return salted_hash(mrb, self, flo_hash_builtin); }
static mrb_value d_str_hash(mrb_state *mrb, mrb_value self) { return salted_hash(mrb, self, str_hash_builtin); }

/* the low 30 bits of an element's #hash, or -1 for :cycle */
static int64_t elem_hash(mrb_state *mrb, mrb_value e) {
  mrb_value h = mrb_funcall_id(mrb, e, MRB_SYM(hash), 0);
  if (mrb_symbol_p(h)) return -1; /* :cycle */
  if (!mrb_integer_p(h)) {
    if (!mrb_bigint_p(h) && mrb_respond_to(mrb, h, MRB_SYM(to_int))) h = mrb_funcall_id(mrb, h, MRB_SYM(to_int), 0);
    if (!mrb_integer_p(h)) h = mrb_funcall_id(mrb, h, MRB_OPSYM(and), 1, mrb_int_value(mrb, (mrb_int)HASH_MASK));
    if (!mrb_integer_p(h)) return 0;
  }
  uint64_t u = (uint64_t)mrb_integer(h);
  return (int64_t)((u ^ (u >> 30)) & HASH_MASK);
}

static mrb_value hash_result(mrb_state *mrb, hash_stack *st, uint64_t h, mrb_bool cycle) {
  st->depth--;
  if (cycle) return st->depth > 0 ? mrb_symbol_value(MRB_SYM(cycle)) : mrb_fixnum_value(0);
  return mrb_int_value(mrb, (mrb_int)h);
}

/* h for a sequence of values: core_ext's Array#hash */
static mrb_value seq_hash(mrb_state *mrb, mrb_value self, mrb_value vals, uint64_t h, mrb_sym slow) {
  hash_stack *st = hash_stack_of(mrb);
  if (!st || st->depth >= HASH_DEPTH) return mrb_funcall_id(mrb, self, slow, 0);
  for (int i = 0; i < st->depth; i++) {
    if (st->objs[i] == mrb_ptr(self)) return mrb_symbol_value(MRB_SYM(cycle));
  }
  st->objs[st->depth++] = mrb_ptr(self);
  mrb_bool cycle = FALSE;
  struct mrb_jmpbuf *prev = mrb->jmp, c_jmp;
  MRB_TRY(&c_jmp) {
    mrb->jmp = &c_jmp;
    for (mrb_int i = 0; i < RARRAY_LEN(vals); i++) {
      int64_t eh = elem_hash(mrb, RARRAY_PTR(vals)[i]);
      if (eh < 0) { cycle = TRUE; eh = 0; }
      h = ((h * 31) + (uint64_t)eh) & HASH_MASK;
    }
    mrb->jmp = prev;
  }
  MRB_CATCH(&c_jmp) {
    mrb->jmp = prev;
    st->depth--;
    MRB_THROW(prev);
  }
  MRB_END_EXC(&c_jmp);
  return hash_result(mrb, st, h, cycle);
}

static mrb_value d_ary_hash(mrb_state *mrb, mrb_value self) {
  return seq_hash(mrb, self, self, (uint64_t)RARRAY_LEN(self) & HASH_MASK, MRB_SYM(__oruby_slow_hash));
}

static mrb_value d_struct_hash(mrb_state *mrb, mrb_value self) {
  mrb_value cls = mrb_obj_value(mrb_obj_class(mrb, self));
  mrb_value ch = mrb_funcall_id(mrb, cls, MRB_SYM(hash), 0);
  uint64_t h = mrb_integer_p(ch) ? ((uint64_t)mrb_integer(ch) & HASH_MASK) : 0;
  mrb_value vals = mrb_funcall_id(mrb, self, MRB_SYM(values), 0);
  if (!mrb_array_p(vals)) return mrb_funcall_id(mrb, self, MRB_SYM(__oruby_slow_hash), 0);
  return seq_hash(mrb, self, vals, h, MRB_SYM(__oruby_slow_hash));
}

static mrb_value d_hash_hash(mrb_state *mrb, mrb_value self) {
  hash_stack *st = hash_stack_of(mrb);
  if (!st || st->depth >= HASH_DEPTH) return mrb_funcall_id(mrb, self, MRB_SYM(__oruby_slow_hash), 0);
  for (int i = 0; i < st->depth; i++) {
    if (st->objs[i] == mrb_ptr(self)) return mrb_symbol_value(MRB_SYM(cycle));
  }
  st->objs[st->depth++] = mrb_ptr(self);
  mrb_value keys = mrb_hash_keys(mrb, self), vals = mrb_hash_values(mrb, self);
  uint64_t h = (uint64_t)RARRAY_LEN(keys) & HASH_MASK;
  mrb_bool cycle = FALSE;
  struct mrb_jmpbuf *prev = mrb->jmp, c_jmp;
  MRB_TRY(&c_jmp) {
    mrb->jmp = &c_jmp;
    for (mrb_int i = 0; i < RARRAY_LEN(keys); i++) {
      int64_t kh = elem_hash(mrb, RARRAY_PTR(keys)[i]);
      int64_t vh = elem_hash(mrb, RARRAY_PTR(vals)[i]);
      if (kh < 0) { cycle = TRUE; kh = 0; }
      if (vh < 0) { cycle = TRUE; vh = 0; }
      uint64_t pair = ((uint64_t)kh ^ ((uint64_t)vh * 31)) & HASH_MASK;
      h = (h + pair) & HASH_MASK;
    }
    mrb->jmp = prev;
  }
  MRB_CATCH(&c_jmp) {
    mrb->jmp = prev;
    st->depth--;
    MRB_THROW(prev);
  }
  MRB_END_EXC(&c_jmp);
  return hash_result(mrb, st, h, cycle);
}

/* ---- Struct ---- */

/* the new of a Struct class (36_struct_data.rb's __setup_struct_class):
   allocated with every member, then #initialize; with keywords, the Ruby
   definition (kept as __oruby_slow_new) */
static mrb_func_t struct_init_fn; /* Struct#initialize */

static mrb_value struct_new_c(mrb_state *mrb, mrb_value klass) {
  mrb_callinfo *ci = mrb->c->ci;
  if (ci->kw) {
    struct RClass *sc = mrb_class(mrb, klass);
    mrb_method_t m = mrb_method_search_vm(mrb, &sc, MRB_SYM(__oruby_slow_new));
    if (MRB_METHOD_UNDEF_P(m) || MRB_METHOD_FUNC_P(m)) mrb_raise(mrb, E_NOTIMP_ERROR, "Struct.new");
    ci->u.target_class = sc;
    return mrb_exec_irep(mrb, klass, MRB_METHOD_PROC(m));
  }
  mrb_int argc = mrb_get_argc(mrb);
  /* Struct's own #initialize sets every member: as mruby's new */
  struct RClass *ic = mrb_class_ptr(klass);
  mrb_method_t im = mrb_method_search_vm(mrb, &ic, MRB_SYM(initialize));
  if (struct_init_fn && MRB_METHOD_FUNC_P(im) && MRB_METHOD_FUNC(im) == struct_init_fn) {
    return mrb_obj_new(mrb, mrb_class_ptr(klass), argc, mrb_get_argv(mrb));
  }
  /* an #initialize of the class's own, which may not call super: every
     member there before it runs */
  mrb_value blk = ci_blk(ci);
  mrb_value args = mrb_ary_new_from_values(mrb, argc, mrb_get_argv(mrb));
  mrb_value obj = mrb_funcall_id(mrb, klass, MRB_SYM(allocate), 0);
  mrb_value n = mrb_iv_get(mrb, klass, MRB_SYM(__oruby_nmembers));
  if (mrb_integer_p(n) && mrb_integer(n) > 0) {
    mrb_value av[2] = {mrb_int_value(mrb, mrb_integer(n) - 1), mrb_nil_value()};
    mrb_funcall_argv(mrb, obj, MRB_OPSYM(aset), 2, av);
  }
  mrb_funcall_with_block(mrb, obj, MRB_SYM(initialize), RARRAY_LEN(args), RARRAY_PTR(args), blk);
  return obj;
}

/* Data (36_struct_data.rb): new and #initialize with every member given,
   positional or by Symbol keywords; anything else (errors, String keys)
   runs the Ruby definitions, kept as __oruby_slow_* */
#define DATA_MEMBERS 32
static mrb_value data_init_c(mrb_state *mrb, mrb_value self);

static mrb_value data_slow(mrb_state *mrb, mrb_value self, mrb_sym mid) {
  struct RClass *c = mrb_class(mrb, self);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  if (MRB_METHOD_UNDEF_P(m) || MRB_METHOD_FUNC_P(m)) mrb_raisef(mrb, E_NOTIMP_ERROR, "%n: no Ruby definition", mid);
  mrb->c->ci->u.target_class = c;
  return mrb_exec_irep(mrb, self, MRB_METHOD_PROC(m));
}
static mrb_value data_members_of(mrb_state *mrb, struct RClass *c) {
  for (; c; c = c->super) {
    if (c->tt != MRB_TT_CLASS) continue;
    mrb_value m = mrb_iv_get(mrb, mrb_obj_value(c), MRB_SYM(__members__));
    if (mrb_array_p(m)) return m;
  }
  return mrb_nil_value();
}
/* the keywords of the call, nil without any */
static mrb_value ci_kwargs(mrb_callinfo *ci) {
  if (!ci->kw) return mrb_nil_value();
  mrb_value kw = ci->stack[ci->n == 15 ? 2 : ci->n + 1];
  return mrb_hash_p(kw) ? kw : mrb_nil_value();
}
/* the members' values in order from kw, when those are its keys exactly */
static mrb_bool data_kw_values(mrb_state *mrb, mrb_value mems, mrb_value kw, mrb_value *vals) {
  mrb_int n = RARRAY_LEN(mems);
  if (n > DATA_MEMBERS || mrb_hash_size(mrb, kw) != n) return FALSE;
  for (mrb_int i = 0; i < n; i++) {
    vals[i] = mrb_hash_fetch(mrb, kw, RARRAY_PTR(mems)[i], mrb_undef_value());
    if (mrb_undef_p(vals[i])) return FALSE;
  }
  return TRUE;
}
static void data_fill(mrb_state *mrb, mrb_value data, mrb_int n, const mrb_value *vals) {
  mrb_ary_resize(mrb, data, n);
  for (mrb_int i = 0; i < n; i++) mrb_ary_set(mrb, data, i, vals[i]);
  mrb_obj_freeze(mrb, data);
}
static mrb_value data_new_c(mrb_state *mrb, mrb_value klass) {
  mrb_callinfo *ci = mrb->c->ci;
  struct RClass *kc = mrb_class_ptr(klass), *ic = kc;
  mrb_int argc = mrb_get_argc(mrb);
  mrb_value mems = data_members_of(mrb, kc), kw = ci_kwargs(ci), vals[DATA_MEMBERS];
  if (mrb_nil_p(mems)) return data_slow(mrb, klass, MRB_SYM(__oruby_slow_new));
  mrb_int n = RARRAY_LEN(mems);
  mrb_method_t im = mrb_method_search_vm(mrb, &ic, MRB_SYM(initialize));
  mrb_bool own = !MRB_METHOD_UNDEF_P(im) && MRB_METHOD_FUNC_P(im) && MRB_METHOD_FUNC(im) == data_init_c;
  mrb_bool pos = !ci->kw && argc > 0;
  if (own && (pos ? argc == n : argc == 0 && !mrb_nil_p(kw) && data_kw_values(mrb, mems, kw, vals))) {
    mrb_value obj = mrb_obj_value(mrb_obj_alloc(mrb, MRB_TT_STRUCT, kc));
    data_fill(mrb, obj, n, pos ? mrb_get_argv(mrb) : vals);
    return obj;
  }
  return data_slow(mrb, klass, MRB_SYM(__oruby_slow_new));
}
static mrb_value data_init_c(mrb_state *mrb, mrb_value self) {
  mrb_callinfo *ci = mrb->c->ci;
  mrb_value vals[DATA_MEMBERS], kw = ci_kwargs(ci);
  if (!mrb_nil_p(kw) && mrb_get_argc(mrb) == 0 && !mrb_frozen_p(mrb_basic_ptr(self))) {
    mrb_value mems = data_members_of(mrb, mrb_obj_class(mrb, self));
    if (mrb_array_p(mems) && data_kw_values(mrb, mems, kw, vals)) {
      data_fill(mrb, self, RARRAY_LEN(mems), vals);
      return self;
    }
  }
  return data_slow(mrb, self, MRB_SYM(__oruby_slow_initialize));
}
/* Data.__oruby_fast_new(klass): the C new above for klass */
static mrb_value data_fast_new_m(mrb_state *mrb, mrb_value self) {
  mrb_value klass = mrb_get_arg1(mrb);
  if (!mrb_class_p(klass)) return mrb_nil_value();
  struct RClass *dc = mrb_class_ptr(self), *owner = dc;
  mrb_method_t im = mrb_method_search_vm(mrb, &owner, MRB_SYM(initialize));
  if (!MRB_METHOD_UNDEF_P(im) && !MRB_METHOD_FUNC_P(im) && owner == dc &&
      !mrb_iv_defined(mrb, self, MRB_SYM(__oruby_fast_init))) {
    mrb_iv_set(mrb, self, MRB_SYM(__oruby_fast_init), mrb_true_value()); /* once: not over a later redefinition */
    mrb_method_t slow = im, m;
    MRB_METHOD_SET_VISIBILITY(slow, MRB_METHOD_PRIVATE_FL);
    mrb_define_method_raw(mrb, dc, MRB_SYM(__oruby_slow_initialize), slow);
    MRB_METHOD_FROM_FUNC(m, data_init_c);
    m.flags |= MRB_ARGS_ANY();
    MRB_METHOD_SET_VISIBILITY(m, MRB_METHOD_PRIVATE_FL);
    mrb_define_method_raw(mrb, dc, MRB_SYM(initialize), m);
  }
  struct RClass *sc = mrb_class_ptr(mrb_singleton_class(mrb, klass));
  owner = sc;
  mrb_method_t cur = mrb_method_search_vm(mrb, &owner, MRB_SYM(new));
  if (MRB_METHOD_UNDEF_P(cur) || MRB_METHOD_FUNC_P(cur)) return mrb_nil_value();
  mrb_define_method_raw(mrb, sc, MRB_SYM(__oruby_slow_new), cur);
  mrb_define_method(mrb, sc, "new", data_new_c, MRB_ARGS_ANY());
  mrb_alias_method(mrb, sc, MRB_OPSYM(aref), MRB_SYM(new));
  return mrb_nil_value();
}

/* Struct.__oruby_fast_new(klass, n): the C new above for klass, its Ruby
   one kept */
static mrb_value struct_fast_new_m(mrb_state *mrb, mrb_value self) {
  mrb_value klass;
  mrb_int n;
  mrb_get_args(mrb, "oi", &klass, &n);
  if (!mrb_class_p(klass)) return mrb_nil_value();
  if (!struct_init_fn) {
    struct RClass *st = mrb_class_ptr(self);
    mrb_method_t im = mrb_method_search_vm(mrb, &st, MRB_SYM(initialize));
    if (!MRB_METHOD_UNDEF_P(im) && MRB_METHOD_FUNC_P(im)) struct_init_fn = MRB_METHOD_FUNC(im);
  }
  if ((!oruby_struct_ref_fn || !oruby_struct_set_fn) && n > 0) {
    mrb_value members = mrb_iv_get(mrb, klass, MRB_SYM(__members__));
    if (mrb_array_p(members) && RARRAY_LEN(members) > 0 && mrb_symbol_p(RARRAY_PTR(members)[0])) {
      mrb_sym mid = mrb_symbol(RARRAY_PTR(members)[0]);
      struct RClass *kc = mrb_class_ptr(klass);
      if (!oruby_struct_ref_fn) {
        struct RClass *oc = kc;
        mrb_method_t gm = mrb_method_search_vm(mrb, &oc, mid);
        if (!MRB_METHOD_UNDEF_P(gm) && !MRB_METHOD_FUNC_P(gm)) {
          const struct RProc *gp = MRB_METHOD_PROC(gm);
          if (gp && MRB_PROC_CFUNC_P(gp) && MRB_PROC_ENV_P(gp)) {
            oruby_struct_ref_fn = MRB_PROC_CFUNC(gp);
          }
        }
      }
      if (!oruby_struct_set_fn) {
        mrb_int len;
        const char *mname = mrb_sym_name_len(mrb, mid, &len);
        char buf[128];
        if (mname && len > 0 && len + 1 < (mrb_int)sizeof(buf)) {
          memcpy(buf, mname, (size_t)len);
          buf[len] = '=';
          mrb_sym smid = mrb_intern(mrb, buf, len + 1);
          struct RClass *oc = kc;
          mrb_method_t sm = mrb_method_search_vm(mrb, &oc, smid);
          if (!MRB_METHOD_UNDEF_P(sm) && !MRB_METHOD_FUNC_P(sm)) {
            const struct RProc *sp = MRB_METHOD_PROC(sm);
            if (sp && MRB_PROC_CFUNC_P(sp) && MRB_PROC_ENV_P(sp)) {
              oruby_struct_set_fn = MRB_PROC_CFUNC(sp);
            }
          }
        }
      }
    }
  }
  struct RClass *sc = mrb_class_ptr(mrb_singleton_class(mrb, klass));
  struct RClass *owner = sc;
  mrb_method_t cur = mrb_method_search_vm(mrb, &owner, MRB_SYM(new));
  if (MRB_METHOD_UNDEF_P(cur) || (MRB_METHOD_FUNC_P(cur) && MRB_METHOD_FUNC(cur) == struct_new_c)) return mrb_nil_value();
  mrb_define_method_raw(mrb, sc, MRB_SYM(__oruby_slow_new), cur);
  mrb_iv_set(mrb, klass, MRB_SYM(__oruby_nmembers), mrb_fixnum_value(n));
  mrb_define_method(mrb, sc, "new", struct_new_c, MRB_ARGS_ANY());
  mrb_alias_method(mrb, sc, MRB_OPSYM(aref), MRB_SYM(new));
  return mrb_true_value();
}

/* Struct#each: its values, yielded in turn */
static mrb_value d_struct_each(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_value vals = mrb_funcall_id(mrb, self, MRB_SYM(values), 0);
  if (!mrb_array_p(vals)) return mrb_nil_value();
  for (mrb_int i = 0; i < RARRAY_LEN(vals); i++) mrb_yield(mrb, blk, RARRAY_PTR(vals)[i]);
  return self;
}

/* ---- Enumerator fast paths (#to_a, #map, #with_index) ---- */

static mrb_bool fn_is(mrb_state *mrb, mrb_value obj, mrb_sym mid, mrb_func_t fn) {
  if (!fn) return FALSE;
  struct RClass *c = mrb_class(mrb, obj);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  return !MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m) && MRB_METHOD_FUNC(m) == fn;
}

static mrb_bool ary_class_fn_is(mrb_state *mrb, mrb_sym mid, mrb_func_t f1, mrb_func_t f2) {
  struct RClass *c = mrb->array_class;
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mid);
  if (MRB_METHOD_UNDEF_P(m) || !MRB_METHOD_FUNC_P(m)) return FALSE;
  mrb_func_t f = MRB_METHOD_FUNC(m);
  return (f1 && f == f1) || (f2 && f == f2);
}

static mrb_bool range_bounds(mrb_value rng, mrb_int *begp, mrb_int *lastp, mrb_bool *donep) {
  if (!int_range(rng)) return FALSE;
  struct RRange *r = mrb_range_raw_ptr(rng);
  mrb_int beg = mrb_integer(RANGE_BEG(r));
  mrb_int last = mrb_integer(RANGE_END(r));
  mrb_bool done = FALSE;
  if (RANGE_EXCL(r)) {
    if (last == MRB_INT_MIN) done = TRUE;
    else last--;
  }
  if (beg > last) done = TRUE;
  *begp = beg;
  *lastp = last;
  *donep = done;
  return TRUE;
}

static mrb_value make_range_slice(mrb_state *mrb, mrb_int cur, mrb_int last, mrb_int n, mrb_int *next_cur, mrb_bool *done) {
  uint64_t rem = (uint64_t)last - (uint64_t)cur + 1ULL;
  mrb_int chunk = rem < (uint64_t)n ? (mrb_int)rem : n;
  mrb_value ary = mrb_ary_new_capa(mrb, chunk);
  mrb_value *ptr = RARRAY_PTR(ary);
  for (mrb_int j = 0; j < chunk; j++) ptr[j] = mrb_fixnum_value(cur + j);
  ARY_SET_LEN(mrb_ary_ptr(ary), chunk);
  if (rem == (uint64_t)chunk) *done = TRUE;
  else *next_cur = cur + chunk;
  return ary;
}

/* an Enumerator itself (no subclass, no singleton) with its own #each, not
   being stepped: the class keeps that #each in the hidden ivar __fast_each,
   which a subclass does not inherit */
static mrb_bool enum_plain_self(mrb_state *mrb, mrb_value self, mrb_value *objp, mrb_sym *methp, mrb_value *argsp) {
  struct RClass *ec = mrb_class(mrb, self);
  mrb_value own_each = mrb_obj_iv_get(mrb, (struct RObject*)ec, MRB_SYM(__fast_each));
  if (!mrb_proc_p(own_each)) return FALSE;
  mrb_method_t em = mrb_method_search_vm(mrb, &ec, MRB_SYM(each));
  if (MRB_METHOD_UNDEF_P(em) || MRB_METHOD_FUNC_P(em) || MRB_METHOD_PROC(em) != mrb_proc_ptr(own_each)) return FALSE;
  mrb_value fib = mrb_iv_get(mrb, self, MRB_IVSYM(fib));
  if (!mrb_nil_p(fib)) return FALSE;
  mrb_value kwd = mrb_iv_get(mrb, self, MRB_IVSYM(kwd));
  if (!mrb_nil_p(kwd) && (!mrb_hash_p(kwd) || mrb_hash_size(mrb, kwd) != 0)) return FALSE;
  mrb_value args = mrb_iv_get(mrb, self, MRB_IVSYM(args));
  if (!mrb_array_p(args)) return FALSE;
  mrb_value meth = mrb_iv_get(mrb, self, MRB_IVSYM(meth));
  if (!mrb_symbol_p(meth)) return FALSE;
  *objp = mrb_iv_get(mrb, self, MRB_IVSYM(obj));
  *methp = mrb_symbol(meth);
  *argsp = args;
  return TRUE;
}

/* an Enumerator over each, each_slice(n), each_cons(n) or times of an Array,
   an Integer range or an Integer, none of them redefined: the elements are
   then known without calling it. each_slice and each_cons go by #each. */
static mrb_bool enum_known_source(mrb_state *mrb, mrb_value self) {
  mrb_value obj, args;
  mrb_sym meth;
  if (!enum_plain_self(mrb, self, &obj, &meth, &args)) return FALSE;
  mrb_int argc = RARRAY_LEN(args);
  if (meth == MRB_SYM(times)) return argc == 0 && mrb_fixnum_p(obj) && fn_is(mrb, obj, meth, int_times_fn);
  int kind = enum_kind(mrb, obj);
  if (kind != EK_ARY && kind != EK_RANGE) return FALSE;
  if (meth == MRB_SYM(each)) return argc == 0;
  if (argc != 1 || !mrb_fixnum_p(RARRAY_PTR(args)[0]) || mrb_integer(RARRAY_PTR(args)[0]) <= 0) return FALSE;
  if (meth == MRB_SYM(each_slice)) return fn_is(mrb, obj, meth, kind == EK_ARY ? ary_each_slice_fn : range_each_slice_fn);
  if (meth == MRB_SYM(each_cons)) return fn_is(mrb, obj, meth, kind == EK_ARY ? ary_each_cons_fn : range_each_cons_fn);
  return FALSE;
}

static mrb_bool p_enum_to_a(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_nil_p(blk) && enum_known_source(mrb, self);
}

static mrb_value d_enum_to_a(mrb_state *mrb, mrb_value self) {
  mrb_value obj = mrb_iv_get(mrb, self, MRB_IVSYM(obj));
  mrb_sym meth = mrb_symbol(mrb_iv_get(mrb, self, MRB_IVSYM(meth)));
  mrb_value args = mrb_iv_get(mrb, self, MRB_IVSYM(args));
  if (meth == MRB_SYM(each_slice)) {
    mrb_int n = mrb_integer(RARRAY_PTR(args)[0]);
    if (mrb_array_p(obj)) {
      mrb_int len = RARRAY_LEN(obj);
      mrb_int capa = len > 0 ? (len - 1) / n + 1 : 0;
      if (capa > 1000000) capa = 1000000;
      mrb_value out = mrb_ary_new_capa(mrb, capa);
      int ai = mrb_gc_arena_save(mrb);
      for (mrb_int i = 0; i < len; i += n) {
        mrb_int rem = len - i;
        mrb_int chunk = rem < n ? rem : n;
        mrb_ary_push(mrb, out, mrb_ary_new_from_values(mrb, chunk, RARRAY_PTR(obj) + i));
        mrb_gc_arena_restore(mrb, ai);
      }
      return out;
    }
    else {
      mrb_int beg, last;
      mrb_bool done;
      range_bounds(obj, &beg, &last, &done);
      mrb_int capa = 0;
      if (!done) {
        uint64_t total = (uint64_t)last - (uint64_t)beg + 1ULL;
        uint64_t slices = (total - 1ULL) / (uint64_t)n + 1ULL;
        capa = slices > 1000000ULL ? 1000000 : (mrb_int)slices;
      }
      mrb_value out = mrb_ary_new_capa(mrb, capa);
      int ai = mrb_gc_arena_save(mrb);
      mrb_int cur = beg;
      while (!done) {
        mrb_ary_push(mrb, out, make_range_slice(mrb, cur, last, n, &cur, &done));
        mrb_gc_arena_restore(mrb, ai);
      }
      return out;
    }
  }
  if (meth == MRB_SYM(each_cons)) {
    mrb_int n = mrb_integer(RARRAY_PTR(args)[0]);
    if (mrb_array_p(obj)) {
      mrb_int len = RARRAY_LEN(obj);
      if (len < n) return mrb_ary_new(mrb);
      mrb_int count = len - n + 1;
      mrb_value out = mrb_ary_new_capa(mrb, count > 1000000 ? 1000000 : count);
      int ai = mrb_gc_arena_save(mrb);
      for (mrb_int i = 0; i < count; i++) {
        mrb_ary_push(mrb, out, mrb_ary_new_from_values(mrb, n, RARRAY_PTR(obj) + i));
        mrb_gc_arena_restore(mrb, ai);
      }
      return out;
    }
    else {
      mrb_int beg, last;
      mrb_bool done;
      range_bounds(obj, &beg, &last, &done);
      if (done) return mrb_ary_new(mrb);
      uint64_t total = (uint64_t)last - (uint64_t)beg + 1ULL;
      if (total < (uint64_t)n) return mrb_ary_new(mrb);
      uint64_t count = total - (uint64_t)n + 1ULL;
      mrb_value out = mrb_ary_new_capa(mrb, count > 1000000ULL ? 1000000 : (mrb_int)count);
      int ai = mrb_gc_arena_save(mrb);
      for (uint64_t k = 0; k < count; k++) {
        mrb_value ary = mrb_ary_new_capa(mrb, n);
        mrb_value *ptr = RARRAY_PTR(ary);
        mrb_int start = beg + (mrb_int)k;
        for (mrb_int j = 0; j < n; j++) ptr[j] = mrb_fixnum_value(start + j);
        ARY_SET_LEN(mrb_ary_ptr(ary), n);
        mrb_ary_push(mrb, out, ary);
        mrb_gc_arena_restore(mrb, ai);
      }
      return out;
    }
  }
  if (meth == MRB_SYM(times)) {
    mrb_int n = mrb_integer(obj);
    if (n <= 0) return mrb_ary_new(mrb);
    mrb_value out = mrb_ary_new_capa(mrb, n);
    mrb_value *ptr = RARRAY_PTR(out);
    for (mrb_int i = 0; i < n; i++) ptr[i] = mrb_fixnum_value(i);
    ARY_SET_LEN(mrb_ary_ptr(out), n);
    return out;
  }
  /* each */
  if (mrb_array_p(obj)) {
    return mrb_ary_new_from_values(mrb, RARRAY_LEN(obj), RARRAY_PTR(obj));
  }
  mrb_int beg, last;
  mrb_bool done;
  range_bounds(obj, &beg, &last, &done);
  if (done) return mrb_ary_new(mrb);
  uint64_t total = (uint64_t)last - (uint64_t)beg + 1ULL;
  mrb_value out = mrb_ary_new_capa(mrb, total > 1000000ULL ? 1000000 : (mrb_int)total);
  for (mrb_int cur = beg; ; cur++) {
    mrb_ary_push(mrb, out, mrb_fixnum_value(cur));
    if (cur == last) break;
  }
  return out;
}

static mrb_bool p_enum_map(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_blk0_proc(mrb, self, argc, argv, blk) && enum_known_source(mrb, self);
}

static mrb_value d_enum_map(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb);
  mrb_sym sym = blk_sym(blk);
  mrb_value obj = mrb_iv_get(mrb, self, MRB_IVSYM(obj));
  mrb_sym meth = mrb_symbol(mrb_iv_get(mrb, self, MRB_IVSYM(meth)));
  mrb_value args = mrb_iv_get(mrb, self, MRB_IVSYM(args));
  if (meth == MRB_SYM(times)) {
    mrb_int n = mrb_integer(obj);
    if (n <= 0) return mrb_ary_new(mrb);
    mrb_value out = mrb_ary_new_capa(mrb, n);
    if (!sym) {
      struct oruby_vm_iter vit;
      mrb_value res;
      vit.kind = ORB_ITER_RANGE_MAP;
      vit.i = 0;
      vit.yield_argc = 1;
      vit.src = obj;
      vit.out = out;
      vit.cur = 0;
      vit.last = n - 1;
      vit.done = FALSE;
      vit.cur_elem = vit.out2 = mrb_nil_value();
      if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
    }
    int ai = mrb_gc_arena_save(mrb);
    for (mrb_int i = 0; i < n; i++) {
      mrb_ary_push(mrb, out, yield1(mrb, blk, sym, mrb_fixnum_value(i)));
      if ((i & 63) == 63) mrb_gc_arena_restore(mrb, ai);
    }
    return out;
  }
  if (meth == MRB_SYM(each)) {
    if (mrb_array_p(obj)) {
      mrb_value out = mrb_ary_new_capa(mrb, RARRAY_LEN(obj));
      if (!sym) {
        struct oruby_vm_iter vit;
        mrb_value res;
        vit.kind = ORB_ITER_ARY_MAP;
        vit.i = 0;
        vit.yield_argc = 1;
        vit.src = obj;
        vit.out = out;
        vit.cur_elem = vit.out2 = mrb_nil_value();
        if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
      }
      int ai = mrb_gc_arena_save(mrb);
      for (mrb_int i = 0; i < RARRAY_LEN(obj); i++) {
        mrb_ary_push(mrb, out, yield1(mrb, blk, sym, RARRAY_PTR(obj)[i]));
        if ((i & 63) == 63) mrb_gc_arena_restore(mrb, ai);
      }
      return out;
    }
    mrb_int beg, last;
    mrb_bool done;
    range_bounds(obj, &beg, &last, &done);
    mrb_value out = mrb_ary_new(mrb);
    if (!sym) {
      struct oruby_vm_iter vit;
      mrb_value res;
      vit.kind = ORB_ITER_RANGE_MAP;
      vit.i = 0;
      vit.yield_argc = 1;
      vit.src = obj;
      vit.out = out;
      vit.cur = beg;
      vit.last = last;
      vit.done = done;
      vit.cur_elem = vit.out2 = mrb_nil_value();
      if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
    }
    int ai = mrb_gc_arena_save(mrb);
    for (mrb_int cur = beg; !done; ) {
      mrb_ary_push(mrb, out, yield1(mrb, blk, sym, mrb_fixnum_value(cur)));
      if ((cur & 63) == 63) mrb_gc_arena_restore(mrb, ai);
      if (cur == last) break;
      cur++;
    }
    return out;
  }
  if (meth == MRB_SYM(each_slice)) {
    mrb_int n = mrb_integer(RARRAY_PTR(args)[0]);
    if (mrb_array_p(obj)) {
      mrb_int len = RARRAY_LEN(obj);
      n = slice_size(obj, n);
      mrb_int capa = len > 0 ? (len - 1) / n + 1 : 0;
      if (capa > 1000000) capa = 1000000;
      mrb_value out = mrb_ary_new_capa(mrb, capa);
      if (mrb->code_fetch_hook == NULL && sym == MRB_SYM(first) &&
          ary_class_fn_is(mrb, MRB_SYM(first), ary_first_fn, ary_first_builtin)) {
        for (mrb_int i = 0; i < len; i += n) mrb_ary_push(mrb, out, RARRAY_PTR(obj)[i]);
        return out;
      }
      if (mrb->code_fetch_hook == NULL && sym == MRB_SYM(last) &&
          ary_class_fn_is(mrb, MRB_SYM(last), ary_last_fn, ary_last_builtin)) {
        for (mrb_int i = 0; i < len; i += n) {
          mrb_int last_i = i + n - 1;
          if (last_i >= len) last_i = len - 1;
          mrb_ary_push(mrb, out, RARRAY_PTR(obj)[last_i]);
        }
        return out;
      }
      if (!sym) {
        struct oruby_vm_iter vit;
        mrb_value res;
        vit.kind = ORB_ITER_ARY_SLICE_MAP;
        vit.i = 0;
        vit.yield_argc = 1;
        vit.src = obj;
        vit.out = out;
        vit.step_n = n;
        vit.cur_elem = vit.out2 = mrb_nil_value();
        if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
      }
      int ai = mrb_gc_arena_save(mrb);
      for (mrb_int i = 0, chunk = n; chunk == n && i < RARRAY_LEN(obj); i += n) {
        mrb_int rem = RARRAY_LEN(obj) - i;
        chunk = rem < n ? rem : n;
        mrb_value slice = mrb_ary_new_from_values(mrb, chunk, RARRAY_PTR(obj) + i);
        mrb_ary_push(mrb, out, yield1(mrb, blk, sym, slice));
        mrb_gc_arena_restore(mrb, ai);
      }
      return out;
    }
    mrb_int beg, last;
    mrb_bool done;
    range_bounds(obj, &beg, &last, &done);
    mrb_value out = mrb_ary_new(mrb);
    if (mrb->code_fetch_hook == NULL && sym == MRB_SYM(first) &&
        ary_class_fn_is(mrb, MRB_SYM(first), ary_first_fn, ary_first_builtin)) {
      mrb_int cur = beg;
      while (!done) {
        mrb_ary_push(mrb, out, mrb_fixnum_value(cur));
        uint64_t rem = (uint64_t)last - (uint64_t)cur + 1ULL;
        if (rem <= (uint64_t)n) done = TRUE;
        else cur += n;
      }
      return out;
    }
    if (mrb->code_fetch_hook == NULL && sym == MRB_SYM(last) &&
        ary_class_fn_is(mrb, MRB_SYM(last), ary_last_fn, ary_last_builtin)) {
      mrb_int cur = beg;
      while (!done) {
        uint64_t rem = (uint64_t)last - (uint64_t)cur + 1ULL;
        if (rem <= (uint64_t)n) {
          mrb_ary_push(mrb, out, mrb_fixnum_value(last));
          done = TRUE;
        }
        else {
          mrb_ary_push(mrb, out, mrb_fixnum_value(cur + n - 1));
          cur += n;
        }
      }
      return out;
    }
    if (!sym) {
      struct oruby_vm_iter vit;
      mrb_value res;
      vit.kind = ORB_ITER_RANGE_SLICE_MAP;
      vit.i = 0;
      vit.yield_argc = 1;
      vit.src = obj;
      vit.out = out;
      vit.cur = beg;
      vit.last = last;
      vit.step_n = n;
      vit.done = done;
      vit.cur_elem = vit.out2 = mrb_nil_value();
      if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
    }
    int ai = mrb_gc_arena_save(mrb);
    mrb_int cur = beg;
    while (!done) {
      mrb_value slice = make_range_slice(mrb, cur, last, n, &cur, &done);
      mrb_ary_push(mrb, out, yield1(mrb, blk, sym, slice));
      mrb_gc_arena_restore(mrb, ai);
    }
    return out;
  }
  /* each_cons */
  mrb_int n = mrb_integer(RARRAY_PTR(args)[0]);
  if (mrb_array_p(obj)) {
    mrb_value out = mrb_ary_new(mrb);
    mrb_value buf = mrb_ary_new(mrb); /* the last n read, whatever the block does to obj */
    int ai = mrb_gc_arena_save(mrb);
    for (mrb_int i = 0; i < RARRAY_LEN(obj); i++) {
      mrb_ary_push(mrb, buf, RARRAY_PTR(obj)[i]);
      if (RARRAY_LEN(buf) > n) mrb_ary_shift(mrb, buf);
      if (RARRAY_LEN(buf) < n) continue;
      mrb_ary_push(mrb, out, yield1(mrb, blk, sym, mrb_ary_new_from_values(mrb, n, RARRAY_PTR(buf))));
      mrb_gc_arena_restore(mrb, ai);
    }
    return out;
  }
  mrb_int beg, last;
  mrb_bool done;
  range_bounds(obj, &beg, &last, &done);
  mrb_value out = mrb_ary_new(mrb);
  if (done) return out;
  uint64_t total = (uint64_t)last - (uint64_t)beg + 1ULL;
  if (total < (uint64_t)n) return out;
  uint64_t count = total - (uint64_t)n + 1ULL;
  int ai = mrb_gc_arena_save(mrb);
  for (uint64_t k = 0; k < count; k++) {
    mrb_value ary = mrb_ary_new_capa(mrb, n);
    mrb_value *ptr = RARRAY_PTR(ary);
    mrb_int start = beg + (mrb_int)k;
    for (mrb_int j = 0; j < n; j++) ptr[j] = mrb_fixnum_value(start + j);
    ARY_SET_LEN(mrb_ary_ptr(ary), n);
    mrb_ary_push(mrb, out, yield1(mrb, blk, sym, ary));
    mrb_gc_arena_restore(mrb, ai);
  }
  return out;
}

static mrb_bool p_enum_with_index(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_proc_p(blk) || !root_fiber(mrb)) return FALSE;
  if (argc > 1) return FALSE;
  if (argc == 1) {
    if (!mrb_nil_p(argv[0])) {
      if (!mrb_fixnum_p(argv[0])) return FALSE;
      mrb_int off = mrb_integer(argv[0]);
      if (off < -(MRB_INT_MAX / 4) || off > (MRB_INT_MAX / 4)) return FALSE;
    }
  }
  mrb_value obj, args;
  mrb_sym meth;
  if (!enum_plain_self(mrb, self, &obj, &meth, &args)) return FALSE;
  if (RARRAY_LEN(args) != 0) return FALSE;
  if (meth == MRB_SYM(map) || meth == MRB_SYM(collect)) {
    if (mrb_array_p(obj)) return fn_is(mrb, obj, meth, ary_map_fn);
    if (int_range(obj)) return fn_is(mrb, obj, meth, range_map_fn);
    return FALSE;
  }
  if (meth == MRB_SYM(each)) {
    if (mrb_array_p(obj)) return fn_is(mrb, obj, meth, ary_each_fn);
    if (int_range(obj)) return fn_is(mrb, obj, meth, range_each_fn);
    return FALSE;
  }
  return FALSE;
}

static mrb_value d_enum_with_index(mrb_state *mrb, mrb_value self) {
  mrb_int argc = mrb_get_argc(mrb);
  const mrb_value *argv = mrb_get_argv(mrb);
  mrb_int offset = (argc == 1 && mrb_fixnum_p(argv[0])) ? mrb_integer(argv[0]) : 0;
  mrb_value blk = cur_blk(mrb);
  mrb_value obj = mrb_iv_get(mrb, self, MRB_IVSYM(obj));
  mrb_sym meth = mrb_symbol(mrb_iv_get(mrb, self, MRB_IVSYM(meth)));
  mrb_bool is_map = (meth == MRB_SYM(map) || meth == MRB_SYM(collect));
  if (mrb_array_p(obj)) {
    mrb_value out = is_map ? mrb_ary_new_capa(mrb, RARRAY_LEN(obj)) : mrb_nil_value();
    struct oruby_vm_iter vit;
    mrb_value res;
    vit.kind = is_map ? ORB_ITER_ARY_MAP_INDEX : ORB_ITER_ARY_EACH_INDEX;
    vit.i = 0;
    vit.yield_argc = 2;
    vit.src = obj;
    vit.out = out;
    vit.count = offset;
    vit.cur_elem = vit.out2 = mrb_nil_value();
    if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
    int ai = mrb_gc_arena_save(mrb);
    for (mrb_int i = 0; i < RARRAY_LEN(obj); i++) {
      mrb_value pair[2] = {RARRAY_PTR(obj)[i], mrb_int_value(mrb, offset + i)};
      mrb_value v = mrb_yield_argv(mrb, blk, 2, pair);
      if (is_map) mrb_ary_push(mrb, out, v);
      if ((i & 63) == 63) mrb_gc_arena_restore(mrb, ai);
    }
    return is_map ? out : obj;
  }
  mrb_int beg, last;
  mrb_bool done;
  range_bounds(obj, &beg, &last, &done);
  mrb_value out = is_map ? mrb_ary_new(mrb) : mrb_nil_value();
  struct oruby_vm_iter vit;
  mrb_value res;
  vit.kind = is_map ? ORB_ITER_RANGE_MAP_INDEX : ORB_ITER_RANGE_EACH_INDEX;
  vit.i = 0;
  vit.yield_argc = 2;
  vit.src = obj;
  vit.out = out;
  vit.cur = beg;
  vit.last = last;
  vit.count = offset;
  vit.done = done;
  vit.cur_elem = vit.out2 = mrb_nil_value();
  if (oruby_vm_iter_run(mrb, blk, &vit, &res)) return res;
  int ai = mrb_gc_arena_save(mrb);
  mrb_int idx = 0;
  for (mrb_int cur = beg; !done; idx++) {
    mrb_value pair[2] = {mrb_fixnum_value(cur), mrb_int_value(mrb, offset + idx)};
    mrb_value v = mrb_yield_argv(mrb, blk, 2, pair);
    if (is_map) mrb_ary_push(mrb, out, v);
    if ((idx & 63) == 63) mrb_gc_arena_restore(mrb, ai);
    if (cur == last) break;
    cur++;
  }
  return is_map ? out : obj;
}

/* ---- Set ----
   35_set.rb keeps the members in a Hash (@__cbi, an identity Hash after
   compare_by_identity) and counts the iterations running (@__iter). A Set
   without that Hash (its initialize did not call super) goes to Ruby, and so
   do the ones a subclass's own #add would have to see. */

static mrb_func_t set_add_fn; /* our #add, once installed */

/* the Hash of members, or nil */
static mrb_value set_hash(mrb_state *mrb, mrb_value self) {
  mrb_value h = mrb_iv_get(mrb, self, MRB_IVSYM(__cbi));
  return mrb_hash_p(h) ? h : mrb_nil_value();
}
static mrb_bool set_idle(mrb_state *mrb, mrb_value self) {
  mrb_value it = mrb_iv_get(mrb, self, MRB_IVSYM(__iter));
  return mrb_nil_p(it) || (mrb_integer_p(it) && mrb_integer(it) <= 0);
}
/* a Set whose #add is Set's */
static mrb_bool set_exact(mrb_state *mrb, mrb_value v) {
  if (mrb_type(v) != MRB_TT_SET || !set_add_fn) return FALSE;
  struct RClass *c = mrb_class(mrb, v);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, MRB_SYM(add));
  return !MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m) && MRB_METHOD_FUNC(m) == set_add_fn;
}
/* what another argument's members are: a Set's Hash, an Array; undef: other */
static mrb_value set_members(mrb_state *mrb, mrb_value v) {
  if (mrb_array_p(v)) return ary_plain_each(mrb, v) ? v : mrb_undef_value();
  if (set_exact(mrb, v)) {
    mrb_value h = set_hash(mrb, v);
    if (!mrb_nil_p(h)) return mrb_hash_keys(mrb, h);
  }
  return mrb_undef_value();
}
static mrb_bool set_arg_ok(mrb_state *mrb, mrb_value v) {
  return mrb_array_p(v) ? ary_plain_each(mrb, v) : set_exact(mrb, v) && !mrb_nil_p(set_hash(mrb, v));
}

static mrb_bool p_set_read(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 0 && mrb_nil_p(blk) && !mrb_nil_p(set_hash(mrb, self));
}
static mrb_bool p_set_include(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_nil_p(blk) && !mrb_nil_p(set_hash(mrb, self));
}
static mrb_bool p_set_delete(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_set_include(mrb, self, argc, argv, blk) && !mrb_frozen_p(mrb_basic_ptr(self));
}
static mrb_bool p_set_add(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_set_delete(mrb, self, argc, argv, blk) && set_idle(mrb, self);
}
static mrb_bool p_set_add_p(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_set_add(mrb, self, argc, argv, blk) && set_exact(mrb, self);
}
/* set op enum, enum a Set or an Array */
static mrb_bool p_set_op(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_nil_p(blk) && set_exact(mrb, self) && !mrb_nil_p(set_hash(mrb, self)) && set_arg_ok(mrb, argv[0]);
}
static mrb_bool p_set_merge(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_set_op(mrb, self, argc, argv, blk) && !mrb_frozen_p(mrb_basic_ptr(self)) && set_idle(mrb, self);
}
/* set op set */
static mrb_bool p_set_rel(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return p_set_op(mrb, self, argc, argv, blk) && !mrb_array_p(argv[0]);
}

static mrb_value d_set_include(mrb_state *mrb, mrb_value self) {
  return mrb_bool_value(mrb_hash_key_p(mrb, set_hash(mrb, self), mrb_get_argv(mrb)[0]));
}
static mrb_value d_set_add(mrb_state *mrb, mrb_value self) {
  mrb_hash_set(mrb, set_hash(mrb, self), mrb_get_argv(mrb)[0], mrb_true_value());
  return self;
}
static mrb_value d_set_add_p(mrb_state *mrb, mrb_value self) {
  mrb_value h = set_hash(mrb, self);
  mrb_int n = mrb_hash_size(mrb, h);
  mrb_hash_set(mrb, h, mrb_get_argv(mrb)[0], mrb_true_value());
  return mrb_hash_size(mrb, h) == n ? mrb_nil_value() : self;
}
static mrb_value d_set_delete(mrb_state *mrb, mrb_value self) {
  mrb_hash_delete_key(mrb, set_hash(mrb, self), mrb_get_argv(mrb)[0]);
  return self;
}
static mrb_value d_set_size(mrb_state *mrb, mrb_value self) { return mrb_int_value(mrb, mrb_hash_size(mrb, set_hash(mrb, self))); }
static mrb_value d_set_empty(mrb_state *mrb, mrb_value self) { return mrb_bool_value(mrb_hash_size(mrb, set_hash(mrb, self)) == 0); }
static mrb_value d_set_to_a(mrb_state *mrb, mrb_value self) { return mrb_hash_keys(mrb, set_hash(mrb, self)); }

/* the members are taken from the argument before the first is looked at: a
   #hash or #eql? of theirs may change it. An Array is walked by index. */
static void set_add_all(mrb_state *mrb, mrb_value h, mrb_value members) {
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(members); i++) {
    mrb_hash_set(mrb, h, RARRAY_PTR(members)[i], mrb_true_value());
    mrb_gc_arena_restore(mrb, ai);
  }
}
static mrb_value d_set_merge(mrb_state *mrb, mrb_value self) {
  set_add_all(mrb, set_hash(mrb, self), set_members(mrb, mrb_get_argv(mrb)[0]));
  return self;
}
static mrb_value d_set_union(mrb_state *mrb, mrb_value self) {
  mrb_value members = set_members(mrb, mrb_get_argv(mrb)[0]);
  mrb_value r = mrb_obj_dup(mrb, self);
  set_add_all(mrb, set_hash(mrb, r), members);
  return r;
}
static mrb_value d_set_difference(mrb_state *mrb, mrb_value self) {
  mrb_value members = set_members(mrb, mrb_get_argv(mrb)[0]);
  mrb_value r = mrb_obj_dup(mrb, self), h = set_hash(mrb, r);
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(members) && mrb_hash_size(mrb, h) > 0; i++) {
    mrb_hash_delete_key(mrb, h, RARRAY_PTR(members)[i]);
    mrb_gc_arena_restore(mrb, ai);
  }
  return r;
}
/* in the order of the argument, as MRI's */
static mrb_value d_set_intersection(mrb_state *mrb, mrb_value self) {
  mrb_value members = set_members(mrb, mrb_get_argv(mrb)[0]), h = set_hash(mrb, self);
  mrb_value r = mrb_funcall_id(mrb, self, MRB_SYM(__new_like_self), 0), to = set_hash(mrb, r);
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(members); i++) {
    mrb_value o = RARRAY_PTR(members)[i];
    if (mrb_hash_key_p(mrb, h, o)) mrb_hash_set(mrb, to, o, mrb_true_value());
    mrb_gc_arena_restore(mrb, ai);
  }
  return r;
}
/* whether all (or any) of a's members are in b */
static mrb_bool set_in(mrb_state *mrb, mrb_value a, mrb_value b, mrb_bool any) {
  mrb_value members = mrb_hash_keys(mrb, a);
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = 0; i < RARRAY_LEN(members); i++) {
    if (mrb_hash_key_p(mrb, b, RARRAY_PTR(members)[i]) == any) return any;
    mrb_gc_arena_restore(mrb, ai);
  }
  return !any;
}
static mrb_value d_set_subset(mrb_state *mrb, mrb_value self) {
  mrb_value a = set_hash(mrb, self), b = set_hash(mrb, mrb_get_argv(mrb)[0]);
  return mrb_bool_value(mrb_hash_size(mrb, a) <= mrb_hash_size(mrb, b) && set_in(mrb, a, b, FALSE));
}
static mrb_value d_set_superset(mrb_state *mrb, mrb_value self) {
  mrb_value b = set_hash(mrb, self), a = set_hash(mrb, mrb_get_argv(mrb)[0]);
  return mrb_bool_value(mrb_hash_size(mrb, a) <= mrb_hash_size(mrb, b) && set_in(mrb, a, b, FALSE));
}
static mrb_value d_set_intersect(mrb_state *mrb, mrb_value self) {
  mrb_value a = set_hash(mrb, self), b = set_hash(mrb, mrb_get_argv(mrb)[0]);
  if (mrb_hash_size(mrb, a) > mrb_hash_size(mrb, b)) { mrb_value t = a; a = b; b = t; }
  return mrb_bool_value(set_in(mrb, a, b, TRUE));
}
/* (an identity Set equals none that is not one: 35_set.rb) */
static mrb_bool p_set_eq(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!p_set_rel(mrb, self, argc, argv, blk)) return FALSE;
  return ((mrb_hash_ptr(set_hash(mrb, self))->flags ^ mrb_hash_ptr(set_hash(mrb, argv[0]))->flags) & MRB_HASH_COMPARE_BY_IDENTITY) == 0;
}
static mrb_value d_set_eq(mrb_state *mrb, mrb_value self) {
  mrb_value a = set_hash(mrb, self), b = set_hash(mrb, mrb_get_argv(mrb)[0]);
  return mrb_bool_value(mrb_hash_size(mrb, a) == mrb_hash_size(mrb, b) && set_in(mrb, b, a, FALSE));
}

/* ---- sort_by ----
   the elements and their keys, then a stable merge sort of the indexes. Keys
   that are all Integers, all Floats, all Strings or all Symbols are compared
   here, as long as their class's <=> is the builtin; others by #<=>. The
   work space is a String's, so that an exception out of <=> leaks nothing. */

typedef union { mrb_int i; mrb_float f; } sort_num;
typedef struct { sort_num n; mrb_int at; } sort_ent;
enum { SORT_CALL, SORT_INT, SORT_FLO, SORT_STR };
static mrb_func_t sort_cmp_fn[4]; /* the builtin <=> by kind */

mrb_noreturn void oruby_cmperr(mrb_state *mrb, mrb_value a, mrb_value b);

static mrb_bool sort_le(mrb_state *mrb, int kind, const mrb_value *keys, const sort_ent *a, const sort_ent *b) {
  switch (kind) {
  case SORT_INT: return a->n.i <= b->n.i;
  case SORT_FLO: return a->n.f <= b->n.f;
  case SORT_STR: return mrb_str_cmp(mrb, keys[a->at], keys[b->at]) <= 0;
  }
  mrb_value x = keys[a->at], y = keys[b->at];
  int ai = mrb_gc_arena_save(mrb);
  mrb_value c = mrb_funcall_argv(mrb, x, MRB_OPSYM(cmp), 1, &y);
  mrb_bool le;
  if (mrb_nil_p(c)) oruby_cmperr(mrb, x, y);
  if (mrb_integer_p(c)) le = mrb_integer(c) <= 0;
  else {
    mrb_value zero = mrb_fixnum_value(0);
    le = !mrb_test(mrb_funcall_argv(mrb, c, MRB_OPSYM(gt), 1, &zero));
  }
  mrb_gc_arena_restore(mrb, ai);
  return le;
}

static int sort_kind(mrb_state *mrb, const mrb_value *keys, mrb_int n) {
  int kind;
  struct RClass *c;
  if (mrb_integer_p(keys[0])) { kind = SORT_INT; c = mrb->integer_class; }
  else if (mrb_float_p(keys[0])) { kind = SORT_FLO; c = mrb->float_class; }
  else if (mrb_string_p(keys[0])) { kind = SORT_STR; c = mrb->string_class; }
  else return SORT_CALL;
  for (mrb_int i = 0; i < n; i++) {
    switch (kind) {
    case SORT_INT: if (!mrb_integer_p(keys[i])) return SORT_CALL; break;
    case SORT_FLO: if (!mrb_float_p(keys[i]) || isnan(mrb_float(keys[i]))) return SORT_CALL; break;
    default: if (!mrb_string_p(keys[i]) || mrb_basic_ptr(keys[i])->c != c) return SORT_CALL;
    }
  }
  mrb_method_t m = mrb_method_search_vm(mrb, &c, MRB_OPSYM(cmp));
  return !MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m) && MRB_METHOD_FUNC(m) == sort_cmp_fn[kind] ? kind : SORT_CALL;
}

#define SORT_RUN 8
static __attribute__((always_inline)) inline void sort_merge(mrb_state *mrb, int kind, const mrb_value *keys, sort_ent **pa, sort_ent **pb, mrb_int n) {
  sort_ent *a = *pa, *b = *pb;
  for (mrb_int lo = 0; lo < n; lo += SORT_RUN) {
    mrb_int hi = lo + SORT_RUN < n ? lo + SORT_RUN : n;
    for (mrb_int i = lo + 1; i < hi; i++) {
      sort_ent e = a[i];
      mrb_int j = i;
      while (j > lo && !sort_le(mrb, kind, keys, &a[j - 1], &e)) { a[j] = a[j - 1]; j--; }
      a[j] = e;
    }
  }
  for (mrb_int w = SORT_RUN; w < n; w *= 2) {
    for (mrb_int lo = 0; lo < n; lo += 2 * w) {
      mrb_int mid = lo + w < n ? lo + w : n, hi = lo + 2 * w < n ? lo + 2 * w : n;
      mrb_int i = lo, j = mid, k = lo;
      if (mid == hi || sort_le(mrb, kind, keys, &a[mid - 1], &a[mid])) {
        memcpy(b + lo, a + lo, sizeof(sort_ent) * (size_t)(hi - lo));
        continue;
      }
      while (i < mid && j < hi) b[k++] = sort_le(mrb, kind, keys, &a[i], &a[j]) ? a[i++] : a[j++];
      if (i < mid) memcpy(b + k, a + i, sizeof(sort_ent) * (size_t)(mid - i));
      else memcpy(b + k, a + j, sizeof(sort_ent) * (size_t)(hi - j));
    }
    sort_ent *t = a; a = b; b = t;
  }
  *pa = a;
  *pb = b;
}

/* elems in the order of their keys, a new Array */
static mrb_value sort_by_keys(mrb_state *mrb, mrb_value elems, mrb_value keys) {
  mrb_int n = RARRAY_LEN(keys);
  if (n < 2) return elems;
  const mrb_value *k = RARRAY_PTR(keys);
  int kind = sort_kind(mrb, k, n);
  if (n > (mrb_int)(INT32_MAX / (2 * sizeof(sort_ent)))) mrb_raise(mrb, E_ARGUMENT_ERROR, "array size too big");
  mrb_value space = mrb_str_new(mrb, NULL, (mrb_int)(sizeof(sort_ent) * 2 * (size_t)n));
  sort_ent *a = (sort_ent *)RSTRING_PTR(space), *b = a + n;
  for (mrb_int i = 0; i < n; i++) {
    a[i].at = i;
    if (kind == SORT_INT) a[i].n.i = mrb_integer(k[i]);
    else if (kind == SORT_FLO) a[i].n.f = mrb_float(k[i]);
  }
  switch (kind) {
  case SORT_INT: sort_merge(mrb, SORT_INT, k, &a, &b, n); break;
  case SORT_FLO: sort_merge(mrb, SORT_FLO, k, &a, &b, n); break;
  default: sort_merge(mrb, kind, k, &a, &b, n);
  }
  mrb_value out = mrb_ary_new_capa(mrb, n);
  mrb_value *to = RARRAY_PTR(out);
  for (mrb_int i = 0; i < n; i++) to[i] = RARRAY_PTR(elems)[a[i].at];
  ARY_SET_LEN(mrb_ary_ptr(out), n);
  return out;
}
/* Array#__oruby_sort_by_keys(keys): sort_by's Ruby definition (06_array.rb,
   for a call inside a Fiber) ends with it; self and keys are its own */
static mrb_value ary_sort_by_keys_m(mrb_state *mrb, mrb_value self) {
  mrb_value keys = mrb_get_arg1(mrb);
  if (!mrb_array_p(keys) || RARRAY_LEN(keys) != RARRAY_LEN(self)) mrb_raise(mrb, E_ARGUMENT_ERROR, "a key for each element");
  return sort_by_keys(mrb, self, keys);
}

static mrb_value d_e_sort_by(mrb_state *mrb, mrb_value self) {
  mrb_value blk = cur_blk(mrb), e;
  mrb_sym sym = blk_sym(blk);
  mrb_value elems = mrb_ary_new(mrb), keys = mrb_ary_new(mrb);
  eiter it;
  eiter_init(mrb, &it, self, enum_kind(mrb, self));
  int ai = mrb_gc_arena_save(mrb);
  while (eiter_next(mrb, &it, &e)) {
    mrb_ary_push(mrb, elems, e);
    mrb_ary_push(mrb, keys, yield1(mrb, blk, sym, e));
    mrb_gc_arena_restore(mrb, ai);
  }
  return sort_by_keys(mrb, elems, keys);
}

/* ---- Array#rotate, #transpose ---- */
static mrb_bool p_ary_rotate(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return mrb_nil_p(blk) && (argc == 0 || (argc == 1 && mrb_integer_p(argv[0])));
}
static mrb_value d_ary_rotate(mrb_state *mrb, mrb_value self) {
  mrb_int n = RARRAY_LEN(self), k = mrb_get_argc(mrb) ? mrb_integer(mrb_get_argv(mrb)[0]) : 1;
  if (n == 0) return mrb_ary_new(mrb);
  k %= n;
  if (k < 0) k += n;
  mrb_value r = mrb_ary_new_from_values(mrb, n, RARRAY_PTR(self));
  mrb_value *to = RARRAY_PTR(r);
  const mrb_value *from = RARRAY_PTR(self);
  for (mrb_int i = 0; i < n - k; i++) to[i] = from[i + k];
  for (mrb_int i = 0; i < k; i++) to[n - k + i] = from[i];
  return r;
}
static mrb_bool p_ary_transpose(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 0 || !mrb_nil_p(blk)) return FALSE;
  for (mrb_int i = 0; i < RARRAY_LEN(self); i++) if (!mrb_array_p(RARRAY_PTR(self)[i])) return FALSE;
  return TRUE;
}
static mrb_value d_ary_transpose(mrb_state *mrb, mrb_value self) {
  mrb_int rows = RARRAY_LEN(self);
  if (rows == 0) return mrb_ary_new(mrb);
  mrb_int cols = RARRAY_LEN(RARRAY_PTR(self)[0]);
  for (mrb_int r = 1; r < rows; r++) {
    mrb_int c = RARRAY_LEN(RARRAY_PTR(self)[r]);
    if (c != cols) mrb_raisef(mrb, E_INDEX_ERROR, "element size differs (%i should be %i)", c, cols);
  }
  mrb_value out = mrb_ary_new_capa(mrb, cols);
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int c = 0; c < cols; c++) {
    mrb_value line = mrb_ary_new_capa(mrb, rows);
    /* (nothing is allocated until it is full) */
    mrb_value *to = RARRAY_PTR(line);
    for (mrb_int r = 0; r < rows; r++) to[r] = RARRAY_PTR(RARRAY_PTR(self)[r])[c];
    ARY_SET_LEN(mrb_ary_ptr(line), rows);
    mrb_ary_push(mrb, out, line);
    mrb_gc_arena_restore(mrb, ai);
  }
  return out;
}

/* ---- Range#===, #cover?, #include? ----
   of Integers (either end open), of Floats, and for === and cover? of
   ASCII or plain Strings: compared here */
static mrb_bool p_range_has(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (argc != 1 || !mrb_nil_p(blk)) return FALSE;
  struct RRange *r = mrb_range_raw_ptr(self);
  mrb_value b = RANGE_BEG(r), e = RANGE_END(r), v = argv[0];
  if (mrb_integer_p(v)) return (mrb_integer_p(b) && (mrb_integer_p(e) || mrb_nil_p(e))) || (mrb_nil_p(b) && mrb_integer_p(e));
  return mrb_float_p(v) && mrb_float_p(b) && mrb_float_p(e);
}
static mrb_bool p_range_cover(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (p_range_has(mrb, self, argc, argv, blk)) return TRUE;
  if (argc != 1 || !mrb_nil_p(blk)) return FALSE;
  struct RRange *r = mrb_range_raw_ptr(self);
  mrb_value v[3] = {RANGE_BEG(r), RANGE_END(r), argv[0]};
  for (int i = 0; i < 3; i++) if (!mrb_string_p(v[i]) || mrb_basic_ptr(v[i])->c != mrb->string_class) return FALSE;
  return TRUE;
}
static mrb_value d_range_has(mrb_state *mrb, mrb_value self) {
  struct RRange *r = mrb_range_raw_ptr(self);
  mrb_value b = RANGE_BEG(r), e = RANGE_END(r), v = mrb_get_argv(mrb)[0];
  mrb_bool excl = RANGE_EXCL(r), in;
  if (mrb_integer_p(v)) {
    mrb_int x = mrb_integer(v);
    in = (mrb_nil_p(b) || mrb_integer(b) <= x) && (mrb_nil_p(e) || (excl ? x < mrb_integer(e) : x <= mrb_integer(e)));
  }
  else if (mrb_float_p(v)) {
    mrb_float x = mrb_float(v);
    in = mrb_float(b) <= x && (excl ? x < mrb_float(e) : x <= mrb_float(e));
  }
  else {
    int c;
    in = mrb_str_cmp(mrb, b, v) <= 0 && ((c = mrb_str_cmp(mrb, v, e)) < 0 || (c == 0 && !excl));
  }
  return mrb_bool_value(in);
}

/* ---- Kernel helpers of core_ext ---- */

/* Kernel.__to_int(int) / Kernel.__implicit(obj, klass) where obj is one */
static mrb_bool p_to_int(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && int_p(argv[0]);
}
static mrb_value d_arg0(mrb_state *mrb, mrb_value self) { return mrb_get_argv(mrb)[0]; }
static mrb_bool p_implicit(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 2 && mrb_class_p(argv[1]) && mrb_obj_is_kind_of(mrb, argv[0], mrb_class_ptr(argv[1]));
}

/* The shared frozen copy of a plain UTF-8 or BINARY String without instance
   variables: what Kernel.__oruby_fstring (27_string.rb) finds in its table,
   {encoding => {str => fstr}}; undef for another String. A literal under
   frozen_string_literal is "lit".-@, so every one comes here. */
mrb_value _orb_fstring(mrb_state *mrb, mrb_value str) {
  struct RString *s = mrb_str_ptr(str);
  int enc = RSTR_ENCODING(s);
  if (s->c != mrb->string_class || (s->flags & MRB_FL_HAS_GIV) || enc > ORB_ENC_BINARY) return mrb_undef_value();
  mrb_value kernel = mrb_obj_value(mrb->kernel_module);
  mrb_sym at = enc == ORB_ENC_BINARY ? MRB_SYM(__oruby_fstr_binary) : MRB_SYM(__oruby_fstr_utf8);
  mrb_value h = mrb_iv_get(mrb, kernel, at);
  if (!mrb_hash_p(h)) {
    struct RClass *c = mrb_class_get_id(mrb, MRB_SYM(Encoding));
    mrb_value key = mrb_const_get(mrb, mrb_obj_value(c), enc == ORB_ENC_BINARY ? MRB_SYM(BINARY) : MRB_SYM(UTF_8));
    mrb_value all = mrb_iv_get(mrb, kernel, MRB_IVSYM(__oruby_fstr));
    if (!mrb_hash_p(all)) {
      all = mrb_hash_new(mrb);
      mrb_iv_set(mrb, kernel, MRB_IVSYM(__oruby_fstr), all);
    }
    h = mrb_hash_get(mrb, all, key);
    if (!mrb_hash_p(h)) {
      h = mrb_hash_new(mrb);
      mrb_hash_set(mrb, all, key, h);
    }
    mrb_iv_set(mrb, kernel, at, h);
  }
  mrb_value f = mrb_hash_fetch(mrb, h, str, mrb_undef_value());
  if (!mrb_undef_p(f)) return f;
  f = str;
  if (!mrb_frozen_p(s)) {
    f = mrb_str_new(mrb, RSTR_PTR(s), RSTR_LEN(s));
    RSTR_ENCODING_SET(mrb_str_ptr(f), enc);
    mrb_obj_freeze(mrb, f);
  }
  mrb_hash_set(mrb, h, f, f);
  return f;
}
static mrb_bool p_str_dedup(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  struct RString *s = mrb_str_ptr(self);
  return argc == 0 && s->c == mrb->string_class && !(s->flags & MRB_FL_HAS_GIV) && RSTR_ENCODING(s) <= ORB_ENC_BINARY;
}
static mrb_value d_str_dedup(mrb_state *mrb, mrb_value self) { return _orb_fstring(mrb, self); }

/* Kernel#Integer of an Integer, or of a String of decimal digits: with no
   base one that starts with 0 is octal and the like, and goes to Ruby */
static mrb_bool p_kernel_int(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk) || argc < 1 || argc > 2) return FALSE;
  if (argc == 1 && int_p(argv[0])) return TRUE;
  if (argc == 2 && !(mrb_integer_p(argv[1]) && mrb_integer(argv[1]) == 10)) return FALSE;
  if (!mrb_string_p(argv[0]) || str_tagged(mrb, argv[0])) return FALSE;
  const char *p = RSTRING_PTR(argv[0]);
  mrb_int n = RSTRING_LEN(argv[0]);
  if (n > 0 && (*p == '-' || *p == '+')) { p++; n--; }
  if (n < 1 || n > 18 || (argc == 1 && *p == '0' && n > 1)) return FALSE;
  for (mrb_int i = 0; i < n; i++) if (p[i] < '0' || p[i] > '9') return FALSE;
  return TRUE;
}
static mrb_value d_kernel_int(mrb_state *mrb, mrb_value self) {
  mrb_value v = mrb_get_argv(mrb)[0];
  if (!mrb_string_p(v)) return v;
  const char *p = RSTRING_PTR(v), *end = p + RSTRING_LEN(v);
  mrb_bool neg = *p == '-';
  if (*p == '-' || *p == '+') p++;
  mrb_int x = 0;
  for (; p < end; p++) x = x * 10 + (*p - '0');
  return mrb_int_value(mrb, neg ? -x : x);
}

/* String#force_encoding(Encoding::UTF_8 or BINARY) */
static int enc_arg_flag(mrb_state *mrb, mrb_value enc) {
  if (!mrb_object_p(enc)) return -1;
  struct RClass *c = mrb_class_get_id(mrb, MRB_SYM(Encoding));
  if (mrb_basic_ptr(enc)->c != c) return -1;
  if (mrb_obj_eq(mrb, enc, mrb_const_get(mrb, mrb_obj_value(c), MRB_SYM(UTF_8)))) return MRB_STR_ENCODING_DEFAULT;
  if (mrb_obj_eq(mrb, enc, mrb_const_get(mrb, mrb_obj_value(c), MRB_SYM(BINARY)))) return ORB_ENC_BINARY;
  return -1;
}
static mrb_bool p_str_force_enc(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  return argc == 1 && mrb_nil_p(blk) && !mrb_frozen_p(mrb_basic_ptr(self)) && !str_tagged(mrb, self) && enc_arg_flag(mrb, argv[0]) >= 0;
}
static mrb_value d_str_force_enc(mrb_state *mrb, mrb_value self) {
  struct RString *s = mrb_str_ptr(self);
  int enc = enc_arg_flag(mrb, mrb_get_argv(mrb)[0]);
  if (RSTR_CODERANGE(s) != MRB_STR_CODERANGE_7BIT) RSTR_CODERANGE_SET(s, 0);
  RSTR_ENCODING_SET(s, enc);
  return self;
}

/* String#slice! of Integers or an Integer Range, where a character is a byte */
static mrb_bool p_str_slice_bang(mrb_state *mrb, mrb_value self, mrb_int argc, const mrb_value *argv, mrb_value blk) {
  if (!mrb_nil_p(blk) || argc < 1 || argc > 2 || mrb_frozen_p(mrb_basic_ptr(self)) || str_tagged(mrb, self)) return FALSE;
  if (!(argc == 1 ? mrb_integer_p(argv[0]) || int_range_p(argv[0]) : mrb_integer_p(argv[0]) && mrb_integer_p(argv[1]))) return FALSE;
  return RSTR_ENCODING(mrb_str_ptr(self)) == ORB_ENC_BINARY || ascii_only(self);
}
static mrb_value d_str_slice_bang(mrb_state *mrb, mrb_value self) {
  const mrb_value *argv = mrb_get_argv(mrb);
  mrb_int size = RSTRING_LEN(self), beg, n = 1;
  if (mrb_range_p(argv[0])) {
    if (mrb_range_beg_len(mrb, argv[0], &beg, &n, size, TRUE) != MRB_RANGE_OK) return mrb_nil_value();
  }
  else {
    mrb_bool one = mrb_get_argc(mrb) == 1;
    beg = mrb_integer(argv[0]);
    if (!one) n = mrb_integer(argv[1]);
    if (beg < 0) beg += size;
    if (n < 0 || beg < 0 || beg > size || (one && beg == size)) return mrb_nil_value();
    if (n > size - beg) n = size - beg;
  }
  struct RString *s = mrb_str_ptr(self);
  mrb_value out = mrb_str_new(mrb, RSTR_PTR(s) + beg, n);
  RSTR_ENCODING_SET(mrb_str_ptr(out), RSTR_ENCODING(s));
  if (n == 0) return out;
  int enc = RSTR_ENCODING(s);
  mrb_str_modify(mrb, s);
  char *p = RSTR_PTR(s);
  memmove(p + beg, p + beg + n, (size_t)(size - beg - n));
  RSTR_SET_LEN(s, size - n);
  p[size - n] = '\0';
  RSTR_ENCODING_SET(s, enc);
  return out;
}

/* ---- the table ---- */

static const fast_def fast_defs[] = {
  /* formatting: a simple format string in mruby-sprintf's C */
  {"Kernel", 0, "sprintf", p_format, NULL, -1}, /* format: an alias */
  {"String", 0, "%", p_str_mod, d_str_mod, -1},
  /* Integer */
  {"Integer", 0, "&", p_int1, NULL, -1},
  {"Integer", 0, "|", p_int1, NULL, -1},
  {"Integer", 0, "^", p_int1, NULL, -1},
  {"Integer", 0, "<=>", p_num1, NULL, -1},
  {"Integer", 0, "div", p_int1, NULL, -1},
  {"Integer", 0, "fdiv", p_fdiv, NULL, -1},
  {"Integer", 0, "**", p_int_pow, NULL, -1},
  {"Integer", 0, "[]", p_int_aref, d_int_aref, -1},
  {"Integer", 0, "gcd", p_int1, NULL, -1},
  {"Integer", 0, "lcm", p_int1, NULL, -1},
  {"Integer", 0, "<<", p_int1, NULL, -1},
  {"Integer", 0, ">>", p_int1, NULL, -1},
  {"Integer", 0, "coerce", p_int1, d_int_coerce, -1},
  {"Integer", 0, "round", p_int_ndigits, d_self, -1},
  {"Integer", 0, "floor", p_int_ndigits, d_self, -1},
  {"Integer", 0, "ceil", p_int_ndigits, d_self, -1},
  {"Integer", 0, "truncate", p_int_ndigits, d_self, -1},
  {"Integer", 0, "zero?", p_fixnum_self, d_int_zero_p, -1},
  {"Integer", 0, "pred", p_fixnum_self, d_int_pred, -1},
  {"Integer", 0, "-@", p_fixnum_self, d_int_uminus, -1},
  {"Integer", 0, "times", p_int_times, d_int_times, -1},
  {"Integer", 0, "upto", p_int_upto_downto, d_int_upto, -1},
  {"Integer", 0, "downto", p_int_upto_downto, d_int_downto, -1},
  /* Float */
  {"Float", 0, "%", p_flo_mod, NULL, -1},
  {"Float", 0, "**", p_flo_pow, NULL, -1},
  {"Float", 0, "<=>", p_num1, NULL, -1},
  {"Float", 0, "floor", p_ndigits0, NULL, -1},
  {"Float", 0, "ceil", p_ndigits0, NULL, -1},
  {"Float", 0, "round", p_flo_round, d_flo_round, -1},
  {"Float", 0, "-@", p_flo_self, d_flo_uminus, -1},
  /* Array */
  {"Array", 0, "[]", p_ary_aref, NULL, MRB_IDX_OP_ARY_AREF},
  {"Array", 0, "[]=", p_ary_aset, NULL, MRB_IDX_OP_ARY_ASET},
  {"Array", 0, "each", p_blk0, d_ary_each, -1},
  {"Array", 0, "+", p_ary_plus, NULL, -1},
  {"Array", 0, "first", p_none, NULL, -1},
  {"Array", 0, "last", p_none, NULL, -1},
  {"Array", 0, "join", p_ary_join, d_ary_join, -1},
  {"Array", 0, "map", p_blk0_proc, d_ary_map, -1},
  {"Array", 0, "select", p_blk0, d_ary_select, -1},
  {"Array", 0, "reject", p_blk0, d_ary_reject, -1},
  {"Array", 0, "count", p_ary_count, d_ary_count, -1},
  {"Array", 0, "uniq", p_ary_uniq, d_ary_uniq, -1},
  {"Array", 0, "sum", p_ary_sum, d_ary_sum, -1},
  {"Array", 0, "each_with_index", p_enum_blk0, d_ary_each_with_index, -1},
  {"Array", 0, "find", p_enum_blk0, d_ary_find, -1},
  {"Array", 0, "inject", p_ary_inject, d_ary_inject, -1},
  {"Array", 0, "tally", p_enum_none0, d_ary_tally, -1},
  {"Array", 0, "group_by", p_enum_blk0, d_ary_group_by, -1},
  {"Array", 0, "each_cons", p_e_n, d_e_each_cons, -1},
  {"Array", 0, "each_slice", p_e_n, d_e_each_slice, -1},
  {"Array", 0, "partition", p_e_blk, d_e_partition, -1},
  {"Array", 0, "each_with_object", p_e_obj, d_e_each_with_object, -1},
  {"Array", 0, "min_by", p_e_blk, d_e_min_by, -1},
  {"Array", 0, "max_by", p_e_blk, d_e_max_by, -1},
  {"Array", 0, "any?", p_e_quant, d_e_any, -1},
  {"Array", 0, "all?", p_e_quant, d_e_all, -1},
  {"Array", 0, "none?", p_e_quant, d_e_none, -1},
  /* Hash and Range: #each, and Enumerable over it */
  {"Hash", 0, "each", p_hash_each, d_hash_each, -1, 1},
  {"Range", 0, "each", p_range_each, d_range_each, -1},
  {"Hash", 0, "map", p_e_map, d_e_map, -1, 1},
  {"Hash", 0, "find", p_e_blk, d_e_find, -1, 1},
  {"Hash", 0, "any?", p_e_quant, d_e_any, -1, 1},
  {"Hash", 0, "all?", p_e_quant, d_e_all, -1, 1},
  {"Hash", 0, "none?", p_e_quant, d_e_none, -1, 1},
  {"Hash", 0, "sum", p_e_sum, d_e_sum, -1, 1},
  {"Hash", 0, "inject", p_ary_inject, d_ary_inject, -1, 1},
  {"Hash", 0, "each_with_index", p_e_blk, d_e_each_with_index, -1, 1},
  {"Hash", 0, "each_with_object", p_e_obj, d_e_each_with_object, -1, 1},
  {"Hash", 0, "min_by", p_e_blk, d_e_min_by, -1, 1},
  {"Hash", 0, "max_by", p_e_blk, d_e_max_by, -1, 1},
  {"Hash", 0, "partition", p_e_blk, d_e_partition, -1, 1},
  {"Hash", 0, "group_by", p_e_blk, d_e_group_by, -1, 1},
  {"Hash", 0, "each_slice", p_e_n, d_e_each_slice, -1, 1},
  {"Hash", 0, "each_cons", p_e_n, d_e_each_cons, -1, 1},
  {"Hash", 0, "each_key", p_hash_each, d_hash_each_key, -1, 1},
  {"Hash", 0, "first", p_hash_first, d_hash_first, -1},
  {"Hash", 0, "each_value", p_hash_each, d_hash_each_value, -1, 1},
  {"Range", 0, "select", p_e_blk, d_e_select, -1},
  {"Range", 0, "reject", p_e_blk, d_e_reject, -1},
  {"Range", 0, "map", p_e_map, d_e_map, -1},
  {"Range", 0, "find", p_e_blk, d_e_find, -1},
  {"Range", 0, "any?", p_e_quant, d_e_any, -1},
  {"Range", 0, "all?", p_e_quant, d_e_all, -1},
  {"Range", 0, "none?", p_e_quant, d_e_none, -1},
  {"Range", 0, "sum", p_e_sum, d_e_sum, -1},
  {"Range", 0, "inject", p_ary_inject, d_ary_inject, -1},
  {"Range", 0, "each_with_index", p_e_blk, d_e_each_with_index, -1},
  {"Range", 0, "each_with_object", p_e_obj, d_e_each_with_object, -1},
  {"Range", 0, "min_by", p_e_blk, d_e_min_by, -1},
  {"Range", 0, "max_by", p_e_blk, d_e_max_by, -1},
  {"Range", 0, "partition", p_e_blk, d_e_partition, -1},
  {"Range", 0, "group_by", p_e_blk, d_e_group_by, -1},
  {"Range", 0, "each_slice", p_e_n, d_e_each_slice, -1},
  {"Range", 0, "each_cons", p_e_n, d_e_each_cons, -1},
  /* String, Symbol */
  {"Kernel", 0, "Integer", p_kernel_int, d_kernel_int, -1},
  {"String", 0, "encode", p_str_encode, d_str_encode, -1},
  {"String", 0, "-@", p_str_dedup, d_str_dedup, -1},
  {"String", 0, "force_encoding", p_str_force_enc, d_str_force_enc, -1},
  {"String", 0, "slice!", p_str_slice_bang, d_str_slice_bang, -1},
  {"String", 0, "[]", p_str_aref, NULL, -1},
  {"String", 0, "index", p_str_index, NULL, -1},
  {"String", 0, "rindex", p_str_index, NULL, -1},
  {"String", 0, "byteindex", p_str_index, NULL, -1},
  {"String", 0, "byterindex", p_str_index, NULL, -1},
  {"String", 0, "start_with?", p_str_affix, d_str_start_with, -1},
  {"String", 0, "[]=", p_str_aset, NULL, -1},
  {"String", 0, "upcase", p_str_case, d_str_upcase, -1},
  {"String", 0, "downcase", p_str_case, d_str_downcase, -1},
  {"String", 0, "capitalize", p_str_case, d_str_capitalize, -1},
  {"String", 0, "swapcase", p_str_case, d_str_swapcase, -1},
  {"String", 0, "end_with?", p_str_affix, d_str_end_with, -1},
  {"String", 0, "to_sym", p_str_to_sym, NULL, -1},
  {"Symbol", 0, "inspect", p_sym_inspect, NULL, -1},
  {"Symbol", 0, "to_proc", p_none, d_sym_to_proc, -1},
  {"Proc", 0, "__oruby_sym_proc?", p_none, d_proc_symproc_p, -1},
  /* Proc */
  {"Proc", 0, "arity", p_proc_arity, d_proc_arity, -1},
  /* Hash */
  {"Hash", 0, "initialize", p_hash_init, NULL, -1},
  {"Hash", 1, "[]", p_hash_s_aref, d_hash_s_aref, -1},
  {"Hash", 0, "merge", p_hash_merge, d_hash_merge, -1},
  {"Hash", 0, "merge!", p_hash_update, d_hash_update, -1},
  {"Hash", 0, "to_h", p_hash_to_h, d_self, -1},
  {"Hash", 0, "select", p_hash_blk, d_hash_select, -1},
  {"Hash", 0, "reject", p_hash_blk, d_hash_reject, -1},
  {"Hash", 0, "hash", p_none, d_hash_hash, -1},
  {"Array", 0, "hash", p_none, d_ary_hash, -1},
  {"Kernel", 0, "hash", p_none, d_obj_hash, -1},
  {"Integer", 0, "hash", p_none, d_int_hash, -1},
  {"Float", 0, "hash", p_none, d_flo_hash, -1},
  {"String", 0, "hash", p_none, d_str_hash, -1},
  {"Hash", 0, "fetch", p_fetch, d_hash_fetch, -1},
  {"Array", 0, "fetch", p_ary_fetch, d_ary_fetch, -1},
  {"Array", 0, "|", p_ary_or, d_ary_or, -1},
  {"Array", 0, "concat", p_ary_concat, d_ary_concat, -1},
  {"Array", 0, "flat_map", p_blk0_proc, d_ary_flat_map, -1},
  {"Struct", 0, "hash", p_none, d_struct_hash, -1},
  {"Struct", 0, "each", p_blk0, d_struct_each, -1},
  /* Set */
  {"Set", 0, "include?", p_set_include, d_set_include, -1},
  {"Set", 0, "add", p_set_add, d_set_add, -1},
  {"Set", 0, "add?", p_set_add_p, d_set_add_p, -1},
  {"Set", 0, "delete", p_set_delete, d_set_delete, -1},
  {"Set", 0, "size", p_set_read, d_set_size, -1},
  {"Set", 0, "empty?", p_set_read, d_set_empty, -1},
  {"Set", 0, "to_a", p_set_read, d_set_to_a, -1},
  {"Set", 0, "merge", p_set_merge, d_set_merge, -1},
  {"Set", 0, "union", p_set_op, d_set_union, -1},
  {"Set", 0, "difference", p_set_op, d_set_difference, -1},
  {"Set", 0, "intersection", p_set_op, d_set_intersection, -1},
  {"Set", 0, "==", p_set_eq, d_set_eq, -1},
  {"Set", 0, "subset?", p_set_rel, d_set_subset, -1},
  {"Set", 0, "superset?", p_set_rel, d_set_superset, -1},
  {"Set", 0, "intersect?", p_set_rel, d_set_intersect, -1},
  {"Array", 0, "sort_by", p_e_blk, d_e_sort_by, -1},
  {"Hash", 0, "sort_by", p_e_blk, d_e_sort_by, -1, 1},
  {"Range", 0, "sort_by", p_e_blk, d_e_sort_by, -1},
  {"Array", 0, "rotate", p_ary_rotate, d_ary_rotate, -1},
  {"Array", 0, "transpose", p_ary_transpose, d_ary_transpose, -1},
  {"Range", 0, "===", p_range_cover, d_range_has, -1},
  {"Range", 0, "cover?", p_range_cover, d_range_has, -1},
  {"Range", 0, "include?", p_range_has, d_range_has, -1},
  /* Enumerator */
  {"Enumerator", 0, "to_a", p_enum_to_a, d_enum_to_a, -1},
  {"Enumerator", 0, "map", p_enum_map, d_enum_map, -1},
  {"Enumerator", 0, "with_index", p_enum_with_index, d_enum_with_index, -1},
  /* core_ext's own helpers */
  {"Kernel", 1, "__to_int", p_to_int, d_arg0, -1},
  {"Kernel", 1, "__implicit", p_implicit, d_arg0, -1},
};
#define FAST_N ((int)(sizeof(fast_defs) / sizeof(fast_defs[0])))

/* aliases of those, the same method again after the install (MRI's are) */
static const struct { const char *cls, *alias, *name; } fast_aliases[] = {
  {"Kernel", "format", "sprintf"},
  {"Array", "slice", "[]"},
  {"Array", "collect", "map"},
  {"Array", "collect_concat", "flat_map"},
  {"String", "dedup", "-@"},
  {"Array", "filter", "select"},
  {"Array", "detect", "find"},
  {"Array", "reduce", "inject"},
  {"Set", "member?", "include?"},
  {"Set", "===", "include?"},
  {"Set", "<<", "add"},
  {"Set", "length", "size"},
  {"Set", "|", "union"},
  {"Set", "+", "union"},
  {"Set", "&", "intersection"},
  {"Set", "-", "difference"},
  {"Set", "eql?", "=="},
  {"Set", "<=", "subset?"},
  {"Set", ">=", "superset?"},
  {"Range", "member?", "include?"},
  {"String", "slice", "[]"},
  {"Float", "modulo", "%"},
  {"String", "intern", "to_sym"},
  {"Hash", "update", "merge!"},
  {"Hash", "filter", "select"},
  {"Hash", "each_pair", "each"},
  {"Hash", "collect", "map"},
  {"Hash", "detect", "find"},
  {"Hash", "reduce", "inject"},
  {"Range", "collect", "map"},
  {"Range", "detect", "find"},
  {"Range", "reduce", "inject"},
  {"Range", "filter", "select"},
  {"Enumerator", "entries", "to_a"},
  {"Enumerator", "collect", "map"},
};

static mrb_func_t fast_builtin[FAST_N];

/* each state's __oruby_slow_<name> symbols (symbols are per state) */
#define FAST_STATES 16
static struct { mrb_state *mrb; mrb_sym slow[FAST_N]; } fast_states[FAST_STATES];

static mrb_sym slow_sym(mrb_state *mrb, int n) {
  int free_i = -1;
  for (int i = 0; i < FAST_STATES; i++) {
    if (fast_states[i].mrb == mrb) {
      if (!fast_states[i].slow[n]) goto intern;
      return fast_states[i].slow[n];
    }
    if (!fast_states[i].mrb && free_i < 0) free_i = i;
  }
  if (free_i >= 0) {
    memset(&fast_states[free_i], 0, sizeof(fast_states[free_i]));
    fast_states[free_i].mrb = mrb;
  }
intern:;
  char buf[96];
  snprintf(buf, sizeof(buf), "__oruby_slow_%s", fast_defs[n].name);
  mrb_sym sym = mrb_intern_cstr(mrb, buf);
  for (int i = 0; i < FAST_STATES; i++) {
    if (fast_states[i].mrb == mrb) fast_states[i].slow[n] = sym;
  }
  return sym;
}

/* the state is closed */
void _orb_fast_close(mrb_state *mrb) {
  for (int i = 0; i < FAST_STATES; i++) {
    if (fast_states[i].mrb == mrb) fast_states[i].mrb = NULL;
  }
  for (int i = 0; i < 8; i++) {
    if (hash_stacks[i].c && hash_stacks[i].depth == 0) hash_stacks[i].c = NULL;
  }
}

/* the Ruby definition, in the frame of the call */
static mrb_value fast_slow(mrb_state *mrb, mrb_value self, int n) {
  mrb_sym sym = slow_sym(mrb, n);
  struct RClass *c = mrb_class(mrb, self);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, sym);
  if (MRB_METHOD_UNDEF_P(m)) {
    mrb_raisef(mrb, E_NOTIMP_ERROR, "%s (%n on %C): no Ruby definition", fast_defs[n].name,
               mrb->c->ci->mid, mrb_class(mrb, self));
  }
  mrb->c->ci->u.target_class = c;
  if (MRB_METHOD_FUNC_P(m)) return MRB_METHOD_FUNC(m)(mrb, self);
  return mrb_exec_irep(mrb, self, MRB_METHOD_PROC(m));
}

static mrb_value fast_call(mrb_state *mrb, mrb_value self, int n) {
  const fast_def *d = &fast_defs[n];
  mrb_callinfo *ci = mrb->c->ci;
  if (!ci->kw) {
    mrb_int argc = mrb_get_argc(mrb);
    const mrb_value *argv = mrb_get_argv(mrb);
    mrb_value blk = ci->blk ? mrb_obj_value(ci->blk) : mrb_nil_value();
    if (d->pred(mrb, self, argc, argv, blk)) {
      if (d->direct) {
        mrb_value v = d->hiter ? hash_iter_call(mrb, self, d->direct) : d->direct(mrb, self);
        if (!mrb_undef_p(v)) return v; /* the builtin answers */
      }
      if (fast_builtin[n]) return fast_builtin[n](mrb, self);
    }
  }
  return fast_slow(mrb, self, n);
}

/* one C function per entry: fw_<b>_<k> is entry b*8+k */
#define FW(b, k) static mrb_value fw_##b##_##k(mrb_state *mrb, mrb_value self) { return fast_call(mrb, self, (b) * 8 + (k)); }
#define FW8(b) FW(b, 0) FW(b, 1) FW(b, 2) FW(b, 3) FW(b, 4) FW(b, 5) FW(b, 6) FW(b, 7)
FW8(0) FW8(1) FW8(2) FW8(3) FW8(4) FW8(5) FW8(6) FW8(7) FW8(8) FW8(9) FW8(10) FW8(11)
FW8(12) FW8(13) FW8(14) FW8(15) FW8(16) FW8(17) FW8(18) FW8(19) FW8(20) FW8(21) FW8(22) FW8(23)
#define FR(b, k) fw_##b##_##k
#define FR8(b) FR(b, 0), FR(b, 1), FR(b, 2), FR(b, 3), FR(b, 4), FR(b, 5), FR(b, 6), FR(b, 7)
static const mrb_func_t fast_fns[] = {FR8(0), FR8(1), FR8(2), FR8(3), FR8(4), FR8(5), FR8(6), FR8(7),
                                      FR8(8), FR8(9), FR8(10), FR8(11), FR8(12), FR8(13), FR8(14), FR8(15),
                                      FR8(16), FR8(17), FR8(18), FR8(19), FR8(20), FR8(21), FR8(22), FR8(23)};
_Static_assert(FAST_N <= (int)(sizeof(fast_fns) / sizeof(fast_fns[0])), "fast_defs has more entries than fast_fns: add FW8 blocks");

static struct RClass *fast_class(mrb_state *mrb, const fast_def *d) {
  mrb_sym sym = mrb_intern_cstr(mrb, d->cls);
  if (!mrb_const_defined(mrb, mrb_obj_value(mrb->object_class), sym)) return NULL;
  mrb_value v = mrb_const_get(mrb, mrb_obj_value(mrb->object_class), sym);
  if (!mrb_class_p(v) && !mrb_module_p(v)) return NULL;
  struct RClass *c = mrb_class_ptr(v);
  if (d->single) c = mrb_class_ptr(mrb_singleton_class(mrb, mrb_obj_value(c)));
  return c;
}

/* at startup, before core_ext: the builtins */
void _orb_fast_capture(mrb_state *mrb) {
  for (int n = 0; n < FAST_N && n < (int)(sizeof(fast_fns) / sizeof(fast_fns[0])); n++) {
    const fast_def *d = &fast_defs[n];
    struct RClass *c = fast_class(mrb, d);
    if (!c) continue;
    struct RClass *owner = c;
    mrb_method_t m = mrb_method_search_vm(mrb, &owner, mrb_intern_cstr(mrb, d->name));
    mrb_func_t f = NULL;
    if (!MRB_METHOD_UNDEF_P(m)) {
      const struct RProc *p = MRB_METHOD_FUNC_P(m) ? NULL : MRB_METHOD_PROC(m);
      if (MRB_METHOD_FUNC_P(m)) f = MRB_METHOD_FUNC(m);
      else if (p && MRB_PROC_CFUNC_P(p) && !MRB_PROC_ENV_P(p)) f = MRB_PROC_CFUNC(p);
    }
    if (f && f != fast_fns[n] && !fast_builtin[n]) fast_builtin[n] = f;
  }
  if (!flo_round_builtin) {
    struct RClass *fc = mrb->float_class;
    mrb_method_t m = mrb_method_search_vm(mrb, &fc, MRB_SYM(round));
    if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m)) flo_round_builtin = MRB_METHOD_FUNC(m);
  }
  if (!proc_arity_builtin) {
    struct RClass *pc = mrb->proc_class;
    mrb_method_t m = mrb_method_search_vm(mrb, &pc, MRB_SYM(arity));
    if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m)) proc_arity_builtin = MRB_METHOD_FUNC(m);
  }
  const struct { mrb_func_t *fn; struct RClass *c; } hashes[] = {
    {&obj_hash_builtin, mrb->kernel_module}, {&int_hash_builtin, mrb->integer_class},
    {&flo_hash_builtin, mrb->float_class}, {&str_hash_builtin, mrb->string_class}};
  for (int i = 0; i < 4; i++) {
    if (*hashes[i].fn) continue;
    struct RClass *hc = hashes[i].c;
    mrb_method_t m = mrb_method_search_vm(mrb, &hc, MRB_SYM(hash));
    if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m)) *hashes[i].fn = MRB_METHOD_FUNC(m);
  }
  if (!sprintf_builtin) {
    struct RClass *kc = mrb->kernel_module;
    mrb_method_t m = mrb_method_search_vm(mrb, &kc, MRB_SYM(sprintf));
    if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m)) sprintf_builtin = MRB_METHOD_FUNC(m);
  }
}

/* the argument spec of a method as it stands */
static mrb_aspec method_aspec(mrb_method_t m) {
  if (MRB_METHOD_FUNC_P(m)) return MRB_MT_ASPEC(m.flags);
  const struct RProc *p = MRB_METHOD_PROC(m);
  if (!p) return MRB_ARGS_ANY();
  if (MRB_PROC_ALIAS_P(p)) p = p->upper;
  if (!p || MRB_PROC_CFUNC_P(p)) return MRB_ARGS_ANY();
  const mrb_irep *irep = p->body.irep;
  if (irep && irep->ilen >= 4 && irep->iseq[0] == OP_ENTER) {
    return (mrb_aspec)PEEK_W(irep->iseq + 1);
  }
  return MRB_ARGS_NONE();
}

/* entry n: the C method in place of the Ruby one */
static void fast_install_one(mrb_state *mrb, int n) {
  const fast_def *d = &fast_defs[n];
  if (!d->direct && !fast_builtin[n]) return;
  struct RClass *c = fast_class(mrb, d);
  if (!c) return;
  mrb_sym mid = mrb_intern_cstr(mrb, d->name);
  struct RClass *owner = c;
  mrb_method_t cur = mrb_method_search_vm(mrb, &owner, mid);
  if (MRB_METHOD_UNDEF_P(cur)) return;
  if (MRB_METHOD_FUNC_P(cur) && MRB_METHOD_FUNC(cur) == fast_fns[n]) return;
  /* the builtin itself is still the method: nothing to speed up, unless
     there is a C version of ours */
  if (!d->direct && MRB_METHOD_FUNC_P(cur) && MRB_METHOD_FUNC(cur) == fast_builtin[n]) return;
  char buf[96];
  snprintf(buf, sizeof(buf), "__oruby_slow_%s", d->name);
  mrb_sym slow = mrb_intern_cstr(mrb, buf);
  /* kept where it is defined, so that super from it goes on from there */
  mrb_method_t slow_m = cur;
  MRB_METHOD_SET_VISIBILITY(slow_m, MRB_METHOD_PRIVATE_FL);
  mrb_define_method_raw(mrb, owner, slow, slow_m);
  mrb_method_t m;
  MRB_METHOD_FROM_FUNC(m, fast_fns[n]);
  m.flags |= method_aspec(cur);
  MRB_METHOD_SET_VISIBILITY(m, MRB_METHOD_VISIBILITY(cur));
  mrb_define_method_raw(mrb, c, mid, m);
  if (d->slot >= 0) mrb_idx_op_rearm(mrb, (enum mrb_idx_op_slot)d->slot);
  if (d->direct == d_ary_each) ary_each_fn = fast_fns[n];
  if (d->direct == d_hash_each) hash_each_fn = fast_fns[n];
  if (d->direct == d_range_each) range_each_fn = fast_fns[n];
  if (d->direct == d_set_add) set_add_fn = fast_fns[n];
  if (d->direct == d_int_times) int_times_fn = fast_fns[n];
  if (d->direct == d_ary_map) ary_map_fn = fast_fns[n];
  if (strcmp(d->cls, "Array") == 0) {
    if (strcmp(d->name, "each_slice") == 0) ary_each_slice_fn = fast_fns[n];
    else if (strcmp(d->name, "each_cons") == 0) ary_each_cons_fn = fast_fns[n];
    else if (strcmp(d->name, "first") == 0) { ary_first_fn = fast_fns[n]; ary_first_builtin = fast_builtin[n]; }
    else if (strcmp(d->name, "last") == 0) { ary_last_fn = fast_fns[n]; ary_last_builtin = fast_builtin[n]; }
  }
  else if (strcmp(d->cls, "Range") == 0) {
    if (strcmp(d->name, "map") == 0) range_map_fn = fast_fns[n];
    else if (strcmp(d->name, "each_slice") == 0) range_each_slice_fn = fast_fns[n];
    else if (strcmp(d->name, "each_cons") == 0) range_each_cons_fn = fast_fns[n];
  }
}

/* one method that a gem defined anew after core_ext */
void _orb_fast_install_method(mrb_state *mrb, const char *cls, const char *name) {
  for (int n = 0; n < FAST_N; n++) {
    if (!fast_defs[n].single && strcmp(fast_defs[n].cls, cls) == 0 && strcmp(fast_defs[n].name, name) == 0) fast_install_one(mrb, n);
  }
}

/* after core_ext: the C methods in place of the Ruby ones */
void _orb_fast_install(mrb_state *mrb) {
  for (int n = 0; n < FAST_N; n++) fast_install_one(mrb, n);
  if (mrb_class_defined(mrb, "Enumerator")) {
    struct RClass *c = mrb_class_get(mrb, "Enumerator"), *ec = c;
    mrb_method_t em = mrb_method_search_vm(mrb, &ec, MRB_SYM(each));
    if (!MRB_METHOD_UNDEF_P(em) && !MRB_METHOD_FUNC_P(em)) {
      mrb_obj_iv_set(mrb, (struct RObject*)c, MRB_SYM(__fast_each), mrb_obj_value((void*)MRB_METHOD_PROC(em)));
    }
  }
  for (size_t i = 0; i < sizeof(fast_aliases) / sizeof(fast_aliases[0]); i++) {
    fast_def a = {fast_aliases[i].cls, 0, NULL, NULL, NULL, -1};
    struct RClass *c = fast_class(mrb, &a);
    if (!c) continue;
    struct RClass *owner = c;
    mrb_method_t m = mrb_method_search_vm(mrb, &owner, mrb_intern_cstr(mrb, fast_aliases[i].name));
    if (MRB_METHOD_UNDEF_P(m) || !MRB_METHOD_FUNC_P(m)) continue;
    mrb_bool ours = FALSE;
    for (int n = 0; n < FAST_N; n++) if (MRB_METHOD_FUNC(m) == fast_fns[n]) ours = TRUE;
    if (ours) mrb_alias_method(mrb, c, mrb_intern_cstr(mrb, fast_aliases[i].alias), mrb_intern_cstr(mrb, fast_aliases[i].name));
  }
  /* String#%'s C path: mruby-sprintf's C as Kernel.__oruby_csprintf(fmt, *args) */
  if (sprintf_builtin) {
    mrb_define_class_method_id(mrb, mrb->kernel_module, MRB_SYM(__oruby_csprintf), sprintf_builtin, MRB_ARGS_ANY());
  }
  struct RClass *sorted[4] = {NULL, mrb->integer_class, mrb->float_class, mrb->string_class};
  for (int i = SORT_INT; i <= SORT_STR; i++) {
    mrb_method_t m = mrb_method_search_vm(mrb, &sorted[i], MRB_OPSYM(cmp));
    if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_FUNC_P(m)) sort_cmp_fn[i] = MRB_METHOD_FUNC(m);
  }
  mrb_define_method_id(mrb, mrb->array_class, MRB_SYM(__oruby_sort_by_keys), ary_sort_by_keys_m, MRB_ARGS_REQ(1));
  _orb_string_install(mrb);
}

/* ---- implicit argument conversion (00_convert.rb's __implicit_args) ----
   A C function wrapped for to_int/to_str conversion of its arguments: those
   already Integers or Strings (or nil) go to it as they are; another is
   converted in place (Kernel.__check_implicit) when it has the conversion
   method. No Ruby frame, no bind_call. */

enum { IMP_NONE, IMP_INT, IMP_STR };
#define IMP_TYPES 4
typedef struct {
  mrb_func_t orig;   /* a plain C function; NULL: a C proc (a Go method), kept as __oruby_imp_<slot> */
  char key[64];      /* Class#name: a proc's slot is its own */
  int n;
  uint8_t t[IMP_TYPES];
} imp_def;
#define IMP_MAX 96
static imp_def imps[IMP_MAX];
static int imp_count;

/* the same method found from c as from Object */
static mrb_bool same_as_object(mrb_state *mrb, struct RClass *c, mrb_sym mid) {
  struct RClass *o = mrb->object_class;
  mrb_method_t a = mrb_method_search_vm(mrb, &c, mid);
  mrb_method_t b = mrb_method_search_vm(mrb, &o, mid);
  if (MRB_METHOD_UNDEF_P(a) || MRB_METHOD_UNDEF_P(b)) return MRB_METHOD_UNDEF_P(a) && MRB_METHOD_UNDEF_P(b);
  if (MRB_METHOD_FUNC_P(a) != MRB_METHOD_FUNC_P(b)) return FALSE;
  return MRB_METHOD_FUNC_P(a) ? MRB_METHOD_FUNC(a) == MRB_METHOD_FUNC(b) : MRB_METHOD_PROC(a) == MRB_METHOD_PROC(b);
}

/* Kernel.__check_implicit(a, ...) answers nil without calling anything: a
   has no conversion method conv, and asks respond_to? as any Object does (a
   Regexp given to String#match?, #scan, #index: the common case) */
static mrb_bool imp_unconvertible(mrb_state *mrb, mrb_value a, mrb_sym conv) {
  if (mrb_immediate_p(a) && !mrb_symbol_p(a)) return FALSE;
  if (mrb_respond_to(mrb, a, conv)) return FALSE;
  struct RClass *c = mrb_class(mrb, a);
  if (!same_as_object(mrb, c, MRB_SYM(method_missing))) return FALSE;
  /* (a BasicObject finds no respond_to?, or its own: Ruby's rules then) */
  return same_as_object(mrb, c, MRB_SYM_Q(respond_to)) && same_as_object(mrb, c, MRB_SYM_Q(respond_to_missing));
}

static mrb_value imp_call(mrb_state *mrb, mrb_value self, int slot) {
  const imp_def *d = &imps[slot];
  mrb_int argc = mrb_get_argc(mrb);
  for (int i = 0; i < d->n && i < argc; i++) {
    mrb_value a = mrb_get_argv(mrb)[i];
    if (d->t[i] == IMP_NONE || mrb_nil_p(a)) continue;
    if (d->t[i] == IMP_INT ? int_p(a) : mrb_string_p(a)) continue;
    if (d->t[i] == IMP_INT && mrb_range_p(a)) {
      /* a Range of other bounds: each by #to_int (rb_range_beg_len) */
      struct RRange *r = mrb_range_raw_ptr(a);
      if (!RANGE_INITIALIZED_P(r)) continue;
      mrb_value b = RANGE_BEG(r), e = RANGE_END(r);
      if ((mrb_nil_p(b) || int_p(b)) && (mrb_nil_p(e) || int_p(e))) continue;
      mrb_value k = mrb_obj_value(mrb->kernel_module);
      if (!mrb_nil_p(b)) b = mrb_funcall_argv(mrb, k, MRB_SYM(__to_int), 1, &b);
      if (!mrb_nil_p(e)) e = mrb_funcall_argv(mrb, k, MRB_SYM(__to_int), 1, &e);
      mrb_value nr = mrb_range_new(mrb, b, e, RANGE_EXCL(r));
      ((mrb_value *)mrb_get_argv(mrb))[i] = nr;
      continue;
    }
    if (imp_unconvertible(mrb, a, d->t[i] == IMP_INT ? MRB_SYM(to_int) : MRB_SYM(to_str))) continue;
    struct RClass *k = d->t[i] == IMP_INT ? mrb->integer_class : mrb->string_class;
    mrb_value cv[2] = {a, mrb_obj_value(k)};
    mrb_value c = mrb_funcall_argv(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__check_implicit), 2, cv);
    /* the stack may have moved */
    if (!mrb_nil_p(c)) ((mrb_value *)mrb_get_argv(mrb))[i] = c;
  }
  if (d->orig) return d->orig(mrb, self);
  /* a C proc: called as itself, in this frame (its env names the Go method) */
  char buf[32];
  snprintf(buf, sizeof(buf), "__oruby_imp_%d", slot);
  struct RClass *c = mrb_class(mrb, self);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, mrb_intern_cstr(mrb, buf));
  if (MRB_METHOD_UNDEF_P(m) || MRB_METHOD_FUNC_P(m)) mrb_raise(mrb, E_NOTIMP_ERROR, "implicit wrapper lost its method");
  const struct RProc *p = MRB_METHOD_PROC(m);
  mrb_callinfo *ci = mrb->c->ci;
  const struct RProc *mine = ci->proc;
  ci->proc = p; /* a C proc: no pc to set */
  mrb_value r = MRB_PROC_CFUNC(p)(mrb, self);
  mrb->c->ci->proc = mine;
  return r;
}

#define IW(b, k) static mrb_value iw_##b##_##k(mrb_state *mrb, mrb_value self) { return imp_call(mrb, self, (b) * 8 + (k)); }
#define IW8(b) IW(b, 0) IW(b, 1) IW(b, 2) IW(b, 3) IW(b, 4) IW(b, 5) IW(b, 6) IW(b, 7)
IW8(0) IW8(1) IW8(2) IW8(3) IW8(4) IW8(5) IW8(6) IW8(7) IW8(8) IW8(9) IW8(10) IW8(11)
#define IR(b, k) iw_##b##_##k
#define IR8(b) IR(b, 0), IR(b, 1), IR(b, 2), IR(b, 3), IR(b, 4), IR(b, 5), IR(b, 6), IR(b, 7)
static const mrb_func_t imp_fns[IMP_MAX] = {IR8(0), IR8(1), IR8(2), IR8(3), IR8(4), IR8(5), IR8(6), IR8(7),
                                            IR8(8), IR8(9), IR8(10), IR8(11)};

/* String#__oruby_fold: the full case folding (downcase(:fold)) of a UTF-8 String */
static mrb_value str_fold_m(mrb_state *mrb, mrb_value self) {
  mrb_value res = mrb_str_new_capa(mrb, RSTRING_LEN(self));
  const char *p = RSTRING_PTR(self), *e = RSTRING_END(self);
  while (p < e) {
    char buf[MRB_UNI_CASE_MAX_BYTES];
    mrb_int len = mrb_utf8len(p, e), n = 0;
    if (len > 1) n = mrb_uni_case_map(MRB_CASE_KIND_FOLD, mrb_utf8_decode(p, e, &len), buf);
    else if (*p >= 'A' && *p <= 'Z') { buf[0] = *p + 32; n = 1; }
    if (n > 0) mrb_str_cat(mrb, res, buf, n);
    else mrb_str_cat(mrb, res, p, len);
    p += len;
  }
  return res;
}

/* Proc#__oruby_symproc_sym: the Symbol of a Symbol#to_proc lambda, or nil */
static mrb_value proc_symproc_sym_m(mrb_state *mrb, mrb_value self) {
  mrb_sym sym = blk_sym(self);
  if (sym) return mrb_symbol_value(sym);
  if (mrb->refscopes_len) return mrb_iv_get(mrb, self, MRB_IVSYM(__oruby_symproc));
  return mrb_nil_value();
}

/* Module#__oruby_implicit_c(name, types): true when name is a C method now
   wrapped in C; false leaves it to the Ruby wrapper */
static mrb_value mod_implicit_c(mrb_state *mrb, mrb_value self) {
  mrb_sym name;
  mrb_value types;
  mrb_get_args(mrb, "nA", &name, &types);
  struct RClass *c = mrb_class_ptr(self), *owner = c;
  mrb_method_t m = mrb_method_search_vm(mrb, &owner, name);
  if (MRB_METHOD_UNDEF_P(m)) return mrb_false_value();
  mrb_func_t f = NULL;
  mrb_bool proc = FALSE;
  mrb_aspec aspec = MRB_ARGS_ANY();
  if (MRB_METHOD_FUNC_P(m)) {
    f = MRB_METHOD_FUNC(m);
    aspec = MRB_MT_ASPEC(m.flags);
  }
  else if (MRB_METHOD_PROC(m) && MRB_PROC_CFUNC_P(MRB_METHOD_PROC(m))) {
    f = MRB_PROC_CFUNC(MRB_METHOD_PROC(m));
    if (MRB_PROC_ENV_P(MRB_METHOD_PROC(m))) proc = TRUE;
  }
  if (!f) return mrb_false_value();
  for (int i = 0; i < IMP_MAX; i++) if (imp_fns[i] == f) return mrb_true_value(); /* wrapped already */
  imp_def d = {proc ? NULL : f, {0}, (int)RARRAY_LEN(types), {0}};
  if (proc) {
    const char *cn = mrb_class_name(mrb, c);
    snprintf(d.key, sizeof(d.key), "%s#%s", cn ? cn : "?", mrb_sym_name(mrb, name));
  }
  if (d.n > IMP_TYPES) return mrb_false_value();
  for (int i = 0; i < d.n; i++) {
    mrb_value t = RARRAY_PTR(types)[i];
    if (mrb_nil_p(t)) d.t[i] = IMP_NONE;
    else if (mrb_class_p(t) && mrb_class_ptr(t) == mrb->integer_class) d.t[i] = IMP_INT;
    else if (mrb_class_p(t) && mrb_class_ptr(t) == mrb->string_class) d.t[i] = IMP_STR;
    else return mrb_false_value();
  }
  /* the same function and types in every state: one slot */
  int slot = -1;
  for (int i = 0; i < imp_count; i++) {
    if (imps[i].orig == d.orig && imps[i].n == d.n && memcmp(imps[i].t, d.t, IMP_TYPES) == 0 &&
        strcmp(imps[i].key, d.key) == 0) { slot = i; break; }
  }
  if (slot < 0) {
    if (imp_count >= IMP_MAX) return mrb_false_value();
    slot = imp_count;
    imps[imp_count++] = d;
  }
  if (proc) {
    char buf[32];
    snprintf(buf, sizeof(buf), "__oruby_imp_%d", slot);
    mrb_method_t imp_m = m;
    MRB_METHOD_SET_VISIBILITY(imp_m, MRB_METHOD_PRIVATE_FL);
    mrb_define_method_raw(mrb, c, mrb_intern_cstr(mrb, buf), imp_m);
  }
  if (getenv("ORUBY_FAST_DEBUG")) fprintf(stderr, "implicit %s#%s slot %d proc %d\n", mrb_class_name(mrb, c), mrb_sym_name(mrb, name), slot, proc);
  mrb_method_t w;
  MRB_METHOD_FROM_FUNC(w, imp_fns[slot]);
  w.flags |= aspec;
  MRB_METHOD_SET_VISIBILITY(w, MRB_METHOD_VISIBILITY(m));
  mrb_define_method_raw(mrb, c, name, w);
  return mrb_true_value();
}

/* Kernel.__oruby_relit(id) / __oruby_relit_set(id, re): the Regexp of a
   literal site (prism.go's ORB_REGEXP_LITERAL), made once */
static mrb_value relit_table(mrb_state *mrb) {
  mrb_value k = mrb_obj_value(mrb->kernel_module);
  mrb_sym iv = MRB_SYM(__oruby_relits);
  mrb_value t = mrb_iv_get(mrb, k, iv);
  if (!mrb_hash_p(t)) {
    t = mrb_hash_new(mrb);
    mrb_iv_set(mrb, k, iv, t);
  }
  return t;
}
static mrb_value relit_m(mrb_state *mrb, mrb_value self) {
  mrb_int id;
  mrb_get_args(mrb, "i", &id);
  return mrb_hash_get(mrb, relit_table(mrb), mrb_fixnum_value(id));
}
static mrb_value relit_set_m(mrb_state *mrb, mrb_value self) {
  mrb_int id;
  mrb_value re;
  mrb_get_args(mrb, "io", &id, &re);
  mrb_hash_set(mrb, relit_table(mrb), mrb_fixnum_value(id), re);
  return re;
}

void _orb_fast_init(mrb_state *mrb) {
  mrb_define_module_function(mrb, mrb->kernel_module, "__oruby_relit", relit_m, MRB_ARGS_REQ(1));
  mrb_define_module_function(mrb, mrb->kernel_module, "__oruby_relit_set", relit_set_m, MRB_ARGS_REQ(2));
  if (mrb_class_defined(mrb, "Struct")) {
    mrb_define_class_method(mrb, mrb_class_get(mrb, "Struct"), "__oruby_fast_new", struct_fast_new_m, MRB_ARGS_REQ(2));
  }
  if (mrb_class_defined(mrb, "Data")) {
    mrb_define_class_method(mrb, mrb_class_get(mrb, "Data"), "__oruby_fast_new", data_fast_new_m, MRB_ARGS_REQ(1));
  }
  mrb_define_private_method(mrb, mrb->module_class, "__oruby_implicit_c", mod_implicit_c, MRB_ARGS_REQ(2));
  mrb_define_private_method(mrb, mrb->string_class, "__oruby_fold", str_fold_m, MRB_ARGS_NONE());
  mrb_define_private_method(mrb, mrb->proc_class, "__oruby_symproc_sym", proc_symproc_sym_m, MRB_ARGS_NONE());
  mrb_define_private_method(mrb, mrb->hash_class, "__oruby_iter_lock", hash_iter_lock_m, MRB_ARGS_NONE());
  mrb_define_private_method(mrb, mrb->hash_class, "__oruby_iter_unlock", hash_iter_unlock_m, MRB_ARGS_NONE());
  mrb_define_private_method(mrb, mrb->hash_class, "__oruby_iter_value", hash_iter_value_m, MRB_ARGS_REQ(3));
}
