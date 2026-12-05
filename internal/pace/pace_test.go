package pace

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func approx(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.5 {
		t.Fatalf("got %.4f, want %.4f", got, want)
	}
}

func TestSteadyReadingConverges(t *testing.T) {
	var tr Tracker
	base := time.Unix(1_700_000_000, 0)
	tr.Observe(0, base)
	for i := 1; i <= 50; i++ {
		tr.Observe(i, base.Add(time.Duration(i)*60*time.Second))
	}
	approx(t, tr.SecondsPerPage(), 60)
}

func TestSkimmingIgnored(t *testing.T) {
	var tr Tracker
	base := time.Unix(1_700_000_000, 0)
	tr.Observe(0, base)
	for i := 1; i <= 10; i++ {
		tr.Observe(i, base.Add(time.Duration(i)*2*time.Second))
	}
	approx(t, tr.SecondsPerPage(), DefaultSecondsPerPage)
	if n := tr.State().Samples; n != 0 {
		t.Fatalf("samples = %d, want 0", n)
	}
}

func TestLongPauseIgnored(t *testing.T) {
	var tr Tracker
	base := time.Unix(1_700_000_000, 0)
	tr.Observe(0, base)
	tr.Observe(1, base.Add(30*time.Minute))
	if n := tr.State().Samples; n != 0 {
		t.Fatalf("samples = %d, want 0", n)
	}
	tr.Observe(2, base.Add(30*time.Minute+60*time.Second))
	if n := tr.State().Samples; n != 1 {
		t.Fatalf("samples = %d, want 1", n)
	}
	approx(t, tr.State().SecondsPerPage, 60)
}

func TestJumpsAndBackwards(t *testing.T) {
	var tr Tracker
	base := time.Unix(1_700_000_000, 0)
	tr.Observe(0, base)
	tr.Observe(5, base.Add(60*time.Second))
	if n := tr.State().Samples; n != 0 {
		t.Fatalf("after jump samples = %d, want 0", n)
	}
	tr.Observe(4, base.Add(120*time.Second))
	if n := tr.State().Samples; n != 0 {
		t.Fatalf("after backwards samples = %d, want 0", n)
	}
}

func TestClockBackResets(t *testing.T) {
	var tr Tracker
	base := time.Unix(1_700_000_000, 0)
	tr.Observe(0, base)
	tr.Observe(1, base.Add(60*time.Second))
	tr.Observe(2, base.Add(30*time.Second))
	if n := tr.State().Samples; n != 1 {
		t.Fatalf("samples = %d, want 1", n)
	}
}

func TestDefaultUntilThreeSamples(t *testing.T) {
	var tr Tracker
	base := time.Unix(1_700_000_000, 0)
	tr.Observe(0, base)
	tr.Observe(1, base.Add(60*time.Second))
	approx(t, tr.SecondsPerPage(), DefaultSecondsPerPage)
	tr.Observe(2, base.Add(120*time.Second))
	approx(t, tr.SecondsPerPage(), DefaultSecondsPerPage)
	if tr.Learned() {
		t.Error("Learned after 2 samples")
	}
	tr.Observe(3, base.Add(180*time.Second))
	approx(t, tr.SecondsPerPage(), 60)
	if !tr.Learned() {
		t.Error("not Learned after 3 samples")
	}
}

func TestStateRestoreRoundTrip(t *testing.T) {
	base := time.Unix(1_700_000_000, 0)
	durations := []time.Duration{
		50 * time.Second,
		70 * time.Second,
		60 * time.Second,
		80 * time.Second,
		55 * time.Second,
		65 * time.Second,
	}

	var a Tracker
	a.Observe(0, base)
	at := base
	for i, d := range durations {
		at = at.Add(d)
		a.Observe(i+1, at)
	}

	data, err := json.Marshal(a.State())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded State
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	var b Tracker
	b.Restore(decoded)
	b.Observe(len(durations), at)
	for i := 0; i < 4; i++ {
		at = at.Add(75 * time.Second)
		b.Observe(len(durations)+1+i, at)
	}

	var c Tracker
	c.Observe(0, base)
	at = base
	for i, d := range durations {
		at = at.Add(d)
		c.Observe(i+1, at)
	}
	for i := 0; i < 4; i++ {
		at = at.Add(75 * time.Second)
		c.Observe(len(durations)+1+i, at)
	}

	approx(t, b.SecondsPerPage(), c.SecondsPerPage())
	if b.State().Samples != c.State().Samples {
		t.Fatalf("samples = %d, want %d", b.State().Samples, c.State().Samples)
	}
	if b.State().Samples != len(durations)+4 {
		t.Fatalf("samples = %d, want %d", b.State().Samples, len(durations)+4)
	}
}

func TestRemaining(t *testing.T) {
	var tr Tracker
	base := time.Unix(1_700_000_000, 0)
	tr.Observe(0, base)
	for i := 1; i <= 3; i++ {
		tr.Observe(i, base.Add(time.Duration(i)*60*time.Second))
	}
	if got, want := tr.Remaining(10), 10*time.Minute; got != want {
		t.Fatalf("Remaining(10) = %v, want %v", got, want)
	}
	if got := tr.Remaining(0); got != 0 {
		t.Fatalf("Remaining(0) = %v, want 0", got)
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "less than a minute"},
		{time.Minute, "1 min"},
		{18*time.Minute + 20*time.Second, "18 min"},
		{59*time.Minute + 40*time.Second, "1 h"},
		{2 * time.Hour, "2 h"},
		{4*time.Hour + 10*time.Minute, "4 h 10 min"},
		{11*time.Hour + 4*time.Minute, "11 h"},
		{11*time.Hour + 6*time.Minute, "11 h 10 min"},
	}
	for _, tt := range tests {
		if got := Format(tt.d); got != tt.want {
			t.Errorf("Format(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}
