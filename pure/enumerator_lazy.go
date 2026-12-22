package pure

// lazyEnumData holds the source enumerable and per-element step for Enumerator::Lazy.
type lazyEnumData struct {
	src  Value
	refs []Value
	fn   *RProc
	step func(mrb *MrbState, y Value, args []Value) (stop bool, err error)
}

func (d *lazyEnumData) gcMark(mark func(Value)) {
	mark(d.src)
	for _, r := range d.refs {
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
		if d == nil {
			return self
		}
		y := mrb.allocObject(yielderCls)
		_ = mrb.SetIV(y, "@blk", blk)
		stopped := false
		var stopErr error
		cb := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
			if stopped {
				return mrb.Raise(mrb.stopIteration, "iteration reached an end")
			}
			args := mrb.GetArgs()
			var err error
			if d.step != nil {
				var stop bool
				stop, err = d.step(mrb, y, args)
				if stop {
					stopped = true
					if err == nil {
						return mrb.Raise(mrb.stopIteration, "iteration reached an end")
					}
				}
			} else if d.fn != nil {
				callArgs := make([]Value, 1, 1+len(args))
				callArgs[0] = y
				callArgs = append(callArgs, args...)
				_, err = mrb.CallProc(d.fn, procSelf(d.fn), callArgs, nil)
			} else {
				err = yieldArgs(y, args)
			}
			if err != nil {
				stopErr = err
				return mrb.RaiseError(err)
			}
			return nilValue
		})
		_, err := mrb.FuncallArgv(d.src, mrb.Intern("each"), nil, cb)
		if err != nil {
			if re, ok := err.(*RubyError); ok && re.exc != nil && mrb.IsKindOf(re.Exception(), mrb.stopIteration) && stopped && stopErr == nil {
				return self
			}
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())

	mrb.DefineMethodV(mrb.enumerableModule, "lazy", func(mrb *MrbState, self Value) Value {
		return newLazy(&lazyEnumData{src: self})
	}, ArgsNone())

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
		if arr.Type() == MrbTTArray && len(arr.ary().a) > 0 {
			return arr.ary().a[0]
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
			src: self,
			fn:  bp,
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
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
				if err != nil {
					return false, err
				}
				if v.Type() == MrbTTArray {
					for _, el := range v.ary().a {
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
		if n == 0 {
			return newLazy(&lazyEnumData{src: mrb.AryNew()})
		}
		rem := n
		return newLazy(&lazyEnumData{
			src: self,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				if rem <= 0 {
					return true, nil
				}
				rem--
				if err := yieldArgs(y, args); err != nil {
					return false, err
				}
				return rem <= 0, nil
			},
		})
	}, ArgsReq(1))

	lazyCls.DefineMethodV("drop", func(mrb *MrbState, self Value) Value {
		n := mrb.GetArgsFirst().Int()
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "attempt to drop negative size")
		}
		rem := n
		return newLazy(&lazyEnumData{
			src: self,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				if rem > 0 {
					rem--
					return false, nil
				}
				return false, yieldArgs(y, args)
			},
		})
	}, ArgsReq(1))

	lazyCls.DefineMethodV("take_while", func(mrb *MrbState, self Value) Value {
		bp, ok := requireBlock(mrb)
		if !ok {
			return mrb.Raise(mrb.argumentError, "tried to call lazy take_while without a block")
		}
		return newLazy(&lazyEnumData{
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
		dropping := true
		return newLazy(&lazyEnumData{
			src: self,
			fn:  bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				if dropping {
					v, err := mrb.CallProc(bp, procSelf(bp), args, nil)
					if err != nil {
						return false, err
					}
					if v.Truthy() {
						return false, nil
					}
					dropping = false
				}
				return false, yieldArgs(y, args)
			},
		})
	}, ArgsNone())

	grepHelper := func(invert bool) func(*MrbState, Value) Value {
		return func(mrb *MrbState, self Value) Value {
			pat := mrb.GetArgsFirst()
			blk := mrb.GetArgsBlock()
			var bp *RProc
			if blk.Type() == MrbTTProc {
				bp = blk.proc()
			}
			return newLazy(&lazyEnumData{
				src:  self,
				refs: []Value{pat},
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
		seen := mrb.HashNew()
		blk := mrb.GetArgsBlock()
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		return newLazy(&lazyEnumData{
			src:  self,
			refs: []Value{seen},
			fn:   bp,
			step: func(mrb *MrbState, y Value, args []Value) (bool, error) {
				item := packItem(args)
				key := item
				if bp != nil {
					var err error
					key, err = mrb.CallProc(bp, procSelf(bp), args, nil)
					if err != nil {
						return false, err
					}
				}
				if _, ok := seen.hash().get(mrb, key); ok {
					return false, nil
				}
				mrb.HashSet(seen, key, TrueValue())
				return false, yieldArgs(y, args)
			},
		})
	}, ArgsNone())
}
