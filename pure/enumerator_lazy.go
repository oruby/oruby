package pure

import (
	"slices"
	"strings"
)

// lazyEnumData holds the source enumerable and per-element step for Enumerator::Lazy.
type lazyEnumData struct {
	src  Value
	refs []Value
	fn   *RProc
	step lazyStep
	// start makes the step of one run, for one that keeps state (take, zip);
	// y, which lives as long as the run, holds its objects for the GC
	start func(mrb *MrbState, y Value) (lazyStep, error)
	// size is #size from the source's; nil when it is unknown
	size func(mrb *MrbState, src Value) Value
	// op and args are the call this lazy came from, for inspect
	op   string
	args []Value
	// empty: take(0), which does not run its source
	empty bool
}

type lazyStep func(mrb *MrbState, y Value, args []Value) (stop bool, err error)

// lazySameSize is the size of a lazy with one element per source element.
func lazySameSize(_ *MrbState, src Value) Value { return src }

func (d *lazyEnumData) gcMark(mark func(Value)) {
	mark(d.src)
	for _, r := range d.refs {
		mark(r)
	}
	for _, r := range d.args {
		mark(r)
	}
	if d.fn != nil {
		mark(d.fn.Value())
	}
}

func (mrb *MrbState) initEnumeratorLazy(enumCls, yielderCls *RClass) {
	lazyCls := mrb.DefineClassUnder(enumCls, "Lazy", enumCls)
	MrbSetInstanceTT(lazyCls, MrbTTCData)

	newLazy := func(d *lazyEnumData) Value {
		obj := mrb.allocObject(lazyCls)
		mrb.DataSetInterface(obj, d)
		return obj
	}
	getLazy := func(self Value) *lazyEnumData {
		d, _ := mrb.DataGetInterface(self).(*lazyEnumData)
		return d
	}
	packItem := func(args []Value) Value {
		if len(args) == 1 {
			return args[0]
		}
		return mrb.AryNewFrom(args) // args may be the caller's registers
	}
	yieldArgs := func(y Value, args []Value) error {
		blk := mrb.GetIV(y, "@blk")
		if blk.IsNil() {
			return nil
		}
		_, err := mrb.Yield(blk, args...)
		return err
	}

	lazyCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) < 1 {
			return mrb.RaiseError(mrb.argnumErrorRange(len(args), 1, 2))
		}
		d := &lazyEnumData{src: args[0]}
		if len(args) > 1 {
			size := args[1]
			d.refs = []Value{size}
			d.size = func(*MrbState, Value) Value { return size }
		}
		if blk := mrb.GetArgsBlock(); blk.Type() == MrbTTProc {
			d.fn = blk.proc()
		}
		mrb.DataSetInterface(self, d)
		return self
	}, ArgsArg(1, 1))

	lazyCls.DefineMethodV("each", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			return self
		}
		d := getLazy(self)
		if d == nil || d.empty {
			return self
		}
		y := mrb.allocObject(yielderCls)
		_ = mrb.SetIV(y, "@blk", blk)
		stopped, step := false, d.step
		if d.start != nil {
			var err error
			if step, err = d.start(mrb, y); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if err := mrb.enumEach(d.src, func(args []Value) (bool, error) {
			if stopped {
				return false, nil
			}
			var err error
			if step != nil {
				stopped, err = step(mrb, y, args)
			} else if d.fn != nil {
				callArgs := make([]Value, 1, 1+len(args))
				callArgs[0] = y
				callArgs = append(callArgs, args...)
				_, err = mrb.CallProc(d.fn, procSelf(d.fn), callArgs, nil)
			} else {
				err = yieldArgs(y, args)
			}
			return !stopped, err
		}); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())

	mrb.DefineMethodV(mrb.enumerableModule, "lazy", func(mrb *MrbState, self Value) Value {
		return newLazy(&lazyEnumData{src: self, size: lazySameSize})
	}, ArgsNone())

	lazyCls.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
		d := getLazy(self)
		if d == nil || d.size == nil {
			return nilValue
		}
		src := nilValue
		if mrb.RespondTo(d.src, mrb.Intern("size")) {
			v, err := mrb.Funcall(d.src, "size")
			if err != nil {
				return mrb.RaiseError(err)
			}
			src = v
		}
		return d.size(mrb, src)
	}, ArgsNone())
	inspect := func(mrb *MrbState, self Value) Value {
		d := getLazy(self)
		name := mrb.ClassName(mrb.ObjClass(self))
		if d == nil {
			return mrb.StrNew("#<" + name + ": uninitialized>")
		}
		var b strings.Builder
		b.WriteString("#<" + name + ": " + mrb.inspectString(d.src))
		if d.op != "" {
			b.WriteString(":" + d.op)
		}
		for i, a := range d.args {
			b.WriteString([]string{"(", ", "}[min(i, 1)] + mrb.inspectString(a))
		}
		if len(d.args) > 0 {
			b.WriteByte(')')
		}
		b.WriteByte('>')
		return mrb.StrNew(b.String())
	}
	lazyCls.DefineMethodV("inspect", inspect, ArgsNone())

	lazyCls.DefineMethodV("lazy", func(mrb *MrbState, self Value) Value {
		return self
	}, ArgsNone())

	lazyCls.DefineMethodV("eager", func(mrb *MrbState, self Value) Value {
		obj := mrb.allocObject(enumCls)
		mrb.DataSetInterface(obj, &enumeratorData{obj: self, mid: mrb.Intern("each")})
		return obj
	}, ArgsNone())

	mrb.AliasMethod(lazyCls, mrb.Intern("force"), mrb.Intern("to_a"))

	lazyCls.DefineMethodV("first", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) > 0 {
			n := args[0].Int()
			if n < 0 {
				return mrb.Raise(mrb.argumentError, "negative array size")
			}
			taken, err := mrb.Funcall(self, "take", IntValue(n))
			if err != nil {
				return mrb.RaiseError(err)
			}
			arr, err := mrb.Funcall(taken, "to_a")
			if err != nil {
				return mrb.RaiseError(err)
			}
			return arr
		}
		taken, err := mrb.Funcall(self, "take", IntValue(1))
		if err != nil {
			return mrb.RaiseError(err)
		}
		arr, err := mrb.Funcall(taken, "to_a")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if arr.Type() == MrbTTArray && len(arr.ary().slice()) > 0 {
			return arr.ary().slice()[0]
		}
		return nilValue
	}, ArgsOpt(1))

	requireBlock := func(mrb *MrbState) (*RProc, bool) {
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			return nil, false
		}
		return blk.proc(), true
	}

	mapFn := func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy map without a block")
		}
		return newLazy(&lazyEnumData{
			op:   "map",
			size: lazySameSize,
			src:  self,
			fn:   bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
				if err != nil {
					return false, err
				}
				return false, yieldArgs(y, []Value{v})
			},
		})
	}
	lazyCls.DefineMethodV("map", mapFn, ArgsNone())
	mrb.AliasMethod(lazyCls, mrb.Intern("collect"), mrb.Intern("map"))

	selectFn := func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy select without a block")
		}
		return newLazy(&lazyEnumData{
			op:  "select",
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
				if err != nil {
					return false, err
				}
				if v.Truthy() {
					return false, yieldArgs(y, args)
				}
				return false, nil
			},
		})
	}
	lazyCls.DefineMethodV("select", selectFn, ArgsNone())
	mrb.AliasMethod(lazyCls, mrb.Intern("find_all"), mrb.Intern("select"))
	mrb.AliasMethod(lazyCls, mrb.Intern("filter"), mrb.Intern("select"))

	lazyCls.DefineMethodV("reject", func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy reject without a block")
		}
		return newLazy(&lazyEnumData{
			op:  "reject",
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
				if err != nil {
					return false, err
				}
				if !v.Truthy() {
					return false, yieldArgs(y, args)
				}
				return false, nil
			},
		})
	}, ArgsNone())

	lazyCls.DefineMethodV("filter_map", func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy filter_map without a block")
		}
		return newLazy(&lazyEnumData{
			op:  "filter_map",
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
				if err != nil {
					return false, err
				}
				if v.Truthy() {
					return false, yieldArgs(y, []Value{v})
				}
				return false, nil
			},
		})
	}, ArgsNone())

	flatMapFn := func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy flat_map without a block")
		}
		return newLazy(&lazyEnumData{
			op:  "flat_map",
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
				if err != nil {
					return false, err
				}
				if v.Type() == MrbTTArray {
					for _, el := range v.ary().slice() {
						if err := yieldArgs(y, []Value{el}); err != nil {
							return false, err
						}
					}
					return false, nil
				}
				if mrb.RespondTo(v, mrb.Intern("each")) {
					var innerErr error
					cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
						if err := yieldArgs(y, mrb.GetArgs()); err != nil {
							innerErr = err
							return mrb.RaiseError(err)
						}
						return nilValue
					})
					if _, err := mrb.FuncallArgv(v, mrb.Intern("each"), nil, cb); err != nil {
						if innerErr != nil {
							return false, innerErr
						}
						return false, err
					}
					return false, nil
				}
				return false, yieldArgs(y, []Value{v})
			},
		})
	}
	lazyCls.DefineMethodV("flat_map", flatMapFn, ArgsNone())
	mrb.AliasMethod(lazyCls, mrb.Intern("collect_concat"), mrb.Intern("flat_map"))

	lazyCls.DefineMethodV("take", func(mrb *MrbState, self Value) Value {
		n := mrb.GetArgsFirst().Int()
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "attempt to take negative size")
		}
		return newLazy(&lazyEnumData{
			src: self, op: "take", args: []Value{IntValue(n)},
			size: func(mrb *MrbState, src Value) Value {
				if src.IsInt() && src.Int() < n || src.IsNil() {
					return src
				}
				return IntValue(n)
			},
			start: func(mrb *MrbState, _ Value) (lazyStep, error) {
				rem := n
				return func(mrb *MrbState, y Value, args []Value) (bool, error) {
					rem--
					if err := yieldArgs(y, args); err != nil {
						return false, err
					}
					return rem <= 0, nil
				}, nil
			},
			empty: n == 0,
		})
	}, ArgsReq(1))

	lazyCls.DefineMethodV("drop", func(mrb *MrbState, self Value) Value {
		n := mrb.GetArgsFirst().Int()
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "attempt to drop negative size")
		}
		return newLazy(&lazyEnumData{
			src: self, op: "drop", args: []Value{IntValue(n)},
			size: func(mrb *MrbState, src Value) Value {
				if src.IsInt() {
					return IntValue(max(src.Int()-n, 0))
				}
				return src
			},
			start: func(mrb *MrbState, _ Value) (lazyStep, error) {
				rem := n
				return func(mrb *MrbState, y Value, args []Value) (bool, error) {
					if rem > 0 {
						rem--
						return false, nil
					}
					return false, yieldArgs(y, args)
				}, nil
			},
		})
	}, ArgsReq(1))

	lazyCls.DefineMethodV("take_while", func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy take_while without a block")
		}
		return newLazy(&lazyEnumData{
			op:  "take_while",
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
				if err != nil {
					return false, err
				}
				if !v.Truthy() {
					return true, nil
				}
				return false, yieldArgs(y, args)
			},
		})
	}, ArgsNone())

	lazyCls.DefineMethodV("drop_while", func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy drop_while without a block")
		}
		return newLazy(&lazyEnumData{
			src: self, op: "drop_while",
			fn: bp,
			start: func(mrb *MrbState, _ Value) (lazyStep, error) {
				dropping := true
				return func(mrb *MrbState, y Value, args []Value) (bool, error) {
					if dropping {
						v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
						if err != nil || v.Truthy() {
							return false, err
						}
						dropping = false
					}
					return false, yieldArgs(y, args)
				}, nil
			},
		})
	}, ArgsNone())

	grepHelper := func(invert bool) func(*MrbState, Value) Value {
		op := "grep"
		if invert {
			op = "grep_v"
		}
		return func(mrb *MrbState, self Value) Value {
			pat := mrb.GetArgsFirst()
			blk := mrb.GetArgsBlock()
			var bp *RProc
			if blk.Type() == MrbTTProc {
				bp = blk.proc()
			}
			return newLazy(&lazyEnumData{
				src:  self,
				op:   op,
				args: []Value{pat},
				fn:   bp,
				step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
					item := packItem(args)
					m, err := mrb.Funcall(pat, "===", item)
					if err != nil {
						return false, err
					}
					if m.Truthy() != invert {
						if bp != nil {
							v, err := mrb.CallProc(bp, procSelf(bp), []Value{item}, nil)
							if err != nil {
								return false, err
							}
							return false, yieldArgs(y, []Value{v})
						}
						return false, yieldArgs(y, []Value{item})
					}
					return false, nil
				},
			})
		}
	}
	lazyCls.DefineMethodV("grep", grepHelper(false), ArgsReq(1))
	lazyCls.DefineMethodV("grep_v", grepHelper(true), ArgsReq(1))

	// compact: the non-nil values (several yielded values count as one Array)
	lazyCls.DefineMethodV("compact", func(mrb *MrbState, self Value) Value {
		return newLazy(&lazyEnumData{
			op:  "compact",
			src: self,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				if packItem(args).IsNil() {
					return false, nil
				}
				return false, yieldArgs(y, args)
			},
		})
	}, ArgsNone())

	// tap_each: calls the block with each value, passing the value on
	lazyCls.DefineMethodV("tap_each", func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy tap_each without a block")
		}
		return newLazy(&lazyEnumData{
			op:  "tap_each",
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				if _, err := mrb.CallProc(bp, procSelf(bp), args, nil); err != nil {
					return false, err
				}
				return false, yieldArgs(y, args)
			},
		})
	}, ArgsNone())

	lazyCls.DefineMethodV("uniq", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		d := &lazyEnumData{src: self, op: "uniq", fn: bp}
		d.start = func(mrb *MrbState, y Value) (lazyStep, error) {
			seen := mrb.HashNew()
			_ = mrb.SetIV(y, "@state", seen)
			return func(mrb *MrbState, y Value, args []Value) (bool, error) {
				key := packItem(args)
				if bp != nil {
					var err error
					key, err = mrb.CallProc(bp, procSelf(bp), args, nil)
					if err != nil {
						return false, err
					}
				}
				if !seen.hash().add(mrb, key) {
					return false, mrb.takeError()
				}
				return false, yieldArgs(y, args)
			}, nil
		}
		return newLazy(d)
	}, ArgsNone())

	// zip: arrays by index, anything else through an Enumerator's next, so
	// that each source is read only as far as the lazy is
	lazyCls.DefineMethodV("zip", func(mrb *MrbState, self Value) Value {
		others := slices.Clone(mrb.GetArgs())
		if blk := mrb.GetArgsBlock(); blk.Type() == MrbTTProc {
			eagerZip, _ := mrb.FindMethod(mrb.enumerableModule, mrb.Intern("zip"))
			v, err := mrb.callFoundMethodKw(self, mrb.Intern("zip"), eagerZip, mrb.enumerableModule, others, nilValue, blk.proc())
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		for _, o := range others {
			if o.Type() != MrbTTArray && !mrb.RespondTo(o, mrb.Intern("each")) {
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (must respond to :each)", mrb.ClassName(mrb.ObjClass(o)))
			}
		}
		d := &lazyEnumData{src: self, op: "zip", args: others, size: lazySameSize}
		d.start = func(mrb *MrbState, y Value) (lazyStep, error) {
			state := mrb.AryNewFrom(others)
			_ = mrb.SetIV(y, "@state", state)
			srcs := state.ary().slice()
			for i, o := range others {
				if o.Type() == MrbTTArray {
					continue
				}
				e, err := mrb.Funcall(o, "to_enum", SymbolValue(mrb.Intern("each")))
				if err != nil {
					return nil, err
				}
				srcs[i] = e
				mrb.wb(state.basic(), e)
			}
			at := 0
			return func(mrb *MrbState, y Value, args []Value) (bool, error) {
				row := mrb.AryNewFromValues(packItem(args))
				mrb.GCProtect(row)
				for i, o := range srcs {
					v := nilValue
					switch {
					case o.IsNil(): // ended
					case o.Type() == MrbTTArray:
						v = aryEntry(o.ary().slice(), at)
					default:
						var err error
						if v, err = mrb.Funcall(o, "next"); err != nil {
							if !mrb.ObjIsKindOf(objValue(mrb.errExc(err)), mrb.errClass("StopIteration", mrb.indexError)) {
								return false, err
							}
							mrb.ClearExc()
							v, srcs[i] = nilValue, nilValue
						}
					}
					mrb.AryPush(row, v)
				}
				at++
				return false, yieldArgs(y, []Value{row})
			}, nil
		}
		return newLazy(d)
	}, ArgsAny())

	// with_index(offset = 0): [element, index]; with a block, the elements,
	// the block called with each and its index
	withIndex := func(op string) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			from := int64(0)
			var given []Value
			if a := mrb.GetArgs(); len(a) > 0 && op == "with_index" {
				given = []Value{a[0]}
				if !a[0].IsNil() {
					v, err := mrb.convertType(a[0], MrbTTInteger, "Integer", "to_int")
					if err != nil {
						return mrb.RaiseError(err)
					}
					from = v.Int()
				}
			}
			var bp *RProc
			if blk := mrb.GetArgsBlock(); blk.Type() == MrbTTProc {
				bp = blk.proc()
			}
			return newLazy(&lazyEnumData{
				src: self, op: op, args: given, fn: bp, size: lazySameSize,
				start: func(mrb *MrbState, _ Value) (lazyStep, error) {
					i := from
					return func(mrb *MrbState, y Value, args []Value) (bool, error) {
						item, at := packItem(args), IntValue(i)
						mrb.GCProtect(item)
						i++
						if bp == nil {
							return false, yieldArgs(y, []Value{mrb.AryNewFromValues(item, at)})
						}
						if _, err := mrb.CallProc(bp, procSelf(bp), []Value{item, at}, nil); err != nil {
							return false, err
						}
						return false, yieldArgs(y, []Value{item})
					}, nil
				},
			})
		}
	}
	lazyCls.DefineMethodV("with_index", withIndex("with_index"), ArgsOpt(1))
	lazyCls.DefineMethodV("each_with_index", withIndex("each_with_index"), ArgsNone())

	toEnumLazy := func(mrb *MrbState, self Value) Value {
		args, kw := mrb.enumArgsKw()
		mid := mrb.Intern("each")
		var rest []Value
		if len(args) >= 1 {
			mid = mrb.symArg(args[0])
		}
		if len(args) > 1 {
			rest = append([]Value(nil), args[1:]...)
		}
		var sizeBlk *RProc
		if blk := mrb.GetArgsBlock(); blk.Type() == MrbTTProc {
			sizeBlk = blk.proc()
		}
		var sizeFn func(*MrbState, Value) Value
		if sizeBlk != nil {
			sizeFn = func(mrb *MrbState, _ Value) Value {
				v, err := mrb.CallProc(sizeBlk, self, rest, nil)
				if err != nil {
					return nilValue
				}
				return v
			}
		}
		enumCls := mrb.ClassGet("Enumerator")
		gen := mrb.allocObject(enumCls)
		mrb.DataSetInterface(gen, &enumeratorData{
			obj:  self,
			mid:  mid,
			args: rest,
			kw:   kw,
		})
		return newLazy(&lazyEnumData{
			src:  gen,
			op:   "to_enum",
			args: rest,
			size: sizeFn,
			start: func(mrb *MrbState, _ Value) (lazyStep, error) {
				return func(mrb *MrbState, y Value, args []Value) (bool, error) {
					return false, yieldArgs(y, args)
				}, nil
			},
		})
	}
	lazyCls.DefineMethodV("to_enum", toEnumLazy, ArgsAny())
	mrb.AliasMethod(lazyCls, mrb.Intern("enum_for"), mrb.Intern("to_enum"))
}
