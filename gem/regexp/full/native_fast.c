//go:build cgo && !oruby_pure

/* C front ends of Regexp#match?, #=~, #===, #match, String#match?, #=~,
   #match and MatchData#[], #pre_match, #post_match ($1, $&, $`, $').

   The Go methods of gem/regexp convert the subject, check encodings, match
   and build a MatchData for $~ on every call, at about a microsecond, most
   of it the crossings between C and Go. The common case needs none of that:
   a regexp the native engine runs (the Go gem marks it, a hidden ivar
   holding its pattern) and a String that is ASCII only or valid UTF-8 in no
   other encoding match here, and $~ gets a pending match, an Array of what
   the MatchData is made of, which go-mrb.c's $~ getter wraps when something
   reads it: a MatchData made here, with no Go data yet, the Array in its
   hidden ivar __oruby_md. Its groups and pre/post match are read here from
   the Array; the Go gem builds its Go MatchData from the Array the first
   time a Go method needs it (matchDataOf). Anything else, as arguments, a
   timeout in force or an engine error, goes on to the Go method (kept as
   __oruby_rx_slow_<name>, __oruby_md_slow_<name>) in the same frame, as
   go-fast.c's front ends do. The Go gem defines those aliases, and marks
   the regexps, before it calls orb_regexp_fast_install. */

#include "native.h"
#include <mruby/array.h>
#include <mruby/class.h>
#include <mruby/data.h>
#include <mruby/string.h>
#include <mruby/variable.h>
#include <mruby/proc.h>
#include <mruby/presym.h>
#include <string.h>

mrb_value mrb_exec_irep(mrb_state *mrb, mrb_value self, const struct RProc *p);
int _orb_str_cr(mrb_state *mrb, mrb_value s);       /* go-mrb.c */
void _orb_backref_store(mrb_state *mrb, mrb_value v); /* go-mrb.c */
extern mrb_value (*_orb_backref_wrap)(mrb_state *mrb, mrb_value pending); /* go-mrb.c */

enum { RX_MATCH_P, RX_EQTILDE, RX_EQQ, RX_MATCH, STR_MATCH_P, STR_EQTILDE, STR_MATCH,
       MD_AREF, MD_GROUP, MD_PRE, MD_POST };

/* A pending match: [kind, regexp, subject, caps...], the subject as it was
   matched (a frozen one, or a copy). The kind says what made it, for the
   MatchData differs a little (the Go gem's materializeMatch); PENDING_NAMED
   is or-ed in for a regexp with named groups, whose numbered groups do not
   capture (the Go MatchData numbers the named ones). */
enum { PENDING_STR_EQTILDE, PENDING_RX_EQTILDE, PENDING_RX_EQQ };
#define PENDING_KIND 0xf
#define PENDING_NAMED 0x10

static mrb_sym
slow_sym(int n)
{
  switch (n) {
  case RX_MATCH_P:  return MRB_SYM(__oruby_rx_slow_match_p);
  case RX_EQTILDE:  return MRB_SYM(__oruby_rx_slow_eqtilde);
  case RX_EQQ:      return MRB_SYM(__oruby_rx_slow_eqq);
  case RX_MATCH:    return MRB_SYM(__oruby_rx_slow_match);
  case STR_MATCH_P: return MRB_SYM(__oruby_rx_slow_match_p);
  case STR_EQTILDE: return MRB_SYM(__oruby_rx_slow_eqtilde);
  case STR_MATCH:   return MRB_SYM(__oruby_rx_slow_match);
  case MD_AREF:     return MRB_SYM(__oruby_md_slow_aref);
  case MD_GROUP:    return MRB_SYM(__oruby_md_slow_group);
  case MD_PRE:      return MRB_SYM(__oruby_md_slow_pre_match);
  default:          return MRB_SYM(__oruby_md_slow_post_match);
  }
}

/* the Go method, in the frame of this call */
static mrb_value
rx_slow(mrb_state *mrb, mrb_value self, int n)
{
  struct RClass *c = mrb_class(mrb, self);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, slow_sym(n));
  if (MRB_METHOD_UNDEF_P(m)) {
    mrb_raisef(mrb, E_NOTIMP_ERROR, "%n: no Go definition", mrb->c->ci->mid);
  }
  mrb->c->ci->u.target_class = c;
  if (MRB_METHOD_FUNC_P(m)) return MRB_METHOD_FUNC(m)(mrb, self);
  return mrb_exec_irep(mrb, self, MRB_METHOD_PROC(m));
}

/* the one argument of a plain call, or FALSE */
static mrb_bool
one_arg(mrb_state *mrb, mrb_value *arg)
{
  mrb_callinfo *ci = mrb->c->ci;
  if (ci->kw || ci->blk || mrb_get_argc(mrb) != 1) return FALSE;
  *arg = mrb_get_argv(mrb)[0];
  return TRUE;
}

/* the pattern of a Regexp the native engine runs as it stands, or NULL */
static const mrb_regexp_pattern *
fast_pattern(mrb_state *mrb, mrb_value re)
{
  if (!mrb_data_p(re)) return NULL;
  mrb_value p = mrb_iv_get(mrb, re, MRB_SYM(__oruby_rx));
  if (!mrb_cptr_p(p)) return NULL;
  return (const mrb_regexp_pattern *)mrb_cptr(p);
}

/* a subject matched as is: ASCII only, or valid UTF-8 in no other encoding
   (1 and 2 of _orb_str_cr); *ascii tells which */
static mrb_bool
fast_subject(mrb_state *mrb, mrb_value s, mrb_bool *ascii)
{
  if (!mrb_string_p(s)) return FALSE;
  int cr = _orb_str_cr(mrb, s);
  if (cr != 1 && cr != 2) return FALSE;
  *ascii = cr == 1;
  return TRUE;
}

/* Matches pat in s from 0. 1 a match (caps filled, *ncaps its slots), 0
   none, -1 for the Go method to answer (a timeout or an engine limit). */
static int
fast_match(const mrb_regexp_pattern *pat, mrb_value s, int *caps, int *ncaps)
{
  if (orb_regexp_global_timeout) return -1;
  int size = pat->num_captures * 2;
  if (pat->keep_slot) size = pat->keep_slot + 2;
  int r = orb_regexp_match(orb_regexp_native, pat, RSTRING_PTR(s), (size_t)RSTRING_LEN(s), 0,
                           caps, size, FALSE, 0);
  if (r < 0) return -1;
  *ncaps = pat->num_captures * 2;
  return r > 0;
}

/* the pending match of re in s, the subject as it is now */
static mrb_value
pending(mrb_state *mrb, int kind, const mrb_regexp_pattern *pat, mrb_value re, mrb_value s,
        const int *caps, int ncaps)
{
  mrb_value ary = mrb_ary_new_capa(mrb, 3 + ncaps);
  mrb_value *p = RARRAY_PTR(ary);
  p[0] = mrb_fixnum_value(kind | (pat->num_named ? PENDING_NAMED : 0));
  p[1] = re;
  p[2] = mrb_frozen_p(mrb_basic_ptr(s)) ? s : mrb_str_dup(mrb, s);
  for (int i = 0; i < ncaps; i++) p[3 + i] = mrb_fixnum_value(caps[i]);
  ARY_SET_LEN(mrb_ary_ptr(ary), 3 + ncaps);
  return ary;
}

/* The MatchData of a pending match: no Go data yet (DATA_PTR NULL, which
   the Go gem fills in from the Array when it needs to); @regexp as the Go
   Regexp#=~ and #match set it. */
static mrb_value
wrap_pending(mrb_state *mrb, mrb_value ary)
{
  struct RClass *c = mrb_class_get_id(mrb, MRB_SYM(MatchData));
  mrb_value md = mrb_obj_value(mrb_data_object_alloc(mrb, c, NULL, NULL));
  mrb_iv_set(mrb, md, MRB_SYM(__oruby_md), ary);
  const mrb_value *p = RARRAY_PTR(ary);
  if ((mrb_fixnum(p[0]) & PENDING_KIND) == PENDING_RX_EQTILDE) {
    mrb_iv_set(mrb, md, MRB_IVSYM(regexp), p[1]);
  }
  return md;
}

/* the character index of byte offset off in s */
static mrb_int
char_index(mrb_value s, int off, mrb_bool ascii)
{
  if (ascii) return off;
  const unsigned char *p = (const unsigned char *)RSTRING_PTR(s);
  mrb_int n = 0;
  for (int i = 0; i < off; i++) {
    if ((p[i] & 0xc0) != 0x80) n++;
  }
  return n;
}

static mrb_value
match_p(mrb_state *mrb, mrb_value re, mrb_value s, mrb_value self, int n)
{
  mrb_bool ascii;
  const mrb_regexp_pattern *pat = fast_pattern(mrb, re);
  if (pat && fast_subject(mrb, s, &ascii)) {
    int caps[RE_MAX_CAPTURES * 2 + 2], ncaps;
    int r = fast_match(pat, s, caps, &ncaps);
    if (r >= 0) return mrb_bool_value(r);
  }
  return rx_slow(mrb, self, n);
}

/* =~ and ===: $~ is set, the answer is the start or true */
static mrb_value
match_set(mrb_state *mrb, mrb_value re, mrb_value s, mrb_value self, int n, int kind)
{
  mrb_bool ascii;
  const mrb_regexp_pattern *pat = fast_pattern(mrb, re);
  if (pat && fast_subject(mrb, s, &ascii)) {
    int caps[RE_MAX_CAPTURES * 2 + 2], ncaps;
    int r = fast_match(pat, s, caps, &ncaps);
    if (r == 0) {
      _orb_backref_store(mrb, mrb_nil_value());
      return kind == PENDING_RX_EQQ ? mrb_false_value() : mrb_nil_value();
    }
    if (r > 0) {
      _orb_backref_store(mrb, pending(mrb, kind, pat, re, s, caps, ncaps));
      if (kind == PENDING_RX_EQQ) return mrb_true_value();
      return mrb_fixnum_value(char_index(s, caps[0], ascii));
    }
  }
  return rx_slow(mrb, self, n);
}

/* Regexp#match, String#match: the MatchData, also $~ */
static mrb_value
match_md(mrb_state *mrb, mrb_value re, mrb_value s, mrb_value self, int n)
{
  mrb_bool ascii;
  const mrb_regexp_pattern *pat = fast_pattern(mrb, re);
  if (pat && fast_subject(mrb, s, &ascii)) {
    int caps[RE_MAX_CAPTURES * 2 + 2], ncaps;
    int r = fast_match(pat, s, caps, &ncaps);
    if (r == 0) {
      _orb_backref_store(mrb, mrb_nil_value());
      return mrb_nil_value();
    }
    if (r > 0) {
      mrb_value md = wrap_pending(mrb, pending(mrb, PENDING_RX_EQTILDE, pat, re, s, caps, ncaps));
      _orb_backref_store(mrb, md);
      return md;
    }
  }
  return rx_slow(mrb, self, n);
}

static mrb_value
rx_match_p(mrb_state *mrb, mrb_value self)
{
  mrb_value s;
  if (!one_arg(mrb, &s)) return rx_slow(mrb, self, RX_MATCH_P);
  return match_p(mrb, self, s, self, RX_MATCH_P);
}

static mrb_value
str_match_p(mrb_state *mrb, mrb_value self)
{
  mrb_value re;
  if (!one_arg(mrb, &re)) return rx_slow(mrb, self, STR_MATCH_P);
  return match_p(mrb, re, self, self, STR_MATCH_P);
}

static mrb_value
rx_eqtilde(mrb_state *mrb, mrb_value self)
{
  mrb_value s;
  if (!one_arg(mrb, &s)) return rx_slow(mrb, self, RX_EQTILDE);
  return match_set(mrb, self, s, self, RX_EQTILDE, PENDING_RX_EQTILDE);
}

static mrb_value
rx_eqq(mrb_state *mrb, mrb_value self)
{
  mrb_value s;
  if (!one_arg(mrb, &s)) return rx_slow(mrb, self, RX_EQQ);
  return match_set(mrb, self, s, self, RX_EQQ, PENDING_RX_EQQ);
}

static mrb_value
str_eqtilde(mrb_state *mrb, mrb_value self)
{
  mrb_value re;
  if (!one_arg(mrb, &re)) return rx_slow(mrb, self, STR_EQTILDE);
  return match_set(mrb, re, self, self, STR_EQTILDE, PENDING_STR_EQTILDE);
}

static mrb_value
rx_match(mrb_state *mrb, mrb_value self)
{
  mrb_value s;
  if (!one_arg(mrb, &s)) return rx_slow(mrb, self, RX_MATCH);
  return match_md(mrb, self, s, self, RX_MATCH);
}

/* String#match calls re.match, which may be another's (MRI's does too) */
static mrb_value
str_match(mrb_state *mrb, mrb_value self)
{
  mrb_value re;
  if (!one_arg(mrb, &re) || !mrb_data_p(re)) return rx_slow(mrb, self, STR_MATCH);
  struct RClass *c = mrb_class(mrb, re);
  mrb_method_t m = mrb_method_search_vm(mrb, &c, MRB_SYM(match));
  if (MRB_METHOD_UNDEF_P(m) || !MRB_METHOD_FUNC_P(m) || MRB_METHOD_FUNC(m) != rx_match) {
    return rx_slow(mrb, self, STR_MATCH);
  }
  return match_md(mrb, re, self, self, STR_MATCH);
}

/* the pending match of a MatchData made here whose strings are plain ones
   (a subject in the default encoding, the Go MatchData's UTF-8), or NULL;
   *len its slots */
static const mrb_value *
md_pending(mrb_state *mrb, mrb_value self, mrb_int *len)
{
  if (!mrb_data_p(self)) return NULL;
  mrb_value ary = mrb_iv_get(mrb, self, MRB_SYM(__oruby_md));
  if (!mrb_array_p(ary) || RARRAY_LEN(ary) < 5) return NULL;
  const mrb_value *p = RARRAY_PTR(ary);
  if (!mrb_string_p(p[2]) || RSTR_ENCODING(mrb_str_ptr(p[2])) != MRB_STR_ENCODING_DEFAULT) return NULL;
  *len = RARRAY_LEN(ary);
  return p;
}

static mrb_value
md_substr(mrb_state *mrb, mrb_value s, mrb_int b, mrb_int e)
{
  if (b < 0 || e < b || e > RSTRING_LEN(s)) return mrb_undef_value();
  return mrb_str_new(mrb, RSTRING_PTR(s) + b, e - b);
}

/* group i, nil, or undef for the Go method (an index from the end, out of
   range, or numbered among named groups) */
static mrb_value
md_group_at(mrb_state *mrb, mrb_value self, mrb_value idx)
{
  mrb_int len;
  const mrb_value *p = md_pending(mrb, self, &len);
  if (!p || !mrb_integer_p(idx)) return mrb_undef_value();
  mrb_int i = mrb_integer(idx);
  if (i < 0 || 3 + 2 * i + 1 >= len) return mrb_undef_value();
  if (i > 0 && (mrb_fixnum(p[0]) & PENDING_NAMED)) return mrb_undef_value();
  mrb_int b = mrb_fixnum(p[3 + 2 * i]), e = mrb_fixnum(p[3 + 2 * i + 1]);
  if (b < 0) return mrb_nil_value();
  return md_substr(mrb, p[2], b, e);
}

static mrb_value
md_aref(mrb_state *mrb, mrb_value self)
{
  mrb_value idx;
  if (one_arg(mrb, &idx)) {
    mrb_value v = md_group_at(mrb, self, idx);
    if (!mrb_undef_p(v)) return v;
  }
  return rx_slow(mrb, self, MD_AREF);
}

static mrb_value
md_group(mrb_state *mrb, mrb_value self)
{
  mrb_value idx;
  if (one_arg(mrb, &idx)) {
    mrb_value v = md_group_at(mrb, self, idx);
    if (!mrb_undef_p(v)) return v;
  }
  return rx_slow(mrb, self, MD_GROUP);
}

static mrb_value
md_pre_match(mrb_state *mrb, mrb_value self)
{
  mrb_int len;
  const mrb_value *p = md_pending(mrb, self, &len);
  if (p && mrb_get_argc(mrb) == 0) {
    mrb_value v = md_substr(mrb, p[2], 0, mrb_fixnum(p[3]));
    if (!mrb_undef_p(v)) return v;
  }
  return rx_slow(mrb, self, MD_PRE);
}

static mrb_value
md_post_match(mrb_state *mrb, mrb_value self)
{
  mrb_int len;
  const mrb_value *p = md_pending(mrb, self, &len);
  if (p && mrb_get_argc(mrb) == 0) {
    mrb_value v = md_substr(mrb, p[2], mrb_fixnum(p[4]), RSTRING_LEN(p[2]));
    if (!mrb_undef_p(v)) return v;
  }
  return rx_slow(mrb, self, MD_POST);
}

/* the C method in place of the Go one, which the Go gem has aliased as slow
   (so it stays reachable in this frame from rx_slow) */
static void
front(mrb_state *mrb, struct RClass *c, mrb_sym name, mrb_sym slow, mrb_func_t fn, mrb_aspec aspec)
{
  struct RClass *k = c;
  mrb_method_t m = mrb_method_search_vm(mrb, &k, slow);
  if (MRB_METHOD_UNDEF_P(m) || k != c) return;
  mrb_define_method_id(mrb, c, name, fn, aspec);
}

void
orb_regexp_fast_install(uintptr_t state)
{
  mrb_state *mrb = (mrb_state *)state;
  if (!orb_regexp_state()) return;
  struct RClass *rx = mrb_class_get_id(mrb, MRB_SYM(Regexp));
  struct RClass *str = mrb->string_class;
  struct RClass *md = mrb_class_get_id(mrb, MRB_SYM(MatchData));
  front(mrb, rx, MRB_SYM_Q(match), MRB_SYM(__oruby_rx_slow_match_p), rx_match_p, MRB_ARGS_ARG(1, 1));
  front(mrb, rx, MRB_OPSYM(match), MRB_SYM(__oruby_rx_slow_eqtilde), rx_eqtilde, MRB_ARGS_REQ(1));
  front(mrb, rx, MRB_OPSYM(eqq), MRB_SYM(__oruby_rx_slow_eqq), rx_eqq, MRB_ARGS_REQ(1));
  front(mrb, str, MRB_SYM_Q(match), MRB_SYM(__oruby_rx_slow_match_p), str_match_p, MRB_ARGS_ARG(1, 1));
  front(mrb, str, MRB_OPSYM(match), MRB_SYM(__oruby_rx_slow_eqtilde), str_eqtilde, MRB_ARGS_REQ(1));
  front(mrb, rx, MRB_SYM(match), MRB_SYM(__oruby_rx_slow_match), rx_match, MRB_ARGS_ARG(1, 1) | MRB_ARGS_BLOCK());
  front(mrb, str, MRB_SYM(match), MRB_SYM(__oruby_rx_slow_match), str_match, MRB_ARGS_ARG(1, 1) | MRB_ARGS_BLOCK());
  front(mrb, md, MRB_OPSYM(aref), MRB_SYM(__oruby_md_slow_aref), md_aref, MRB_ARGS_ARG(1, 1));
  front(mrb, md, MRB_SYM(__group), MRB_SYM(__oruby_md_slow_group), md_group, MRB_ARGS_REQ(1));
  front(mrb, md, MRB_SYM(pre_match), MRB_SYM(__oruby_md_slow_pre_match), md_pre_match, MRB_ARGS_NONE());
  front(mrb, md, MRB_SYM(__pre_match), MRB_SYM(__oruby_md_slow_pre_match), md_pre_match, MRB_ARGS_NONE());
  front(mrb, md, MRB_SYM(post_match), MRB_SYM(__oruby_md_slow_post_match), md_post_match, MRB_ARGS_NONE());
  front(mrb, md, MRB_SYM(__post_match), MRB_SYM(__oruby_md_slow_post_match), md_post_match, MRB_ARGS_NONE());
  _orb_backref_wrap = wrap_pending;
}
