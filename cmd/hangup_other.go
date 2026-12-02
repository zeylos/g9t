//go:build !unix

package cmd

func quitOnHangup(program) (stop func()) { return func() {} }
