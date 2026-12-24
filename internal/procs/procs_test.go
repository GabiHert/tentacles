package procs

import (
	"reflect"
	"testing"
	"time"
)

func TestVictims(t *testing.T) {
	const self = "/usr/local/bin/tentacles"
	now := time.Unix(1_800_000_000, 0)
	old, fresh := now.Add(-time.Hour), now.Add(-time.Second)
	all := []Proc{
		{10, 1, old, sshSession},
		{11, 10, old, "/bin/zsh"}, // shell running tentacles: spared
		{12, 11, old, self},       // the command: spared
		{13, 10, old, "/bin/zsh"}, // old shell with a job: killed
		{14, 13, old, "/usr/bin/python3"},
		{15, 10, fresh, "/bin/zsh"}, // just arrived over SSH: spared for now
		{16, 15, fresh, "/tmp/job"}, // its child is not
		{20, 1, old, "/Applications/OrbStack.app/Contents/Frameworks/OrbStack Helper.app/Contents/MacOS/OrbStack Helper"},
		{21, 1, old, "/System/Library/Frameworks/Virtualization.framework/Versions/A/XPCServices/com.apple.Virtualization.VirtualMachine.xpc/Contents/MacOS/com.apple.Virtualization.VirtualMachine"},
		{22, 1, old, "/usr/sbin/cfprefsd"},
		{23, 1, old, loginWindow},
		{26, 1, old, "/Library/Apple/System/Library/CoreServices/XProtect.app/x"},
		{24, 1, old, ""},
		{25, 1, old, "/tmp/usr/local/bin/tentacles"}, // look-alike
	}
	var got []int
	for _, p := range Victims(all, self, now) {
		got = append(got, p.PID)
	}
	if want := []int{13, 14, 16, 20, 21, 23, 24, 25}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestVictimsSurvivesParentLoop(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	if v := Victims([]Proc{{1, 2, now, "self"}, {2, 1, now, "sh"}}, "self", now); len(v) != 0 {
		t.Fatalf("got %v", v)
	}
}
