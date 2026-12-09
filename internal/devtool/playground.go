package devtool

import (
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	playgroundWasm = "qbe-playground.wasm"
	playgroundExec = "wasm_exec.js"
)

// PlaygroundVersion returns a human-readable version for the playground badge.
// It falls back to "dev" when git metadata is unavailable.
func PlaygroundVersion(root string) string {
	cmd := exec.Command("git", "describe", "--tags", "--always", "--dirty")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "dev"
	}
	return strings.TrimSpace(string(out))
}

// BuildPlayground builds the js/wasm playground into outDir and copies the
// matching wasm_exec.js from the active Go toolchain. The directory must
// already contain the static playground assets (index.html, app.js, style.css).
func BuildPlayground(root, outDir, version string) error {
	dir := outDir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create playground directory: %w", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
		return fmt.Errorf("playground assets: %w", err)
	}

	goroot, err := goEnv(root, "GOROOT")
	if err != nil {
		return err
	}
	wasmExec := filepath.Join(goroot, "lib", "wasm", playgroundExec)
	if _, err := os.Stat(wasmExec); err != nil {
		// Go versions before the lib/wasm move used misc/wasm.
		wasmExec = filepath.Join(goroot, "misc", "wasm", playgroundExec)
		if _, err := os.Stat(wasmExec); err != nil {
			return fmt.Errorf("find %s under %s: %w", playgroundExec, goroot, err)
		}
	}
	if err := copyFile(wasmExec, filepath.Join(dir, playgroundExec)); err != nil {
		return fmt.Errorf("copy %s: %w", playgroundExec, err)
	}

	ldflags := "-s -w"
	if version != "" && version != "dev" {
		ldflags += " -X main.version=" + version
	}
	wasmPath := filepath.Join(dir, playgroundWasm)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", ldflags,
		"-o", wasmPath, "./cmd/qbe-playground")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("build wasm: %w\n%s", err, out)
	}

	info, err := os.Stat(wasmPath)
	if err != nil {
		return fmt.Errorf("stat wasm: %w", err)
	}
	fmt.Printf("playground built: %s (%.1f MiB)\n", wasmPath, float64(info.Size())/(1<<20))
	return nil
}

// ServePlayground serves the built playground over HTTP.
func ServePlayground(outDir, addr string) error {
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	if _, err := os.Stat(filepath.Join(outDir, "index.html")); err != nil {
		return fmt.Errorf("playground is not built: %w", err)
	}

	if err := mime.AddExtensionType(".wasm", "application/wasm"); err != nil {
		return fmt.Errorf("register wasm MIME type: %w", err)
	}
	files := http.FileServer(http.Dir(outDir))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The wasm binary and wasm_exec.js change together; avoid stale
		// compiler/runner pairs while developing locally.
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("QBE-Go playground: http://%s/\n", ln.Addr())
	fmt.Println("Press Ctrl+C to stop.")
	return http.Serve(ln, handler)
}

func goEnv(root, key string) (string, error) {
	cmd := exec.Command("go", "env", key)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go env %s: %w", key, err)
	}
	value := strings.TrimSpace(string(out))
	if value == "" {
		return "", fmt.Errorf("go env %s returned an empty value", key)
	}
	return value, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
