// Package transcode re-encodes a course's H.264 videos to H.265 in place, keeping an original whenever the result is not clearly better.
package transcode

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"time"
)

const (
	H264Codec = "h264"
	HEVCCodec = "hevc"
)

var (
	ErrCourseNotFound = errors.New("course not found")
	ErrAlreadyQueued  = errors.New("course is already being compressed")
	ErrNotQueued      = errors.New("course is not being compressed")
)

type Media struct {
	Codec     string
	Duration  time.Duration
	SizeBytes int64
	// Width and Height are the video's frame size in pixels.
	Width  int
	Height int
}

type Prober interface {
	// Probe reads a library video, by its path relative to the library.
	Probe(ctx context.Context, path string) (Media, error)
}

type Encoder interface {
	// Encode writes source as H.265 to target, both relative to the library, reporting how much is encoded.
	Encode(ctx context.Context, source, target string, onProgress func(encoded time.Duration)) error
}

// Files changes the library; *os.Root satisfies it.
type Files interface {
	Stat(path string) (fs.FileInfo, error)
	// WriteFrom opens a file for writing at offset, dropping whatever it held from there on; it creates a missing one.
	WriteFrom(path string, offset int64) (io.WriteCloser, error)
	Rename(oldPath, newPath string) error
	Remove(path string) error
	MkdirAll(path string, mode fs.FileMode) error
}

// Summary is what is left to compress in a course, from the cache alone; Unchecked videos are not read yet.
type Summary struct {
	Videos    int
	Pending   int
	Unchecked int
	// Staged videos have an encode waiting to be merged.
	Staged int
}

// Skip remembers a video whose H.265 encode was not worth keeping, until the file changes size.
type Skip struct {
	Path      string
	SizeBytes int64
	Reason    string
}

type SkipStore interface {
	Find(ctx context.Context, path string) (Skip, bool, error)
	Save(ctx context.Context, skip Skip) error
}

type Candidate struct {
	LectureID    string
	LectureTitle string
	Path         string
	Media        Media
}

type Plan struct {
	Candidates  []Candidate
	AlreadyHEVC int
	// OtherCodec counts videos in neither H.264 nor H.265, left alone rather than re-encoded from another lossy format.
	OtherCodec int
	NotWorthIt int
	// Staged counts videos whose encode waits to be merged.
	Staged int
	// Unreadable counts videos ffprobe cannot read, such as a download left unfinished.
	Unreadable int
	// ShareAfter is how much of the size earlier encodes kept; zero until one is recorded.
	ShareAfter float64
}

type State string

const (
	StateQueued    State = "queued"
	StateRunning   State = "running"
	StateDone      State = "done"
	StateCancelled State = "cancelled"
)

func (state State) IsActive() bool { return state == StateQueued || state == StateRunning }

type Current struct {
	Chapter      string
	LectureTitle string
	Encoded      time.Duration
	Length       time.Duration
}

type Outcome struct {
	Path         string
	LectureTitle string
	Reason       string
}

type Run struct {
	CourseID string
	State    State
	Total    int
	Finished int
	// Staged counts the finished videos whose encode waits to be merged.
	Staged      int
	Current     *Current
	BytesBefore int64
	BytesAfter  int64
	Skipped     []Outcome
	Failed      []Outcome
	// Remaining is a guess from the pace so far of all machines together; zero until there is enough to go by.
	Remaining time.Duration
}
