/* ORuby C API: MRI's ruby/debug.h: TracePoint and the debug inspector */
#ifndef ORUBY_CAPI_DEBUG_H
#define ORUBY_CAPI_DEBUG_H 1
#include "ruby/ruby.h"

#ifdef __cplusplus
extern "C" {
#endif

/* rb_event_flag_t and RUBY_EVENT_*: ruby/ruby.h, as MRI has them */

VALUE rb_tracepoint_new(VALUE, rb_event_flag_t, void (*)(VALUE, void *), void *);
VALUE rb_tracepoint_enable(VALUE);
VALUE rb_tracepoint_disable(VALUE);
VALUE rb_tracepoint_enabled_p(VALUE);

typedef struct rb_debug_inspector_struct rb_debug_inspector_t;
typedef VALUE (*rb_debug_inspector_func_t)(const rb_debug_inspector_t *, void *);

VALUE rb_debug_inspector_open(rb_debug_inspector_func_t, void *);
VALUE rb_debug_inspector_backtrace_locations(const rb_debug_inspector_t *);
VALUE rb_debug_inspector_frame_self_get(const rb_debug_inspector_t *, long);
VALUE rb_debug_inspector_frame_class_get(const rb_debug_inspector_t *, long);
VALUE rb_debug_inspector_frame_binding_get(const rb_debug_inspector_t *, long);
VALUE rb_debug_inspector_frame_iseq_get(const rb_debug_inspector_t *, long);

#ifdef __cplusplus
}
#endif

#endif
