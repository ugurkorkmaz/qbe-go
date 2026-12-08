package httpserver_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/ugurkorkmaz/qbe-go/arch"
	"github.com/ugurkorkmaz/qbe-go/arch/amd64"
	"github.com/ugurkorkmaz/qbe-go/arch/arm64"
	"github.com/ugurkorkmaz/qbe-go/pipeline"
)

func TestExamplesCompile(t *testing.T) {
	apple, err := os.ReadFile("httpserver_apple.ssa")
	if err != nil {
		t.Fatal(err)
	}
	linux, err := os.ReadFile("httpserver_linux.ssa")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		source []byte
		target arch.Target
	}{
		{"apple", apple, &arm64.ARM64Target{Apple: true}},
		{"linux-arm64", linux, &arm64.ARM64Target{}},
		{"linux-amd64", linux, &amd64.AMD64Target{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			switch target := tc.target.(type) {
			case *arm64.ARM64Target:
				target.Out = &out
			case *amd64.AMD64Target:
				target.Out = &out
			}
			if err := pipeline.CompileSSA(tc.source, tc.target); err != nil {
				t.Fatal(err)
			}
			if out.Len() == 0 {
				t.Fatal("empty assembly output")
			}
		})
	}
}
