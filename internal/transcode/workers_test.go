package transcode

import (
	"testing"
	"time"
)

func onlyWorker(t *testing.T, service *Service) WorkerStatus {
	t.Helper()
	workers, _, err := service.Workers(t.Context())
	if err != nil || len(workers) != 1 {
		t.Fatalf("Workers = %+v, %v; want one", workers, err)
	}
	return workers[0]
}

func TestAMachineIsListedWithWhatItIsEncodingUntilItsResultIsIn(t *testing.T) {
	service, courseID, _, _ := startHelped(t)
	claimed := claim(t, service, 0)
	video := claimed.Videos[0]
	if err := service.Heartbeat(t.Context(), claimed.ID, []VideoProgress{{LectureID: video.LectureID, State: VideoEncoding, Encoded: 20 * time.Second}}); err != nil {
		t.Fatalf("Heartbeat: %v", err)
	}
	status := onlyWorker(t, service)
	if status.Name != helper || !status.IsOnline || status.Finished != 0 || len(status.Videos) != 1 {
		t.Fatalf("worker = %+v; want it online with one video", status)
	}
	if got := status.Videos[0]; got.CourseID != courseID || got.State != VideoEncoding || got.Encoded != 20*time.Second || got.Length != time.Minute {
		t.Errorf("video = %+v; want the progress it reported", got)
	}
	if outcome, err := upload(t, service, claimed, video, 400); err != nil || outcome.Kind != RemoteCompressed {
		t.Fatalf("AcceptResult = %+v, %v", outcome, err)
	}
	if status := onlyWorker(t, service); status.Finished != 1 || len(status.Videos) != 0 {
		t.Errorf("worker after its result = %+v; want it counted", status)
	}
}

func TestASilentMachineIsOfflineAndAReleasedClaimEmpty(t *testing.T) {
	service, _, _, _ := startHelped(t)
	claimed := claim(t, service, 0)
	if err := service.ReleaseClaim(t.Context(), claimed.ID); err != nil {
		t.Fatalf("ReleaseClaim: %v", err)
	}
	if status := onlyWorker(t, service); len(status.Videos) != 0 || status.Finished != 0 {
		t.Errorf("worker after giving its claim back = %+v", status)
	}
	service.mutex.Lock()
	service.workers[helper].status.LastSeen = time.Now().Add(-leaseDuration)
	service.mutex.Unlock()
	if status := onlyWorker(t, service); status.IsOnline {
		t.Errorf("worker silent for a whole lease = %+v; want it offline", status)
	}
}
