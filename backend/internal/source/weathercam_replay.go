package source

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// WeathercamReplayConfig controls the bounded on-disk snapshot cache used for
// delayed playback. Recording is opt-in and only happens for a monitor that
// already has an active viewer.
type WeathercamReplayConfig struct {
	Enabled       bool
	Dir           string
	MaxFrames     int
	Retention     time.Duration
	FFmpegPath    string
	PlaybackSpeed float64
}

func WeathercamReplayConfigFromEnv() WeathercamReplayConfig {
	return WeathercamReplayConfig{
		Enabled:       isTrue(os.Getenv("DIGITRAFFIC_WEATHERCAM_REPLAY_ENABLED")),
		Dir:           valueOr(os.Getenv("DIGITRAFFIC_WEATHERCAM_REPLAY_DIR"), filepath.Join("data", "weathercam-replay")),
		MaxFrames:     replayParseIntEnv("DIGITRAFFIC_WEATHERCAM_REPLAY_MAX_FRAMES", 60),
		Retention:     parseDurationEnv("DIGITRAFFIC_WEATHERCAM_REPLAY_RETENTION", 30*time.Minute),
		FFmpegPath:    valueOr(os.Getenv("DIGITRAFFIC_WEATHERCAM_FFMPEG_PATH"), "ffmpeg"),
		PlaybackSpeed: replayParseFloatEnv("DIGITRAFFIC_WEATHERCAM_REPLAY_SPEED", 30),
	}
}

type replayFrame struct {
	Path       string
	ObservedAt time.Time
}

// WeathercamReplay keeps a bounded history for each selected station and
// preset. It never polls every camera or retains an unbounded memory queue.
type WeathercamReplay struct {
	cfg          WeathercamReplayConfig
	mu           sync.Mutex
	encoding     chan struct{}
	cleanupStop  chan struct{}
	cleanupDone  chan struct{}
	closeCleanup sync.Once
}

func NewWeathercamReplay(cfg WeathercamReplayConfig) (*WeathercamReplay, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if strings.TrimSpace(cfg.Dir) == "" {
		return nil, errors.New("weathercam replay directory is required")
	}
	if cfg.MaxFrames <= 0 {
		cfg.MaxFrames = 60
	}
	if cfg.Retention <= 0 {
		cfg.Retention = 30 * time.Minute
	}
	if strings.TrimSpace(cfg.FFmpegPath) == "" {
		cfg.FFmpegPath = "ffmpeg"
	}
	if cfg.PlaybackSpeed <= 0 {
		cfg.PlaybackSpeed = 30
	}
	if err := os.MkdirAll(cfg.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("create weathercam replay directory: %w", err)
	}
	replay := &WeathercamReplay{
		cfg:         cfg,
		encoding:    make(chan struct{}, 1),
		cleanupStop: make(chan struct{}),
		cleanupDone: make(chan struct{}),
	}
	// Clean old frames and abandoned MP4 artifacts on startup, then keep the
	// cache bounded even when no viewer is currently connected. The default
	// retention is 30 minutes, so the cleanup cadence is also 30 minutes.
	_ = replay.Cleanup()
	go replay.runCleanup()
	return replay, nil
}

// Close stops the background cleanup loop. The server currently runs until
// process termination, while tests and embedders can call Close explicitly.
func (r *WeathercamReplay) Close() {
	if r == nil || r.cleanupStop == nil {
		return
	}
	r.closeCleanup.Do(func() { close(r.cleanupStop) })
	<-r.cleanupDone
}

func (r *WeathercamReplay) runCleanup() {
	defer close(r.cleanupDone)
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			_ = r.Cleanup()
		case <-r.cleanupStop:
			return
		}
	}
}

func (r *WeathercamReplay) Config() WeathercamReplayConfig {
	if r == nil {
		return WeathercamReplayConfig{}
	}
	return r.cfg
}

func (r *WeathercamReplay) RecordingEnabled() bool {
	return r != nil && r.cfg.Enabled
}

// Cleanup removes expired snapshots and abandoned replay artifacts. It is
// safe to call while recording or encoding; the lock is held only while the
// directory inventory and removals are performed, never during FFmpeg work.
func (r *WeathercamReplay) Cleanup() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cutoff := time.Now().UTC().Add(-r.cfg.Retention)
	entries, err := os.ReadDir(r.cfg.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read weathercam replay directory: %w", err)
	}
	var firstErr error
	for _, station := range entries {
		if !station.IsDir() || strings.HasPrefix(station.Name(), ".") {
			continue
		}
		stationDir := filepath.Join(r.cfg.Dir, station.Name())
		presets, readErr := os.ReadDir(stationDir)
		if readErr != nil {
			if firstErr == nil {
				firstErr = readErr
			}
			continue
		}
		for _, preset := range presets {
			if !preset.IsDir() {
				continue
			}
			dir := filepath.Join(stationDir, preset.Name())
			frames, listErr := listReplayFrames(dir)
			if listErr != nil {
				if firstErr == nil {
					firstErr = listErr
				}
				continue
			}
			_ = r.pruneLocked(dir, frames)
			// A process crash can leave Record's temporary JPEG behind. It is
			// not part of listReplayFrames, so remove it by modification time.
			if files, readErr := os.ReadDir(dir); readErr == nil {
				for _, file := range files {
					if file.IsDir() || !strings.HasPrefix(file.Name(), ".frame-") {
						continue
					}
					path := filepath.Join(dir, file.Name())
					if info, statErr := os.Stat(path); statErr == nil && info.ModTime().UTC().Before(cutoff) {
						_ = os.Remove(path)
					}
				}
			}
			if empty, readErr := os.ReadDir(dir); readErr == nil && len(empty) == 0 {
				_ = os.Remove(dir)
			}
		}
		if empty, readErr := os.ReadDir(stationDir); readErr == nil && len(empty) == 0 {
			_ = os.Remove(stationDir)
		}
	}
	// BuildMP4 normally removes its output after the HTTP response. These
	// stale files can survive a process crash or disconnected client, so clear
	// only artifacts older than the configured retention window.
	for _, entry := range entries {
		if !entry.IsDir() && !strings.HasPrefix(entry.Name(), "weathercam-replay-") && !strings.HasPrefix(entry.Name(), ".frame-") {
			continue
		}
		path := filepath.Join(r.cfg.Dir, entry.Name())
		info, statErr := os.Stat(path)
		if statErr != nil || !info.ModTime().UTC().Before(cutoff) {
			continue
		}
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".encode-") {
			continue
		}
		var removeErr error
		if entry.IsDir() {
			removeErr = os.RemoveAll(path)
		} else {
			removeErr = os.Remove(path)
		}
		if removeErr != nil && firstErr == nil {
			firstErr = removeErr
		}
	}
	return firstErr
}

// Record stores one JPEG only when its observation timestamp is newer than the
// latest cached frame. Repeated fetches of one upstream image do not consume
// the bounded cache.
func (r *WeathercamReplay) Record(stationID, presetID string, frame []byte, observedAt time.Time) error {
	if r == nil {
		return nil
	}
	stationID = safeReplayPart(stationID)
	presetID = safeReplayPart(presetID)
	if stationID == "" || presetID == "" || len(frame) == 0 {
		return errors.New("weathercam replay frame identity and content are required")
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	observedAt = observedAt.UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	dir := filepath.Join(r.cfg.Dir, stationID, presetID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create weathercam replay station directory: %w", err)
	}
	frames, err := listReplayFrames(dir)
	if err != nil {
		return err
	}
	if len(frames) > 0 && !observedAt.After(frames[len(frames)-1].ObservedAt) {
		r.pruneLocked(dir, frames)
		return nil
	}
	name := strconv.FormatInt(observedAt.UnixNano(), 10) + ".jpg"
	tmp, err := os.CreateTemp(dir, ".frame-*.jpg")
	if err != nil {
		return fmt.Errorf("create weathercam replay frame: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(frame); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write weathercam replay frame: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close weathercam replay frame: %w", err)
	}
	if err := os.Rename(tmpName, filepath.Join(dir, name)); err != nil {
		return fmt.Errorf("publish weathercam replay frame: %w", err)
	}
	frames = append(frames, replayFrame{Path: filepath.Join(dir, name), ObservedAt: observedAt})
	r.pruneLocked(dir, frames)
	return nil
}

func (r *WeathercamReplay) pruneLocked(_ string, frames []replayFrame) []replayFrame {
	cutoff := time.Now().UTC().Add(-r.cfg.Retention)
	keep := make([]replayFrame, 0, len(frames))
	for _, frame := range frames {
		if frame.ObservedAt.Before(cutoff) {
			_ = os.Remove(frame.Path)
			continue
		}
		keep = append(keep, frame)
	}
	if excess := len(keep) - r.cfg.MaxFrames; excess > 0 {
		for _, frame := range keep[:excess] {
			_ = os.Remove(frame.Path)
		}
		keep = keep[excess:]
	}
	return keep
}

// Frames returns cached frames in chronological order for diagnostics.
func (r *WeathercamReplay) Frames(stationID, presetID string) ([]time.Time, error) {
	if r == nil {
		return nil, errors.New("weathercam replay is disabled")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	stationPart, presetPart := safeReplayPart(stationID), safeReplayPart(presetID)
	if stationPart == "" || presetPart == "" {
		return nil, errors.New("weathercam replay station and preset are required")
	}
	dir := filepath.Join(r.cfg.Dir, stationPart, presetPart)
	frames, err := listReplayFrames(dir)
	if err != nil {
		return nil, err
	}
	frames = r.pruneLocked(dir, frames)
	out := make([]time.Time, len(frames))
	for i, frame := range frames {
		out[i] = frame.ObservedAt
	}
	return out, nil
}

// BuildMP4 creates a temporary timelapse MP4 from the bounded snapshot cache.
// PlaybackSpeed compresses wall-clock gaps (30 means 30 real seconds per
// output second), because snapshots usually arrive only every few minutes.
// The caller must remove the returned path after serving it.
func (r *WeathercamReplay) BuildMP4(ctx context.Context, stationID, presetID string) (path string, frameCount int, err error) {
	if r == nil {
		return "", 0, errors.New("weathercam replay is disabled")
	}
	// Only one encoder runs at a time; waiting requests can cancel and recording
	// never waits for FFmpeg or its CPU-intensive work.
	select {
	case r.encoding <- struct{}{}:
		defer func() { <-r.encoding }()
	case <-ctx.Done():
		return "", 0, ctx.Err()
	}
	staging, frames, err := r.snapshotForEncoding(ctx, stationID, presetID)
	if err != nil {
		return "", len(frames), err
	}
	defer os.RemoveAll(staging)
	manifest, err := os.CreateTemp(staging, "weathercam-replay-*.txt")
	if err != nil {
		return "", 0, fmt.Errorf("create weathercam replay manifest: %w", err)
	}
	manifestName := manifest.Name()
	writer := bufio.NewWriter(manifest)
	speed := r.cfg.PlaybackSpeed
	if speed <= 0 {
		speed = 30
	}
	for i, frame := range frames {
		if _, err := fmt.Fprintf(writer, "file '%s'\n", strings.ReplaceAll(filepath.ToSlash(frame.Path), "'", "'\\''")); err != nil {
			_ = manifest.Close()
			return "", 0, fmt.Errorf("write weathercam replay manifest: %w", err)
		}
		// The final snapshot needs a real hold before the repeated trailer entry;
		// otherwise fps=2 can drop it entirely from a two-image replay.
		duration := 1.0
		if i+1 < len(frames) {
			duration = frames[i+1].ObservedAt.Sub(frame.ObservedAt).Seconds() / speed
			if duration < 0.5 {
				duration = 0.5
			}
			if duration > 30 {
				duration = 30
			}
		}
		if _, err := fmt.Fprintf(writer, "duration %.3f\n", duration); err != nil {
			_ = manifest.Close()
			return "", 0, fmt.Errorf("write weathercam replay duration: %w", err)
		}
	}
	if _, err := fmt.Fprintf(writer, "file '%s'\n", strings.ReplaceAll(filepath.ToSlash(frames[len(frames)-1].Path), "'", "'\\''")); err != nil {
		_ = manifest.Close()
		return "", 0, fmt.Errorf("write weathercam replay trailer: %w", err)
	}
	if err := writer.Flush(); err != nil {
		_ = manifest.Close()
		return "", 0, fmt.Errorf("flush weathercam replay manifest: %w", err)
	}
	if err := manifest.Close(); err != nil {
		return "", 0, fmt.Errorf("close weathercam replay manifest: %w", err)
	}
	output, err := os.CreateTemp(r.cfg.Dir, "weathercam-replay-*.mp4")
	if err != nil {
		return "", 0, fmt.Errorf("create weathercam replay output: %w", err)
	}
	outputName := output.Name()
	if err := output.Close(); err != nil {
		_ = os.Remove(outputName)
		return "", 0, fmt.Errorf("close weathercam replay output: %w", err)
	}
	cmd := exec.CommandContext(ctx, r.cfg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-y", "-threads", "2", "-filter_threads", "1", "-f", "concat", "-safe", "0", "-i", manifestName, "-vf", "fps=2,scale=trunc(iw/2)*2:trunc(ih/2)*2,format=yuv420p", "-movflags", "+faststart", "-c:v", "libx264", "-preset", "veryfast", "-threads", "2", outputName)
	if output, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(outputName)
		detail := strings.TrimSpace(string(output))
		if detail == "" {
			detail = err.Error()
		}
		return "", 0, fmt.Errorf("ffmpeg replay encoding failed: %s", detail)
	}
	return outputName, len(frames), nil
}

// Freeze the chosen files while holding the short cache lock. New recordings
// may prune the original cache during encoding without invalidating this copy.
func (r *WeathercamReplay) snapshotForEncoding(ctx context.Context, stationID, presetID string) (staging string, frames []replayFrame, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	stationPart, presetPart := safeReplayPart(stationID), safeReplayPart(presetID)
	if stationPart == "" || presetPart == "" {
		return "", nil, errors.New("weathercam replay station and preset are required")
	}
	dir := filepath.Join(r.cfg.Dir, stationPart, presetPart)
	frames, err = listReplayFrames(dir)
	if err != nil {
		return "", nil, err
	}
	frames = r.pruneLocked(dir, frames)
	if len(frames) < 2 {
		return "", frames, errors.New("至少需要两张不同时间的快照，请保持当前画面打开，等待上游更新后再生成")
	}
	staging, err = os.MkdirTemp(r.cfg.Dir, ".encode-*")
	if err != nil {
		return "", nil, fmt.Errorf("create weathercam replay snapshot: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(staging)
		}
	}()
	for i, frame := range frames {
		if err = ctx.Err(); err != nil {
			return staging, nil, err
		}
		destination := filepath.Join(staging, filepath.Base(frame.Path))
		// Frames are immutable after publishing. A hard link avoids copying up
		// to 60 JPEGs; filesystems without hard links use a bounded byte copy.
		if err = os.Link(frame.Path, destination); err != nil {
			var body []byte
			body, err = os.ReadFile(frame.Path)
			if err != nil {
				return staging, nil, fmt.Errorf("read weathercam replay snapshot: %w", err)
			}
			if err = os.WriteFile(destination, body, 0o600); err != nil {
				return staging, nil, fmt.Errorf("copy weathercam replay snapshot: %w", err)
			}
		}
		frames[i].Path = destination
	}
	return staging, frames, nil
}

func listReplayFrames(dir string) ([]replayFrame, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read weathercam replay frames: %w", err)
	}
	frames := make([]replayFrame, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jpg") {
			continue
		}
		raw := strings.TrimSuffix(entry.Name(), ".jpg")
		nanos, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			continue
		}
		frames = append(frames, replayFrame{Path: filepath.Join(dir, entry.Name()), ObservedAt: time.Unix(0, nanos).UTC()})
	}
	sort.Slice(frames, func(i, j int) bool { return frames[i].ObservedAt.Before(frames[j].ObservedAt) })
	return frames, nil
}

func safeReplayPart(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "." || value == ".." {
		return ""
	}
	var b strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func replayParseIntEnv(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func replayParseFloatEnv(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}
