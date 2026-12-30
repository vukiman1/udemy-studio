package transcode

import (
	"context"
	"path"
	"time"
)

// maxListedEvents is how far back the history of a machine is shown.
const maxListedEvents = 200

type MachineEventKind string

const (
	MachineConnected MachineEventKind = "connected"
	// MachineDisconnected is recorded when the machine quits. After a silence it is recorded once the machine is back, at
	// the time it was last seen.
	MachineDisconnected MachineEventKind = "disconnected"
	MachineRejected     MachineEventKind = "rejected"
	// MachineCompressed is a verified encode, whether it was merged at once or waits.
	MachineCompressed MachineEventKind = "compressed"
	MachineSkipped    MachineEventKind = "skipped"
	MachineFailed     MachineEventKind = "failed"
	// MachineMerged and MachineDiscarded are what the learner did with its waiting encodes, one event per choice.
	MachineMerged    MachineEventKind = "merged"
	MachineDiscarded MachineEventKind = "discarded"
)

// MachineEvent is something that happened with a helping machine.
type MachineEvent struct {
	Worker string
	At     time.Time
	Kind   MachineEventKind
	// Path is the video it is about; empty when it is about none or several.
	Path        string
	Videos      int
	BytesBefore int64
	BytesAfter  int64
	Reason      string
}

type EventStore interface {
	Record(ctx context.Context, event MachineEvent) error
	// List gives the latest events of a machine, newest first.
	List(ctx context.Context, worker string, limit int) ([]MachineEvent, error)
}

// ListedEvent is an event with the title of its lecture; empty when it is about no single video.
type ListedEvent struct {
	MachineEvent
	LectureTitle string
}

// MachineEvents tells what a machine did, newest first. It goes by name, so a removed machine keeps its history.
func (service *Service) MachineEvents(ctx context.Context, name string) ([]ListedEvent, error) {
	events, err := service.deps.Events.List(ctx, name, maxListedEvents)
	if err != nil {
		return nil, err
	}
	places := map[string]StagedVideo{}
	if len(events) > 0 {
		places = lecturePlaces(service.deps.Catalog.Current())
	}
	listed := make([]ListedEvent, len(events))
	for position, event := range events {
		listed[position].MachineEvent = event
		if place, ok := places[event.Path]; ok {
			listed[position].LectureTitle = place.LectureTitle
		} else if event.Path != "" {
			listed[position].LectureTitle = path.Base(event.Path)
		}
	}
	return listed, nil
}

func (service *Service) recordEvent(ctx context.Context, event MachineEvent) {
	if err := service.deps.Events.Record(ctx, event); err != nil {
		service.deps.Logger.Warn("not recorded in the history of the machine", "machine", event.Worker, "kind", event.Kind, "err", err)
	}
}

// recordConnection notes that a machine is back after a silence, and when that silence began.
func (service *Service) recordConnection(ctx context.Context, machine Machine, now time.Time) {
	if !machine.LastSeen.IsZero() {
		if now.Sub(machine.LastSeen) < leaseDuration {
			return
		}
		service.recordEvent(ctx, MachineEvent{Worker: machine.Name, At: machine.LastSeen, Kind: MachineDisconnected})
	}
	service.recordEvent(ctx, MachineEvent{Worker: machine.Name, At: now, Kind: MachineConnected})
}

func (service *Service) recordOutcome(ctx context.Context, lease Lease, outcome RemoteOutcome, bytesAfter int64) {
	event := MachineEvent{
		Worker: lease.Worker, At: service.now(), Path: lease.Path, Videos: 1,
		BytesBefore: lease.SourceSize, BytesAfter: bytesAfter, Reason: outcome.Reason,
	}
	switch outcome.Kind {
	case RemoteCompressed, RemoteStaged:
		event.Kind = MachineCompressed
	case RemoteNotWorthIt:
		event.Kind = MachineSkipped
	case RemoteFailed, RemoteIncomplete:
		event.Kind = MachineFailed
	}
	service.recordEvent(ctx, event)
}

// stagedTally adds up what the learner did with waiting encodes, so that many at once make one event per machine.
type stagedTally map[string]MachineEvent

func (tally stagedTally) add(staged Staged) {
	event := tally[staged.Worker]
	event.Videos++
	event.BytesBefore += staged.SourceSize
	event.BytesAfter += staged.BytesAfter
	event.Path = staged.Path
	if event.Videos > 1 {
		event.Path = ""
	}
	tally[staged.Worker] = event
}

func (service *Service) recordTally(ctx context.Context, kind MachineEventKind, tally stagedTally) {
	for worker, event := range tally {
		event.Worker, event.Kind, event.At = worker, kind, service.now()
		service.recordEvent(context.WithoutCancel(ctx), event)
	}
}
