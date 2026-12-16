package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

// A standard Go resource object, consumed only on the matching GOOS/GOARCH.
func resources(arch string) error {
	var r winres.ResourceSet
	ico, err := winres.NewIconFromResizedImage(icon(512), nil)
	if err != nil {
		return err
	}
	if err = r.SetIcon(winres.ID(3), ico); err != nil {
		return err
	}
	r.SetManifest(winres.AppManifest{
		DPIAwareness: winres.DPIPerMonitorV2, Compatibility: winres.Win10AndAbove,
		ExecutionLevel: winres.AsInvoker, LongPathAware: true, UseCommonControlsV6: true,
	})
	var v [4]uint16
	if _, err := fmt.Sscanf(release, "%d.%d.%d", &v[0], &v[1], &v[2]); err != nil {
		return fmt.Errorf("release version: %w", err)
	}
	vi := version.Info{FileVersion: v, ProductVersion: v}
	for key, value := range map[string]string{
		version.ProductName: "Glide", version.ProductVersion: release, version.FileVersion: release,
		version.CompanyName: "Glide contributors", version.FileDescription: "Glide desktop assistant",
		version.OriginalFilename: "Glide.exe", version.LegalCopyright: "Copyright 2026 Glide contributors",
	} {
		if err = vi.Set(version.LangDefault, key, value); err != nil {
			return err
		}
	}
	r.SetVersionInfo(vi)
	var buf bytes.Buffer
	if err = r.WriteObject(&buf, winres.Arch(arch)); err != nil {
		return err
	}
	name := filepath.Join("cmd", "glide-desktop", "rsrc_windows_"+arch+".syso")
	return os.WriteFile(name, buf.Bytes(), 0644)
}

const plist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Glide</string>
<key>CFBundleDisplayName</key><string>Glide</string>
<key>CFBundleIdentifier</key><string>org.glideassistant.desktop</string>
<key>CFBundleExecutable</key><string>Glide</string>
<key>CFBundleIconFile</key><string>Glide.icns</string>
<key>CFBundleShortVersionString</key><string>%s</string>
<key>CFBundleVersion</key><string>%[1]s</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
<key>LSMinimumSystemVersion</key><string>14.0</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSPrincipalClass</key><string>NSApplication</string>
<key>NSMicrophoneUsageDescription</key><string>Record a short voice request when you press the microphone.</string>
<key>NSSpeechRecognitionUsageDescription</key><string>Transcribe a recorded request with on-device speech recognition.</string>
<key>NSScreenCaptureUsageDescription</key><string>Read the window you select for previews and requested tasks.</string>
<key>NSAccessibilityUsageDescription</key><string>Perform approved actions in the selected window.</string>
<key>NSInputMonitoringUsageDescription</key><string>Detect Escape to stop an active task.</string>
</dict></plist>
`

func appBundle(path string) error {
	path = filepath.Join(path, "Glide.app", "Contents")
	for _, folder := range []string{"MacOS", "Resources"} {
		if err := os.MkdirAll(filepath.Join(path, folder), 0755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(path, "Info.plist"), []byte(fmt.Sprintf(plist, release)), 0644); err != nil {
		return err
	}
	icon, err := macIcon()
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(path, "Resources", "Glide.icns"), icon, 0644)
}
