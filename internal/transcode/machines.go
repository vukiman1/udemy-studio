package transcode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxMachineNameLength = 64

var (
	ErrMachineNotFound = errors.New("no such machine")
	ErrMachineExists   = errors.New("a machine with this name is already there")
	ErrBadMachineName  = errors.New("a machine's name must be 1 to 64 characters on one line, and not \"server\"")
	ErrBadToken        = errors.New("the command was used or expired, or its session has ended")
)

// Machine is a computer that may help with encoding.
type Machine struct {
	ID         string
	Name       string
	HasSession bool
	// LastSeen is zero until it is first let in.
	LastSeen time.Time
	// MergesAutomatically lets its verified encodes replace the originals at once instead of waiting.
	MergesAutomatically bool
}

// MachineStore keeps the machines, and only the SHA-256 of their session tokens. Names are unique whatever their case.
type MachineStore interface {
	// Add reports false when the name is taken.
	Add(ctx context.Context, id, name string) (bool, error)
	List(ctx context.Context) ([]Machine, error)
	Find(ctx context.Context, id string) (Machine, bool, error)
	FindByName(ctx context.Context, name string) (Machine, bool, error)
	FindByToken(ctx context.Context, hash string) (Machine, bool, error)
	// StartSession replaces the machine's session and notes it as seen; it reports false for an unknown machine.
	StartSession(ctx context.Context, id, hash string, at time.Time) (bool, error)
	EndSession(ctx context.Context, hash string) error
	// SetMerging reports false for an unknown machine.
	SetMerging(ctx context.Context, id string, isAutomatic bool) (bool, error)
	See(ctx context.Context, name string, at time.Time) error
	Delete(ctx context.Context, id string) error
}

type VideoState string

const (
	VideoWaiting     VideoState = "waiting"
	VideoDownloading VideoState = "downloading"
	VideoEncoding    VideoState = "encoding"
	VideoUploading   VideoState = "uploading"
)

// VideoProgress is what a helping machine last said about a video it holds.
type VideoProgress struct {
	LectureID string
	State     VideoState
	Encoded   time.Duration
}

type MachineVideo struct {
	CourseID     string
	LectureID    string
	Chapter      string
	LectureTitle string
	State        VideoState
	Encoded      time.Duration
	Length       time.Duration
}

type MachineStatus struct {
	Machine
	// IsOnline is false once the machine quit or has been silent for as long as a lease lasts.
	IsOnline bool
	Command  CommandState
	Request  *ConnectionRequest
	// Totals are the videos it compressed that replaced their originals.
	Totals WorkerTotals
	// Videos are those it holds now.
	Videos []MachineVideo
}

// machineClaim is the claim a machine works on.
type machineClaim struct {
	id     string
	videos []MachineVideo
}

// Machines lists the machines by name.
func (service *Service) Machines(ctx context.Context) ([]MachineStatus, error) {
	machines, err := service.deps.Machines.List(ctx)
	if err != nil {
		return nil, err
	}
	totals, err := service.deps.History.TotalsByWorker(ctx)
	if err != nil {
		return nil, err
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	now := service.now()
	statuses := make([]MachineStatus, len(machines))
	for position, machine := range machines {
		statuses[position] = MachineStatus{
			Machine: machine, Totals: totals[machine.Name],
			IsOnline: machine.HasSession && now.Sub(machine.LastSeen) < leaseDuration,
		}
		if claim, ok := service.claims[machine.Name]; ok && statuses[position].IsOnline {
			statuses[position].Videos = slices.Clone(claim.videos)
		}
		if attempt, ok := service.connections[machine.ID]; ok {
			statuses[position].Command, statuses[position].Request = attempt.shown(now)
		}
	}
	return statuses, nil
}

func (service *Service) AddMachine(ctx context.Context, name string) (Machine, error) {
	name, err := machineName(name)
	if err != nil {
		return Machine{}, err
	}
	machine := Machine{ID: rand.Text(), Name: name}
	added, err := service.deps.Machines.Add(ctx, machine.ID, name)
	if err != nil {
		return Machine{}, err
	}
	if !added {
		return Machine{}, fmt.Errorf("%w: %s", ErrMachineExists, name)
	}
	return machine, nil
}

func machineName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > maxMachineNameLength ||
		strings.EqualFold(name, ServerWorker) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrBadMachineName
	}
	return name, nil
}

// SetMachineMerging chooses whether a machine's next encodes replace the originals at once; those waiting keep waiting.
func (service *Service) SetMachineMerging(ctx context.Context, id string, isAutomatic bool) error {
	found, err := service.deps.Machines.SetMerging(ctx, id, isAutomatic)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%w: %s", ErrMachineNotFound, id)
	}
	return nil
}

// RemoveMachine keeps a machine out from now on and gives the videos it holds to the others.
func (service *Service) RemoveMachine(ctx context.Context, id string) error {
	machine, err := service.machine(ctx, id)
	if err != nil {
		return err
	}
	if err := service.deps.Machines.Delete(ctx, id); err != nil {
		return err
	}
	service.mutex.Lock()
	delete(service.connections, id)
	service.mutex.Unlock()
	return service.takeBack(ctx, machine.Name)
}

func (service *Service) machine(ctx context.Context, id string) (Machine, error) {
	machine, found, err := service.deps.Machines.Find(ctx, id)
	if err != nil {
		return Machine{}, err
	}
	if !found {
		return Machine{}, fmt.Errorf("%w: %s", ErrMachineNotFound, id)
	}
	return machine, nil
}

func (service *Service) takeBack(ctx context.Context, name string) error {
	if err := service.deps.Leases.ReleaseWorker(ctx, name); err != nil {
		return err
	}
	service.mutex.Lock()
	claim, ok := service.claims[name]
	delete(service.claims, name)
	service.mutex.Unlock()
	if ok {
		service.forgetUploads(claim.id)
	}
	service.signalRemote()
	return nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// sawMachine notes that a machine is there; failing to only makes it look offline.
func (service *Service) sawMachine(ctx context.Context, name string) {
	now := service.now()
	if machine, found, err := service.deps.Machines.FindByName(ctx, name); err == nil && found {
		service.recordConnection(ctx, machine, now)
	}
	if err := service.deps.Machines.See(ctx, name, now); err != nil {
		service.deps.Logger.Warn("could not note that a machine is online", "machine", name, "err", err)
	}
}

func machineVideos(courseID string, candidates []Candidate) []MachineVideo {
	videos := make([]MachineVideo, len(candidates))
	for position, candidate := range candidates {
		videos[position] = MachineVideo{
			CourseID: courseID, LectureID: candidate.LectureID, Chapter: chapterOf(candidate.Path), LectureTitle: candidate.LectureTitle,
			State: VideoWaiting, Length: candidate.Media.Duration,
		}
	}
	return videos
}

// noteProgress records what a machine says about its videos. After a restart the server knows a claim only by its
// leases, so the list is built again from them once the course is planned.
func (service *Service) noteProgress(name, claimID string, leases []Lease, progress []VideoProgress) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	claim, ok := service.claims[name]
	if !ok || claim.id != claimID {
		claim = &machineClaim{id: claimID, videos: service.leasedVideos(leases)}
		if len(claim.videos) == 0 {
			return
		}
		service.claims[name] = claim
	}
	for _, reported := range progress {
		for position := range claim.videos {
			if claim.videos[position].LectureID == reported.LectureID {
				claim.videos[position].State = reported.State
				claim.videos[position].Encoded = reported.Encoded
			}
		}
	}
}

// leasedVideos describes leased videos in the order of their course; the caller holds the mutex.
func (service *Service) leasedVideos(leases []Lease) []MachineVideo {
	var videos []MachineVideo
	for courseID, work := range service.work {
		var held []Candidate
		for _, candidate := range work.plan.Candidates {
			if slices.ContainsFunc(leases, func(lease Lease) bool { return lease.Path == candidate.Path }) {
				held = append(held, candidate)
			}
		}
		videos = append(videos, machineVideos(courseID, held)...)
	}
	return videos
}

// noteVideoDone takes a video off the list of the machine that held it.
func (service *Service) noteVideoDone(claimID, lectureID string) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	for _, claim := range service.claims {
		if claim.id == claimID {
			claim.videos = slices.DeleteFunc(claim.videos, func(video MachineVideo) bool { return video.LectureID == lectureID })
		}
	}
}

func (service *Service) forgetClaim(claimID string) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	for name, claim := range service.claims {
		if claim.id == claimID {
			delete(service.claims, name)
		}
	}
}
