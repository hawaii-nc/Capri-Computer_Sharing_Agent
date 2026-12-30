//go:build !windows

package main

import "errors"

// The safety box is Windows only for now.
const boxAvailable = false

const allBoxes = ""

func allow(string, string, string) error { return nil }

func startBox(RunSpec, []string) (Proc, error) {
	return nil, errors.New("the safety box is only available on Windows")
}
