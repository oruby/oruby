module github.com/oruby/oruby/bench/pure_rack_sqlite

go 1.27.0

require (
	github.com/oruby/oruby v0.0.0
	github.com/oruby/oruby/goext v0.0.0
)

require (
	github.com/mattn/go-sqlite3 v1.14.16 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace github.com/oruby/oruby => ../..

replace github.com/oruby/oruby/goext => ../../goext
