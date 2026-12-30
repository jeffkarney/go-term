//go:build linux

package i2c

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeLookPath(bins map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		if p, ok := bins[name]; ok {
			return p, nil
		}
		return "", errors.New("not found: " + name)
	}
}

func TestInspectSetupNixOSReadOnlyUdev(t *testing.T) {
	tmp := t.TempDir()
	sysfs := filepath.Join(tmp, "sys")
	dev := filepath.Join(tmp, "dev")
	adapterDir := filepath.Join(sysfs, "i2c-0")
	if err := os.MkdirAll(adapterDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(adapterDir, "name"), []byte("Synopsys DesignWare I2C adapter\n"), 0o644)

	devNode := filepath.Join(dev, "i2c-0")
	if err := os.WriteFile(devNode, nil, 0o000); err != nil {
		t.Fatal(err)
	}
	modDir := filepath.Join(tmp, "module")
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		t.Fatal(err)
	}

	roStore := filepath.Join(tmp, "ro-udev-rules")
	if err := os.MkdirAll(roStore, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roStore, 0o755) })
	etcUdev := filepath.Join(tmp, "etc-udev-rules.d")
	if err := os.Symlink(roStore, etcUdev); err != nil {
		t.Fatal(err)
	}

	etcModLoad := filepath.Join(tmp, "etc-modules-load.d")
	if err := os.MkdirAll(etcModLoad, 0o755); err != nil {
		t.Fatal(err)
	}

	osRelease := filepath.Join(tmp, "os-release")
	_ = os.WriteFile(osRelease, []byte("NAME=NixOS\nID=nixos\n"), 0o644)

	groupFile := filepath.Join(tmp, "group")
	_ = os.WriteFile(groupFile, []byte("root:x:0:\ndialout:x:27:alice\n"), 0o644)

	st := inspectSetup(setupEnv{
		sysfsDir:          sysfs,
		devDir:            dev,
		modulePath:        modDir,
		etcUdevDir:        etcUdev,
		etcModulesLoadDir: etcModLoad,
		osReleasePath:     osRelease,
		groupFilePath:     groupFile,
		username:          "alice",
		primaryGID:        "1000",
		lookPath: fakeLookPath(map[string]string{
			"pkexec":   "/run/wrappers/bin/pkexec",
			"modprobe": "/run/current-system/sw/bin/modprobe",
		}),
	})

	if !st.Supported || !st.HasAdapters || !st.ModuleLoaded || !st.HasAnyDevNode {
		t.Fatalf("unexpected flags: %+v", st)
	}
	if st.NeedsModprobe {
		t.Fatalf("expected NeedsModprobe=false when /dev/i2c-0 exists: %+v", st)
	}
	if !st.NeedsPermissions {
		t.Fatalf("expected NeedsPermissions=true when /dev/i2c-0 is unreadable: %+v", st)
	}
	if !st.IsNixOS || st.EtcUdevWritable || st.EtcModulesLoadWritable {
		t.Fatalf("expected NixOS read-only udev and modules-load: %+v", st)
	}
	if st.TargetRulesPath != "/run/udev/rules.d/70-go-term-i2c.rules" {
		t.Fatalf("TargetRulesPath = %q, want /run/udev/rules.d/70-go-term-i2c.rules", st.TargetRulesPath)
	}
	if st.RecommendedGroup != "dialout" || !st.UserInGroup {
		t.Fatalf("group = %q (inGroup=%v), want dialout (true)", st.RecommendedGroup, st.UserInGroup)
	}
	if !strings.Contains(st.RuleContent, `GROUP="dialout"`) || !strings.Contains(st.RuleContent, `TAG+="uaccess"`) {
		t.Fatalf("unexpected RuleContent: %q", st.RuleContent)
	}
	if !strings.Contains(st.NixOSSnippet, "hardware.i2c.enable = true;") || !strings.Contains(st.NixOSSnippet, `users.users.alice.extraGroups = [ "i2c" ];`) {
		t.Fatalf("unexpected NixOSSnippet: %q", st.NixOSSnippet)
	}
}

func TestInspectSetupStandardLinuxWritableUdev(t *testing.T) {
	tmp := t.TempDir()
	sysfs := filepath.Join(tmp, "sys")
	dev := filepath.Join(tmp, "dev")
	adapterDir := filepath.Join(sysfs, "i2c-0")
	if err := os.MkdirAll(adapterDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(adapterDir, "name"), []byte("I2C adapter\n"), 0o644)

	etcUdev := filepath.Join(tmp, "etc-udev-rules.d")
	etcModLoad := filepath.Join(tmp, "etc-modules-load.d")
	if err := os.MkdirAll(etcUdev, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(etcModLoad, 0o755); err != nil {
		t.Fatal(err)
	}

	osRelease := filepath.Join(tmp, "os-release")
	_ = os.WriteFile(osRelease, []byte("ID=\"ubuntu\"\n"), 0o644)

	groupFile := filepath.Join(tmp, "group")
	_ = os.WriteFile(groupFile, []byte("i2c:x:998:bob\ndialout:x:20:bob\n"), 0o644)

	st := inspectSetup(setupEnv{
		sysfsDir:          sysfs,
		devDir:            dev,
		modulePath:        filepath.Join(tmp, "missing-module"),
		etcUdevDir:        etcUdev,
		etcModulesLoadDir: etcModLoad,
		osReleasePath:     osRelease,
		groupFilePath:     groupFile,
		username:          "bob",
		primaryGID:        "1000",
		lookPath: fakeLookPath(map[string]string{
			"pkexec": "/usr/bin/pkexec",
		}),
	})

	if !st.NeedsModprobe || !st.NeedsPermissions {
		t.Fatalf("expected NeedsModprobe=true and NeedsPermissions=true: %+v", st)
	}
	if st.IsNixOS || !st.EtcUdevWritable || !st.EtcModulesLoadWritable {
		t.Fatalf("expected writable standard Linux: %+v", st)
	}
	if st.TargetRulesPath != "/etc/udev/rules.d/70-go-term-i2c.rules" {
		t.Fatalf("TargetRulesPath = %q, want /etc/udev/rules.d/70-go-term-i2c.rules", st.TargetRulesPath)
	}
	if st.RecommendedGroup != "i2c" || !st.UserInGroup {
		t.Fatalf("group = %q (inGroup=%v), want i2c (true)", st.RecommendedGroup, st.UserInGroup)
	}
	if st.NixOSSnippet != "" {
		t.Fatalf("expected empty NixOSSnippet on writable non-NixOS, got %q", st.NixOSSnippet)
	}
}

func TestBuildApplyCommandModprobeOnly(t *testing.T) {
	st := SetupStatus{
		Supported:        true,
		HasPkexec:        true,
		CurrentUser:      "alice",
		RecommendedGroup: "dialout",
		EtcUdevWritable:  false,
	}
	look := fakeLookPath(map[string]string{
		"pkexec":   "/usr/bin/pkexec",
		"modprobe": "/sbin/modprobe",
	})
	bin, args, rulesPath, persistent, err := buildApplyCommand(st, SetupRequest{LoadModule: true}, look)
	if err != nil {
		t.Fatalf("buildApplyCommand failed: %v", err)
	}
	if bin != "/usr/bin/pkexec" {
		t.Fatalf("bin = %q, want /usr/bin/pkexec", bin)
	}
	if len(args) != 2 || args[0] != "/sbin/modprobe" || args[1] != "i2c-dev" {
		t.Fatalf("args = %#v, want [/sbin/modprobe i2c-dev]", args)
	}
	if rulesPath != "" || persistent {
		t.Fatalf("unexpected rulesPath=%q persistent=%v", rulesPath, persistent)
	}
}

func TestBuildApplyCommandRuleAndModprobe(t *testing.T) {
	st := SetupStatus{
		Supported:              true,
		HasPkexec:              true,
		CurrentUser:            "alice",
		RecommendedGroup:       "dialout",
		EtcUdevWritable:        false,
		EtcModulesLoadWritable: false,
	}
	look := fakeLookPath(map[string]string{
		"pkexec":   "/usr/bin/pkexec",
		"modprobe": "/sbin/modprobe",
		"udevadm":  "/usr/bin/udevadm",
		"setfacl":  "/usr/bin/setfacl",
	})
	bin, args, rulesPath, persistent, err := buildApplyCommand(st, SetupRequest{
		LoadModule:      true,
		InstallUdevRule: true,
	}, look)
	if err != nil {
		t.Fatalf("buildApplyCommand failed: %v", err)
	}
	if bin != "/usr/bin/pkexec" {
		t.Fatalf("bin = %q", bin)
	}
	if len(args) != 14 {
		t.Fatalf("len(args) = %d, want 14: %#v", len(args), args)
	}
	if args[1] != "-e" || args[2] != "-c" || args[3] != applyI2CSetupScript || args[4] != "_" {
		t.Fatalf("unexpected shell invocation header: %#v", args[:5])
	}
	if args[5] != "1" || args[6] != "/sbin/modprobe" || args[7] != "1" || args[8] != "/run/udev/rules.d" || args[9] != "dialout" || args[10] != "0" || args[11] != "/usr/bin/udevadm" || args[12] != "/usr/bin/setfacl" || args[13] != "alice" {
		t.Fatalf("unexpected positional args: %#v", args[5:])
	}
	if rulesPath != "/run/udev/rules.d/70-go-term-i2c.rules" || persistent {
		t.Fatalf("rulesPath=%q persistent=%v", rulesPath, persistent)
	}

	for _, badUser := range []string{"alice; rm -rf /", "../bad", "Alice", "a b"} {
		bad := st
		bad.CurrentUser = badUser
		if _, _, _, _, err := buildApplyCommand(bad, SetupRequest{InstallUdevRule: true}, look); err == nil {
			t.Fatalf("expected error for invalid username %q", badUser)
		}
	}
}

func TestBuildApplyCommandRejectsPersistOnReadOnly(t *testing.T) {
	st := SetupStatus{
		Supported:              true,
		HasPkexec:              true,
		CurrentUser:            "alice",
		RecommendedGroup:       "dialout",
		EtcUdevWritable:        false,
		EtcModulesLoadWritable: false,
	}
	look := fakeLookPath(map[string]string{
		"pkexec": "/usr/bin/pkexec",
	})
	if _, _, _, _, err := buildApplyCommand(st, SetupRequest{PersistModule: true}, look); err == nil {
		t.Fatal("expected error when PersistModule=true and EtcModulesLoadWritable=false")
	}
}
