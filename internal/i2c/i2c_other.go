//go:build !linux

package i2c

import "errors"

func listPlatformBuses() []BusInfo {
	return nil
}

func scanPlatformBus(_, _ string, _, _ int) (ScanResult, error) {
	return ScanResult{}, errors.New("native I2C bus access is only supported on Linux (use Demo I2C bus to test on this OS)")
}

func transferPlatformBus(_ TransferRequest) (TransferResult, error) {
	return TransferResult{}, errors.New("native I2C bus access is only supported on Linux")
}
