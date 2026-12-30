//go:build linux

package i2c

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	udevRuleFileName    = "70-go-term-i2c.rules"
	etcUdevRulesDir     = "/etc/udev/rules.d"
	runUdevRulesDir     = "/run/udev/rules.d"
	modulesLoadDirPath  = "/etc/modules-load.d"
	modulesLoadFilePath = "/etc/modules-load.d/go-term-i2c.conf"
	i2cDevModuleSysfs   = "/sys/module/i2c_dev"
)

// Compile-time constant script executed via `pkexec /bin/sh -e -c <script> _ <args...>`.
// All dynamic values are strictly validated in Go and passed as positional parameters.
const applyI2CSetupScript = `
do_modprobe="$1"
modprobe_bin="$2"
do_rule="$3"
rules_dir="$4"
rule_group="$5"
do_persist="$6"
udevadm_bin="$7"
setfacl_bin="$8"
target_user="$9"

if [ "$do_rule" = "1" ]; then
  mkdir -p "$rules_dir"
  rule_file="$rules_dir/70-go-term-i2c.rules"
  if [ -n "$rule_group" ]; then
    printf '%s\n' "SUBSYSTEM==\"i2c-dev\", KERNEL==\"i2c-[0-9]*\", GROUP=\"${rule_group}\", MODE=\"0660\", TAG+=\"uaccess\"" > "$rule_file"
  else
    printf '%s\n' 'SUBSYSTEM=="i2c-dev", KERNEL=="i2c-[0-9]*", MODE="0660", TAG+="uaccess"' > "$rule_file"
  fi
  chmod 0644 "$rule_file"
  if [ -n "$udevadm_bin" ]; then
    "$udevadm_bin" control --reload-rules
  fi
fi

if [ "$do_modprobe" = "1" ]; then
  "$modprobe_bin" i2c-dev
fi

if [ "$do_rule" = "1" ]; then
  if [ -n "$udevadm_bin" ]; then
    "$udevadm_bin" trigger --subsystem-match=i2c-dev
    "$udevadm_bin" settle --timeout=3 || true
  fi
  if [ -n "$setfacl_bin" ] && [ -n "$target_user" ]; then
    for dev in /dev/i2c-[0-9]*; do
      if [ -c "$dev" ]; then
        "$setfacl_bin" -m "u:${target_user}:rw" "$dev" || true
      fi
    done
  fi
fi

if [ "$do_persist" = "1" ]; then
  mkdir -p /etc/modules-load.d
  printf '%s\n' 'i2c-dev' > /etc/modules-load.d/go-term-i2c.conf
  chmod 0644 /etc/modules-load.d/go-term-i2c.conf
fi
`

var linuxUsernameRe = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,63}$`)

type setupEnv struct {
	sysfsDir          string
	devDir            string
	modulePath        string
	etcUdevDir        string
	etcModulesLoadDir string
	osReleasePath     string
	groupFilePath     string
	username          string
	primaryGID        string
	lookPath          func(string) (string, error)
}

func defaultSetupEnv() setupEnv {
	username := ""
	primaryGID := ""
	if u, err := user.Current(); err == nil {
		username = u.Username
		primaryGID = u.Gid
	}
	if username == "" {
		username = os.Getenv("USER")
	}
	return setupEnv{
		sysfsDir:          "/sys/bus/i2c/devices",
		devDir:            "/dev",
		modulePath:        i2cDevModuleSysfs,
		etcUdevDir:        etcUdevRulesDir,
		etcModulesLoadDir: modulesLoadDirPath,
		osReleasePath:     "/etc/os-release",
		groupFilePath:     "/etc/group",
		username:          username,
		primaryGID:        primaryGID,
		lookPath:          exec.LookPath,
	}
}

func getPlatformSetupStatus() SetupStatus {
	return inspectSetup(defaultSetupEnv())
}

func inspectSetup(env setupEnv) SetupStatus {
	buses := listBusesFromSysfs(env.sysfsDir, env.devDir)
	hasAdapters := len(buses) > 0
	hasAnyDevNode := false
	accessibleCount := 0
	for _, b := range buses {
		if _, err := os.Stat(b.DevPath); err == nil {
			hasAnyDevNode = true
		}
		if b.Accessible {
			accessibleCount++
		}
	}
	anyAccessible := accessibleCount > 0
	allAccessible := hasAdapters && accessibleCount == len(buses)
	_, modErr := os.Stat(env.modulePath)
	moduleLoaded := modErr == nil || hasAnyDevNode
	needsModprobe := !hasAnyDevNode && (!moduleLoaded || hasAdapters)
	needsPermissions := (hasAdapters && !allAccessible) || (hasAnyDevNode && !allAccessible)

	isNixOS := detectNixOS(env.osReleasePath)
	etcUdevWritable := isDirWritableByRoot(env.etcUdevDir)
	etcModulesLoadWritable := !isNixOS && isDirWritableByRoot(env.etcModulesLoadDir)

	targetRulesDir := runUdevRulesDir
	if etcUdevWritable {
		targetRulesDir = etcUdevRulesDir
	}
	targetRulesPath := filepath.Join(targetRulesDir, udevRuleFileName)

	recGroup, userInGroup := chooseGroup(env.groupFilePath, env.username, env.primaryGID)
	ruleContent := formatUdevRule(recGroup)

	hasPkexec := false
	if env.lookPath != nil {
		if _, err := env.lookPath("pkexec"); err == nil {
			hasPkexec = true
		}
	}

	nixSnippet := ""
	if isNixOS || !etcUdevWritable {
		nixUser := env.username
		if nixUser == "" || !isValidLinuxUsername(nixUser) {
			nixUser = "<your-user>"
		}
		nixSnippet = fmt.Sprintf("hardware.i2c.enable = true;\nusers.users.%s.extraGroups = [ \"i2c\" ];", nixUser)
	}

	modprobeCmd := "sudo modprobe i2c-dev"
	if hasPkexec {
		modprobeCmd = "pkexec modprobe i2c-dev"
	}

	st := SetupStatus{
		Supported:              true,
		HasAdapters:            hasAdapters,
		ModuleLoaded:           moduleLoaded,
		HasAnyDevNode:          hasAnyDevNode,
		AnyAccessible:          anyAccessible,
		AllAccessible:          allAccessible,
		NeedsModprobe:          needsModprobe,
		NeedsPermissions:       needsPermissions,
		CurrentUser:            env.username,
		RecommendedGroup:       recGroup,
		UserInGroup:            userInGroup,
		HasPkexec:              hasPkexec,
		IsNixOS:                isNixOS,
		EtcUdevWritable:        etcUdevWritable,
		EtcModulesLoadWritable: etcModulesLoadWritable,
		TargetRulesPath:        targetRulesPath,
		RuleContent:            ruleContent,
		ModulesLoadPath:        modulesLoadFilePath,
		NixOSSnippet:           nixSnippet,
		ModprobeCommand:        modprobeCmd,
	}
	st.FullCommandPreview = buildCommandPreview(st, SetupRequest{
		LoadModule:      needsModprobe,
		InstallUdevRule: needsPermissions || needsModprobe,
		PersistModule:   etcModulesLoadWritable && needsModprobe,
	})
	return st
}

func buildCommandPreview(st SetupStatus, req SetupRequest) string {
	var lines []string
	prefix := "pkexec"
	if !st.HasPkexec {
		prefix = "sudo"
	}
	if req.LoadModule && !req.InstallUdevRule && !req.PersistModule {
		return prefix + " modprobe i2c-dev"
	}
	if req.InstallUdevRule {
		dir := filepath.Dir(st.TargetRulesPath)
		lines = append(lines, fmt.Sprintf("mkdir -p %s", dir))
		lines = append(lines, fmt.Sprintf("install 0644 %s", st.TargetRulesPath))
		lines = append(lines, "udevadm control --reload-rules")
	}
	if req.LoadModule {
		lines = append(lines, "modprobe i2c-dev")
	}
	if req.InstallUdevRule {
		lines = append(lines, "udevadm trigger --subsystem-match=i2c-dev")
		if st.CurrentUser != "" && isValidLinuxUsername(st.CurrentUser) {
			lines = append(lines, fmt.Sprintf("setfacl -m u:%s:rw /dev/i2c-*", st.CurrentUser))
		}
	}
	if req.PersistModule {
		lines = append(lines, fmt.Sprintf("write 'i2c-dev' -> %s", st.ModulesLoadPath))
	}
	if len(lines) == 0 {
		return ""
	}
	return fmt.Sprintf("%s sh -e -c '\n  %s\n'", prefix, strings.Join(lines, "\n  "))
}

func detectNixOS(osReleasePath string) bool {
	data, err := os.ReadFile(osReleasePath)
	if err != nil {
		return false
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "ID=") {
			continue
		}
		val := strings.Trim(strings.TrimPrefix(line, "ID="), `"'`)
		return strings.EqualFold(val, "nixos")
	}
	return false
}

// isDirWritableByRoot checks whether root can persist files in dir without using
// unix.Access (which returns EACCES for non-root users on standard 0755 root dirs).
func isDirWritableByRoot(dir string) bool {
	cur := dir
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			if resolved == "/nix/store" || strings.HasPrefix(resolved, "/nix/store/") {
				return false
			}
			st, statErr := os.Stat(resolved)
			if statErr != nil || !st.IsDir() {
				return false
			}
			if st.Mode().Perm()&0o200 == 0 {
				return false
			}
			var sfs unix.Statfs_t
			if sfsErr := unix.Statfs(resolved, &sfs); sfsErr == nil && sfs.Flags&unix.ST_RDONLY != 0 {
				return false
			}
			return true
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		cur = parent
	}
}

type groupInfo struct {
	exists   bool
	hasUser  bool
}

func chooseGroup(groupFilePath, username, primaryGID string) (group string, userInGroup bool) {
	groups := parseGroupMembership(groupFilePath, username, primaryGID)
	i2cGrp := groups["i2c"]
	dialoutGrp := groups["dialout"]

	switch {
	case i2cGrp.exists && i2cGrp.hasUser:
		return "i2c", true
	case dialoutGrp.exists && dialoutGrp.hasUser:
		return "dialout", true
	case i2cGrp.exists:
		return "i2c", false
	default:
		return "", false
	}
}

func parseGroupMembership(groupFilePath, username, primaryGID string) map[string]groupInfo {
	out := map[string]groupInfo{}
	data, err := os.ReadFile(groupFilePath)
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ":")
		if len(parts) < 4 {
			continue
		}
		name, gid, membersRaw := parts[0], parts[2], parts[3]
		if name != "i2c" && name != "dialout" {
			continue
		}
		inGroup := primaryGID != "" && gid == primaryGID
		if !inGroup && username != "" && membersRaw != "" {
			for _, m := range strings.Split(membersRaw, ",") {
				if strings.TrimSpace(m) == username {
					inGroup = true
					break
				}
			}
		}
		out[name] = groupInfo{exists: true, hasUser: inGroup}
	}
	return out
}

func formatUdevRule(group string) string {
	if group != "" {
		return fmt.Sprintf(`SUBSYSTEM=="i2c-dev", KERNEL=="i2c-[0-9]*", GROUP="%s", MODE="0660", TAG+="uaccess"`, group)
	}
	return `SUBSYSTEM=="i2c-dev", KERNEL=="i2c-[0-9]*", MODE="0660", TAG+="uaccess"`
}

func isValidLinuxUsername(name string) bool {
	return linuxUsernameRe.MatchString(name)
}

func buildApplyCommand(status SetupStatus, req SetupRequest, lookPath func(string) (string, error)) (bin string, args []string, rulesPath string, persistent bool, err error) {
	if !req.LoadModule && !req.InstallUdevRule && !req.PersistModule {
		return "", nil, "", false, errors.New("select at least one I2C setup action to apply")
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	pkexecBin, err := lookPath("pkexec")
	if err != nil {
		return "", nil, "", false, errors.New("pkexec not found — install polkit or run the displayed commands manually in a terminal")
	}

	rulesDir := runUdevRulesDir
	if status.EtcUdevWritable {
		rulesDir = etcUdevRulesDir
	}
	if rulesDir != etcUdevRulesDir && rulesDir != runUdevRulesDir {
		return "", nil, "", false, fmt.Errorf("unexpected udev rules directory %q", rulesDir)
	}

	ruleGroup := status.RecommendedGroup
	if ruleGroup != "" && ruleGroup != "i2c" && ruleGroup != "dialout" {
		return "", nil, "", false, fmt.Errorf("unexpected udev group %q", ruleGroup)
	}

	username := status.CurrentUser
	if username != "" && !isValidLinuxUsername(username) {
		return "", nil, "", false, fmt.Errorf("invalid Linux username %q", username)
	}

	if req.PersistModule && !status.EtcModulesLoadWritable {
		return "", nil, "", false, errors.New("cannot write /etc/modules-load.d on this system (manage hardware.i2c.enable declaratively instead)")
	}

	// Fast path: modprobe only invokes pkexec directly without a shell wrapper.
	if req.LoadModule && !req.InstallUdevRule && !req.PersistModule {
		modprobeBin, err := lookPath("modprobe")
		if err != nil {
			return "", nil, "", false, errors.New("modprobe not found on PATH")
		}
		return pkexecBin, []string{modprobeBin, "i2c-dev"}, "", false, nil
	}

	shBin := "/bin/sh"
	if _, statErr := os.Stat(shBin); statErr != nil {
		shBin, err = lookPath("sh")
		if err != nil {
			return "", nil, "", false, errors.New("POSIX shell (sh) not found")
		}
	}

	modprobeBin := ""
	doMod := "0"
	if req.LoadModule {
		modprobeBin, err = lookPath("modprobe")
		if err != nil {
			return "", nil, "", false, errors.New("modprobe not found on PATH")
		}
		doMod = "1"
	}

	doRule := "0"
	if req.InstallUdevRule {
		doRule = "1"
		rulesPath = filepath.Join(rulesDir, udevRuleFileName)
		persistent = rulesDir == etcUdevRulesDir
	}

	doPersist := "0"
	if req.PersistModule {
		doPersist = "1"
	}

	udevadmBin, _ := lookPath("udevadm")
	setfaclBin, _ := lookPath("setfacl")

	args = []string{
		shBin,
		"-e",
		"-c",
		applyI2CSetupScript,
		"_",
		doMod,
		modprobeBin,
		doRule,
		rulesDir,
		ruleGroup,
		doPersist,
		udevadmBin,
		setfaclBin,
		username,
	}
	return pkexecBin, args, rulesPath, persistent, nil
}

func applyPlatformSetup(ctx context.Context, req SetupRequest) (SetupResult, error) {
	status := getPlatformSetupStatus()
	bin, args, rulesPath, persistent, err := buildApplyCommand(status, req, exec.LookPath)
	if err != nil {
		return SetupResult{}, err
	}

	parent := ctx
	if parent == nil {
		parent = context.Background()
	}
	runCtx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, args...)
	output, runErr := cmd.CombinedOutput()
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) && (exitErr.ExitCode() == 126 || exitErr.ExitCode() == 127) {
			return SetupResult{
				Applied:   false,
				Cancelled: true,
				Message:   "Authorization cancelled.",
			}, nil
		}
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return SetupResult{}, fmt.Errorf("I2C setup failed: %s", detail)
		}
		return SetupResult{}, fmt.Errorf("I2C setup failed: %w", runErr)
	}

	var parts []string
	if req.LoadModule {
		parts = append(parts, "loaded i2c-dev")
	}
	if req.InstallUdevRule {
		scope := "runtime"
		if persistent {
			scope = "persistent"
		}
		parts = append(parts, fmt.Sprintf("installed %s udev rule at %s", scope, rulesPath))
	}
	if req.PersistModule {
		parts = append(parts, fmt.Sprintf("configured %s", modulesLoadFilePath))
	}
	msg := "Applied I2C setup"
	if len(parts) > 0 {
		msg = "Applied I2C setup: " + strings.Join(parts, ", ")
	}
	return SetupResult{
		Applied:    true,
		RulesPath:  rulesPath,
		Persistent: persistent,
		Message:    msg,
	}, nil
}
