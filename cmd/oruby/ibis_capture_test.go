package main

import (
	"bytes"
	"testing"

	"github.com/oruby/oruby"
)

func TestIbisMethodBodyAfterBoot(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	result, err := mrb.Eval(`
require "ibis/snapshot"

class IbisCaptureFixture
  def value = 7
  alias aliased_value value

  offset = 4
  define_method(:add) { |value| value + offset }
end

module IbisCaptureModule
  def self.is_a?(*) = true
end
raise "incorrect class classification" unless IbisSnapshot.class_object?(IbisCaptureFixture) &&
  !IbisSnapshot.class_object?(IbisCaptureModule)

names = [:value, :aliased_value, :add]
bodies = names.map { |name| IbisSnapshot.method_body(IbisCaptureFixture.instance_method(name)) }
bodies << IbisSnapshot.method_body(String.instance_method(:length))
bodies << IbisSnapshot.method_body(BasicObject.instance_method(:!=))
`)
	if err != nil {
		t.Fatal(err)
	}
	bodies := oruby.RArraySlice(result.Value())
	if len(bodies) != 5 || !bodies[3].IsNil() || !bodies[4].IsNil() {
		t.Fatal("expected three Ruby methods and two runtime methods")
	}
	var images [][]byte
	for index, value := range bodies[:3] {
		body := oruby.RArraySlice(value)
		if len(body) != 2 || body[1].Bool() != (index == 2) {
			t.Fatalf("unexpected body or closure flag for method %d", index)
		}
		image := body[0].Bytes()
		irep, err := mrb.ReadIrep(image)
		if err != nil || irep.IsNil() || irep.ILen() == 0 {
			t.Fatalf("method %d has invalid RITE bytecode: %v", index, err)
		}
		images = append(images, image)
	}
	if !bytes.Equal(images[0], images[1]) {
		t.Fatal("alias does not capture the same body as the original method")
	}
}
