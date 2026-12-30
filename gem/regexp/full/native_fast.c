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
#include <mruby/hash.h>
#include <mruby/proc.h>
#include <mruby/presym.h>
#include <string.h>

mrb_value mrb_exec_irep(mrb_state *mrb, mrb_value self, const struct RProc *p);
int _orb_str_cr(mrb_state *mrb, mrb_value s);       /* go-mrb.c */
void _orb_backref_store(mrb_state *mrb, mrb_value v); /* go-mrb.c */
extern mrb_value (*_orb_backref_wrap)(mrb_state *mrb, mrb_value pending); /* go-mrb.c */

enum { RX_MATCH_P, RX_EQTILDE, RX_EQQ, RX_MATCH, STR_MATCH_P, STR_EQTILDE, STR_MATCH,
       MD_AREF, MD_GROUP, MD_PRE, MD_POST, STR_SUB, STR_GSUB, STR_SCAN, STR_SPLIT, RX_STARTS };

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
  case RX_STARTS:   return MRB_SYM(__oruby_rx_slow_starts);
  case STR_MATCH_P: return MRB_SYM(__oruby_rx_slow_match_p);
  case STR_EQTILDE: return MRB_SYM(__oruby_rx_slow_eqtilde);
  case STR_MATCH:   return MRB_SYM(__oruby_rx_slow_match);
  case MD_AREF:     return MRB_SYM(__oruby_md_slow_aref);
  case MD_GROUP:    return MRB_SYM(__oruby_md_slow_group);
  case MD_PRE:      return MRB_SYM(__oruby_md_slow_pre_match);
  case STR_SUB:     return MRB_SYM(__oruby_rx_slow_sub);
  case STR_GSUB:    return MRB_SYM(__oruby_rx_slow_gsub);
  case STR_SCAN:    return MRB_SYM(__oruby_rx_slow_scan);
  case STR_SPLIT:   return MRB_SYM(__oruby_rx_slow_split);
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

/* the pattern of a Regexp the native engine runs as it stands, or NULL.
   *ascii: for ASCII only subjects (a /n regexp, which warns about others):
   markNative sets the pointer's low bit */
static const mrb_regexp_pattern *
fast_pattern(mrb_state *mrb, mrb_value re, mrb_bool *ascii)
{
  if (!mrb_data_p(re)) return NULL;
  mrb_value p = mrb_iv_get(mrb, re, MRB_SYM(__oruby_rx));
  if (!mrb_cptr_p(p)) return NULL;
  uintptr_t at = (uintptr_t)mrb_cptr(p);
  *ascii = at & 1;
  return (const mrb_regexp_pattern *)(at & ~(uintptr_t)1);
}

static mrb_bool
bytes_ascii(const char *p, mrb_int n)
{
  for (mrb_int i = 0; i < n; i++) {
    if ((unsigned char)p[i] >= 0x80) return FALSE;
  }
  return TRUE;
}

#define ENC_BINARY 1

/* a BINARY String, not one of an encoding core_ext tags, with ASCII bytes
   only; the String remembers the answer */
static mrb_bool
binary_ascii(mrb_state *mrb, mrb_value v)
{
  struct RString *s = mrb_str_ptr(v);
  if (RSTR_ENCODING(s) != ENC_BINARY || mrb_iv_defined(mrb, v, MRB_SYM(__encoding))) return FALSE;
  if (RSTR_CODERANGE(s) == MRB_STR_CODERANGE_7BIT) return TRUE;
  if (!bytes_ascii(RSTR_PTR(s), RSTR_LEN(s))) return FALSE;
  RSTR_CODERANGE_SET(s, MRB_STR_CODERANGE_7BIT);
  return TRUE;
}

/* a subject matched as is: ASCII only (BINARY too), or valid UTF-8 in no
   other encoding (1 and 2 of _orb_str_cr); *ascii tells which */
static mrb_bool
fast_subject(mrb_state *mrb, mrb_value s, mrb_bool *ascii)
{
  if (!mrb_string_p(s)) return FALSE;
  int cr = _orb_str_cr(mrb, s);
  if (cr == 4) return *ascii = binary_ascii(mrb, s);
  if (cr != 1 && cr != 2) return FALSE;
  *ascii = cr == 1;
  return TRUE;
}

/* the pattern of re when it answers for the subject s, or NULL */
static const mrb_regexp_pattern *
fast_pair(mrb_state *mrb, mrb_value re, mrb_value s, mrb_bool *ascii)
{
  mrb_bool only_ascii;
  const mrb_regexp_pattern *pat = fast_pattern(mrb, re, &only_ascii);
  if (!pat || !fast_subject(mrb, s, ascii) || (only_ascii && !*ascii)) return NULL;
  return pat;
}

/* Matches pat in s from 0, or at 0 only (here). 1 a match (caps filled, *ncaps its slots), 0
   none, -1 for the Go method to answer (a timeout or an engine limit). */
static int
fast_match(const mrb_regexp_pattern *pat, mrb_value s, int *caps, int *ncaps, mrb_bool here)
{
  if (orb_regexp_global_timeout) return -1;
  int size = pat->num_captures * 2;
  if (pat->keep_slot) size = pat->keep_slot + 2;
  int r = orb_regexp_match(orb_regexp_native, pat, RSTRING_PTR(s), (size_t)RSTRING_LEN(s), 0,
                           caps, size, FALSE, 0, here);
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
  const mrb_regexp_pattern *pat = fast_pair(mrb, re, s, &ascii);
  if (pat) {
    int caps[RE_MAX_CAPTURES * 2 + 2], ncaps;
    int r = fast_match(pat, s, caps, &ncaps, FALSE);
    if (r >= 0) return mrb_bool_value(r);
  }
  return rx_slow(mrb, self, n);
}

/* =~ and ===: $~ is set, the answer is the start or true */
static mrb_value
match_set(mrb_state *mrb, mrb_value re, mrb_value s, mrb_value self, int n, int kind)
{
  mrb_bool ascii;
  const mrb_regexp_pattern *pat = fast_pair(mrb, re, s, &ascii);
  if (pat) {
    int caps[RE_MAX_CAPTURES * 2 + 2], ncaps;
    int r = fast_match(pat, s, caps, &ncaps, FALSE);
    if (r == 0) {
      _orb_backref_store(mrb, mrb_nil_value());
      return kind == PENDING_RX_EQQ ? mrb_false_value() : mrb_nil_value();
    }
    if (r > 0) {
      _orb_backref_store(mrb, pending(mrb, kind, pat, re, s, caps, ncaps));
      if (kind == PENDING_RX_EQQ) return mrb_true_value();
      /* with a \K, where the attempt began, as Onigmo's search answers
         (keep_apply() leaves it in the \K's pair) */
      return mrb_fixnum_value(char_index(s, caps[pat->keep_slot ? pat->keep_slot : 0], ascii));
    }
  }
  return rx_slow(mrb, self, n);
}

/* Regexp#match, String#match: the MatchData, also $~ */
static mrb_value
match_md(mrb_state *mrb, mrb_value re, mrb_value s, mrb_value self, int n)
{
  mrb_bool ascii;
  const mrb_regexp_pattern *pat = fast_pair(mrb, re, s, &ascii);
  if (pat) {
    int caps[RE_MAX_CAPTURES * 2 + 2], ncaps;
    int r = fast_match(pat, s, caps, &ncaps, FALSE);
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

/* Regexp#__starts?(str), String#start_with?'s: a match at 0, also $~ */
static mrb_value
rx_starts(mrb_state *mrb, mrb_value self)
{
  mrb_value s;
  mrb_bool ascii;
  if (!one_arg(mrb, &s)) return rx_slow(mrb, self, RX_STARTS);
  const mrb_regexp_pattern *pat = fast_pair(mrb, self, s, &ascii);
  if (pat) {
    int caps[RE_MAX_CAPTURES * 2 + 2], ncaps;
    int r = fast_match(pat, s, caps, &ncaps, TRUE);
    if (r >= 0) {
      _orb_backref_store(mrb, r ? pending(mrb, PENDING_RX_EQTILDE, pat, self, s, caps, ncaps) : mrb_nil_value());
      return mrb_bool_value(r);
    }
  }
  return rx_slow(mrb, self, RX_STARTS);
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
   (a subject in the default encoding, the Go MatchData's UTF-8, or BINARY),
   or NULL; *len its slots */
static const mrb_value *
md_pending(mrb_state *mrb, mrb_value self, mrb_int *len)
{
  if (!mrb_data_p(self)) return NULL;
  mrb_value ary = mrb_iv_get(mrb, self, MRB_SYM(__oruby_md));
  if (!mrb_array_p(ary) || RARRAY_LEN(ary) < 5) return NULL;
  const mrb_value *p = RARRAY_PTR(ary);
  if (!mrb_string_p(p[2])) return NULL;
  int enc = RSTR_ENCODING(mrb_str_ptr(p[2]));
  if (enc != MRB_STR_ENCODING_DEFAULT && enc != ENC_BINARY) return NULL;
  *len = RARRAY_LEN(ary);
  return p;
}

static mrb_value
md_substr(mrb_state *mrb, mrb_value s, mrb_int b, mrb_int e)
{
  if (b < 0 || e < b || e > RSTRING_LEN(s)) return mrb_undef_value();
  mrb_value sub = mrb_str_new(mrb, RSTRING_PTR(s) + b, e - b);
  if (RSTR_ENCODING(mrb_str_ptr(s)) == ENC_BINARY) RSTR_ENCODING_SET(mrb_str_ptr(sub), ENC_BINARY);
  return sub;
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

/* String#sub, #gsub, #scan and #split.

   As the Go methods (gem/regexp/string.go), which these answer for a
   marked regexp (or a String separator for split) and a UTF-8 subject,
   ASCII only or valid: the subject is matched as it is when the call
   begins (a frozen copy, which $~ shares), an empty match moves the
   search on by one character, and a replacement is a String template
   (\0-\9, \&, \`, \', \+ and \; a \k<name> goes to Go), a Hash looked up
   with the match or the block's value for it. A piece in an encoding of
   its own (not UTF-8 and not ASCII only) hands the pieces to the Go gem's
   Regexp.__oruby_join_pieces, which joins them as its encBuf does. What
   these do not answer goes to the Go method before anything observable
   happened; an engine limit after a block ran raises, as the Go method. */

/* a String taken as it is: mruby's default encoding (UTF-8), ASCII only or
   valid */
static mrb_bool
utf8_str(mrb_state *mrb, mrb_value s, mrb_bool *ascii)
{
  if (!mrb_string_p(s) || RSTR_ENCODING(mrb_str_ptr(s)) != MRB_STR_ENCODING_DEFAULT) return FALSE;
  int cr = _orb_str_cr(mrb, s);
  if (cr != 1 && cr != 2) return FALSE;
  if (ascii) *ascii = cr == 1;
  return TRUE;
}

/* a replacement piece joining a UTF-8 result as it is: in the default
   encoding, or ASCII only (encBuf.add's rule) */
static mrb_bool
piece_plain(mrb_value v)
{
  struct RString *s = mrb_str_ptr(v);
  return RSTR_ENCODING(s) == MRB_STR_ENCODING_DEFAULT || bytes_ascii(RSTR_PTR(s), RSTR_LEN(s));
}

/* the bytes of the character at p (UTF-8; 1 for a stray byte) */
static mrb_int
char_len(const char *p, const char *end)
{
  unsigned char c = (unsigned char)*p;
  mrb_int n = c < 0x80 ? 1 : (c & 0xe0) == 0xc0 ? 2 : (c & 0xf0) == 0xe0 ? 3 : (c & 0xf8) == 0xf0 ? 4 : 1;
  return n > end - p ? end - p : n;
}

/* the leftmost match at or after pos: 1 (caps filled), 0 none, -1 an
   engine limit */
static int
search(const mrb_regexp_pattern *pat, const char *p, mrb_int len, mrb_int pos, int *caps)
{
  int size = pat->keep_slot ? pat->keep_slot + 2 : pat->num_captures * 2;
  int r = orb_regexp_match(orb_regexp_native, pat, p, (size_t)len, pos, caps, size, FALSE, 0, FALSE);
  return r < 0 ? -1 : r > 0;
}

/* an engine limit once a block or a Hash has run: the Go method's error */
static void
raise_limit(mrb_state *mrb)
{
  struct RClass *rx = mrb_class_get_id(mrb, MRB_SYM(Regexp));
  struct RClass *e = E_RUNTIME_ERROR;
  if (mrb_const_defined_at(mrb, mrb_obj_value(rx), MRB_SYM(TimeoutError))) {
    e = mrb_class_get_under_id(mrb, rx, MRB_SYM(TimeoutError));
  }
  mrb_raise(mrb, e, "regexp match timeout: native engine limit exceeded");
}

/* the subject as matched: frozen, which $~ keeps */
static mrb_value
snapshot(mrb_state *mrb, mrb_value s)
{
  if (mrb_frozen_p(mrb_basic_ptr(s))) return s;
  return mrb_obj_freeze(mrb, mrb_str_dup(mrb, s));
}

/* the pending match of a String method in snap */
static mrb_value
pending_at(mrb_state *mrb, const mrb_regexp_pattern *pat, mrb_value re, mrb_value snap, const int *caps)
{
  int ncaps = pat->num_captures * 2;
  mrb_value ary = mrb_ary_new_capa(mrb, 3 + ncaps);
  mrb_value *p = RARRAY_PTR(ary);
  p[0] = mrb_fixnum_value(PENDING_STR_EQTILDE | (pat->num_named ? PENDING_NAMED : 0));
  p[1] = re;
  p[2] = snap;
  for (int i = 0; i < ncaps; i++) p[3 + i] = mrb_fixnum_value(caps[i]);
  ARY_SET_LEN(mrb_ary_ptr(ary), 3 + ncaps);
  return ary;
}

/* whether expand() covers template t: all of it but \k<name> */
static mrb_bool
template_ok(const char *t, mrb_int n)
{
  for (mrb_int i = 0; i + 1 < n; i++) {
    if (t[i] != '\\') continue;
    if (t[i + 1] == 'k' && i + 2 < n && t[i + 2] == '<') return FALSE;
    i++;
  }
  return TRUE;
}

/* template t for the match caps in s appended to dest (expandReplacement) */
static void
expand(mrb_state *mrb, mrb_value dest, const char *t, mrb_int tn, const char *s, mrb_int slen,
       const mrb_regexp_pattern *pat, const int *caps)
{
  int ngroups = pat->num_captures;
  mrb_int lit = 0;
  for (mrb_int i = 0; i + 1 < tn; i++) {
    if (t[i] != '\\') continue;
    char c = t[i + 1];
    mrb_int b = -1, e = -1;
    if (c >= '0' && c <= '9') {
      /* one digit; with named groups the numbered ones are not captures */
      int k = c - '0';
      if ((k == 0 || !pat->num_named) && k < ngroups && caps[2 * k] >= 0) {
        b = caps[2 * k];
        e = caps[2 * k + 1];
      }
    }
    else if (c == '&') { b = caps[0]; e = caps[1]; }
    else if (c == '`') { b = 0; e = caps[0]; }
    else if (c == '\'') { b = caps[1]; e = slen; }
    else if (c == '+') {
      for (int g = ngroups - 1; g > 0; g--) {
        if (caps[2 * g] >= 0) { b = caps[2 * g]; e = caps[2 * g + 1]; break; }
      }
    }
    else if (c != '\\') continue; /* the backslash stays, and what follows */
    mrb_str_cat(mrb, dest, t + lit, i - lit);
    if (c == '\\') mrb_str_cat(mrb, dest, "\\", 1);
    else if (b >= 0) mrb_str_cat(mrb, dest, s + b, e - b);
    i++;
    lit = i + 1;
  }
  mrb_str_cat(mrb, dest, t + lit, tn - lit);
}

/* a replacement piece added: to dest while every one is plain, then to
   *pieces (dest first) for Regexp.__oruby_join_pieces */
static void
add_piece(mrb_state *mrb, mrb_value dest, mrb_value *pieces, mrb_value piece)
{
  if (mrb_nil_p(*pieces)) {
    if (piece_plain(piece)) {
      mrb_str_cat_str(mrb, dest, piece);
      return;
    }
    *pieces = mrb_ary_new(mrb);
    mrb_ary_push(mrb, *pieces, dest);
  }
  mrb_ary_push(mrb, *pieces, piece);
}

/* a part of the subject added after the replacements went to *pieces */
static void
add_bytes(mrb_state *mrb, mrb_value dest, mrb_value pieces, const char *p, mrb_int n)
{
  if (n <= 0) return;
  if (mrb_nil_p(pieces)) mrb_str_cat(mrb, dest, p, n);
  else mrb_ary_push(mrb, pieces, mrb_str_new(mrb, p, n));
}

enum { REPL_STR, REPL_HASH, REPL_BLOCK };

static mrb_value
subst(mrb_state *mrb, mrb_value self, mrb_bool all, int n)
{
  mrb_callinfo *ci = mrb->c->ci;
  mrb_int argc = mrb_get_argc(mrb);
  if (ci->kw || orb_regexp_global_timeout) return rx_slow(mrb, self, n);
  const mrb_value *argv = mrb_get_argv(mrb);
  int mode;
  mrb_value repl = mrb_nil_value(), blk = mrb_nil_value();
  if (argc == 2 && !ci->blk) {
    repl = argv[1];
    if (mrb_hash_p(repl)) mode = REPL_HASH;
    else if (utf8_str(mrb, repl, NULL) && template_ok(RSTRING_PTR(repl), RSTRING_LEN(repl))) mode = REPL_STR;
    else return rx_slow(mrb, self, n);
  }
  else if (argc == 1 && ci->blk) {
    mode = REPL_BLOCK;
    blk = mrb_obj_value(ci->blk);
  }
  else return rx_slow(mrb, self, n);
  mrb_value re = argv[0];
  mrb_bool only_ascii, ascii;
  const mrb_regexp_pattern *pat = fast_pattern(mrb, re, &only_ascii);
  if (!pat || !utf8_str(mrb, self, &ascii) || (only_ascii && !ascii)) return rx_slow(mrb, self, n);

  mrb_value snap = snapshot(mrb, self);
  const char *p = RSTRING_PTR(snap);
  mrb_int len = RSTRING_LEN(snap), size = RSTRING_LEN(self);
  int caps[RE_MAX_CAPTURES * 2 + 2], last[RE_MAX_CAPTURES * 2 + 2];
  mrb_value dest = mrb_str_new_capa(mrb, len);
  mrb_value pieces = mrb_nil_value();
  mrb_bool any = FALSE, ran = FALSE;
  mrb_int pos = 0, copied = 0;
  int ai = mrb_gc_arena_save(mrb);
  while (pos <= len) {
    int r = search(pat, p, len, pos, caps);
    if (r < 0) {
      if (ran) raise_limit(mrb);
      return rx_slow(mrb, self, n);
    }
    if (r == 0) break;
    add_bytes(mrb, dest, pieces, p + copied, caps[0] - copied);
    if (mode == REPL_STR) {
      if (mrb_nil_p(pieces)) {
        expand(mrb, dest, RSTRING_PTR(repl), RSTRING_LEN(repl), p, len, pat, caps);
      }
      else {
        mrb_value t = mrb_str_new(mrb, NULL, 0);
        expand(mrb, t, RSTRING_PTR(repl), RSTRING_LEN(repl), p, len, pat, caps);
        mrb_ary_push(mrb, pieces, t);
      }
    }
    else {
      mrb_value m = mrb_str_new(mrb, p + caps[0], caps[1] - caps[0]);
      mrb_value v;
      ran = TRUE;
      if (mode == REPL_BLOCK) {
        _orb_backref_store(mrb, pending_at(mrb, pat, re, snap, caps));
        v = mrb_yield(mrb, blk, m);
        /* MRI's str_mod_check: the block may not resize self */
        if (RSTRING_LEN(self) != size) mrb_raise(mrb, E_RUNTIME_ERROR, "string modified");
      }
      else {
        v = mrb_funcall_id(mrb, repl, MRB_OPSYM(aref), 1, m);
      }
      if (!mrb_nil_p(v)) {
        if (!mrb_string_p(v)) v = mrb_obj_as_string(mrb, v);
        mrb_bool had = !mrb_nil_p(pieces);
        add_piece(mrb, dest, &pieces, v);
        /* the Array just made stays in the arena for the rest of the loop */
        if (!had && !mrb_nil_p(pieces)) ai = mrb_gc_arena_save(mrb);
      }
    }
    memcpy(last, caps, sizeof(int) * pat->num_captures * 2);
    any = TRUE;
    copied = caps[1];
    mrb_gc_arena_restore(mrb, ai);
    if (!all) break;
    if (caps[1] > caps[0]) pos = caps[1];
    else if (caps[1] >= len) break;
    else pos = caps[1] + char_len(p + caps[1], p + len);
  }
  add_bytes(mrb, dest, pieces, p + copied, len - copied);
  _orb_backref_store(mrb, any ? pending_at(mrb, pat, re, snap, last) : mrb_nil_value());
  if (!mrb_nil_p(pieces)) {
    mrb_value args[2] = {snap, pieces};
    return mrb_funcall_argv(mrb, mrb_obj_value(mrb_class_get_id(mrb, MRB_SYM(Regexp))),
                            MRB_SYM(__oruby_join_pieces), 2, args);
  }
  return dest;
}

static mrb_value
str_sub(mrb_state *mrb, mrb_value self)
{
  return subst(mrb, self, FALSE, STR_SUB);
}

static mrb_value
str_gsub(mrb_state *mrb, mrb_value self)
{
  return subst(mrb, self, TRUE, STR_GSUB);
}

static mrb_value
str_scan(mrb_state *mrb, mrb_value self)
{
  mrb_callinfo *ci = mrb->c->ci;
  if (ci->kw || mrb_get_argc(mrb) != 1 || orb_regexp_global_timeout) return rx_slow(mrb, self, STR_SCAN);
  mrb_value re = mrb_get_argv(mrb)[0];
  mrb_bool only_ascii, ascii;
  const mrb_regexp_pattern *pat = fast_pattern(mrb, re, &only_ascii);
  /* (with named groups the Go method numbers the captures) */
  if (!pat || pat->num_named || !utf8_str(mrb, self, &ascii) || (only_ascii && !ascii)) return rx_slow(mrb, self, STR_SCAN);
  mrb_value blk = ci->blk ? mrb_obj_value(ci->blk) : mrb_nil_value();

  mrb_value snap = snapshot(mrb, self);
  const char *p = RSTRING_PTR(snap);
  mrb_int len = RSTRING_LEN(snap);
  int ngroups = pat->num_captures;
  int caps[RE_MAX_CAPTURES * 2 + 2], last[RE_MAX_CAPTURES * 2 + 2];
  mrb_value ary = mrb_ary_new(mrb);
  mrb_bool any = FALSE;
  mrb_int pos = 0;
  int ai = mrb_gc_arena_save(mrb);
  while (pos <= len) {
    int r = search(pat, p, len, pos, caps);
    if (r < 0) {
      if (any && !mrb_nil_p(blk)) raise_limit(mrb);
      return rx_slow(mrb, self, STR_SCAN);
    }
    if (r == 0) break;
    mrb_value item;
    if (ngroups > 1) {
      item = mrb_ary_new_capa(mrb, ngroups - 1);
      for (int g = 1; g < ngroups; g++) {
        mrb_ary_push(mrb, item, caps[2 * g] < 0 ? mrb_nil_value()
                     : mrb_str_new(mrb, p + caps[2 * g], caps[2 * g + 1] - caps[2 * g]));
      }
    }
    else {
      item = mrb_str_new(mrb, p + caps[0], caps[1] - caps[0]);
    }
    if (mrb_nil_p(blk)) {
      mrb_ary_push(mrb, ary, item);
    }
    else {
      _orb_backref_store(mrb, pending_at(mrb, pat, re, snap, caps));
      mrb_yield(mrb, blk, item);
    }
    memcpy(last, caps, sizeof(int) * ngroups * 2);
    any = TRUE;
    mrb_gc_arena_restore(mrb, ai);
    if (caps[1] > caps[0]) pos = caps[1];
    else if (caps[1] >= len) break;
    else pos = caps[1] + char_len(p + caps[1], p + len);
  }
  _orb_backref_store(mrb, any ? pending_at(mrb, pat, re, snap, last) : mrb_nil_value());
  return mrb_nil_p(blk) ? ary : self;
}

/* the first t in p (memmem, which not every libc has) */
static const char *
find_bytes(const char *p, mrb_int n, const char *t, mrb_int tn)
{
  if (tn > n) return NULL;
  const char *last = p + n - tn;
  for (const char *q = p; q <= last; q++) {
    q = memchr(q, t[0], last - q + 1);
    if (!q) return NULL;
    if (memcmp(q, t, tn) == 0) return q;
  }
  return NULL;
}

/* split's pieces, as the Go method's push: with no limit (or 0) an empty
   piece waits for a non-empty one, so trailing ones are dropped. A piece of a
   BINARY String is BINARY. */
struct split_out {
  mrb_value ary;
  const char *p;
  mrb_bool keep, binary;
  mrb_int empty;
  int ai;
};

static void
split_push(mrb_state *mrb, struct split_out *o, mrb_int beg, mrb_int n)
{
  if (n == 0 && !o->keep) {
    o->empty++;
    return;
  }
  for (; o->empty >= 0; o->empty--) {
    mrb_value piece = o->empty > 0 ? mrb_str_new(mrb, NULL, 0) : mrb_str_new(mrb, o->p + beg, n);
    if (o->binary) RSTR_ENCODING_SET(mrb_str_ptr(piece), ENC_BINARY);
    mrb_ary_push(mrb, o->ary, piece);
  }
  o->empty = 0;
  mrb_gc_arena_restore(mrb, o->ai); /* (the Array holds them) */
}

static mrb_value
str_split(mrb_state *mrb, mrb_value self)
{
  mrb_callinfo *ci = mrb->c->ci;
  mrb_int argc = mrb_get_argc(mrb);
  mrb_bool ascii, only_ascii;
  mrb_bool binary = binary_ascii(mrb, self);
  if (ci->kw || ci->blk || argc > 2) return rx_slow(mrb, self, STR_SPLIT);
  if (binary) ascii = TRUE;
  else if (!utf8_str(mrb, self, &ascii)) return rx_slow(mrb, self, STR_SPLIT);
  /* left: the pieces still to split off, the rest being the last; negative
     no limit, but trailing empty pieces stay */
  mrb_int left = 0;
  if (argc == 2) {
    if (!mrb_integer_p(mrb_get_argv(mrb)[1])) return rx_slow(mrb, self, STR_SPLIT);
    left = mrb_integer(mrb_get_argv(mrb)[1]);
    if (left == 1 || left != (int)left) return rx_slow(mrb, self, STR_SPLIT);
    if (left > 0) left--;
  }
  const mrb_bool limited = left > 0, keep = left != 0;
  enum { AWK, STRING, REGEXP } mode = AWK;
  const mrb_regexp_pattern *pat = NULL;
  mrb_value sep = mrb_nil_value();
  if (argc == 0) {
    if (!mrb_nil_p(mrb_gv_get(mrb, mrb_intern_lit(mrb, "$;")))) return rx_slow(mrb, self, STR_SPLIT);
  }
  else {
    sep = mrb_get_argv(mrb)[0];
    if (mrb_string_p(sep)) {
      if (!(binary_ascii(mrb, sep) || (utf8_str(mrb, sep, &only_ascii) && (only_ascii || !binary))) || RSTRING_LEN(sep) == 0) return rx_slow(mrb, self, STR_SPLIT);
      if (!(RSTRING_LEN(sep) == 1 && RSTRING_PTR(sep)[0] == ' ')) mode = STRING;
    }
    else {
      pat = fast_pattern(mrb, sep, &only_ascii);
      if (!pat || (only_ascii && !ascii) || pat->num_named || orb_regexp_global_timeout) return rx_slow(mrb, self, STR_SPLIT);
      mode = REGEXP;
    }
  }

  const char *s = RSTRING_PTR(self);
  mrb_int len = RSTRING_LEN(self), beg = 0;
  struct split_out o = { mrb_ary_new(mrb), s, keep, binary, 0, 0 };
  o.ai = mrb_gc_arena_save(mrb);
  if (mode == AWK) {
    mrb_bool skip = TRUE;
    mrb_int end = 0;
    for (mrb_int i = 0; i < len;) {
      unsigned char c = (unsigned char)s[i];
      mrb_int n = c < 0x80 ? 1 : char_len(s + i, s + len);
      i += n;
      mrb_bool space = n == 1 && (c == ' ' || (c >= '\t' && c <= '\r'));
      if (skip) {
        if (space) beg = i;
        else {
          end = i;
          skip = FALSE;
          if (limited && left == 0) break;
        }
      }
      else if (space) {
        split_push(mrb, &o, beg, end - beg);
        skip = TRUE;
        beg = i;
        left--;
      }
      else end = i;
    }
  }
  else if (mode == STRING) {
    const char *t = RSTRING_PTR(sep);
    mrb_int tn = RSTRING_LEN(sep), i = 0;
    while (i < len) {
      const char *at = find_bytes(s + i, len - i, t, tn);
      if (!at) break;
      /* a match inside a character does not count */
      if (!ascii && ((unsigned char)*at & 0xc0) == 0x80) {
        i = at - s + 1;
        continue;
      }
      split_push(mrb, &o, beg, at - s - beg);
      i = at - s + tn;
      beg = i;
      if (limited && --left == 0) break;
    }
  }
  else {
    int caps[RE_MAX_CAPTURES * 2 + 2];
    int ngroups = pat->num_captures;
    mrb_int start = 0;
    mrb_bool last_null = FALSE;
    while (start <= len) {
      int r = search(pat, s, len, start, caps);
      if (r < 0) return rx_slow(mrb, self, STR_SPLIT);
      if (r == 0) break;
      if (start == caps[0] && caps[0] == caps[1]) {
        if (len == 0) break;
        if (last_null) {
          split_push(mrb, &o, beg, start - beg);
          beg = start;
        }
        else {
          start += start == len ? 1 : char_len(s + start, s + len);
          last_null = TRUE;
          continue;
        }
      }
      else {
        split_push(mrb, &o, beg, caps[0] - beg);
        beg = start = caps[1];
      }
      last_null = FALSE;
      for (int g = 1; g < ngroups; g++) {
        if (caps[2 * g] < 0) continue;
        split_push(mrb, &o, caps[2 * g], caps[2 * g + 1] - caps[2 * g]);
      }
      if (limited && --left == 0) break;
    }
  }
  if (len > 0 && (keep || len > beg)) split_push(mrb, &o, beg, len - beg);
  return o.ary;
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
  front(mrb, rx, MRB_SYM_Q(__starts), MRB_SYM(__oruby_rx_slow_starts), rx_starts, MRB_ARGS_REQ(1));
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
  front(mrb, str, MRB_SYM(sub), MRB_SYM(__oruby_rx_slow_sub), str_sub, MRB_ARGS_ARG(1, 1) | MRB_ARGS_BLOCK());
  front(mrb, str, MRB_SYM(gsub), MRB_SYM(__oruby_rx_slow_gsub), str_gsub, MRB_ARGS_ARG(1, 1) | MRB_ARGS_BLOCK());
  front(mrb, str, MRB_SYM(scan), MRB_SYM(__oruby_rx_slow_scan), str_scan, MRB_ARGS_REQ(1) | MRB_ARGS_BLOCK());
  front(mrb, str, MRB_SYM(split), MRB_SYM(__oruby_rx_slow_split), str_split, MRB_ARGS_OPT(2) | MRB_ARGS_BLOCK());
  _orb_backref_wrap = wrap_pending;
}
