//go:build !darwin

package jobs

import "errors"

// Jobs run on Macs only. These let the rest of the program, which only reads
// what a Mac reports, build elsewhere.

var errNotAMac = errors.New("jobs run on a Mac")

func (ThisMac) Memory() int64                  { return 0 }
func (ThisMac) CPUs() int                      { return 1 }
func (ThisMac) Pressed() bool                  { return false }
func (ThisMac) DiskFree(string) (int64, error) { return 0, errNotAMac }
func (ThisMac) Processes() ([]Process, error)  { return nil, errNotAMac }
func startOf(int) int64                        { return 0 }
func clone(string, string) error               { return errNotAMac }
