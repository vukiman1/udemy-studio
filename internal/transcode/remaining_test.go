package transcode

import (
	"testing"
	"time"
)

func TestTheTimeLeftFollowsThePaceSinceTheStart(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	video := func(path string, minutes int) Candidate {
		return Candidate{Path: path, Media: Media{Duration: time.Duration(minutes) * time.Minute}}
	}
	work := &courseWork{
		plan:      Plan{Candidates: []Candidate{video("before", 100), video("done", 40), video("left", 60)}},
		settled:   map[string]bool{"before": true},
		startedAt: start,
	}
	work.settledAtStart, _ = work.lengths()
	if left := work.remaining(start.Add(20 * time.Minute)); left != 0 {
		t.Errorf("remaining with nothing done since the start = %v, want unknown", left)
	}
	work.settled["done"] = true
	if left := work.remaining(start.Add(time.Minute)); left != 0 {
		t.Errorf("remaining after a minute = %v, want unknown", left)
	}
	if left := work.remaining(start.Add(20 * time.Minute)); left != 30*time.Minute {
		t.Errorf("remaining = %v, want 30m for 60 minutes of video at twice its speed", left)
	}
}
