package toolapp

import (
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/pool"
)

func TestToBatchEngineSnapshotsNormalizesWireValues(t *testing.T) {
	snapshots := []pool.BatchEngineDetail{{
		Slots: []model.BatchSlotSnapshot{{
			RequestAge: 1500 * time.Millisecond,
			TTFT:       1750 * time.Microsecond,
		}},
		RecentRequests: []model.BatchCompletedRequest{{
			Duration:   123500 * time.Microsecond,
			TTFT:       123 * time.Millisecond,
			PrefillTPS: 301.5,
			TPS:        42.3,
		}},
	}}

	got := toBatchEngineSnapshots(snapshots)
	if len(got) != 1 {
		t.Fatalf("len(response) = %d, want 1", len(got))
	}
	if got[0].Slots[0].RequestAgeMS != 1500 {
		t.Errorf("request age = %dms, want 1500ms", got[0].Slots[0].RequestAgeMS)
	}
	if got[0].Slots[0].TTFTMS != 1.75 {
		t.Errorf("live TTFT = %vms, want 1.75ms", got[0].Slots[0].TTFTMS)
	}
	recent := got[0].RecentRequests
	if len(recent) != 1 || recent[0].DurationMS != 123.5 || recent[0].TTFTMS != 123 || recent[0].PrefillTPS != 301.5 || recent[0].TPS != 42.3 {
		t.Errorf("recent requests: got %+v, want 123.5ms, 123ms TTFT, 301.5 prefill, 42.3 TPS", recent)
	}
	if got[0].EligiblePrefillSlots == nil || got[0].EligibleIMCSlots == nil || got[0].GenerationContributions == nil {
		t.Errorf("diagnostic lists contain nil, want empty arrays")
	}
}
