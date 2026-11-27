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
	cfg WeathercamReplayConfig
	mu  sync.Mutex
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
	return &WeathercamReplay{cfg: cfg}, nil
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

func (r *WeathercamReplay) pruneLocked(_ string, frames []replayFrame) {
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
	}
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
	r.mu.Lock()
	defer r.mu.Unlock()
	stationPart, presetPart := safeReplayPart(stationID), safeReplayPart(presetID)
	if stationPart == "" || presetPart == "" {
		return "", 0, errors.New("weathercam replay station and preset are required")
	}
	dir := filepath.Join(r.cfg.Dir, stationPart, presetPart)
	frames, err := listReplayFrames(dir)
	if err != nil {
		return "", 0, err
	}
	if len(frames) < 2 {
		return "", len(frames), errors.New("at least two snapshots are required for delayed playback")
	}
	manifest, err := os.CreateTemp(r.cfg.Dir, "weathercam-replay-*.txt")
	if err != nil {
		return "", 0, fmt.Errorf("create weathercam replay manifest: %w", err)
	}
	manifestName := manifest.Name()
	defer os.Remove(manifestName)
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
		if i+1 < len(frames) {
			duration := frames[i+1].ObservedAt.Sub(frame.ObservedAt).Seconds() / speed
			if duration < 0.2 {
				duration = 0.2
			}
			if duration > 30 {
				duration = 30
			}
			if _, err := fmt.Fprintf(writer, "duration %.3f\n", duration); err != nil {
				_ = manifest.Close()
				return "", 0, fmt.Errorf("write weathercam replay duration: %w", err)
			}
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
	cmd := exec.CommandContext(ctx, r.cfg.FFmpegPath, "-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", manifestName, "-vf", "fps=2,format=yuv420p", "-movflags", "+faststart", "-c:v", "libx264", outputName)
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
