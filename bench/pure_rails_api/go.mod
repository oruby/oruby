module github.com/oruby/oruby/bench/pure_rails_api

go 1.27.0

require (
	github.com/oruby/oruby v0.0.0
	github.com/oruby/oruby/goext v0.0.0
)

require (
	github.com/creack/pty v1.1.24 // indirect
	github.com/dlclark/regexp2/v2 v2.13.0 // indirect
	github.com/mattn/go-sqlite3 v1.14.16 // indirect
	github.com/ncruces/go-sqlite3 v0.38.2 // indirect
	github.com/ncruces/go-sqlite3-wasm/v6 v6.7.35401 // indirect
	github.com/ncruces/julianday v1.0.0 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	software.sslmate.com/src/go-pkcs12 v0.7.4 // indirect
)

replace github.com/oruby/oruby => ../..

replace github.com/oruby/oruby/goext => ../../goext
