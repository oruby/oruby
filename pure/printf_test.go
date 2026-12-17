package pure

import "testing"

func TestKernelPrintf(t *testing.T) {
	out, err := run(t, `
class Output
  attr_reader :text

  def write(text)
    @text = text
  end
end

class FormatString
  def to_str
    "value=%i %%"
  end
end

raise "no arguments" unless printf.nil?
raise "return value" unless printf("%.3f", 3.0).nil?
sink = Output.new
raise "explicit output" unless Kernel.printf(sink, FormatString.new, 42).nil? && sink.text == "value=42 %"
$stdout = sink
raise "redirected output" unless printf("%s", "redirected").nil? && sink.text == "redirected"
begin
  printf(nil, "%s", "invalid destination")
  raise "accepted nil output"
rescue NoMethodError
end
`)
	if err != nil || out != "3.000" {
		t.Fatalf("printf output = %q, error = %v", out, err)
	}
}
