//go:build !darwin

package file

func foldsCase(string) bool { return false }

func nameOnDisk(string) string { return "" }
