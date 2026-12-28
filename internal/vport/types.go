package vport

import (
	"github.com/jeffkarney/go-term/internal/config"
)

const KeyPrefix = "vport:"

// VirtualPortInfo describes a live virtual serial port and its dynamic mapping state.
type VirtualPortInfo struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Key            string   `json:"key"`
	OSPath         string   `json:"osPath"`
	SymlinkPath    string   `json:"symlinkPath"`
	TargetKey      string   `json:"targetKey"`
	TargetName     string   `json:"targetName"`
	AutoOpenTarget bool     `json:"autoOpenTarget"`
	Active         bool     `json:"active"`
	Error          string   `json:"error"`
	RxBytes        uint64   `json:"rxBytes"`
	TxBytes        uint64   `json:"txBytes"`
	MappedChildren []string `json:"mappedChildren"`
}

// KeyFor returns the stable port key for a virtual port ID.
func KeyFor(id string) string {
	return KeyPrefix + id
}

// RouterBackend connects virtual ports to physical/demo sessions managed outside vport.
type RouterBackend interface {
	WriteToTarget(portKey string, data []byte) error
	EnsureTargetOpen(portKey, portName string) error
	SubscribeRX(portKey, subID string, fn func([]byte))
	UnsubscribeRX(portKey, subID string)
}

// Hooks notifies listeners whenever virtual ports are created, removed, or remapped.
type Hooks struct {
	OnChanged func([]VirtualPortInfo)
}

// ToConfig extracts the persistable configuration portion of a VirtualPortInfo.
func (v VirtualPortInfo) ToConfig() config.VirtualPortConfig {
	return config.VirtualPortConfig{
		ID:             v.ID,
		Name:           v.Name,
		SymlinkPath:    v.SymlinkPath,
		TargetKey:      v.TargetKey,
		TargetName:     v.TargetName,
		AutoOpenTarget: v.AutoOpenTarget,
	}
}
