// C front ends of Thread::Mutex (gem/thread) and Thread.current.
//
// The Go methods of gem/thread cost about 0.8us a Mutex#synchronize, where
// MRI takes 0.05us: a crossing into Go and back, Fiber.current asked
// through a funcall, names interned at each call, a protected yield. Rails
// locks and unlocks Mutexes (and Monitors, which ask Thread.current too)
// many times a request, almost always one nobody else holds. Such a lock is
// taken and given back here; a held one, one with waiters, a Fiber
// scheduler's block, sleep and the errors go on to the Go method (kept as
// __oruby_mx_slow_<name>), which waits without the GVL as before.
//
// No GVL safepoint comes inside a C function, so what is tested and set
// here is not interleaved with another Ruby thread. The state of a Mutex is
// in hidden instance variables both sides read:
//
//   __oruby_mx_owner  the Fiber holding it, nil while it is free
//   __oruby_mx_thr    the holding thread (its token: its root context)
//   __oruby_mx_wait   how many wait for it on the Go side (Integer or nil)
//
// and the Mutexes held anywhere are in an Array, the hidden instance
// variable __oruby_mx_held of Mutex, so the Go side releases what a thread
// that ends holds.
#include "go-mrb.h"
#include "go-thread.h"
#include <mruby/array.h>
#include <mruby/class.h>
#include <mruby/variable.h>
#include <mruby/presym.h>

static mrb_value
mx_cur_fiber(mrb_state *mrb)
{
  if (mrb->c->fib) return mrb_obj_value(mrb->c->fib);
  /* mruby-fiber's Fiber.current makes the context's Fiber */
  return mrb_funcall_id(mrb, mrb_obj_value(mrb_class_get_id(mrb, MRB_SYM(Fiber))), MRB_SYM(current), 0);
}

// a thread's token: its root context (go-thread.c swaps mrb->root_c)
mrb_int
_orb_thread_token(mrb_state *mrb)
{
  return (mrb_int)(intptr_t)mrb->root_c;
}

static mrb_value
mx_held(mrb_state *mrb)
{
  mrb_value mc = mrb_obj_value(mrb_class_get_id(mrb, MRB_SYM(Mutex)));
  mrb_value h = mrb_iv_get(mrb, mc, MRB_SYM(__oruby_mx_held));
  if (!mrb_array_p(h)) {
    h = mrb_ary_new(mrb);
    mrb_iv_set(mrb, mc, MRB_SYM(__oruby_mx_held), h);
  }
  return h;
}

// the Mutexes held anywhere (the Go side's releaseHeld)
mrb_value
_orb_mutex_held(mrb_state *mrb)
{
  return mx_held(mrb);
}

// fiber takes self, which is free
void
_orb_mutex_take(mrb_state *mrb, mrb_value self, mrb_value fiber)
{
  mrb_iv_set(mrb, self, MRB_SYM(__oruby_mx_owner), fiber);
  mrb_iv_set(mrb, self, MRB_SYM(__oruby_mx_thr), mrb_int_value(mrb, _orb_thread_token(mrb)));
  mrb_ary_push(mrb, mx_held(mrb), self);
}

// self is free again (waking its waiters is the Go side's)
void
_orb_mutex_release(mrb_state *mrb, mrb_value self)
{
  mrb_iv_set(mrb, self, MRB_SYM(__oruby_mx_owner), mrb_nil_value());
  mrb_iv_set(mrb, self, MRB_SYM(__oruby_mx_thr), mrb_nil_value());
  mrb_value h = mx_held(mrb);
  mrb_int n = RARRAY_LEN(h);
  /* usually the last one taken */
  for (mrb_int i = n - 1; i >= 0; i--) {
    if (mrb_obj_eq(mrb, RARRAY_PTR(h)[i], self)) {
      mrb_value *p = RARRAY_PTR(h);
      for (mrb_int j = i; j < n - 1; j++) p[j] = p[j + 1];
      mrb_ary_resize(mrb, h, n - 1);
      break;
    }
  }
}

static mrb_bool
mx_waited(mrb_state *mrb, mrb_value self)
{
  mrb_value w = mrb_iv_get(mrb, self, MRB_SYM(__oruby_mx_wait));
  return mrb_integer_p(w) && mrb_integer(w) > 0;
}

// free, and nobody waits: a waiter left from a Fiber scheduler's earlier
// try is the Go side's to drop
static mrb_bool
mx_free(mrb_state *mrb, mrb_value self)
{
  return mrb_nil_p(mrb_iv_get(mrb, self, MRB_SYM(__oruby_mx_owner))) && !mx_waited(mrb, self);
}

static mrb_value
mx_slow(mrb_state *mrb, mrb_value self, mrb_sym slow, mrb_value blk)
{
  return mrb_funcall_with_block(mrb, self, slow, 0, NULL, blk);
}

// the thread that runs a trap handler (Signal.trap), 0 when none: only the
// main thread of the state that catches signals does
static mrb_int trap_thread;

mrb_bool
_orb_trap_context(mrb_state *mrb, mrb_bool on)
{
  mrb_int t = _orb_thread_token(mrb);
  mrb_bool was = trap_thread == t;
  if (on) trap_thread = t;
  else if (was) trap_thread = 0;
  return was;
}

// a handler that waits for a lock the code it interrupted holds would never
// end: MRI refuses, held or not
static void
mx_check_trap(mrb_state *mrb)
{
  if (trap_thread && trap_thread == _orb_thread_token(mrb)) {
    mrb_raise(mrb, mrb_class_get_id(mrb, MRB_SYM(ThreadError)), "can't be called from trap context");
  }
}

static mrb_value
mx_lock(mrb_state *mrb, mrb_value self)
{
  mx_check_trap(mrb);
  if (mx_free(mrb, self)) {
    _orb_mutex_take(mrb, self, mx_cur_fiber(mrb));
    return self;
  }
  return mx_slow(mrb, self, MRB_SYM(__oruby_mx_slow_lock), mrb_nil_value());
}

static mrb_value
mx_try_lock(mrb_state *mrb, mrb_value self)
{
  if (mx_free(mrb, self)) {
    _orb_mutex_take(mrb, self, mx_cur_fiber(mrb));
    return mrb_true_value();
  }
  return mx_slow(mrb, self, MRB_SYM(__oruby_mx_slow_try_lock), mrb_nil_value());
}

static mrb_value
mx_unlock(mrb_state *mrb, mrb_value self)
{
  mrb_value owner = mrb_iv_get(mrb, self, MRB_SYM(__oruby_mx_owner));
  if (!mrb_nil_p(owner) && mrb_obj_eq(mrb, owner, mx_cur_fiber(mrb)) && !mx_waited(mrb, self)) {
    _orb_mutex_release(mrb, self);
    return self;
  }
  return mx_slow(mrb, self, MRB_SYM(__oruby_mx_slow_unlock), mrb_nil_value());
}

static mrb_value
mx_locked_p(mrb_state *mrb, mrb_value self)
{
  return mrb_bool_value(!mrb_nil_p(mrb_iv_get(mrb, self, MRB_SYM(__oruby_mx_owner))));
}

static mrb_value
mx_owned_p(mrb_state *mrb, mrb_value self)
{
  mrb_value owner = mrb_iv_get(mrb, self, MRB_SYM(__oruby_mx_owner));
  return mrb_bool_value(!mrb_nil_p(owner) && mrb_obj_eq(mrb, owner, mx_cur_fiber(mrb)));
}

// Mutex#synchronize: the lock is given back however the block ends; one the
// block gave away itself is MRI's ThreadError, unless the block raised
static mrb_value
mx_synchronize(mrb_state *mrb, mrb_value self)
{
  mrb_value blk;
  mrb_get_args(mrb, "&", &blk);
  mx_check_trap(mrb);
  if (mrb_nil_p(blk) || !mx_free(mrb, self)) {
    return mx_slow(mrb, self, MRB_SYM(__oruby_mx_slow_synchronize), blk);
  }
  mrb_value fiber = mx_cur_fiber(mrb);
  _orb_mutex_take(mrb, self, fiber);
  mrb_value result;
  int st = _mrb_yield_argv(mrb, blk, 0, NULL, &result);
  mrb_value owner = mrb_iv_get(mrb, self, MRB_SYM(__oruby_mx_owner));
  if (!mrb_nil_p(owner) && mrb_obj_eq(mrb, owner, fiber)) {
    if (mx_waited(mrb, self)) {
      /* the Go side wakes the first waiter */
      mx_slow(mrb, self, MRB_SYM(__oruby_mx_slow_unlock), mrb_nil_value());
    }
    else {
      _orb_mutex_release(mrb, self);
    }
  }
  else if (st == GO_MRB_OUTCOME_SUCCESS) {
    struct RClass *te = mrb_class_get_id(mrb, MRB_SYM(ThreadError));
    if (mrb_nil_p(owner)) mrb_raise(mrb, te, "Attempt to unlock a mutex which is not locked");
    mrb_raise(mrb, te, "Attempt to unlock a mutex which is locked by another thread/fiber");
  }
  if (st != GO_MRB_OUTCOME_SUCCESS) mrb_exc_raise(mrb, result);
  return result;
}

// Thread.current: the running thread's object, which the scheduler keeps in
// Thread's hidden __oruby_tcur (thread.go); before that, the Go method
static mrb_value
th_current(mrb_state *mrb, mrb_value self)
{
  mrb_value t = mrb_iv_get(mrb, self, MRB_SYM(__oruby_tcur));
  if (!mrb_nil_p(t)) return t;
  return mrb_funcall_id(mrb, self, MRB_SYM(__oruby_slow_current), 0);
}

// the running thread's object, for th_current (nil: ask the Go method)
void
_orb_thread_set_current(mrb_state *mrb, mrb_value obj)
{
  struct RClass *tc = mrb_class_get_id(mrb, MRB_SYM(Thread));
  mrb_iv_set(mrb, mrb_obj_value(tc), MRB_SYM(__oruby_tcur), obj);
}

// gem/thread has defined Mutex's Go methods as __oruby_mx_slow_<name> and
// Thread.current as __oruby_slow_current
void
_orb_mutex_install(mrb_state *mrb, struct RClass *mutex, struct RClass *thread)
{
  mrb_define_method_id(mrb, mutex, MRB_SYM(lock), mx_lock, MRB_ARGS_NONE());
  mrb_define_method_id(mrb, mutex, MRB_SYM(try_lock), mx_try_lock, MRB_ARGS_NONE());
  mrb_define_method_id(mrb, mutex, MRB_SYM(unlock), mx_unlock, MRB_ARGS_NONE());
  mrb_define_method_id(mrb, mutex, MRB_SYM_Q(locked), mx_locked_p, MRB_ARGS_NONE());
  mrb_define_method_id(mrb, mutex, MRB_SYM_Q(owned), mx_owned_p, MRB_ARGS_NONE());
  mrb_define_method_id(mrb, mutex, MRB_SYM(synchronize), mx_synchronize, MRB_ARGS_NONE() | MRB_ARGS_BLOCK());
  mrb_define_class_method_id(mrb, thread, MRB_SYM(current), th_current, MRB_ARGS_NONE());
}
