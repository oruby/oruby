package pure

import "testing"

// TestAotNormalizeERBDigits: template paths with digits (_inv2.html.erb)
// get a stable name too, or their compiled body never matches.
func TestAotNormalizeERBDigits(t *testing.T) {
	for _, name := range []string{
		"_app_views_notifications__inv2_html_erb___1234_5678",
		"_app_views_users_index_html_erb__99_1",
	} {
		src := "# frozen_string_literal: true\ndef " + name + "(local_assigns, output_buffer)\nend"
		canon, method, ok := AotNormalizeERB(src, "app/views/x.html.erb")
		if !ok || method != name || canon != "# frozen_string_literal: true\ndef "+AotERBMethodPlaceholder+"(local_assigns, output_buffer)\nend" {
			t.Fatalf("%s: ok=%v method=%q canon=%q", name, ok, method, canon)
		}
	}
}
