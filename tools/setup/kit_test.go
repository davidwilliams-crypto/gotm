//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

var kitPath = flag.String("gotm-kit", "", "absolute path of the generated release kit")

// Exercise production installation code with the exact packaged payload.
// testLayout redirects files, shortcuts, registration and routing into
// temporary folders and test-only HKCU keys. No UAC or HKLM writes.
func TestPackagedInstallLifecycle(t *testing.T) {
	if *kitPath == "" {
		t.Skip("run by build.ps1 after packaging")
	}
	if !filepath.IsAbs(*kitPath) {
		t.Fatal("expected absolute kit path")
	}
	base := filepath.Base(*kitPath)
	setup := filepath.Join(*kitPath, base+"-setup.exe")
	portable := filepath.Join(*kitPath, base+"-portable.zip")
	data, err := os.ReadFile(portable)
	if err != nil {
		t.Fatal(err)
	}
	setupData, err := os.ReadFile(setup)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(setupData, data) {
		t.Fatal("portable files differ from the setup payload")
	}
	kit, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	l := testLayout(t)
	exe := filepath.Join(l.dir, "gotm.exe")
	helper := filepath.Join(l.dir, "uninstall.exe")
	if err := l.install(payloadV("prior"), setup, "0.1.0", false); err != nil {
		t.Fatal(err)
	}
	if err := l.maintainTaskManager(helper, "on"); err != nil {
		t.Fatal(err)
	}
	if err := l.install(kit, setup, version, true); err != nil {
		t.Fatal(err)
	}
	assertRouting(t, l, exe, true)
	if v, d := l.installed(); v != version || d != l.dir {
		t.Fatalf("bad install %s %s", v, d)
	}
	for _, name := range ownedFiles {
		want := setupData
		if name != "uninstall.exe" {
			want, err = fs.ReadFile(kit, name)
			if err != nil {
				t.Fatal(err)
			}
		}
		got, err := os.ReadFile(filepath.Join(l.dir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("installed %s mismatch, err=%v", name, err)
		}
	}
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if err := l.maintainTaskManager(helper, "off"); err != nil {
		t.Fatal(err)
	}
	assertRouting(t, l, exe, false)
	if err := l.install(kit, setup, version, false); err != nil {
		t.Fatal(err)
	}
	if err := l.maintainTaskManager(helper, "on"); err != nil {
		t.Fatal(err)
	}
	if err := l.uninstall(); err != nil {
		t.Fatal(err)
	}
	assertRouting(t, l, exe, false)
	if _, d := l.installed(); d != "" {
		t.Fatal("uninstall registration remains")
	}
	for _, file := range []string{exe, filepath.Join(l.dir, "README.txt"), filepath.Join(l.dir, "THIRD-PARTY-NOTICES.txt"), filepath.Join(l.startMenu, "gotm.lnk"), filepath.Join(l.desktop, "gotm.lnk")} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("unexpected leftover %s: %v", file, err)
		}
	}
}
