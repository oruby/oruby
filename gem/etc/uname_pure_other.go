//go:build oruby_pure && !unix

package etc

func platformUname() [][2]string { return nil }
