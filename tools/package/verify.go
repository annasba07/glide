package main

import (
	"archive/zip"
	"bytes"
	"debug/macho"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"

	"github.com/tc-hib/winres"
)

// Check the finished ZIP, including each decompressed CRC and executable
// flag. A successful cross-compile alone does not establish a usable bundle.
func verify(path string, t target) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer archive.Close()
	prefix := "Glide-" + t.name + "/"
	required := map[string]bool{
		"README.md": false, "CONTRIBUTING.md": false, "LICENSE": false, "THIRD_PARTY_NOTICES.txt": false,
		"SECURITY.md": false, "docs/performance.md": false, "docs/practice.html": false, "docs/verification.json": false, "docs/glide.png": false, "docs/benchmark.json": false,
	}
	if t.os == "windows" {
		required["Glide.exe"] = true
		required["glide-cli.exe"] = true
	} else {
		required["Glide.app/Contents/MacOS/Glide"] = true
		required["glide"] = true
		required["Glide.app/Contents/Resources/Glide.icns"] = false
		required["Glide.app/Contents/Info.plist"] = false
	}
	for _, f := range archive.File {
		name, ok := strings.CutPrefix(f.Name, prefix)
		executable, want := required[name]
		if !ok || !fs.ValidPath(name) || (!want && !(t.os == "darwin" && name == "Glide.app/Contents/_CodeSignature/CodeResources")) || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 {
			return fmt.Errorf("unexpected or empty archive entry %q", f.Name)
		}
		if executable != (f.Mode().Perm()&0111 != 0) {
			return fmt.Errorf("wrong file mode for %s", name)
		}
		delete(required, name)
		r, err := f.Open()
		if err != nil {
			return err
		}
		if !executable {
			_, err = io.Copy(io.Discard, r)
			r.Close()
			if err != nil {
				return err
			}
			continue
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return err
		}
		if err := checkBinary(data, t, name); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if len(required) > 0 {
		return fmt.Errorf("missing files in %s: %v", path, required)
	}
	return nil
}

func checkBinary(data []byte, t target, name string) error {
	if t.os == "windows" {
		program, err := pe.NewFile(bytes.NewReader(data))
		if err != nil {
			return err
		}
		defer program.Close()
		wanted := map[string]uint16{"amd64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64}[t.arch]
		info, ok := program.OptionalHeader.(*pe.OptionalHeader64)
		if program.Machine != wanted || !ok {
			return errors.New("incorrect Windows architecture")
		}
		if name == "Glide.exe" {
			if info.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI || program.Section(".rsrc") == nil {
				return errors.New("missing Windows GUI resources")
			}
			res, err := winres.LoadFromEXE(bytes.NewReader(data))
			if err != nil {
				return err
			}
			if _, err := res.GetIcon(winres.ID(3)); err != nil {
				return err
			}
		} else if info.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_CUI {
			return errors.New("missing console subsystem")
		}
		return nil
	}
	program, err := macho.NewFile(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer program.Close()
	wanted := map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64}[t.arch]
	if program.Cpu != wanted || program.Type != macho.TypeExec {
		return errors.New("incorrect Mach-O architecture or file type")
	}
	return nil
}
