package daemon

import (
	"testing"
	"time"
)

func TestThePollIntervalAndListenSettings(t *testing.T) {
	if interval, err := PollIntervalSetting.Decode(2.5); err != nil || interval != 2500*time.Millisecond {
		t.Fatalf("interval=%s err=%v", interval, err)
	}
	for _, bad := range []any{0.5, 3601.0, "5"} {
		if _, err := PollIntervalSetting.Decode(bad); err == nil {
			t.Errorf("poll_interval %#v was accepted", bad)
		}
	}
	if address, err := ListenSetting.Decode("100.64.0.7:7323"); err != nil || address != "100.64.0.7:7323" {
		t.Fatalf("address=%q err=%v", address, err)
	}
	for _, bad := range []any{"supermicro:7323", "100.64.0.7", 7323.0} {
		if _, err := ListenSetting.Decode(bad); err == nil {
			t.Errorf("listen %#v was accepted", bad)
		}
	}
}
