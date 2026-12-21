// Package service runs an oruby application as an operating system service
// (`oruby service install NAME -- bin/rails server`), Windows for now.
//
// The service is `oruby.exe service run NAME`, a small supervisor: it starts
// the application as a child oruby with its output in <app>/log/service.log,
// stops it as Ctrl-C would (SIGINT: Interrupt, or the app's trap) and lets
// the service manager restart it when it fails.
//
// Secrets (--secret NAME, given at install) are kept encrypted for the
// service's account alone. The application's process decrypts them into
// its own memory: they are never in the environment, so child processes
// and process listings do not see them. Ruby reads them as
// ORuby.secret("NAME"), and Rails takes RAILS_MASTER_KEY from there when
// ENV has none.
package service

import (
	"fmt"
	"os"

	"github.com/oruby/oruby"
)

// secrets are the service's secrets, decrypted by Child before Ruby runs
var secrets map[string]string

// railsKeyPatch makes ActiveSupport::EncryptedFile (Rails credentials)
// take its key (RAILS_MASTER_KEY) from the service's secrets, before ENV
// and config/master.key
const railsKeyPatch = `
class ActiveSupport::EncryptedFile
  alias_method :__oruby_read_env_key, :read_env_key
  def read_env_key
    ORuby.secret(env_key) || __oruby_read_env_key
  end
  private :read_env_key, :__oruby_read_env_key
end
`

// useSecrets makes values the process's secrets, and Rails credentials
// read their key from them
func useSecrets(values map[string]string) {
	secrets = values
	if len(values) > 0 {
		oruby.AfterLoadFile("active_support/encrypted_file.rb", railsKeyPatch)
	}
}

// Define defines ORuby.secret(name) in mrb: the service's secret of that
// name, nil without one (and outside a service)
func Define(mrb *oruby.MrbState) {
	mod := mrb.DefineModule("ORuby")
	mod.DefineClassMethod("secret", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		arg := mrb.GetArgsFirst()
		if !arg.IsString() {
			s, err := mrb.Funcall(arg, oruby.Sym_to_s)
			if err != nil {
				return mrb.RaiseError(err)
			}
			arg = s
		}
		if v, ok := secrets[mrb.String(arg)]; ok {
			return mrb.StrNew(v)
		}
		return mrb.NilValue()
	}, mrb.ArgsReq(1))
}

const usageText = `Usage: oruby service COMMAND NAME [options]

  install NAME [options] -- COMMAND...   install the service: it runs
                                         oruby COMMAND... (bin/rails server ...)
                                         with this PATH (C extensions' DLLs)
      --dir DIR          application directory (default: the current one)
      --secret NAME      a secret, asked for (or read from stdin, one line
                         each); repeatable. Ruby: ORuby.secret("NAME");
                         RAILS_MASTER_KEY is used by Rails credentials
      --account ACCOUNT  virtual (default: NT SERVICE\NAME), LocalService,
                         NetworkService or LocalSystem
      --env NAME=VALUE   an environment setting of the app (RAILS_ENV,
                         DISABLE_SSL...), not a secret; repeatable
      --stop-timeout SECONDS  graceful stop time before the app is ended (30)
      --manual           start on demand, not with Windows
      --display-name TEXT, --description TEXT
  remove NAME              stop and remove the service and its secrets
  start|stop|restart NAME
  status NAME
  set-secret NAME SECRET   replace (or add) a secret; restart to use it
  run NAME                 the service itself (the service manager runs it;
                           from a console it runs in the foreground)
`

func usage() int {
	fmt.Fprint(os.Stderr, usageText)
	return 2
}
