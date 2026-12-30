//go:build !linux

package i2c

import (
	"context"
	"errors"
)

func getPlatformSetupStatus() SetupStatus {
	return SetupStatus{Supported: false}
}

func applyPlatformSetup(_ context.Context, _ SetupRequest) (SetupResult, error) {
	return SetupResult{}, errors.New("I2C kernel module and udev setup is only supported on Linux")
}
