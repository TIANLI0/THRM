package coreapp

import (
	"testing"

	"github.com/TIANLI0/THRM/internal/types"
)

func TestManualGearCycle(t *testing.T) {
	for _, tc := range []struct {
		saved           string
		reported, limit int
		mode            byte
		want            string
	}{
		{"强劲", 3, 3, 0, "静音"}, {"强劲", 1, 3, 0, "标准"}, {"强劲", 1, 3, 1, "静音"},
		{"强劲", 0, 4, 0, "超频"}, {"超频", 0, 3, 0, "静音"}, {"标准", 2, 2, 0, "静音"},
	} {
		a := &CoreApp{}
		a.rememberManualGearLevel("标准", "高")
		got, level := a.getNextManualGearWithMemory(tc.saved, "中", &types.FanData{SelectedGear: tc.reported, CurrentMode: tc.mode}, tc.limit)
		if got != tc.want || (got == "标准" && level != "高") {
			t.Errorf("%+v: got %s %s", tc, got, level)
		}
	}
}

func TestSupportedManualGearReplay(t *testing.T) {
	if supportedManualGear("超频", 3) != "强劲" || supportedManualGear("静音", 3) != "静音" || supportedManualGear("超频", 4) != "超频" {
		t.Fatal("saved gear was not limited for the current device")
	}
}
