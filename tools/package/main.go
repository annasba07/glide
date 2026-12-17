// Command package builds zip archives with no external packaging framework.
// Run from the module root using go run ./tools/package [-all] [-source].
package main

import (
	"archive/zip"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"glide/internal/buildinfo"
)

const release = buildinfo.Version

// The builder, source allowlist and binary archive verifier must agree.
var releaseDocs = []string{
	"LICENSE", "THIRD_PARTY_NOTICES.txt", "README.md", "CONTRIBUTING.md", "SECURITY.md",
	"docs/performance.md", "docs/latency.md", "docs/calc.md", "docs/practice.html", "docs/glide.png",
	"docs/sandbox-results.json", "docs/verification.json", "docs/benchmark.json",
}

type target struct{ os, arch, name string }

func (t target) id() string { return t.os + "/" + t.arch }

var platforms = []target{
	{"windows", "amd64", "Windows-x64"},
	{"windows", "arm64", "Windows-ARM64"},
	{"darwin", "arm64", "macOS-AppleSilicon"},
	{"darwin", "amd64", "macOS-Intel"},
}

func main() {
	log.SetFlags(0)
	all := flag.Bool("all", false, "build the four desktop targets")
	to := flag.String("target", runtime.GOOS+"/"+runtime.GOARCH, "windows/amd64, windows/arm64, darwin/amd64 or darwin/arm64")
	source := flag.Bool("source", false, "also bundle the source tree")
	refresh := flag.Bool("notices", false, "only refresh third-party license texts")
	flag.Parse()
	if *refresh {
		if err := notices(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if flag.NArg() != 0 {
		log.Fatal("unexpected argument")
	}
	if err := run(*all, *source, *to); err != nil {
		log.Fatal(err)
	}
}

func run(all, source bool, to string) error {
	if _, err := os.Stat("go.mod"); err != nil {
		return errors.New("run from the Glide module root")
	}
	var archives []string
	for _, t := range platforms {
		if !all && t.id() != to {
			continue
		}
		fmt.Println("Building", t.name)
		path, err := build(t)
		if err != nil {
			return fmt.Errorf("%s: %w", t.name, err)
		}
		if err := verify(path, t); err != nil {
			return fmt.Errorf("verify %s: %w", path, err)
		}
		archives = append(archives, path)
	}
	if len(archives) == 0 {
		return errors.New("unsupported target. Specify -target or -all")
	}
	if source {
		name := filepath.Join("dist", "Glide-source.zip")
		if err := archive(name, ".", "Glide", true); err != nil {
			return err
		}
		archives = append(archives, name)
	}
	sort.Strings(archives)
	var sums strings.Builder
	for _, filename := range archives {
		file, err := os.Open(filename)
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		file.Close()
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", hash.Sum(nil), filepath.Base(filename))
		fmt.Println(filename)
	}
	return os.WriteFile(filepath.Join("dist", "SHA256SUMS"), []byte(sums.String()), 0644)
}

func (t target) compile(dest, cmd string) error {
	flags := "-s -w"
	if t.os == "windows" && cmd == "glide-desktop" {
		flags += " -H=windowsgui"
	}
	args := []string{"build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-tags", "purego,production", "-ldflags", flags, "-o", dest, "./cmd/" + cmd}
	c := exec.Command("go", args...)
	c.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.os, "GOARCH="+t.arch)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func build(t target) (string, error) {
	root := filepath.Join("dist", t.os+"-"+t.arch)
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	ui, cli := "Glide.exe", "glide-cli.exe"
	if t.os == "windows" {
		if err := resources(t.arch); err != nil {
			return "", err
		}
	} else {
		ui, cli = "Glide.app/Contents/MacOS/Glide", "glide"
		if err := appBundle(root); err != nil {
			return "", err
		}
	}
	if err := t.compile(filepath.Join(root, ui), "glide-desktop"); err != nil {
		return "", err
	}
	if err := t.compile(filepath.Join(root, cli), "glide"); err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" && t.os == "darwin" {
		for _, file := range []string{"Glide.app", cli} {
			path := filepath.Join(root, file)
			// Ad-hoc development signature, no developer identity required.
			for _, args := range [][]string{{"--force", "--sign", "-", path}, {"--verify", "--strict", path}} {
				c := exec.Command("codesign", args...)
				c.Stderr = os.Stderr
				if err := c.Run(); err != nil {
					return "", err
				}
			}
		}
	}
	// The optional Calc script must sit beside the trusted CLI.
	adapter, err := os.ReadFile("tools/libreoffice/Glide.py")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(root, "Glide.py"), adapter, 0644); err != nil {
		return "", err
	}
	for _, name := range releaseDocs {
		data, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}
		dst := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return "", err
		}
		if err := os.WriteFile(dst, data, 0644); err != nil {
			return "", err
		}
	}
	name := filepath.Join("dist", "Glide-"+t.name+".zip")
	return name, archive(name, root, "Glide-"+t.name, false)
}

// Keep release inputs explicit. In particular, an ignored local SDK, API key
// file, stale executable or private test recording cannot enter the source zip.
func include(name string, source bool) bool {
	if slices.Contains(releaseDocs, name) {
		return true
	}
	if !source {
		switch name {
		case "Glide.py", "Glide.exe", "glide-cli.exe", "glide", "Glide.app/Contents/MacOS/Glide", "Glide.app/Contents/Info.plist", "Glide.app/Contents/Resources/Glide.icns", "Glide.app/Contents/_CodeSignature/CodeResources":
			return true
		}
		return false
	}
	switch name {
	case "internal/native/testdata/itinerary.ps1", "go.mod", "go.sum", ".gitignore", ".gitattributes", ".github/workflows/ci.yml", "tools/compare.py", "tools/voice.test.mjs", "tools/libreoffice/Glide.py", "tools/verify/Dockerfile", "tools/verify/calc.py", "tools/verify/pixels.py", "tools/verify/run.sh":
		return true
	}
	under, _, _ := strings.Cut(name, "/")
	switch under {
	case "cmd", "internal", "tools":
		switch filepath.Ext(name) {
		case ".go", ".js", ".html", ".svg", ".css":
			return true
		}
	}
	return false
}

func archive(dest, root, prefix string, source bool) error {
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	w := zip.NewWriter(out)
	err = fs.WalkDir(os.DirFS(root), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if !strings.Contains(name, "/") && name != "." {
				switch name {
				case ".github", "internal", "cmd", "tools", "docs", "Glide.app":
				default:
					return fs.SkipDir
				}
			}
			return nil
		}
		if !include(name, source) {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("expected regular file: %s", name)
		}
		mode := fs.FileMode(0644)
		if !source && (name == "glide" || strings.HasSuffix(name, ".exe") || strings.HasSuffix(name, "/MacOS/Glide")) {
			mode = 0755
		}
		h := zip.FileHeader{Name: prefix + "/" + name, Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
		h.SetMode(mode)
		entry, err := w.CreateHeader(&h)
		if err != nil {
			return err
		}
		f, err := os.Open(filepath.Join(root, name))
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(entry, f)
		return err
	})
	return errors.Join(err, w.Close(), out.Close())
}
