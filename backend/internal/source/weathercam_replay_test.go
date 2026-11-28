package source

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestWeathercamReplayRecordsOnlyNewFramesAndBoundsCache(t *testing.T) {
	replay, err := NewWeathercamReplay(WeathercamReplayConfig{
		Enabled:   true,
		Dir:       t.TempDir(),
		MaxFrames: 2,
		Retention: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer replay.Close()
	base := time.Now().UTC().Add(-3 * time.Minute).Truncate(time.Second)
	if err := replay.Record("station/unsafe", "preset", []byte("old"), base); err != nil {
		t.Fatal(err)
	}
	if err := replay.Record("station/unsafe", "preset", []byte("duplicate"), base); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if err := replay.Record("station/unsafe", "preset", []byte{byte(i)}, base.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	frames, err := replay.Frames("station/unsafe", "preset")
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 {
		t.Fatalf("cached frames = %d, want 2", len(frames))
	}
	if !frames[0].Equal(base.Add(2*time.Minute)) || !frames[1].Equal(base.Add(3*time.Minute)) {
		t.Fatalf("cached timestamps = %v", frames)
	}
}

func TestWeathercamReplayCleanupRemovesExpiredSnapshotsAndArtifacts(t *testing.T) {
	dir := t.TempDir()
	replay, err := NewWeathercamReplay(WeathercamReplayConfig{
		Enabled:   true,
		Dir:       dir,
		Retention: 30 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer replay.Close()

	now := time.Now().UTC()
	oldObservedAt := now.Add(-2 * time.Hour).Truncate(time.Second)
	freshObservedAt := now.Add(-5 * time.Minute).Truncate(time.Second)
	frameDir := filepath.Join(dir, "station", "preset")
	if err := os.MkdirAll(frameDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for observedAt, body := range map[time.Time][]byte{oldObservedAt: []byte("old"), freshObservedAt: []byte("fresh")} {
		path := filepath.Join(frameDir, strconv.FormatInt(observedAt.UnixNano(), 10)+".jpg")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	staleTemp := filepath.Join(frameDir, ".frame-stale.jpg")
	if err := os.WriteFile(staleTemp, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := now.Add(-2 * time.Hour)
	if err := os.Chtimes(staleTemp, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	staleMP4 := filepath.Join(dir, "weathercam-replay-stale.mp4")
	freshMP4 := filepath.Join(dir, "weathercam-replay-fresh.mp4")
	if err := os.WriteFile(staleMP4, []byte("old video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshMP4, []byte("fresh video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(staleMP4, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	staleEncode := filepath.Join(dir, ".encode-stale")
	if err := os.Mkdir(staleEncode, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staleEncode, "manifest.txt"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(staleEncode, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	if err := replay.Cleanup(); err != nil {
		t.Fatal(err)
	}
	frames, err := replay.Frames("station", "preset")
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || !frames[0].Equal(freshObservedAt) {
		t.Fatalf("frames after cleanup = %v, want only fresh frame %v", frames, freshObservedAt)
	}
	for _, path := range []string{staleTemp, staleMP4, staleEncode} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stale artifact %s still exists, stat error %v", path, err)
		}
	}
	if _, err := os.Stat(freshMP4); err != nil {
		t.Fatalf("fresh replay artifact removed unexpectedly: %v", err)
	}
}

func TestWeathercamReplayRequiresTwoFramesForVideo(t *testing.T) {
	replay, err := NewWeathercamReplay(WeathercamReplayConfig{Enabled: true, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	when := time.Now().UTC().Truncate(time.Second)
	if err := replay.Record("station", "preset", []byte("jpeg"), when); err != nil {
		t.Fatal(err)
	}
	if _, count, err := replay.BuildMP4(t.Context(), "station", "preset"); err == nil || count != 1 {
		t.Fatalf("BuildMP4 = count %d err %v, want one frame and an unavailable replay error", count, err)
	}
}
