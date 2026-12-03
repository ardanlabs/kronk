package inkling2_test

import (
	"os"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/tests/testlib"
)

func TestMain(m *testing.M) {
	testlib.Setup()

	testlib.RequireFixtures(testlib.MPDFlash2.ModelFiles...)
	testlib.RequireFixtures(testlib.MPDFlash2.DraftFile)
	testlib.RequireFixtures(testlib.MPDSpark.ModelFiles...)
	testlib.RequireFixtures(testlib.MPDSpark.DraftFile)

	os.Exit(m.Run())
}
