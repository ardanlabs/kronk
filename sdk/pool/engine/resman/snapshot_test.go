package resman_test

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
)

func TestReservationSnapshotsDoNotAliasAccounting(t *testing.T) {
	m, err := resman.New(noHeadroom(snapshot24_12(), 100))
	if err != nil {
		t.Fatal(err)
	}
	ticket, plan, err := m.Reserve(resman.PlanRequest{Key: "split", AllowSplit: true, VRAMBytes: 18 * GiB, RAMBytes: GiB})
	if err != nil {
		t.Fatal(err)
	}
	plan.Per[0].Bytes = 0
	u := m.Usage()
	if got := u.Reservations[0].Per[0].Bytes; got != 12*GiB {
		t.Errorf("after plan mutation: got %d, want 12 GiB", got)
	}
	u.Reservations[0].Per[1].Index = 0
	u.Reservations[0].Per[1].Bytes = 0
	if got := m.Usage().Reservations[0].Per[1]; got.Index != 1 || got.Bytes != 6*GiB {
		t.Errorf("after usage mutation: got %+v, want GPU 1 with 6 GiB", got)
	}
	m.Release(ticket)
	u = m.Usage()
	if len(u.Reservations) != 0 || u.RAMUsed != 0 || u.Devices[0].UsedBytes != 0 || u.Devices[1].UsedBytes != 0 {
		t.Errorf("after release: got %+v, want no reservations or memory in use", u)
	}
}
