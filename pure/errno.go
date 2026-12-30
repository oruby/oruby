// SystemCallError and the Errno classes: an Errno constant on each class,
// the strerror message, #errno, and SystemCallError.new(msg, errno) as the
// matching Errno class.
// Port of: error.c (syserr_initialize, set_syserr, syserr_errno) of MRI 4.1

package pure

import (
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

// errnoClasses are the Errno classes pure defines, by code. EWOULDBLOCK is
// EAGAIN, as in MRI where the two codes are equal.
var errnoClasses = append([]errnoClass{
	{"EPERM", syscall.EPERM}, {"ENOENT", syscall.ENOENT}, {"ESRCH", syscall.ESRCH},
	{"EINTR", syscall.EINTR}, {"EIO", syscall.EIO}, {"ENXIO", syscall.ENXIO},
	{"E2BIG", syscall.E2BIG}, {"ENOEXEC", syscall.ENOEXEC}, {"EBADF", syscall.EBADF},
	{"ECHILD", syscall.ECHILD}, {"EAGAIN", syscall.EAGAIN}, {"ENOMEM", syscall.ENOMEM},
	{"EACCES", syscall.EACCES}, {"EFAULT", syscall.EFAULT}, {"EBUSY", syscall.EBUSY},
	{"EEXIST", syscall.EEXIST}, {"EXDEV", syscall.EXDEV}, {"ENODEV", syscall.ENODEV},
	{"ENOTDIR", syscall.ENOTDIR}, {"EISDIR", syscall.EISDIR}, {"EINVAL", syscall.EINVAL},
	{"ENFILE", syscall.ENFILE}, {"EMFILE", syscall.EMFILE}, {"ENOTTY", syscall.ENOTTY},
	{"EFBIG", syscall.EFBIG}, {"ENOSPC", syscall.ENOSPC}, {"ESPIPE", syscall.ESPIPE},
	{"EROFS", syscall.EROFS}, {"EMLINK", syscall.EMLINK}, {"EPIPE", syscall.EPIPE},
	{"EDOM", syscall.EDOM}, {"ERANGE", syscall.ERANGE}, {"EDEADLK", syscall.EDEADLK},
	{"ENAMETOOLONG", syscall.ENAMETOOLONG}, {"ENOLCK", syscall.ENOLCK}, {"ENOSYS", syscall.ENOSYS},
	{"ENOTEMPTY", syscall.ENOTEMPTY}, {"ELOOP", syscall.ELOOP}, {"EINPROGRESS", syscall.EINPROGRESS},
	{"EALREADY", syscall.EALREADY}, {"ENOTSOCK", syscall.ENOTSOCK}, {"EDESTADDRREQ", syscall.EDESTADDRREQ},
	{"EMSGSIZE", syscall.EMSGSIZE}, {"EPROTOTYPE", syscall.EPROTOTYPE}, {"ENOPROTOOPT", syscall.ENOPROTOOPT},
	{"EPROTONOSUPPORT", syscall.EPROTONOSUPPORT}, {"EOPNOTSUPP", syscall.EOPNOTSUPP},
	{"EAFNOSUPPORT", syscall.EAFNOSUPPORT}, {"EADDRINUSE", syscall.EADDRINUSE},
	{"EADDRNOTAVAIL", syscall.EADDRNOTAVAIL}, {"ENETDOWN", syscall.ENETDOWN},
	{"ENETUNREACH", syscall.ENETUNREACH}, {"ENETRESET", syscall.ENETRESET},
	{"ECONNABORTED", syscall.ECONNABORTED}, {"ECONNRESET", syscall.ECONNRESET},
	{"ENOBUFS", syscall.ENOBUFS}, {"EISCONN", syscall.EISCONN}, {"ENOTCONN", syscall.ENOTCONN},
	{"ETIMEDOUT", syscall.ETIMEDOUT}, {"ECONNREFUSED", syscall.ECONNREFUSED},
	{"EHOSTDOWN", syscall.EHOSTDOWN}, {"EHOSTUNREACH", syscall.EHOSTUNREACH},
	{"ECANCELED", syscall.ECANCELED},
}, platformErrnos()...)

type errnoClass struct {
	name string
	code syscall.Errno
}

// errnoForeign are the names of error.c's known_errors.def a platform can
// lack. MRI makes them Errno::NOERROR there, or the class of the same code.
const errnoForeign = "EADV EAUTH EBADARCH EBADE EBADEXEC EBADFD EBADMACHO EBADMSG EBADR EBADRPC EBADRQC EBADSLT " +
	"EBFONT ECAPMODE ECHRNG ECOMM EDEADLOCK EDEVERR EDOOFUS EDOTDOT EDQUOT EFTYPE EHWPOISON EIDRM EILSEQ " +
	"EIPSEC EISNAM EKEYEXPIRED EKEYREJECTED EKEYREVOKED EL2HLT EL2NSYNC EL3HLT EL3RST ELAST ELIBACC ELIBBAD " +
	"ELIBEXEC ELIBMAX ELIBSCN ELNRNG EMEDIUMTYPE EMULTIHOP ENAVAIL ENEEDAUTH ENOANO ENOATTR ENOCSI ENODATA " +
	"ENOKEY ENOLINK ENOMEDIUM ENOMSG ENONET ENOPKG ENOPOLICY ENOSR ENOSTR ENOTBLK ENOTCAPABLE ENOTNAM " +
	"ENOTRECOVERABLE ENOTSUP ENOTUNIQ EOVERFLOW EOWNERDEAD EPFNOSUPPORT EPROCLIM EPROCUNAVAIL EPROGMISMATCH " +
	"EPROGUNAVAIL EPROTO EPWROFF EQFULL EREMCHG EREMOTE EREMOTEIO ERESTART ERFKILL ERPCMISMATCH ESHLIBVERS " +
	"ESHUTDOWN ESOCKTNOSUPPORT ESRMNT ESTALE ESTRPIPE ETIME ETOOMANYREFS ETXTBSY EUCLEAN EUNATCH EUSERS EXFULL"

// errnoNames are the Errno class names by code (SysFail).
var errnoNames = func() map[syscall.Errno]string {
	m := make(map[syscall.Errno]string, len(errnoClasses))
	for _, e := range errnoClasses {
		m[e.code] = e.name
	}
	return m
}()

// strerror is the C library's message for code: Go's text, which is the
// C library's in lower case, with a capital (MRI's "No such file or
// directory"), or "Unknown error" for a code with none.
func strerror(code int64) string {
	if s, ok := osStrerror(code); ok {
		return s
	}
	if code == 107 && runtime.GOOS == "darwin" {
		return "Capabilities insufficient" // newer than Go's list
	}
	if code > 0 && code < 1<<16 {
		if s := syscall.Errno(code).Error(); !strings.HasPrefix(s, "errno ") {
			r, n := utf8.DecodeRuneInString(s)
			return string(unicode.ToUpper(r)) + s[n:]
		}
	}
	if runtime.GOOS == "linux" {
		return "Unknown error " + strconv.FormatInt(code, 10)
	}
	return "Unknown error: " + strconv.FormatInt(code, 10)
}

func (mrb *MrbState) initErrno() {
	sce := mrb.DefineClass("SystemCallError", mrb.standardError)
	errnoMod := mrb.DefineModule("Errno")
	errnoSym := mrb.Intern("Errno")
	byCode := make(map[int64]*RClass, len(errnoClasses))
	for _, e := range errnoClasses {
		c := mrb.DefineClassUnder(errnoMod, e.name, sce)
		mrb.ConstSet(c, errnoSym, IntValue(int64(e.code)))
		byCode[int64(e.code)] = c
	}
	mrb.ConstSet(errnoMod, mrb.Intern("EWOULDBLOCK"), byCode[int64(syscall.EAGAIN)].Value())
	noError := mrb.DefineClassUnder(errnoMod, "NOERROR", sce)
	mrb.ConstSet(noError, errnoSym, IntValue(0))
	for name := range strings.FieldsSeq(errnoForeign) {
		if id := mrb.Intern(name); mrb.constGetOpt(errnoMod, id).IsUndef() {
			c := noError
			if known := byCode[int64(errnoAliases[name])]; known != nil {
				c = known
			}
			mrb.ConstSet(errnoMod, id, c.Value())
		}
	}

	toErrno := func(v Value) (int64, error) {
		switch {
		case v.IsInt():
			return v.Int(), nil
		case v.IsFloat():
			return int64(v.Float()), nil
		}
		i, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, err
		}
		return i.Int(), nil
	}
	toMsg := func(v Value) (Value, error) {
		if v.IsNil() {
			return v, nil
		}
		return mrb.convertType(v, MrbTTString, "String", "to_str")
	}
	// syserr_initialize
	mrb.DefineMethodV(sce, "initialize", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		e := self.exc()
		var msg, fn Value = nilValue, nilValue
		var code int64
		known := false
		if cv := mrb.constGetOpt(mrb.ClassOf(self), errnoSym); mrb.ClassOf(self) != sce && cv.IsInt() {
			if len(args) > 2 {
				return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 0..2)", len(args))
			}
			code, known = cv.Int(), true
			if len(args) > 0 {
				msg = args[0]
			}
			if len(args) > 1 {
				fn = args[1]
			}
		} else {
			if len(args) < 1 || len(args) > 3 {
				return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given %d, expected 1..3)", len(args))
			}
			msg = args[0]
			if len(args) == 1 && (msg.IsInt() || msg.IsFloat()) {
				// SystemCallError.new(errno)
				c, err := toErrno(msg)
				if err != nil {
					return mrb.RaiseError(err)
				}
				code, known, msg = c, true, nilValue
			} else if len(args) > 1 && !args[1].IsNil() {
				c, err := toErrno(args[1])
				if err != nil {
					return mrb.RaiseError(err)
				}
				code, known = c, true
			}
			if len(args) > 2 {
				fn = args[2]
			}
		}
		m, err := toMsg(msg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		var b strings.Builder
		if known {
			b.WriteString(strerror(code))
		} else {
			b.WriteString("unknown error")
		}
		if !fn.IsNil() && !m.IsNil() {
			s, err := mrb.Funcall(fn, "to_s")
			if err != nil {
				return mrb.RaiseError(err)
			}
			b.WriteString(" @ ")
			b.WriteString(s.String())
		}
		if !m.IsNil() {
			b.WriteString(" - ")
			b.WriteString(m.String())
		}
		e.mesg = mrb.StrNew(b.String())
		e.errno, e.hasErrno = code, known
		return self
	}, ArgsAny())
	mrb.DefineMethodV(sce, "errno", func(mrb *MrbState, self Value) Value {
		if e := self.exc(); e.hasErrno {
			return IntValue(e.errno)
		}
		// raised by Go code, without initialize: its class's
		if n := mrb.constGetOpt(mrb.ClassOf(self), mrb.Intern("Errno")); n.IsInt() {
			return n
		}
		return nilValue
	}, ArgsNone())
	// SystemCallError.new(msg, errno): an instance of errno's class (MRI
	// changes the new object's class in syserr_initialize)
	mrb.DefineClassMethodV(sce, "new", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		cls := self.Class()
		if cls == sce {
			var code Value = nilValue
			if len(args) == 1 && (args[0].IsInt() || args[0].IsFloat()) {
				code = args[0]
				args = nil
			} else if len(args) >= 2 && !args[1].IsNil() {
				code = args[1]
				args = append([]Value{args[0]}, args[2:]...)
			}
			if !code.IsNil() {
				if c, err := toErrno(code); err == nil {
					if k, ok := byCode[c]; ok {
						cls = k
					} else {
						args = mrb.GetArgs()
					}
				} else {
					return mrb.RaiseError(err)
				}
			} else {
				args = mrb.GetArgs()
			}
		}
		// allocate + initialize (Class#new would come back here)
		v, err := mrb.Funcall(cls.Value(), "allocate")
		if err == nil {
			_, err = mrb.FuncallArgv(v, mrb.Intern("initialize"), args, nil)
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsAny())
	// SystemCallError === exc: true for any SystemCallError with the same
	// errno (Errno::EAGAIN === an EWOULDBLOCK error)
	mrb.DefineClassMethodV(sce, "===", func(mrb *MrbState, self Value) Value {
		exc := mrb.GetArgsFirst()
		if !mrb.IsKindOf(exc, sce) {
			return falseValue
		}
		if self.Class() == sce || mrb.IsKindOf(exc, self.Class()) {
			return trueValue
		}
		mine := mrb.constGetOpt(self.Class(), errnoSym)
		e := exc.exc()
		return BoolValue(mine.IsInt() && e.hasErrno && e.errno == mine.Int())
	}, ArgsReq(1))
}
