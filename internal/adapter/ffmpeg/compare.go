package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// Both frames go through the same pixel format, since the ssim filter compares only like with like.
	ssimGraph = "[0:v]format=yuv420p[original];[1:v]format=yuv420p[encoded];[original][encoded]ssim=stats_file=-"
	ssimKey   = "All:"
	// Each moment compares the frames of a short window: stopping the output after one frame instead
	// sometimes ends ffmpeg before the filter writes its stats.
	ssimWindow = "0.2"
)

// CompareFrames scores the encoded video's frames at each moment against the original's, by SSIM from 0 to 1.
func (tools Tools) CompareFrames(ctx context.Context, original, encoded string, at []time.Duration) ([]float64, error) {
	scores := make([]float64, 0, len(at))
	for _, moment := range at {
		score, err := tools.compareFrame(ctx, original, encoded, moment)
		if err != nil {
			return nil, err
		}
		scores = append(scores, score)
	}
	return scores, nil
}

func (tools Tools) compareFrame(ctx context.Context, original, encoded string, at time.Duration) (float64, error) {
	seek := strconv.FormatFloat(at.Seconds(), 'f', 3, 64)
	command := exec.CommandContext(ctx, NiceBinary, "-n", niceness, tools.FFmpeg, //nolint:gosec // reason: the binary is operator configuration and paths come from the library scan
		"-hide_banner", "-nostdin", "-nostats", "-loglevel", "error",
		"-ss", seek, "-t", ssimWindow, "-i", tools.absolute(original),
		"-ss", seek, "-t", ssimWindow, "-i", tools.absolute(encoded),
		"-lavfi", ssimGraph, "-f", "null", "-")
	var errorOutput bytes.Buffer
	command.Stderr = &errorOutput
	output, err := command.Output()
	if err != nil {
		return 0, fmt.Errorf("compare %s at %s: %w: %s", encoded, at, err, strings.TrimSpace(errorOutput.String()))
	}
	return parseSSIM(output)
}

// parseSSIM averages the overall score of each frame in the ssim filter's stats, lines such as "n:1 Y:0.99 … All:0.985 (18.2)".
func parseSSIM(stats []byte) (float64, error) {
	var sum float64
	var frames int
	for field := range strings.FieldsSeq(string(stats)) {
		if value, ok := strings.CutPrefix(field, ssimKey); ok {
			score, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return 0, fmt.Errorf("read SSIM %q: %w", value, err)
			}
			sum += score
			frames++
		}
	}
	if frames == 0 {
		return 0, fmt.Errorf("no SSIM in %q: the video may end before that moment", strings.TrimSpace(string(stats)))
	}
	return sum / float64(frames), nil
}
