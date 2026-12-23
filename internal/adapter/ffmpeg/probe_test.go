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
