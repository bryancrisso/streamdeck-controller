package feeds

import (
	"testing"
)

func TestWMOCondition(t *testing.T) {
	cases := map[int]string{
		0:  "CLEAR",
		2:  "CLOUDY",
		45: "FOG",
		53: "DRIZZLE",
		63: "RAIN",
		73: "SNOW",
		95: "STORM",
	}
	for code, want := range cases {
		if got := WMOCondition(code); got != want {
			t.Errorf("WMOCondition(%d) = %q, want %q", code, got, want)
		}
	}
}
