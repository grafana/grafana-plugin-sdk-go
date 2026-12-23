package wiring

import (
	"context"
	"testing"
)

// TestJobs gives the package a test variant, which shares its files.
func TestJobs(t *testing.T) {
	if err := (jobs{}).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
}
