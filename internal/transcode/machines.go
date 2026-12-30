package transcode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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
	ErrBadToken        = errors.New("the token is missing, was replaced, or belongs to a machine that was removed")
)

// Machine is a computer that may help with encoding.
type Machine struct {
	ID   string
	Name string
	// HasToken is false until a token is made for it. Such a machine can still help with the shared token.
	HasToken bool
	// LastSeen is zero until it first asks for work.
	LastSeen time.Time
	// MergesAutomatically lets its verified encodes replace the originals at once instead of waiting.
	MergesAutomatically bool
}

// MachineStore keeps the machines, and only the SHA-256 of their tokens. Names are unique whatever their case.
type MachineStore interface {
	// Add reports false when the name is taken.
	Add(ctx context.Context, id, name string) (bool, error)
	List(ctx context.Context) ([]Machine, error)
	Find(ctx context.Context, id string) (Machine, bool, error)
	FindByName(ctx context.Context, name string) (Machine, bool, error)
	FindByToken(ctx context.Context, hash string) (Machine, bool, error)
	// SetToken replaces the machine's token, and reports false for an unknown machine.
	SetToken(ctx context.Context, id, hash string) (bool, error)
	// SetMerging reports false for an unknown machine.
	SetMerging(ctx context.Context, id string, isAutomatic bool) (bool, error)
	See(ctx context.Context, name string, at time.Time) error
	Delete(ctx context.Context, id string) error
	// SharedTokenHash is the one token that let every machine in before each had its own.
	SharedTokenHash(ctx context.Context) (string, bool, error)
	DeleteSharedToken(ctx context.Context) error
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
	// IsOnline is false once the machine has been silent for as long as a lease lasts.
	IsOnline bool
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

// Machines lists the machines by name, and whether the shared token still lets any machine in.
func (service *Service) Machines(ctx context.Context) ([]MachineStatus, bool, error) {
	machines, err := service.deps.Machines.List(ctx)
	if err != nil {
		return nil, false, err
	}
	totals, err := service.deps.History.TotalsByWorker(ctx)
	if err != nil {
		return nil, false, err
	}
	_, hasSharedToken, err := service.deps.Machines.SharedTokenHash(ctx)
	if err != nil {
		return nil, false, err
	}
	service.mutex.Lock()
	defer service.mutex.Unlock()
	now := service.now()
	statuses := make([]MachineStatus, len(machines))
	for position, machine := range machines {
		statuses[position] = MachineStatus{
			Machine: machine, Totals: totals[machine.Name],
			IsOnline: !machine.LastSeen.IsZero() && now.Sub(machine.LastSeen) < leaseDuration,
		}
		if claim, ok := service.claims[machine.Name]; ok && statuses[position].IsOnline {
			statuses[position].Videos = slices.Clone(claim.videos)
		}
	}
	return statuses, hasSharedToken, nil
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

// NewMachineToken makes the token a machine presents, replacing its earlier one; only its hash is kept.
func (service *Service) NewMachineToken(ctx context.Context, id string) (string, error) {
	machine, err := service.machine(ctx, id)
	if err != nil {
		return "", err
	}
	token := rand.Text()
	set, err := service.deps.Machines.SetToken(ctx, id, tokenHash(token))
	if err != nil {
		return "", err
	}
	if !set {
		return "", fmt.Errorf("%w: %s", ErrMachineNotFound, id)
	}
	// With its token gone, a running script can no longer send what it holds. One on the shared token still can.
	if machine.HasToken {
		return token, service.takeBack(ctx, machine.Name)
	}
	return token, nil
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

// ForgetSharedToken keeps out every machine that has no token of its own.
func (service *Service) ForgetSharedToken(ctx context.Context) error {
	return service.deps.Machines.DeleteSharedToken(ctx)
}

// Authenticate finds the machine a token belongs to. The shared token belongs to none, so it gives the zero Machine.
func (service *Service) Authenticate(ctx context.Context, token string) (Machine, error) {
	if token == "" {
		return Machine{}, ErrBadToken
	}
	hash := tokenHash(token)
	machine, found, err := service.deps.Machines.FindByToken(ctx, hash)
	if err != nil || found {
		return machine, err
	}
	shared, found, err := service.deps.Machines.SharedTokenHash(ctx)
	if err != nil {
		return Machine{}, err
	}
	if !found || subtle.ConstantTimeCompare([]byte(hash), []byte(shared)) != 1 {
		return Machine{}, ErrBadToken
	}
	return Machine{}, nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// machineNamed finds the machine that calls itself name, adding it the first time. Only the shared token leaves a
// machine to say who it is.
func (service *Service) machineNamed(ctx context.Context, name string) (Machine, error) {
	name, err := machineName(name)
	if err != nil {
		return Machine{}, err
	}
	if _, err := service.deps.Machines.Add(ctx, rand.Text(), name); err != nil {
		return Machine{}, err
	}
	machine, found, err := service.deps.Machines.FindByName(ctx, name)
	if err != nil {
		return Machine{}, err
	}
	if !found {
		return Machine{}, fmt.Errorf("%w: %s", ErrMachineNotFound, name)
	}
	return machine, nil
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
