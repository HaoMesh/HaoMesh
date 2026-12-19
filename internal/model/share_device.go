package model

import "time"

// ShareDeviceBinding pins one derived device hash to a share. Bindings are an
// allowlist: when a share has at least one binding, only matching devices may
// fetch the subscription.
type ShareDeviceBinding struct {
	DeviceHash string
	Label      string
	CreatedAt  time.Time
}
