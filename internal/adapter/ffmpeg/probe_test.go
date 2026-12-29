package ffmpeg

import (
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/transcode"
)

func TestProbeReadsCodecLengthSizeAndFrameSize(t *testing.T) {
	output := []byte(`{"streams": [{"codec_name": "h264", "width": 1920, "height": 1080}],
		"format": {"duration": "182.016000", "size": "33296768"}}`)
	media, err := parseProbe("course/01 - Intro/001 Welcome.mp4", output)
	want := transcode.Media{Codec: "h264", Duration: 182016 * time.Millisecond, SizeBytes: 33296768, Width: 1920, Height: 1080}
	if err != nil || media != want {
		t.Errorf("parseProbe = %+v, %v; want %+v", media, err, want)
	}
}

func TestProbeRefusesAFileWithoutAVideoStream(t *testing.T) {
	output := []byte(`{"streams": [], "format": {"duration": "10.0", "size": "100"}}`)
	if _, err := parseProbe("course/01 - Intro/002 Audio.mp4", output); err == nil {
		t.Error("parseProbe accepted a file with no video stream")
	}
}

func TestSSIMIsAveragedOverTheFiltersStats(t *testing.T) {
	stats := "n:1 Y:0.991234 U:0.995000 V:0.994000 All:0.990000 (21.198705)\nn:2 Y:0.98 U:0.99 V:0.99 All:0.980000 (19.1)\n"
	if score, err := parseSSIM([]byte(stats)); err != nil || score < 0.98499 || score > 0.98501 {
		t.Errorf("parseSSIM = %v, %v; want 0.985", score, err)
	}
	if _, err := parseSSIM(nil); err == nil {
		t.Error("parseSSIM accepted empty stats, as when the moment is past the end")
	}
}
