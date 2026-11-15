package app

import (
	"testing"

	u "github.com/sunshine69/golang-tools/utils"
)

// TestGenerateRandom - the random helper lives in golang-tools; the app uses it
// for attachment keys and one-line casts.
func TestGenerateRandom(t *testing.T) {
	tests := []struct {
		name string
		max  uint64
	}{
		{"max=100", 100},
		{"max uint64", ^uint64(0)},
	}

	for _, tt := range tests {
		for i := 0; i < 10; i++ {
			if got := u.GenerateRandom(tt.max); got > tt.max {
				t.Errorf("%s: got %d which is above max %d", tt.name, got, tt.max)
			}
		}
	}
}
