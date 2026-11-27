package source

import (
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
