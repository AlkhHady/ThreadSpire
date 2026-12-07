package console

import (
	"io"
	"os/exec"
	"runtime"
	"testing"

	"threadspire/internal/module"
)

func BenchmarkParser(b *testing.B) {
	for i := 0; i < b.N; i++ {
		if _, err := parseInput(`set TARGET "127.0.0.1"`); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRegistryLookup(b *testing.B) {
	reg := module.NewRegistry()
	_ = reg.Register(module.Module{
		ID: "recon/sample", Name: "Sample", Category: "recon", Description: "Lookup benchmark.", Status: module.StatusImplemented,
	})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, ok := reg.Lookup("recon/sample"); !ok {
			b.Fatal("lookup failed")
		}
	}
}

func BenchmarkCommandDispatch(b *testing.B) {
	c := newConsole(nil, io.Discard, io.Discard, nil)
	defer c.sessions.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := c.execute("version"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProcessStartup(b *testing.B) {
	if runtime.GOOS == "windows" {
		b.Skip("/bin/true is Unix-specific")
	}
	for i := 0; i < b.N; i++ {
		if err := exec.Command("/bin/true").Run(); err != nil {
			b.Fatal(err)
		}
	}
}
