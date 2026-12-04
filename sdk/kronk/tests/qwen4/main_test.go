package qwen4_test

import (
	"os"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/tests/testlib"
)

func TestMain(m *testing.M) {
	testlib.Setup()
	testlib.RequireFixtures(testlib.MPQwen4.ModelFiles...)
	testlib.RequireFixtures(testlib.MPQwen4.MTPFile, testlib.MPQwen4.ProjFile)
	os.Exit(m.Run())
}
