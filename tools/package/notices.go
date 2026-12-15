package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Refresh the distribution notices from the installed SDK and modules.
// This includes dependencies of the release tool and nested Wails notices.
func notices() error {
	data, err := exec.Command("go", "mod", "edit", "-json").Output()
	if err != nil {
		return err
	}
	var mod struct{ Require []struct{ Path string } }
	if err = json.Unmarshal(data, &mod); err != nil {
		return err
	}
	args := []string{"list", "-m", "-json"}
	for _, m := range mod.Require {
		args = append(args, m.Path)
	}
	data, err = exec.Command("go", args...).Output()
	if err != nil {
		return err
	}
	var out strings.Builder
	out.WriteString("Glide | Third-party license notices\n\n")
	add := func(label, path string) error {
		content, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s license (run go mod download all first): %w", label, err)
		}
		fmt.Fprintf(&out, "%s\n%s\n\n%s\n\n", label, strings.Repeat("=", len(label)), strings.TrimSpace(strings.ReplaceAll(string(content), "\r\n", "\n")))
		return nil
	}
	if err := add("Go standard library and runtime", filepath.Join(runtime.GOROOT(), "LICENSE")); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	for d.More() {
		var m struct {
			Main               bool
			Path, Dir, Version string
		}
		if err = d.Decode(&m); err != nil {
			return err
		}
		if m.Main {
			continue
		}
		files := []string{"LICENSE"}
		switch m.Path {
		case "github.com/coder/websocket":
			files = []string{"LICENSE.txt"}
		case "github.com/wailsapp/wails/v3":
			files = append(files, "internal/go-common-file-dialog/LICENSE", "internal/webview2/webviewloader/LICENSE")
		case "golang.org/x/image":
			files = append(files, "font/gofont/ttfs/README")
		}
		if m.Dir == "" {
			return fmt.Errorf("module %s is missing, run go mod download all first", m.Path)
		}
		for _, f := range files {
			if err = add(m.Path+" "+m.Version+" / "+f, filepath.Join(m.Dir, f)); err != nil {
				return err
			}
		}
	}
	return os.WriteFile("THIRD_PARTY_NOTICES.txt", []byte(strings.TrimSuffix(out.String(), "\n")), 0644)
}
