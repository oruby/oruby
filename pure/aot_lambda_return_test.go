package pure

import "testing"

func TestAotLambdaReturnWithDoneHomeEnv(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()

	// Simulate a lambda defined in a top-level/module frame whose AotEnv is already Done.
	doneHome := mrb.AotNewEnv(1, nil)
	doneHome.Done = true

	var lambdaFn AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, env *AotEnv) (Value, error) {
		if len(args) > 0 && args[0] == trueValue {
			err := mrb.AotReturn(IntValue(42), env)
			return nilValue, err
		}
		return IntValue(7), nil
	}

	cx := mrb.AotTopCtx()
	// 1. Strict lambda calling AotReturn with doneHome must return 42 cleanly.
	lam := mrb.AotBlock(lambdaFn, nilValue, cx, doneHome, true)
	v, err := mrb.Funcall(lam, "call", trueValue)
	if err != nil {
		t.Fatalf("strict lambda return failed: %v", err)
	}
	if v.Int() != 42 {
		t.Fatalf("got %d, want 42", v.Int())
	}

	// 2. Direct AotYield on strict lambda with doneHome must also return 42 cleanly.
	v, err = mrb.AotYield(lam, []Value{trueValue})
	if err != nil {
		t.Fatalf("AotYield strict lambda return failed: %v", err)
	}
	if v.Int() != 42 {
		t.Fatalf("got %d, want 42", v.Int())
	}

	// 3. Non-strict Proc calling AotReturn with doneHome must still raise LocalJumpError.
	procVal := mrb.AotBlock(lambdaFn, nilValue, cx, doneHome, false)
	if _, err := mrb.Funcall(procVal, "call", trueValue); err == nil {
		t.Fatal("expected LocalJumpError for non-strict Proc return after home Done")
	}
}
