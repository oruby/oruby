// MRI-style backtraces: labels such as 'Foo#bar', 'block in Foo.baz',
// '<class:Foo>', '<main>' and '<top (required)>'.
//
// mruby's packed backtrace keeps only the irep, pc and method name of a
// frame, so the labels are read here from the call frames while they are
// still on the stack: their procs give the block nesting and the scope a
// block is in, the frame's class the method's owner.
//
// The stack is captured for an exception as it is raised: mruby reads `$!`
// (for the implicit cause) while raising, after its own backtrace is kept,
// and `$!` is a virtual global whose getter takes the capture. caller and
// caller_locations capture when called.
//
// Frames of mruby's and core_ext's Ruby-defined core methods (files
// mrblib/, mrbgems/, <internal:...>) are shown as MRI 4.x shows its core
// methods: named, at the location of the code that called them, and
// without the blocks inside them.
#include <string.h>
#include <stdio.h>
#include <limits.h>
#include <stdlib.h>
#ifdef _WIN32
#include <windows.h>
#endif
#include "go-mrb.h"
#include "oruby-vm-compat.h"

enum { BT_NONE, BT_METHOD, BT_CLASS, BT_TOP };

typedef struct {
  const mrb_irep *irep;  /* where the frame is, decoded when shown; NULL: unknown */
  uint32_t idx;
  mrb_sym mid;
  struct RClass *owner;  /* the method's owner, or the class of a class body */
  uint32_t depth;        /* block levels */
  uint8_t kind;
  uint8_t main;          /* BT_TOP: <main>, not <top (required)> */
  uint8_t eval;          /* code run by eval: no absolute path */
  uint8_t internal;      /* a core method: no absolute path */
  const char *aot_file;  /* AOT shadow frame file, if any */
  int32_t aot_line;      /* AOT shadow frame line, if any */
} bt_frame;

typedef struct {
  mrb_int len;
  bt_frame frames[];
} bt_data;

static void bt_free(mrb_state *mrb, void *ptr) {
  bt_data *bt = (bt_data*)ptr;
  if (!bt) return;
  for (mrb_int i = 0; i < bt->len; i++) {
    if (bt->frames[i].irep) mrb_irep_decref(mrb, (mrb_irep*)bt->frames[i].irep);
  }
  mrb_free(mrb, bt);
}

static const struct mrb_data_type bt_type = {"oruby_backtrace", bt_free};

static mrb_bool bt_internal_file(const char *f) {
  return f && (strncmp(f, "mrblib/", 7) == 0 || strncmp(f, "mrbgems/", 8) == 0 ||
               strncmp(f, "<internal:", 10) == 0);
}

/* A frame running Ruby code that pack_backtrace() (backtrace.c) counts:
   with an irep, debug info and a pc. The line is decoded only when shown,
   as mruby does: its line table is read from the start each time. */
typedef struct {
  const mrb_irep *irep;
  uint32_t idx;
  uint8_t valid, internal;
} bt_pos;

static void ci_position(mrb_state *mrb, const mrb_callinfo *ci, bt_pos *pos) {
  const struct RProc *p = ci->proc;
  pos->valid = 0;
  pos->internal = 0;
  pos->irep = NULL;
  pos->idx = 0;
  if (!p || MRB_PROC_CFUNC_P(p)) return;
  const mrb_irep *irep = p->body.irep;
  if (!irep || !irep->debug_info || !ci->pc) return;
  pos->valid = 1;
  pos->irep = irep;
  pos->idx = (uint32_t)(&ci->pc[-1] - irep->iseq);
  pos->internal = bt_internal_file(mrb_debug_get_filename(mrb, irep, pos->idx));
}

/* Whether p is a block written in up's code (not code eval runs there) */
static mrb_bool proc_block_of(const struct RProc *p, const struct RProc *up) {
  const mrb_irep *ui = up->body.irep, *pi = p->body.irep;
  if (!ui || !pi) return TRUE;
  for (int i = 0; i < ui->rlen; i++) {
    if (ui->reps[i] == pi) return TRUE;
  }
  return FALSE;
}

static struct RClass *bt_owner(struct RClass *c) {
  if (c && c->tt == MRB_TT_ICLASS) c = c->c;
  return c;
}

/* The frame below i that runs proc p (the method a block is in) */
static mrb_callinfo *bt_frame_of(mrb_callinfo *cibase, ptrdiff_t i, const struct RProc *p) {
  for (ptrdiff_t j = i, n = 0; j >= 0 && n < 256; j--, n++) {
    if (cibase[j].proc == p) return &cibase[j];
  }
  return NULL;
}

struct bt_mt_find { const mrb_irep *irep; mrb_sym found; };

static int bt_mt_find_i(mrb_state *mrb, mrb_sym mid, mrb_method_t m, void *data) {
  struct bt_mt_find *d = (struct bt_mt_find*)data;
  if (MRB_METHOD_UNDEF_P(m) || MRB_METHOD_CFUNC_P(m)) return 0;
  const struct RProc *p = MRB_METHOD_PROC(m);
  if (p && !MRB_PROC_CFUNC_P(p) && p->body.irep == d->irep) {
    d->found = mid;
    return 1;
  }
  return 0;
}

/* The module a method body was written in, when it is installed elsewhere
   (define_method with an UnboundMethod): MRI names the method after the
   module and its name there */
static struct RClass *bt_def_owner(mrb_state *mrb, struct RClass *found, const struct RProc *p, mrb_sym *mid) {
  struct RClass *def = bt_owner(MRB_PROC_TARGET_CLASS(p));
  if (!def || def == found || def->tt != MRB_TT_MODULE || !found) return found;
  if (found->tt == MRB_TT_SCLASS) {
    /* def self.x, module_function */
    mrb_value att = mrb_iv_get(mrb, mrb_obj_value(found), MRB_SYM(__attached__));
    if (mrb_obj_ptr(att) == (struct RObject*)def) return found;
  }
  struct bt_mt_find d = { p->body.irep, 0 };
  mrb_mt_foreach(mrb, def, bt_mt_find_i, &d);
  if (!d.found) return found;
  *mid = d.found;
  return def;
}

static mrb_bool bt_top_main(mrb_state *mrb, const struct RProc *p, mrb_callinfo *cibase, ptrdiff_t i) {
  mrb_value main = mrb_iv_get(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_main__));
  if (mrb_string_p(main)) {
    const char *f = p->body.irep ? mrb_debug_get_filename(mrb, p->body.irep, 0) : NULL;
    return f && strlen(f) == (size_t)RSTRING_LEN(main) && memcmp(f, RSTRING_PTR(main), RSTRING_LEN(main)) == 0;
  }
  /* without a main script: the outermost top level */
  for (ptrdiff_t j = i; j >= 0; j--) {
    if (cibase[j].proc != p) continue;
    for (ptrdiff_t k = j - 1; k >= 0; k--) {
      if (cibase[k].proc) return FALSE;
    }
    return TRUE;
  }
  return TRUE;
}

/* The label of the Ruby frame cibase[i] */
static void bt_label(mrb_state *mrb, mrb_callinfo *cibase, ptrdiff_t i, bt_frame *f) {
  mrb_callinfo *ci = &cibase[i];
  const struct RProc *p = ci->proc, *blk = NULL;
  uint32_t depth = 0;

  while (!MRB_PROC_SCOPE_P(p) && p->upper && !MRB_PROC_CFUNC_P(p->upper)) {
    const struct RProc *up = p->upper;
    if (proc_block_of(p, up)) {
      depth++;
      blk = p;
    }
    else {
      f->eval = 1;   /* code eval runs, as transparent as eval is in MRI */
    }
    p = up;
  }
  f->depth = depth;
  if (MRB_PROC_SCOPE_P(p) && p->upper && !MRB_PROC_STRICT_P(p)) {
    /* a class body (OP_EXEC); a method body (OP_METHOD) is strict */
    f->kind = BT_CLASS;
    f->owner = MRB_PROC_TARGET_CLASS(p);
  }
  else if (!p->upper) {
    f->kind = BT_TOP;
    f->main = bt_top_main(mrb, p, cibase, i);
  }
  else if (MRB_PROC_SCOPE_P(p)) {
    mrb_callinfo *m = bt_frame_of(cibase, i, p);
    struct REnv *e = blk ? MRB_PROC_ENV(blk) : NULL;
    f->kind = BT_METHOD;
    if (m) {
      f->mid = m->mid;
      f->owner = bt_def_owner(mrb, bt_owner(mrb_vm_ci_target_class(m)), p, &f->mid);
    }
    else if (e) {
      f->owner = e->c;
      f->mid = e->mid;
    }
    else {
      f->owner = MRB_PROC_TARGET_CLASS(p);
      f->mid = ci->mid;
    }
    if (!f->mid) f->kind = BT_NONE;
  }
  else {
    /* a proc made in a C function */
    f->mid = ci->mid;
    f->owner = mrb_vm_ci_target_class(ci);
    f->kind = f->mid ? BT_METHOD : BT_NONE;
  }
  f->owner = bt_owner(f->owner);
}

void _orb_aot_frame_state_bind(mrb_state *mrb, orb_aot_frame_state *st) {
  ((struct oruby_mrb_state *)mrb)->aot_frames = st;
}

static orb_aot_frame_state *aot_fs_get(mrb_state *mrb) {
  return ((struct oruby_mrb_state *)mrb)->aot_frames;
}

const orb_aot_frame *_orb_aot_top_frame(mrb_state *mrb) {
  orb_aot_frame_state *fs = aot_fs_get(mrb);
  if (!fs || !fs->frames || fs->len <= 0) return NULL;
  return &fs->frames[fs->len - 1];
}

/* on: the handlers start with the stack at its base (after the program,
   not inside Kernel#exit); off: they are done */
void _orb_bt_atexit(mrb_state *mrb, int on) {
  ((struct oruby_mrb_state *)mrb)->bt_atexit =
    on && mrb->c == mrb->root_c && mrb->c->ci == mrb->c->cibase;
}

/* The frames from ci index top down; *rawp is the number of frames mruby's
   packed backtrace has for the same stack. The owners are kept in owners. */
static bt_data *bt_walk(mrb_state *mrb, ptrdiff_t top, mrb_int *rawp, mrb_value owners) {
  mrb_callinfo *cibase = mrb->c->cibase;
  ptrdiff_t n = top + 1;
  orb_aot_frame_state *afs = aot_fs_get(mrb);
  const orb_aot_frame *af_ptr = (afs && afs->frames && afs->len > 0) ? afs->frames : NULL;
  int32_t af_len = af_ptr ? afs->len : 0;
  bt_pos *pos = (bt_pos*)mrb_malloc(mrb, sizeof(bt_pos) * (n > 0 ? n : 1));
  ptrdiff_t *below = (ptrdiff_t*)mrb_malloc(mrb, sizeof(ptrdiff_t) * (n > 0 ? n : 1));
  /* each frame, and the C method frame a reused one stands for (2n), plus AOT shadow frames */
  bt_data *bt = (bt_data*)mrb_malloc(mrb, sizeof(bt_data) + sizeof(bt_frame) * ((n > 0 ? 2 * n : 1) + af_len + 4));
  mrb_int raw = 0, len = 0;
  struct RClass *last_owner = NULL;

  /* below[i]: the nearest frame at or below i running non-core Ruby code */
  for (ptrdiff_t i = 0; i < n; i++) {
    ci_position(mrb, &cibase[i], &pos[i]);
    below[i] = (pos[i].valid && !pos[i].internal) ? i : (i > 0 ? below[i-1] : -1);
  }
  for (ptrdiff_t i = top; i >= 0; i--) {
    mrb_callinfo *ci = &cibase[i];
    bt_frame f;
    ptrdiff_t at;

    /* Emit AOT shadow frames that were pushed directly at this ci_idx */
    for (int32_t k = af_len - 1; k >= 0; k--) {
      if (af_ptr[k].ci_idx == (int32_t)i && !af_ptr[k].c_entered) {
        bt_frame af;
        memset(&af, 0, sizeof(af));
        af.kind = af_ptr[k].kind;
        af.mid = af_ptr[k].mid;
        af.owner = bt_owner(af_ptr[k].owner);
        af.depth = af_ptr[k].depth;
        af.main = af_ptr[k].main;
        af.aot_file = af_ptr[k].file;
        af.aot_line = af_ptr[k].line;
        if (af.owner && af.owner != last_owner) {
          mrb_ary_push(mrb, owners, mrb_obj_value(af.owner));
          last_owner = af.owner;
        }
        bt->frames[len++] = af;
      }
    }

    /* Deduplicate Cfunc trampoline frame if an AOT shadow frame owns it */
    {
      mrb_bool replaced = FALSE;
      for (int32_t k = af_len - 1; k >= 0; k--) {
        if (af_ptr[k].ci_idx == (int32_t)i && af_ptr[k].c_entered == 1) {
          if ((ci->proc && !MRB_PROC_CFUNC_P(ci->proc) && pos[i].valid) ||
              ((!ci->proc || MRB_PROC_CFUNC_P(ci->proc)) && ci->mid != 0 && ci->mid != MRB_SYM(const_missing))) {
            raw++;
          }
          bt_frame af;
          memset(&af, 0, sizeof(af));
          af.kind = af_ptr[k].kind;
          af.mid = af_ptr[k].mid;
          af.owner = bt_owner(af_ptr[k].owner);
          af.depth = af_ptr[k].depth;
          af.main = af_ptr[k].main;
          af.aot_file = af_ptr[k].file;
          af.aot_line = af_ptr[k].line;
          if (af.owner && af.owner != last_owner) {
            mrb_ary_push(mrb, owners, mrb_obj_value(af.owner));
            last_owner = af.owner;
          }
          bt->frames[len++] = af;
          replaced = TRUE;
          break;
        }
      }
      if (replaced) continue;
    }

    memset(&f, 0, sizeof(f));
    /* the main script has ended when at_exit handlers run: its frame,
       still the base one, is not shown (MRI's handlers have none below) */
    if (i == 0 && ((struct oruby_mrb_state *)mrb)->bt_atexit) continue;
    if (ci->proc && !MRB_PROC_CFUNC_P(ci->proc)) {
      if (!pos[i].valid) continue;
      raw++;
      /* a signal's delivery: what it raises is raised where it arrived */
      if (pos[i].internal && ci->mid == MRB_SYM(__oruby_signal__)) continue;
      bt_label(mrb, cibase, i, &f);
      at = i;
      if (pos[i].internal) {
        if (f.depth > 0) continue;
        f.internal = 1;
        if (i > 0 && below[i-1] >= 0) at = below[i-1];
      }
    }
    else {
      if (!ci->mid) continue;
      raw++;
      if (afs && afs->dispatch_proc && ci->proc == afs->dispatch_proc) continue;
      /* MRI's C const_missing leaves no frame (go-mrb.c wraps mruby's) */
      if (ci->mid == MRB_SYM(const_missing)) continue;
      /* an oruby helper (__oruby_*) that core_ext's Ruby or a C method
         calls is part of the method that calls it: Fiber.yield's
         __oruby_yield, String#gsub's Regexp.__oruby_join_pieces */
      if (i > 0 && strncmp(mrb_sym_name(mrb, ci->mid), "__oruby_", 8) == 0 &&
          ((pos[i-1].valid && pos[i-1].internal) ||
           (cibase[i-1].mid && (!cibase[i-1].proc || MRB_PROC_CFUNC_P(cibase[i-1].proc))))) continue;
      f.kind = BT_METHOD;
      f.mid = ci->mid;
      f.owner = bt_owner(mrb_vm_ci_target_class(ci));
      f.internal = 1;
      at = (i > 0) ? below[i-1] : -1;
      if (at < 0) {
        /* as pack_backtrace: the nearest Ruby frame, core or not */
        for (ptrdiff_t j = i - 1; j >= 0; j--) {
          if (pos[j].valid) { at = j; break; }
        }
      }
    }
    if (at >= 0 && pos[at].irep && pos[at].irep->refcnt < UINT16_MAX) {
      /* kept as mruby's packed backtrace keeps it (copy_backtrace()) */
      f.irep = pos[at].irep;
      f.idx = pos[at].idx;
      if (f.irep->flags & ORUBY_IREP_EVAL) {
        f.eval = (f.irep->flags & ORUBY_IREP_RETAINED_SOURCE) ? 1 : 2;
      }
      mrb_irep_incref(mrb, (mrb_irep*)f.irep);
    }
    if (f.owner && f.owner != last_owner) {
      mrb_ary_push(mrb, owners, mrb_obj_value(f.owner));
      last_owner = f.owner;
    }
    bt->frames[len++] = f;
    /* instance_exec, instance_eval, class_exec run the block in their own
       frame (mrb_object_exec, mrb_exec_irep): MRI shows the C method's frame
       below the block's, at the line that called it */
    if (ci->proc && !MRB_PROC_CFUNC_P(ci->proc) && !MRB_PROC_SCOPE_P(ci->proc) && ci->mid &&
        MRB_CI_GIVEN_CLASS_P(ci) && ci->stack && !f.internal) {
      struct RClass *oc = mrb_class(mrb, ci->stack[0]);
      mrb_method_t m = mrb_method_search_vm(mrb, &oc, ci->mid);
      if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_CFUNC_P(m)) {
        bt_frame cf;
        memset(&cf, 0, sizeof(cf));
        cf.kind = BT_METHOD;
        cf.mid = ci->mid;
        cf.owner = bt_owner(oc);
        cf.internal = 1;
        ptrdiff_t cat = (i > 0) ? below[i-1] : -1;
        if (cat >= 0 && pos[cat].irep && pos[cat].irep->refcnt < UINT16_MAX) {
          cf.irep = pos[cat].irep;
          cf.idx = pos[cat].idx;
          if (cf.irep->flags & ORUBY_IREP_EVAL) {
            cf.eval = (cf.irep->flags & ORUBY_IREP_RETAINED_SOURCE) ? 1 : 2;
          }
          mrb_irep_incref(mrb, (mrb_irep*)cf.irep);
        }
        if (cf.owner && cf.owner != last_owner) {
          mrb_ary_push(mrb, owners, mrb_obj_value(cf.owner));
          last_owner = cf.owner;
        }
        bt->frames[len++] = cf;
      }
    }
  }
  bt->len = len;
  mrb_free(mrb, pos);
  mrb_free(mrb, below);
  *rawp = raw;
  return bt;
}

/* The stack from ci index top down, as a Data object */
static mrb_value bt_capture(mrb_state *mrb, ptrdiff_t top, mrb_int *rawp) {
  mrb_value owners = mrb_ary_new(mrb);
  struct RData *d = mrb_data_object_alloc(mrb, NULL, NULL, &bt_type);
  mrb_value obj = mrb_obj_value(d);
  mrb_iv_set(mrb, obj, MRB_SYM(__owners__), owners);
  d->data = bt_walk(mrb, top, rawp, owners);
  return obj;
}

#define BT_IVAR(mrb) MRB_SYM(__oruby_bt__)

static void bt_set(mrb_state *mrb, mrb_value exc, mrb_value bt) {
  mrb_iv_remove(mrb, exc, MRB_SYM(__bt_locations__)); /* an earlier raise's */
  mrb_iv_set(mrb, exc, BT_IVAR(mrb), bt);
}

/* Keeps the current stack for exc, which is being raised */
void _orb_bt_keep(mrb_state *mrb, mrb_value exc) {
  if (!mrb_exception_p(exc) || mrb_frozen_p(mrb_obj_ptr(exc))) return;
  struct RException *e = mrb_exc_ptr(exc);
  if (!e->backtrace || e->backtrace->tt != MRB_TT_BACKTRACE) return;
  if (mrb_iv_defined(mrb, exc, BT_IVAR(mrb))) return;
  if (!mrb->c->ci) return;
  ptrdiff_t top = mrb->c->ci - mrb->c->cibase;
  if (top >= mrb->c->ciend - mrb->c->cibase) top = mrb->c->ciend - mrb->c->cibase;
  int ai = mrb_gc_arena_save(mrb);
  mrb_int raw;
  mrb_value bt = bt_capture(mrb, top, &raw);
  /* the same frames mruby kept, or this is not the raise that kept them */
  if (raw == mrb_backtrace_len(mrb_obj_value(e->backtrace))) {
    bt_set(mrb, exc, bt);
  }
  mrb_gc_arena_restore(mrb, ai);
}

/* Keeps the current stack for exc, about to be raised from the C function
   running now (raise with cause:, which mruby raises without reading `$!`) */
void _orb_bt_keep_now(mrb_state *mrb, mrb_value exc) {
  if (!mrb_exception_p(exc) || mrb_frozen_p(mrb_obj_ptr(exc))) return;
  if (mrb_exc_ptr(exc)->backtrace || !mrb->c->ci) return;
  int ai = mrb_gc_arena_save(mrb);
  mrb_int raw;
  mrb_value bt = bt_capture(mrb, mrb->c->ci - mrb->c->cibase, &raw);
  bt_set(mrb, exc, bt);
  mrb_gc_arena_restore(mrb, ai);
}

void _orb_bt_forget(mrb_state *mrb, mrb_value exc) {
  mrb_iv_remove(mrb, exc, BT_IVAR(mrb));
}

// $!: a virtual global, so that its read in mrb_exc_set() (error.c) takes
// the stack of the exception being raised
/* $! is per fiber, as in MRI: a fiber suspended in a rescue clause keeps
   its $! to itself. The root fiber's is kept on Kernel, another fiber's on
   its Fiber object (both under a name instance_variables does not list). */
static mrb_value errinfo_holder(mrb_state *mrb) {
  /* a Ruby thread's root fiber (go-thread.c) owns its context: not borrowed */
  if (mrb->c->fib && (mrb->c != mrb->root_c || !MRB_FLAG_TEST(mrb->c->fib, MRB_FL_FIBER_BORROWED)))
    return mrb_obj_value(mrb->c->fib);
  return mrb_obj_value(mrb->kernel_module);
}

void _orb_trace_raise(mrb_state *mrb, struct RObject *exc);
void _orb_frozen_fix(mrb_state *mrb, struct RObject *exc);

static mrb_value errinfo_get(mrb_state *mrb) {
  if (mrb->exc && mrb->exc->tt == MRB_TT_EXCEPTION) {
    _orb_bt_keep(mrb, mrb_obj_value(mrb->exc));
    _orb_frozen_fix(mrb, mrb->exc);
    _orb_trace_raise(mrb, mrb->exc); /* TracePoint's :raise (go-trace.c) */
  }
  return mrb_iv_get(mrb, errinfo_holder(mrb), MRB_SYM(__oruby_errinfo__));
}

static void errinfo_set(mrb_state *mrb, mrb_value v) {
  /* an ensure assigns what unwinds through it (upstream f0551551f), which can
     also be a break, or a compiled break or return (goaot.go): not $! */
  if (!mrb_nil_p(v) && (!mrb_exception_p(v) || !mrb_obj_is_kind_of(mrb, v, mrb->eException_class) ||
      strncmp(mrb_obj_classname(mrb, v), "ORubyAot", 8) == 0)) return;
  mrb_iv_set(mrb, errinfo_holder(mrb), MRB_SYM(__oruby_errinfo__), v);
}

/* Labels */

static mrb_value bt_class_name(mrb_state *mrb, struct RClass *c) {
  if (!c || (c->tt != MRB_TT_CLASS && c->tt != MRB_TT_MODULE)) return mrb_nil_value();
  mrb_value path = mrb_class_path(mrb, c);
  if (!mrb_string_p(path) || RSTRING_LEN(path) == 0 || RSTRING_PTR(path)[0] == '#') return mrb_nil_value();
  return path;
}

/* MRI's name of a method: Owner#name, Owner.name, or name */
static mrb_value bt_method_label(mrb_state *mrb, struct RClass *owner, mrb_sym mid) {
  mrb_value name = mrb_nil_value();
  const char *sep = "#";
  if (owner && owner->tt == MRB_TT_SCLASS) {
    mrb_value att = mrb_iv_get(mrb, mrb_obj_value(owner), MRB_SYM(__attached__));
    if (mrb_class_p(att) || mrb_module_p(att)) name = bt_class_name(mrb, mrb_class_ptr(att));
    sep = ".";
  }
  else {
    name = bt_class_name(mrb, owner);
  }
  if (mrb_nil_p(name)) return mrb_sym_str(mrb, mid);
  mrb_str_cat_cstr(mrb, name, sep);
  mrb_str_cat_cstr(mrb, name, mrb_sym_name(mrb, mid));
  return name;
}

static mrb_value bt_base_label(mrb_state *mrb, const bt_frame *f) {
  switch (f->kind) {
  case BT_METHOD:
    return mrb_sym_str(mrb, f->mid);
  case BT_CLASS: {
    struct RClass *c = f->owner;
    if (!c || c->tt == MRB_TT_SCLASS) return mrb_str_new_lit(mrb, "singleton class");
    const char *name = mrb_class_name(mrb, c), *p;
    if (!name) name = "";
    while ((p = strstr(name, "::")) != NULL) name = p + 2;
    return mrb_format(mrb, c->tt == MRB_TT_MODULE ? "<module:%s>" : "<class:%s>", name);
  }
  case BT_TOP:
    return f->main ? mrb_str_new_lit(mrb, "<main>") : mrb_str_new_lit(mrb, "<top (required)>");
  default:
    return mrb_nil_value();
  }
}

static mrb_value bt_full_label(mrb_state *mrb, const bt_frame *f) {
  mrb_value base = f->kind == BT_METHOD ? bt_method_label(mrb, f->owner, f->mid) : bt_base_label(mrb, f);
  if (mrb_nil_p(base) || f->depth == 0) return base;
  mrb_value s = f->depth == 1 ? mrb_str_new_lit(mrb, "block in ")
                              : mrb_format(mrb, "block (%d levels) in ", (int)f->depth);
  mrb_str_cat_str(mrb, s, base);
  return s;
}

static const char *bt_file_line(mrb_state *mrb, const bt_frame *f, int32_t *line) {
  if (f->aot_file) {
    *line = f->aot_line < 0 ? 0 : f->aot_line;
    return f->aot_file;
  }
  const char *file = NULL;
  *line = 0;
  if (!f->irep || !mrb_debug_get_position(mrb, f->irep, f->idx, line, &file)) return NULL;
  /* eval's line argument is kept in 16 bits (mrc_ccontext's lineno): a
     negative one comes back wrapped (eval(src, b, f, -100) is -98, not 65438) */
  if (*line > INT16_MAX && (f->irep->flags & ORUBY_IREP_EVAL)) *line -= 65536;
  if (*line < 0 && !(f->irep->flags & ORUBY_IREP_EVAL)) *line = 0;
  return file;
}

static mrb_value bt_string_at(mrb_state *mrb, const char *file, int32_t line, mrb_value label) {
  mrb_value s = file ? mrb_str_new_cstr(mrb, file) : mrb_str_new_lit(mrb, "(unknown)");
  char buf[16];
  snprintf(buf, sizeof(buf), ":%d", (int)line);
  mrb_str_cat_cstr(mrb, s, buf);
  if (!mrb_nil_p(label)) {
    mrb_str_cat_lit(mrb, s, ":in '");
    mrb_str_cat_str(mrb, s, label);
    mrb_str_cat_lit(mrb, s, "'");
  }
  return s;
}

static mrb_value bt_string(mrb_state *mrb, const bt_frame *f, mrb_value label) {
  int32_t line;
  const char *file = bt_file_line(mrb, f, &line);
  return bt_string_at(mrb, file, line, label);
}

static bt_data *bt_get(mrb_state *mrb, mrb_value obj) {
  return (bt_data*)mrb_data_get_ptr(mrb, obj, &bt_type);
}

static mrb_value bt_strings(mrb_state *mrb, bt_data *bt, mrb_int lev, mrb_int n) {
  mrb_value ary = mrb_ary_new_capa(mrb, n);
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = lev; i < lev + n && i < bt->len; i++) {
    const bt_frame *f = &bt->frames[i];
    mrb_ary_push(mrb, ary, bt_string(mrb, f, bt_full_label(mrb, f)));
    mrb_gc_arena_restore(mrb, ai);
  }
  return ary;
}

static struct RClass *bt_location_class(mrb_state *mrb) {
  struct RClass *thread = mrb_class_get_id(mrb, MRB_SYM(Thread));
  struct RClass *backtrace = mrb_class_get_under_id(mrb, thread, MRB_SYM(Backtrace));
  return mrb_class_get_under_id(mrb, backtrace, MRB_SYM(Location));
}

mrb_value _orb_insn_site(mrb_state *mrb, const mrb_irep *irep, uint32_t idx);

static mrb_value bt_location(mrb_state *mrb, struct RClass *cls, const bt_frame *f) {
  struct RObject *loc = MRB_OBJ_ALLOC(mrb, MRB_TT_OBJECT, cls);
  mrb_value label = bt_full_label(mrb, f);
  int32_t line;
  const char *file = bt_file_line(mrb, f, &line);
  mrb_value display = mrb_nil_value();
  mrb_value absolute = mrb_bool_value(!f->eval && file && !bt_internal_file(file));
  if (mrb_test(absolute)) {
    mrb_value paths = mrb_iv_get(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_source_paths));
    mrb_sym name = mrb_intern_check_cstr(mrb, file);
    if (name && mrb_hash_p(paths)) {
      mrb_value path = mrb_hash_get(mrb, paths, mrb_symbol_value(name));
      if (mrb_string_p(path)) {
        absolute = path;
        /* Loaders derive their root from Location#path. The compiled
           relative filename of a file in a mounted .orb archive belongs to
           the archive: its path is the virtual one (orb.go OrbVirtualRoot,
           "/@orb/N/..."). A file on disk keeps the path it was given, as
           MRI's (absolute_path is the real one). */
        if (RSTRING_LEN(path) >= 6 && memcmp(RSTRING_PTR(path), "/@orb/", 6) == 0) {
          display = path;
          file = RSTRING_PTR(path);
        }
      }
    }
  }
  if (mrb_nil_p(display)) {
    display = file ? mrb_str_new_cstr(mrb, file) : mrb_str_new_lit(mrb, "(unknown)");
  }
  mrb_obj_iv_set_force(mrb, loc, MRB_SYM(__path__), display);
  mrb_obj_iv_set_force(mrb, loc, MRB_SYM(__lineno__), mrb_fixnum_value(line));
  mrb_obj_iv_set_force(mrb, loc, MRB_SYM(__label__), label);
  mrb_obj_iv_set_force(mrb, loc, MRB_SYM(__base_label__), bt_base_label(mrb, f));
  mrb_obj_iv_set_force(mrb, loc, MRB_SYM(__to_s__), bt_string_at(mrb, file, line, label));
  mrb_obj_iv_set_force(mrb, loc, MRB_SYM(__abs__), absolute);
  /* the instruction the frame was at, for #source_range (go-srcrange.c) */
  if (f->irep) {
    mrb_value site = _orb_insn_site(mrb, f->irep, f->idx);
    if (mrb_array_p(site)) {
      mrb_ary_push(mrb, site, mrb_bool_value(f->eval));
      if (f->eval == 2) mrb_ary_push(mrb, site, mrb_false_value());
    }
    mrb_obj_iv_set_force(mrb, loc, mrb_intern_lit(mrb, "@__oruby_site"), site);
  }
  return mrb_obj_value(loc);
}

static mrb_value bt_locations(mrb_state *mrb, bt_data *bt, mrb_int lev, mrb_int n) {
  struct RClass *cls = bt_location_class(mrb);
  mrb_value ary = mrb_ary_new_capa(mrb, n);
  int ai = mrb_gc_arena_save(mrb);
  for (mrb_int i = lev; i < lev + n && i < bt->len; i++) {
    mrb_ary_push(mrb, ary, bt_location(mrb, cls, &bt->frames[i]));
    mrb_gc_arena_restore(mrb, ai);
  }
  return ary;
}

/* Exception#backtrace and #backtrace_locations */

static mrb_func_t exc_backtrace_orig, exc_locations_orig;

static mrb_value exc_backtrace_m(mrb_state *mrb, mrb_value exc) {
  struct RException *e = mrb_exc_ptr(exc);
  if (e->backtrace && e->backtrace->tt == MRB_TT_BACKTRACE) {
    mrb_sym cache = MRB_SYM(__backtrace__);
    mrb_value strs = mrb_iv_get(mrb, exc, cache);
    if (mrb_array_p(strs)) return strs;
    mrb_value bt = mrb_iv_get(mrb, exc, BT_IVAR(mrb));
    if (mrb_data_p(bt) && DATA_TYPE(bt) == &bt_type) {
      bt_data *d = bt_get(mrb, bt);
      strs = bt_strings(mrb, d, 0, d->len);
      mrb_obj_iv_set_force(mrb, mrb_obj_ptr(exc), cache, strs);
      return strs;
    }
  }
  if (e->backtrace && e->backtrace->tt == MRB_TT_BACKTRACE) {
    /* raised without a capture (raise with cause:): mruby's frames, quoted */
    mrb_value packed = mrb_obj_value(e->backtrace);
    mrb_int n = mrb_backtrace_len(packed);
    mrb_value strs = mrb_ary_new_capa(mrb, n);
    int ai = mrb_gc_arena_save(mrb);
    for (mrb_int i = 0; i < n; i++) {
      const char *file = NULL;
      int32_t line = 0;
      mrb_sym mid = 0;
      if (!mrb_backtrace_location(mrb, packed, i, &file, &line, &mid, NULL)) file = NULL;
      if (line < 0) line = 0;
      mrb_ary_push(mrb, strs, bt_string_at(mrb, file, line, mid ? mrb_sym_str(mrb, mid) : mrb_nil_value()));
      mrb_gc_arena_restore(mrb, ai);
    }
    mrb_obj_iv_set_force(mrb, mrb_obj_ptr(exc), MRB_SYM(__backtrace__), strs);
    return strs;
  }
  return exc_backtrace_orig(mrb, exc);
}

mrb_value _orb_bt_locations(mrb_state *mrb, mrb_value exc) {
  mrb_sym cache = MRB_SYM(__bt_locations__);
  mrb_value locs = mrb_iv_get(mrb, exc, cache);
  if (mrb_array_p(locs)) return locs;
  /* the raise's own, also after set_backtrace gave other strings */
  mrb_value bt = mrb_iv_get(mrb, exc, BT_IVAR(mrb));
  if (mrb_data_p(bt) && DATA_TYPE(bt) == &bt_type) {
    bt_data *d = bt_get(mrb, bt);
    locs = bt_locations(mrb, d, 0, d->len);
    mrb_obj_iv_set_force(mrb, mrb_obj_ptr(exc), cache, locs);
    return locs;
  }
  return exc_locations_orig ? exc_locations_orig(mrb, exc) : mrb_nil_value();
}

/* caller and caller_locations: the frames after the method calling them */

static mrb_bool caller_range(mrb_state *mrb, mrb_int bt_len, mrb_int *levp, mrb_int *np) {
  mrb_value v, len;
  mrb_int argc, lev, n = 0;

  argc = mrb_get_args(mrb, "|oo", &v, &len);
  if (argc == 2) {
    if (mrb_nil_p(len)) argc = 1;
    else n = mrb_as_int(mrb, len);
  }
  switch (argc) {
  case 0:
    lev = 1;
    n = bt_len - 1;
    break;
  case 1:
    if (mrb_range_p(v)) {
      mrb_int beg, rlen;
      /* a range counts from the end of the frames shown: bt_len has one
         more (see the clipping below) */
      if (mrb_range_beg_len(mrb, v, &beg, &rlen, bt_len - 1, TRUE) != MRB_RANGE_OK) return FALSE;
      lev = beg;
      n = rlen;
    }
    else {
      lev = mrb_as_int(mrb, v);
      if (lev < 0) mrb_raisef(mrb, E_ARGUMENT_ERROR, "negative level (%v)", v);
      n = bt_len - lev;
    }
    break;
  default:
    lev = mrb_as_int(mrb, v);
    break;
  }
  if (lev >= bt_len) return FALSE;
  if (lev < 0) mrb_raisef(mrb, E_ARGUMENT_ERROR, "negative level (%v)", v);
  if (n < 0) mrb_raisef(mrb, E_ARGUMENT_ERROR, "negative size (%d)", n);
  if (bt_len <= n + lev) n = bt_len - lev - 1;
  *levp = lev;
  *np = n;
  return TRUE;
}

/* The current stack without the caller/caller_locations frame itself */
static bt_data *caller_capture(mrb_state *mrb, mrb_value *keep) {
  mrb_int raw;
  ptrdiff_t top = mrb->c->ci - mrb->c->cibase;
  /* the frame calling caller is at 0 */
  *keep = bt_capture(mrb, top - 1, &raw);
  return bt_get(mrb, *keep);
}

static mrb_value f_caller(mrb_state *mrb, mrb_value self) {
  mrb_value keep;
  bt_data *bt = caller_capture(mrb, &keep);
  mrb_int lev, n;
  if (!caller_range(mrb, bt->len + 1, &lev, &n)) return mrb_nil_value();
  return bt_strings(mrb, bt, lev, n);
}

static mrb_value f_caller_locations(mrb_state *mrb, mrb_value self) {
  mrb_value keep;
  bt_data *bt = caller_capture(mrb, &keep);
  mrb_int lev, n;
  if (!caller_range(mrb, bt->len + 1, &lev, &n)) return mrb_nil_value();
  return bt_locations(mrb, bt, lev, n);
}

/* Fiber#backtrace / #backtrace_locations of a fiber that is not running: its
   own stack, from where it is suspended, as MRI gives it (the running fiber
   is caller(0), in Ruby; created and terminated fibers have no frames). The
   walk reads mrb->c, so it is pointed at the fiber's context meanwhile, with
   the GC off: it must not see the swapped state. */
static mrb_value fiber_bt(mrb_state *mrb, mrb_value self, mrb_bool locs) {
  struct mrb_context *fc = ((struct RFiber *)mrb_obj_ptr(self))->cxt;
  if (!fc || fc == mrb->c || !fc->ci || fc->status == MRB_FIBER_CREATED ||
      fc->status == MRB_FIBER_TERMINATED) {
    return mrb_ary_new(mrb);
  }
  struct mrb_context *cur = mrb->c;
  mrb_bool gc_off = mrb->gc.disabled;
  mrb_int raw;
  mrb->gc.disabled = TRUE;
  mrb->c = fc;
  mrb_value keep = bt_capture(mrb, fc->ci - fc->cibase, &raw);
  mrb->c = cur;
  mrb->gc.disabled = gc_off;
  bt_data *bt = bt_get(mrb, keep);
  mrb_int lev = 0, n = bt->len;
  if (mrb_get_argc(mrb) > 0 && !caller_range(mrb, bt->len + 1, &lev, &n)) return mrb_nil_value();
  return locs ? bt_locations(mrb, bt, lev, n) : bt_strings(mrb, bt, lev, n);
}

static mrb_value fiber_bt_m(mrb_state *mrb, mrb_value self) { return fiber_bt(mrb, self, FALSE); }
static mrb_value fiber_bt_locs_m(mrb_state *mrb, mrb_value self) { return fiber_bt(mrb, self, TRUE); }

/* Thread::Backtrace::Location */

static mrb_func_t loc_orig[6];
static const char *loc_names[6] = {"path", "lineno", "label", "base_label", "to_s", "inspect"};
static const char *loc_ivars[6] = {"__path__", "__lineno__", "__label__", "__base_label__", "__to_s__", "__to_s__"};

static mrb_value loc_call(mrb_state *mrb, mrb_value self, int i) {
  mrb_sym iv = mrb_intern_cstr(mrb, loc_ivars[i]);
  if (!mrb_iv_defined(mrb, self, iv)) {
    return loc_orig[i] ? loc_orig[i](mrb, self) : mrb_nil_value();
  }
  mrb_value v = mrb_iv_get(mrb, self, iv);
  if (i == 5) return mrb_str_inspect(mrb, v);
  if (mrb_string_p(v)) return mrb_str_dup(mrb, v);
  return v;
}

static mrb_value loc_m0(mrb_state *mrb, mrb_value self) { return loc_call(mrb, self, 0); }
static mrb_value loc_m1(mrb_state *mrb, mrb_value self) { return loc_call(mrb, self, 1); }
static mrb_value loc_m2(mrb_state *mrb, mrb_value self) { return loc_call(mrb, self, 2); }
static mrb_value loc_m3(mrb_state *mrb, mrb_value self) { return loc_call(mrb, self, 3); }
static mrb_value loc_m4(mrb_state *mrb, mrb_value self) { return loc_call(mrb, self, 4); }
static mrb_value loc_m5(mrb_state *mrb, mrb_value self) { return loc_call(mrb, self, 5); }

/* The real path of the location's file; nil for code eval ran and for core
   methods */
static mrb_func_t loc_abs_orig;

static mrb_value loc_absolute_path(mrb_state *mrb, mrb_value self) {
  mrb_sym abs = MRB_SYM(__abs__);
  if (!mrb_iv_defined(mrb, self, abs)) {
    return loc_abs_orig ? loc_abs_orig(mrb, self) : mrb_nil_value();
  }
  mrb_value saved = mrb_iv_get(mrb, self, abs);
  if (mrb_string_p(saved)) return mrb_str_dup(mrb, saved);
  if (!mrb_test(saved)) return mrb_nil_value();
  mrb_value path = mrb_iv_get(mrb, self, MRB_SYM(__path__));
  if (!mrb_string_p(path)) return mrb_nil_value();
  char buf[PATH_MAX];
#ifdef _WIN32
  /* the absolute path, with Ruby's / separators, of a file that is there
     (as realpath: a mounted .orb's /@orb/... path stays as it is) */
  if (_fullpath(buf, mrb_string_cstr(mrb, path), sizeof(buf)) &&
      GetFileAttributesA(buf) != INVALID_FILE_ATTRIBUTES) {
    for (char *p = buf; *p; p++) if (*p == '\\') *p = '/';
    return mrb_str_new_cstr(mrb, buf);
  }
#else
  if (realpath(mrb_string_cstr(mrb, path), buf)) return mrb_str_new_cstr(mrb, buf);
#endif
  return mrb_str_dup(mrb, path);
}

static mrb_func_t bt_replace(mrb_state *mrb, struct RClass *c, const char *name, mrb_func_t w, mrb_aspec aspec, mrb_bool priv) {
  struct RClass *owner = c;
  mrb_method_t m = mrb_method_search_vm(mrb, &owner, mrb_intern_cstr(mrb, name));
  mrb_func_t orig = NULL;
  if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_CFUNC_P(m) && MRB_METHOD_CFUNC(m) != w) orig = MRB_METHOD_CFUNC(m);
  if (priv) mrb_define_private_method(mrb, c, name, w, aspec);
  else mrb_define_method(mrb, c, name, w, aspec);
  return orig;
}

/* the originals are the same functions in every state; called from
   _mrb_init_oruby_core, under coreMu */
void _orb_bt_init(mrb_state *mrb) {
  mrb_func_t locw[6] = {loc_m0, loc_m1, loc_m2, loc_m3, loc_m4, loc_m5};
  struct RClass *ksing = mrb_class_ptr(mrb_singleton_class(mrb, mrb_obj_value(mrb->kernel_module)));
  mrb_func_t o;

  o = bt_replace(mrb, mrb->eException_class, "backtrace", exc_backtrace_m, MRB_ARGS_NONE(), FALSE);
  if (o) exc_backtrace_orig = o;
  o = bt_replace(mrb, mrb->eException_class, "backtrace_locations", _orb_bt_locations, MRB_ARGS_NONE(), FALSE);
  if (o) exc_locations_orig = o;
  if (mrb_class_defined_id(mrb, MRB_SYM(Thread))) {
    struct RClass *loc = bt_location_class(mrb);
    for (int i = 0; i < 6; i++) {
      o = bt_replace(mrb, loc, loc_names[i], locw[i], MRB_ARGS_NONE(), FALSE);
      if (o) loc_orig[i] = o;
    }
    o = bt_replace(mrb, loc, "absolute_path", loc_absolute_path, MRB_ARGS_NONE(), FALSE);
    if (o) loc_abs_orig = o;
  }
  if (mrb_class_defined_id(mrb, MRB_SYM(Fiber))) {
    struct RClass *fib = mrb_class_get_id(mrb, MRB_SYM(Fiber));
    mrb_define_private_method(mrb, fib, "__oruby_backtrace", fiber_bt_m, MRB_ARGS_OPT(2));
    mrb_define_private_method(mrb, fib, "__oruby_backtrace_locations", fiber_bt_locs_m, MRB_ARGS_OPT(2));
  }
  mrb_define_private_method(mrb, mrb->kernel_module, "caller", f_caller, MRB_ARGS_OPT(2));
  mrb_define_private_method(mrb, mrb->kernel_module, "caller_locations", f_caller_locations, MRB_ARGS_OPT(2));
  mrb_define_method(mrb, ksing, "caller", f_caller, MRB_ARGS_OPT(2));
  mrb_define_method(mrb, ksing, "caller_locations", f_caller_locations, MRB_ARGS_OPT(2));

  mrb_sym bang = mrb_intern_lit(mrb, "$!");
  errinfo_set(mrb, mrb_gv_get(mrb, bang));
  mrb_gv_define_virtual(mrb, bang, errinfo_get, errinfo_set);
}
