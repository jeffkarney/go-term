package i2c

import (
	"context"
	"errors"
)

// SetupStatus describes Linux I2C kernel module and device permission readiness.
type SetupStatus struct {
	Supported              bool   `json:"supported"`
	HasAdapters            bool   `json:"hasAdapters"`
	ModuleLoaded           bool   `json:"moduleLoaded"`
	HasAnyDevNode          bool   `json:"hasAnyDevNode"`
	AnyAccessible          bool   `json:"anyAccessible"`
	AllAccessible          bool   `json:"allAccessible"`
	NeedsModprobe          bool   `json:"needsModprobe"`
	NeedsPermissions       bool   `json:"needsPermissions"`
	CurrentUser            string `json:"currentUser"`
	RecommendedGroup       string `json:"recommendedGroup"`
	UserInGroup            bool   `json:"userInGroup"`
	HasPkexec              bool   `json:"hasPkexec"`
	IsNixOS                bool   `json:"isNixOS"`
	EtcUdevWritable        bool   `json:"etcUdevWritable"`
	EtcModulesLoadWritable bool   `json:"etcModulesLoadWritable"`
	TargetRulesPath        string `json:"targetRulesPath"`
	RuleContent            string `json:"ruleContent"`
	ModulesLoadPath        string `json:"modulesLoadPath"`
	NixOSSnippet           string `json:"nixOSSnippet"`
	ModprobeCommand        string `json:"modprobeCommand"`
	FullCommandPreview     string `json:"fullCommandPreview"`
}

// SetupRequest selects which privileged I2C setup actions the user approved.
type SetupRequest struct {
	LoadModule      bool `json:"loadModule"`
	InstallUdevRule bool `json:"installUdevRule"`
	PersistModule   bool `json:"persistModule"`
}

// SetupResult reports the outcome of applying user-authorized I2C setup actions.
type SetupResult struct {
	Applied    bool      `json:"applied"`
	Cancelled  bool      `json:"cancelled"`
	Message    string    `json:"message"`
	RulesPath  string    `json:"rulesPath"`
	Persistent bool      `json:"persistent"`
	Buses      []BusInfo `json:"buses"`
}

// GetSetupStatus inspects kernel module, udev rule, and permission state without modifying the system.
func (m *Manager) GetSetupStatus() SetupStatus {
	return getPlatformSetupStatus()
}

// ApplySetup executes user-confirmed privileged I2C setup actions via PolicyKit (pkexec).
func (m *Manager) ApplySetup(ctx context.Context, req SetupRequest) (SetupResult, error) {
	if !req.LoadModule && !req.InstallUdevRule && !req.PersistModule {
		return SetupResult{}, errors.New("select at least one I2C setup action to apply")
	}
	return applyPlatformSetup(ctx, req)
}
