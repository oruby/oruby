#include "re_internal.h"

#define ORB_RE_TIMEOUT (-4)
/* The private state native patterns live in, and the lock every compile,
   match and free holds: matching writes the pattern's workspace, and the C
   front ends (native_fast.c) match from any embedding state's thread. */
extern mrb_state *orb_regexp_native;
void orb_regexp_lock(void);
void orb_regexp_unlock(void);
mrb_state *orb_regexp_state(void);
void orb_regexp_free(mrb_regexp_pattern *pattern);
/* Regexp.timeout in nanoseconds, 0 for none: kept current by the Go gem */
extern volatile int64_t orb_regexp_global_timeout;
void orb_regexp_set_global_timeout(int64_t ns);
void orb_regexp_fast_install(uintptr_t mrb); /* an mrb_state*, from Go */
mrb_regexp_pattern *orb_regexp_compile(mrb_state *mrb, const char *source, size_t len,
                                      uint32_t flags, mrb_bool binary, char *msg, size_t msglen);
/* here: at pos only (mrb_re_exec_at) */
int orb_regexp_match(mrb_state *mrb, const mrb_regexp_pattern *pattern,
                     const char *subject, size_t len, mrb_int pos, int *captures, int size,
                     mrb_bool binary, uint64_t timeout_ns, mrb_bool here);
