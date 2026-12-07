package pure

import "testing"

func TestCatchRotatorRepro(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
class Base
  def read_message(msg)
    msg == "bad" ? throw(:invalid_message_format, "bad") : "ok:#{msg}"
  end
end
class Sub < Base
  def read_message(msg)
    thrown, err = catch_rotation_error do
      return super(msg)
    end
    throw thrown, err
  end
  def catch_rotation_error(&block)
    error = catch :invalid_message_format do
      error = catch :invalid_message_serialization do
        return [nil, block.call]
      end
      return [:invalid_message_serialization, error]
    end
    [:invalid_message_format, error]
  end
end
def catch_and_ignore(tag, &block)
  catch(tag) { return block.call }
  nil
end
[
  catch_and_ignore(:invalid_message_format) { Sub.new.read_message("good") },
  catch_and_ignore(:invalid_message_format) { Sub.new.read_message("bad") },
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.inspectString(v); got != `["ok:good", nil]` {
		t.Fatalf("got %s", got)
	}
}
