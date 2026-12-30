package sqlite

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/vukiman1/udemy-studio/internal/transcode"
)

const leasedVideo = "course/01 - Intro/001 Welcome.mp4"

func openLeaseStore(t *testing.T) *CompressionLeaseStore {
	t.Helper()
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewCompressionLeaseStore(database)
}

func leaseFor(claimID string, expiresAt time.Time) transcode.Lease {
	return transcode.Lease{
		Path: leasedVideo, ClaimID: claimID, Worker: claimID + "-machine",
		SourceSize: 1000, SourceModTime: time.Unix(1_700_000_000, 123), ExpiresAt: expiresAt,
	}
}

func TestALeasedVideoGoesToNobodyElseUntilItExpires(t *testing.T) {
	store := openLeaseStore(t)
	now := time.UnixMilli(1_800_000_000_000)
	first := leaseFor("first", now.Add(time.Minute))
	if _, acquired, err := store.Acquire(t.Context(), first, now); err != nil || !acquired {
		t.Fatalf("first Acquire = %v, %v", acquired, err)
	}

	holder, acquired, err := store.Acquire(t.Context(), leaseFor("second", now.Add(time.Minute)), now.Add(30*time.Second))
	if err != nil || acquired || holder.Worker != "first-machine" || holder.SourceSize != 1000 || !holder.SourceModTime.Equal(first.SourceModTime) {
		t.Fatalf("Acquire while held = %+v, %v, %v; want the first lease back", holder, acquired, err)
	}

	if _, acquired, err := store.Acquire(t.Context(), leaseFor("second", now.Add(2*time.Minute)), now.Add(time.Minute)); err != nil || !acquired {
		t.Fatalf("Acquire once expired = %v, %v; want it taken over", acquired, err)
	}
	if renewed, err := store.Renew(t.Context(), leasedVideo, "first", now.Add(3*time.Minute), now.Add(time.Minute)); err != nil || renewed {
		t.Errorf("Renew by the claim that lost it = %v, %v; want false", renewed, err)
	}
}

func TestOnlyTheHolderRenewsAndReleasesALease(t *testing.T) {
	store := openLeaseStore(t)
	now := time.UnixMilli(1_800_000_000_000)
	if _, acquired, err := store.Acquire(t.Context(), leaseFor("first", now.Add(time.Minute)), now); err != nil || !acquired {
		t.Fatalf("Acquire = %v, %v", acquired, err)
	}
	if renewed, err := store.Renew(t.Context(), leasedVideo, "first", now.Add(5*time.Minute), now.Add(50*time.Second)); err != nil || !renewed {
		t.Fatalf("Renew = %v, %v", renewed, err)
	}
	if _, acquired, _ := store.Acquire(t.Context(), leaseFor("second", now.Add(10*time.Minute)), now.Add(2*time.Minute)); acquired {
		t.Fatal("a renewed lease was taken before its new expiry")
	}

	if err := store.Release(t.Context(), leasedVideo, "second"); err != nil {
		t.Fatalf("Release by another claim: %v", err)
	}
	if _, acquired, _ := store.Acquire(t.Context(), leaseFor("second", now.Add(10*time.Minute)), now.Add(2*time.Minute)); acquired {
		t.Fatal("another claim's Release freed the lease")
	}
	if err := store.Release(t.Context(), leasedVideo, "first"); err != nil {
		t.Fatalf("Release: %v", err)
	}
	if _, acquired, err := store.Acquire(t.Context(), leaseFor("second", now.Add(10*time.Minute)), now.Add(2*time.Minute)); err != nil || !acquired {
		t.Errorf("Acquire after Release = %v, %v", acquired, err)
	}
}

func TestReleasingAClaimFreesAllItsVideos(t *testing.T) {
	store := openLeaseStore(t)
	now := time.UnixMilli(1_800_000_000_000)
	other := leaseFor("server", now.Add(time.Minute))
	other.Path = "course/01 - Intro/002 Setup.mp4"
	for _, lease := range []transcode.Lease{leaseFor("server", now.Add(time.Minute)), other} {
		if _, acquired, err := store.Acquire(t.Context(), lease, now); err != nil || !acquired {
			t.Fatalf("Acquire %s = %v, %v", lease.Path, acquired, err)
		}
	}
	if err := store.ReleaseClaim(t.Context(), "server"); err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}
	for _, path := range []string{leasedVideo, other.Path} {
		lease := leaseFor("mac", now.Add(time.Minute))
		lease.Path = path
		if _, acquired, err := store.Acquire(t.Context(), lease, now); err != nil || !acquired {
			t.Errorf("Acquire %s after ReleaseClaim = %v, %v", path, acquired, err)
		}
	}
}

func TestTheHistoryKeepsTheLatestEncodeOfEachVideo(t *testing.T) {
	database, err := Open(t.Context(), filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	store := NewCompressionHistoryStore(database)
	if _, found, err := store.Find(t.Context(), leasedVideo); err != nil || found {
		t.Fatalf("Find before any encode = %v, %v", found, err)
	}
	finished := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	for _, entry := range []transcode.HistoryEntry{
		{Path: leasedVideo, Worker: "server", FinishedAt: finished, BytesBefore: 1000, BytesAfter: 400},
		{Path: leasedVideo, Worker: "mac-mini", FinishedAt: finished.Add(time.Hour), BytesBefore: 1000, BytesAfter: 380, SSIMMin: 0.97},
	} {
		if err := store.Record(t.Context(), entry); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	entry, found, err := store.Find(t.Context(), leasedVideo)
	want := transcode.HistoryEntry{Path: leasedVideo, Worker: "mac-mini", FinishedAt: finished.Add(time.Hour), BytesBefore: 1000, BytesAfter: 380, SSIMMin: 0.97}
	if err != nil || !found || entry != want {
		t.Errorf("Find = %+v, %v, %v; want %+v", entry, found, err, want)
	}
}

func TestAHeartbeatRenewsOnlyTheClaimsUnexpiredLeases(t *testing.T) {
	store := openLeaseStore(t)
	now := time.UnixMilli(1_800_000_000_000)
	expiring := leaseFor("mac", now.Add(10*time.Second))
	expiring.Path = "course/01 - Intro/002 Setup.mp4"
	for _, lease := range []transcode.Lease{leaseFor("mac", now.Add(time.Minute)), expiring} {
		if _, acquired, err := store.Acquire(t.Context(), lease, now); err != nil || !acquired {
			t.Fatalf("Acquire %s = %v, %v", lease.Path, acquired, err)
		}
	}

	later := now.Add(30 * time.Second)
	if renewed, err := store.RenewClaim(t.Context(), "mac", later.Add(3*time.Minute), later); err != nil || renewed != 1 {
		t.Fatalf("RenewClaim = %d, %v; want only the unexpired lease renewed", renewed, err)
	}
	if leases, err := store.ListClaim(t.Context(), "mac", later); err != nil || len(leases) != 1 || leases[0].Path != leasedVideo {
		t.Errorf("ListClaim = %+v, %v; want only the unexpired lease", leases, err)
	}
	lease, found, err := store.Find(t.Context(), leasedVideo)
	if err != nil || !found || !lease.ExpiresAt.Equal(later.Add(3*time.Minute)) {
		t.Errorf("Find = %+v, %v, %v; want the renewed expiry", lease, found, err)
	}
	if renewed, err := store.RenewClaim(t.Context(), "gone", later, now); err != nil || renewed != 0 {
		t.Errorf("RenewClaim of an unknown claim = %d, %v", renewed, err)
	}
	if _, found, err := store.Find(t.Context(), "course/missing.mp4"); err != nil || found {
		t.Errorf("Find of an unleased video = %v, %v", found, err)
	}
}

func TestAMachinesLeasesAreReleasedTogetherAndNoOtherMachines(t *testing.T) {
	store := openLeaseStore(t)
	now := time.UnixMilli(1_800_000_000_000)
	other := leaseFor("other", now.Add(time.Minute))
	other.Path = "course/01 - Intro/002 Setup.mp4"
	for _, lease := range []transcode.Lease{leaseFor("mac", now.Add(time.Minute)), other} {
		if _, acquired, err := store.Acquire(t.Context(), lease, now); err != nil || !acquired {
			t.Fatalf("Acquire %s = %v, %v", lease.Path, acquired, err)
		}
	}
	if err := store.ReleaseWorker(t.Context(), "mac-machine"); err != nil {
		t.Fatalf("ReleaseWorker: %v", err)
	}
	if _, found, err := store.Find(t.Context(), leasedVideo); err != nil || found {
		t.Errorf("Find of a released lease = %v, %v; want none", found, err)
	}
	if _, found, err := store.Find(t.Context(), other.Path); err != nil || !found {
		t.Errorf("Find of the other machine's lease = %v, %v; want it kept", found, err)
	}
}
