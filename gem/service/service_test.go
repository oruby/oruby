package service

import (
	"testing"

	"github.com/oruby/oruby"
)

func TestSecretAndRailsKeyPatch(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	Define(mrb)
	eval := func(code string) string {
		t.Helper()
		v, err := mrb.LoadString(code)
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		return mrb.String(v)
	}
	// outside a service: no secrets, no patch
	if got := eval(`ORuby.secret("RAILS_MASTER_KEY").inspect`); got != "nil" {
		t.Fatalf("secret outside a service = %s", got)
	}
	if _, srcs := oruby.AfterLoadSources("/app/gems/activesupport/lib/active_support/encrypted_file.rb"); srcs != nil {
		t.Fatalf("patch registered without secrets")
	}

	useSecrets(map[string]string{"RAILS_MASTER_KEY": "k3y", "DB": "pw"})
	defer func() { secrets = nil }()
	if got := eval(`[ORuby.secret("RAILS_MASTER_KEY"), ORuby.secret(:DB), ORuby.secret("NONE")].inspect`); got != `["k3y", "pw", nil]` {
		t.Fatalf("secrets = %s", got)
	}
	lib, srcs := oruby.AfterLoadSources("/app/vendor/bundle/gems/activesupport-8.1.0/lib/active_support/encrypted_file.rb")
	if lib != "active_support/encrypted_file.rb" || len(srcs) != 1 {
		t.Fatalf("AfterLoadSources = %q, %d sources", lib, len(srcs))
	}
	if _, srcs := oruby.AfterLoadSources("/app/lib/not_active_support/encrypted_file.rbx"); srcs != nil {
		t.Fatalf("patch matched another file")
	}
	// Rails' reader, then the patch: the secret wins, ENV is the fallback
	eval(`module ActiveSupport; class EncryptedFile
	  attr_reader :env_key
	  def initialize(k) = @env_key = k
	  def key = read_env_key
	  private def read_env_key = "from-env"
	end; end`)
	eval(srcs[0])
	if got := eval(`[ActiveSupport::EncryptedFile.new("RAILS_MASTER_KEY").key, ActiveSupport::EncryptedFile.new("OTHER").key, ActiveSupport::EncryptedFile.private_method_defined?(:read_env_key)].inspect`); got != `["k3y", "from-env", true]` {
		t.Fatalf("patched EncryptedFile = %s", got)
	}
}
