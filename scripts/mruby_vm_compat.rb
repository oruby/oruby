# Build the compatibility changes from the vendored sources without changing
# the submodule. Fail the build when the owning upstream code has drifted.
module ORubyVMCompat
  def self.replace(source, before, after)
    index = source.index(before)
    unless index && !source.index(before, index + before.bytesize)
      raise "ORuby VM compatibility patch needs review near #{before.lines.first.strip}"
    end
    source[index, before.bytesize] = after
  end

  # the tables of the reference Ruby's Unicode version (scripts/gen_unicode.rb)
  # in place of mruby's. up: from the including file to ORuby's root, for one
  # that cgo compiles.
  def self.unicode_tables(source, *headers, up: "")
    headers.each do |h|
      replace(source, "#include \"#{h}\"", "#include \"#{up}scripts/unicode/#{h}\"")
    end
    source
  end

  def self.unicode_case(source) = unicode_tables(source, "unicase.h")

  def self.regexp_unicode(source) = unicode_tables(source, "re_ctype.h", "re_cased.h", up: "../../../../../")

  def self.missing_dispatch(source)
    replace(source, "mrb_bool super)\n{\n  mrb_sym missing = MRB_SYM(method_missing);",
      "mrb_bool super, uint8_t visibility)\n{\n  mrb_sym missing = MRB_SYM(method_missing);")
    replace(source, '    if (super) mrb_no_method_error_recv', <<~'C'.chomp.gsub(/^/, "    "))
      if (visibility) {
        mrb_no_method_error_recv(mrb, mid, recv, args, "%s method '%n' called for %T",
          visibility == ORUBY_MISSING_PRIVATE ? "private" : "protected", mid, recv);
      }
      if (super) mrb_no_method_error_recv
    C
    replace(source, "  ci->mid = missing;\n  return m;", "  ci->mid = missing;\n  ci->vis |= visibility;\n  return m;")
    replace(source, 'prepare_missing(mrb, ci, self, mid, FALSE)', 'prepare_missing(mrb, ci, self, mid, FALSE, 0)')
    replace(source, 'prepare_missing(mrb, ci, recv, mid, (insn == OP_SUPER))',
      'prepare_missing(mrb, ci, recv, mid, (insn == OP_SUPER), 0)')
    replace(source, <<~'C'.chomp.gsub(/^/, "              "), <<~'C'.chomp.gsub(/^/, "              "))
      mrb_value args = (ci->n == 15) ? regs[1] : mrb_ary_new_from_values(mrb, ci->n, regs+1);
      vis_error(mrb, mid, args, recv, priv);
    C
      m = prepare_missing(mrb, ci, recv, mid, FALSE, priv ? ORUBY_MISSING_PRIVATE : ORUBY_MISSING_PROTECTED);
    C
    replace(source, '      ci->u.target_class = (insn == OP_SUPER) ? CI_TARGET_CLASS(ci - 1)->super : mrb_class(mrb, recv);',
      <<~'C'.chomp.gsub(/^/, "      "))
      if (insn == OP_SUPER) {
        ci->u.target_class = CI_TARGET_CLASS(ci - 1)->super;
        if (mid == MRB_SYM(method_missing)) ci->vis |= ci[-1].vis & ORUBY_MISSING_VISIBILITY;
      }
      else {
        ci->u.target_class = mrb_class(mrb, recv);
      }
    C

    replace(source, <<~'C'.chomp, '')
      static mrb_noreturn void
      vis_error(mrb_state *mrb, mrb_sym mid, mrb_value args, mrb_value recv, mrb_bool priv)
      {
        mrb_no_method_error_recv(mrb, mid, recv, args, "%s method '%n' called for %T", (priv ? "private" : "protected"), mid, recv);
      }
    C
    replace(source, "  if (MRB_METHOD_UNDEF_P(m)) {\n    /* call `method_missing` in this frame:", <<~'C'.chomp.gsub(/^/, "  "))
      uint8_t visibility = 0;
      if (pub && !MRB_METHOD_UNDEF_P(m)) {
        if (m.flags & MRB_METHOD_PRIVATE_FL) visibility = ORUBY_MISSING_PRIVATE;
        else if (m.flags & MRB_METHOD_PROTECTED_FL) visibility = ORUBY_MISSING_PROTECTED;
      }
      if (MRB_METHOD_UNDEF_P(m) || visibility) {
        /* call `method_missing` in this frame:
    C
    replace(source, "    ci->mid = MRB_SYM(method_missing);\n    ci->u.target_class = c;\n    goto call;",
      "    ci->mid = MRB_SYM(method_missing);\n    ci->vis |= visibility;\n    ci->u.target_class = c;\n    goto call;")
    replace(source, <<~'C'.chomp.gsub(/^(?=.)/, "  "), '')
      if (pub) {
        mrb_bool priv = TRUE;
        if (m.flags & MRB_METHOD_PRIVATE_FL) {
        vis_err:;
          if (n == 15) {
            n = (int)(RARRAY_LEN(regs[0]) - 1);
            regs = RARRAY_PTR(regs[0]);
          }
          vis_error(mrb, name, mrb_ary_new_from_values(mrb, n, regs+1), self, priv);
        }
        else if (m.flags & MRB_METHOD_PROTECTED_FL) {
          /* `public_send` rejects protected methods unconditionally */
          priv = FALSE;
          goto vis_err;
        }
      }
    C
  end

  # send(obj): the name by #to_str, as every other name argument
  def self.send_name(source)
    replace(source, "    mrb_argnum_error(mrb, 0, 1, -1);\n  }\n  else if (n == 15) {\n    if (RARRAY_LEN(regs[0]) == 0) goto argnum_error;\n    name = mrb_obj_to_sym(mrb, RARRAY_PTR(regs[0])[0]);",
      "    mrb_raise(mrb, E_ARGUMENT_ERROR, \"no method name given\");\n  }\n  else if (n == 15) {\n    if (RARRAY_LEN(regs[0]) == 0) goto argnum_error;\n" \
      "    mrb_value nv = RARRAY_PTR(regs[0])[0];\n    oruby_name_arg(mrb, &nv);\n" \
      "    ci = mrb->c->ci;\n    regs = ci->stack+1;\n    name = mrb_obj_to_sym(mrb, nv);")
    replace(source, "  else {\n    name = mrb_obj_to_sym(mrb, regs[0]);",
      "  else {\n    if (!mrb_symbol_p(regs[0])) {\n      oruby_name_arg(mrb, &regs[0]);\n      ci = mrb->c->ci;\n      regs = ci->stack+1;\n    }\n" \
      "    name = mrb_obj_to_sym(mrb, regs[0]);")
    replace(source, "static mrb_value\nsend_method(", "void oruby_name_arg(mrb_state*, mrb_value*);\n\nstatic mrb_value\nsend_method(")
  end

  def self.vm(source)
    send_name(source)
    keyword_splats(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <mruby/debug.h>\n#include \"oruby-vm-compat.h\"")
    # An alias can now resolve to a compiled C-function proc. Resolve before
    # selecting the C or bytecode path in both C entry points.
    replace(source, "mrb_exec_irep(mrb_state *mrb, mrb_value self, const struct RProc *p)\n{\n  mrb_callinfo *ci = mrb->c->ci;\n",
      "mrb_exec_irep(mrb_state *mrb, mrb_value self, const struct RProc *p)\n{\n  mrb_callinfo *ci = mrb->c->ci;\n  MRB_PROC_RESOLVE_ALIAS(ci, p);\n")
    replace(source, <<~'C'.chomp.gsub(/^(?=.)/, "    "), <<~'C'.chomp.gsub(/^(?=.)/, "    "))
      ci->proc = MRB_METHOD_PROC_P(m) ? MRB_METHOD_PROC(m) : NULL;

      if (MRB_METHOD_CFUNC_P(m)) {
        mrb->exc = NULL;
        ci->stack[0] = self;
        if (ci->kw) {
          /* one that takes no keywords would not notice them */
          if (MRB_METHOD_FUNC_P(m)) {
            check_argument_count(mrb, ci, MRB_MT_ASPEC(m.flags));
          }
          else {
            cfunc_proc_check_args(mrb, ci, MRB_METHOD_PROC(m));
          }
        }
        val = MRB_METHOD_CFUNC(m)(mrb, self);
    C
      const struct RProc *proc = MRB_METHOD_PROC_P(m) ? MRB_METHOD_PROC(m) : NULL;
      if (proc) MRB_PROC_RESOLVE_ALIAS(ci, proc);
      ci->proc = proc;

      if (MRB_METHOD_FUNC_P(m) || (proc && MRB_PROC_CFUNC_P(proc))) {
        mrb->exc = NULL;
        ci->stack[0] = self;
        if (ci->kw) {
          /* one that takes no keywords would not notice them */
          if (MRB_METHOD_FUNC_P(m)) {
            check_argument_count(mrb, ci, MRB_MT_ASPEC(m.flags));
          }
          else {
            cfunc_proc_check_args(mrb, ci, proc);
          }
        }
        mrb_func_t func = proc ? MRB_PROC_CFUNC(proc) : MRB_METHOD_FUNC(m);
        val = func(mrb, self);
    C
    replace(source, "      /* handle alias */\n      MRB_PROC_RESOLVE_ALIAS(ci, ci->proc);\n      ci->cci = CINFO_SKIP;", "      ci->cci = CINFO_SKIP;")
    # Machine-stack guard where C enters the VM (mrb_funcall, yield,
    # mrb_vm_run): Ruby recursing through C methods (map, sort_by, a C
    # extension's rb_yield) raises SystemStackError before it runs off the
    # stack. Without MRB_USE_C_STACK_CHECK (which changes mrb_state's layout
    # for every cgo package) mruby checks nothing, and MRB_CALL_LEVEL_MAX,
    # its only bound, had to stay at 512 frames. A goroutine moves between OS
    # threads, so one stack address per state does not do: the floor is the
    # current thread's own, from pthread (GetCurrentThreadStackLimits on
    # Windows), cached per thread
    replace(source, "#else\n#define c_stack_check(mrb) ((void)0)\n#endif\n", <<~'C')
      #else
      #if defined(__APPLE__) || defined(__linux__) || defined(_WIN32)
      #if defined(_WIN32)
      /* kernel32 (Windows 8+), declared here: <windows.h> in vm.c clashes */
      __declspec(dllimport) void __stdcall GetCurrentThreadStackLimits(uintptr_t*, uintptr_t*);
      #else
      #include <pthread.h>
      #endif
      #if defined(__linux__)
      extern int pthread_getattr_np(pthread_t, pthread_attr_t*);
      #endif
      /* the headroom kept below the last check: the raise, Go callbacks and
         a compile (Prism, up to PRISM_DEPTH_MAXIMUM deep) run past it */
      #define ORB_C_STACK_HEADROOM (1024 * 1024)
      static _Thread_local uintptr_t orb_c_stack_floor_tls;
      /* nonzero while oruby's VM poll runs (go-signal.c): a thread handoff
         or a signal dispatch at an instruction near the floor runs in the
         headroom, a SystemStackError there would cut it off halfway */
      _Thread_local int orb_c_stack_relaxed;

      static uintptr_t
      orb_c_stack_floor(void)
      {
        uintptr_t lo = 0, size = 0;
      #if defined(_WIN32)
        uintptr_t hi = 0;
        GetCurrentThreadStackLimits(&lo, &hi);
        size = hi - lo;
      #elif defined(__APPLE__)
        pthread_t t = pthread_self();
        size = (uintptr_t)pthread_get_stacksize_np(t);
        lo = (uintptr_t)pthread_get_stackaddr_np(t) - size;
      #else
        pthread_attr_t a;
        void *addr;
        size_t sz;
        if (pthread_getattr_np(pthread_self(), &a) == 0) {
          if (pthread_attr_getstack(&a, &addr, &sz) == 0) { lo = (uintptr_t)addr; size = sz; }
          pthread_attr_destroy(&a);
        }
      #endif
        if (!lo || !size) return 1; /* unknown: no check */
        return lo + (size > 4 * ORB_C_STACK_HEADROOM ? ORB_C_STACK_HEADROOM : size / 4);
      }

      static inline void
      c_stack_check(mrb_state *mrb)
      {
        char here;
        uintptr_t floor = orb_c_stack_floor_tls;
        if (!floor) orb_c_stack_floor_tls = floor = orb_c_stack_floor();
        if ((uintptr_t)&here < floor && !orb_c_stack_relaxed) {
          mrb_exc_raise(mrb, mrb_obj_value(mrb->stack_err));
        }
      }
      #else
      #define c_stack_check(mrb) ((void)0)
      #endif
      #endif
    C
    # mrb_vm_run's own check comes after its caller pushed a CINFO_DIRECT
    # frame (yield_with_attr, mrb_funcall_with_block) and before mrb_vm_exec
    # sets its catch: a raise there unwinds the outer VM loop to that frame,
    # which takes it for a C boundary and jumps past the Ruby frames under it
    # (rescue and ensure never run). Its callers that nest check before they
    # push. (mruby's own fix, 01d0986c1, covers only a CINFO_SKIP frame: it
    # turns it into a CINFO_DIRECT one until mrb_vm_exec starts)
    replace(source, "  if (cci == CINFO_SKIP) c->ci->cci = CINFO_DIRECT;\n  c_stack_check(mrb);\n  if (stack_keep > nregs)",
      "  if (cci == CINFO_SKIP) c->ci->cci = CINFO_DIRECT;\n  if (stack_keep > nregs)")
    replace(source, '    cipush(mrb, mrb_ci_nregs(mrb->c->ci), CINFO_SKIP, mrb->object_class, NULL, NULL, 0, 0);', <<~'C'.chomp.gsub(/^/, "    "))
      /* A loaded file starts its own visibility scope, like the main file. */
      mrb_bool file_scope = !MRB_PROC_CFUNC_P(proc) && MRB_PROC_CREF_P(proc);
      struct RClass *target = file_scope ? MRB_PROC_TARGET_CLASS(proc) : mrb->object_class;
      mrb_callinfo *ci = cipush(mrb, mrb_ci_nregs(mrb->c->ci), CINFO_SKIP, target, NULL, NULL, 0, 0);
      if (file_scope) MRB_CI_SET_VISIBILITY(ci, MRB_METHOD_PRIVATE_FL >> 25);
    C
    # missing_dispatch is superseded upstream (3a70c718b + 1e7109451)
    replace(source, "static int\nvm_op_enter(", <<~'C'.chomp)
      static mrb_bool
      oruby_irep_uses_block(const mrb_irep *irep)
      {
        const mrb_code *end = irep->iseq + irep->ilen;
        for (const mrb_code *pc = irep->iseq; pc < end;) {
          struct mrb_insn_data insn = mrb_decode_insn(pc);
          if (insn.insn == OP_ENTER && MRB_ASPEC_BLOCK(insn.a)) return TRUE;
          if (insn.insn == OP_SUPER || insn.insn == OP_BLKPUSH || insn.insn == OP_ARGARY) return TRUE;
          if ((insn.insn == OP_BLOCK || insn.insn == OP_LAMBDA) && insn.b < irep->rlen &&
              oruby_irep_uses_block(irep->reps[insn.b])) return TRUE;
          pc = insn.next;
        }
        return FALSE;
      }

      static void
      oruby_warn_unused_block(mrb_state *mrb, mrb_callinfo *ci, const struct RProc *proc)
      {
        mrb_irep *irep = (mrb_irep*)proc->body.irep;
        if (!irep || !MRB_PROC_CREF_P(proc) || ci->mid == MRB_SYM(initialize) ||
            (irep->flags & (ORUBY_IREP_BLOCK_WARNED | MRB_IREP_NO_FREE))) return;
        const mrb_callinfo *caller = ci - 1;
        if (!caller->proc || MRB_PROC_CFUNC_P(caller->proc) || !caller->pc) return;
        const mrb_irep *from = caller->proc->body.irep;
        int32_t line, defined_line;
        const char *file, *defined_file;
        if (!mrb_debug_get_position(mrb, from, (uint32_t)(caller->pc - from->iseq - 1), &line, &file) || !file ||
            !mrb_debug_get_position(mrb, irep, 0, &defined_line, &defined_file) || !defined_file ||
            strncmp(file, "<internal:", 10) == 0 || strncmp(defined_file, "<internal:", 10) == 0 ||
            oruby_irep_uses_block(irep)) return;

        mrb_value kernel = mrb_obj_value(mrb->kernel_module);
        if (!mrb_respond_to(mrb, kernel, MRB_SYM(warn))) return;
        irep->flags |= ORUBY_IREP_BLOCK_WARNED;
        int arena = mrb_gc_arena_save(mrb);
        mrb_value message = mrb_format(mrb, "%s:%d: warning: the block passed to '%n' defined at %s:%d may be ignored",
                                       file, (int)line, ci->mid, defined_file, (int)defined_line);
        mrb_funcall_argv1(mrb, kernel, MRB_SYM(warn), message);
        mrb_gc_arena_restore(mrb, arena);
      }

      static int
      vm_op_enter(
    C
    replace(source, "          /* setup environment for calling method */\n          irep = p->body.irep;\n          stack_extend(mrb, (irep->nregs < 4) ? 4 : irep->nregs);\n          ci->pc = irep->iseq;", <<~'C'.chomp.gsub(/^/, "          "))
      /* setup environment for calling method */
      irep = p->body.irep;
      stack_extend(mrb, (irep->nregs < 4) ? 4 : irep->nregs);
      ci->pc = irep->iseq;
      if (mrb_unlikely(ci->blk && insn != OP_SUPER && mrb->kernel_module &&
                       (mrb->kernel_module->flags & ORUBY_KERNEL_UNUSED_BLOCK_WARNING))) {
        oruby_warn_unused_block(mrb, ci, p);
        ci = mrb->c->ci;
      }
    C
    replace(source, "    {\n      mrb_method_t m;\n\n      CHECK_VM_INTERRUPT(mrb);", <<~'C'.chomp.gsub(/^/, "    "))
      {
        mrb_method_t m;
        mrb_bool case_equal = mid == MRB_SYM(__oruby_case_equal);
        if (case_equal) mid = MRB_OPSYM(eqq);

        CHECK_VM_INTERRUPT(mrb);
    C
    replace(source, '        if (mrb_unlikely(m.flags & (MRB_METHOD_PRIVATE_FL | MRB_METHOD_PROTECTED_FL))) {',
      '        if (mrb_unlikely(m.flags & (MRB_METHOD_PRIVATE_FL | MRB_METHOD_PROTECTED_FL)) && !case_equal) {')
    replace(source, '    if (mrb_unlikely(argc < m1 + m2 || (r == 0 && argc > len))) {', <<~'C'.chomp.gsub(/^/, "    "))
      mrb_bool implicit = r && irep->lv && m1 + o < irep->nlocals - 1 &&
                         irep->lv[m1 + o] == MRB_SYM(__oruby_implicit_rest);
      if (mrb_unlikely(argc < m1 + m2 || ((!r || implicit) && argc > len - implicit))) {
    C
    replace(source, "    CASE(OP_DEBUG, BBB) {", <<~'C'.chomp.gsub(/^/, "    "))
      CASE(OP_DEBUG, BBB) {
        if (b == ORUBY_CHILLED_DEBUG_TAG && c <= 1 && mrb_string_p(regs[a])) {
          if (c && irep->debug_info) {
            const char *file;
            int32_t line;
            if (mrb_debug_get_position(mrb, irep, (uint32_t)(ci->pc - irep->iseq - 1), &line, &file) && file) {
              int arena = mrb_gc_arena_save(mrb);
              mrb_value origin = mrb_format(mrb, "%s:%d", file, (int)line);
              mrb_iv_set(mrb, regs[a], MRB_SYM(__oruby_frozen_origin), origin);
              mrb_gc_arena_restore(mrb, arena);
            }
          }
          mrb_basic_ptr(regs[a])->flags |= ORUBY_STRING_CHILLED;
          NEXT;
        }
    C
    replace(source, 'argc < 15 && MRB_PROC_STRICT_P(ci->proc)) {',
      'argc < 15 && !ci->kw && MRB_PROC_STRICT_P(ci->proc)) {')
    replace(source, 'argc+ci->kw != m1)) { /* count kdict too */', 'argc != m1)) {')
    # rest_value splat in OP_ARGARY is superseded upstream (116c80a38)
    replace(source, '      if (vm_op_argary(mrb, a, b) == VM_RAISE) goto L_RAISE;',
      "      if (vm_op_argary(mrb, a, b) == VM_RAISE) goto L_RAISE;\n      ci = mrb->c->ci;")
    # const_cache scoping is superseded upstream (7a4417255)

    replace(source, <<~'C'.chomp.gsub(/^/, "      "), <<~'C'.chomp.gsub(/^/, "      "))
      c = mrb_vm_define_class(mrb, base, super, id);
    C
      if (qualified && (mrb_class_p(base) || mrb_module_p(base) || mrb_sclass_p(base)) &&
          (mrb_const_flags(mrb, mrb_class_ptr(base), id) & MRB_CONST_PRIVATE)) {
        if (!mrb_nil_p(super) && !mrb_class_p(super)) {
          mrb_raisef(mrb, E_TYPE_ERROR, "superclass must be a Class (%T given)", super);
        }
        mrb_value value = mrb_vm_const_get_path(mrb, base, id);
        if (!mrb_class_p(value)) mrb_raisef(mrb, E_TYPE_ERROR, "%!v is not a class", value);
        c = mrb_class_ptr(value);
        if (!mrb_nil_p(super) && mrb_class_real(c->super) != mrb_class_ptr(super)) {
          mrb_raisef(mrb, E_TYPE_ERROR, "superclass mismatch for %v", value);
        }
      }
      else {
        c = mrb_vm_define_class(mrb, base, super, id);
      }
    C
    replace(source, "mrb_value super = regs[a+1];\n\n      if (mrb_nil_p(base))",
      "mrb_value super = regs[a+1];\n      mrb_bool qualified = !mrb_nil_p(base);\n\n      if (!qualified)")

    replace(source, <<~'C'.chomp.gsub(/^/, "      "), <<~'C'.chomp.gsub(/^/, "      "))
      cls = mrb_vm_define_module(mrb, base, id);
    C
      if (qualified && (mrb_class_p(base) || mrb_module_p(base) || mrb_sclass_p(base)) &&
          (mrb_const_flags(mrb, mrb_class_ptr(base), id) & MRB_CONST_PRIVATE)) {
        mrb_value value = mrb_vm_const_get_path(mrb, base, id);
        if (!mrb_module_p(value)) mrb_raisef(mrb, E_TYPE_ERROR, "%!v is not a module", value);
        cls = mrb_class_ptr(value);
      }
      else {
        cls = mrb_vm_define_module(mrb, base, id);
      }
    C
    replace(source, "mrb_value base = regs[a];\n\n      if (mrb_nil_p(base))",
      "mrb_value base = regs[a];\n      mrb_bool qualified = !mrb_nil_p(base);\n\n      if (!qualified)")

    replace(source, "static int\nvm_op_enter(mrb_state *mrb, uint32_t a)", <<~'C'.chomp)
      /* Only a positional splat may forward a marked keyword hash. */
      static void
      oruby_forward_keywords(mrb_state *mrb, mrb_callinfo *ci)
      {
        mrb_value args = regs[1];
        if (!(mrb_ary_ptr(args)->flags & ORUBY_ARRAY_SPLAT)) return;
        mrb_int len = RARRAY_LEN(args);
        if (len == 0) return;
        mrb_value last = RARRAY_PTR(args)[len - 1];
        if (!mrb_hash_p(last) || !mrb_test(mrb_iv_get(mrb, last, MRB_IVSYM(__ruby2_keywords)))) return;

        stack_extend(mrb, 4);
        regs[3] = ci->blk ? mrb_obj_value(ci->blk) : mrb_nil_value();
        regs[2] = mrb_hash_dup(mrb, last);
        regs[1] = mrb_ary_new_from_values(mrb, len - 1, RARRAY_PTR(args));
        ci->kw = TRUE;
      }

      static int
      vm_op_enter(mrb_state *mrb, uint32_t a)
    C
    replace(source, '    ARY_SET_LEN(rest, m1+len+m2);',
      "    ARY_SET_LEN(rest, m1+len+m2);\n    rest->flags |= ORUBY_ARRAY_SPLAT;")
    replace(source, <<~'C'.chomp.gsub(/^(?=.)/, "    "), <<~'C'.chomp.gsub(/^(?=.)/, "    "))
        }
        mrb_gc_arena_restore(mrb, ai);
        NEXT;
      }

      CASE(OP_ARYPUSH, BB) {
    C
        }
        mrb_ary_ptr(regs[a])->flags |= ORUBY_ARRAY_SPLAT;
        mrb_gc_arena_restore(mrb, ai);
        NEXT;
      }

      CASE(OP_ARYPUSH, BB) {
    C
    replace(source, '    if (!mrb_nil_p(kdict) && mrb_hash_p(kdict) && mrb_hash_size(mrb, kdict) > 0) {', <<~'C'.chomp.gsub(/^/, "    "))
      if (!mrb_nil_p(kdict) && mrb_hash_p(kdict) && mrb_hash_size(mrb, kdict) > 0) {
        if (irep->flags & ORUBY_IREP_RUBY2_KEYWORDS) {
          mrb_iv_set(mrb, kdict, MRB_IVSYM(__ruby2_keywords), mrb_true_value());
        }
    C
    replace(source, '      ci = cipush(mrb, a, CINFO_DIRECT, NULL, NULL, BLK_PTR(blk), 0, c);',
      "      ci = cipush(mrb, a, CINFO_DIRECT, NULL, NULL, BLK_PTR(blk), 0, c);\n" \
      "      if (c == CALL_MAXARGS) oruby_forward_keywords(mrb, ci);")
    replace(source, "      int r = vm_call_proc(mrb, p, b+1, &irep, ai, &pret);",
      "      mrb_int nargs = b+1;\n" \
      "      if (b == CALL_MAXARGS) {\n" \
      "        oruby_forward_keywords(mrb, ci);\n" \
      "        if (ci->kw) nargs = mrb_ci_bidx(ci);\n" \
      "      }\n" \
      "      int r = vm_call_proc(mrb, p, nargs, &irep, ai, &pret);")

    replace(source, '      mrb_value ret = mrb_obj_as_string_nomethod(mrb, regs[a+1]);', <<~'C'.chomp.gsub(/^/, "      "))
      mrb_value ret;
      #ifdef MRB_USE_REFINEMENTS
      if (mrb->refscopes_len && !mrb_string_p(regs[a+1]) && mrb_refined_mid_p(mrb, MRB_SYM(to_s)) &&
          mrb_vm_refinements(mrb, ci)) {
        /* The normal scalar conversion would skip the refined #to_s. */
        ret = mrb_nil_value();
      }
      else
      #endif
      ret = mrb_obj_as_string_nomethod(mrb, regs[a+1]);
    C
    svar_scope_frame(source)
    strcat_encoding_check(source)
    split_vm_exec(source)
  end

  # Decouple async polling (signals/timeouts/threads) from CODE_FETCH_HOOK
  # (so it runs at CHECK_VM_INTERRUPT sites: sends & jumps), and split
  # mrb_vm_exec into a clean unhooked direct-threaded loop + a hooked cold loop
  # used only when code_fetch_hook != NULL (TracePoint, line debugger, Inject).
  # In the hot loop, an inline asm barrier on `insn` stops Clang/LLVM from
  # tail-merging all ~115 opcode NEXTs into a single shared indirect branch.
  def self.split_vm_exec(source)
    replace(source, <<~'C'.chomp, <<~'C'.chomp)
      #define CHECK_VM_INTERRUPT(mrb) do { \
        if (mrb_unlikely((mrb)->vm_interrupt)) { \
          (mrb)->vm_interrupt = FALSE; \
          mrb_exc_set(mrb, mrb_exc_new_lit(mrb, E_RUNTIME_ERROR, "interrupted")); \
          goto L_RAISE; \
        } \
      } while (0)
    C
      #define CHECK_VM_INTERRUPT(mrb) do { \
        if (mrb_unlikely((mrb)->vm_interrupt)) { \
          (mrb)->vm_interrupt = FALSE; \
          mrb_exc_set(mrb, mrb_exc_new_lit(mrb, E_RUNTIME_ERROR, "interrupted")); \
          goto L_RAISE; \
        } \
        if (mrb_unlikely(__atomic_load_n(&((struct oruby_mrb_state*)(mrb))->vm_poll_pending, __ATOMIC_ACQUIRE))) { \
          __atomic_store_n(&((struct oruby_mrb_state*)(mrb))->vm_poll_pending, 0, __ATOMIC_RELAXED); \
          if (((struct oruby_mrb_state*)(mrb))->vm_poll_fn) { \
            ((struct oruby_mrb_state*)(mrb))->vm_poll_fn(mrb); \
            ci = (mrb)->c->ci; \
          } \
        } \
      } while (0)
    C

    sig = "MRB_FLATTEN MRB_API mrb_value\nmrb_vm_exec(mrb_state *mrb, const struct RProc *begin_proc, const mrb_code *iseq)\n"
    start_idx = source.index(sig)
    raise "ORubyVMCompat.split_vm_exec: cannot find mrb_vm_exec start" unless start_idx
    end_marker = "  MRB_END_EXC(&c_jmp);\n  /* not reached */\n  return mrb_nil_value();\n}\n"
    end_idx = source.index(end_marker, start_idx)
    raise "ORubyVMCompat.split_vm_exec: cannot find mrb_vm_exec end" unless end_idx
    end_pos = end_idx + end_marker.bytesize

    fn_text = source[start_idx...end_pos]
    hooked_fn = fn_text.sub(sig, "static mrb_value\nmrb_vm_exec_hooked(mrb_state *mrb, const struct RProc *begin_proc, const mrb_code *iseq)\n")

    hot_fn = fn_text.sub(sig,
      "MRB_FLATTEN static ORB_NOINLINE mrb_value\n" \
      "mrb_vm_exec_hot(mrb_state *mrb, const struct RProc *begin_proc, const mrb_code *iseq, struct oruby_vm_iter *iter)\n"
    )
    replace(hot_fn,
      "  const mrb_irep *irep = begin_proc->body.irep;\n",
      "  if (mrb_unlikely(mrb->code_fetch_hook != NULL && iter == NULL)) {\n" \
      "    return mrb_vm_exec_hooked(mrb, begin_proc, iseq);\n" \
      "  }\n" \
      "  const mrb_irep *irep = begin_proc->body.irep;\n"
    )
    replace(hot_fn,
      "  int ai = mrb_gc_arena_save(mrb);\n",
      "  int ai = mrb_gc_arena_save(mrb);\n  int base_ai = ai;\n"
    )
    # The other places the hot VM hands over to the hooked one: at a jump and
    # at a method's first instruction. Never at CHECK_VM_INTERRUPT, where
    # ci->pc is already past the jump or send that has not run yet: the hooked
    # VM would go on after it.
    %w[a b].each do |reg|
      n = 0
      hot_fn.gsub!(/^( *)REDUCE\(mrb\);\n *ci->pc \+= \(int16_t\)#{reg};\n/) { n += 1; "#{$&}#{$1}ORB_CHECK_HOOK_HANDOFF(mrb);\n" }
      raise "ORubyVMCompat.split_vm_exec: jumps" unless n == { "a" => 1, "b" => 3 }[reg]
    end
    replace(hot_fn, "          RETURN_IF_TASK_STOPPED(mrb);\n          JUMP;\n        }\n        else {\n          if (MRB_PROC_NOARG_P(p)",
      "          ORB_CHECK_HOOK_HANDOFF(mrb);\n" \
      "          RETURN_IF_TASK_STOPPED(mrb);\n          JUMP;\n        }\n        else {\n          if (MRB_PROC_NOARG_P(p)")
    replace(hot_fn, "      ci = cipop(mrb);\n      RETURN_IF_TASK_STOPPED(mrb);\n      JUMP;",
      "      ci = cipop(mrb);\n" \
      "      ORB_CHECK_HOOK_HANDOFF(mrb);\n" \
      "      RETURN_IF_TASK_STOPPED(mrb);\n      JUMP;")
    replace(hot_fn, <<~'C'.chomp.gsub(/^/, "          ").gsub(/^          $/, ""), <<~'C'.chomp.gsub(/^/, "          ").gsub(/^          $/, ""))
      if (f == mrb_attr_writer && ci->n == 1 &&
          mrb_type(recv) == MRB_TT_OBJECT && !mrb_obj_ptr(recv)->frozen &&
          mrb_symbol_p(name = MRB_PROC_ENV(p)->stack[0])) {
        mrb_value va = regs[1];
        mrb_obj_iv_set_force(mrb, mrb_obj_ptr(recv), mrb_symbol(name), va);
        mrb->c->ci--;       /* fresh frame: no env, no blk */
        ci = mrb->c->ci;
        regs[a] = va;
        NEXT;
      }
    C
      if (f == mrb_attr_writer && ci->n == 1 &&
          mrb_type(recv) == MRB_TT_OBJECT && !mrb_obj_ptr(recv)->frozen &&
          mrb_symbol_p(name = MRB_PROC_ENV(p)->stack[0])) {
        mrb_value va = regs[1];
        mrb_obj_iv_set_force(mrb, mrb_obj_ptr(recv), mrb_symbol(name), va);
        mrb->c->ci--;       /* fresh frame: no env, no blk */
        ci = mrb->c->ci;
        regs[a] = va;
        NEXT;
      }
      if (f == oruby_struct_ref_fn && ci->n == 0 &&
          mrb_type(recv) == MRB_TT_STRUCT &&
          mrb_fixnum_p(name = MRB_PROC_ENV(p)->stack[0])) {
        mrb_int si = mrb_integer(name);
        struct RArray *sa = mrb_ary_ptr(recv);
        mrb_value *sptr;
        mrb_int slen;
      #ifndef MRB_ARY_NO_EMBED
        if (ARY_EMBED_P(sa)) {
          slen = ARY_EMBED_LEN(sa);
          sptr = sa->as.ary;
        }
        else
      #endif
        {
          slen = sa->as.heap.len;
          sptr = sa->as.heap.ptr;
        }
        if (mrb_likely((mrb_uint)si < (mrb_uint)slen)) {
          mrb->c->ci--;
          ci = mrb->c->ci;
          regs[a] = sptr[si];
          NEXT;
        }
      }
      if (f == oruby_struct_set_fn && ci->n == 1 &&
          mrb_type(recv) == MRB_TT_STRUCT && !mrb_frozen_p(mrb_basic_ptr(recv)) &&
          mrb_fixnum_p(name = MRB_PROC_ENV(p)->stack[0])) {
        mrb_int si = mrb_integer(name);
        struct RArray *sa = mrb_ary_ptr(recv);
        if (mrb_likely(ARY_EMBED_P(sa) || !ARY_SHARED_P(sa))) {
          mrb_value *sptr;
          mrb_int slen;
      #ifndef MRB_ARY_NO_EMBED
          if (ARY_EMBED_P(sa)) {
            slen = ARY_EMBED_LEN(sa);
            sptr = sa->as.ary;
          }
          else
      #endif
          {
            slen = sa->as.heap.len;
            sptr = sa->as.heap.ptr;
          }
          if (mrb_likely((mrb_uint)si < (mrb_uint)slen)) {
            mrb_value va = regs[1];
            sptr[si] = va;
            mrb_field_write_barrier_value(mrb, (struct RBasic*)sa, va);
            mrb->c->ci--;
            ci = mrb->c->ci;
            regs[a] = va;
            NEXT;
          }
        }
      }
    C
    replace(hot_fn, <<~'C'.chomp.gsub(/^/, "      ").gsub(/^      $/, ""), <<~'C'.chomp.gsub(/^/, "      ").gsub(/^      $/, ""))
      acc = ci->cci;
      if (acc == CINFO_SKIP || acc == CINFO_DIRECT) {
        /* back to the C caller, whose handler takes a raise from cipop()
           (see L_RAISE) */
        mrb->jmp = prev_jmp;
        cipop(mrb);
        mrb_gc_arena_restore(mrb, ai);
        return retval;
      }
    C
      acc = ci->cci;
      if (acc == CINFO_SKIP || acc == CINFO_DIRECT) {
        if (mrb_unlikely(iter != NULL && ci == mrb->c->cibase + iter->cioff)) {
          if (mrb_likely(ci->u.target_class == iter->tc)) {
            if (iter->kind == ORB_ITER_ARY_EACH) {
              mrb_int next_i = iter->i + 1;
              if (next_i < RARRAY_LEN(iter->src)) {
                mrb_value *r = ci->stack;
                iter->i = next_i;
                r[0] = iter->self;
                if (iter->m1) r[1] = RARRAY_PTR(iter->src)[next_i];
                for (uint16_t k = 0; k < iter->clear_n; k++) SET_NIL_VALUE(r[iter->clear_from + k]);
                ci->vis = MRB_METHOD_PUBLIC_FL;
                if (mrb_unlikely(mrb->c->svars != NULL)) mrb->c->svars[iter->cioff] = NULL;
                mrb_gc_arena_restore(mrb, base_ai);
                ci->pc = iter->start_pc;
                if (mrb_unlikely((next_i & 63) == 0)) {
                  CHECK_VM_INTERRUPT(mrb);
                }
                ORB_CHECK_HOOK_HANDOFF(mrb);
                JUMP;
              }
              mrb->jmp = prev_jmp;
              cipop(mrb);
              mrb_gc_arena_restore(mrb, base_ai);
              return iter->src;
            }
            if (iter->kind == ORB_ITER_INT_TIMES) {
              mrb_int next_i = iter->i + 1;
              if (next_i < iter->last) {
                mrb_value *r = ci->stack;
                iter->i = next_i;
                r[0] = iter->self;
                if (iter->m1) r[1] = mrb_fixnum_value(next_i);
                for (uint16_t k = 0; k < iter->clear_n; k++) SET_NIL_VALUE(r[iter->clear_from + k]);
                ci->vis = MRB_METHOD_PUBLIC_FL;
                if (mrb_unlikely(mrb->c->svars != NULL)) mrb->c->svars[iter->cioff] = NULL;
                mrb_gc_arena_restore(mrb, base_ai);
                ci->pc = iter->start_pc;
                if (mrb_unlikely((next_i & 63) == 0)) {
                  CHECK_VM_INTERRUPT(mrb);
                }
                ORB_CHECK_HOOK_HANDOFF(mrb);
                JUMP;
              }
              mrb->jmp = prev_jmp;
              cipop(mrb);
              mrb_gc_arena_restore(mrb, base_ai);
              return iter->src;
            }
          }
          ci->pc = iter->start_pc;
          mrb_int step_r = oruby_vm_iter_step(mrb, iter, retval, base_ai, &ai);
          ci = mrb->c->ci;
          if (step_r < 0) goto L_RAISE;
          if (step_r > 0) {
            if (mrb_unlikely((++iter->poll_ctr & 63) == 0)) {
              CHECK_VM_INTERRUPT(mrb);
            }
            ci->pc = iter->start_pc;
            ORB_CHECK_HOOK_HANDOFF(mrb);
            JUMP;
          }
          mrb_value res = iter->result;
          if (!mrb_immediate_p(res)) mrb_gc_protect(mrb, res);
          mrb->jmp = prev_jmp;
          cipop(mrb);
          mrb_gc_arena_restore(mrb, base_ai);
          if (!mrb_immediate_p(res)) mrb_gc_protect(mrb, res);
          return res;
        }
        /* back to the C caller, whose handler takes a raise from cipop()
           (see L_RAISE) */
        mrb->jmp = prev_jmp;
        cipop(mrb);
        mrb_gc_arena_restore(mrb, base_ai);
        return retval;
      }
    C

    iter_helpers = <<~'C'
      #if defined(__clang__) || defined(__GNUC__)
      #define ORB_NOINLINE __attribute__((noinline))
      #else
      #define ORB_NOINLINE
      #endif
      mrb_func_t oruby_struct_ref_fn = NULL;
      mrb_func_t oruby_struct_set_fn = NULL;
      static mrb_bool
      oruby_iter_hash_next(mrb_state *mrb, struct oruby_vm_iter *iter, mrb_value *kp, mrb_value *vp)
      {
        mrb_int nkeys = RARRAY_LEN(iter->keys);
        while (iter->i < nkeys) {
          mrb_int idx = iter->i++;
          mrb_value k = RARRAY_PTR(iter->keys)[idx];
          uint32_t f = mrb_hash_ptr(iter->src)->flags;
          if ((f & (ORUBY_HASH_ITERATING | ORUBY_HASH_ITER_WRITTEN)) == ORUBY_HASH_ITERATING &&
              mrb_hash_size(mrb, iter->src) == nkeys) {
            *kp = k;
            *vp = RARRAY_PTR(iter->vals)[idx];
            return TRUE;
          }
          mrb_value v = mrb_undef_value();
          if (f & ORUBY_HASH_ITERATING) oruby_hash_iter_value(mrb, iter->src, iter->keys, idx, &iter->hcur, &v);
          else v = mrb_hash_fetch(mrb, iter->src, k, v);
          if (!mrb_undef_p(v)) {
            *kp = k;
            *vp = v;
            return TRUE;
          }
        }
        return FALSE;
      }

      static mrb_value
      oruby_iter_range_slice(mrb_state *mrb, struct oruby_vm_iter *iter)
      {
        uint64_t rem = (uint64_t)iter->last - (uint64_t)iter->cur + 1ULL;
        mrb_int chunk = rem < (uint64_t)iter->step_n ? (mrb_int)rem : iter->step_n;
        mrb_value ary = mrb_ary_new_capa(mrb, chunk);
        mrb_value *ptr = RARRAY_PTR(ary);
        mrb_int c = iter->cur;
        for (mrb_int j = 0; j < chunk; j++) {
          ptr[j] = mrb_fixnum_value(c + j);
        }
        ARY_SET_LEN(mrb_ary_ptr(ary), chunk);
        if (rem == (uint64_t)chunk) {
          iter->done = TRUE;
        }
        else {
          iter->cur = c + chunk;
        }
        return ary;
      }

      static inline void
      oruby_iter_prepare_frame(mrb_state *mrb, struct oruby_vm_iter *iter, mrb_callinfo *ci, mrb_value arg0, mrb_value arg1)
      {
        mrb_value *r = ci->stack;
        r[0] = iter->self;
        if (iter->m1 >= 1) r[1] = arg0;
        if (iter->m1 >= 2) r[2] = arg1;
        for (uint16_t k = 0; k < iter->clear_n; k++) {
          SET_NIL_VALUE(r[iter->clear_from + k]);
        }
        ci->vis = MRB_METHOD_PUBLIC_FL;
        if (mrb_unlikely(mrb->c->svars != NULL)) {
          mrb->c->svars[iter->cioff] = NULL;
        }
      }

      /* Array kinds: moves iter->i to the next element (step apart); FALSE at the end */
      static inline mrb_bool
      oruby_iter_ary_next(struct oruby_vm_iter *iter, mrb_bool first, mrb_int step)
      {
        mrb_int i = first ? iter->i : iter->i + step;
        if (i >= RARRAY_LEN(iter->src)) return FALSE;
        iter->i = i;
        return TRUE;
      }

      static inline mrb_value
      oruby_iter_ary_slice(mrb_state *mrb, struct oruby_vm_iter *iter)
      {
        mrb_int rem = RARRAY_LEN(iter->src) - iter->i;
        iter->count = rem < iter->step_n ? rem : iter->step_n;
        return mrb_ary_new_from_values(mrb, iter->count, RARRAY_PTR(iter->src) + iter->i);
      }

      static inline mrb_value
      oruby_iter_range_next(mrb_state *mrb, struct oruby_vm_iter *iter)
      {
        mrb_value v = mrb_int_value(mrb, iter->cur);
        if (iter->cur == iter->last) iter->done = TRUE;
        else iter->cur++;
        return v;
      }

      /* mrb_ary_push without the call where there is room, as in map's result */
      static inline void
      oruby_iter_push(mrb_state *mrb, mrb_value ary, mrb_value v)
      {
        struct RArray *a = mrb_ary_ptr(ary);
        mrb_int len = ARY_LEN(a);
        if (mrb_unlikely(ARY_SHARED_P(a) || mrb_frozen_p(a) || len >= ARY_CAPA(a))) {
          mrb_ary_push(mrb, ary, v);
          return;
        }
        ARY_PTR(a)[len] = v;
        ARY_SET_LEN(a, len + 1);
        mrb_field_write_barrier_value(mrb, (struct RBasic*)a, v);
      }

      /* each_cons, out of line: inside oruby_vm_iter_next it slowed the loops that
         do little else (map by 10%) */
      static ORB_NOINLINE mrb_bool
      oruby_iter_ary_cons(mrb_state *mrb, struct oruby_vm_iter *iter, mrb_bool first, mrb_value *arg0)
      {
        iter->result = iter->src;
        if (first) {
          if (RARRAY_LEN(iter->src) < iter->step_n) return FALSE;
          iter->out2 = oruby_iter_ary_slice(mrb, iter);
        }
        else { /* the elements read so far stay as they were read (out2) */
          if (iter->i + iter->step_n >= RARRAY_LEN(iter->src)) return FALSE;
          mrb_value *w = RARRAY_PTR(iter->out2), e = RARRAY_PTR(iter->src)[iter->i + iter->step_n];
          memmove(w, w + 1, sizeof(mrb_value) * (size_t)(iter->step_n - 1));
          w[iter->step_n - 1] = e;
          mrb_field_write_barrier_value(mrb, mrb_basic_ptr(iter->out2), e);
          iter->i++;
        }
        *arg0 = mrb_ary_new_from_values(mrb, iter->step_n, RARRAY_PTR(iter->out2));
        return TRUE;
      }

      /* Takes the block's value of the last call (none yet when first) and gives the
         arguments of the next one; FALSE when done, with iter->result set. The one
         place that knows the kinds: the start (oruby_vm_iter_run), each step in the
         VM (oruby_vm_iter_step) and the rest of a loop that a code_fetch_hook takes
         out of the hot VM (oruby_vm_iter_finish_handoff) all use it. */
      static inline mrb_bool
      oruby_vm_iter_next(mrb_state *mrb, struct oruby_vm_iter *iter, mrb_bool first, mrb_value retval, mrb_value *arg0, mrb_value *arg1)
      {
        switch (iter->kind) {
        case ORB_ITER_ARY_EACH:
          iter->result = iter->src;
          if (!oruby_iter_ary_next(iter, first, 1)) return FALSE;
          *arg0 = RARRAY_PTR(iter->src)[iter->i];
          return TRUE;
        case ORB_ITER_INT_TIMES:
          iter->result = iter->src;
          if (!first) iter->i++;
          if (iter->i >= iter->last) return FALSE;
          *arg0 = mrb_fixnum_value(iter->i);
          return TRUE;
        case ORB_ITER_INT_UPTO:
          iter->result = iter->src;
          if (first ? iter->cur > iter->last : iter->cur == iter->last) return FALSE;
          if (!first) iter->cur++;
          *arg0 = mrb_int_value(mrb, iter->cur);
          return TRUE;
        case ORB_ITER_INT_DOWNTO:
          iter->result = iter->src;
          if (first ? iter->cur < iter->last : iter->cur == iter->last) return FALSE;
          if (!first) iter->cur--;
          *arg0 = mrb_int_value(mrb, iter->cur);
          return TRUE;
        case ORB_ITER_ARY_MAP:
        case ORB_ITER_ARY_MAP_INDEX:
          if (!first) oruby_iter_push(mrb, iter->out, retval);
          iter->result = iter->out;
          if (!oruby_iter_ary_next(iter, first, 1)) return FALSE;
          *arg0 = RARRAY_PTR(iter->src)[iter->i];
          if (iter->kind == ORB_ITER_ARY_MAP_INDEX) *arg1 = mrb_int_value(mrb, iter->count + iter->i);
          return TRUE;
        case ORB_ITER_ARY_SLICE_MAP:
          if (!first) oruby_iter_push(mrb, iter->out, retval);
          iter->result = iter->out;
          if (!first && iter->count < iter->step_n) return FALSE; /* a short slice is the last */
          if (!oruby_iter_ary_next(iter, first, iter->step_n)) return FALSE;
          *arg0 = oruby_iter_ary_slice(mrb, iter);
          return TRUE;
        case ORB_ITER_ARY_FILTER:
        case ORB_ITER_RANGE_FILTER:
          if (!first) {
            mrb_bool ok = mrb_test(retval);
            if (iter->mode == 2) mrb_ary_push(mrb, ok ? iter->out : iter->out2, iter->cur_elem);
            else if (ok == (iter->mode == 0)) oruby_iter_push(mrb, iter->out, iter->cur_elem);
          }
          if (iter->kind == ORB_ITER_RANGE_FILTER ? iter->done : !oruby_iter_ary_next(iter, first, 1)) {
            iter->result = iter->mode == 2 ? mrb_assoc_new(mrb, iter->out, iter->out2) : iter->out;
            return FALSE;
          }
          *arg0 = iter->cur_elem = iter->kind == ORB_ITER_RANGE_FILTER ? oruby_iter_range_next(mrb, iter) : RARRAY_PTR(iter->src)[iter->i];
          return TRUE;
        case ORB_ITER_ARY_FIND:
        case ORB_ITER_RANGE_FIND:
          if (!first && mrb_test(retval)) {
            iter->result = iter->cur_elem;
            return FALSE;
          }
          iter->result = mrb_nil_value();
          if (iter->kind == ORB_ITER_RANGE_FIND ? iter->done : !oruby_iter_ary_next(iter, first, 1)) return FALSE;
          *arg0 = iter->cur_elem = iter->kind == ORB_ITER_RANGE_FIND ? oruby_iter_range_next(mrb, iter) : RARRAY_PTR(iter->src)[iter->i];
          return TRUE;
        case ORB_ITER_ARY_COUNT:
          if (!first && mrb_test(retval)) iter->count++;
          if (!oruby_iter_ary_next(iter, first, 1)) {
            iter->result = mrb_fixnum_value(iter->count);
            return FALSE;
          }
          *arg0 = RARRAY_PTR(iter->src)[iter->i];
          return TRUE;
        case ORB_ITER_ARY_QUANT:
        case ORB_ITER_RANGE_QUANT:
          if (!first && mrb_test(retval) == (iter->mode != 1)) { /* decided: any? true, all? and none? false */
            iter->result = mrb_bool_value(iter->mode == 0);
            return FALSE;
          }
          iter->result = mrb_bool_value(iter->mode != 0);
          if (iter->kind == ORB_ITER_RANGE_QUANT ? iter->done : !oruby_iter_ary_next(iter, first, 1)) return FALSE;
          *arg0 = iter->kind == ORB_ITER_RANGE_QUANT ? oruby_iter_range_next(mrb, iter) : RARRAY_PTR(iter->src)[iter->i];
          return TRUE;
        case ORB_ITER_ARY_EACH_INDEX:
          iter->result = iter->src;
          if (!oruby_iter_ary_next(iter, first, 1)) return FALSE;
          *arg0 = RARRAY_PTR(iter->src)[iter->i];
          *arg1 = mrb_int_value(mrb, iter->count + iter->i);
          return TRUE;
        case ORB_ITER_ARY_EACH_OBJ:
          iter->result = iter->out;
          if (!oruby_iter_ary_next(iter, first, 1)) return FALSE;
          *arg0 = RARRAY_PTR(iter->src)[iter->i];
          *arg1 = iter->out;
          return TRUE;
        case ORB_ITER_ARY_EACH_SLICE:
          iter->result = iter->src;
          if (!first && iter->count < iter->step_n) return FALSE; /* a short slice is the last */
          if (!oruby_iter_ary_next(iter, first, iter->step_n)) return FALSE;
          *arg0 = oruby_iter_ary_slice(mrb, iter);
          return TRUE;
        case ORB_ITER_ARY_EACH_CONS:
          return oruby_iter_ary_cons(mrb, iter, first, arg0);
        case ORB_ITER_ARY_INJECT:
          if (!first) iter->out = retval;
          iter->result = iter->out;
          if (!oruby_iter_ary_next(iter, first, 1)) return FALSE;
          *arg0 = iter->out;
          *arg1 = RARRAY_PTR(iter->src)[iter->i];
          return TRUE;
        case ORB_ITER_RANGE_MAP:
          if (!first) oruby_iter_push(mrb, iter->out, retval);
          iter->result = iter->out;
          if (iter->done) return FALSE;
          *arg0 = oruby_iter_range_next(mrb, iter);
          return TRUE;
        case ORB_ITER_RANGE_EACH_INDEX:
        case ORB_ITER_RANGE_MAP_INDEX:
          iter->result = iter->src;
          if (iter->kind == ORB_ITER_RANGE_MAP_INDEX) {
            if (!first) oruby_iter_push(mrb, iter->out, retval);
            iter->result = iter->out;
          }
          if (iter->done) return FALSE;
          if (!first) iter->i++;
          *arg0 = oruby_iter_range_next(mrb, iter);
          *arg1 = mrb_int_value(mrb, iter->count + iter->i);
          return TRUE;
        case ORB_ITER_RANGE_EACH_OBJ:
          iter->result = iter->out;
          if (iter->done) return FALSE;
          *arg0 = oruby_iter_range_next(mrb, iter);
          *arg1 = iter->out;
          return TRUE;
        case ORB_ITER_RANGE_EACH_SLICE:
        case ORB_ITER_RANGE_SLICE_MAP:
          iter->result = iter->src;
          if (iter->kind == ORB_ITER_RANGE_SLICE_MAP) {
            if (!first) oruby_iter_push(mrb, iter->out, retval);
            iter->result = iter->out;
          }
          if (iter->done) return FALSE;
          *arg0 = oruby_iter_range_slice(mrb, iter);
          return TRUE;
        case ORB_ITER_HASH_EACH: {
          mrb_value k, v;
          iter->result = iter->src;
          if (first) memset(&iter->hcur, 0, sizeof(iter->hcur));
          if (!oruby_iter_hash_next(mrb, iter, &k, &v)) return FALSE;
          switch (iter->mode) {
          case 0: *arg0 = mrb_assoc_new(mrb, k, v); break;
          case 1: *arg0 = k; *arg1 = v; break;
          case 2: *arg0 = k; break;
          default: *arg0 = v; break;
          }
          return TRUE;
        }
        case ORB_ITER_HASH_FILTER:
          if (!first) {
            if (mrb_test(retval) == (iter->mode == 0)) mrb_hash_set(mrb, iter->out, iter->cur_elem, iter->out2);
            iter->i++;
          }
          iter->result = iter->out;
          if (iter->i >= RARRAY_LEN(iter->keys)) return FALSE;
          *arg0 = iter->cur_elem = RARRAY_PTR(iter->keys)[iter->i];
          *arg1 = iter->out2 = RARRAY_PTR(iter->vals)[iter->i];
          return TRUE;
        default:
          iter->result = iter->src;
          return FALSE;
        }
      }

      /* What the kind still needs after the block's call, which the block can drop
         from its registers (it may assign to its parameters) */
      static inline void
      oruby_vm_iter_protect(mrb_state *mrb, struct oruby_vm_iter *iter)
      {
        switch (iter->kind) {
        case ORB_ITER_HASH_FILTER:
          if (!mrb_immediate_p(iter->out2)) mrb_gc_protect(mrb, iter->out2);
          /* fall through */
        case ORB_ITER_ARY_FILTER:
        case ORB_ITER_ARY_FIND:
          if (!mrb_immediate_p(iter->cur_elem)) mrb_gc_protect(mrb, iter->cur_elem);
          break;
        case ORB_ITER_ARY_INJECT:
          if (!mrb_immediate_p(iter->out)) mrb_gc_protect(mrb, iter->out);
          break;
        case ORB_ITER_ARY_EACH_CONS:
          mrb_gc_protect(mrb, iter->out2);
          break;
        }
      }

      static ORB_NOINLINE mrb_int
      oruby_vm_iter_step(mrb_state *mrb, struct oruby_vm_iter *iter, mrb_value retval, int base_ai, int *aip)
      {
        mrb_callinfo *ci = mrb->c->cibase + iter->cioff;
        if (mrb_unlikely(ci->u.target_class != iter->tc)) {
          struct REnv *env = CI_ENV(ci);
          if (env) {
            mrb_bool detached = mrb_env_detach(mrb, env, mrb_ci_svar(mrb->c, ci), TRUE);
            ci_env_set(ci, NULL);
            ci->u.target_class = iter->tc;
            if (!detached) {
              mrb_exc_set(mrb, mrb_obj_value(mrb->nomem_err));
              return -1;
            }
            ci = mrb->c->ci;
          }
          else {
            ci->u.target_class = iter->tc;
          }
        }

        mrb_value arg0 = mrb_nil_value(), arg1 = mrb_nil_value();
        if (!oruby_vm_iter_next(mrb, iter, FALSE, retval, &arg0, &arg1)) return 0;

        mrb_gc_arena_restore(mrb, base_ai);
        oruby_vm_iter_protect(mrb, iter);
        *aip = mrb_gc_arena_save(mrb);

        ci = mrb->c->cibase + iter->cioff;
        oruby_iter_prepare_frame(mrb, iter, ci, arg0, arg1);
        return 1;
      }
    C

    iter_api = <<~'C'
      MRB_FLATTEN MRB_API mrb_value
      mrb_vm_exec(mrb_state *mrb, const struct RProc *begin_proc, const mrb_code *iseq)
      {
        if (mrb_unlikely(mrb->code_fetch_hook != NULL)) {
          return mrb_vm_exec_hooked(mrb, begin_proc, iseq);
        }
        return mrb_vm_exec_hot(mrb, begin_proc, iseq, NULL);
      }

      static ORB_NOINLINE mrb_value
      oruby_vm_iter_finish_handoff(mrb_state *mrb, mrb_value blk, struct oruby_vm_iter *iter, mrb_value last_retval)
      {
        int ai = mrb_gc_arena_save(mrb);
        mrb_value retval = last_retval;
        for (;;) {
          mrb_value args[2] = {mrb_nil_value(), mrb_nil_value()};
          if (!oruby_vm_iter_next(mrb, iter, FALSE, retval, &args[0], &args[1])) return iter->result;
          mrb_gc_arena_restore(mrb, ai);
          oruby_vm_iter_protect(mrb, iter);
          retval = iter->yield_argc == 2 ? mrb_yield_argv(mrb, blk, 2, args) : mrb_yield(mrb, blk, args[0]);
        }
      }

      mrb_bool
      oruby_vm_iter_run(mrb_state *mrb, mrb_value blk, struct oruby_vm_iter *iter, mrb_value *result_out)
      {
        if (mrb_unlikely(mrb->code_fetch_hook != NULL || mrb->c != mrb->root_c || !mrb_proc_p(blk))) {
          return FALSE;
        }
        const struct RProc *p = mrb_proc_ptr(blk);
        if (mrb_unlikely(MRB_PROC_CFUNC_P(p) || MRB_PROC_ALIAS_P(p) || MRB_PROC_SCOPE_P(p))) {
          return FALSE;
        }
        const mrb_irep *irep = p->body.irep;
        if (mrb_unlikely(!irep || irep->ilen < 4 || irep->iseq[0] != OP_ENTER)) {
          return FALSE;
        }
        mrb_aspec aspec = (mrb_aspec)PEEK_W(irep->iseq + 1);
        /* Only required positional args (m1) allowed; reject opt, rest (including |x,|), post, key, kdict, block, noblock. */
        if (mrb_unlikely((aspec & ~(0x1fu << 18)) != 0)) {
          return FALSE;
        }
        int m1 = (int)MRB_ASPEC_REQ(aspec);
        if (MRB_PROC_STRICT_P(p)) {
          if (m1 != iter->yield_argc) return FALSE;
        }
        else {
          if (m1 > iter->yield_argc) return FALSE;
        }

        int call_ai = mrb_gc_arena_save(mrb);
        mrb_value arg0 = mrb_nil_value(), arg1 = mrb_nil_value();
        if (!oruby_vm_iter_next(mrb, iter, TRUE, mrb_nil_value(), &arg0, &arg1)) {
          mrb_value res = iter->result;
          mrb_gc_arena_restore(mrb, call_ai);
          if (!mrb_immediate_p(res)) mrb_gc_protect(mrb, res);
          *result_out = res;
          return TRUE;
        }

        struct mrb_context *c = mrb->c;
        mrb_callinfo *caller_ci = c->ci;
        mrb_int push_n = mrb_ci_nregs(caller_ci);
        struct RClass *tc = NULL;
        mrb_value bself = mrb_proc_get_self(mrb, p, &tc);
        mrb_sym mid = MRB_PROC_ENV_P(p) ? p->e.env->mid : caller_ci->mid;
        mrb_int nregs = irep->nregs;
        if (nregs < m1 + 2) nregs = m1 + 2;

        c_stack_check(mrb);
        mrb_callinfo *ci = cipush(mrb, push_n, CINFO_DIRECT, tc, p, NULL, mid, (uint16_t)m1);
        stack_extend(mrb, nregs);
        stack_clear(ci->stack, nregs);
        ci->stack[0] = bself;
        if (m1 >= 1) ci->stack[1] = arg0;
        if (m1 >= 2) ci->stack[2] = arg1;
        ci->n = (uint8_t)m1;
        ci->kw = 0;
        ci->given = (uint8_t)(iter->yield_argc + 1);
        ci->vis = MRB_METHOD_PUBLIC_FL;

        iter->self = bself;
        iter->tc = tc;
        iter->start_pc = irep->iseq + 4;
        iter->cioff = ci - c->cibase;
        iter->m1 = (uint8_t)m1;
        iter->clear_from = (uint16_t)(m1 + 1);
        iter->clear_n = (uint16_t)(irep->nlocals > m1 + 1 ? irep->nlocals - (m1 + 1) : 0);
        iter->handoff = FALSE;
        iter->poll_ctr = 0;

        oruby_vm_iter_protect(mrb, iter);

        ci->cci = CINFO_SKIP;
        mrb_value res = mrb_vm_exec_hot(mrb, p, iter->start_pc, iter);
        if (mrb_unlikely(iter->handoff)) {
          res = oruby_vm_iter_finish_handoff(mrb, blk, iter, res);
        }
        mrb_gc_arena_restore(mrb, call_ai);
        if (!mrb_immediate_p(res)) mrb_gc_protect(mrb, res);
        *result_out = res;
        return TRUE;
      }
    C

    replacement = <<~C
      #define ORB_CHECK_HOOK_HANDOFF(mrb) do { } while (0)
      #{hooked_fn}
      #undef ORB_CHECK_HOOK_HANDOFF
      #define ORB_CHECK_HOOK_HANDOFF(mrb) do { \\
        if (mrb_unlikely((mrb)->code_fetch_hook != NULL && (ci)->proc && !MRB_PROC_CFUNC_P((ci)->proc) && (ci)->pc)) { \\
          (mrb)->jmp = prev_jmp; \\
          mrb_value orb_hr_ = mrb_vm_exec_hooked((mrb), (ci)->proc, (ci)->pc); \\
          if (iter != NULL) { iter->handoff = TRUE; } \\
          mrb_gc_arena_restore((mrb), base_ai); \\
          if (!mrb_immediate_p(orb_hr_)) mrb_gc_protect((mrb), orb_hr_); \\
          return orb_hr_; \\
        } \\
      } while (0)
      #ifdef MRB_USE_DEBUG_HOOK
      #undef CODE_FETCH_HOOK
      #define CODE_FETCH_HOOK(mrb, irep, pc, regs) ((void)0)
      #endif
      #if !defined(MRB_USE_VM_SWITCH_DISPATCH) && (defined(__clang__) || defined(__GNUC__))
      #undef NEXT
      #define NEXT do { CALL_CODE_HOOKS(); __asm__ volatile("" : "+r"(insn)); goto *optable[insn]; } while (0)
      #endif
      #{iter_helpers}
      #define regs (ci->stack)
      #{hot_fn}
      #undef regs
      #{iter_api}
      #undef ORB_CHECK_HOOK_HANDOFF
      #define ORB_CHECK_HOOK_HANDOFF(mrb) do { } while (0)
    C
    source[start_idx...end_pos] = replacement
    # as MRI words it
    n = 0
    source.gsub!('"unexpected yield"') { n += 1; '"no block given (yield)"' }
    raise "ORubyVMCompat.split_vm_exec: yield's message" unless n == 2
  end

  # "#{a}#{b}": a BINARY and a UTF-8 string, both with other than ASCII, do
  # not combine (Encoding::CompatibilityError, as String#+); the bytes are
  # read only when the two flags differ
  # Float#divmod and #%: a zero remainder keeps the dividend's sign
  # ((-2.0).divmod(1.0) == [-2, -0.0]), as MRI's flodivmod
  def self.float_divmod(source)
    replace(source, "  if (div == 0) div = 0.0;\n  if (mod == 0) mod = 0.0;\n", "  if (div == 0) div = 0.0;\n")
  end

  # Integer/Float arithmetic with an operand that is no number and has no
  # #coerce fails as MRI's coerce_failed ("String can't be coerced into
  # Integer"), not with mruby's Float conversion error; <=> still answers nil,
  # and a Numeric of another kind still goes to its #to_f. Only reached once
  # the operand is known not to be a number mruby has.
  def self.numeric_coerce_failed(source)
    replace(source, "#define NUM_COERCE(mrb, x, y, op) do {\\\n", <<~'C')
      static void
      oruby_coerce_failed(mrb_state *mrb, mrb_value x, mrb_value y)
      {
        switch (mrb_type(y)) {
        case MRB_TT_INTEGER:
      #ifndef MRB_NO_FLOAT
        case MRB_TT_FLOAT:
      #endif
      #ifdef MRB_USE_BIGINT
        case MRB_TT_BIGINT:
      #endif
      #ifdef MRB_USE_RATIONAL
        case MRB_TT_RATIONAL:
      #endif
      #ifdef MRB_USE_COMPLEX
        case MRB_TT_COMPLEX:
      #endif
          return;
        default:
          break;
        }
        if (mrb_obj_is_kind_of(mrb, y, mrb_class_get_id(mrb, MRB_SYM(Numeric)))) return;
        if (mrb_nil_p(y) || mrb_true_p(y) || mrb_false_p(y) || mrb_symbol_p(y)) {
          mrb_raisef(mrb, E_TYPE_ERROR, "%!v can't be coerced into %C", y, mrb_obj_class(mrb, x));
        }
        mrb_raisef(mrb, E_TYPE_ERROR, "%C can't be coerced into %C", mrb_obj_class(mrb, y), mrb_obj_class(mrb, x));
      }
      #define NUM_COERCE(mrb, x, y, op) do {\
    C
    replace(source, "    if (!mrb_undef_p(coerced_)) return coerced_;\\\n  }\\\n} while (0)",
      "    if (!mrb_undef_p(coerced_)) return coerced_;\\\n" \
      "    if ((op) != MRB_OPSYM(cmp)) oruby_coerce_failed(mrb, x, operand_);\\\n  }\\\n} while (0)")
  end

  # A <=> written in Ruby may answer a Float, a big Integer or anything that
  # compares with 0 (MRI's rb_cmpint): mrb_cmp took all but an Integer for
  # "cannot be compared", so Array#sort and Range raised
  def self.cmp_sign(source)
    replace(source, "    if (mrb_nil_p(v) || !mrb_integer_p(v))\n      return -2;\n", <<~'C'.gsub(/^(?=.)/, "    "))
      if (mrb_nil_p(v)) return -2;
      if (!mrb_integer_p(v)) {
        int ai = mrb_gc_arena_save(mrb);
        mrb_gc_protect(mrb, v);
        mrb_int sign = mrb_test(mrb_funcall_argv1(mrb, v, MRB_OPSYM(gt), mrb_fixnum_value(0))) ? 1 :
                       mrb_test(mrb_funcall_argv1(mrb, v, MRB_OPSYM(lt), mrb_fixnum_value(0))) ? -1 : 0;
        mrb_gc_arena_restore(mrb, ai);
        return sign;
      }
    C
  end

  def self.numeric(source)
    float_divmod(source)
    cmp_sign(source)
    numeric_coerce_failed(source)
    # Integer#to_s(obj): the radix by #to_int
    replace(source, "    base = mrb_as_int(mrb, mrb_get_arg1(mrb));\n  }\n  else {\n    base = 10;", <<~'C'.chomp.gsub(/^/, "    "))
      extern mrb_value oruby_check_funcall(mrb_state*, mrb_value, mrb_sym, mrb_int, const mrb_value*);
      mrb_value radix = mrb_get_arg1(mrb);
      if (!mrb_immediate_p(radix) && !mrb_float_p(radix) && !mrb_string_p(radix)) {
        mrb_value r = oruby_check_funcall(mrb, radix, MRB_SYM(to_int), 0, NULL);
        if (!mrb_undef_p(r)) radix = r;
      }
      base = mrb_as_int(mrb, radix);
      }
      else {
      base = 10;
    C
  end

  # Every walk over a Hash starts behind the entries deleted at the front.
  # mruby's ht_shift keeps their number in the first slot, once deleted, for
  # itself (f5ae98766; entry_delete writes 0 there); H_EACH uses and updates
  # it too, or `h.delete(k)` with `h.first` in a loop (an LRU cache) costs the
  # square of the size.
  def self.hash_front(source)
    replace(source, "#define H_EACH(h, entry_var) ", "static hash_entry *oruby_ea_front(hash_entry *ea, uint32_t capa);\n\n#define H_EACH(h, entry_var) ")
    replace(source, "    for (hash_entry *entry_var = (h_ar_p(h) ? ar_ea(h) : ht_ea(h)),           \\\n" \
                    "                    *ea_end__ = entry_var +                                   \\\n",
      "    for (hash_entry *entry_var = oruby_ea_front((h_ar_p(h) ? ar_ea(h) : ht_ea(h)), \\\n" \
      "                      (h_ar_p(h) ? ar_ea_capa(h) : ht_ea_capa(h))),           \\\n" \
      "                    *ea_end__ = (h_ar_p(h) ? ar_ea(h) : ht_ea(h)) +           \\\n")
    replace(source, "static uint32_t\nea_next_capa_for(", <<~'C'.chomp)
      static hash_entry*
      oruby_ea_front(hash_entry *ea, uint32_t capa)
      {
        if (!entry_deleted_p(ea)) return ea;
        uint32_t n = U32(mrb_fixnum(ea->val));
        hash_entry *e = entry_skip_deleted_bounded(ea + n, ea + capa);
        if (e < ea + capa && U32(e - ea) != n) ea->val = mrb_fixnum_value((mrb_int)(e - ea));
        return e;
      }

      static uint32_t
      ea_next_capa_for(
    C
    source << <<~'C'

      /* the first pair; FALSE: h is empty */
      mrb_bool
      oruby_hash_first(mrb_state *mrb, mrb_value hash, mrb_value *key, mrb_value *val)
      {
        struct RHash *h = mrb_hash_ptr(hash);
        H_EACH(h, entry) {
          *key = entry->key;
          *val = entry->val;
          return TRUE;
        }
        return FALSE;
      }
    C
  end

  # `s[i] = "x"` on ASCII text with ASCII leaves ASCII: known, so that the
  # next index into it need not read the whole String again
  def self.string_splice(source)
    # MRI's wording
    source.gsub!("illegal radix %i", "invalid radix %i") || raise("no radix error")
    # String#inspect escapes characters that aren't printable
    replace(source, "static mrb_value\nstr_escape(", <<~'C'.chomp)
      #include "scripts/unicode/print.h"

      mrb_bool
      oruby_uni_printable(uint32_t cp)
      {
        size_t lo = 0, hi = sizeof(uni_print_runs) / sizeof(uni_print_runs[0]);
        while (lo < hi) {
          size_t mid = lo + (hi - lo) / 2;
          if (uni_print_runs[mid] <= cp) lo = mid + 1;
          else hi = mid;
        }
        return lo & 1;
      }

      static mrb_value
      str_escape(
    C
    replace(source, "      if (clen > 1) {\n        mrb_str_cat(mrb, result, p, clen);\n", <<~'C'.gsub(/^/, "      "))
      if (clen > 1) {
        uint32_t cp = mrb_utf8_decode(p, pend, &clen);
        if (!oruby_uni_printable(cp)) {
          char esc[16];
          int n = snprintf(esc, sizeof(esc), cp > 0xffff ? "\\u{%X}" : "\\u%04X", (unsigned)cp);
          mrb_str_cat(mrb, result, esc, n);
          p += clen-1;
          continue;
        }
        mrb_str_cat(mrb, result, p, clen);
    C
    replace(source, "  mrb_str_modify(mrb, str);\n\n  if (len < newlen) {\n", <<~'C')
        mrb_bool ascii = RSTR_CODERANGE(str) == MRB_STR_CODERANGE_7BIT &&
                         (mrb_nil_p(rep) || str_ascii_p(mrb_str_ptr(rep)));
        mrb_str_modify(mrb, str);

        if (len < newlen) {
    C
    replace(source, "  strp[newlen] = '\\0';\n\n  if (len - newlen >= shrink_threshold) {\n", <<~'C')
        strp[newlen] = '\0';
        if (ascii) RSTR_CODERANGE_SET(str, MRB_STR_CODERANGE_7BIT);

        if (len - newlen >= shrink_threshold) {
    C
  end

  # Adding a key to a Hash that a block is iterating over raises, as MRI's
  # iter_lev check does: go-fast.c sets ORUBY_HASH_ITERATING around Hash#each
  # and the Enumerable methods over it. A Hash without the flag pays one bit
  # test per store; one with it stores into the entry the key has, and sets
  # ORUBY_HASH_ITER_WRITTEN (the iteration's value snapshot is stale then).
  # hash.c has its own pipeline (mruby_hash_keys.rb), which calls this.
  def self.hash_iteration(source)
    replace(source, "#include <mruby/internal.h>\n", "#include <mruby/internal.h>\n#include \"oruby-vm-compat.h\"\n")
    replace(source, "MRB_API void\nmrb_hash_set(mrb_state *mrb, mrb_value hash, mrb_value key, mrb_value val)\n{\n  hash_modify(mrb, hash);\n",
      <<~'C')
      static hash_entry*
      oruby_hash_find(mrb_state *mrb, struct RHash *h, mrb_value key)
      {
        if (h_ar_p(h)) return ea_get_by_key(mrb, ar_ea(h), ar_ea_capa(h), ar_size(h), key, h);
        if (!ht_size(h)) return NULL;
        if (ht_needs_mixed_lookup(h, key)) return ea_get_by_key(mrb, ht_ea(h), ht_ea_capa(h), ht_size(h), key, h);
        IB_FIND_BY_KEY(mrb, h, key, it) {
          return ib_it_entry(it);
        }
        return NULL;
      }

      /* a store during an iteration: only to a key it has, whose entry stays
         where it is (h_set might move entries), with one lookup */
      static void
      oruby_hash_iter_store(mrb_state *mrb, struct RHash *h, mrb_value key, mrb_value val)
      {
        hash_entry *e = oruby_hash_find(mrb, h, key);
        if (!e) mrb_raise(mrb, E_RUNTIME_ERROR, "can't add a new key into hash during iteration");
        e->val = val;
        h->flags |= ORUBY_HASH_ITER_WRITTEN;
      }

      /* The value now of keys[i], keys being those h had when its iteration
         began; FALSE when it was deleted. It walks the entries beside the keys,
         as neither is reordered while h is ORUBY_HASH_ITERATING, instead of
         looking the key up: MRI does not call its #hash either. */
      mrb_bool
      oruby_hash_iter_value(mrb_state *mrb, mrb_value hash, mrb_value keys, mrb_int i, struct oruby_hash_cursor *cur, mrb_value *valp)
      {
        struct RHash *h = mrb_hash_ptr(hash);
        hash_entry *ea = h_ar_p(h) ? ar_ea(h) : ht_ea(h);
        uint32_t used = h_ar_p(h) ? ar_ea_n_used(h) : ht_ea_n_used(h);
        if (cur->ea != ea || cur->used != used) {
          cur->ea = ea;
          cur->used = used;
          cur->entry = 0;
          cur->key = 0;
        }
        for (; cur->entry < used; cur->entry++) {
          hash_entry *e = ea + cur->entry;
          if (entry_deleted_p(e)) continue;
          while (cur->key < RARRAY_LEN(keys) && RARRAY_PTR(keys)[cur->key].w != e->key.w) cur->key++;
          if (cur->key < i) continue;
          if (cur->key > i) return FALSE;
          *valp = e->val;
          return TRUE;
        }
        return FALSE;
      }

      /* a cursor over hash as it is, put at entry and key */
      void
      oruby_hash_cursor_at(mrb_value hash, struct oruby_hash_cursor *cur, uint32_t entry, mrb_int key)
      {
        struct RHash *h = mrb_hash_ptr(hash);
        cur->ea = h_ar_p(h) ? ar_ea(h) : ht_ea(h);
        cur->used = h_ar_p(h) ? ar_ea_n_used(h) : ht_ea_n_used(h);
        cur->entry = entry;
        cur->key = key;
      }

      MRB_API void
      mrb_hash_set(mrb_state *mrb, mrb_value hash, mrb_value key, mrb_value val)
      {
        hash_modify(mrb, hash);
        if (mrb_unlikely(mrb_hash_ptr(hash)->flags & ORUBY_HASH_ITERATING)) {
          oruby_hash_iter_store(mrb, mrb_hash_ptr(hash), key, val);
          mrb_field_write_barrier_value(mrb, mrb_basic_ptr(hash), val);
          return;
        }
    C
    replace(source, "    H_CHECK_MODIFIED(mrb, h2) {h_set(mrb, h1, key, val);}",
      "    if (mrb_unlikely(h1->flags & ORUBY_HASH_ITERATING)) {\n" \
      "      H_CHECK_MODIFIED(mrb, h2) {oruby_hash_iter_store(mrb, h1, key, val);}\n" \
      "    }\n" \
      "    else H_CHECK_MODIFIED(mrb, h2) {h_set(mrb, h1, key, val);}")
    # as in MRI, nor can its keys be replaced or rehashed: with keys only
    # deleted, a Hash's iteration may take an unchanged size for an unchanged
    # key set (go-fast.c hash_each_kv)
    replace(source, "  uint32_t mask = MRB_HASH_DEFAULT | MRB_HASH_PROC_DEFAULT | MRB_HASH_COMPARE_BY_IDENTITY;\n  mrb_sym name;\n",
      "  uint32_t mask = MRB_HASH_DEFAULT | MRB_HASH_PROC_DEFAULT | MRB_HASH_COMPARE_BY_IDENTITY;\n  mrb_sym name;\n" \
      "  if (mrb_unlikely(h->flags & ORUBY_HASH_ITERATING)) {\n" \
      "    mrb_raise(mrb, E_RUNTIME_ERROR, \"can't replace hash during iteration\");\n  }\n")
    replace(source, "  hash_modify(mrb, self);\n  h_rehash(mrb, mrb_hash_ptr(self));\n",
      "  hash_modify(mrb, self);\n" \
      "  if (mrb_unlikely(mrb_hash_ptr(self)->flags & ORUBY_HASH_ITERATING)) {\n" \
      "    mrb_raise(mrb, E_RUNTIME_ERROR, \"rehash during iteration\");\n  }\n" \
      "  h_rehash(mrb, mrb_hash_ptr(self));\n")
    replace(source, "  if (h_identity_p(h)) return self;\n  hash_modify(mrb, self);\n",
      "  if (h_identity_p(h)) return self;\n  hash_modify(mrb, self);\n" \
      "  if (mrb_unlikely(h->flags & ORUBY_HASH_ITERATING)) {\n" \
      "    mrb_raise(mrb, E_RUNTIME_ERROR, \"compare_by_identity during iteration\");\n  }\n")
    hash_splat(source)
  end

  # `**h` in a call or a Hash literal (OP_HASHCAT, OP_HASHADD). As in MRI, the
  # lone `**h` of a call is a copy with h's default and compare_by_identity
  # (which is also cheaper than inserting its pairs); a literal, or a call with
  # anything beside it, makes a plain Hash: what follows the copy makes it one,
  # at least the empty OP_HASHADD of literal_splat. Appended to hash.c.
  def self.hash_splat(source)
    source << <<~'C'

      /* drops the default and compare_by_identity a `**h` before brought */
      void
      oruby_hash_plain(mrb_state *mrb, mrb_value hash)
      {
        struct RHash *h = mrb_hash_ptr(hash);
        if (h_identity_p(h)) {
          mrb_value plain = mrb_hash_new(mrb);
          h->flags &= ~MRB_HASH_COMPARE_BY_IDENTITY; /* mrb_hash_merge asks for the same kind */
          H_EACH(h, entry) {
            mrb_value key = entry->key, val = entry->val;
            H_CHECK_MODIFIED(mrb, h) { mrb_hash_set(mrb, plain, key, val); }
          }
          hash_replace(mrb, hash, plain);
          return;
        }
        mrb_iv_remove(mrb, hash, MRB_SYM(ifnone));
        h->flags &= ~(MRB_HASH_DEFAULT | MRB_HASH_PROC_DEFAULT);
      }

      void
      oruby_hash_splat(mrb_state *mrb, mrb_value hash, mrb_value src)
      {
        struct RHash *h = mrb_hash_ptr(hash);
        if (h->flags & ORUBY_HASH_NOT_PLAIN) {
          oruby_hash_plain(mrb, hash);
        }
        else if (h_size(h) == 0 && mrb_hash_p(src) && mrb_hash_ptr(src) != h) {
          struct RHash *s = mrb_hash_ptr(src);
          uint32_t special = s->flags & ORUBY_HASH_NOT_PLAIN;
          if (h_size(s) == 0 && !special) return;
          if (h_ar_p(s) && !special) {
            /* a small one, with room for a key after it: {**h, k: 1} */
            uint32_t n = ar_ea_n_used(s), capa = n + 2 < 4 ? 4 : n + 2 < 16 ? n + 2 : 16; /* AR_MAX_SIZE */
            hash_entry *ea = (hash_entry*)mrb_malloc(mrb, sizeof(hash_entry) * capa);
            memcpy(ea, ar_ea(s), sizeof(hash_entry) * n);
            for (uint32_t i = n; i < capa; i++) entry_delete(&ea[i]);
            uint32_t size = ar_size(s);
            h_free_table(mrb, h);
            ar_init(h, size, ea, capa, n);
          }
          else {
            hash_replace(mrb, hash, src);
          }
          mrb_write_barrier(mrb, (struct RBasic*)h);
          return;
        }
        mrb_hash_merge(mrb, hash, src);
      }
    C
  end

  # A block that takes keywords spreads no Array when the call passed some
  # (OP_ENTER clears ci->kw for a block without keywords); see hash_splat.
  def self.keyword_splats(source)
    replace(source, "  else if (len > 1 && (m1 + m2 > 0 || o > 1) && argc == 1 && MASGN_ARY_P(argv[0]) &&",
      "  else if (len > 1 && (m1 + m2 > 0 || o > 1) && argc == 1 && !ci->kw && MASGN_ARY_P(argv[0]) &&")
    replace(source, "        mrb_hash_merge(mrb, hash, regs[a+1]);\n        ci = mrb->c->ci;",
      "        oruby_hash_splat(mrb, hash, regs[a+1]);\n        ci = mrb->c->ci;")
    replace(source, "      mrb_ensure_hash_type(mrb, hash);\n      for (int i=a+1; i<lim; i+=2) {", <<~'C'.chomp.gsub(/^/, "      "))
      mrb_ensure_hash_type(mrb, hash);
      if (mrb_unlikely(mrb_hash_ptr(hash)->flags & ORUBY_HASH_NOT_PLAIN)) {
        oruby_hash_plain(mrb, hash);
        ci = mrb->c->ci;
      }
      for (int i=a+1; i<lim; i+=2) {
    C
  end

  def self.strcat_encoding_check(source)
    replace(source, "      if (mrb_string_p(ret)) {\n        mrb_str_cat_str(mrb, regs[a], ret);\n", <<~'C'.gsub(/^/, "      "))
      if (mrb_string_p(ret)) {
        struct RString *sa = mrb_str_ptr(regs[a]), *sb = mrb_str_ptr(ret);
        if (RSTR_BINARY_P(sa) != RSTR_BINARY_P(sb) && RSTR_LEN(sa) > 0 && RSTR_LEN(sb) > 0 &&
            !oruby_ascii_bytes_p(RSTR_PTR(sa), RSTR_LEN(sa)) && !oruby_ascii_bytes_p(RSTR_PTR(sb), RSTR_LEN(sb))) {
          mrb_funcall_id(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_enc_concat), 2, regs[a], ret);
          ci = mrb->c->ci;
        }
        mrb_str_cat_str(mrb, regs[a], ret);
    C
    replace(source, "static mrb_value
prepare_exec_strcat_post_func(", <<~'C'.chomp)
      static mrb_bool
      oruby_ascii_bytes_p(const char *p, mrb_int n)
      {
        for (mrb_int i = 0; i < n; i++) if ((unsigned char)p[i] >= 0x80) return FALSE;
        return TRUE;
      }

      static mrb_value
      prepare_exec_strcat_post_func(
    C
  end

  # (the $~ after a bare private fix this group began with is upstream's
  # 0e834003e: proc.h keeps such a class body a scope)
  def self.svar_scope_frame(source)
    strcat_private_to_s(source)
    class_block_return(source)
    class_body_proc(source)
    gvar_uninitialized_warning(source)
    vcall_name_error(source)
    # a module method bound to an unrelated receiver runs under an ICLASS whose
    # superclass is the receiver's class (mruby-method's mcall): self is a kind
    # of that class
    replace(source, "      if (!mrb_obj_is_kind_of(mrb, recv, target_class)) {\n      super_typeerror:",
      "      if (!mrb_obj_is_kind_of(mrb, recv, target_class) &&\n" \
      "          !(target_class->tt == MRB_TT_ICLASS && target_class->super && mrb_obj_is_kind_of(mrb, recv, target_class->super))) {\n" \
      "      super_typeerror:")
  end

  # a missing method called as a variable (foo, which the code generator
  # emits as the n=0 OP_SSEND; foo() is OP_SSEND0) is CRuby's NameError
  # "undefined local variable or method", not a NoMethodError. The caller's
  # frame (ci - 1) still stands just past the call.
  def self.vcall_name_error(source)
    replace(source, "    if (super) mrb_no_method_error_recv(mrb, mid, recv, args, \"no superclass method '%n' for %T\", mid, recv);\n    else mrb_method_missing(mrb, mid, recv, args);",
      <<~'C'.chomp.gsub(/^/, "    "))
      if (super) mrb_no_method_error_recv(mrb, mid, recv, args, "no superclass method '%n' for %T", mid, recv);
      if (ci > mrb->c->cibase) {
        const mrb_callinfo *cc = ci - 1;
        const struct RProc *cp = cc->proc;
        if (cp && !MRB_PROC_CFUNC_P(cp) && cc->pc) {
          const mrb_irep *ir = cp->body.irep;
          const mrb_code *p = cc->pc;
          if (p - ir->iseq >= 4 && p[-4] == OP_SSEND && p[-1] == 0 && p[-2] < ir->slen && ir->syms[p[-2]] == mid) {
            mrb_name_error_recv(mrb, mid, recv, "undefined local variable or method '%n' for %T", mid, recv);
          }
        }
      }
      mrb_method_missing(mrb, mid, recv, args);
    C
  end

  # reading a global variable never assigned warns in verbose mode, as CRuby;
  # the test runs only for a nil value
  def self.gvar_uninitialized_warning(source)
    replace(source, "      mrb_value val = mrb_gv_get(mrb, irep->syms[b]);\n      ci = mrb->c->ci;\n", <<~'C'.gsub(/^/, "      "))
      mrb_value val = mrb_gv_get(mrb, irep->syms[b]);
      /* not for $g ||= v, whose read is followed by its test (CRuby checks defined?) */
      if (mrb_unlikely(mrb_nil_p(val)) && ci->pc[0] != OP_JMPIF && mrb_true_p(mrb_gv_get(mrb, MRB_GVSYM(VERBOSE))) &&
          !mrb_gv_defined(mrb, irep->syms[b]) &&
          mrb_respond_to(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_warn_here))) {
        mrb_funcall_id(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_warn_here), 1,
                       mrb_format(mrb, "global variable '%n' not initialized", irep->syms[b]));
      }
      ci = mrb->c->ci;
    C
  end

  # return in a block whose home is a class body (an OP_EXEC frame: no method
  # name, a scope proc with an upper one, unlike the top level) is a
  # LocalJumpError in CRuby; mruby returned from the class body. So is an
  # eval'd return in a block that would end the program (a top-level block's
  # own return, or eval's directly at the top level, end it).
  def self.class_block_return(source)
    replace(source, "      const struct RProc *dst = top_proc(mrb, ci->proc, &env);\n",
      "      const struct RProc *ret_proc = ci->proc;\n      const struct RProc *dst = top_proc(mrb, ci->proc, &env);\n")
    replace(source, "          if (ci->u.env == env) {\n            goto L_UNWINDING;\n", <<~'C'.gsub(/^/, "          "))
      if (ci->u.env == env) {
        if (ci->mid == 0 && ci->proc && !MRB_PROC_CFUNC_P(ci->proc) &&
            MRB_PROC_SCOPE_P(ci->proc) && ci->proc->upper) break;
        if (ci->mid == 0 && ci->proc && !MRB_PROC_CFUNC_P(ci->proc) && !ci->proc->upper &&
            !MRB_PROC_CFUNC_P(ret_proc) && (ret_proc->body.irep->flags & ORUBY_IREP_EVAL) &&
            ret_proc->upper && ret_proc->upper->upper && !MRB_PROC_CFUNC_P(ret_proc->upper) &&
            !MRB_PROC_SCOPE_P(ret_proc->upper)) break;
        goto L_UNWINDING;
    C
  end

  # a class or module body's proc is marked, so the class variable walk
  # (variable.c) tells `class Object` from the top level
  def self.class_body_proc(source)
    replace(source, "      p->flags |= MRB_PROC_SCOPE | MRB_PROC_CREF;\n\n      /* prepare call stack */",
      "      p->flags |= MRB_PROC_SCOPE | MRB_PROC_CREF | ORUBY_PROC_CLASS_BODY;\n\n      /* prepare call stack */")
  end

  # "#{obj}" calls obj's #to_s even when it is private, as CRuby's
  # rb_obj_as_string does: the send in OP_STRCAT's slow path (the static
  # prepare_exec_strcat_irep) is exempt from the visibility check.
  def self.strcat_private_to_s(source)
    replace(source, "          if (insn == OP_SEND || insn == OP_SEND0 || insn == OP_SENDB) {\n            exempt = FALSE;",
      "          if (insn == OP_SEND || insn == OP_SEND0 || insn == OP_SENDB) {\n            exempt = (irep == &prepare_exec_strcat_irep);")
  end

  # Group method cache sets by symbol so redefining a method only scans
  # the group that could contain it. Within a group keep two-way lookup
  # and hash the receiver class to spread entries across its sets.
  def self.method_cache_groups(source)
    replace(source, '/* clear method cache for a class */', <<~'C'.chomp)
      static inline size_t
      method_cache_group(mrb_sym mid)
      {
        return (mid & (ORUBY_MC_GROUPS - 1)) * ORUBY_MC_GROUP_SIZE;
      }

      /* clear method cache for a class */
    C
    replace(source, <<~'C', <<~'C')
      static void
      mc_clear_by_id(mrb_state *mrb, mrb_sym id)
      {
        struct mrb_cache_entry *mc = mrb->cache;

        for (int i=0; i<MRB_METHOD_CACHE_SIZE; mc++,i++) {
          if (mc->mid == id) {
            static const struct mrb_cache_entry ce_zero = {0};
            *mc = ce_zero;
          }
        }
      }
    C
      static void
      mc_clear_by_id(mrb_state *mrb, mrb_sym id)
      {
        struct mrb_cache_entry *mc = &mrb->cache[method_cache_group(id)];
        for (size_t i = 0; i < ORUBY_MC_GROUP_SIZE; i++) {
          if (mc[i].mid == id) {
            static const struct mrb_cache_entry ce_zero = {0};
            mc[i] = ce_zero;
          }
        }
      }
    C
    replace(source, <<~'C'.gsub(/^/, "  "), <<~'C'.gsub(/^/, "  "))
      int h = mrb_int_hash_func(mrb, ((intptr_t)oc >> 4) ^ mid) & (MRB_METHOD_CACHE_SIZE/2-1);
      struct mrb_cache_entry *mc = &mrb->cache[h * 2];
    C
      size_t h = mrb_int_hash_func(mrb, ((intptr_t)oc >> 4) ^ mid) & (ORUBY_MC_GROUP_SIZE / 2 - 1);
      struct mrb_cache_entry *mc = &mrb->cache[method_cache_group(mid) + h * 2];
    C
  end

  # Sort method tables with more than 16 entries and probe with binary search.
  # Small tables stay unsorted and use linear scan.
  def self.mt_binary_search(source)
    replace(source,
      "#define MRB_MT_FLAG_BITS (MRB_MT_READONLY_BIT | MRB_MT_FROZEN_BIT)",
      "#define MRB_MT_FLAG_BITS (MRB_MT_READONLY_BIT | MRB_MT_FROZEN_BIT | ORUBY_MT_SORTED_BIT | ORUBY_MT_OWNED_ROM_BIT)\n" \
      "#define ORUBY_MT_SORT_THRESHOLD 16\n" \
      "static inline int\n" \
      "mt_bsearch_idx(const mrb_mt_entry *entries, int n, mrb_sym sym)\n" \
      "{\n" \
      "  int lo = 0, hi = n;\n" \
      "  while (lo < hi) {\n" \
      "    int mid = lo + ((hi - lo) >> 1);\n" \
      "    if (entries[mid].key < sym) lo = mid + 1;\n" \
      "    else hi = mid;\n" \
      "  }\n" \
      "  return lo;\n" \
      "}\n" \
      "static void\n" \
      "mt_sort_entries(mrb_mt_entry *entries, int n)\n" \
      "{\n" \
      "  for (int gap = n >> 1; gap > 0; gap >>= 1) {\n" \
      "    for (int i = gap; i < n; i++) {\n" \
      "      mrb_mt_entry tmp = entries[i];\n" \
      "      int j = i;\n" \
      "      while (j >= gap && entries[j - gap].key > tmp.key) {\n" \
      "        entries[j] = entries[j - gap];\n" \
      "        j -= gap;\n" \
      "      }\n" \
      "      entries[j] = tmp;\n" \
      "    }\n" \
      "  }\n" \
      "}")
    replace(source, <<~'C'.chomp.b, <<~'C'.chomp.b)
      static void
      mt_put(mrb_state *mrb, mrb_mt_tbl *t, mrb_sym sym, uint32_t flags, union mrb_mt_ptr ptrval)
      {
        mrb_mt_entry *entries = t->ptr;

        /* Linear scan for existing key */
        for (int i = 0; i < t->size; i++) {
          if (entries[i].key == sym) {
            entries[i].flags = flags;
            entries[i].val = ptrval;
            return;
          }
        }

        /* Not found — append to end */
        if (MT_ALLOC(t) == 0) {
          mt_grow(mrb, t, 8);
        }
        else if (t->size == MT_ALLOC(t)) {
          mt_grow(mrb, t, MT_ALLOC(t) * 2);
        }
        entries = t->ptr;
        entries[t->size].key = sym;
        entries[t->size].flags = flags;
        entries[t->size].val = ptrval;
        t->size++;
      }
    C
      static void
      mt_put(mrb_state *mrb, mrb_mt_tbl *t, mrb_sym sym, uint32_t flags, union mrb_mt_ptr ptrval)
      {
        mrb_mt_entry *entries = t->ptr;

        if (t->alloc & ORUBY_MT_SORTED_BIT) {
          int i = mt_bsearch_idx(entries, t->size, sym);
          if (i < t->size && entries[i].key == sym) {
            entries[i].flags = flags;
            entries[i].val = ptrval;
            return;
          }
          if (MT_ALLOC(t) == 0) {
            mt_grow(mrb, t, 8);
          }
          else if (t->size == MT_ALLOC(t)) {
            mt_grow(mrb, t, MT_ALLOC(t) * 2);
          }
          entries = t->ptr;
          if (i < t->size) {
            memmove(&entries[i + 1], &entries[i], (size_t)(t->size - i) * sizeof(mrb_mt_entry));
          }
          entries[i].key = sym;
          entries[i].flags = flags;
          entries[i].val = ptrval;
          t->size++;
          return;
        }

        /* Linear scan for existing key */
        for (int i = 0; i < t->size; i++) {
          if (entries[i].key == sym) {
            entries[i].flags = flags;
            entries[i].val = ptrval;
            return;
          }
        }

        /* Not found — append to end */
        if (MT_ALLOC(t) == 0) {
          mt_grow(mrb, t, 8);
        }
        else if (t->size == MT_ALLOC(t)) {
          mt_grow(mrb, t, MT_ALLOC(t) * 2);
        }
        entries = t->ptr;
        entries[t->size].key = sym;
        entries[t->size].flags = flags;
        entries[t->size].val = ptrval;
        t->size++;
        if (t->size > ORUBY_MT_SORT_THRESHOLD) {
          mt_sort_entries(entries, t->size);
          t->alloc |= ORUBY_MT_SORTED_BIT;
        }
      }
    C
    replace(source, <<~'C'.chomp, <<~'C'.chomp)
      static mrb_bool
      mt_get(mrb_state *mrb, mrb_mt_tbl *t, mrb_sym sym, union mrb_mt_ptr *pp, uint32_t *fp)
      {
        while (t) {
          mrb_mt_entry *entries = t->ptr;
          for (int i = 0; i < t->size; i++) {
            if (entries[i].key == sym) {
              if (MRB_MT_REMOVED_P(entries[i])) return FALSE;
              *pp = entries[i].val;
              *fp = entries[i].flags;
              return TRUE;
            }
          }
          t = t->next;
        }
        return FALSE;
      }
    C
      static mrb_bool
      mt_get(mrb_state *mrb, mrb_mt_tbl *t, mrb_sym sym, union mrb_mt_ptr *pp, uint32_t *fp)
      {
        while (t) {
          mrb_mt_entry *entries = t->ptr;
          if (t->alloc & ORUBY_MT_SORTED_BIT) {
            int i = mt_bsearch_idx(entries, t->size, sym);
            if (i < t->size && entries[i].key == sym) {
              if (MRB_MT_REMOVED_P(entries[i])) return FALSE;
              *pp = entries[i].val;
              *fp = entries[i].flags;
              return TRUE;
            }
          }
          else {
            for (int i = 0; i < t->size; i++) {
              if (entries[i].key == sym) {
                if (MRB_MT_REMOVED_P(entries[i])) return FALSE;
                *pp = entries[i].val;
                *fp = entries[i].flags;
                return TRUE;
              }
            }
          }
          t = t->next;
        }
        return FALSE;
      }
    C
    replace(source, <<~'C'.chomp, <<~'C'.chomp)
      static mrb_bool
      mt_del(mrb_state *mrb, mrb_mt_tbl *t, mrb_sym sym)
      {
        if (!t || t->size == 0) return FALSE;

        mrb_mt_entry *entries = t->ptr;
        for (int i = 0; i < t->size; i++) {
          if (entries[i].key == sym) {
            t->size--;
            if (i < t->size) {
              entries[i] = entries[t->size];
            }
            return TRUE;
          }
        }
        return FALSE;
      }
    C
      static mrb_bool
      mt_del(mrb_state *mrb, mrb_mt_tbl *t, mrb_sym sym)
      {
        if (!t || t->size == 0) return FALSE;

        mrb_mt_entry *entries = t->ptr;
        if (t->alloc & ORUBY_MT_SORTED_BIT) {
          int i = mt_bsearch_idx(entries, t->size, sym);
          if (i < t->size && entries[i].key == sym) {
            t->size--;
            if (i < t->size) {
              memmove(&entries[i], &entries[i + 1], (size_t)(t->size - i) * sizeof(mrb_mt_entry));
            }
            return TRUE;
          }
          return FALSE;
        }
        for (int i = 0; i < t->size; i++) {
          if (entries[i].key == sym) {
            t->size--;
            if (i < t->size) {
              entries[i] = entries[t->size];
            }
            return TRUE;
          }
        }
        return FALSE;
      }
    C
    replace(source, <<~'C'.chomp, <<~'C'.chomp)
      static mrb_bool
      mt_chain_has(mrb_mt_tbl *t, mrb_sym sym)
      {
        while (t) {
          mrb_mt_entry *entries = t->ptr;
          for (int i = 0; i < t->size; i++) {
            if (entries[i].key == sym) return TRUE;
          }
          t = t->next;
        }
        return FALSE;
      }
    C
      static mrb_bool
      mt_chain_has(mrb_mt_tbl *t, mrb_sym sym)
      {
        while (t) {
          mrb_mt_entry *entries = t->ptr;
          if (t->alloc & ORUBY_MT_SORTED_BIT) {
            int i = mt_bsearch_idx(entries, t->size, sym);
            if (i < t->size && entries[i].key == sym) return TRUE;
          }
          else {
            for (int i = 0; i < t->size; i++) {
              if (entries[i].key == sym) return TRUE;
            }
          }
          t = t->next;
        }
        return FALSE;
      }
    C
    replace(source,
      "    memcpy(t2->ptr, t->ptr, t->size * sizeof(mrb_mt_entry));\n    t2->size = t->size;",
      "    memcpy(t2->ptr, t->ptr, t->size * sizeof(mrb_mt_entry));\n    t2->size = t->size;\n    t2->alloc |= (t->alloc & ORUBY_MT_SORTED_BIT);")
    replace(source, <<~'C'.chomp.gsub(/^/, "  "), <<~'C'.chomp.gsub(/^/, "  "))
      rom->size = size;
      rom->alloc = size | MRB_MT_READONLY_BIT;
      rom->ptr = (mrb_mt_entry*)entries;
    C
      rom->size = size;
      if (size > ORUBY_MT_SORT_THRESHOLD) {
        mrb_bool sorted = TRUE;
        for (int i = 1; i < size; i++) {
          if (entries[i - 1].key >= entries[i].key) {
            sorted = FALSE;
            break;
          }
        }
        if (sorted) {
          rom->alloc = size | MRB_MT_READONLY_BIT | ORUBY_MT_SORTED_BIT;
          rom->ptr = (mrb_mt_entry*)entries;
        }
        else {
          mrb_mt_entry *copy = (mrb_mt_entry*)mrb_malloc(mrb, (size_t)size * sizeof(mrb_mt_entry));
          memcpy(copy, entries, (size_t)size * sizeof(mrb_mt_entry));
          mt_sort_entries(copy, size);
          rom->alloc = size | MRB_MT_READONLY_BIT | ORUBY_MT_SORTED_BIT | ORUBY_MT_OWNED_ROM_BIT;
          rom->ptr = copy;
        }
      }
      else {
        rom->alloc = size | MRB_MT_READONLY_BIT;
        rom->ptr = (mrb_mt_entry*)entries;
      }
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "        "), <<~'C'.chomp.gsub(/^/, "        "))
      for (mrb_mt_tbl *upper = t; upper != layer; upper = upper->next) {
        mrb_mt_entry *up = upper->ptr;
        for (int j = 0; j < upper->size; j++) {
          if (up[j].key == sym) {
            shadowed = TRUE;
            break;
          }
        }
        if (shadowed) break;
      }
    C
      for (mrb_mt_tbl *upper = t; upper != layer; upper = upper->next) {
        mrb_mt_entry *up = upper->ptr;
        if (upper->alloc & ORUBY_MT_SORTED_BIT) {
          int j = mt_bsearch_idx(up, upper->size, sym);
          if (j < upper->size && up[j].key == sym) {
            shadowed = TRUE;
            break;
          }
        }
        else {
          for (int j = 0; j < upper->size; j++) {
            if (up[j].key == sym) {
              shadowed = TRUE;
              break;
            }
          }
        }
        if (shadowed) break;
      }
    C
  end

  def self.const_names(source)
    # a compiled class body runs in its caller's frame, where its default
    # visibility is too (go-aot.h): the compiler says which calls are in one
    replace(source, "static int\ncaller_scope_visibility(mrb_state *mrb, struct RClass *c, mrb_bool *modfunc)\n{\n  const struct mrb_context *ec = mrb->c;\n  mrb_callinfo *ci = ec->ci - 1;\n\n  *modfunc = FALSE;\n  if (ci < ec->cibase) return MRB_METHOD_PUBLIC_FL;\n", <<~'C')
      struct RClass *oruby_aot_body;

      static int
      caller_scope_visibility(mrb_state *mrb, struct RClass *c, mrb_bool *modfunc)
      {
        const struct mrb_context *ec = mrb->c;
        mrb_callinfo *ci = ec->ci - 1;

        *modfunc = FALSE;
        if (ci < ec->cibase) return MRB_METHOD_PUBLIC_FL;
        if (oruby_aot_body && oruby_aot_body == c) {
          struct REnv *be = (ci->u.env && ci->u.env->tt == MRB_TT_ENV) ? ci->u.env : NULL;
          *modfunc = be ? MRB_ENV_MODFUNC_P(be) : MRB_CI_MODFUNC_P(ci);
          return (int)((be ? MRB_ENV_VISIBILITY(be) : MRB_CI_VISIBILITY(ci)) << 25);
        }
    C
    method_cache_groups(source)
    mt_binary_search(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <prism/internal/encoding.h>")
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include \"oruby-vm-compat.h\"")
    class_method_definitions(source)
    # alias (alias_method) in a module also finds Object's methods, as
    # CRuby's rb_alias: `module M; alias ruby_load load; end`
    replace(source, "  mrb_method_t m = mrb_method_search_vm(mrb, &owner, b);\n  if (MRB_METHOD_UNDEF_P(m)) {\n    mrb_name_error(mrb, b, \"undefined method '%n' for class %C\", b, c);",
      "  mrb_method_t m = mrb_method_search_vm(mrb, &owner, b);\n  if (MRB_METHOD_UNDEF_P(m) && c->tt == MRB_TT_MODULE) {\n    owner = mrb->object_class;\n    m = mrb_method_search_vm(mrb, &owner, b);\n  }\n  if (MRB_METHOD_UNDEF_P(m)) {\n    mrb_name_error(mrb, b, \"undefined method '%n' for class %C\", b, c);")
    # Compiled Ruby methods use C-function procs, but Ruby aliases must keep
    # their original method name and owner for super.
    replace(source, "  if (MRB_METHOD_CFUNC_P(m)) return m;\n\n  const struct RProc *p = MRB_METHOD_PROC(m);\n  if (MRB_PROC_CFUNC_P(p) || MRB_PROC_ALIAS_P(p)) return m;", <<~'C'.chomp.gsub(/^(?=.)/, "  "))
      if (MRB_METHOD_FUNC_P(m)) return m;

      const struct RProc *p = MRB_METHOD_PROC(m);
      mrb_bool aot = FALSE;
      if (MRB_PROC_CFUNC_P(p) && MRB_PROC_ENV_P(p)) {
        struct REnv *env = MRB_PROC_ENV(p);
        mrb_int len = MRB_ENV_LEN(env);
        aot = (len == 2 || len == 4) && mrb_integer_p(env->stack[len-1]) &&
              mrb_integer(env->stack[len-1]) == ORB_AOT_SIG_MARK;
      }
      if ((MRB_PROC_CFUNC_P(p) && !aot) || MRB_PROC_ALIAS_P(p)) return m;
    C
    replace(source, '  if (o->c->tt == MRB_TT_SCLASS) return;', <<~'C'.chomp.gsub(/^/, "  "))
      if (o->c->tt == MRB_TT_SCLASS) return;
      if (o->tt == MRB_TT_STRING && (o->flags & ORUBY_STRING_CHILLED) && !mrb_frozen_p(o)) {
        oruby_chilled_mutation(mrb, o);
      }
    C
    replace(source, "  init_copy(mrb, clone, self, MRB_SYM(initialize_clone), mrb_obj_init_clone, freeze);", <<~'C'.chomp.gsub(/^/, "  "))
      init_copy(mrb, clone, self, MRB_SYM(initialize_clone), mrb_obj_init_clone, freeze);
      if (mrb_string_p(self)) p->flags |= mrb_basic_ptr(self)->flags & ORUBY_STRING_CHILLED;
    C
    replace(source, "static mrb_value\ntop_public(mrb_state *mrb, mrb_value self)", <<~'C'.chomp)
      static struct RClass *
      top_visibility_target(mrb_state *mrb, mrb_value self)
      {
        /* Only the copy of main supplied by a wrapped load carries a
           module. An ordinary clone still addresses Object. */
        if (!mrb_obj_eq(mrb, self, mrb_top_self(mrb))) {
          mrb_value target = mrb_iv_get(mrb, self, MRB_SYM(__oruby_load_wrapper));
          if (mrb_module_p(target)) return mrb_class_ptr(target);
        }
        return mrb->object_class;
      }

      static mrb_value
      top_public(mrb_state *mrb, mrb_value self)
    C
    %w[MRB_METHOD_PUBLIC_FL MRB_METHOD_PRIVATE_FL MT_PROTECTED].each do |visibility|
      replace(source, "  return mrb_mod_visibility(mrb, mrb_obj_value(mrb->object_class), #{visibility});",
        "  return mrb_mod_visibility(mrb, mrb_obj_value(top_visibility_target(mrb, self)), #{visibility});")
    end
    # mod_missing visibility check superseded upstream (3a70c718b)
    replace(source, '    mrb_check_frozen_value(mrb, v);', <<~'C'.chomp.gsub(/^/, "    "))
      mrb_check_frozen_value(mrb, v);
      mrb_raisef(mrb, E_FROZEN_ERROR, "can't modify frozen %T: %v", v, v);
    C
    inherited_visibility(source)
    replace(source, '  return len > 0 && ISUPPER(name[0]) && mrb_ident_p(name+1, len-1);', <<~'C'.chomp.gsub(/^/, "  "))
      if (len <= 0) return FALSE;
      if (ISASCII(name[0])) return ISUPPER(name[0]) && mrb_ident_p(name+1, len-1);
      return pm_encoding_utf_8_isupper_char((const uint8_t*)name, len) &&
             mrb_ident_p(name+1, len-1);
    C
    metaclass_class(source)
    bop_redefined_warning(source)
    bop_extra_slots(source)
    prepend_fixes(source)
    # a module gets its method table from Module#initialize: one whose
    # initialize does not call super (ActiveRecord's EnumMethods < Module) had
    # none when included, its ICLASS kept the NULL, and the methods defined in
    # it after the include were not found (User#active? of an enum)
    replace(source, "  MRB_CLASS_ORIGIN(m);\n  ic->mt = m->mt;", "  MRB_CLASS_ORIGIN(m);\n  boot_initmod(mrb, m);\n  ic->mt = m->mt;")
    # a def in a module_function scope copies the method to the singleton of
    # the module it was defined in, not of its origin ICLASS (when the module
    # has prepended ones): that gave the ICLASS a singleton class as its ->c,
    # the owner then of every method in it (debug.gem prepends to Kernel, then
    # ActiveSupport's `module Kernel; module_function; def ...`). go-mrb.c's
    # mod_method_added_m repaired it after the fact, unless method_added was
    # redefined.
    # define_modfunc_copy(mrb, named, mid, m) is now upstream in class.c
    class_initialize_removed(source)
    # the message names the class: a BasicObject superclass has no #inspect
    # (go-mrb.c's classdef_fix gives MRI's words)
    replace(source, '      mrb_raisef(mrb, E_TYPE_ERROR, "superclass must be a Class (%!v given)", super);',
      '      mrb_raisef(mrb, E_TYPE_ERROR, "superclass must be a Class (%T given)", super);')
  end

  # The class of a metaclass, as MRI's meta^n chain: mruby gives every new
  # singleton class Class as its class, so a metaclass without a singleton of
  # its own missed the methods of #<Class:Class> (and of a superclass's
  # metaclass of a metaclass), and #<Class:A>.is_a?(#<Class:Class>) was false.
  # Such a metaclass now has as its class the singleton of the nearest
  # metaclass up its superclass chain that has one (#<Class:Class> at the top);
  # one gained later refreshes those below it. "Has a singleton of its own" is
  # therefore o->c's __attached__ being o, not o->c being a singleton class.
  def self.metaclass_class(source)
    # Module#define_method without a body: CRuby's message
    replace(source, "    mrb_raise(mrb, E_ARGUMENT_ERROR, \"no block given\");\n  }\n#ifdef MRB_USE_REFINEMENTS\n",
            "    mrb_raise(mrb, E_ARGUMENT_ERROR, \"tried to create Proc object without a block\");\n  }\n#ifdef MRB_USE_REFINEMENTS\n")
    replace(source, "/* Prepares and creates a singleton class for an object */\nstatic void\nprepare_singleton_class(", <<~'C'.chomp)
      mrb_bool
      oruby_own_sclass_p(mrb_state *mrb, const struct RBasic *o)
      {
        struct RClass *sc = o->c;

        if (!sc || sc->tt != MRB_TT_SCLASS) return FALSE;
        if (o->tt != MRB_TT_CLASS && o->tt != MRB_TT_SCLASS) return TRUE;
        mrb_value a = mrb_obj_iv_get(mrb, (struct RObject*)sc, MRB_SYM(__attached__));
        return !mrb_immediate_p(a) && mrb_basic_ptr(a) == o;
      }

      /* the singleton class of a class, or of such a singleton class */
      static mrb_bool
      oruby_metaclass_p(mrb_state *mrb, struct RClass *s)
      {
        if (s->tt != MRB_TT_SCLASS) return FALSE;
        mrb_value a = mrb_obj_iv_get(mrb, (struct RObject*)s, MRB_SYM(__attached__));
        return mrb_type(a) == MRB_TT_CLASS || mrb_type(a) == MRB_TT_SCLASS;
      }

      /* The class of metaclass s that has no singleton class of its own: the
         singleton of the nearest metaclass up s's superclass chain that has one,
         or, above the metaclasses, the class of Class (#<Class:Class>). */
      static struct RClass*
      oruby_metaclass_class(mrb_state *mrb, struct RClass *s)
      {
        for (struct RClass *x = s->super; x; x = x->super) {
          if (x->tt == MRB_TT_ICLASS) continue;
          if (x->tt != MRB_TT_SCLASS) return x->c ? x->c : mrb->class_class;
          if (oruby_own_sclass_p(mrb, (struct RBasic*)x)) return x->c;
        }
        return mrb->class_class;
      }

      static int
      oruby_metaclass_refresh_i(mrb_state *mrb, struct RBasic *obj, void *ud)
      {
        (void)ud;
        if (obj->tt != MRB_TT_SCLASS) return MRB_EACH_OBJ_OK;
        struct RClass *s = (struct RClass*)obj;
        if (!s->c || oruby_own_sclass_p(mrb, obj) || !oruby_metaclass_p(mrb, s)) return MRB_EACH_OBJ_OK;
        struct RClass *k = oruby_metaclass_class(mrb, s);
        if (k != s->c) {
          s->c = k;
          mrb_field_write_barrier(mrb, obj, (struct RBasic*)k);
        }
        return MRB_EACH_OBJ_OK;
      }

      /* Prepares and creates a singleton class for an object */
      static void
      prepare_singleton_class(
    C
    replace(source, '  if (o->c->tt == MRB_TT_SCLASS) return;', '  if (oruby_own_sclass_p(mrb, o)) return;')
    replace(source, "  sc->frozen = o->frozen;\n}", <<~'C'.chomp)
        sc->frozen = o->frozen;
        if (o->tt == MRB_TT_CLASS || oruby_metaclass_p(mrb, (struct RClass*)o)) {
          sc->c = oruby_metaclass_class(mrb, sc);
          mrb_field_write_barrier(mrb, (struct RBasic*)sc, (struct RBasic*)sc->c);
          /* the metaclasses below a new meta^n class (and all of them, once
             Class has its own) take it as their class; it is rare, so a walk
             over the heap does */
          if (o->tt == MRB_TT_SCLASS || o == (struct RBasic*)mrb->class_class) {
            mrb_gc_each_live_object(mrb, oruby_metaclass_refresh_i, NULL);
          }
        }
      }
    C
    # A metaclass's class is now #<Class:Class>, where mruby defines Class.new
    replace(source, "mrb_class_new_class(mrb_state *mrb, mrb_value cv)\n{\n  mrb_value super, blk;\n", <<~'C')
      mrb_class_new_class(mrb_state *mrb, mrb_value cv)
      {
        mrb_value super, blk;
        if (mrb_sclass_p(cv)) mrb_raise(mrb, E_TYPE_ERROR, "can't create instance of singleton class");
    C
    replace(source, "  struct RClass *klass = mrb_basic_ptr(obj)->c;\n\n  if (klass->tt != MRB_TT_SCLASS)\n    return klass;",
      "  struct RClass *klass = mrb_basic_ptr(obj)->c;\n\n  if (!oruby_own_sclass_p(mrb, mrb_basic_ptr(obj)))\n    return klass;")
    replace(source, "    clone->super = klass->super;\n", <<~'C'.gsub(/^/, "    "))
      clone->super = klass->super;
      if (mrb_type(obj) == MRB_TT_CLASS || mrb_type(obj) == MRB_TT_SCLASS) {
        clone->c = oruby_metaclass_class(mrb, clone);
      }
    C
    # A large Integer has no singleton class, as in MRI
    replace(source, "  case MRB_TT_INTEGER:\n#ifndef MRB_NO_FLOAT\n  case MRB_TT_FLOAT:\n#endif\n    return NULL;",
      "  case MRB_TT_INTEGER:\n#ifdef MRB_USE_BIGINT\n  case MRB_TT_BIGINT:\n#endif\n#ifndef MRB_NO_FLOAT\n  case MRB_TT_FLOAT:\n#endif\n    return NULL;")
  end

  # kind_of?: an include class shares its module's method table, which is
  # what the test compares; tables of two classes without methods are both
  # NULL, so a metaclass (whose chain now runs through the method-less
  # #<Class:Object>) was "a kind of" every method-less singleton class
  # What mruby has as mrb_respond_to where CRuby asks rb_check_funcall or
  # rb_respond_to: an object's own #respond_to? decides, and a method only
  # #respond_to_missing? answers for counts (a delegator's #to_str).
  RESPONDS = <<~'C'
    #include <mruby/error.h>

    static mrb_bool
    oruby_as_object_p(mrb_state *mrb, mrb_value v, mrb_sym mid, mrb_method_t *found)
    {
      struct RClass *c = mrb_class(mrb, v), *o = mrb->object_class;
      mrb_method_t a = *found = mrb_method_search_vm(mrb, &c, mid);
      mrb_method_t b = mrb_method_search_vm(mrb, &o, mid);
      if (MRB_METHOD_UNDEF_P(a)) return TRUE;
      if (MRB_METHOD_UNDEF_P(b) || MRB_METHOD_FUNC_P(a) != MRB_METHOD_FUNC_P(b)) return FALSE;
      return MRB_METHOD_FUNC_P(a) ? MRB_METHOD_FUNC(a) == MRB_METHOD_FUNC(b)
                                  : MRB_METHOD_PROC(a) == MRB_METHOD_PROC(b);
    }

    /* priv: a private or protected method counts too, as in a conversion */
    mrb_bool
    oruby_responds(mrb_state *mrb, mrb_value v, mrb_sym mid, mrb_bool priv)
    {
      mrb_value args[2] = {mrb_symbol_value(mid), mrb_bool_value(priv)};
      mrb_method_t m;
      if (!oruby_as_object_p(mrb, v, MRB_SYM_Q(respond_to), &m)) {
        mrb_int argc = priv ? 2 : 1;
        if (MRB_METHOD_PROC_P(m) && mrb_proc_arity(MRB_METHOD_PROC(m)) == 1) argc = 1;
        return mrb_test(mrb_funcall_argv(mrb, v, MRB_SYM_Q(respond_to), argc, args));
      }
      struct RClass *c = mrb_class(mrb, v);
      m = mrb_method_search_vm(mrb, &c, mid);
      if (!MRB_METHOD_UNDEF_P(m)) {
        return priv || !(m.flags & (MRB_METHOD_PRIVATE_FL | MRB_METHOD_PROTECTED_FL));
      }
      if (oruby_as_object_p(mrb, v, MRB_SYM_Q(respond_to_missing), &m)) return FALSE;
      return mrb_test(mrb_funcall_argv(mrb, v, MRB_SYM_Q(respond_to_missing), 2, args));
    }

    struct oruby_check_call { mrb_value v; mrb_sym mid; mrb_int argc; const mrb_value *argv; };

    static mrb_value
    oruby_check_call_body(mrb_state *mrb, void *p)
    {
      struct oruby_check_call *d = (struct oruby_check_call*)p;
      return mrb_funcall_argv(mrb, d->v, d->mid, d->argc, d->argv);
    }

    /* CRuby's rb_check_funcall: v.mid(*argv), or undef when v has no such
       method: its #respond_to? says no, or neither a method nor a
       #method_missing of its own answers */
    mrb_value
    oruby_check_funcall(mrb_state *mrb, mrb_value v, mrb_sym mid, mrb_int argc, const mrb_value *argv)
    {
      mrb_method_t m;
      mrb_bool said_yes = FALSE;
      if (!oruby_as_object_p(mrb, v, MRB_SYM_Q(respond_to), &m)) {
        if (!oruby_responds(mrb, v, mid, TRUE)) return mrb_undef_value();
        said_yes = TRUE;
      }
      struct RClass *c = mrb_class(mrb, v);
      m = mrb_method_search_vm(mrb, &c, mid);
      if (!MRB_METHOD_UNDEF_P(m)) return mrb_funcall_argv(mrb, v, mid, argc, argv);
      if (!oruby_as_object_p(mrb, v, MRB_SYM_Q(respond_to_missing), &m)) {
        mrb_value args[2] = {mrb_symbol_value(mid), mrb_true_value()};
        if (!mrb_test(mrb_funcall_argv(mrb, v, MRB_SYM_Q(respond_to_missing), 2, args))) return mrb_undef_value();
        said_yes = TRUE;
      }
      if (oruby_as_object_p(mrb, v, MRB_SYM(method_missing), &m)) return mrb_undef_value();
      if (said_yes) return mrb_funcall_argv(mrb, v, mid, argc, argv);
      /* only #method_missing can tell: its NoMethodError is a no */
      struct oruby_check_call d = {v, mid, argc, argv};
      mrb_bool err = FALSE;
      mrb_value r = mrb_protect_error(mrb, oruby_check_call_body, &d, &err);
      if (!err) return r;
      if (mrb_type(r) == MRB_TT_EXCEPTION &&
          mrb_obj_is_kind_of(mrb, r, mrb_exc_get_id(mrb, MRB_ERROR_SYM(NoMethodError)))) {
        return mrb_undef_value();
      }
      mrb_exc_raise(mrb, r);
    }

    /* whether oruby_check_funcall would find a method, as far as v tells
       without being called */
    mrb_bool
    oruby_convertible(mrb_state *mrb, mrb_value v, mrb_sym mid)
    {
      mrb_method_t m;
      if (!oruby_responds(mrb, v, mid, TRUE)) return FALSE;
      struct RClass *c = mrb_class(mrb, v);
      m = mrb_method_search_vm(mrb, &c, mid);
      return !MRB_METHOD_UNDEF_P(m) || !oruby_as_object_p(mrb, v, MRB_SYM(method_missing), &m);
    }

    /* a name argument (Symbol or String) by #to_str; v is an argument of the
       running method, whose stack the call may move */
    void
    oruby_name_arg(mrb_state *mrb, mrb_value *v)
    {
      if (mrb_symbol_p(*v) || mrb_string_p(*v)) return;
      mrb_value o = *v;
      ptrdiff_t off = v - mrb->c->ci->stack;
      mrb_bool on_stack = v >= mrb->c->stbase && v < mrb->c->stend;
      mrb_value r = oruby_check_funcall(mrb, o, MRB_SYM(to_str), 0, NULL);
      if (mrb_undef_p(r)) mrb_raisef(mrb, E_TYPE_ERROR, "%!v is not a symbol nor a string", o);
      if (!mrb_string_p(r)) {
        mrb_raisef(mrb, E_TYPE_ERROR, "can't convert %T into String (%T#to_str gives %T)", o, o, r);
      }
      if (on_stack) mrb->c->ci->stack[off] = r;
      else *v = r;
    }

  C

  # 1 + obj asks a delegator for #coerce too
  def self.coerce_missing(source)
    replace(source, "  if (!mrb_respond_to(mrb, y, MRB_SYM(coerce))) return mrb_undef_value();",
      "  extern mrb_value oruby_check_funcall(mrb_state*, mrb_value, mrb_sym, mrb_int, const mrb_value*);\n" \
      "  mrb_value pair = oruby_check_funcall(mrb, y, MRB_SYM(coerce), 1, &x);\n" \
      "  if (mrb_undef_p(pair)) return mrb_undef_value();")
    replace(source, "  mrb_value pair = mrb_funcall_argv(mrb, y, MRB_SYM(coerce), 1, &x);\n", "")
  end

  # Hash#== and #eql? with an object that has #to_hash: that object decides
  def self.hash_equal_other(source)
    replace(source, <<~'C', <<~'C')
      hash_equal(mrb_state *mrb, mrb_value hash, mrb_bool eql)
      {
        mrb_value hash2 = mrb_get_arg1(mrb);

        if (mrb_obj_equal(mrb, hash, hash2)) return mrb_true_value();
        if (!mrb_hash_p(hash2)) {
    C
      hash_equal(mrb_state *mrb, mrb_value hash, mrb_bool eql)
      {
        extern mrb_bool oruby_responds(mrb_state*, mrb_value, mrb_sym, mrb_bool);
        mrb_value hash2 = mrb_get_arg1(mrb);

        if (mrb_obj_equal(mrb, hash, hash2)) return mrb_true_value();
        if (!mrb_hash_p(hash2)) {
          if (!mrb_immediate_p(hash2) && oruby_responds(mrb, hash2, MRB_SYM(to_hash), FALSE)) {
            return mrb_bool_value(mrb_test(mrb_funcall_argv(mrb, hash2,
              eql ? MRB_SYM_Q(eql) : MRB_OPSYM(eq), 1, &hash)));
          }
    C
  end

  def self.kind_of_mt(source)
    replace(source, "static mrb_value\nconvert_type(", RESPONDS + "static mrb_value\nconvert_type(")
    replace(source, <<~'C'.chomp, <<~'C'.chomp)
      mrb_convertible_p(mrb_state *mrb, mrb_value obj, mrb_sym conv)
      {
        switch (mrb_type(obj)) {
        case MRB_TT_FALSE:
        case MRB_TT_TRUE:
        case MRB_TT_SYMBOL:
        case MRB_TT_INTEGER:
        case MRB_TT_FLOAT:
        case MRB_TT_BIGINT:
          return FALSE;
        default:
          return mrb_respond_to(mrb, obj, conv);
        }
      }
    C
      mrb_convertible_p(mrb_state *mrb, mrb_value obj, mrb_sym conv)
      {
        switch (mrb_type(obj)) {
        case MRB_TT_FALSE:
        case MRB_TT_TRUE:
        case MRB_TT_SYMBOL:
        case MRB_TT_INTEGER:
        case MRB_TT_FLOAT:
        case MRB_TT_BIGINT:
          return FALSE;
        default:
          return oruby_convertible(mrb, obj, conv);
        }
      }
    C
    replace(source, "mrb_bool\nmrb_convertible_p(", "mrb_bool oruby_convertible(mrb_state *mrb, mrb_value v, mrb_sym mid);\n\nmrb_bool\nmrb_convertible_p(")
    replace(source, "  if (!mrb_respond_to(mrb, val, method)) {\n    if (raise) {",
      "  /* CRuby calls #to_s and a block's #to_proc without asking #respond_to? */\n" \
      "  if (method != MRB_SYM(to_s) && method != MRB_SYM(to_proc)) {\n" \
      "    mrb_value r = oruby_check_funcall(mrb, val, method, 0, NULL);\n" \
      "    if (!mrb_undef_p(r)) return r;\n" \
      "  }\n" \
      "  if (method != MRB_SYM(to_s) && method != MRB_SYM(to_proc) ? TRUE : !mrb_respond_to(mrb, val, method)) {\n    if (raise) {")
    # an argument of the wrong type: CRuby's words
    %w[Integer String Array Hash].each do |type|
      var = { "Integer" => "val", "String" => "str", "Array" => "ary", "Hash" => "hash" }[type]
      replace(source, "\"%Y cannot be converted to #{type}\", #{var});", "\"no implicit conversion of %Y into #{type}\", #{var});")
    end
    replace(source, '"%Y cannot be converted to Float", val);', '"can\'t convert %Y into Float", val);')
    replace(source, '    if (cl == c || cl->mt == c->mt)',
      '    if (cl == c || (cl->tt == MRB_TT_ICLASS && cl->c == c) || (cl->mt && cl->mt == c->mt))')
    # a conversion method's wrong result (&obj's #to_proc, ...): CRuby's message
    replace(source, '    mrb_raisef(mrb, E_TYPE_ERROR, "%v cannot be converted to %s by #%n", val, tname, method);',
      '    mrb_raisef(mrb, E_TYPE_ERROR, "can\'t convert %T into %s (%T#%n gives %T)", val, tname, val, method, v);')
  end

  # Class#initialize is not defined in CRuby 4.1: Class.new initializes the
  # class itself, unless a Class#initialize has been defined since
  def self.class_initialize_removed(source)
    replace(source, "  MRB_MT_ENTRY(mrb_class_initialize, MRB_SYM(initialize), MRB_ARGS_OPT(1) | MRB_MT_PRIVATE),  /* 15.2.3.3.1 */\n", "")
    replace(source, "  if (mrb_func_basic_p(mrb, new_class, mid, mrb_class_initialize)) {\n    mrb_class_initialize(mrb, new_class);\n  }",
      <<~'C'.chomp)
        struct RClass *iowner = mrb_class(mrb, new_class);
        mrb_method_t im = mrb_method_search_vm(mrb, &iowner, mid);
        struct RClass *ireal = (iowner && iowner->tt == MRB_TT_ICLASS) ? iowner->c : iowner;
        if (MRB_METHOD_UNDEF_P(im) || ireal == mrb->module_class || ireal == mrb->object_class ||
            ireal == mrb->kernel_module || mrb_func_basic_p(mrb, new_class, mid, mrb_class_initialize)) {
          mrb_class_initialize(mrb, new_class);
        }
    C
  end

  # Module#dup of a prepended module: the copy keeps the prepended chain it
  # was given, whose origin stands for the copy (the last line put the
  # original's chain back). prepend: a module already further up (included
  # with another module's prepend) is prepended again, as CRuby checks only
  # the class's own prepended part, up to its origin.
  def self.prepend_fixes(source)
    replace(source, "    c1->super = mrb_class_ptr(mrb_obj_dup(mrb, mrb_obj_value(c0)));\n    c1->super->flags |= MRB_FL_CLASS_IS_ORIGIN;\n  }",
      "    c1->super = mrb_class_ptr(mrb_obj_dup(mrb, mrb_obj_value(c0)));\n    c1->super->flags |= MRB_FL_CLASS_IS_ORIGIN;\n" \
      "    c1->super->c = dc;\n    mrb_field_write_barrier(mrb, (struct RBasic*)c1->super, (struct RBasic*)dc);\n  }")
    replace(source, "  dc->super = sc->super;\n  dc->flags = sc->flags;\n  dc->frozen = 0;\n}",
      "  if (!(sc->flags & MRB_FL_CLASS_IS_PREPENDED)) dc->super = sc->super;\n  dc->flags = sc->flags;\n  dc->frozen = 0;\n}")
    replace(source, "  void *klass_mt = find_origin(c)->mt;\n",
      "  void *klass_mt = find_origin(c)->mt;\n  mrb_bool prepending = !search_super && ins_pos == c;\n")
    replace(source, "    while (p) {\n      if (c == p) original_seen = TRUE;\n",
      "    while (p) {\n      if (c == p) original_seen = TRUE;\n      if (prepending && (p->flags & MRB_FL_CLASS_IS_ORIGIN)) break;\n")
  end

  # CRuby's performance warning when an optimised operator is redefined;
  # Kernel#warn drops it unless Warning[:performance] is on
  def self.bop_redefined_warning(source)
    replace(source, "  else {\n    mrb->bop_redefined |= 1u << slot;\n  }\n}", <<~'C'.chomp)
      else {
        mrb_bool was = (mrb->bop_redefined & (1u << slot)) != 0;
        mrb->bop_redefined |= 1u << slot;
        mrb_value kernel = mrb_obj_value(mrb->kernel_module);
        if (!was && c && mrb_respond_to(mrb, kernel, MRB_SYM(__oruby_warn_here))) {
          mrb_value msg = mrb_format(mrb, "Redefining '%C#%n' disables interpreter and JIT optimizations",
                                     bop_class(mrb, slot), bop_mid(slot));
          mrb_funcall_id(mrb, kernel, MRB_SYM(__oruby_warn_here), 2, msg, mrb_symbol_value(MRB_SYM(performance)));
        }
      }
    }
    C
  end

  # More operators under the same mask: the ones compiled code evaluates
  # inline beyond mruby's own nine. They take the free bits above
  # MRB_BOP_NIL_TRUE_FALSE_EQ (bit 19) of `bop_redefined`, so the struct is
  # unchanged. oruby itself replaces some of them after boot (core_ext defines
  # Integer#& and friends in Ruby for MRI's coercion), so the methods they are
  # judged against are recorded when the compiled program's runtime starts
  # (orb_bop_x_arm), not at boot, and per state: they may be procs. The record
  # is a binary String held by an ivar of Integer (freed with the state); a
  # recorded proc is gc-registered, so a redefinition cannot reuse its address.
  # Until armed the bits stay clear and nothing reads them. After that every
  # method definition rechecks the slot of its name, so a user class defining
  # the name never touches it; only the core class itself, a module prepended
  # to it, or a refinement does.
  #   bits 20..25 Integer % & | ^ << >>   26 Integer **   27 Integer <=>
  #        28 Array <<                    30 armed
  def self.bop_extra_slots(source)
    replace(source, "/* Records the builtin operators of each core class and arms their slots.", <<~'C'.chomp)
      #define ORUBY_BOP_X_FIRST 20
      #define ORUBY_BOP_X_COUNT 9
      #define ORUBY_BOP_X_ARMED (1u << 30)

      static struct RClass*
      bop_x_class(mrb_state *mrb, int i)
      {
        return i == 8 ? mrb->array_class : mrb->integer_class;
      }

      static mrb_sym
      bop_x_mid(int i)
      {
        static const mrb_sym mids[ORUBY_BOP_X_COUNT] = {
          MRB_OPSYM(mod), MRB_OPSYM(and), MRB_OPSYM(or), MRB_OPSYM(xor),
          MRB_OPSYM(lshift), MRB_OPSYM(rshift), MRB_OPSYM(pow), MRB_OPSYM(cmp),
          MRB_OPSYM(lshift),
        };
        return mids[i];
      }

      static mrb_method_t*
      bop_x_table(mrb_state *mrb, mrb_bool create)
      {
        mrb_sym key = mrb_intern_lit(mrb, "__oruby_bop_builtins__");
        mrb_value holder = mrb_obj_value(mrb->integer_class);
        mrb_value s = mrb_iv_get(mrb, holder, key);

        if (!mrb_string_p(s)) {
          if (!create) return NULL;
          s = mrb_str_new(mrb, NULL, sizeof(mrb_method_t) * ORUBY_BOP_X_COUNT);
          memset(RSTRING_PTR(s), 0, sizeof(mrb_method_t) * ORUBY_BOP_X_COUNT);
          mrb_iv_set(mrb, holder, key, s);
        }
        return (mrb_method_t*)RSTRING_PTR(s);
      }

      /* Records the operators now in force as the builtins and arms the slots. */
      void
      orb_bop_x_arm(mrb_state *mrb)
      {
        mrb_method_t *table = bop_x_table(mrb, TRUE);

        for (int i = 0; i < ORUBY_BOP_X_COUNT; i++) {
          struct RClass *c = bop_x_class(mrb, i);
          mrb_method_t m = mrb_vm_find_method(mrb, c, &c, bop_x_mid(i));

          table[i] = m;
          if (!MRB_METHOD_UNDEF_P(m) && MRB_METHOD_PROC_P(m) && MRB_METHOD_PROC(m)) {
            mrb_gc_register(mrb, mrb_obj_value((struct RObject*)MRB_METHOD_PROC(m)));
          }
          mrb->bop_redefined &= ~(1u << (ORUBY_BOP_X_FIRST + i));
        }
        mrb->bop_redefined |= ORUBY_BOP_X_ARMED;
      }

      static void
      bop_x_check(mrb_state *mrb, int i)
      {
        uint32_t bit = 1u << (ORUBY_BOP_X_FIRST + i);
        mrb_method_t *table = bop_x_table(mrb, FALSE);
        struct RClass *c = bop_x_class(mrb, i);
        mrb_method_t m = mrb_vm_find_method(mrb, c, &c, bop_x_mid(i));

        if (table == NULL) return;
        if (m.flags == table[i].flags && m.as.func == table[i].as.func) {
          mrb->bop_redefined &= ~bit;
        }
        else {
          mrb->bop_redefined |= bit;
        }
      }

      /* Records the builtin operators of each core class and arms their slots.
    C
    replace(source, "    if (mid == 0 || mid == bop_mid(slot)) bop_refresh(mrb, slot);\n  }\n",
      "    if (mid == 0 || mid == bop_mid(slot)) bop_refresh(mrb, slot);\n  }\n  if (mrb->bop_redefined & ORUBY_BOP_X_ARMED) {\n    for (int i = 0; i < ORUBY_BOP_X_COUNT; i++) {\n      if (mid == 0 || mid == bop_x_mid(i)) bop_x_check(mrb, i);\n    }\n  }\n")
  end

  # Object#freeze: a metaclass's inherited class is not its own to freeze
  def self.metaclass_freeze(source)
    replace(source, '      if (b->c->tt == MRB_TT_SCLASS) b->c->frozen = 1;', '      if (oruby_own_sclass_p(mrb, b)) b->c->frozen = 1;')
    block_given_define_method(source)
  end

  # block_given? in a define_method body: the block installed as a method is
  # marked a scope but keeps the env it was written in, and the block given
  # to that method's call is not the one asked about. As in CRuby, the
  # answer is the enclosing scope's, so the walk goes on through that env.
  def self.block_given_define_method(source)
    replace(source, '    if (MRB_PROC_SCOPE_P(p)) break;', '    if (MRB_PROC_SCOPE_P(p) && !MRB_PROC_ENV_P(p)) break;')
    # Kernel#autoload in a method defined in a Class.new block: CRuby's cref
    # is that class, the method's own; mruby's lexical cref is the top level
    replace(source, "  if (ci >= mrb->c->cibase && ci->proc) c = mrb_vm_cref_class(mrb, ci);\n", <<~'C')
        if (ci >= mrb->c->cibase && ci->proc) c = mrb_vm_cref_class(mrb, ci);
        if ((!c || c == mrb->object_class) && ci >= mrb->c->cibase && ci->proc) {
          const struct RProc *sp = ci->proc;
          while (sp && !MRB_PROC_CFUNC_P(sp) && !MRB_PROC_SCOPE_P(sp)) sp = sp->upper;
          if (sp && !MRB_PROC_CFUNC_P(sp) && sp->upper && MRB_PROC_TARGET_CLASS(sp)) c = MRB_PROC_TARGET_CLASS(sp);
        }
    C
  end

  # singleton_methods: an inherited metaclass class holds none of the object's
  def self.metaclass_singleton_methods(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, "  if (klass && (klass->tt == MRB_TT_SCLASS)) {",
      "  if (klass && klass->tt == MRB_TT_SCLASS && oruby_own_sclass_p(mrb, mrb_basic_ptr(obj))) {")
    # the hook stays private, as class.c defines it and CRuby has it
    replace(source, "MRB_SYM(method_removed), MRB_ARGS_REQ(1)),", "MRB_SYM(method_removed), MRB_ARGS_REQ(1) | MRB_MT_PRIVATE),")
  end

  def self.defined_queries(source)
    replace(source,
      "if (mrb_object_p(obj) && mrb_obj_basic_to_s_p(mrb, obj)) {",
      "if (mrb_object_p(obj)) {")
    replace(source,
      "  if (recursive_p(mrb, mrb->c->ci, MRB_OPSYM(cmp), self, arg)) {\n    return mrb_nil_value();\n  }",
      "  if (recursive_p(mrb, mrb->c->ci, MRB_OPSYM(cmp), self, arg)) {\n    return mrb_nil_value();\n  }\n" \
      "  for (const mrb_callinfo *ci = mrb->c->ci; ci-- > mrb->c->cibase;) {\n" \
      "    if (ci->mid == MRB_OPSYM(eq) && mrb_obj_eq(mrb, self, ci->stack[0]) && mrb_obj_eq(mrb, arg, ci->stack[1])) {\n" \
      "      return mrb_nil_value();\n" \
      "    }\n" \
      "  }")
    # respond_to?(obj): a name by #to_str
    replace(source, "  mrb_bool priv = FALSE;\n\n  mrb_get_args(mrb, \"n|b\", &id, &priv);\n  return mrb_bool_value(obj_respond_to_p(", <<~'C'.chomp.gsub(/^/, "  "))
      mrb_bool priv = FALSE;
      extern void oruby_name_arg(mrb_state*, mrb_value*);

      if (mrb->c->ci->n > 0 && mrb->c->ci->n < 15) oruby_name_arg(mrb, (mrb_value*)mrb_get_argv(mrb));
      mrb_get_args(mrb, "n|b", &id, &priv);
      return mrb_bool_value(obj_respond_to_p(
    C
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <mruby/debug.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, '  if (mid != 0 && tc != NULL && tc->super != NULL) {', <<~'C'.chomp.gsub(/^/, "  "))
      /* A block in define_method closes over the installed method frame.
         Its own callinfo can still carry the class from the original block. */
      const struct RProc *p = ci->proc;
      while (p && !MRB_PROC_CFUNC_P(p) && !MRB_PROC_SCOPE_P(p) && p->upper) {
        const struct RProc *upper = p->upper;
        struct REnv *env = MRB_PROC_ENV(p);
        if (MRB_PROC_SCOPE_P(upper) && MRB_PROC_ENV_P(upper)) {
          if (env && env->mid) {
            mid = env->mid;
            tc = env->c;
          }
          for (mrb_callinfo *frame = ci - 1; frame >= mrb->c->cibase; frame--) {
            if (frame->proc == upper) {
              mid = frame->mid;
              tc = mrb_vm_ci_target_class(frame);
              break;
            }
          }
          break;
        }
        p = upper;
      }
      if (mid != 0 && tc != NULL && tc->super != NULL) {
    C
    replace(source, '    mrb_sym rtm_id = MRB_SYM_Q(respond_to_missing);', <<~'C'.chomp.gsub(/^/, "    "))
      mrb_sym rtm_id = MRB_SYM_Q(respond_to_missing);
      mrb_sym rt_id = MRB_SYM_Q(respond_to);
      struct RClass *owner = mrb_class(mrb, recv);
      mrb_method_t rt = mrb_method_search_vm(mrb, &owner, rt_id);
      if (!MRB_METHOD_UNDEF_P(rt) && !mrb_func_basic_p(mrb, recv, rt_id, obj_respond_to)) {
        mrb_value args[] = {mrb_symbol_value(rtm_id), mrb_true_value()};
        mrb_int argc = 2;
        if (MRB_METHOD_PROC_P(rt) && mrb_proc_arity(MRB_METHOD_PROC(rt)) == 1) {
          argc = 1;
          mrb_value kernel = mrb_obj_value(mrb->kernel_module);
          if ((mrb->kernel_module->flags & ORUBY_KERNEL_CHILLED_WARNING) &&
              mrb_respond_to(mrb, kernel, MRB_SYM(__oruby_warn_here))) {
            const struct RProc *proc = MRB_METHOD_PROC(rt);
            while (MRB_PROC_ALIAS_P(proc)) proc = proc->upper;
            const char *file = NULL;
            int32_t line = 0;
            if (!MRB_PROC_CFUNC_P(proc)) {
              mrb_debug_get_position(mrb, proc->body.irep, 0, &line, &file);
            }
            mrb_value message = mrb_format(mrb,
              "%v.respond_to?(:respond_to_missing?) uses the deprecated method signature, which takes one parameter\n%s:%d: respond_to? is defined here",
              mrb_obj_as_string(mrb, recv), file ? file : "(unknown)", (int)line);
            mrb_funcall_id(mrb, kernel, MRB_SYM(__oruby_warn_here), 2, message,
                           mrb_symbol_value(MRB_SYM(deprecated)));
          }
        }
        if (!mrb_test(mrb_funcall_argv(mrb, recv, rt_id, argc, args))) return mrb_nil_value();
      }
    C
    metaclass_freeze(source)
  end

  # A GIV lookup during GC used to probe long runs of deleted buckets,
  # especially for Procs, which have no bit to record side-table membership.
  # Keep the occupied count with this table and compact on insertion, where
  # allocating a new bucket array is safe. GC deletion never allocates.
  def self.giv_compaction(source)
    replace(source, 'KHASH_DEFINE(giv, struct RBasic*, iv_tbl*, TRUE, giv_hash_func, giv_hash_equal)', <<~'C'.chomp)
      KHASH_DEFINE(giv, struct RBasic*, iv_tbl*, TRUE, giv_hash_func, giv_hash_equal)

      /* proc_cnt counts the Procs with an entry per hash slot of their address: a Proc
         has no flag bit for it, and the GC asks about every Proc it marks and frees. A
         Proc whose slot is 0 has no entry, with no probe of the table. A slot that
         reaches its limit stays there (never 0 again): a lookup, not a wrong answer. */
      #define ORUBY_GIV_PROC_SLOTS 4096
      #define ORUBY_GIV_PROC_STUCK 0xffff
      struct oruby_giv_table {
        kh_giv_t hash; /* The pointer stored in mrb->giv. */
        khint_t occupied; /* live plus deleted buckets */
        uint16_t proc_cnt[ORUBY_GIV_PROC_SLOTS];
      };
      static inline uint16_t*
      giv_proc_slot(mrb_state *mrb, struct RBasic *key)
      {
        struct oruby_giv_table *table = (struct oruby_giv_table*)mrb->giv;
        return &table->proc_cnt[(uint32_t)(((uintptr_t)key >> 4) * 2654435761u) >> 20];
      }

      static kh_giv_t*
      giv_init(mrb_state *mrb)
      {
        struct oruby_giv_table *table = (struct oruby_giv_table*)mrb_calloc(mrb, 1, sizeof(*table));
        kh_init_data(giv, mrb, &table->hash, KHASH_INITIAL_SIZE);
        return &table->hash;
      }
    C
    replace(source, "  kh_giv_t *h = mrb->giv;\n  khiter_t k = kh_put(giv, mrb, h, key);", <<~'C'.chomp.gsub(/^/, "  "))
      kh_giv_t *h = mrb->giv;
      struct oruby_giv_table *table = (struct oruby_giv_table*)h;
      khint_t buckets = kh_n_buckets(h);
      if (buckets && table->occupied >= buckets - buckets / 8 &&
          kh_size(h) < khash_upper_bound(h)) {
        kh_resize(giv, mrb, h, buckets);
        table->occupied = kh_size(h);
      }
      int inserted;
      khiter_t k = kh_put2(giv, mrb, h, key, &inserted);
      if (kh_n_buckets(h) != buckets) table->occupied = kh_size(h);
      else if (inserted == 1) ++table->occupied; /* previously empty */
    C
    replace(source, 'h = mrb->giv = kh_init(giv, mrb);', 'h = mrb->giv = giv_init(mrb);')
    replace(source, "  if (key->tt == MRB_TT_PROC) mrb->gc.giv_proc = TRUE;\n", <<~'C'.gsub(/^/, "  "))
      if (key->tt == MRB_TT_PROC) {
        uint16_t *n = giv_proc_slot(mrb, key);
        if (*n != ORUBY_GIV_PROC_STUCK) ++*n;
        mrb->gc.giv_proc = TRUE;
      }
    C
    replace(source, "size_t\nmrb_gc_mark_giv(mrb_state *mrb, struct RBasic *obj)\n{\n",
      "size_t\nmrb_gc_mark_giv(mrb_state *mrb, struct RBasic *obj)\n{\n" \
      "  if (obj->tt == MRB_TT_PROC && !*giv_proc_slot(mrb, obj)) return 0;\n")
    replace(source, "  kh_giv_t *h = mrb->giv;\n  khiter_t k = kh_get(giv, mrb, h, obj);\n  if (k == kh_end(h)) return;\n",
      "  kh_giv_t *h = mrb->giv;\n" \
      "  if (obj->tt == MRB_TT_PROC && !*giv_proc_slot(mrb, obj)) return;\n" \
      "  khiter_t k = kh_get(giv, mrb, h, obj);\n  if (k == kh_end(h)) return;\n" \
      "  if (obj->tt == MRB_TT_PROC) {\n    uint16_t *n = giv_proc_slot(mrb, obj);\n    if (*n != ORUBY_GIV_PROC_STUCK) --*n;\n  }\n")
  end

  # Adding an instance variable looks for its shape among the children of the
  # object's shape, a linked list. The root's holds one shape per first ivar name
  # of the program (346 in a Rails app), so each new object walked it. A
  # direct-mapped cache of the transitions taken is allocated with the root shape
  # (one per mrb_state); shapes live as long as the state, so an entry is never stale.
  def self.shape_transition_cache(source)
    replace(source, "static mrb_iv_shape*\nshape_root(mrb_state *mrb)\n{\n" \
      "  mrb_iv_shape *s = (mrb_iv_shape*)mrb_calloc(mrb, 1, sizeof(mrb_iv_shape));\n  return s;\n}\n", <<~'C')
      #define ORUBY_SHAPE_CACHE 4096 /* a power of 2 */
      struct oruby_shape_edge {
        mrb_iv_shape *from, *to;
        mrb_sym sym;
      };
      struct oruby_shape_root {
        mrb_iv_shape shape; /* The pointer stored in mrb->root_shape. */
        struct oruby_shape_edge edges[ORUBY_SHAPE_CACHE];
      };
      static mrb_iv_shape*
      shape_root(mrb_state *mrb)
      {
        return &((struct oruby_shape_root*)mrb_calloc(mrb, 1, sizeof(struct oruby_shape_root)))->shape;
      }
      static inline struct oruby_shape_edge*
      shape_edge_slot(mrb_state *mrb, mrb_iv_shape *shape, mrb_sym sym)
      {
        uint32_t h = (uint32_t)((uintptr_t)shape >> 4) * 31 ^ ((uint32_t)sym * 2654435761u) >> 12;
        return &((struct oruby_shape_root*)mrb->root_shape)->edges[h & (ORUBY_SHAPE_CACHE - 1)];
      }
    C
    replace(source, "  mrb_iv_shape *child = shape_find_child(shape, sym);\n  if (child) return child;\n", <<~'C'.gsub(/^/, "  "))
      struct oruby_shape_edge *edge = shape_edge_slot(mrb, shape, sym);
      if (edge->from == shape && edge->sym == sym) return edge->to;
      mrb_iv_shape *child = shape_find_child(shape, sym);
      if (child) {
        edge->from = shape;
        edge->sym = sym;
        edge->to = child;
        return child;
      }
    C
  end

  def self.variable(source)
    giv_compaction(source)
    shape_transition_cache(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, "  mrb_funcall_argv(mrb, mrb_obj_value(c), MRB_SYM(const_added), 1, &name);", <<~'C'.chomp.gsub(/^/, "  "))
      mrb_value mod = mrb_obj_value(c);
      if (mrb_obj_respond_to(mrb, mrb->module_class, MRB_SYM(__oruby_const_record))) {
        mrb_funcall_argv(mrb, mod, MRB_SYM(__oruby_const_record), 1, &name);
      }
      mrb_funcall_argv(mrb, mod, MRB_SYM(const_added), 1, &name);
    C
    replace(source, "    mrb_funcall_argv(mrb, mod, MRB_SYM(const_added), 1, &name);", <<~'C'.chomp.gsub(/^/, "    "))
      if (mrb_obj_respond_to(mrb, mrb->module_class, MRB_SYM(__oruby_const_record))) {
        mrb_funcall_argv(mrb, mod, MRB_SYM(__oruby_const_record), 1, &name);
      }
      mrb_funcall_argv(mrb, mod, MRB_SYM(const_added), 1, &name);
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "  "), <<~'C'.chomp.gsub(/^/, "  "))
      if (vt) {
        vt->set(mrb, v);
      }
    C
      if (vt) {
        vt->set(mrb, v);
      }
      else if (sym == MRB_GVSYM(VERBOSE)) {
        oruby_chilled_warning_refresh(mrb, v);
      }
    C
    replace(source, '  iv_del(mrb, mrb->globals, sym, NULL);', <<~'C'.chomp.gsub(/^/, "  "))
      iv_del(mrb, mrb->globals, sym, NULL);
      if (sym == MRB_GVSYM(VERBOSE)) oruby_chilled_warning_refresh(mrb, mrb_nil_value());
    C
    # instance_eval(string) (eval'd code under a singleton class): after the
    # receiver's singleton class, its class's own constants come before the
    # caller's lexical scopes, as CRuby (the ancestors come after them)
    replace(source, "  if (const_lookup(mrb, c, sym, &v, TRUE)) {\n    if (const_warn_deprecated(mrb, c, sym, v)) *cachep = FALSE;\n    return v;\n  }\n",
      <<~'C')
        if (const_lookup(mrb, c, sym, &v, TRUE)) {
          if (const_warn_deprecated(mrb, c, sym, v)) *cachep = FALSE;
          return v;
        }
        if (c->tt == MRB_TT_SCLASS && !MRB_PROC_CFUNC_P(proc) && (proc->body.irep->flags & ORUBY_IREP_EVAL)) {
          for (c2 = c->super; c2 && c2->tt == MRB_TT_ICLASS; c2 = c2->super) ;
          if (c2 && c2 != mrb->object_class && const_lookup(mrb, c2, sym, &v, TRUE)) {
            if (const_warn_deprecated(mrb, c2, sym, v)) *cachep = FALSE;
            return v;
          }
        }
    C
    replace(source, "  if (const_lookup(mrb, c, sym, &v, load)) return v;\n",
      "  if (const_lookup(mrb, c, sym, &v, load)) return v;\n" \
      "  if (c->tt == MRB_TT_SCLASS && !MRB_PROC_CFUNC_P(proc) && (proc->body.irep->flags & ORUBY_IREP_EVAL)) {\n" \
      "    for (c2 = c->super; c2 && c2->tt == MRB_TT_ICLASS; c2 = c2->super) ;\n" \
      "    if (c2 && c2 != mrb->object_class && const_lookup(mrb, c2, sym, &v, load)) return v;\n" \
      "  }\n")
    cvar_checks(source)
  end

  # class variables as CRuby: one read or written where the scope's class is
  # the top level's (the file, or a method or block written there, not a
  # `class Object` body) is a RuntimeError, and so is one an ancestor also
  # has: the subclass's copy is "overtaken" (Module#class_variable_get/set
  # included, as rb_cvar_get/set).
  def self.cvar_checks(source)
    replace(source, "  mrb_value v = mrb_nil_value();\n  mrb_bool given = FALSE;\n\n  while (c) {\n    if (iv_get(mrb, class_iv_ptr(c), sym, &v)) {\n      given = TRUE;\n    }\n    c = c->super;\n  }\n  if (given) return v;\n",
      <<~'C')
        mrb_value v = mrb_nil_value();
        mrb_bool given = FALSE;
        struct RClass *front = NULL, *target = NULL;

        while (c) {
          if (iv_get(mrb, class_iv_ptr(c), sym, &v)) {
            given = TRUE;
            if (!front) front = c;
            target = c;
          }
          c = c->super;
        }
        if (given) {
          oruby_cvar_overtaken(mrb, front, target, sym);
          return v;
        }
      C
    replace(source, "  struct RClass * cls = c;\n\n  while (c) {\n    iv_tbl *t = class_iv_ptr(c);\n    int pos = iv_get(mrb, t, sym, NULL);\n\n    if (pos) {\n",
      <<~'C')
        struct RClass * cls = c;

        while (c) {
          iv_tbl *t = class_iv_ptr(c);
          int pos = iv_get(mrb, t, sym, NULL);

          if (pos) {
            for (struct RClass *s = c->super; s; s = s->super) {
              if (iv_get(mrb, class_iv_ptr(s), sym, NULL)) oruby_cvar_overtaken(mrb, c, s, sym);
            }
      C
    replace(source, "mrb_value\nmrb_mod_cv_get(", <<~'C'.chomp)
      static struct RClass*
      oruby_cvar_origin(struct RClass *c)
      {
        return c->tt == MRB_TT_ICLASS ? c->c : c;
      }

      static void
      oruby_cvar_overtaken(mrb_state *mrb, struct RClass *front, struct RClass *target, mrb_sym sym)
      {
        if (front == target) return;
        front = oruby_cvar_origin(front);
        target = oruby_cvar_origin(target);
        if (front == target) return;
        mrb_raisef(mrb, E_RUNTIME_ERROR, "class variable %n of %v is overtaken by %v",
                   sym, mrb_obj_value(front), mrb_obj_value(target));
      }

      mrb_value
      mrb_mod_cv_get(
    C
    replace(source, "mrb_value\nmrb_vm_cv_get(mrb_state *mrb, mrb_sym sym)\n{\n  return mrb_mod_cv_get(mrb, cv_scope_class(mrb, mrb->c->ci->proc), sym);\n}\n",
      <<~'C')
        /* Whether the scope a class variable written in `p` is read from is the
           top level: walked as cv_scope_class(), a scope carrying Object is a
           `class Object` body, or the file's own proc (no upper), or a method
           or an eval string written in some other scope, which is then the
           one asked. */
        static mrb_bool
        oruby_cv_toplevel_p(mrb_state *mrb, const struct RProc *p)
        {
          for (; p && !MRB_PROC_CFUNC_P(p); p = p->upper) {
            if (!MRB_PROC_CREF_P(p) || MRB_PROC_GIVEN_P(p)) continue;
            struct RClass *c = MRB_PROC_TARGET_CLASS(p);
            if (!c || c->tt == MRB_TT_SCLASS) continue;
            if (c != mrb->object_class) return FALSE;
            if (p->flags & ORUBY_PROC_CLASS_BODY) return FALSE;
          }
          return TRUE;
        }

        static struct RClass*
        oruby_cv_class(mrb_state *mrb)
        {
          const struct RProc *p = mrb->c->ci->proc;
          struct RClass *c = cv_scope_class(mrb, p);
          if (c == mrb->object_class && oruby_cv_toplevel_p(mrb, p)) {
            mrb_raise(mrb, E_RUNTIME_ERROR, "class variable access from toplevel");
          }
          return c;
        }

        mrb_value
        mrb_vm_cv_get(mrb_state *mrb, mrb_sym sym)
        {
          return mrb_mod_cv_get(mrb, oruby_cv_class(mrb), sym);
        }
      C
    replace(source, "  mrb_mod_cv_set(mrb, cv_scope_class(mrb, mrb->c->ci->proc), sym, v);\n",
      "  mrb_mod_cv_set(mrb, oruby_cv_class(mrb), sym, v);\n")
  end

  def self.large_branches(source)
    # JMPLINK_START / prev_link chain-start fixes are superseded upstream (9a25aef43).
    # Keep split_statement_if for >32KB jumps in a single if statement body.
    replace(source, "static void\ncodegen(mrc_codegen_scope *s, mrc_node *tree, int val)\n", <<~'C')
      static mrc_bool
      split_statement_if(const pm_if_node_t *node)
      {
        /* Source size is a conservative heuristic for emitted jump distance. */
        return !node->subsequent && node->statements &&
          node->statements->body.size > 1 && node->base.location.length > 3800;
      }

      static void
      codegen_split_if(mrc_codegen_scope *s, const pm_if_node_t *node, int parent)
      {
        int rlev = s->rlev;
        if (++s->rlev > MRC_CODEGEN_LEVEL_MAX) {
          codegen_error(s, "too complex expression");
        }
        uint16_t guard = cursp();
        uint32_t skip = JMPLINK_START;
        if (parent >= 0) {
          genop_1(s, OP_LOADNIL, guard);
          skip = genjmp2_0(s, OP_JMPNOT, parent, 1);
        }
        codegen(s, node->predicate, VAL);
        dispatch(s, skip);
        const pm_node_list_t *body = &node->statements->body;
        for (size_t i = 0; i < body->size; i++) {
          mrc_node *statement = body->nodes[i];
          if (nint(statement) == PM_IF_NODE && split_statement_if((pm_if_node_t *)statement)) {
            codegen_split_if(s, (pm_if_node_t *)statement, guard);
          }
          else {
            skip = genjmp2_0(s, OP_JMPNOT, guard, 1);
            codegen(s, statement, NOVAL);
            dispatch(s, skip);
          }
        }
        pop();
        s->rlev = rlev;
      }

      static void
      codegen(mrc_codegen_scope *s, mrc_node *tree, int val)
    C
    replace(source, "        CAST(if);\n        predicate = (mrc_node *)cast->predicate;", <<~'C'.chomp.gsub(/^/, "        "))
      CAST(if);
      if (!val && split_statement_if(cast)) {
        codegen_split_if(s, cast, -1);
        break;
      }
      predicate = (mrc_node *)cast->predicate;
    C
  end

  # mruby (58dafcdb7) appends a regexp literal's encoding letter to its
  # options string: Regexp.compile("a", "in"). oruby's Regexp is MRI's,
  # whose Regexp.new rejects any letter but i, m and x there, so the letter
  # goes as a third argument, as before, which only a literal passes
  def self.regexp_encoding_arg(source)
    replace(source, "  p2[p2_len] = '\\0';\n}\n", <<~'C')
        p2[p2_len] = '\0';
      }

      /* oruby: move the encoding letter regex_set_flags put last in p2 to p3 */
      static void
      oruby_regex_enc_split(pm_node_flags_t flags, char *p2, char *p3)
      {
        size_t len = strlen(p2);
        p3[0] = p3[1] = '\0';
        if (len && (flags & (PM_REGULAR_EXPRESSION_FLAGS_ASCII_8BIT | PM_REGULAR_EXPRESSION_FLAGS_EUC_JP |
                             PM_REGULAR_EXPRESSION_FLAGS_WINDOWS_31J | PM_REGULAR_EXPRESSION_FLAGS_UTF_8))) {
          p3[0] = p2[len - 1];
          p2[len - 1] = '\0';
        }
      }
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "        "), <<~'C'.chomp.gsub(/^/, "        "))
      char p2[5];
      regex_set_flags(cast->base.flags, p2);
      int sym = new_sym(s, MRC_SYM_1(Regexp));
    C
      char p2[5], p3[2];
      regex_set_flags(cast->base.flags, p2);
      oruby_regex_enc_split(cast->base.flags, p2, p3);
      int sym = new_sym(s, MRC_SYM_1(Regexp));
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "        "), <<~'C'.chomp.gsub(/^/, "        "))
      if (p2[0]) { /* opt */
        off = new_lit_cstr(s, p2);
        genop_2(s, OP_STRING, cursp(), off);
        push();
        argc++;
      }
    C
      if (p2[0] || p3[0]) {
        if (p2[0]) { /* opt */
          off = new_lit_cstr(s, p2);
          genop_2(s, OP_STRING, cursp(), off);
        }
        else {
          genop_1(s, OP_LOADNIL, cursp());
        }
        push();
        argc++;
        if (p3[0]) { /* enc */
          genop_2(s, OP_STRING, cursp(), new_lit_cstr(s, p3));
          push();
          argc++;
        }
      }
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "        "), <<~'C'.chomp.gsub(/^/, "        "))
      char p2[5];
      regex_set_flags(cast->base.flags, p2);
      if (p2[0]) { /* opt */
        genop_2(s, OP_STRING, cursp(), new_lit_cstr(s, p2));
        push();
        argc++;
      }
    C
      char p2[5], p3[2];
      regex_set_flags(cast->base.flags, p2);
      oruby_regex_enc_split(cast->base.flags, p2, p3);
      if (p2[0] || p3[0]) {
        if (p2[0]) { /* opt */
          genop_2(s, OP_STRING, cursp(), new_lit_cstr(s, p2));
        }
        else {
          genop_1(s, OP_LOADNIL, cursp());
        }
        push();
        argc++;
        if (p3[0]) { /* enc */
          genop_2(s, OP_STRING, cursp(), new_lit_cstr(s, p3));
          push();
          argc++;
        }
      }
    C
  end

  # A Hash literal with `**`, or keywords with more than one `**h`, ends in an
  # OP_HASHADD (of no pairs when a `**` is last): see hash_splat.
  def self.literal_splat(source)
    replace(source, <<~'C'.gsub(/^/, "  "), <<~'C'.gsub(/^/, "  "))
      if (update) {
        if (val && len > 0) {
    C
      if (update) {
        if (val && len == 0 && (nint(tree) == PM_HASH_NODE || elements.size > 1)) {
          pop();
          genop_2(s, OP_HASHADD, cursp(), 0);
          push();
        }
        if (val && len > 0) {
    C
  end

  # a, b = obj and (a, b), c = obj, 1 convert with #to_ary as MRI does, by
  # mruby's own MRC_CALL_TO_ARY, calling ORuby's hidden Kernel method in place
  # of Object.__masgn_ary, which only MRB_USE_TO_ARY defines. Set here and not
  # in the build configurations: the mrbc that compiles mruby's own mrblib is
  # built from the unpatched source with the same defines
  def self.masgn_to_ary(source)
    replace(source, "#ifdef MRC_CALL_TO_ARY\n/* Leave the array", "#define MRC_CALL_TO_ARY\n#ifdef MRC_CALL_TO_ARY\n/* Leave the array")
    replace(source, '  static const char mid[] = "__masgn_ary";', <<~'C'.chomp.gsub(/^/, "  "))
      const char *mid = nested ? "__oruby_ary_of" : "__oruby_masgn_ary"; /* 43_source_range.rb tells them apart */
      static const char mod[] = "Kernel";
    C
    replace(source, "  genop_1(s, OP_OCLASS, reg);\n  push();\n  gen_move(s, cursp(), rhs, 1);", <<~'C'.chomp.gsub(/^/, "  "))
      genop_1(s, OP_OCLASS, reg);
      genop_2(s, OP_GETMCNST, reg, new_sym(s, nsym(s->c->p, (const uint8_t*)mod, sizeof(mod)-1)));
      push();
      gen_move(s, cursp(), rhs, 1);
    C
    replace(source, "gen_masgn_ary(mrc_codegen_scope *s, int rhs)\n", "gen_masgn_ary(mrc_codegen_scope *s, int rhs, mrc_bool nested)\n")
    replace(source, "new_sym(s, nsym(s->c->p, (const uint8_t*)mid, sizeof(mid)-1)), 1);", "new_sym(s, nsym(s->c->p, (const uint8_t*)mid, strlen(mid))), 1);")
    # an Array literal (its assignment's value is used) needs no call
    replace(source, "  gen_masgn_ary(s, rhs);\n  base = cursp();\n  push(); held = 1;             /* kept until the targets are filled */\n", <<~'C'.gsub(/^(?=.)/, "  "))
      if (nint(tree) != PM_MULTI_WRITE_NODE || nint(cast->value) != PM_ARRAY_NODE) {
        gen_masgn_ary(s, rhs, nint(tree) != PM_MULTI_WRITE_NODE);
        base = cursp();
        push(); held = 1;             /* kept until the targets are filled */
      }
    C
  end

  def self.implicit_rest(source)
    masgn_to_ary(source)
    literal_splat(source)
    large_branches(source)
    regexp_encoding_arg(source)
    # `if x.nil?` calls #nil? as MRI does, not an OP_JMPNIL that skips it:
    # Arel's nodes (Casted, Quoted) redefine nil?, and folded it turned
    # where.not(col: nil) into "col != NULL"
    replace(source, "        if (mid == sym_nil_p && n->arguments == NULL &&",
      "        if (0 && mid == sym_nil_p && n->arguments == NULL &&")
    source.gsub!('#include "../include/', '#include "')
    replace(source, '#include <assert.h>', "#include <assert.h>\n#include <stdatomic.h>\n#define MRC_TARGET_MRUBY 1\n#include <mruby.h>\n#include \"oruby-vm-compat.h\"\n\nstatic _Atomic int oruby_chilled_options;\nvoid oruby_compiler_literal_options(int options) { atomic_store(&oruby_chilled_options, options); }")
    replace(source, '              genop_3(s, OP_SEND, cursp(), new_sym(s, MRC_OPSYM_2(eqq)), 1);', <<~'C'.chomp.gsub(/^/, "              "))
      static const uint8_t case_equal[] = "__oruby_case_equal";
      genop_3(s, OP_SEND, cursp(), new_sym(s, nsym(s->c->p, case_equal, sizeof(case_equal)-1)), 1);
    C
    replace(source, '  genop_3(s, OP_SEND, reg, new_sym(s, MRC_SYM_1(deconstruct)), 0);', <<~'C'.chomp.gsub(/^/, "  "))
      genop_3(s, OP_SEND, reg, new_sym(s, MRC_SYM_1(deconstruct)), 0);
      static const uint8_t deconstructed[] = "__oruby_deconstructed";
      genop_3(s, OP_SEND, reg, new_sym(s, nsym(s->c->p, deconstructed, sizeof(deconstructed)-1)), 0);
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "        "), <<~'C'.chomp.gsub(/^/, "        "))
      push_n(2); pop_n(2); /* space for one arg and a block */
      pop();
      genop_3(s, OP_SEND, cursp(), new_sym(s, MRC_SYM_1(__case_eqq)), 1);
    C
      push_n(2); pop_n(2); /* space for one arg and a block */
      pop();
      static const uint8_t rescue_match[] = "__oruby_rescue_splat";
      genop_3(s, OP_SEND, cursp(), new_sym(s, nsym(s->c->p, rescue_match, sizeof(rescue_match)-1)), 1);
    C
    replace(source, "        err_begin = s->pc;\n        /* rescue */", <<~'C'.chomp.gsub(/^/, "        "))
      err_begin = s->pc;
      /* Exceptions from evaluating a rescue expression inherit this cause. */
      genop_2(s, OP_SETGV, exc, new_sym(s, MRC_SYM_2(errinfo)));
      /* rescue */
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "      "), <<~'C'.chomp.gsub(/^/, "      "))
      } else {
        /* anonymous rest (*) or implicit rest from a trailing comma (|a,|) */
        pm_constant_id_t astr = MRC_OPSYM_2(mul);
        mrc_constant_id_list_append(s, lv, astr);
    C
      } else {
        /* Retain the destructuring slot and distinguish it for reflection. */
        static const uint8_t implicit[] = "__oruby_implicit_rest";
        pm_constant_id_t astr = nint(parameters->rest) == PM_IMPLICIT_REST_NODE
          ? nsym(s->c->p, implicit, sizeof(implicit) - 1)
          : MRC_OPSYM_2(mul);
        mrc_constant_id_list_append(s, lv, astr);
    C
    replace(source, "        genop_2(s, OP_STRING, cursp(), off);\n        push();\n      }\n      break;\n    }\n    case PM_X_STRING_NODE:", <<~'C'.chomp.gsub(/^(?=.)/, "    "))
          genop_2(s, OP_STRING, cursp(), off);
          int options = atomic_load(&oruby_chilled_options);
          if (!(options & 1) && !(tree->flags & (PM_STRING_FLAGS_MUTABLE | PM_STRING_FLAGS_FROZEN))) {
            genop_3(s, OP_DEBUG, cursp(), ORUBY_CHILLED_DEBUG_TAG, (options >> 1) & 1);
          }
          push();
        }
        break;
      }
      case PM_X_STRING_NODE:
    C
    replace(source, "      if (nt == PM_INTERPOLATED_SYMBOL_NODE) {\n        if (val) {", <<~'C'.chomp.gsub(/^/, "      "))
      if (val && nt == PM_INTERPOLATED_STRING_NODE &&
          !(tree->flags & (PM_INTERPOLATED_STRING_NODE_FLAGS_MUTABLE | PM_INTERPOLATED_STRING_NODE_FLAGS_FROZEN))) {
        int options = atomic_load(&oruby_chilled_options);
        if (!(options & 1)) {
          size_t part = 0;
          while (part < size && nint(nodes[part]) == PM_STRING_NODE) part++;
          if (part == size) genop_3(s, OP_DEBUG, cursp() - 1, ORUBY_CHILLED_DEBUG_TAG, (options >> 1) & 1);
        }
      }
      if (nt == PM_INTERPOLATED_SYMBOL_NODE) {
        if (val) {
    C
    # a variable-like call (no receiver, arguments or parentheses) is the n=0
    # form of OP_SSEND, not OP_SSEND0: go-mrb.c's raise hook tells it from
    # foo() for MRI's NameError "undefined local variable or method"
    replace(source, "    if (!blk && n == 0 && nk == 0) {\n      genop_2(s, OP_SSEND0, cursp(), new_sym(s, sym));\n    }",
      "    if (!blk && n == 0 && nk == 0) {\n" \
      "      if (PM_NODE_TYPE_P(tree, PM_CALL_NODE) && PM_NODE_FLAG_P(tree, PM_CALL_NODE_FLAGS_VARIABLE_CALL))\n" \
      "        genop_3(s, OP_SSEND, cursp(), new_sym(s, sym), 0);\n" \
      "      else\n" \
      "        genop_2(s, OP_SSEND0, cursp(), new_sym(s, sym));\n" \
      "    }")
  end

  def self.chilled_mutation(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <mruby/hash.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, "MRB_API void\nmrb_check_frozen(mrb_state", <<~'C'.chomp)
      void
      oruby_chilled_warning_refresh(mrb_state *mrb, mrb_value verbose)
      {
        struct RClass *kernel = mrb->kernel_module;
        if (!kernel) return;
        kernel->flags &= ~(ORUBY_KERNEL_CHILLED_WARNING | ORUBY_KERNEL_UNUSED_BLOCK_WARNING);
        if (mrb_nil_p(verbose) || !mrb_class_defined_id(mrb, MRB_SYM(Warning))) return;
        mrb_value warning = mrb_const_get(mrb, mrb_obj_value(mrb->object_class), MRB_SYM(Warning));
        if (!mrb_module_p(warning)) return;
        mrb_value settings = mrb_iv_get(mrb, warning, MRB_IVSYM(settings));
        mrb_value category = mrb_symbol_value(MRB_SYM(deprecated));
        mrb_bool enabled = mrb_hash_p(settings) && mrb_hash_key_p(mrb, settings, category)
          ? mrb_test(mrb_hash_get(mrb, settings, category)) : mrb_test(verbose);
        if (enabled) kernel->flags |= ORUBY_KERNEL_CHILLED_WARNING;
        category = mrb_symbol_value(MRB_SYM(strict_unused_block));
        enabled = mrb_hash_p(settings) && mrb_hash_key_p(mrb, settings, category)
          ? mrb_test(mrb_hash_get(mrb, settings, category)) : mrb_test(verbose);
        if (enabled) kernel->flags |= ORUBY_KERNEL_UNUSED_BLOCK_WARNING;
      }

      void
      oruby_chilled_warn(mrb_state *mrb, struct RBasic *obj)
      {
        mrb_value category = mrb_symbol_value(MRB_SYM(deprecated));
        if (!mrb_obj_respond_to(mrb, mrb_class(mrb, mrb_obj_value(mrb->kernel_module)), MRB_SYM(__oruby_warn_here))) return;
        int arena = mrb_gc_arena_save(mrb);
        mrb_value origin = mrb_iv_get(mrb, mrb_obj_value(obj), MRB_SYM(__oruby_frozen_origin));
        mrb_value message = mrb_string_p(origin)
          ? mrb_format(mrb, "literal string will be frozen in the future\n%v: info: the string was created here", origin)
          : mrb_str_new_lit(mrb, "literal string will be frozen in the future (run with --debug-frozen-string-literal for more information)");
        mrb_funcall_id(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_warn_here), 2,
                       message, category);
        mrb_gc_arena_restore(mrb, arena);
      }

      MRB_API void
      mrb_check_frozen(mrb_state
    C
    replace(source, "    mrb_frozen_error(mrb, o);\n  }\n}", <<~'C'.chomp.gsub(/^/, ""))
          mrb_frozen_error(mrb, o);
        }
        struct RBasic *obj = o;
        if (mrb_unlikely((obj->flags & (ORUBY_STRING_CHILLED | ORUBY_STRING_TEMP_LOCK)) && obj->tt == MRB_TT_STRING)) {
          if (obj->flags & ORUBY_STRING_TEMP_LOCK) mrb_raise(mrb, E_RUNTIME_ERROR, "can't modify string; temporarily locked");
          oruby_chilled_mutation(mrb, obj);
        }
      }
    C
  end

  def self.chilled_uplus(source)
    unicode_tables(source, "str_alnum.h")
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <mruby/variable.h>\n#include \"oruby-vm-compat.h\"")
    # MRI's words, in String#ord, #codepoints and #tr
    source.gsub!('"invalid UTF-8 byte sequence"', '"invalid byte sequence in UTF-8"') or
      raise "mruby: the invalid UTF-8 message is gone"
    # String#clear leaves the string NUL-terminated, as MRI's (a C extension
    # reads RSTRING_PTR as a C string)
    replace(source, "  mrb_str_modify(mrb, s);\n  RSTR_SET_LEN(s, 0);\n  return self;\n",
      "  mrb_str_modify(mrb, s);\n  RSTR_SET_LEN(s, 0);\n  RSTR_PTR(s)[0] = '\\0';\n  return self;\n")
    replace(source, "  if (mrb_frozen_p(mrb_obj_ptr(str))) {\n    return str_copy_with_class(mrb, str);", <<~'C'.chomp.gsub(/^/, "  "))
      if (mrb_frozen_p(mrb_obj_ptr(str)) || (mrb_basic_ptr(str)->flags & ORUBY_STRING_CHILLED)) {
        /* with the encoding's tag, which oruby keeps in an ivar */
        mrb_value tag = mrb_iv_get(mrb, str, MRB_SYM(__encoding));
        str = str_copy_with_class(mrb, str);
        if (!mrb_nil_p(tag)) mrb_iv_set(mrb, str, MRB_SYM(__encoding), tag);
        return str;
    C
  end

  def self.fiber_root_transfer(source)
    replace(source, '"resuming transferred fiber"', '"attempt to resume a transferring fiber"')
    replace(source, '  case MRB_FIBER_RUNNING:' + "\n  case MRB_FIBER_RESUMED:", <<~'C'.chomp.gsub(/^/, "  "))
      case MRB_FIBER_SUSPENDED:
        if (!resume) return fiber_error(mrb, "attempt to transfer to a yielding fiber");
        break;
      case MRB_FIBER_RUNNING:
      case MRB_FIBER_RESUMED:
    C
    replace(source, '  fiber_switch_context(mrb, c);' + "\n  if (status == MRB_FIBER_CREATED) {", <<~'C'.chomp.gsub(/^/, "  "))
      /* A chain of transfers shares the nested VM that the root entered. */
      if (!resume && !vmexec && old_c->vmexec && (!old_c->prev || old_c->prev == mrb->root_c)) {
        old_c->vmexec = FALSE;
        c->vmexec = TRUE;
      }
      fiber_switch_context(mrb, c);
      if (status == MRB_FIBER_CREATED) {
    C
    replace(source, '  fiber_check_cfunc_recursive(mrb, mrb->c);', <<~'C'.chomp.gsub(/^/, "  "))
      /* A nested VM can drive a transfer while the root's C frames stay
         on their own stack. Non-root callers still need the normal guard. */
      mrb_bool drive = FALSE;
      if (mrb->c == mrb->root_c) {
        for (mrb_callinfo *ci = mrb->c->ci; ci >= mrb->c->cibase; --ci) {
          if (ci->cci > 0) { drive = TRUE; break; }
        }
      }
      else if (mrb->c->prev && c != mrb->root_c) {
        /* The target will return through this fiber to its resumer. */
        fiber_check_cfunc(mrb, mrb->c);
      }
      else if (c != mrb->root_c) {
        fiber_check_cfunc_recursive(mrb, mrb->c);
      }
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "  "), <<~'C'.chomp.gsub(/^/, "  "))
      if (c == mrb->root_c) {
        fiber_leave(mrb, c);
        fiber_switch_context(mrb, c);
        MARK_CONTEXT_MODIFY(c);
        return fiber_result(mrb, a, len);
      }
    C
      if (c == mrb->root_c) {
        struct mrb_context *from = mrb->c;
        struct mrb_context *driver = from;
        while (driver != c && driver->prev && driver->prev != c) driver = driver->prev;
        if (driver != c && driver->vmexec) {
          driver->vmexec = FALSE;
          c->ci->cci = CINFO_RESUMED;
        }
        else {
          fiber_check_cfunc_recursive(mrb, from);
        }
        fiber_leave(mrb, c);
        fiber_switch_context(mrb, c);
        MARK_CONTEXT_MODIFY(c);
        return fiber_result(mrb, a, len);
      }
    C
    replace(source, '  return fiber_switch(mrb, self, len, a, FALSE, FALSE);',
      '  return fiber_switch(mrb, self, len, a, FALSE, drive);')
    fiber_keywords(source)
  end

  # Keywords given to the resume or transfer that starts a fiber reach its
  # block as keywords. mrb_get_args counts their Hash as the last argument
  # and clears ci->kw, so it is read before.
  def self.fiber_keywords(source)
    replace(source, "fiber_switch(mrb_state *mrb, mrb_value self, mrb_int len, const mrb_value *a, mrb_bool resume, mrb_bool vmexec)\n{",
      "fiber_switch(mrb_state *mrb, mrb_value self, mrb_int len, const mrb_value *a, mrb_bool kw, mrb_bool resume, mrb_bool vmexec)\n{")
    replace(source, "  return fiber_switch(mrb, fib, len, a, TRUE, TRUE);", "  return fiber_switch(mrb, fib, len, a, FALSE, TRUE, TRUE);")
    replace(source, "  return fiber_switch(mrb, self, len, a, TRUE, vmexec);", "  return fiber_switch(mrb, self, len, a, kw, TRUE, vmexec);")
    replace(source, "  return fiber_switch(mrb, self, len, a, FALSE, drive);", "  return fiber_switch(mrb, self, len, a, kw, FALSE, drive);")
    replace(source, "/* This function must be called as `return fiber_switch(...)` */", <<~'C'.chomp)
      /* whether the running method was given (non-empty) keywords */
      static mrb_bool
      fiber_keywords_p(mrb_state *mrb)
      {
        mrb_callinfo *ci = mrb->c->ci;
        if (!ci->kw) return FALSE;
        mrb_value kdict = ci->stack[mrb_ci_bidx(ci)-1];
        return mrb_hash_p(kdict) && mrb_hash_size(mrb, kdict) > 0;
      }

      /* This function must be called as `return fiber_switch(...)` */
    C
    %w[resume transfer].each do |name|
      source.sub!(/^fiber_#{name}\(mrb_state \*mrb, mrb_value self\)\n\{.*?(?=^  mrb_get_args)/m) { |head| "#{head}  mrb_bool kw = fiber_keywords_p(mrb);\n" } or
        raise "fiber_#{name}: arguments not found"
    end
    replace(source, "    if (len >= 15) {\n      mrb_stack_extend(mrb, 3);", <<~'C'.chomp.gsub(/^/, "    "))
      mrb_value kdict = mrb_nil_value();
      if (kw && len > 0) kdict = a[--len];
      else kw = FALSE;
      if (len >= 15) {
        mrb_stack_extend(mrb, 4);
    C
    replace(source, "      mrb_stack_extend(mrb, len+2); /* for receiver and (optional) block */",
      "      mrb_stack_extend(mrb, len+3); /* for receiver, (optional) keywords and block */")
    replace(source, "    c->cibase->n = (uint8_t)len;", <<~'C'.chomp.gsub(/^/, "    "))
      c->cibase->n = (uint8_t)len;
      if (kw) {
        mrb_value *k = c->stbase + 1 + (len == 15 ? 1 : len);
        k[0] = kdict;
        k[1] = mrb_nil_value();
        c->cibase->kw = TRUE;
      }
    C
  end

  def self.class_method_definitions(source)
    # Resolve module_function scope before enforcing private instance methods.
    # The singleton copy keeps its own public visibility.
    replace(source, <<~'C'.gsub(/^/, "  "), "  if ((flags & MT_VMASK) == MT_VDEFAULT) {\n")
      if (mid == MRB_SYM(initialize) ||
          mid == MRB_SYM(initialize_copy) ||
          mid == MRB_SYM(initialize_dup) ||
          mid == MRB_SYM(initialize_clone) ||
          mid == MRB_SYM_Q(respond_to_missing)) {
        MRB_SET_VISIBILITY_FLAGS(flags, MRB_METHOD_PRIVATE_FL);
      }
      else if ((flags & MT_VMASK) == MT_VDEFAULT) {
    C
    replace(source, "  mt_put(mrb, h, mid, flags, ptr);\n  if (!mrb->bootstrapping) {", <<~'C'.chomp.gsub(/^/, "  "))
      if (named->tt != MRB_TT_SCLASS &&
          (mid == MRB_SYM(initialize) || mid == MRB_SYM(initialize_copy) ||
           mid == MRB_SYM(initialize_dup) || mid == MRB_SYM(initialize_clone) ||
           mid == MRB_SYM_Q(respond_to_missing))) {
        MRB_SET_VISIBILITY_FLAGS(flags, MRB_METHOD_PRIVATE_FL);
      }
      mt_put(mrb, h, mid, flags, ptr);
      if (!mrb->bootstrapping) {
    C
    # Keep initialize and its block in the VM. Only the allocator changes.
    replace(source, "OP_SSEND     R4  :allocate  n=0", "OP_SSEND     R4  :__oruby_allocate_instance  n=0")
    replace(source, "MRB_PRESYM_DEFINE_VAR_AND_INITER(new_syms, 2, MRB_SYM(allocate), MRB_SYM(initialize))",
      "MRB_PRESYM_DEFINE_VAR_AND_INITER(new_syms, 2, MRB_SYM(__oruby_allocate_instance), MRB_SYM(initialize))")
    replace(source, "  MRB_PRESYM_INIT_SYMBOLS(mrb, new_syms);", <<~'C'.chomp.gsub(/^/, "  "))
      MRB_PRESYM_INIT_SYMBOLS(mrb, new_syms);
      mrb_define_private_method_id(mrb, cls, MRB_SYM(__oruby_allocate_instance), mrb_instance_alloc, MRB_ARGS_NONE());
    C
  end

  def self.inherited_visibility(source)
    replace(source, "mrb_method_t\nmrb_vm_find_method(mrb_state *mrb,", <<~'C'.chomp)
      static mrb_value
      oruby_visibility_entry(mrb_state *mrb, mrb_value self)
      {
        mrb_raise(mrb, E_RUNTIME_ERROR, "unresolved inherited method");
      }

      void
      oruby_set_inherited_visibility(mrb_state *mrb, struct RClass *c, mrb_sym mid, uint32_t visibility)
      {
        mrb_method_t m;
        MRB_METHOD_FROM_FUNC(m, oruby_visibility_entry);
        m.flags |= ORUBY_METHOD_VISIBILITY_ONLY;
        MRB_METHOD_SET_VISIBILITY(m, visibility);
        mrb_define_method_raw(mrb, c, mid, m);
      }

      /* Reflection reports the class that declared visibility. The VM keeps
         the implementation owner so a super in the body starts there. */
      struct RClass *
      oruby_visibility_owner(mrb_state *mrb, struct RClass *c, struct RClass *implementation, mrb_sym mid)
      {
      #ifdef MRB_USE_REFINEMENTS
        if (MRB_CLASS_REFINEMENT_P(implementation)) return implementation;
      #endif
        for (; c && c != implementation; c = c->super) {
          union mrb_mt_ptr ptr;
          uint32_t flags;
          if (!c->mt || !mt_get(mrb, c->mt, mid, &ptr, &flags)) continue;
          if (flags & ORUBY_METHOD_VISIBILITY_ONLY) return c;
          break;
        }
        return implementation;
      }

      mrb_method_t
      mrb_vm_find_method(mrb_state *mrb,
    C
    replace(source, <<~'C'.chomp.gsub(/^(?=.)/, "  "), <<~'C'.chomp.gsub(/^(?=.)/, "  "))
      while (c) {
        mrb_mt_tbl *h = c->mt;

        if (h) {
          union mrb_mt_ptr ptr;
          uint32_t flags;
          if (mt_get(mrb, h, mid, &ptr, &flags)) {
            if (ptr.proc == 0) break;
            *cp = c;
            m = create_method_value(mrb, flags, ptr);
    C
      uint32_t visibility = MT_VDEFAULT;
      while (c) {
        mrb_mt_tbl *h = c->mt;

        if (h) {
          union mrb_mt_ptr ptr;
          uint32_t flags;
          if (mt_get(mrb, h, mid, &ptr, &flags)) {
            if (ptr.proc == 0) break;
            if (flags & ORUBY_METHOD_VISIBILITY_ONLY) {
              if (visibility == MT_VDEFAULT) visibility = flags & MT_VMASK;
              c = c->super;
              continue;
            }
            if (visibility != MT_VDEFAULT) MRB_SET_VISIBILITY_FLAGS(flags, visibility);
            *cp = c;
            m = create_method_value(mrb, flags, ptr);
    C
    replace(source, "  uint32_t flags;\n\n  while (c) {\n    struct RClass *key = c;",
      "  uint32_t flags;\n  uint32_t visibility = MT_VDEFAULT;\n\n  while (c) {\n    struct RClass *key = c;")
    replace(source, '        return create_method_value(mrb, flags, ptr);',
      "        if (visibility != MT_VDEFAULT) MRB_SET_VISIBILITY_FLAGS(flags, visibility);\n" \
      "        return create_method_value(mrb, flags, ptr);")
    replace(source, <<~'C'.chomp.gsub(/^/, "    "), <<~'C'.chomp.gsub(/^/, "    "))
      if (h && mt_get(mrb, h, mid, &ptr, &flags)) {
        if (ptr.proc == 0) break;
        *cp = c;
        return create_method_value(mrb, flags, ptr);
      }
    C
      if (h && mt_get(mrb, h, mid, &ptr, &flags)) {
        if (ptr.proc == 0) break;
        if (flags & ORUBY_METHOD_VISIBILITY_ONLY) {
          if (visibility == MT_VDEFAULT) visibility = flags & MT_VMASK;
          c = c->super;
          continue;
        }
        if (visibility != MT_VDEFAULT) MRB_SET_VISIBILITY_FLAGS(flags, visibility);
        *cp = c;
        return create_method_value(mrb, flags, ptr);
      }
    C
  end

  def self.refinement(source)
    # CRuby names the `using` it refuses
    replace(source, 'mrb_raise(mrb, E_RUNTIME_ERROR, "using is not permitted in a proc with refinements");', <<~'C'.chomp)
      mrb_raisef(mrb, E_RUNTIME_ERROR, "%s is not permitted in a proc with refinements",
                       mrb_module_p(mrb->c->ci->stack[0]) || mrb_class_p(mrb->c->ci->stack[0]) ? "Module#using" : "main.using");
    C
    replace(source, <<~'C'.chomp.gsub(/^/, "  "), <<~'C'.chomp.gsub(/^/, "  "))
      if (!mrb_class_p(target) && !mrb_module_p(target)) {
        mrb_raisef(mrb, E_TYPE_ERROR, "wrong argument type %C (expected Class or Module)", mrb_obj_class(mrb, target));
      }
    C
      if (!mrb_class_p(target) && !mrb_module_p(target) && !mrb_sclass_p(target)) {
        mrb_raisef(mrb, E_TYPE_ERROR, "wrong argument type %C (expected Class or Module)", mrb_obj_class(mrb, target));
      }
    C
    # CRuby warns that a module's own ancestors are not imported
    replace(source, "    arg.from = mrb_class_ptr(argv[i]);\n", <<~'C'.gsub(/^/, "    "))
      arg.from = mrb_class_ptr(argv[i]);
      if ((arg.from->super || (arg.from->flags & MRB_FL_CLASS_IS_PREPENDED)) &&
          mrb_respond_to(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_warn_here))) {
        mrb_funcall_id(mrb, mrb_obj_value(mrb->kernel_module), MRB_SYM(__oruby_warn_here), 1,
          mrb_format(mrb, "%v has ancestors, but Refinement#import_methods doesn't import their methods", argv[i]));
      }
    C
    replace(source, '  struct RProc *np = MRB_OBJ_ALLOC(mrb, MRB_TT_PROC, mrb->proc_class);',
      '  struct RProc *np = MRB_OBJ_ALLOC(mrb, MRB_TT_PROC, mrb_obj_class(mrb, self));')
    replace(source, '  if (MRB_PROC_CFUNC_P(p) || MRB_PROC_ALIAS_P(p) || (MRB_PROC_SCOPE_P(p) && MRB_PROC_STRICT_P(p))) {',
      "  if (MRB_PROC_CFUNC_P(p) || MRB_PROC_ALIAS_P(p) || (MRB_PROC_SCOPE_P(p) && MRB_PROC_STRICT_P(p)) ||\n" \
      "      mrb_iv_defined(mrb, self, MRB_IVSYM(__oruby_method)) ||\n" \
      "      mrb_iv_defined(mrb, self, MRB_IVSYM(__oruby_symproc))) {")
  end

  # Symbols keyed by bytes and encoding, as CRuby's: "Vπ".b.to_sym is not
  # :"Vπ". The encoding of a symbol whose name needs one (String#to_sym of a
  # non-UTF-8 name, a name in non-UTF-8 source) is a slot, 1..63, in the
  # spare sym_flags bits; slot 0 is the default (UTF-8 / US-ASCII), which is
  # every symbol C code interns. The slot is passed down the lookup and
  # compared with the name, so a raise leaves nothing behind. Slots name
  # encodings in a process-wide table (the names are kept for good).
  def self.symbol_encodings(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <pthread.h>\n#include \"oruby-vm-compat.h\"")
    presym_hash_find(source)
    replace(source, "      if (len > 1) return len;\n", "      if (len > 1 && oruby_uni_printable(mrb_utf8_decode(p, e, &len))) return len;\n")
    replace(source, "#define SYM_FL_MARK     0x02  /* marked during symbol GC */\n", <<~'C')
      #define SYM_FL_MARK     0x02  /* marked during symbol GC */
      #define ORUBY_SYM_ENC_SHIFT 2
      #define ORUBY_SYM_ENC_MASK  0x3f

      static char oruby_sym_enc_names[ORUBY_SYM_ENC_MASK + 1][32];
      static int oruby_sym_enc_count;
      static pthread_mutex_t oruby_sym_enc_lock = PTHREAD_MUTEX_INITIALIZER;
      _Thread_local uint8_t oruby_load_sym_slot;
      static _Thread_local const char *oruby_eval_src;
      static _Thread_local size_t oruby_eval_src_len;
      static _Thread_local const char *oruby_eval_src_enc;

      uint8_t
      oruby_sym_enc_slot(const char *name)
      {
        if (!name || !*name || strcmp(name, "UTF-8") == 0 || strcmp(name, "US-ASCII") == 0) return 0;
        if (strlen(name) >= sizeof(oruby_sym_enc_names[0])) return 0;
        uint8_t slot = 0;
        pthread_mutex_lock(&oruby_sym_enc_lock);
        for (int i = 1; i <= oruby_sym_enc_count; i++) {
          if (strcmp(oruby_sym_enc_names[i], name) == 0) { slot = (uint8_t)i; break; }
        }
        if (!slot && oruby_sym_enc_count < ORUBY_SYM_ENC_MASK) {
          slot = (uint8_t)++oruby_sym_enc_count;
          strcpy(oruby_sym_enc_names[slot], name);
        }
        pthread_mutex_unlock(&oruby_sym_enc_lock);
        return slot;
      }

      const char*
      oruby_sym_enc_name(uint8_t slot)
      {
        if (slot == 0 || slot > ORUBY_SYM_ENC_MASK) return NULL;
        return oruby_sym_enc_names[slot][0] ? oruby_sym_enc_names[slot] : NULL;
      }

      /* eval of a string in another encoding than UTF-8: the compiler reads
         the `len` bytes at `src` in it (compile.c asks with what it parses).
         Every parse takes the hint away, its own or not, so one left by an
         eval that raised before parsing is gone by the next. */
      void
      oruby_eval_source_encoding_set(const char *src, size_t len, const char *enc)
      {
        oruby_eval_src = src;
        oruby_eval_src_len = len;
        oruby_eval_src_enc = enc;
      }

      const char*
      oruby_eval_source_encoding_take(const char *src, size_t len)
      {
        const char *enc = (oruby_eval_src && src == oruby_eval_src && len == oruby_eval_src_len) ? oruby_eval_src_enc : NULL;
        oruby_eval_src = NULL;
        oruby_eval_src_enc = NULL;
        return enc;
      }
    C
    replace(source, "sym_check(mrb_state *mrb, const char *name, size_t len, mrb_sym i)\n{\n  const char *tagged_ptr = mrb->symtbl[i];\n  if (tagged_ptr == NULL) return FALSE;  /* tombstone (freed by symbol GC) */\n",
      "sym_check(mrb_state *mrb, const char *name, size_t len, mrb_sym i, uint8_t slot)\n{\n  const char *tagged_ptr = mrb->symtbl[i];\n  if (tagged_ptr == NULL) return FALSE;  /* tombstone (freed by symbol GC) */\n" \
      "  if (((mrb->sym_flags[i] >> ORUBY_SYM_ENC_SHIFT) & ORUBY_SYM_ENC_MASK) != slot) return FALSE;\n")
    n = source.scan("sym_check(mrb, name, len, i)").size
    raise "ORubyVMCompat: sym_check calls #{n}" unless n == 2
    source.gsub!("sym_check(mrb, name, len, i)", "sym_check(mrb, name, len, i, slot)")
    replace(source, "find_symbol_linear(mrb_state *mrb, const char *name, size_t len)\n", "find_symbol_linear(mrb_state *mrb, const char *name, size_t len, uint8_t slot)\n")
    replace(source, "find_symbol_hash(mrb_state *mrb, const char *name, size_t len)\n", "find_symbol_hash(mrb_state *mrb, const char *name, size_t len, uint8_t slot)\n")
    replace(source, "static mrb_sym\nfind_symbol(mrb_state *mrb, const char *name, size_t len)\n{\n  mrb_sym i;\n\n  /* presym */\n  i = presym_find(name, len);\n  if (i > 0) return i;\n\n  /* inline symbol */\n  i = sym_inline_pack(name, len);\n  if (i > 0) return i;\n",
      "static mrb_sym\nfind_symbol_slot(mrb_state *mrb, const char *name, size_t len, uint8_t slot)\n{\n  mrb_sym i;\n\n  if (slot == 0) {\n  /* presym */\n  i = presym_find(name, len);\n  if (i > 0) return i;\n\n  /* inline symbol */\n  i = sym_inline_pack(name, len);\n  if (i > 0) return i;\n  }\n")
    replace(source, "    return find_symbol_hash(mrb, name, len);", "    return find_symbol_hash(mrb, name, len, slot);")
    replace(source, "    return find_symbol_linear(mrb, name, len);", "    return find_symbol_linear(mrb, name, len, slot);")
    replace(source, "static void\nmigrate_to_hash_table(mrb_state *mrb)\n", <<~'C')
      static mrb_sym
      find_symbol(mrb_state *mrb, const char *name, size_t len)
      {
        return find_symbol_slot(mrb, name, len, 0);
      }

      static void
      migrate_to_hash_table(mrb_state *mrb)
    C
    replace(source, "sym_intern_common(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_sym made)\n", "sym_intern_common(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_sym made, uint8_t slot)\n")
    replace(source, "    mrb->sym_flags[sym] = SYM_FL_DYNAMIC;\n", "    mrb->sym_flags[sym] = SYM_FL_DYNAMIC | (uint8_t)(slot << ORUBY_SYM_ENC_SHIFT);\n")
    replace(source, "  else {\n    mrb->sym_flags[sym] = 0;\n  }\n  return sym;\n", "  else {\n    mrb->sym_flags[sym] = (uint8_t)(slot << ORUBY_SYM_ENC_SHIFT);\n  }\n  return sym;\n")
    replace(source, "sym_intern_linear_mode(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_sym made)\n{\n  mrb_sym sym = sym_intern_common(mrb, name, len, lit, made);",
      "sym_intern_linear_mode(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_sym made, uint8_t slot)\n{\n  mrb_sym sym = sym_intern_common(mrb, name, len, lit, made, slot);")
    replace(source, "    sym = sym_intern_linear_mode(mrb, name, len, lit, made);", "    sym = sym_intern_linear_mode(mrb, name, len, lit, made, slot);")
    replace(source, "sym_intern_hash_mode(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_sym made)\n",
      "sym_intern_hash_mode(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_sym made, uint8_t slot)\n")
    replace(source, "  mrb_sym sym = sym_intern_common(mrb, name, len, lit, made);\n  if (sym == 0) return 0;\n  symhash_put(mrb, ht, sym);",
      "  mrb_sym sym = sym_intern_common(mrb, name, len, lit, made, slot);\n  if (sym == 0) return 0;\n  symhash_put(mrb, ht, sym);")
    replace(source, "    sym = sym_intern_hash_mode(mrb, name, len, lit, made);", "    sym = sym_intern_hash_mode(mrb, name, len, lit, made, slot);")
    replace(source, "static mrb_sym\nsym_intern(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_bool code)\n{\n  mrb_sym sym, made;\n\n  sym_validate_len(mrb, len);\n retry:\n  made = mrb->sym_made;\n  sym = find_symbol(mrb, name, len);\n",
      "static mrb_sym\nsym_intern_slot(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_bool code, uint8_t slot)\n{\n  mrb_sym sym, made;\n\n  sym_validate_len(mrb, len);\n retry:\n  made = mrb->sym_made;\n  sym = find_symbol_slot(mrb, name, len, slot);\n")
    replace(source, "    sym = find_symbol(mrb, name, len);\n    if (sym > 0) return sym;\n    if (!code && mrb->dynamic_sym_count >= MRB_SYMBOL_MAX) {",
      "    sym = find_symbol_slot(mrb, name, len, slot);\n    if (sym > 0) return sym;\n    if (!code && mrb->dynamic_sym_count >= MRB_SYMBOL_MAX) {")
    replace(source, "MRB_API mrb_sym\nmrb_intern(mrb_state *mrb, const char *name, size_t len)\n", <<~'C')
      /* A name with other than ASCII bytes in an irep read in while
         oruby_load_sym_slot is set (mruby_compat.c, for non-UTF-8 source)
         takes that encoding. */
      static mrb_sym
      sym_intern(mrb_state *mrb, const char *name, size_t len, mrb_bool lit, mrb_bool code)
      {
        uint8_t slot = 0;
        if (oruby_load_sym_slot) {
          for (size_t i = 0; i < len; i++) {
            if ((unsigned char)name[i] >= 0x80) { slot = oruby_load_sym_slot; break; }
          }
        }
        return sym_intern_slot(mrb, name, len, lit, code, slot);
      }

      mrb_sym
      oruby_intern_enc(mrb_state *mrb, const char *name, size_t len, uint8_t slot)
      {
        return sym_intern_slot(mrb, name, len, FALSE, FALSE, slot & ORUBY_SYM_ENC_MASK);
      }

      uint8_t
      oruby_sym_slot_of(mrb_state *mrb, mrb_sym sym)
      {
        if (sym == 0 || SYMBOL_INLINE_P(sym) || sym <= MRB_PRESYM_MAX) return 0;
        sym -= MRB_PRESYM_MAX;
        if (sym > mrb->symidx || mrb->symtbl[sym] == NULL) return 0;
        return (mrb->sym_flags[sym] >> ORUBY_SYM_ENC_SHIFT) & ORUBY_SYM_ENC_MASK;
      }

      MRB_API mrb_sym
      mrb_intern(mrb_state *mrb, const char *name, size_t len)
    C
    # symbol_hash is superseded upstream (bc6b880f1 + ec9514218)
  end

  # A byte-sized delta between symbols in a bucket makes a large gap fall
  # back to scanning unrelated symbols. Keep the actual predecessor index
  # so even sparse buckets only visit their own entries.
  def self.symbol_hash(source)
    replace(source, 'struct mrb_sym_hash_table {', "#define ORUBY_SYMBOL_BUCKETS 1024\nstruct mrb_sym_hash_table {")
    replace(source, "  uint8_t *symlink;         /* collision resolution chains */\n  mrb_sym buckets[256];     /* hash buckets */", <<~'C'.chomp.gsub(/^/, "  "))
      mrb_sym *symlink;         /* previous index in this bucket, or zero */
      mrb_sym buckets[ORUBY_SYMBOL_BUCKETS];
    C
    replace(source, <<~'C', <<~'C')
      static mrb_sym
      find_symbol_hash(mrb_state *mrb, const char *name, size_t len, uint8_t *hashp, uint8_t slot)
      {
        mrb_sym i;
        uint8_t hash;
        struct mrb_sym_hash_table *ht = mrb->symhash;

        hash = mrb_byte_hash((const uint8_t*)name, len);
        if (hashp) *hashp = hash;

        i = ht->buckets[hash];
        if (i == 0) return 0;
        for (;;) {
          if (sym_check(mrb, name, len, i, slot)) {
            return (i+MRB_PRESYM_MAX);
          }
          uint8_t diff = ht->symlink[i];
          if (diff == 0xff) {
            i -= 0xff;
            while (i > 0) {
              if (sym_check(mrb, name, len, i, slot)) {
                return (i+MRB_PRESYM_MAX);
              }
              i--;
            }
            return 0;
          }
          if (diff == 0) return 0;
          i -= diff;
        }
        return 0;
      }
    C
      static inline uint32_t
      symbol_bucket(const char *name, size_t len)
      {
        return mrb_byte_hash((const uint8_t*)name, len) & (ORUBY_SYMBOL_BUCKETS - 1);
      }

      static inline void
      symbol_hash_link(struct mrb_sym_hash_table *ht, const char *name, size_t len, mrb_sym index)
      {
        uint32_t bucket = symbol_bucket(name, len);
        ht->symlink[index] = ht->buckets[bucket];
        ht->buckets[bucket] = index;
      }

      static mrb_sym
      find_symbol_hash(mrb_state *mrb, const char *name, size_t len, uint8_t slot)
      {
        struct mrb_sym_hash_table *ht = mrb->symhash;
        uint32_t bucket = symbol_bucket(name, len);
        for (mrb_sym i = ht->buckets[bucket]; i != 0; i = ht->symlink[i]) {
          if (sym_check(mrb, name, len, i, slot)) return i + MRB_PRESYM_MAX;
        }
        return 0;
      }
    C
    replace(source, 'return find_symbol_hash(mrb, name, len, hashp, slot);',
      'return find_symbol_hash(mrb, name, len, slot);')
    replace(source, "    if (hashp) *hashp = mrb_byte_hash((const uint8_t*)name, len);\n", '')
    replace(source, 'find_symbol_slot(mrb_state *mrb, const char *name, size_t len, uint8_t *hashp, uint8_t slot)',
      'find_symbol_slot(mrb_state *mrb, const char *name, size_t len, uint8_t slot)')
    replace(source, 'find_symbol(mrb_state *mrb, const char *name, size_t len, uint8_t *hashp)',
      'find_symbol(mrb_state *mrb, const char *name, size_t len)')
    replace(source, 'find_symbol_slot(mrb, name, len, hashp, 0)', 'find_symbol_slot(mrb, name, len, 0)')
    replace(source, "\n  sym = find_symbol_slot(mrb, name, len, NULL, slot);",
      "\n  sym = find_symbol_slot(mrb, name, len, slot);")
    replace(source, "\n    sym = find_symbol_slot(mrb, name, len, NULL, slot);",
      "\n    sym = find_symbol_slot(mrb, name, len, slot);")
    replace(source, 'find_symbol(mrb, name, len, NULL)', 'find_symbol(mrb, name, len)')
    replace(source, 'ht->symlink = (uint8_t*)mrb_calloc(mrb, mrb->symcapa, sizeof(uint8_t));',
      'ht->symlink = (mrb_sym*)mrb_calloc(mrb, mrb->symcapa, sizeof(mrb_sym));')
    replace(source, 'ht->symlink = (uint8_t*)mrb_realloc(mrb, ht->symlink, symcapa);',
      'ht->symlink = (mrb_sym*)mrb_realloc(mrb, ht->symlink, symcapa * sizeof(mrb_sym));')
    replace(source, 'memset(ht->symlink, 0, mrb->symcapa);', 'memset(ht->symlink, 0, mrb->symcapa * sizeof(mrb_sym));')
    replace(source, "    uint8_t hash;\n\n    /* Get name", "    /* Get name")
    replace(source, <<~'C'.gsub(/^(?=.)/, "    "), <<~'C'.gsub(/^(?=.)/, "    "))
      hash = mrb_byte_hash((const uint8_t*)name, len);

      /* Build collision chain */
      if (ht->buckets[hash] != 0) {
        mrb_sym diff = i - ht->buckets[hash];
        ht->symlink[i] = (diff > 0xff) ? 0xff : (uint8_t)diff;
      }
      else {
        ht->symlink[i] = 0;
      }
      ht->buckets[hash] = i;
    C
      symbol_hash_link(ht, name, len, i);
    C
    replace(source, <<~'C'.gsub(/^(?=.)/, "  "), <<~'C'.gsub(/^(?=.)/, "  "))
      uint8_t hash = mrb_byte_hash((const uint8_t*)name, len);

      if (ht->buckets[hash]) {
        mrb_sym i = sym - ht->buckets[hash];
        if (i > 0xff)
          ht->symlink[sym] = 0xff;
        else
          ht->symlink[sym] = i;
      }
      else {
        ht->symlink[sym] = 0;
      }
      ht->buckets[hash] = sym;
    C
      symbol_hash_link(ht, name, len, sym);
    C
    replace(source, <<~'C'.gsub(/^/, "      "), <<~'C'.gsub(/^/, "      "))
      uint8_t hash = mrb_byte_hash((const uint8_t*)name, len);
      if (ht->buckets[hash] != 0) {
        mrb_sym diff = i - ht->buckets[hash];
        ht->symlink[i] = (diff > 0xff) ? 0xff : (uint8_t)diff;
      }
      ht->buckets[hash] = i;
    C
      symbol_hash_link(ht, name, len, i);
    C
  end

  # the eval of a string in another encoding than UTF-8 (go-mrb.c
  # eval_call) is parsed in it, as CRuby's: a magic comment still decides
  def self.compile_source_encoding(source)
    source.gsub!('#include "../include/', '#include "')
    replace(source, '#include "mrc_parser_util.h"', "#include \"mrc_parser_util.h\"\n/* libmruby's symbol.c has the real one; mrbc links this file without it */\n__attribute__((weak)) const char *oruby_eval_source_encoding_take(const char *src, size_t len) { (void)src; (void)len; return 0; }")
    replace(source, "  mrc_pm_options_init(cc);\n#endif\n", <<~'C')
        mrc_pm_options_init(cc);
        {
          const char *enc = oruby_eval_source_encoding_take((const char *)*source, size);
          if (enc) {
            if (!cc->options) cc->options = (pm_options_t *)mrc_calloc(cc, 1, sizeof(pm_options_t));
            pm_options_encoding_set(cc->options, enc);
          }
        }
      #endif
    C
  end

  # the names in an irep compiled from source in another encoding than
  # UTF-8 take it (symbol.c's oruby_load_sym_slot), as CRuby's identifiers
  def self.load_symbol_encoding(source)
    source.gsub!('#include "../include/', '#include "')
    replace(source, '#include <string.h>', "#include <string.h>\n#include <prism/internal/parser.h>\n#include <prism/internal/encoding.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, "  rt->mir = mrb_read_irep_buf(mrb, rt->bin, bin_size);\n", <<~'C'.gsub(/^/, "  "))
      oruby_load_sym_slot = (mc->p && mc->p->encoding) ? oruby_sym_enc_slot(mc->p->encoding->name) : 0;
      rt->mir = mrb_read_irep_buf(mrb, rt->bin, bin_size);
      oruby_load_sym_slot = 0;
    C
    # the eval hint names the caller's bytes; the parse reads a copy
    replace(source, "  source[len] = '\\0';\n  p->s = (const char*)source;\n",
      "  source[len] = '\\0';\n  {\n    const char *enc = oruby_eval_source_encoding_take(s, len);\n    if (enc) oruby_eval_source_encoding_set((const char*)source, len, enc);\n  }\n  p->s = (const char*)source;\n")
    # a raise while reading leaves no slot behind
    replace(source, "  result = mrb_protect_error(mrb, roundtrip, &rt, &failed);\n",
      "  result = mrb_protect_error(mrb, roundtrip, &rt, &failed);\n  oruby_load_sym_slot = 0;\n")
    # AST hook entry point for single-pass Prism parsing (go-prism.c)
    replace(source, "parse_into(struct mrb_parser_state *p, const char *s, size_t len, mrb_ccontext *c)\n",
      "parse_into(struct mrb_parser_state *p, const char *s, size_t len, mrb_ccontext *c, mrc_ast_hook_f hook, void *user_data)\n")
    replace(source, "  irep = mrc_load_string_cxt(mc, &parse_source, len);\n",
      "  irep = hook ? mrc_load_string_cxt_hook(mc, &parse_source, len, hook, user_data) : mrc_load_string_cxt(mc, &parse_source, len);\n")
    replace(source, "struct parse_args {\n  struct mrb_parser_state *p;\n  const char *s;\n  size_t len;\n  mrb_ccontext *c;\n};\n",
      "struct parse_args {\n  struct mrb_parser_state *p;\n  const char *s;\n  size_t len;\n  mrb_ccontext *c;\n  mrc_ast_hook_f hook;\n  void *user_data;\n};\n")
    replace(source, "  parse_into(a->p, a->s, a->len, a->c);\n",
      "  parse_into(a->p, a->s, a->len, a->c, a->hook, a->user_data);\n")
    replace(source, "static struct mrb_parser_state*\nparse_source(mrb_state *mrb, const char *s, size_t len, mrb_ccontext *c)\n{\n  struct parse_args a = { NULL, s, len, c };\n",
      "static struct mrb_parser_state*\nparse_source_hook(mrb_state *mrb, const char *s, size_t len, mrb_ccontext *c, mrc_ast_hook_f hook, void *user_data)\n{\n  struct parse_args a = { NULL, s, len, c, hook, user_data };\n")
    replace(source, "  return p;\n}\n\n#ifndef MRB_NO_STDIO\nstatic char*\nread_file_content",
      "  return p;\n}\n\nstatic struct mrb_parser_state*\nparse_source(mrb_state *mrb, const char *s, size_t len, mrb_ccontext *c)\n{\n  return parse_source_hook(mrb, s, len, c, NULL, NULL);\n}\n\nstruct mrb_parser_state*\noruby_parse_nstring_hook(mrb_state *mrb, const char *s, size_t len, mrb_ccontext *c, mrc_ast_hook_f hook, void *user_data)\n{\n  if (!s) return NULL;\n  return parse_source_hook(mrb, s, len, c, hook, user_data);\n}\n\n#ifndef MRB_NO_STDIO\nstatic char*\nread_file_content")
  end

  def self.proc_identity(source)
    # C function procs that differ in what they captured are different procs:
    # every compiled method and block (go-aot.h) and Go method shares one function
    replace(source, "    if (p1->body.func != p2->body.func) return FALSE;\n  }\n  else if (MRB_PROC_CFUNC_P(p2)) return FALSE;", <<~'C'.chomp)
      if (p1->body.func != p2->body.func) return FALSE;
          if (MRB_PROC_ENV_P(p1) != MRB_PROC_ENV_P(p2)) return FALSE;
          if (MRB_PROC_ENV_P(p1) && MRB_PROC_ENV(p1) != MRB_PROC_ENV(p2)) {
            struct REnv *e1 = MRB_PROC_ENV(p1), *e2 = MRB_PROC_ENV(p2);
            mrb_int n = MRB_ENV_LEN(e1);
            if (n != MRB_ENV_LEN(e2)) return FALSE;
            for (mrb_int i = 0; i < n; i++) {
              if (!mrb_obj_eq(mrb, e1->stack[i], e2->stack[i])) return FALSE;
            }
          }
        }
        else if (MRB_PROC_CFUNC_P(p2)) return FALSE;
    C
    # a compiled method or block (go-aot.h) keeps its argument spec in the last
    # slots of its env: spec | keyreq << 24 | nokey << 25, then the marker 0x4f524241
    replace(source, "  if (MRB_PROC_CFUNC_P(p)) {\n    uint32_t caspec_bits = p->flags & MRB_PROC_CASPEC_MASK;\n    if (caspec_bits != 0) {\n      aspec = mrb_proc_decompress_caspec(caspec_bits);\n      ma = MRB_ASPEC_REQ(aspec);", <<~'C'.chomp)
      if (MRB_PROC_CFUNC_P(p)) {
        if (MRB_PROC_ENV_P(p)) {
          struct REnv *e = MRB_PROC_ENV(p);
          mrb_int len = MRB_ENV_LEN(e);
          if (len >= 4 && mrb_integer_p(e->stack[len-1]) && mrb_integer(e->stack[len-1]) == 0x4f524241 &&
              mrb_integer_p(e->stack[len-2])) {
            mrb_int info = mrb_integer(e->stack[len-2]);
            aspec = (mrb_aspec)(info & 0xffffff);
            ma = MRB_ASPEC_REQ(aspec);
            op = MRB_ASPEC_OPT(aspec);
            ra = MRB_ASPEC_REST(aspec);
            pa = MRB_ASPEC_POST(aspec);
            kw = MRB_ASPEC_KEY(aspec) > 0 || (MRB_ASPEC_KDICT(aspec) && !((info >> 25) & 1));
            min = ma + pa + (int)((info >> 24) & 1);
            if (ra) { return -(min + 1); }
            if (MRB_PROC_STRICT_P(p) && ma + op + pa + kw != min) return -(min + 1);
            return min;
          }
        }
        uint32_t caspec_bits = p->flags & MRB_PROC_CASPEC_MASK;
        if (caspec_bits != 0) {
          aspec = mrb_proc_decompress_caspec(caspec_bits);
          ma = MRB_ASPEC_REQ(aspec);
    C
    # **nil takes no keywords: its KEYEND follows the optional parameters,
    # which **rest has none of
    replace(source, "mrb_bool\nmrb_irep_keyreq_p(", <<~'C'.chomp)
      static mrb_bool
      oruby_irep_nokey_p(const mrb_irep *irep, mrb_aspec aspec)
      {
        const mrb_code *pc = irep->iseq + 4, *end = irep->iseq + irep->ilen;
        int op = MRB_ASPEC_OPT(aspec);
        if (MRB_ASPEC_KEY(aspec) > 0 || !MRB_ASPEC_KDICT(aspec)) return FALSE;
        if (op > 0) {
          pc += op * 3;
          if (pc + 3 > end || *pc != OP_JMP) return FALSE;
          pc += 3 + (int16_t)PEEK_S(pc+1);
        }
        return pc >= irep->iseq && pc < end && *pc == OP_KEYEND;
      }

      mrb_bool
      mrb_irep_keyreq_p(
    C
    replace(source, "  min = ma + pa;\n  if (MRB_ASPEC_KEY(aspec) > 0 && mrb_irep_keyreq_p", "  if (kw && oruby_irep_nokey_p(irep, aspec)) kw = 0;\n  min = ma + pa;\n  if (MRB_ASPEC_KEY(aspec) > 0 && mrb_irep_keyreq_p")
    replace(source, '  if (ra) return -(min + 1);', <<~'C'.chomp.gsub(/^/, "  "))
      if (ra && (!irep->lv || ma + op >= irep->nlocals - 1 ||
                 irep->lv[ma + op] != MRB_SYM(__oruby_implicit_rest))) return -(min + 1);
    C
    replace(source, '  else if (MRB_PROC_ENV(p1) != MRB_PROC_ENV(p2)) return FALSE;', <<~'C'.chomp.gsub(/^/, "  "))
      else if (MRB_PROC_ENV(p1) != MRB_PROC_ENV(p2)) return FALSE;
      #ifdef MRB_USE_REFINEMENTS
      if (MRB_PROC_REFSCOPE(p1) != MRB_PROC_REFSCOPE(p2) &&
          (mrb_proc_refined_p(mrb, p1) || mrb_proc_refined_p(mrb, p2))) {
        /* each Proc#refined makes a scope: the same refinements are equal */
        if (!mrb_proc_refined_p(mrb, p1) || !mrb_proc_refined_p(mrb, p2)) return FALSE;
        struct RArray *s1 = mrb_refscope_at(mrb, MRB_PROC_REFSCOPE(p1));
        struct RArray *s2 = mrb_refscope_at(mrb, MRB_PROC_REFSCOPE(p2));
        if (ARY_LEN(s1) != ARY_LEN(s2)) return FALSE;
        for (mrb_int i = 0; i < ARY_LEN(s1); i++) {
          if (!mrb_obj_eq(mrb, ARY_PTR(s1)[i], ARY_PTR(s2)[i])) return FALSE;
        }
      }
      #endif
    C
    # (a block in a define_method body keeping ci->mid is upstream's now:
    # mruby f9b4ba50b, #7871)
  end

  def self.state(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, 'static const mrb_state mrb_state_zero = { 0 };',
      'static const struct oruby_mrb_state mrb_state_zero = { 0 };')
    replace(source, 'mrb_basic_alloc_func(NULL, sizeof(mrb_state))',
      'mrb_basic_alloc_func(NULL, sizeof(struct oruby_mrb_state))')
    replace(source, '*mrb = mrb_state_zero;', '*(struct oruby_mrb_state*)mrb = mrb_state_zero;')
    replace(source, "      mrb_free(mrb, node->tbl);\n      mrb_free(mrb, node);",
      "      if (node->tbl && (node->tbl->alloc & ORUBY_MT_OWNED_ROM_BIT)) mrb_free(mrb, node->tbl->ptr);\n      mrb_free(mrb, node->tbl);\n      mrb_free(mrb, node);")
  end

  def self.gc(source)
    replace(source, '#include <mruby/khash.h>', "#include <mruby/khash.h>\n#include \"oruby-alloc-trace.h\"\n#include \"oruby-vm-compat.h\"")
    replace(source, "  gc->live++;\n  gc_protect(mrb, gc, &p->as.basic);",
      "  gc->live++;\n  ((struct oruby_mrb_state*)mrb)->total_allocated_objects++;\n  gc_protect(mrb, gc, &p->as.basic);")
    replace(source, "static mrb_value\ngc_stat(", <<~'C'.chomp)
      mrb_value
      oruby_gc_total_allocated_objects(mrb_state *mrb, mrb_value self)
      {
        uint64_t count = ((struct oruby_mrb_state*)mrb)->total_allocated_objects;
        return mrb_int_value(mrb, (mrb_int)count);
      }

      mrb_value
      oruby_gc_heap_stats(mrb_state *mrb, mrb_value self)
      {
        size_t slots = 0;
        for (mrb_heap_page *page = mrb->gc.heaps; page; page = page->next) {
          slots += MRB_HEAP_PAGE_SIZE;
        }
        mrb_value stats[] = {
          mrb_int_value(mrb, (mrb_int)slots),
          mrb_int_value(mrb, (mrb_int)mrb->gc.live),
          oruby_gc_total_allocated_objects(mrb, self)
        };
        return mrb_ary_new_from_values(mrb, 3, stats);
      }

      static mrb_value
      gc_stat(
    C
    replace(source, "MRB_API mrb_bool\nmrb_object_dead_p(", <<~'C'.chomp)
      /* A heap-walk callback already knows its argument belongs to the heap. */
      mrb_bool
      oruby_heap_slot_dead_p(mrb_state *mrb, struct RBasic *object)
      {
        return is_dead(&mrb->gc, object);
      }

      MRB_API mrb_bool
      mrb_object_dead_p(
    C
    replace(source, "  paint_partial_white(gc, &p->as.basic);\n  return &p->as.basic;", <<~'C'.chomp.gsub(/^/, "  "))
      paint_partial_white(gc, &p->as.basic);
      if (mrb_unlikely(mrb->kernel_module && (mrb->kernel_module->flags & ORUBY_TRACE_ACTIVE))) {
        orb_alloc_record(mrb, &p->as.basic);
      }
      return &p->as.basic;
    C
    replace(source, <<~'C'.chomp, <<~'C'.chomp)
      obj_free(mrb_state *mrb, struct RBasic *obj, mrb_bool end)
      {
        DEBUG(fprintf(stderr, "obj_free(%p,tt=%d)\n",obj,obj->tt));
        if (mrb_gc_giv_p(mrb, obj)) {
    C
      obj_free(mrb_state *mrb, struct RBasic *obj, mrb_bool end)
      {
        DEBUG(fprintf(stderr, "obj_free(%p,tt=%d)\n",obj,obj->tt));
        if (mrb_unlikely(!end && mrb->kernel_module && (mrb->kernel_module->flags & ORUBY_TRACE_HISTORY))) {
          orb_alloc_forget(mrb, obj);
        }
        if (mrb_gc_giv_p(mrb, obj)) {
    C
  # Drop const_cache clear on GC sweep: upstream 7a4417255 scopes by class
    replace(source, "  gc->state = MRB_GC_STATE_SWEEP;", <<~'C'.chomp.gsub(/^/, "  "))
      if (mrb->kernel_module && (mrb->kernel_module->flags & (ORUBY_TRACE_ACTIVE | ORUBY_TRACE_HISTORY))) {
        struct orb_alloc_trace *trace = orb_alloc_state(mrb);
        if (trace) ++trace->generation;
      }
      gc->state = MRB_GC_STATE_SWEEP;
    C
    gc_heap_slack(source)
    capi_gc_hooks(source)
  end

  # The allocator reclaims (a full collection) when the heap has "real slack",
  # a tenth of its capacity, which settles the heap at about 1.1 times the live
  # set. A Rails request allocates ~36k objects over a ~100k live heap, so
  # that was a full mark of the live set every ~11k allocations (a quarter of
  # the request's time). A roomier heap collects less often: capacity/N, N
  # from ORUBY_GC_SLACK_DIV (default 2: a heap of about twice the live set).
  # Upstream d6fa73375 now runs a minor GC when free slots run out using
  # slack = capacity/10. Default to 10 while keeping ORUBY_GC_SLACK_DIV override.
  def self.gc_heap_slack(source)
    replace(source, "      size_t slack = capacity/10;\n", <<~'C'.gsub(/^/, "      "))
      static int slack_div;
      if (!slack_div) {
        const char *e = getenv("ORUBY_GC_SLACK_DIV");
        slack_div = e && atoi(e) > 0 ? atoi(e) : 10;
      }
      size_t slack = capacity/slack_div;
    C
  end

  # the Ruby C API layer (gem/capi) marks what the GC cannot see: the VALUE
  # variables rb_gc_register_address() named, and what a TypedData's dmark
  # function marks of the Data object being marked
  def self.capi_gc_hooks(source)
    replace(source, "#include \"oruby-alloc-trace.h\"", <<~'C'.chomp)
      #include "oruby-alloc-trace.h"

      void (*oruby_gc_root_hook)(mrb_state *mrb);
      size_t (*oruby_gc_cdata_mark_hook)(mrb_state *mrb, struct RData *data);
    C
    n = source.scan("  mark_gc_roots(mrb, gc);\n").size
    raise "ORubyVMCompat: mark_gc_roots calls #{n}" unless n == 2
    source.gsub!("  mark_gc_roots(mrb, gc);\n", "  mark_gc_roots(mrb, gc);\n  if (oruby_gc_root_hook) oruby_gc_root_hook(mrb);\n")
    replace(source, "  case MRB_TT_OBJECT:\n  case MRB_TT_CDATA:\n    children += mrb_gc_mark_iv(mrb, (struct RObject*)obj);\n    break;\n",
      "  case MRB_TT_OBJECT:\n  case MRB_TT_CDATA:\n    children += mrb_gc_mark_iv(mrb, (struct RObject*)obj);\n" \
      "    if (obj->tt == MRB_TT_CDATA && oruby_gc_cdata_mark_hook) children += oruby_gc_cdata_mark_hook(mrb, (struct RData*)obj);\n    break;\n")
  end

  def self.objectspace(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <mruby/presym.h>\n#include \"oruby-vm-compat.h\"")
    old = 'if (mrb_object_dead_p(mrb, obj)) {'
    raise "ORubyVMCompat: expected two ObjectSpace heap callbacks" unless source.scan(old).size == 2
    source.gsub!(old, 'if (oruby_heap_slot_dead_p(mrb, obj)) {')
    replace(source, '  struct RClass *target_module;',
      "  struct RClass *target_module;\n  struct RClass *attached_class;")
    replace(source, '  /* filter class kind if target module defined */', <<~'C'.chomp.gsub(/^/, "  "))
      /* A class's singleton filter walks its normal class descendants and
         the visible singleton classes of their instances. */
      if (d->attached_class) {
        struct RClass *klass;
        if (obj->tt == MRB_TT_CLASS) {
          klass = (struct RClass*)obj;
        }
        else if (obj->tt == MRB_TT_SCLASS) {
          mrb_value attached = mrb_iv_get(mrb, mrb_obj_value(obj), MRB_SYM(__attached__));
          if (mrb_nil_p(attached) || mrb_class_p(attached) || mrb_module_p(attached) || mrb_sclass_p(attached)) {
            return MRB_EACH_OBJ_OK;
          }
          klass = mrb_obj_class(mrb, attached);
        }
        else {
          return MRB_EACH_OBJ_OK;
        }
        while (klass && klass != d->attached_class) klass = mrb_class_real(klass->super);
        if (!klass) return MRB_EACH_OBJ_OK;
      }
      else
      /* filter class kind if target module defined */
    C
    replace(source, '  mrb_objspace_each_objects(mrb, os_each_object_cb, &d);', <<~'C'.chomp.gsub(/^/, "  "))
      if (d.target_module && d.target_module->tt == MRB_TT_SCLASS) {
        mrb_value attached = mrb_iv_get(mrb, mrb_obj_value(d.target_module), MRB_SYM(__attached__));
        if (mrb_class_p(attached)) d.attached_class = mrb_class_ptr(attached);
      }
      mrb_objspace_each_objects(mrb, os_each_object_cb, &d);
    C
  end

  def self.weakmap(source)
    replace(source, "    mrb_bool eq = mrb_eql(mrb, k, key);", "    mrb_bool eq = mrb_eql(mrb, key, k);")
    replace(source, <<~'C'.chomp.gsub(/^/, "  "), <<~'C'.chomp.gsub(/^/, "  "))
      if (mrb_nil_p(blk)) mrb_raise(mrb, E_LOCALJUMP_ERROR, "no block given (yield)");
      struct wm *m = wm_get(mrb, self, FALSE);
      if (!m) return self;
    C
      struct wm *m = wm_get(mrb, self, FALSE);
      if (!m || !m->size) return self;
      if (mrb_nil_p(blk)) mrb_raise(mrb, E_LOCALJUMP_ERROR, "no block given (yield)");
    C
  end

  def self.method_lookup(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, <<~'C'.chomp, <<~'C'.chomp)
      static const struct RProc *
      method_search_vm(mrb_state *mrb, struct RClass **cp, mrb_sym mid)
      {
        mrb_method_t m = mrb_method_search_vm(mrb, cp, mid);
    C
      static const struct RProc *
      method_search_scoped(mrb_state *mrb, struct RClass **cp, mrb_sym mid, mrb_bool lexical)
      {
        mrb_method_t m;
      #ifdef MRB_USE_REFINEMENTS
        struct RArray *scope = lexical && mrb->refscopes_len && mrb_refined_mid_p(mrb, mid) ?
          mrb_vm_caller_refinements(mrb) : NULL;
        if (scope) m = mrb_vm_find_method_in_scope(mrb, scope, *cp, cp, mid);
        else
      #endif
        m = mrb_method_search_vm(mrb, cp, mid);
    C
    replace(source, 'method_search_vm(mrb, &super, mrb_symbol(name))',
      'method_search_scoped(mrb, &super, mrb_symbol(name), FALSE)')
    replace(source, 'method_search_vm(mrb, owner, name)', 'method_search_scoped(mrb, owner, name, TRUE)')
    replace(source, '  while ((owner)->tt == MRB_TT_ICLASS)', <<~'C'.chomp.gsub(/^/, "  "))
      struct RClass *visibility_owner = oruby_visibility_owner(mrb, c, owner, name);
      if (visibility_owner != owner && proc && !MRB_PROC_CFUNC_P(proc) && !MRB_PROC_ALIAS_P(proc)) {
        /* Capture the body for this Method, including the owner used by super. */
        struct RProc *alias = MRB_OBJ_ALLOC(mrb, MRB_TT_PROC, mrb->proc_class);
        alias->body.mid = name;
        alias->upper = proc;
        alias->e.target_class = owner;
        alias->flags |= MRB_PROC_ALIAS;
        proc = alias;
      }
      owner = visibility_owner;
      while ((owner)->tt == MRB_TT_ICLASS)
    C
    # a module method bound to a receiver whose ancestry lacks the module:
    # as in CRuby, it runs as if the module came first, so a super goes on
    # from the receiver's class (an ICLASS made as include_class_new makes one)
    replace(source, "    if (ic) tc = ic;\n  }\n", <<~'C'.gsub(/^/, "    "))
      if (ic) tc = ic;
      else {
        struct RClass *bc = MRB_OBJ_ALLOC(mrb, MRB_TT_ICLASS, mrb->class_class);
        bc->mt = tc->mt;
        bc->c = tc;
        bc->super = mrb_class(mrb, recv);
        tc = bc;
      }
    }
    C
    # Kernel#public_method is now upstream in mruby-method (3dc2062fa)
  end

  def self.eval_source(source)
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include \"oruby-vm-compat.h\"")
    replace(source, '  proc = mrb_generate_code(mrb, p);', <<~'C'.chomp.gsub(/^/, "  "))
      proc = mrb_generate_code(mrb, p);
      if (proc) {
        uint8_t flags = ORUBY_IREP_EVAL;
        mrb_value kernel = mrb_obj_value(mrb->kernel_module);
        if (mrb_test(mrb_iv_get(mrb, kernel, MRB_IVSYM(__oruby_keep_script_lines)))) {
          flags |= ORUBY_IREP_RETAINED_SOURCE;
        }
        oruby_eval_irep_flags((mrb_irep*)proc->body.irep, flags);
      }
    C
    replace(source, '/* provided by mruby-binding */', <<~'C'.chomp)
      /* Only freshly compiled IREPs reach this path. Methods and blocks
         compiled by eval keep their origin after its frame has returned. */
      static void
      oruby_eval_irep_flags(mrb_irep *irep, uint8_t flags)
      {
        irep->flags |= flags;
        for (uint16_t i = 0; i < irep->rlen; ++i) {
          oruby_eval_irep_flags((mrb_irep*)irep->reps[i], flags);
        }
      }

      /* provided by mruby-binding */
    C
  end

  # a pair without an order: CRuby's message, which names the second
  # one by #inspect if it is a special constant
  def self.cmperr(source)
    replace(source, 'mrb_raisef(mrb, E_ARGUMENT_ERROR, "comparison of %T with %T failed", a, b);', "extern mrb_noreturn void oruby_cmperr(mrb_state*, mrb_value, mrb_value);\n    oruby_cmperr(mrb, a, b);")
  end

  def self.array_splat(source)
    replace(source, "/* A comparison block answers with whatever object", <<~'C'.chomp)
      /* MRI's rb_cmperr for a <=> that answered nil: b, a special constant (or a
         Float), by #inspect, else by its class */
      mrb_noreturn void oruby_cmperr(mrb_state *mrb, mrb_value a, mrb_value b) {
        if (mrb_nil_p(b) || mrb_true_p(b) || mrb_false_p(b) || mrb_integer_p(b) || mrb_float_p(b) || mrb_symbol_p(b)) {
          mrb_raisef(mrb, E_ARGUMENT_ERROR, "comparison of %C with %!v failed: comparator returned nil", mrb_obj_class(mrb, a), b);
        }
        mrb_raisef(mrb, E_ARGUMENT_ERROR, "comparison of %C with %C failed: comparator returned nil", mrb_obj_class(mrb, a),
                   mrb_obj_class(mrb, b));
      }

      /* A comparison block answers with whatever object
    C
    cmperr(source)
    replace(source, 'mrb_raise(mrb, E_ARGUMENT_ERROR, "comparison failed");', "extern mrb_noreturn void oruby_cmperr(mrb_state*, mrb_value, mrb_value);\n      oruby_cmperr(mrb, a_val, b_val);")
    replace(source, '#include <mruby.h>', "#include <mruby.h>\n#include <mruby/variable.h>")
    replace(source, '  if (!mrb_respond_to(mrb, v, MRB_SYM(to_a))) {', <<~'C'.chomp.gsub(/^/, "  "))
      if (mrb_nil_p(v)) return mrb_ary_new(mrb);
      mrb_sym to_a = MRB_SYM(to_a);
      mrb_sym respond_to = MRB_SYM_Q(respond_to);
      struct RClass *owner = mrb_class(mrb, v);
      mrb_method_t method = mrb_method_search_vm(mrb, &owner, respond_to);
      mrb_bool responds;
      if (!MRB_METHOD_UNDEF_P(method)) {
        const mrb_value args[] = {mrb_symbol_value(to_a), mrb_true_value()};
        mrb_int argc = 2;
        if (MRB_METHOD_PROC_P(method) && mrb_proc_arity(MRB_METHOD_PROC(method)) == 1) {
          if (mrb_test(mrb_gv_get(mrb, MRB_GVSYM(VERBOSE)))) {
            mrb_warn(mrb, "%T#respond_to?(:to_a) uses the deprecated method signature, which takes one parameter", v);
          }
          argc = 1;
        }
        responds = mrb_test(mrb_funcall_argv(mrb, v, respond_to, argc, args));
      }
      else {
        responds = mrb_respond_to(mrb, v, to_a);
      }
      if (!responds) {
    C
  end

  # presym_find by a hash table rather than a binary search over the names
  # sorted by length: loading bytecode interns every name of every irep's
  # symbol table, and the binary search's memcmp of names of one length was
  # a quarter of an mrb_open (core_ext's bytecode). The table, symbol numbers
  # by FNV-1a of the name with linear probing, at most half full, is filled
  # once per process from presym_name_table.
  def self.presym_hash_find(source)
    replace(source, <<~'C', <<~'C')
      static mrb_sym
      presym_find(const char *name, size_t len)
      {
        if ((size_t)PRESYM_LEN(presym_sorted_table[MRB_PRESYM_MAX-1]) < len) return 0;

        mrb_sym presym_size = MRB_PRESYM_MAX;
        for (mrb_sym start = 0; presym_size != 0; presym_size/=2) {
          mrb_sym idx = start+presym_size/2;
          mrb_sym sym = presym_sorted_table[idx];
          int cmp = (int)len-(int)PRESYM_LEN(sym);
          if (cmp == 0) {
            cmp = memcmp(name, PRESYM_NAME(sym), len);
            if (cmp == 0) return sym;
          }
          if (0 < cmp) {
            start = ++idx;
            --presym_size;
          }
        }
        return 0;
      }
    C
      /* ORuby: presym_find by a hash table (mruby_vm_compat.rb presym_hash_find) */
      #define ORUBY_PRESYM_HASH_SIZE \
        (MRB_PRESYM_MAX <= 2048 ? 4096 : MRB_PRESYM_MAX <= 4096 ? 8192 : MRB_PRESYM_MAX <= 8192 ? 16384 : \
         MRB_PRESYM_MAX <= 16384 ? 32768 : MRB_PRESYM_MAX <= 32768 ? 65536 : 131072)
      static uint16_t oruby_presym_hash[ORUBY_PRESYM_HASH_SIZE];
      static pthread_once_t oruby_presym_hash_once = PTHREAD_ONCE_INIT;

      static uint32_t
      oruby_presym_fnv(const char *name, size_t len)
      {
        uint32_t h = 2166136261u;
        for (size_t i = 0; i < len; i++) {
          h = (h ^ (uint8_t)name[i]) * 16777619u;
        }
        return h;
      }

      static void
      oruby_presym_hash_fill(void)
      {
        for (mrb_sym sym = 1; sym <= MRB_PRESYM_MAX; sym++) {
          uint32_t i = oruby_presym_fnv(PRESYM_NAME(sym), PRESYM_LEN(sym)) & (ORUBY_PRESYM_HASH_SIZE-1);
          while (oruby_presym_hash[i]) i = (i + 1) & (ORUBY_PRESYM_HASH_SIZE-1);
          oruby_presym_hash[i] = (uint16_t)sym;
        }
      }

      static mrb_sym
      presym_find(const char *name, size_t len)
      {
        if ((size_t)PRESYM_LEN(presym_sorted_table[MRB_PRESYM_MAX-1]) < len) return 0;
        pthread_once(&oruby_presym_hash_once, oruby_presym_hash_fill);
        for (uint32_t i = oruby_presym_fnv(name, len) & (ORUBY_PRESYM_HASH_SIZE-1);; i = (i + 1) & (ORUBY_PRESYM_HASH_SIZE-1)) {
          mrb_sym sym = oruby_presym_hash[i];
          if (sym == 0) return 0;
          if ((size_t)PRESYM_LEN(sym) == len && memcmp(name, PRESYM_NAME(sym), len) == 0) return sym;
        }
      }
    C
  end

  def self.install_source(original, generated, patch)
    Rake::FileTask.define_task(generated => [original, __FILE__]) do
      source = File.binread(original)
      public_send(patch, source)
      FileUtils.mkdir_p(File.dirname(generated))
      File.binwrite(generated, source)
    end
  end

  def self.regexp_executor(source)
    replace(source, '  for (; !s.nomem && sp <= str_end; sp++) {', <<~'C'.chomp.gsub(/^/, "  "))
      for (; !s.nomem && sp <= str_end; sp++) {
        if (orb_regexp_poll()) break;
    C
    replace(source, '    if (++m->steps > m->step_limit) return BT_LIMIT;',
      '    if (++m->steps > m->step_limit || orb_regexp_poll()) return BT_LIMIT;')
    replace(source, '  while (sp <= start_cap && scan_end - sp >= plen) {', <<~'C'.chomp.gsub(/^/, "  "))
      while (sp <= start_cap && scan_end - sp >= plen) {
        if (orb_regexp_poll()) return RE_OVER_STEP_LIMIT;
    C
    # a backtracker trial stopped by the timeout says nothing of the
    # pattern: it stays one the backtracker tries first
    replace(source, '    ((mrb_regexp_pattern*)pat)->no_trial = TRUE;',
      '    if (!orb_regexp_expired()) ((mrb_regexp_pattern*)pat)->no_trial = TRUE;')
    regexp_lead_run(source)
  end

  # A trial that fails at a start inside a run of the characters a leading
  # C+ / C* takes goes on from the run's end (re_lead_run): `\w+@` scanned
  # over words otherwise walks each word again from each of its characters,
  # quadratic in the word's length, where the Pike VM was linear (scan of
  # `\w+@` 43% slower than before the trial came, upstream b54d5747a).
  def self.regexp_lead_run(source)
    replace(source, "/* What backtrack_exec() answers when a trial (see exec_range()) ran out of\n",
      <<~'C')
      /* ORuby: a pattern that begins with an unbounded repetition of one
         character (C+ or C*, greedy or lazy) right at its head. An attempt
         from a start where that character stands tries the rest of the
         pattern at every end of the run of such characters from there; a
         start further into the run reaches a subset of those ends, and what
         follows the repetition answers by the text and the end alone: no
         group holds the head, and a trial's pattern has no backreference,
         call or atomic group (the Pike VM runs it). So once the attempt has
         failed, the starts inside the run fail too, and the search goes on
         from where the run ends. The pc of the repeated instruction, or 0. */
      static uint32_t
      re_lead_run(const mrb_regexp_pattern *pat)
      {
        const re_inst *c = pat->code;
        uint32_t body;
        if (pat->code_len < 5 || c[0].op != RE_SAVE || c[0].offset != 0) return 0;
        if ((c[2].op == RE_SPLIT || c[2].op == RE_SPLITNG) && c[2].offset == 1) {
          body = 1;  /* C+: C; SPLIT 1 */
        }
        else if ((c[1].op == RE_SPLIT || c[1].op == RE_SPLITNG) && c[1].offset == 4 &&
                 c[3].op == RE_JMP && c[3].offset == 1) {
          body = 2;  /* C*: SPLIT 4; C; JMP 1 */
        }
        else return 0;
        switch (c[body].op) {
        case RE_CHAR: case RE_ANY: case RE_ANY_NL: case RE_CLASS: case RE_NCLASS:
          return body;
        default:
          return 0;
        }
      }

      /* where the run of characters instruction pc takes from sp ends */
      static const char*
      re_lead_run_end(const mrb_regexp_pattern *pat, uint32_t pc, const char *sp,
                      const char *str_end, mrb_bool binary)
      {
        re_inst in = pat->code[pc];
        while (sp < str_end) {
          int dlen = 1;
          if (in.op == RE_CHAR) {
            if ((uint8_t)*sp != in.a) break;
          }
          else if (in.op == RE_ANY || in.op == RE_ANY_NL) {
            if (in.op == RE_ANY && *sp == '\n') break;
            dlen = mrb_re_charlen(sp, str_end, binary);
          }
          else {
            uint32_t cp = mrb_re_decode_char(sp, str_end, &dlen, binary);
            mrb_bool hit = class_match(&pat->classes[in.offset], cp, dlen == 1 && (uint8_t)*sp >= 0x80);
            if (in.op == RE_CLASS ? !hit : hit) break;
          }
          sp += dlen;
        }
        return sp;
      }

      /* What backtrack_exec() answers when a trial (see exec_range()) ran out of
    C
    replace(source, "  m.step_limit = trial ? trial : MRB_REGEXP_STEP_LIMIT;\n",
      "  m.step_limit = trial ? trial : MRB_REGEXP_STEP_LIMIT;\n" \
      "  uint32_t lead_run = trial ? re_lead_run(pat) : 0;  /* ORuby */\n")
    replace(source, <<~'C'.gsub(/^/, "  "), <<~'C'.gsub(/^/, "  "))
            ret = m.steps > m.step_limit ? RE_OVER_STEP_LIMIT : RE_OVER_STACK_LIMIT;
            break;
          }
        }
    C
            ret = m.steps > m.step_limit ? RE_OVER_STEP_LIMIT : RE_OVER_STACK_LIMIT;
            break;
          }
          if (lead_run) {  /* ORuby: see re_lead_run() */
            const char *run_end = re_lead_run_end(pat, lead_run, sp, str_end, binary);
            if (run_end > sp) sp = run_end - 1;
          }
        }
    C
  end

  # {n,m}'s optional copies nest (x(x(x)?)?)? rather than following each
  # other (x?x?x?): each SPLIT leaves for the end of the copies, not for the
  # next copy. Both match the same strings, but on a failing match the flat
  # form backtracks through every subset of the copies -- `(?!a)[a-z]{1,54}\Z`
  # (a lookahead keeps it on the backtracker) gave up on "org214/" after the
  # step limit, which is Rails routing a /:shortcode constraint.
  def self.regexp_compiler(source)
    replace(source, '"other\\0control\\0format\\0privateuse\\0surrogate\\0unassigned\\0";',
      '"other\\0control\\0format\\0privateuse\\0surrogate\\0unassigned\\0assigned\\0";')
    replace(source, "prop_gc_long_masks[40]", "prop_gc_long_masks[41]")
    replace(source, "(uint32_t)1 << 29, /* C, Cc..Cn */", "(uint32_t)1 << 29, /* C, Cc..Cn */\n  0x1FFFFFFFu, /* all but Cn */")
    unicode_tables(source, "re_prop.h", "re_script.h", up: "../../../../../")
    replace(source, <<~'OLD'.chomp.gsub(/^/, " " * 8), <<~'NEW'.chomp.gsub(/^/, " " * 8))
              for (int i = lo; i < max; i++) {
                uint32_t split_pos = emit(c, nongreedy ? RE_SPLITNG : RE_SPLIT, 0, 0);
                emit_atom_copy(c, start, atom_size);
                patch(c, split_pos, c->code_len);
              }
    OLD
              /* the SPLITs are chained through their offsets until the end of
                 the copies is known (oruby: nested, not flat, copies) */
              uint32_t chain = UINT32_MAX;
              for (int i = lo; i < max; i++) {
                uint32_t split_pos = emit(c, nongreedy ? RE_SPLITNG : RE_SPLIT, 0, chain);
                chain = split_pos;
                emit_atom_copy(c, start, atom_size);
              }
              while (chain != UINT32_MAX) {
                uint32_t next = c->pat->code[chain].offset;
                patch(c, chain, c->code_len);
                chain = next;
              }
    NEW
  end

  def self.install(build)
    # The regexp fallback uses mruby's Unicode case tables, without loading
    # the mruby Regexp and MatchData classes into ORuby.
    build.cc.defines << "HAVE_MRUBY_REGEXP_GEM"
    output = File.join(build.build_dir, "src")
    overrides = File.join(build.build_dir, "oruby-core")
    inputs = File.join(MRUBY_ROOT, "src")
    {
      "vm" => :vm, "gc" => :gc, "state" => :state, "class" => :const_names, "refinement" => :refinement,
      "proc" => :proc_identity, "array" => :array_splat, "variable" => :variable,
      "error" => :chilled_mutation, "kernel" => :defined_queries, "object" => :kind_of_mt,
      "symbol" => :symbol_encodings, "numeric" => :numeric, "string" => :string_splice,
      "unicase" => :unicode_case
    }.each do |name, patch|
      original = File.join(inputs, "#{name}.c")
      generated = File.join(overrides, "#{name}.c")
      install_source(original, generated, patch)
    end
    build.cc.include_paths << inputs
    build.cc.include_paths << File.expand_path("..", __dir__)
    build.cc.include_paths << File.join(MRUBY_ROOT, "mrbgems/mruby-compiler/vendor/prism/include")
    build.cc.include_paths << File.join(MRUBY_ROOT, "build/prism/include")
    build.cc.include_paths << File.join(MRUBY_ROOT, "mrbgems/mruby-compiler/include")
    build.cc.include_paths << File.join(MRUBY_ROOT, "mrbgems/mruby-string-ext/src")
    build.cc.define_rules(output, overrides, build.exts.object)
    build.cc.define_rules(output, overrides, build.exts.presym_preprocessed)

    [
      ["mruby-objectspace-weakmap", "weakmap.c", :weakmap],
      ["mruby-objectspace", "mruby_objectspace.c", :objectspace],
      ["mruby-compiler", "codegen.c", :implicit_rest],
      ["mruby-compiler", "compile.c", :compile_source_encoding],
      ["mruby-compiler", "mruby_compat.c", :load_symbol_encoding],
      ["mruby-string-ext", "string.c", :chilled_uplus],
      ["mruby-fiber", "fiber.c", :fiber_root_transfer],
      ["mruby-method", "method.c", :method_lookup],
      ["mruby-coerce", "coerce.c", :coerce_missing],
      ["mruby-array-ext", "array.c", :cmperr],
      ["mruby-enum-ext", "enum.c", :cmperr],
      ["mruby-eval", "eval.c", :eval_source],
      ["mruby-metaprog", "metaprog.c", :metaclass_singleton_methods]
    ].each do |name, file, patch|
      relative = File.join("mrbgems", name, "src")
      install_source(File.join(MRUBY_ROOT, relative, file), File.join(overrides, relative, file), patch)
    end
    [
      "mruby-objectspace-weakmap", "mruby-objectspace", "mruby-compiler", "mruby-string-ext",
      "mruby-fiber", "mruby-method", "mruby-eval", "mruby-metaprog", "mruby-coerce",
      "mruby-array-ext", "mruby-enum-ext"
    ].each do |name|
      relative = File.join("mrbgems", name, "src")
      gem_output = File.join(build.build_dir, relative)
      gem_overrides = File.join(overrides, relative)
      # mruby-compiler's sources need its own flags (Prism's allocator and
      # depth, MRC_TARGET_MRUBY), which its mrbgem.rake sets up after this
      # runs: the rule asks for its compiler when it fires
      compiler = proc { (name == "mruby-compiler" && build.gems.find { |g| g.name == name }&.cc) || build.cc }
      build.cc.define_rules(gem_output, gem_overrides, build.exts.object, &compiler)
      build.cc.define_rules(gem_output, gem_overrides, build.exts.presym_preprocessed, &compiler)
    end

    if build.name == "host"
      original = File.join(MRUBY_ROOT, "mrbgems/mruby-regexp/src/re_exec.c")
      install_source(original, File.join(overrides, "regexp/re_exec.c"), :regexp_executor).invoke
      original = File.join(MRUBY_ROOT, "mrbgems/mruby-regexp/src/re_compile.c")
      install_source(original, File.join(overrides, "regexp/re_compile.c"), :regexp_compiler).invoke
      original = File.join(MRUBY_ROOT, "mrbgems/mruby-regexp/src/re_utf8.c")
      install_source(original, File.join(overrides, "regexp/re_utf8.c"), :regexp_unicode).invoke
    end
  end
end
