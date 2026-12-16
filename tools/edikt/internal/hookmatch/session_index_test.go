package hookmatch

import (
	"math"
	"testing"
)

func TestSessionDeviceID(t *testing.T) {
	for _, device := range []int32{math.MinInt32, -1} {
		if _, err := sessionDeviceID(device); err == nil {
			t.Errorf("accepted negative device ID %d", device)
		}
	}
	for _, device := range []int32{0, 1, math.MaxInt32} {
		got, err := sessionDeviceID(device)
		if err != nil || got != uint64(device) {
			t.Errorf("signed device ID %d: got %d, %v", device, got, err)
		}
	}
	for _, device := range []uint64{0, 1, math.MaxInt32, math.MaxInt64, math.MaxUint64} {
		got, err := sessionDeviceID(device)
		if err != nil || got != device {
			t.Errorf("unsigned device ID %d: got %d, %v", device, got, err)
		}
	}
}
