#ifndef ORUBY_VM_COMPAT_H
#define ORUBY_VM_COMPAT_H

/* AOT method environments end in this marker, with optional signature data. */
#define ORB_AOT_SIG_MARK 0x4f524241

/* A runtime flag for writable IREPs. Aliases and Proc copies share it. */
#define ORUBY_IREP_RUBY2_KEYWORDS 8
#define ORUBY_IREP_EVAL 16
#define ORUBY_IREP_RETAINED_SOURCE 32
#define ORUBY_IREP_BLOCK_WARNED 64

/* A VM argument accumulator made by a splat, including bare super's rest. */
#define ORUBY_ARRAY_SPLAT (1u << 13)
/* Bit 19 is the generic ivar flag even on strings. */
#define ORUBY_STRING_CHILLED (1u << 18)
#define ORUBY_STRING_TEMP_LOCK (1u << 17)
/* On a Hash: a block is iterating over it, so adding a key raises, as MRI's
   iter_lev does (hash.c, ORubyVMCompat.hash_iteration; set by go-fast.c) */
#define ORUBY_HASH_ITERATING (1u << 18)
/* ... and a key it had got a value since: its iteration reads values again */
#define ORUBY_HASH_ITER_WRITTEN (1u << 17)
#define ORUBY_CHILLED_DEBUG_TAG 0xce

/* A spare class flag on the state's Kernel module. */
#define ORUBY_KERNEL_CHILLED_WARNING (1u << 15)
#define ORUBY_KERNEL_UNUSED_BLOCK_WARNING (1u << 12)
/* `**h` into a new Hash, and what follows it (hash.c, ORubyVMCompat.hash_splat) */
void oruby_hash_splat(mrb_state *, mrb_value hash, mrb_value src);
mrb_bool oruby_hash_first(mrb_state *, mrb_value hash, mrb_value *key, mrb_value *val);
void oruby_hash_plain(mrb_state *, mrb_value hash);
#define ORUBY_HASH_NOT_PLAIN (MRB_HASH_DEFAULT | MRB_HASH_PROC_DEFAULT | MRB_HASH_COMPARE_BY_IDENTITY)
void oruby_chilled_warning_refresh(mrb_state *, mrb_value);
void oruby_chilled_warn(mrb_state *, struct RBasic *);

static inline void
oruby_chilled_mutation(mrb_state *mrb, struct RBasic *obj)
{
  obj->flags &= ~ORUBY_STRING_CHILLED;
  struct RBasic *kernel = (struct RBasic*)mrb->kernel_module;
  if (mrb_unlikely(kernel && (kernel->flags & ORUBY_KERNEL_CHILLED_WARNING))) {
    oruby_chilled_warn(mrb, obj);
  }
}

/* Unused high bits of mrb_callinfo.vis. Only method_missing frames use these. */
#define ORUBY_MISSING_PRIVATE (1u << 5)
#define ORUBY_MISSING_PROTECTED (1u << 6)
#define ORUBY_MISSING_VISIBILITY (ORUBY_MISSING_PRIVATE | ORUBY_MISSING_PROTECTED)

/* Cache set layout shared by class.c and the zero-cgo Go AOT probes. */
#ifndef MRB_NO_METHOD_CACHE
#define ORUBY_MC_GROUPS (MRB_METHOD_CACHE_SIZE >= 1024 ? 16 : 1)
#define ORUBY_MC_GROUP_SIZE (MRB_METHOD_CACHE_SIZE / ORUBY_MC_GROUPS)
#endif

/* A method-table entry that changes the visibility of an inherited method. */
#define ORUBY_METHOD_VISIBILITY_ONLY (1u << 27)
/* Method table alloc flags (mrb_mt_tbl.alloc bits 28 and 27; bits 30..29 are
   MRB_MT_READONLY_BIT and MRB_MT_FROZEN_BIT). */
#define ORUBY_MT_SORTED_BIT    (1 << 28)
#define ORUBY_MT_OWNED_ROM_BIT (1 << 27)
void oruby_set_inherited_visibility(mrb_state *, struct RClass *, mrb_sym, uint32_t);
struct RClass *oruby_visibility_owner(mrb_state *, struct RClass *, struct RClass *, mrb_sym);
mrb_value mrb_mod_eqq(mrb_state *, mrb_value);

/* Whether o->c is o's own singleton class. A metaclass (the singleton class
   of a class or of a singleton class) without one has as its class the
   singleton class it inherits from MRI's meta^n chain (class.c,
   ORubyVMCompat.metaclass_class), not a singleton class of its own. */
mrb_bool oruby_own_sclass_p(mrb_state *, const struct RBasic *);

/* A class or module body's proc (OP_EXEC). The bit is MRB_PROC_NOARG, which
   only a cfunc proc reads; a body's proc is never one. It tells
   `class Object ... end` from the top level and from a method written there,
   which all carry Object as their scope's class (class variable access from
   toplevel, variable.c). */
#define ORUBY_PROC_CLASS_BODY MRB_PROC_NOARG

/* Symbol encodings (symbol.c, ORubyVMCompat.symbol_encodings): a slot 1..63
   names an encoding other than UTF-8 / US-ASCII; 0 is the default. */
uint8_t oruby_sym_enc_slot(const char *encoding_name);
const char *oruby_sym_enc_name(uint8_t slot);
mrb_sym oruby_intern_enc(mrb_state *, const char *, size_t, uint8_t slot);
uint8_t oruby_sym_slot_of(mrb_state *, mrb_sym);
extern _Thread_local uint8_t oruby_load_sym_slot;
void oruby_eval_source_encoding_set(const char *src, size_t len, const char *encoding_name);
const char *oruby_eval_source_encoding_take(const char *src, size_t len);

/* Liveness check for a callback already walking the heap. */
mrb_bool oruby_heap_slot_dead_p(mrb_state *, struct RBasic *);

/* State allocation in the generated state.c reserves this storage without
   changing the public mruby state layout. */
struct oruby_mrb_state {
  mrb_state state;
  uint64_t total_allocated_objects;
  struct orb_aot_frame_state *aot_frames;
  const struct RProc *aot_original_call_proc;
  mrb_bool bt_atexit;
  volatile uint8_t vm_poll_pending;
  void (*vm_poll_fn)(mrb_state *mrb);
};
mrb_value oruby_gc_heap_stats(mrb_state *, mrb_value);
mrb_value oruby_gc_total_allocated_objects(mrb_state *, mrb_value);

/* GC hooks for the Ruby C API layer (gem/capi; gc.c, capi_gc_hooks) */
struct RData;
extern void (*oruby_gc_root_hook)(mrb_state *);
extern size_t (*oruby_gc_cdata_mark_hook)(mrb_state *, struct RData *);

/* In-VM single-setjmp / single-cipush block runner (vm.c, ORubyVMCompat.split_vm_exec) */
enum oruby_vm_iter_kind {
  ORB_ITER_ARY_EACH = 1,
  ORB_ITER_INT_TIMES,
  ORB_ITER_INT_UPTO,
  ORB_ITER_INT_DOWNTO,
  ORB_ITER_ARY_MAP,
  ORB_ITER_ARY_FILTER,       /* mode: 0=select, 1=reject, 2=partition */
  ORB_ITER_ARY_FIND,
  ORB_ITER_ARY_COUNT,
  ORB_ITER_ARY_QUANT,        /* mode: 0=any?, 1=all?, 2=none? */
  ORB_ITER_ARY_EACH_INDEX,
  ORB_ITER_ARY_EACH_OBJ,
  ORB_ITER_ARY_EACH_SLICE,
  ORB_ITER_ARY_EACH_CONS,
  ORB_ITER_ARY_INJECT,
  ORB_ITER_RANGE_MAP,
  ORB_ITER_RANGE_FILTER,     /* mode: 0=select, 1=reject, 2=partition */
  ORB_ITER_RANGE_FIND,
  ORB_ITER_RANGE_QUANT,      /* mode: 0=any?, 1=all?, 2=none? */
  ORB_ITER_RANGE_EACH_INDEX,
  ORB_ITER_RANGE_EACH_OBJ,
  ORB_ITER_RANGE_EACH_SLICE,
  ORB_ITER_HASH_EACH,        /* mode: 0=pair1, 1=pair2, 2=key, 3=value */
  ORB_ITER_HASH_FILTER,      /* mode: 0=select, 1=reject */
  ORB_ITER_ARY_SLICE_MAP,
  ORB_ITER_RANGE_SLICE_MAP,
  ORB_ITER_ARY_MAP_INDEX,
  ORB_ITER_RANGE_MAP_INDEX
};

/* where an iteration over a Hash is in its entries (hash.c, oruby_hash_iter_value) */
struct oruby_hash_cursor {
  const void *ea;
  uint32_t used;
  uint32_t entry;
  mrb_int key;
};
mrb_bool oruby_hash_iter_value(mrb_state *mrb, mrb_value hash, mrb_value keys, mrb_int i, struct oruby_hash_cursor *cur, mrb_value *valp);
void oruby_hash_cursor_at(mrb_value hash, struct oruby_hash_cursor *cur, uint32_t entry, mrb_int key);

struct oruby_vm_iter {
  int kind;
  int mode;
  int yield_argc;
  uint8_t m1;
  mrb_bool done;
  mrb_bool handoff;
  uint16_t clear_from;
  uint16_t clear_n;
  uint32_t poll_ctr;
  mrb_int cioff;
  mrb_int i;
  mrb_int cur;
  mrb_int last;
  mrb_int step_n;
  mrb_int count;
  mrb_value src;
  mrb_value out;
  mrb_value out2;
  mrb_value keys;
  mrb_value vals;
  struct oruby_hash_cursor hcur;
  mrb_value cur_elem;
  mrb_value self;
  mrb_value result;
  struct RClass *tc;
  const mrb_code *start_pc;
};

mrb_bool oruby_vm_iter_run(mrb_state *mrb, mrb_value blk, struct oruby_vm_iter *iter, mrb_value *result_out);

/* Struct accessor function pointers captured by go-fast.c for inline OP_SEND dispatch */
extern mrb_func_t oruby_struct_ref_fn;
extern mrb_func_t oruby_struct_set_fn;

/* whether String#inspect writes a character above ASCII as it is */
mrb_bool oruby_uni_printable(uint32_t cp);

#endif
