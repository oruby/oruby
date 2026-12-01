// MrbAspec, a method's argument spec.
// Port of: include/mruby.h (MRB_ARGS_*), include/mruby/proc.h (MRB_ASPEC_*)

package pure

// MrbAspec is a method's argument spec (mrb_aspec).
type MrbAspec uint32

// Argument spec constructors (MRB_ARGS_*).
func ArgsReq(n uint32) MrbAspec { return MrbAspec(n&0x1f) << 18 }

func ArgsOpt(n uint32) MrbAspec { return MrbAspec(n&0x1f) << 13 }

func ArgsArg(r, o uint32) MrbAspec { return ArgsReq(r) | ArgsOpt(o) }

func ArgsRest() MrbAspec { return 1 << 12 }

func ArgsPost(n uint32) MrbAspec { return MrbAspec(n&0x1f) << 7 }

func ArgsBlock() MrbAspec { return 1 }

func ArgsAny() MrbAspec { return ArgsRest() }

func ArgsNone() MrbAspec { return 0 }

func ArgsKey(n uint32, d bool) MrbAspec {
	a := MrbAspec(n&0x1f) << 2
	if d {
		a |= 2
	}
	return a
}

func (a MrbAspec) req() int { return int(a>>18) & 0x1f }

func (a MrbAspec) opt() int { return int(a>>13) & 0x1f }

func (a MrbAspec) rest() int { return int(a>>12) & 1 }

func (a MrbAspec) post() int { return int(a>>7) & 0x1f }

func (a MrbAspec) key() int { return int(a>>2) & 0x1f }

func (a MrbAspec) kdict() int { return int(a>>1) & 1 }

func (a MrbAspec) noblock() bool { return (a>>23)&1 != 0 }
